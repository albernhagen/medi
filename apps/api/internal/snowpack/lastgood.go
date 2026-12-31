package snowpack

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"sync"
	"time"
)

// The last good snowpack summary of each point (MEDI-816, ADR-0311). A new API process has an empty cache, and
// the first answer then waits for a whole station list. So each live summary is saved outside memory, and a
// caller with little time gets the saved one when the live one is late or its source failed.
const (
	// savedReadShare is the part of the wait, one sixteenth, the live summary has before the saved one is read
	// too. An answer from memory is in by then, so it costs no read.
	savedReadShare = 16
	// summarySaveTimeout bounds saving one summary.
	summarySaveTimeout = time.Second
	// maxSummariesNoted bounds the memory of what was saved.
	maxSummariesNoted = 1000
)

// ErrSummaryLate means the live summary was not in within the wait and there was no saved one to use.
var ErrSummaryLate = errors.New("the snowpack summary took too long")

// SavedSummary is a point's last live summary.
type SavedSummary struct {
	// Summary's station may have lost its time zone.
	Summary SnowpackSummary
	// ExpiresAt is when its reading becomes more than MaxReadingAgeDays old, by the station's calendar.
	ExpiresAt time.Time
}

// SummaryStore keeps the last live summary of each point. firestoresummary implements it.
type SummaryStore interface {
	// Get returns the summary saved for the point, or nil when there is none.
	Get(ctx context.Context, latitude, longitude float64) (*SavedSummary, error)
	// Put saves the point's summary, replacing the earlier one.
	Put(ctx context.Context, latitude, longitude float64, saved SavedSummary) error
}

// SummaryKeeper answers with a point's live summary, or its saved one when that is late or failed.
type SummaryKeeper struct {
	live   SeasonService
	store  SummaryStore
	logger *slog.Logger
	now    func() time.Time

	mu sync.Mutex
	// noted is each point's summary as this process last saved it, so an unchanged one is not saved again.
	noted map[[2]float64]SnowpackSummary
}

// NewSummaryKeeper builds a keeper over the live service and the store.
func NewSummaryKeeper(live SeasonService, store SummaryStore, logger *slog.Logger, now func() time.Time) *SummaryKeeper {
	return &SummaryKeeper{live: live, store: store, logger: logger.With("component", "snowpack-summary-keeper"), now: now,
		noted: map[[2]float64]SnowpackSummary{}}
}

// PendingSummary is a summary on its way. Call Wait once.
type PendingSummary struct {
	logger *slog.Logger
	// ctx ends with the wait.
	ctx    context.Context
	cancel context.CancelFunc
	// live and err are set before answered closes; savingDone closes once a live summary has been saved.
	live       *SnowpackSummary
	err        error
	answered   chan struct{}
	savingDone chan struct{}
	// saved is set before readDone closes.
	saved    *SnowpackSummary
	readDone chan struct{}
}

// Start asks for the point's live summary, and soon after for the saved one if the live one is not in or
// failed. The wait counts from now. A live summary that comes after it still fills the live service's cache and
// is saved.
func (k *SummaryKeeper) Start(latitude, longitude float64, wait time.Duration) *PendingSummary {
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	p := &PendingSummary{
		logger: k.logger, ctx: ctx, cancel: cancel,
		answered: make(chan struct{}), savingDone: make(chan struct{}), readDone: make(chan struct{}),
	}
	go func() {
		defer close(p.savingDone)
		p.live, p.err = k.live.GetSnowpackSummary(latitude, longitude)
		if p.err == nil && p.live == nil {
			p.err = errors.New("the snowpack source gave no summary")
		}
		close(p.answered)
		if p.err == nil {
			k.save(latitude, longitude, *p.live)
		}
	}()
	go func() {
		defer close(p.readDone)
		head := time.NewTimer(wait / savedReadShare)
		defer head.Stop()
		select {
		case <-head.C:
		case <-p.answered:
			if p.err == nil || errors.Is(p.err, ErrNoNormalStation) {
				return
			}
		}
		p.saved = k.read(ctx, latitude, longitude)
	}()
	return p
}

// Wait returns the live summary, else the saved one. It never blocks past the wait given to Start, but a live
// summary that is in by the time Wait is called is used however late it came. With neither it returns
// ErrNoNormalStation when no station qualifies, ErrSummaryLate, or the source's error.
func (p *PendingSummary) Wait() (*SnowpackSummary, error) {
	defer p.cancel()
	if !p.within(p.answered) {
		return p.lastGood(ErrSummaryLate)
	}
	if p.err == nil {
		// Cloud Run gives almost no CPU once the request is over, so the save gets what is left of the wait.
		p.within(p.savingDone)
		return p.live, nil
	}
	if errors.Is(p.err, ErrNoNormalStation) {
		return nil, p.err
	}
	return p.lastGood(p.err)
}

// lastGood returns the saved summary, or err when there is none to use.
func (p *PendingSummary) lastGood(err error) (*SnowpackSummary, error) {
	found := p.within(p.readDone) && p.saved != nil
	p.logger.Warn("the live snowpack summary was late or failed", "error", err, "saved_used", found)
	if !found {
		return nil, err
	}
	return p.saved, nil
}

// within waits for done to close, until the wait is over. It reports whether done is closed.
func (p *PendingSummary) within(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	case <-p.ctx.Done():
	}
	// Both may be ready, and select picks at random.
	select {
	case <-done:
		return true
	default:
		return false
	}
}

// read returns the point's saved summary, or nil when there is none, it has expired or it can't be read.
func (k *SummaryKeeper) read(ctx context.Context, latitude, longitude float64) *SnowpackSummary {
	saved, err := k.store.Get(ctx, latitude, longitude)
	if err != nil {
		// Canceled means the live summary came first and nobody needs this one.
		if !errors.Is(ctx.Err(), context.Canceled) {
			k.logger.Warn("could not read a saved snowpack summary", "error", err)
		}
		return nil
	}
	if saved == nil || !k.now().Before(saved.ExpiresAt) {
		return nil
	}
	return &saved.Summary
}

// save saves a live summary unless this process already saved the same one. A failure is logged.
func (k *SummaryKeeper) save(latitude, longitude float64, sum SnowpackSummary) {
	day, err := time.ParseInLocation(dateLayout, sum.Date, sum.Station.TimeZone())
	if err != nil {
		k.logger.Warn("could not save a snowpack summary", "error", err)
		return
	}
	// The same numbers fetched again are not a new summary.
	point, same := [2]float64{latitude, longitude}, sum
	same.FetchedAt = time.Time{}
	k.mu.Lock()
	noted, ok := k.noted[point]
	k.mu.Unlock()
	if ok && reflect.DeepEqual(noted, same) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), summarySaveTimeout)
	defer cancel()
	if err := k.store.Put(ctx, latitude, longitude, SavedSummary{Summary: sum, ExpiresAt: day.AddDate(0, 0, MaxReadingAgeDays+1)}); err != nil {
		k.logger.Warn("could not save a snowpack summary", "error", err)
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(k.noted) >= maxSummariesNoted {
		clear(k.noted)
	}
	k.noted[point] = same
}
