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

	"medi/internal/ttlcache"
)

const (
	// RadiusKm is how far from the point a report may be.
	RadiusKm = 50
	// freshFor is how old a source's last collection may be before a read collects again.
	freshFor = 30 * time.Minute
	// retryAfter is how long after a failure a read tries the source again.
	retryAfter = time.Minute
	// pagedEvery is the least time between the starts of two collections from a PagedSource, also when the
	// first one failed or its process died.
	pagedEvery = freshFor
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
	// Signs turns the codes of a stored report's Instability into Medi's signs of instability. It is asked when
	// a report is read, so that reports stored before Medi had such signs have them too.
	Signs(instability []string) []Sign
}

// State is what the store remembers about a source. A PagedSource has a second one, for the place in its field
// reports (reportsState).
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
	// GapPage, GapSince and the Backfill fields below are the place of a PagedSource, whose history is read
	// by page. GapPage is the last page read of a gap, 0 when there is none, and GapSince when the
	// collection that left the gap started. GapTo is then the oldest day read of it, and GapFrom is empty.
	GapPage  int
	GapSince time.Time
	// GapEmptyAt is when the gap was first found to have an empty page after GapPage, zero once a page there
	// has reports.
	GapEmptyAt time.Time
	// BackfillPage is the last page the backfill read, 0 before the first. BackfillEmptyAt is when that page
	// was first found empty, and BackfillDoneAt when the history had been read to its end.
	BackfillPage    int
	BackfillEmptyAt time.Time
	BackfillDoneAt  time.Time
	// BlockedAt is when the source refused Medi. Nothing is asked of it, for either list of a PagedSource,
	// until a person clears this (docs/runbooks/caic-readers.md).
	BlockedAt time.Time
	// IndexedTo is the oldest season whose prepared list was made from every stored report, and IndexVersion
	// the indexVersion it was made with, empty when none was (indexSeasons).
	IndexedTo    int
	IndexVersion string
	// Writing is true while reports and their lists are being written. When a collection stops in between, it
	// stays true, and the two may differ.
	Writing bool
	// Lease names the collection that is running, until LeaseUntil.
	Lease      string
	LeaseUntil time.Time
}

// Mark is what the store knows of a report without reading it whole.
type Mark struct {
	ObservedOn string
	Hash       string
	Removed    bool
	// CollectedAt is when Medi last wrote it.
	CollectedAt time.Time
}

// Store keeps the reports, a prepared list of each season's avalanches, and each source's state.
type Store interface {
	// State returns the source's state, zero when there is none.
	State(ctx context.Context, source string) (State, error)
	// UpdateState changes the source's state in a transaction, or leaves it when change returns false. change
	// may run more than once.
	UpdateState(ctx context.Context, source string, change func(State) (State, bool)) error
	// Near returns the reports of every source from one day to another, both included. It returns every one
	// in the box and may return others close to it, removed ones too, but never one that access doesn't allow.
	Near(ctx context.Context, box Box, from, to string, access Access) ([]Report, error)
	// Marks returns the mark of each of a source's reports from one day to another, both included, by the
	// source's ID.
	Marks(ctx context.Context, source, from, to string) (map[string]Mark, error)
	// MarksOf returns the marks of a source's reports with these IDs, by ID. One that isn't stored has none.
	MarksOf(ctx context.Context, source string, sourceIDs []string) (map[string]Mark, error)
	// Season returns a source's prepared list for a season, in no order: each report's Entry. It is empty for a
	// source that access doesn't allow. whole is false when the list was too long to keep every report.
	Season(ctx context.Context, source string, season int, access Access) (entries []SeasonEntry, whole bool, err error)
	// IndexSeason makes a season's list again from the stored reports, and returns how many it read.
	IndexSeason(ctx context.Context, source string, season int) (int, error)
	// Details returns the links and texts of a source's reports with these IDs, by ID. One that isn't stored,
	// is hidden, or that access doesn't allow has none.
	Details(ctx context.Context, source string, sourceIDs []string, access Access) (map[string]Detail, error)
	// Save writes the reports, replacing any with the same source and ID, and their entries in the seasons'
	// lists.
	Save(ctx context.Context, reports []Report) error
	// MarkRemoved sets RemovedAt on a source's reports and takes them out of the seasons' lists.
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
	// Paged is a source that is read page by page. Nil means its reports are never served or collected.
	Paged PagedSource
	// PagedOff serves what is stored of Paged and asks the source nothing.
	PagedOff bool
	// Sleep replaces the wait between two requests to Paged, for tests.
	Sleep func(ctx context.Context, d time.Duration) error
}

// Service answers what was reported near a point.
type Service struct {
	store   Store
	sources []Source
	opts    Options

	mu sync.Mutex
	// running holds one channel for each source being collected by this process, closed when it is done.
	running map[string]chan struct{}

	// maps holds the last map answers, and mapSlots has room for as many as may be made at once.
	maps     *ttlcache.Cache[MapAnswer]
	mapSlots chan struct{}
}

// NewService returns a Service over a store and the sources that fill it.
func NewService(store Store, sources []Source, opts Options) *Service {
	if opts.Wait <= 0 {
		opts.Wait = defaultWait
	}
	if opts.Sleep == nil {
		opts.Sleep = sleep
	}
	opts.Logger = opts.Logger.With("component", "avalanche-log")
	return &Service{store: store, sources: sources, opts: opts, running: map[string]chan struct{}{},
		maps: ttlcache.New[MapAnswer](mapAnswers), mapSlots: make(chan struct{}, mapReaders)}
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

// named is a source of either kind.
type named interface{ Info() Info }

// Near returns the reports within RadiusKm of a point, dated from days ago to today (UTC). It first
// collects each source whose last collection is older than 30 minutes, whoever asks, and waits for that at
// most 10 seconds in all. An error means the store failed; a source that fails only shows in its credit.
// Without access to a source, the answer is the same as if it had no reports and didn't exist. A field report
// holds its avalanches, also when the source publishes those apart.
func (s *Service) Near(ctx context.Context, latitude, longitude float64, days int, access Access) (Found, error) {
	return s.NearWithin(ctx, latitude, longitude, days, access, nil)
}

// NearWithin is Near with only the records keep accepts; nil accepts all. Each is asked about on its own, by
// its own day and distance, before the avalanches are put into their field reports. So an avalanche within a
// caller's limits stays, listed by itself, when its field report is outside them.
func (s *Service) NearWithin(ctx context.Context, latitude, longitude float64, days int, access Access, keep func(Nearby) bool) (Found, error) {
	found := Found{Reports: []Nearby{}}
	from := day(s.opts.Now().UTC().AddDate(0, 0, -days))
	point := Box{MinLatitude: latitude, MaxLatitude: latitude, MinLongitude: longitude, MaxLongitude: longitude}
	var err error
	found.Credits, access, err = s.current(ctx, point, access, func(state State) string { return s.status(state, from) })
	if err != nil {
		return Found{}, err
	}
	if math.Abs(latitude) > maxLatitude {
		return found, nil
	}
	if found.Credits, err = s.withFieldReports(ctx, found.Credits, from); err != nil {
		return Found{}, err
	}
	if found.Reports, err = s.within(ctx, latitude, longitude, from, access, keep); err != nil {
		return Found{}, err
	}
	slices.SortFunc(found.Reports, newestFirst)
	pages := map[string]string{}
	for _, credit := range found.Credits {
		pages[credit.ID] = credit.URL
	}
	found.Reports = link(found.Reports, pages)
	for i, r := range found.Reports {
		for _, source := range s.sources {
			if source.Info().ID == r.Source {
				found.Reports[i].Signs = source.Signs(r.Instability)
			}
		}
	}
	return found, nil
}

// within reads the stored records within RadiusKm of a point, from a day to today, that access allows, that
// weren't removed and that keep accepts; nil accepts all. They are in no order.
func (s *Service) within(ctx context.Context, latitude, longitude float64, from string, access Access, keep func(Nearby) bool) ([]Nearby, error) {
	stored, err := s.store.Near(ctx, boxAround(latitude, longitude, RadiusKm), from, day(s.opts.Now()), access)
	if err != nil {
		return nil, fmt.Errorf("avalanche log reports: %w", err)
	}
	out := []Nearby{}
	for _, r := range stored {
		near := Nearby{Report: r, DistanceKm: DistanceKm(latitude, longitude, r.Latitude, r.Longitude)}
		if r.RemovedAt.IsZero() && near.DistanceKm <= RadiusKm && (keep == nil || keep(near)) {
			out = append(out, near)
		}
	}
	return out, nil
}

// withFieldReports has the credit of a PagedSource speak for both of its lists: it is ok only when both are, and
// as old as the older one. It stays failed while the avalanches were never read.
func (s *Service) withFieldReports(ctx context.Context, credits []Credit, from string) ([]Credit, error) {
	for i, credit := range credits {
		if s.opts.Paged == nil || credit.ID != s.opts.Paged.Info().ID {
			continue
		}
		state, err := s.store.State(ctx, reportsState(credit.ID))
		if err != nil {
			return nil, fmt.Errorf("avalanche log state: %w", err)
		}
		if credit.Status == StatusOK && s.status(state, from) != StatusOK {
			credits[i].Status = StatusStale
		}
		if at := state.CollectedAt; !at.IsZero() && at.Before(credit.CollectedAt) {
			credits[i].CollectedAt = at
		}
	}
	return credits, nil
}

// current collects the sources of a box whose last collection is too old, whoever asks, and returns the
// credits of those that access allows, with the status each one's state gives. The access it returns is the
// one to read the store with: it leaves out a source that isn't credited here.
func (s *Service) current(ctx context.Context, box Box, access Access, status func(State) string) ([]Credit, Access, error) {
	sources := make([]named, 0, len(s.sources)+1)
	for _, source := range s.sources {
		sources = append(sources, source)
	}
	if s.opts.Paged != nil && s.opts.Paged.Covers(box) {
		sources = append(sources, s.opts.Paged)
	} else {
		// No credit here, so no report either.
		access = Access{}
	}
	var credits []Credit
	states, errs := s.refreshed(ctx, sources)
	for i, source := range sources {
		info := source.Info()
		if !access.Allows(info.ID) {
			if errs[i] != nil {
				s.opts.Logger.Error("avalanche log state of a source this answer leaves out could not be read", "source", info.ID, "error", errs[i])
			}
			continue
		}
		if errs[i] != nil {
			return nil, Access{}, fmt.Errorf("avalanche log state: %w", errs[i])
		}
		credits = append(credits, Credit{Info: info, Status: status(states[i]), CollectedAt: states[i].CollectedAt})
	}
	return credits, access, nil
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
	// A PagedSource's backfill says when it is done. The other kind's ends on BackfillUntil.
	if !state.BackfillDoneAt.IsZero() || (state.BackfillPage == 0 && state.BackfilledTo == BackfillUntil) {
		return false
	}
	oldest := state.BackfilledTo
	if oldest == "" {
		oldest = recentFrom(state.CollectedAt)
	}
	return !s.opts.RecentOnly && oldest > from
}

// due reports whether a collection may start: the last is too old, none is running anywhere, and the last
// failure is a minute past, or pagedEvery for a PagedSource. Never for a source that blocked Medi.
func (s *Service) due(source named, state State) bool {
	now, retry, free := s.opts.Now(), retryAfter, state.LeaseUntil
	if _, paged := source.(PagedSource); paged {
		// A lease nobody gave back is from a collection that died, leaseFor after its start.
		retry, free = pagedEvery, free.Add(pagedEvery-leaseFor)
	}
	return state.BlockedAt.IsZero() && !s.fresh(state) && !now.Before(free) && (state.FailedAt.IsZero() || now.Sub(state.FailedAt) >= retry)
}

// unasked reports whether the source isn't asked at all until a person changes something: it is off, or it
// refused Medi.
func (s *Service) unasked(source named, state State) bool {
	_, paged := source.(PagedSource)
	return (paged && s.opts.PagedOff) || !state.BlockedAt.IsZero()
}

// listsDue reports whether a run that only makes lists may start: some are missing or in doubt, nothing holds
// the lease, and the last such run that left some missing started at least freshFor ago.
func (s *Service) listsDue(state State) bool {
	return !s.opts.RecentOnly && (state.Writing || !indexed(state, FirstSeason)) &&
		!s.opts.Now().Before(state.LeaseUntil.Add(freshFor-leaseFor))
}

// refreshed returns each source's state after its collection, when one was due, or after more of its lists
// were made, when it isn't asked. They run at the same time, so the wait is one wait.
func (s *Service) refreshed(ctx context.Context, sources []named) ([]State, []error) {
	states, errs := make([]State, len(sources)), make([]error, len(sources))
	running := make([]<-chan struct{}, len(sources))
	for i, source := range sources {
		states[i], errs[i] = s.store.State(ctx, source.Info().ID)
		switch {
		case errs[i] != nil:
		case s.unasked(source, states[i]):
			running[i] = s.collecting(source, s.listsDue(states[i]), s.makeLists)
		case !s.fresh(states[i]):
			running[i] = s.collecting(source, s.due(source, states[i]), s.collect)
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
		states[i], errs[i] = s.store.State(ctx, sources[i].Info().ID)
	}
	return states, errs
}

// collecting returns the channel of this process's running collection, starting run when start is true. Nil
// when there is none. The run doesn't end with the read that started it.
func (s *Service) collecting(source named, start bool, run func(named)) <-chan struct{} {
	id := source.Info().ID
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
		run(source)
	}()
	return done
}

// claim takes the source's lease when due says so, and returns the state to go on from. When a collection
// before this one stopped while it wrote reports, every list of the source is made again. One that stopped at
// another time left lists and reports the same, and starting over for it might never reach the oldest season.
func (s *Service) claim(ctx context.Context, id, lease string, due func(State) bool) (State, bool) {
	var before State
	claimed := false
	err := s.store.UpdateState(ctx, id, func(state State) (State, bool) {
		if claimed = due(state); claimed {
			if state.Writing {
				state.IndexVersion, state.Writing = "", false
			}
			before = state
			state.Lease, state.LeaseUntil = lease, s.opts.Now().Add(leaseFor)
		}
		return state, claimed
	})
	if err != nil {
		s.opts.Logger.Error("avalanche collection could not start", "source", id, "error", err)
		return State{}, false
	}
	return before, claimed
}

// makeLists makes more of the lists of a source that isn't asked. It reads only the store.
func (s *Service) makeLists(source named) {
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	id := source.Info().ID
	lease := rand.Text()
	before, claimed := s.claim(ctx, id, lease, func(state State) bool { return s.unasked(source, state) && s.listsDue(state) })
	if !claimed {
		return
	}
	s.indexSeasons(ctx, id, lease, before)
	s.update(id, lease, func(state *State) {
		state.Lease = ""
		// Kept while some are missing, so that the next run starts freshFor after this one, also after a failure.
		if indexed(*state, FirstSeason) {
			state.LeaseUntil = time.Time{}
		}
	})
}

// save writes reports, if there are any. state is the ID of the State the collection goes by.
func (s *Service) save(ctx context.Context, state, lease string, reports []Report) error {
	if len(reports) == 0 {
		return nil
	}
	return s.write(state, lease, func() error { return s.store.Save(ctx, reports) })
}

// markRemoved hides a source's reports, if there are any.
func (s *Service) markRemoved(ctx context.Context, source, state, lease string, sourceIDs []string, at time.Time) error {
	if len(sourceIDs) == 0 {
		return nil
	}
	return s.write(state, lease, func() error { return s.store.MarkRemoved(ctx, source, sourceIDs, at) })
}

// write makes one change to reports and their lists, and has State.Writing say so while it runs. When it
// fails, the lists may hold what the stored reports don't, and the source may never give those reports again,
// so every list of the source is made again.
func (s *Service) write(id, lease string, change func() error) error {
	if !s.update(id, lease, func(state *State) { state.Writing = true }) {
		return errNoPlace
	}
	err := change()
	s.update(id, lease, func(state *State) {
		state.Writing = false
		if err != nil {
			state.IndexVersion = ""
		}
	})
	return err
}

// collect is one collection: the newest reports again, then some older ones, of a gap first.
func (s *Service) collect(source named) {
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	id := source.Info().ID
	logger := s.opts.Logger.With("source", id)
	started := s.opts.Now()
	lease := rand.Text()

	before, claimed := s.claim(ctx, id, lease, func(state State) bool { return s.due(source, state) })
	if !claimed {
		return
	}

	// First, so that a slow source can't keep it from being done.
	if !s.opts.RecentOnly {
		s.indexSeasons(ctx, id, lease, before)
	}

	var err error
	switch source := source.(type) {
	case Source:
		err = s.collectDays(ctx, source, lease, started)
	case PagedSource:
		err = s.collectPaged(ctx, source, lease, before, started)
	}
	switch {
	case errors.Is(err, ErrBlocked):
		s.block(id, err)
	case err != nil:
		logger.Error("avalanche collection failed; serving what is stored", "error", err)
		s.update(id, lease, func(state *State) { state.FailedAt, state.LeaseUntil = s.opts.Now(), time.Time{} })
	default:
		s.update(id, lease, func(state *State) { state.LeaseUntil = time.Time{} })
	}
}

// collectDays reads a source's last days again, then some older months.
func (s *Service) collectDays(ctx context.Context, source Source, lease string, started time.Time) error {
	if err := s.collectRecent(ctx, source, lease, started); err != nil {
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
func (s *Service) collectRecent(ctx context.Context, source Source, lease string, now time.Time) error {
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
	if err := s.save(ctx, id, lease, changed(batch.Reports, stored, now)); err != nil {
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
	return s.markRemoved(ctx, id, id, lease, gone, now)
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
		from, reports, err := s.readMonth(ctx, source, lease, to, until, now)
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
func (s *Service) readMonth(ctx context.Context, source Source, lease, to, until string, now time.Time) (string, int, error) {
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
	return from, len(batch.Reports), s.save(ctx, source.Info().ID, lease, batch.Reports)
}
