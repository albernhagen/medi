package avalanchelog

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"medi/internal/readschedule"
)

const (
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
)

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

// named is a source of either kind.
type named interface{ Info() Info }

// CollectorOptions configures a Collector.
type CollectorOptions struct {
	Now    func() time.Time
	Logger *slog.Logger
	// Sources are read by days.
	Sources []Source
	// Paged is a source that is read page by page. Nil means there is none.
	Paged PagedSource
	// PagedOff asks Paged nothing, and only makes the lists of what is stored of it.
	PagedOff bool
	// Schedule is when each source is read, by its ID. Collect never asks one that isn't in it.
	Schedule map[string]readschedule.Entry
	// Sleep replaces the wait between two requests to Paged, for tests.
	Sleep func(ctx context.Context, d time.Duration) error
}

// Collector fills the store from the sources. Only the alerts job and tests have one: a read never collects
// (MEDI-913, ADR-0939).
type Collector struct {
	store Store
	opts  CollectorOptions
}

// NewCollector returns a Collector over a store.
func NewCollector(store Store, opts CollectorOptions) *Collector {
	if opts.Sleep == nil {
		opts.Sleep = sleep
	}
	opts.Logger = opts.Logger.With("component", "avalanche-log")
	return &Collector{store: store, opts: opts}
}

// Collect asks each source whose schedule says that a read is due, all at the same time, and returns when they
// are done. ctx ends them early. What goes wrong is in the log and in the store, and a later call goes on from
// there. For a source that isn't due it makes missing season lists, which asks only the store.
func (c *Collector) Collect(ctx context.Context) {
	c.each(ctx, func(id string, state State) bool {
		return c.opts.Schedule[id].Due(c.opts.Now(), state.memory())
	})
}

// CollectNow is Collect whatever the schedule says, for a person at a local stack. It doesn't ask a source that
// is off, refused Medi or is being read.
func (c *Collector) CollectNow(ctx context.Context) {
	c.each(ctx, func(string, State) bool { return true })
}

func (c *Collector) each(ctx context.Context, due func(id string, state State) bool) {
	var sources []named
	for _, source := range c.opts.Sources {
		sources = append(sources, source)
	}
	if c.opts.Paged != nil {
		sources = append(sources, c.opts.Paged)
	}
	var wg sync.WaitGroup
	for _, source := range sources {
		id := source.Info().ID
		wg.Go(func() {
			// A panic here would end the job. The lease runs out by itself.
			defer func() {
				if p := recover(); p != nil {
					c.opts.Logger.Error("avalanche collection panicked", "source", id, "panic", fmt.Sprint(p))
				}
			}()
			ctx, cancel := context.WithTimeout(ctx, runTimeout)
			defer cancel()
			if !c.collect(ctx, source, func(state State) bool { return due(id, state) }) {
				c.makeLists(ctx, id)
			}
		})
	}
	wg.Wait()
}

// memory is what the schedule goes by. A collection that failed in part doesn't count as a read.
func (s State) memory() readschedule.Memory {
	m := readschedule.Memory{ReadAt: s.CollectedAt, TriedAt: s.TriedAt, Tries: s.Tries}
	if !s.FailedAt.IsZero() {
		m.ReadAt = time.Time{}
	}
	return m
}

// unasked reports whether the source isn't asked at all until a person changes something: it is off, or it
// refused Medi.
func (c *Collector) unasked(source named, state State) bool {
	_, paged := source.(PagedSource)
	return (paged && c.opts.PagedOff) || !state.BlockedAt.IsZero()
}

// free reports whether no collection is running anywhere.
func (c *Collector) free(state *State) bool { return !c.opts.Now().Before(state.LeaseUntil) }

// claim takes the source's lease when take says so, and returns the state to go on from. take may change the
// state. When a collection before this one stopped while it wrote reports, every list of the source is made
// again. One that stopped at another time left lists and reports the same, and starting over for it might never
// reach the oldest season.
func (c *Collector) claim(ctx context.Context, id, lease string, take func(*State) bool) (State, bool) {
	var before State
	claimed := false
	err := c.store.UpdateState(ctx, id, func(state State) (State, bool) {
		if claimed = take(&state); claimed {
			if state.Writing {
				state.IndexVersion, state.Writing = "", false
			}
			before = state
			state.Lease, state.LeaseUntil = lease, c.opts.Now().Add(leaseFor)
		}
		return state, claimed
	})
	if err != nil {
		c.opts.Logger.Error("avalanche collection could not start", "source", id, "error", err)
		return State{}, false
	}
	return before, claimed
}

// makeLists makes more of a source's lists, when some are missing or in doubt. It reads only the store.
func (c *Collector) makeLists(ctx context.Context, id string) {
	lease := rand.Text()
	before, claimed := c.claim(ctx, id, lease, func(state *State) bool { return c.free(state) && (state.Writing || !indexed(*state, FirstSeason)) })
	if !claimed {
		return
	}
	c.indexSeasons(ctx, id, lease, before)
	c.update(id, lease, func(state *State) { state.LeaseUntil = time.Time{} })
}

// save writes reports, if there are any. state is the ID of the State the collection goes by.
func (c *Collector) save(ctx context.Context, state, lease string, reports []Report) error {
	if len(reports) == 0 {
		return nil
	}
	return c.write(state, lease, func() error { return c.store.Save(ctx, reports) })
}

// markRemoved hides a source's reports, if there are any.
func (c *Collector) markRemoved(ctx context.Context, source, state, lease string, sourceIDs []string, at time.Time) error {
	if len(sourceIDs) == 0 {
		return nil
	}
	return c.write(state, lease, func() error { return c.store.MarkRemoved(ctx, source, sourceIDs, at) })
}

// write makes one change to reports and their lists, and has State.Writing say so while it runs. When it
// fails, the lists may hold what the stored reports don't, and the source may never give those reports again,
// so every list of the source is made again.
func (c *Collector) write(id, lease string, change func() error) error {
	if !c.update(id, lease, func(state *State) { state.Writing = true }) {
		return errNoPlace
	}
	err := change()
	c.update(id, lease, func(state *State) {
		state.Writing = false
		if err != nil {
			state.IndexVersion = ""
		}
	})
	return err
}

// collect is one collection, when due allows it: the newest reports again, then some older ones, of a gap first.
// It reports whether it started. A start counts as a try, however it ends.
func (c *Collector) collect(ctx context.Context, source named, due func(State) bool) bool {
	id := source.Info().ID
	logger := c.opts.Logger.With("source", id)
	started := c.opts.Now()
	lease := rand.Text()

	before, claimed := c.claim(ctx, id, lease, func(state *State) bool {
		if !c.free(state) || c.unasked(source, *state) || !due(*state) {
			return false
		}
		tried := c.opts.Schedule[id].Tried(started, state.memory())
		state.TriedAt, state.Tries = tried.TriedAt, tried.Tries
		// A failed one until the newest reports are in, so that a collection that is killed is tried again.
		state.FailedAt = started
		return true
	})
	if !claimed {
		return false
	}

	// First, so that a slow source can't keep it from being done.
	c.indexSeasons(ctx, id, lease, before)

	var err error
	switch source := source.(type) {
	case Source:
		err = c.collectDays(ctx, source, lease, started)
	case PagedSource:
		err = c.collectPaged(ctx, source, lease, before, started)
	}
	switch {
	case errors.Is(err, ErrBlocked):
		c.block(id, err)
	case err != nil:
		logger.Error("avalanche collection failed; serving what is stored", "try", before.Tries, "error", err)
		c.update(id, lease, func(state *State) { state.FailedAt, state.LeaseUntil = c.opts.Now(), time.Time{} })
	default:
		logger.Info("avalanche collection done", "try", before.Tries)
		c.update(id, lease, func(state *State) { state.LeaseUntil = time.Time{} })
	}
	return true
}

// collectDays reads a source's last days again, then some older months.
func (c *Collector) collectDays(ctx context.Context, source Source, lease string, started time.Time) error {
	if err := c.collectRecent(ctx, source, lease, started); err != nil {
		return err
	}
	var state State
	if c.update(source.Info().ID, lease, func(stored *State) {
		*stored = stored.collected(started)
		state = *stored
	}) {
		c.readOlder(ctx, source, lease, state, started)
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
func (c *Collector) update(id, lease string, change func(*State)) bool {
	ctx, cancel := context.WithTimeout(context.Background(), stateTimeout)
	defer cancel()
	changed := false
	err := c.store.UpdateState(ctx, id, func(state State) (State, bool) {
		if changed = state.Lease == lease; changed {
			change(&state)
		}
		return state, changed
	})
	if err != nil {
		c.opts.Logger.Error("avalanche collection state could not be saved", "source", id, "error", err)
		return false
	}
	return changed
}

// changed returns the reports that are not stored as they are now, marked as collected at a time.
func changed(reports []Report, stored map[string]Mark, now time.Time) []Report {
	var out []Report
	for _, r := range reports {
		if mark, ok := stored[r.SourceID]; !ok || mark.Removed || mark.Hash != r.Hash() {
			r.CollectedAt = now
			out = append(out, r)
		}
	}
	return out
}

// collectRecent reads the last days again, writes what changed, and marks as removed what the source no
// longer has.
func (c *Collector) collectRecent(ctx context.Context, source Source, lease string, now time.Time) error {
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
	stored, err := c.store.Marks(ctx, id, from, day(now))
	if err != nil {
		return err
	}
	if err := c.save(ctx, id, lease, changed(batch.Reports, stored, now)); err != nil {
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
	c.opts.Logger.Info("avalanche reports removed by their source are now hidden", "source", id, "count", len(gone))
	return c.markRemoved(ctx, id, id, lease, gone, now)
}

// readOlder reads at most backfillRequests older months: the days of a gap first, then the backfill, which
// goes back from today. It writes down each one's end. A failure leaves the rest to the next collection. It
// never marks a report as removed: it reads each month once.
func (c *Collector) readOlder(ctx context.Context, source Source, lease string, state State, now time.Time) {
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
		from, reports, err := c.readMonth(ctx, source, lease, to, until, now)
		if err != nil {
			c.opts.Logger.Error("avalanche backfill failed; the next collection tries again", "source", id, "to", to, "gap", gap, "error", err)
			return
		}
		if !c.update(id, lease, func(stored *State) {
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
		c.opts.Logger.Info("avalanche backfill", "source", id, "from", from, "to", to, "gap", gap, "reports", reports)
	}
}

// readMonth stores the reports of the 31 days that end on to, or of fewer when until is nearer. It returns
// the first day it read and how many reports it stored.
func (c *Collector) readMonth(ctx context.Context, source Source, lease, to, until string, now time.Time) (string, int, error) {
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
	return from, len(batch.Reports), c.save(ctx, source.Info().ID, lease, batch.Reports)
}
