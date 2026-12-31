package main

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"medi/internal/config"
	"medi/internal/digest"
	"medi/internal/history"
	"medi/internal/providers/anthropic"
	"medi/internal/summary"
)

// summaryMaxAge is the oldest stored summary the email shows when the run has no newer one. A summary from
// yesterday morning is left out rather than sent as today's.
const summaryMaxAge = 24 * time.Hour

// digestClaudeCap is the most of the day's 40 Claude requests all digest runs may make (MEDI-782), so page
// views keep the rest. digestClaudeCalls is the Firestore collection that counts them, one document per UTC
// day; they count in the shared claudeCalls too.
const (
	digestClaudeCap   = 20
	digestClaudeCalls = "digestSummaryCalls"
)

const (
	// summaryBudget is the most time one run spends on new summaries, reading their past days included. Later
	// areas go out with what is stored.
	summaryBudget = 4 * time.Minute
	// summaryReserve is the end of the run that no summary may use, so the email being written still goes.
	summaryReserve = time.Minute
)

// askSummary gives a usable stored summary for a bundle or makes one: summary.Service's Get.
type askSummary func(ctx context.Context, b *summary.Bundle) (summary.Answer, error)

// openSummaries is the shared summary service as the API builds it, over a Claude client that never tries
// twice, so an area costs one request at most. Without MEDI_ANTHROPIC_APIKEY it logs that and returns nil.
// claudeURL is empty outside tests.
func openSummaries(cfg *config.Config, logger *slog.Logger, calls summary.CallCounter, store summary.Store, claudeURL string, now func() time.Time) askSummary {
	claude := anthropic.NewClient(logger, anthropic.Options{
		APIKey: cfg.Anthropic.APIKey, Model: cfg.Anthropic.Model, DailyCap: cfg.Anthropic.DailyCap,
		Counter: calls, NoRetry: true, UserAgent: cfg.App.UserAgent, BaseURL: claudeURL,
	})
	if !claude.Configured() {
		logger.Warn("digest: MEDI_ANTHROPIC_APIKEY is not set; making no new summaries, only stored ones are sent")
		return nil
	}
	return summary.NewService(store, summary.NewWriter(claude, now), now, 0).Get
}

// datedSummary is a summary's text, "" for none, and when it was made.
type datedSummary struct {
	text   string
	madeAt time.Time
}

// Summary is the area's AI summary and when it was made, asked for once a run for each share key, however
// many people saved the area and also when it failed.
func (f *forecasts) Summary(ctx context.Context, a digest.Area) (string, time.Time) {
	r, err := f.pointRead(ctx, a) // For read it already
	if err != nil || f.store == nil {
		return "", time.Time{}
	}
	key := r.bundle.ShareKey
	f.mu.Lock()
	made, ok := f.summaries[key]
	f.mu.Unlock()
	if ok {
		return made.text, made.madeAt
	}
	made = f.summaryOf(ctx, r.bundle)
	f.mu.Lock()
	if f.summaries == nil {
		f.summaries = map[string]datedSummary{}
	}
	f.summaries[key] = made
	f.mu.Unlock()
	return made.text, made.madeAt
}

// summaryOf asks the shared service, which makes a summary only when no stored one is usable. When it has
// none, the email shows the stored one if it is still current and under summaryMaxAge.
func (f *forecasts) summaryOf(ctx context.Context, b *summary.Bundle) datedSummary {
	if f.ask != nil {
		var answer summary.Answer
		err := f.summaryTime.run(ctx, func(ctx context.Context) error {
			var err error
			answer, err = f.ask(ctx, b)
			return err
		})
		if err := errors.Join(err, answer.Cause); err != nil {
			f.logger.Warn("digest: a new summary was not made or not stored", "error", err)
		}
		// After ErrNotStored and ErrDatedNotStored the answer still holds the new summary.
		if answer.Status == summary.StatusNew || answer.Status == summary.StatusStored {
			return datedSummary{text: answer.Conditions.Summary, madeAt: answer.MadeAt}
		}
	}
	c, madeAt, _, err := summary.Latest(ctx, f.store, b, f.now(), summaryMaxAge)
	if err != nil {
		f.logger.Warn("digest: could not read the stored summary; sending without it", "error", err)
	}
	return datedSummary{text: c.Summary, madeAt: madeAt}
}

// errNoSummaryTime means the run may spend no more time on summaries.
var errNoSummaryTime = errors.New("the run's time for new summaries is used up")

// timeBudget is time that several steps of a run share.
type timeBudget struct {
	mu   sync.Mutex
	left time.Duration
	// end is when the run itself ends; zero when it has no deadline.
	end time.Time
}

// endsWith takes the run's end from its context. It is not read from the context of a step, which may have a
// shorter deadline of its own, as reading the past days has (history.SummaryDays).
func (t *timeBudget) endsWith(run context.Context) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.end, _ = run.Deadline()
}

// run calls fn with what is left of the budget as its time limit, less when the run itself ends sooner than
// summaryReserve after that, and takes what fn used from the budget. With no time left it doesn't call fn.
// A shorter deadline of ctx still holds.
func (t *timeBudget) run(ctx context.Context, fn func(ctx context.Context) error) error {
	t.mu.Lock()
	limit, end := t.left, t.end
	t.mu.Unlock()
	if !end.IsZero() {
		limit = min(limit, time.Until(end)-summaryReserve)
	}
	if limit <= 0 {
		return errNoSummaryTime
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	start := time.Now()
	defer func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.left -= time.Since(start)
	}()
	return fn(ctx)
}

// timedHistory reads a point's past days for a new summary inside the time the run has for summaries: a
// slow snow station can take 12 seconds a point.
type timedHistory struct {
	// service is a *history.Service outside tests.
	service interface {
		Get(ctx context.Context, latitude, longitude float64, from, to string) (*history.History, error)
	}
	budget *timeBudget
}

func (h timedHistory) Get(ctx context.Context, latitude, longitude float64, from, to string) (*history.History, error) {
	var out *history.History
	err := h.budget.run(ctx, func(ctx context.Context) error {
		var err error
		out, err = h.service.Get(ctx, latitude, longitude, from, to)
		return err
	})
	return out, err
}
