package avalanchelog

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"time"

	"medi/internal/ttlcache"
)

const (
	// RadiusKm is how far from the point a report may be.
	RadiusKm = 50
	// FreshFor is how old a source's last collection may be for its status to be ok: a day, and the two hours in
	// which the next day's tries are made.
	FreshFor = 26 * time.Hour
	// maxLatitude is the farthest north or south a read looks. Longitudes close up near the poles, and no
	// source reaches there.
	maxLatitude = 85
)

// Statuses of a source in an answer.
const (
	// StatusOK means the source was read in the last 26 hours, for all the days asked for.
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

// Publisher is what serving a source's stored reports needs to know of it. It has no way to ask the source for
// anything.
type Publisher struct {
	Info
	// Covers reports whether a box is so near the source's area that it may hold its reports, or that they may be
	// within RadiusKm of a point. Nil means any box.
	Covers func(Box) bool
	// Signs turns the codes of a stored report's Instability into Medi's signs of instability. It is asked when a
	// report is read, so that reports stored before Medi had such signs have them too. Nil means that the stored
	// reports have their signs.
	Signs func(instability []string) []Sign
	// TwoLists is true for a PagedSource, whose field reports have a State of their own.
	TwoLists bool
}

// State is what the store remembers about a source. A PagedSource has a second one, for the place in its field
// reports (reportsState).
type State struct {
	// CollectedAt is when the last successful collection started; zero when there was none.
	CollectedAt time.Time
	// FailedAt is when the last collection failed, or started if it hasn't read the newest reports yet or was
	// killed before that; zero when it read them.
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
	// TriedAt is when the last collection started, and Tries how many had started by then that day, itself
	// included. The day is the schedule's (readschedule.Entry).
	TriedAt time.Time
	Tries   int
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
}

// Service answers what was reported, from the store alone. A Collector fills that.
type Service struct {
	store      Store
	publishers []Publisher
	opts       Options

	// maps holds the last map answers, and mapSlots has room for as many as may be made at once.
	maps     *ttlcache.Cache[MapAnswer]
	mapSlots chan struct{}
}

// NewService returns a Service over a store and the publishers whose reports it may serve.
func NewService(store Store, publishers []Publisher, opts Options) *Service {
	opts.Logger = opts.Logger.With("component", "avalanche-log")
	return &Service{store: store, publishers: publishers, opts: opts,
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

// Near returns the reports within RadiusKm of a point, dated from days ago to today (UTC). It asks
// no source: a credit says when each was last read. An error means the store failed.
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
	found.Credits, access, err = s.credits(ctx, point, access, func(state State) string { return s.status(state, from) })
	if err != nil {
		return Found{}, err
	}
	if math.Abs(latitude) > maxLatitude {
		return found, nil
	}
	if found.Credits, err = s.withFieldReports(ctx, found.Credits, from); err != nil {
		return Found{}, err
	}
	stored, err := s.store.Near(ctx, boxAround(latitude, longitude, RadiusKm), from, day(s.opts.Now()), access)
	if err != nil {
		return Found{}, fmt.Errorf("avalanche log reports: %w", err)
	}
	for _, r := range stored {
		km := DistanceKm(latitude, longitude, r.Latitude, r.Longitude)
		near := Nearby{Report: r, DistanceKm: km}
		if r.RemovedAt.IsZero() && km <= RadiusKm && (keep == nil || keep(near)) {
			found.Reports = append(found.Reports, near)
		}
	}
	slices.SortFunc(found.Reports, newestFirst)
	pages := map[string]string{}
	for _, credit := range found.Credits {
		pages[credit.ID] = credit.URL
	}
	found.Reports = link(found.Reports, pages)
	for i, r := range found.Reports {
		for _, p := range s.publishers {
			if p.ID == r.Source && p.Signs != nil {
				found.Reports[i].Signs = p.Signs(r.Instability)
			}
		}
	}
	return found, nil
}

// withFieldReports has the credit of a source with two lists speak for both: it is ok only when both are, and as
// old as the older one. It stays failed while the avalanches were never read.
func (s *Service) withFieldReports(ctx context.Context, credits []Credit, from string) ([]Credit, error) {
	for i, credit := range credits {
		if !slices.ContainsFunc(s.publishers, func(p Publisher) bool { return p.ID == credit.ID && p.TwoLists }) {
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

// credits returns the credits of the sources that access allows and that may have reports in a box, with the
// status each one's state gives. The access it returns is the one to read the store with: it leaves out a source
// that isn't credited here.
func (s *Service) credits(ctx context.Context, box Box, access Access, status func(State) string) ([]Credit, Access, error) {
	var credits []Credit
	var credited Access
	for _, p := range s.publishers {
		if !access.Allows(p.ID) || (p.Covers != nil && !p.Covers(box)) {
			continue
		}
		state, err := s.store.State(ctx, p.ID)
		if err != nil {
			return nil, Access{}, fmt.Errorf("avalanche log state: %w", err)
		}
		credited.CAIC = credited.CAIC || p.ID == CAIC
		credits = append(credits, Credit{Info: p.Info, Status: status(state), CollectedAt: state.CollectedAt})
	}
	return credits, credited, nil
}

func (s *Service) fresh(state State) bool {
	return !state.CollectedAt.IsZero() && s.opts.Now().Sub(state.CollectedAt) <= FreshFor
}

// status is the source's status for an answer that starts on a day.
func (s *Service) status(state State, from string) string {
	switch {
	case state.CollectedAt.IsZero():
		return StatusFailed
	case s.fresh(state) && !unread(state, from):
		return StatusOK
	default:
		return StatusStale
	}
}

// unread reports whether some days from a day on are still in a gap or ahead of the backfill.
func unread(state State, from string) bool {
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
	return oldest > from
}
