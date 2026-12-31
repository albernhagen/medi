package avalanchelog

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"sync"
	"time"
)

const (
	// RadiusKm is how far from the point a report may be.
	RadiusKm = 50
	// freshFor is how old a source's last collection may be before a read collects again.
	freshFor = 30 * time.Minute
	// retryAfter is how long after a failure a read tries the source again.
	retryAfter = time.Minute
	// recentDays is how many days back each collection reads again.
	recentDays = 7
	// BackfillUntil is the first day of the history Medi wants.
	BackfillUntil = "2016-01-01"
	// backfillVersion is raised to read the whole history again, for example when a field name in a source's
	// older answers turns out to be wrong. 2: version 1 stored older avalanches without their elevation
	// bands (MEDI-822).
	backfillVersion = "2"
	// backfillDays is how far back one backfill request goes. Both ends count, so it asks for 31 days, the
	// most Avalanche Canada allows. Each request starts from the day the last one ended on, so no day is lost
	// if the source leaves its last day out.
	backfillDays = 30
	// backfillRequests is how many older months one collection reads, of a gap and the backfill together.
	backfillRequests = 2
	// runTimeout bounds one collection's Firestore calls and the start of its last request. leaseFor is
	// longer by more than one request's own timeout, so a collection is over before another may start.
	runTimeout = 90 * time.Second
	leaseFor   = 2 * time.Minute
	// stateTimeout bounds writing down how a collection ended.
	stateTimeout = 10 * time.Second
	// defaultWait is how long a read waits for a collection before it answers with what is stored.
	defaultWait = 10 * time.Second
	// maxLatitude is the farthest north or south a read looks. Longitudes close up near the poles, and no
	// source reaches there.
	maxLatitude = 85
)

// Statuses of a source in an answer.
const (
	// StatusOK means the source was read in the last 30 minutes, for all the days asked for.
	StatusOK = "ok"
	// StatusStale means the stored reports are older than that, or some of the days are not read yet.
	StatusStale = "stale"
	// StatusFailed means the source was never read, so nothing is stored.
	StatusFailed = "failed"
)

// Info names a source and gives its page, for the credit every answer carries.
type Info struct {
	ID   string
	Name string
	URL  string
}

// Batch is one answer from a source.
type Batch struct {
	Reports []Report
	// IDs are the source's IDs of every report in the answer, including one that can't be stored because it
	// has no usable day or position.
	IDs []string
	// Unreadable is how many items could not be read.
	Unreadable int
}

// Source reads one publisher's reports.
type Source interface {
	Info() Info
	// Collect returns the reports from one day to another (YYYY-MM-DD), both included and at most 31 days
	// apart. An empty to means everything from from on.
	Collect(ctx context.Context, from, to string) (Batch, error)
}

// State is what the store remembers about a source.
type State struct {
	// CollectedAt is when the last successful collection started; zero when there was none.
	CollectedAt time.Time
	// FailedAt is when the last collection failed; zero when it worked.
	FailedAt time.Time
	// BackfilledTo is the oldest day the backfill has read (YYYY-MM-DD), empty before its first request.
	// BackfillVersion is the backfillVersion it was read with.
	BackfilledTo    string
	BackfillVersion string
	// GapFrom and GapTo are days no collection has read, because the source was not read for more than
	// recentDays. They are read from GapTo back, and both are empty when there is no gap.
	GapFrom, GapTo string
	// Lease names the collection that is running, until LeaseUntil.
	Lease      string
	LeaseUntil time.Time
	// BlockedAt is when the source refused Medi. While it is set nothing collects the source: only a person
	// clears it (docs/runbooks/caic-readers.md).
	BlockedAt time.Time
	// BackfillPage is the last page the backfill of a PagedSource read, and GapPage the last page read of the
	// gap opened at GapSince: the newest page then held no report stored before. GapSince is zero when there
	// is no gap.
	BackfillPage int
	GapPage      int
	GapSince     time.Time
	// EmptySince is when a collection first found an empty page right after GapPage or, with no gap,
	// BackfillPage. Zero when that page was not empty.
	EmptySince time.Time
}

// Mark is what the store knows of a report without reading it whole.
type Mark struct {
	ObservedOn  string
	Hash        string
	CollectedAt time.Time
	Removed     bool
}

// Store keeps the reports and each source's state.
type Store interface {
	// State returns the source's state, zero when there is none.
	State(ctx context.Context, source string) (State, error)
	// UpdateState changes the source's state in a transaction, or leaves it when change returns false. change
	// may run more than once.
	UpdateState(ctx context.Context, source string, change func(State) (State, bool)) error
	// Near returns the reports of every source the access allows, from one day to another, both included. It
	// returns every one in the box and may return others close to it, removed ones too.
	Near(ctx context.Context, box Box, from, to string, access Access) ([]Report, error)
	// Marks returns the mark of each of a source's reports from one day to another, both included, by the
	// source's ID.
	Marks(ctx context.Context, source, from, to string) (map[string]Mark, error)
	// Save writes the reports, replacing any with the same source and ID.
	Save(ctx context.Context, reports []Report) error
	// MarkRemoved sets RemovedAt on a source's reports.
	MarkRemoved(ctx context.Context, source string, sourceIDs []string, at time.Time) error
}

// Options configures a Service.
type Options struct {
	Now    func() time.Time
	Logger *slog.Logger
	// RecentOnly leaves out the backfill, for a command whose store does not outlive it.
	RecentOnly bool
	// Wait replaces defaultWait, for tests.
	Wait time.Duration
	// CAIC is Colorado's avalanches. Nil leaves them out: nothing is read, served or credited.
	CAIC PagedSource
	// CollectCAIC lets a read near Colorado collect from CAIC. False makes no request and serves what is stored.
	// It is the only switch: who may see the reports is never part of collecting them.
	CollectCAIC bool
	// Pause replaces the wait between two requests to a PagedSource, for tests.
	Pause func(ctx context.Context, d time.Duration) error
}

// Service answers what was reported near a point.
type Service struct {
	store   Store
	sources []Source
	opts    Options

	mu sync.Mutex
	// running holds one channel for each source being collected by this process, closed when it is done.
	running map[string]chan struct{}
}

// NewService returns a Service over a store and the sources that fill it.
func NewService(store Store, sources []Source, opts Options) *Service {
	if opts.Wait <= 0 {
		opts.Wait = defaultWait
	}
	if opts.Pause == nil {
		opts.Pause = pause
	}
	opts.Logger = opts.Logger.With("component", "avalanche-log")
	return &Service{store: store, sources: sources, opts: opts, running: map[string]chan struct{}{}}
}

// Credit names a source of an answer and says how current it is.
type Credit struct {
	Info
	Status string
	// CollectedAt is when the source was last read; zero for StatusFailed.
	CollectedAt time.Time
}

// Found is what was reported near a point.
type Found struct {
	// Reports are all of them, newest first, without the removed ones.
	Reports []Nearby
	Credits []Credit
}

// collector is a source as Near sees it: what to credit and how to collect.
type collector struct {
	info Info
	// on is false for a source whose stored reports are served but that is not asked for more.
	on bool
	// retryAfter is how long after a failure the source is tried again.
	retryAfter time.Duration
	// run is one collection, once its lease is held. It writes down its own success and progress.
	run func(ctx context.Context, lease string, started time.Time) error
}

// collectors are the sources that matter at a point. CAIC's is there only near Colorado.
func (s *Service) collectors(latitude, longitude float64) []collector {
	var out []collector
	for _, source := range s.sources {
		out = append(out, collector{info: source.Info(), on: true, retryAfter: retryAfter,
			run: func(ctx context.Context, lease string, started time.Time) error {
				return s.collectDays(ctx, source, lease, started)
			}})
	}
	if s.opts.CAIC != nil && nearColorado(latitude, longitude) {
		out = append(out, collector{info: s.opts.CAIC.Info(), on: s.opts.CollectCAIC, retryAfter: pagedRetryAfter,
			run: func(ctx context.Context, lease string, started time.Time) error {
				return s.collectPages(ctx, s.opts.CAIC, lease, started)
			}})
	}
	return out
}

// Near returns the reports within RadiusKm of a point, dated from days ago to today (UTC), of the sources
// the access allows. It first collects each source whose last collection is older than 30 minutes, whoever
// asks, and waits for that at most 10 seconds. An error means the store failed; a source that fails only
// shows in its credit.
func (s *Service) Near(ctx context.Context, latitude, longitude float64, days int, access Access) (Found, error) {
	found := Found{Reports: []Nearby{}}
	from := day(s.opts.Now().UTC().AddDate(0, 0, -days))
	collectors := s.collectors(latitude, longitude)
	states, err := s.refreshed(ctx, collectors)
	if err != nil {
		return Found{}, fmt.Errorf("avalanche log state: %w", err)
	}
	credited := map[string]bool{}
	for i, c := range collectors {
		if access.Allows(c.info.ID) {
			credited[c.info.ID] = true
			found.Credits = append(found.Credits, Credit{Info: c.info, Status: s.status(states[i], from), CollectedAt: states[i].CollectedAt})
		}
	}
	if math.Abs(latitude) > maxLatitude {
		return found, nil
	}
	// Never a CAIC report without its credit.
	access.CAIC = access.CAIC && credited[Colorado]
	stored, err := s.store.Near(ctx, boxAround(latitude, longitude, RadiusKm), from, day(s.opts.Now()), access)
	if err != nil {
		return Found{}, fmt.Errorf("avalanche log reports: %w", err)
	}
	for _, r := range stored {
		km := DistanceKm(latitude, longitude, r.Latitude, r.Longitude)
		if r.RemovedAt.IsZero() && km <= RadiusKm {
			found.Reports = append(found.Reports, Nearby{Report: r, DistanceKm: km})
		}
	}
	slices.SortFunc(found.Reports, newestFirst)
	return found, nil
}

func (s *Service) fresh(state State) bool {
	return !state.CollectedAt.IsZero() && s.opts.Now().Sub(state.CollectedAt) <= freshFor
}

// status is the source's status for an answer that starts on a day.
func (s *Service) status(state State, from string) string {
	switch {
	case state.CollectedAt.IsZero():
		return StatusFailed
	case s.fresh(state) && !s.unread(state, from):
		return StatusOK
	default:
		return StatusStale
	}
}

// unread reports whether some days from a day on are still in a gap or ahead of the backfill.
func (s *Service) unread(state State, from string) bool {
	if state.GapTo > from {
		return true
	}
	oldest := state.BackfilledTo
	if oldest == "" {
		oldest = recentFrom(state.CollectedAt)
	}
	return !s.opts.RecentOnly && oldest > from
}

// due reports whether a collection may start: the source hasn't refused Medi, the last collection is too
// old, none is running anywhere, and the last failure is long enough past.
func (s *Service) due(c collector, state State) bool {
	now := s.opts.Now()
	return c.on && state.BlockedAt.IsZero() && !s.fresh(state) && !now.Before(state.LeaseUntil) &&
		(state.FailedAt.IsZero() || now.Sub(state.FailedAt) >= c.retryAfter)
}

// refreshed returns each source's state, after a collection when one was due. The collections run side by
// side, and the wait for all of them together is one opts.Wait.
func (s *Service) refreshed(ctx context.Context, collectors []collector) ([]State, error) {
	states := make([]State, len(collectors))
	running := make([]<-chan struct{}, len(collectors))
	for i, c := range collectors {
		state, err := s.store.State(ctx, c.info.ID)
		if err != nil {
			return nil, err
		}
		states[i] = state
		if !s.fresh(state) {
			running[i] = s.collecting(c, s.due(c, state))
		}
	}
	wait, cancel := context.WithTimeout(ctx, s.opts.Wait)
	defer cancel()
	for i, done := range running {
		if done == nil {
			continue
		}
		select {
		case <-done:
		case <-wait.Done():
		}
		state, err := s.store.State(ctx, collectors[i].info.ID)
		if err != nil {
			return nil, err
		}
		states[i] = state
	}
	return states, nil
}

// collecting returns the channel of this process's running collection, starting one when start is true.
// Nil when there is none. The collection doesn't end with the read that started it.
func (s *Service) collecting(c collector, start bool) <-chan struct{} {
	id := c.info.ID
	s.mu.Lock()
	defer s.mu.Unlock()
	if done, ok := s.running[id]; ok {
		return done
	}
	if !start {
		return nil
	}
	done := make(chan struct{})
	s.running[id] = done
	go func() {
		defer func() {
			// A panic here would end the whole API. The lease runs out by itself.
			if p := recover(); p != nil {
				s.opts.Logger.Error("avalanche collection panicked", "source", id, "panic", fmt.Sprint(p))
			}
			s.mu.Lock()
			delete(s.running, id)
			s.mu.Unlock()
			close(done)
		}()
		s.collect(c)
	}()
	return done
}

// collect is one collection under a lease.
func (s *Service) collect(c collector) {
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	id := c.info.ID
	logger := s.opts.Logger.With("source", id)
	started := s.opts.Now()
	lease := rand.Text()

	claimed := false
	err := s.store.UpdateState(ctx, id, func(state State) (State, bool) {
		if claimed = s.due(c, state); claimed {
			state.Lease, state.LeaseUntil = lease, started.Add(leaseFor)
		}
		return state, claimed
	})
	if err != nil {
		logger.Error("avalanche collection could not start", "error", err)
		return
	}
	if !claimed {
		return
	}
	if err := c.run(ctx, lease, started); err != nil {
		logger.Error("avalanche collection failed; serving what is stored", "error", err)
		s.update(id, lease, func(state *State) { state.FailedAt, state.LeaseUntil = s.opts.Now(), time.Time{} })
		return
	}
	s.update(id, lease, func(state *State) { state.LeaseUntil = time.Time{} })
}

// collectDays is one collection of a Source: the last days again, then some older months, of a gap first.
func (s *Service) collectDays(ctx context.Context, source Source, lease string, started time.Time) error {
	if err := s.collectRecent(ctx, source, started); err != nil {
		return err
	}
	var state State
	if s.update(source.Info().ID, lease, func(stored *State) {
		*stored = stored.collected(started)
		state = *stored
	}) && !s.opts.RecentOnly {
		s.readOlder(ctx, source, lease, state, started)
	}
	return nil
}

// recentFrom is the first day a collection at a time reads again.
func recentFrom(at time.Time) string { return day(at.UTC().AddDate(0, 0, -recentDays)) }

// collected is the state after the last days were read. When the collection before it ended too long ago
// for the two to meet, the days between are a gap. The gap starts recentDays early, for reports posted late.
// A gap still open from before is made longer.
func (s State) collected(at time.Time) State {
	if s.BackfillVersion != backfillVersion {
		s.BackfilledTo, s.BackfillVersion = "", backfillVersion
	}
	from := recentFrom(at)
	if s.BackfilledTo == "" {
		// The backfill starts from today, so it reads every missed day.
		s.GapFrom, s.GapTo = "", ""
	} else if day(s.CollectedAt) < from {
		if s.GapFrom == "" {
			s.GapFrom = recentFrom(s.CollectedAt)
		}
		s.GapTo = from
	}
	s.CollectedAt, s.FailedAt = at, time.Time{}
	return s
}

// update changes the state while the lease is still this collection's, and reports whether it did. It has
// its own time, so a collection that ran out of time can still say so.
func (s *Service) update(id, lease string, change func(*State)) bool {
	ctx, cancel := context.WithTimeout(context.Background(), stateTimeout)
	defer cancel()
	changed := false
	err := s.store.UpdateState(ctx, id, func(state State) (State, bool) {
		if changed = state.Lease == lease; changed {
			change(&state)
		}
		return state, changed
	})
	if err != nil {
		s.opts.Logger.Error("avalanche collection state could not be saved", "source", id, "error", err)
		return false
	}
	return changed
}

// collectRecent reads the last days again, writes what changed, and marks as removed what the source no
// longer has.
func (s *Service) collectRecent(ctx context.Context, source Source, now time.Time) error {
	id := source.Info().ID
	from := recentFrom(now)
	batch, err := source.Collect(ctx, from, "")
	if err != nil {
		return err
	}
	// Most likely the source changed its answer. Calling that fresh would show a quiet week.
	if batch.Unreadable > 0 && len(batch.IDs) == 0 {
		return fmt.Errorf("none of the %d reports could be read", batch.Unreadable)
	}
	stored, err := s.store.Marks(ctx, id, from, day(now))
	if err != nil {
		return err
	}
	var changed []Report
	for _, r := range batch.Reports {
		if mark, ok := stored[r.SourceID]; !ok || mark.Removed || mark.Hash != r.Hash() {
			r.CollectedAt = now
			changed = append(changed, r)
		}
	}
	if err := s.store.Save(ctx, changed); err != nil {
		return err
	}
	// An empty or partly unreadable answer can't say that a report is gone.
	if batch.Unreadable > 0 || len(batch.IDs) == 0 {
		return nil
	}
	for _, seen := range batch.IDs {
		delete(stored, seen)
	}
	var gone []string
	for sourceID, mark := range stored {
		// It isn't known whether the source gives all of the first day. If it doesn't, a report from that day
		// would be hidden for good, because no later collection reads the day again.
		if !mark.Removed && mark.ObservedOn > from {
			gone = append(gone, sourceID)
		}
	}
	if len(gone) == 0 {
		return nil
	}
	slices.Sort(gone)
	s.opts.Logger.Info("avalanche reports removed by their source are now hidden", "source", id, "count", len(gone))
	return s.store.MarkRemoved(ctx, id, gone, now)
}

// readOlder reads at most backfillRequests older months: the days of a gap first, then the backfill, which
// goes back from today. It writes down each one's end. A failure leaves the rest to the next collection. It
// never marks a report as removed: it reads each month once.
func (s *Service) readOlder(ctx context.Context, source Source, lease string, state State, now time.Time) {
	id := source.Info().ID
	for range backfillRequests {
		gap := state.GapTo != ""
		to, until := state.BackfilledTo, BackfillUntil
		if gap {
			to, until = state.GapTo, state.GapFrom
		} else if to == "" {
			to = day(now)
		}
		if to <= until {
			return
		}
		from, reports, err := s.readMonth(ctx, source, to, until, now)
		if err != nil {
			s.opts.Logger.Error("avalanche backfill failed; the next collection tries again", "source", id, "to", to, "gap", gap, "error", err)
			return
		}
		if !s.update(id, lease, func(stored *State) {
			switch {
			case !gap:
				stored.BackfilledTo = from
			case from <= until:
				stored.GapFrom, stored.GapTo = "", ""
			default:
				stored.GapTo = from
			}
			state = *stored
		}) {
			return
		}
		s.opts.Logger.Info("avalanche backfill", "source", id, "from", from, "to", to, "gap", gap, "reports", reports)
	}
}

// readMonth stores the reports of the 31 days that end on to, or of fewer when until is nearer. It returns
// the first day it read and how many reports it stored.
func (s *Service) readMonth(ctx context.Context, source Source, to, until string, now time.Time) (string, int, error) {
	last, err := time.Parse(time.DateOnly, to)
	if err != nil {
		return "", 0, errors.New("the stored backfill day is not a date")
	}
	from := max(day(last.AddDate(0, 0, -backfillDays)), until)
	batch, err := source.Collect(ctx, from, to)
	if err != nil {
		return "", 0, err
	}
	// Most likely Medi reads this older answer wrongly. Going past the month would lose it for good.
	if items := len(batch.IDs) + batch.Unreadable; items > 0 && len(batch.Reports) == 0 {
		return "", 0, fmt.Errorf("none of the %d reports could be used", items)
	}
	for i := range batch.Reports {
		batch.Reports[i].CollectedAt = now
	}
	return from, len(batch.Reports), s.store.Save(ctx, batch.Reports)
}
