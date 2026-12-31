package avalanchelog

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// RadiusKm is how far from a point a report may be.
	RadiusKm = 50
	// MaxDays is the longest span a caller may ask for.
	MaxDays = 30
	// RecentDays is how many days back each collection reads again.
	RecentDays = 7
	// MonthDays is the longest span asked of a source at once: Avalanche Canada refuses more than 31 days.
	MonthDays = 31
	// BackfillStart is the oldest day collected.
	BackfillStart = "2016-01-01"
	// FreshFor is how old the last collection may be before a read runs another.
	FreshFor = 30 * time.Minute

	// monthsPerRun caps the spans of older days one run fetches, a gap's and the older months' together.
	monthsPerRun = 2
	// retryAfter is how long after a failed collection the next may start.
	retryAfter = time.Minute
	// leaseFor is how long one run keeps its turn. It outlasts runTimeout plus one source call, so two
	// runs never overlap.
	leaseFor   = 2 * time.Minute
	runTimeout = 90 * time.Second
	// readTimeout bounds one read of the store.
	readTimeout = 20 * time.Second

	earthRadiusKm = 6371.0
	kmPerMile     = 1.609344
)

// Status is how current one source's records are.
type Status string

// The statuses: ok within FreshFor of the last collection that worked, stale after it, failed when none
// has ever worked.
const (
	StatusOK     Status = "ok"
	StatusStale  Status = "stale"
	StatusFailed Status = "failed"
)

// SourceStatus is one source with how current it is.
type SourceStatus struct {
	Source
	Status Status
	// CollectedAt is when it was last collected; zero when it never was.
	CollectedAt time.Time
}

// Nearby is a report with its distance from the asked point.
type Nearby struct {
	Report
	DistanceKm float64
}

// DistanceMiles is the distance to 0.1 mile.
func (n Nearby) DistanceMiles() float64 { return math.Round(n.DistanceKm/kmPerMile*10) / 10 }

// Activity is what is stored near a point: every report within RadiusKm, newest first, and the sources.
type Activity struct {
	Reports []Nearby
	Sources []SourceStatus
}

// Service answers from the store and keeps it up to date.
type Service struct {
	store   Store
	sources []*collecting
	now     func() time.Time
	logger  *slog.Logger
	// backfills counts the runs still fetching older months.
	backfills sync.WaitGroup
}

// collecting is one source and this process's copy of its newest reports.
type collecting struct {
	collector Collector
	source    Source
	// turn lets one request in this process collect while the others wait for it.
	turn sync.Mutex

	mu sync.Mutex
	// The copy: every report from the day from on, as of revision.
	loaded   bool
	revision int
	from     string
	reports  []Report
}

// NewService returns a Service over a store and one collector a source.
func NewService(logger *slog.Logger, store Store, now func() time.Time, collectors ...Collector) *Service {
	s := &Service{store: store, now: now, logger: logger.With("component", "avalanche-log")}
	for _, c := range collectors {
		s.sources = append(s.sources, &collecting{collector: c, source: c.Source()})
	}
	return s
}

// Wait returns once no run is fetching older months.
func (s *Service) Wait() { s.backfills.Wait() }

// Near returns the reports within RadiusKm of a point from the last days days (at most MaxDays), newest
// first. When a source's last collection is older than FreshFor it collects first; if that fails, the
// stored reports are served and the source is stale. An error is bad input or a store that can't be read.
func (s *Service) Near(ctx context.Context, latitude, longitude float64, days int) (*Activity, error) {
	if math.IsNaN(latitude) || latitude < -90 || latitude > 90 {
		return nil, ErrInvalidLatitude
	}
	if math.IsNaN(longitude) || longitude < -180 || longitude > 180 {
		return nil, ErrInvalidLongitude
	}
	if days < 1 || days > MaxDays {
		return nil, fmt.Errorf("invalid days: must be 1 to %d", MaxDays)
	}
	now := s.now().UTC()
	from, today := daysBefore(now, days), now.Format(time.DateOnly)
	out := &Activity{Reports: []Nearby{}}
	for _, c := range s.sources {
		state, err := s.upToDate(ctx, c, now)
		if err != nil {
			return nil, fmt.Errorf("read the avalanche store: %w", err)
		}
		reports, err := s.reportsSince(ctx, c, state, from, now)
		if err != nil {
			return nil, fmt.Errorf("read the avalanche store: %w", err)
		}
		for _, r := range reports {
			if !r.RemovedAt.IsZero() || r.Date < from || r.Date > today {
				continue
			}
			if km := DistanceKm(latitude, longitude, r.Latitude, r.Longitude); km <= RadiusKm {
				out.Reports = append(out.Reports, Nearby{Report: r, DistanceKm: km})
			}
		}
		out.Sources = append(out.Sources, SourceStatus{Source: c.source, Status: status(state, now), CollectedAt: state.CollectedAt})
	}
	slices.SortStableFunc(out.Reports, func(a, b Nearby) int {
		return cmp.Or(
			strings.Compare(b.Date, a.Date),
			b.SubmittedAt.Compare(a.SubmittedAt),
			strings.Compare(a.Source, b.Source),
			strings.Compare(a.SourceID, b.SourceID),
		)
	})
	return out, nil
}

func status(state State, now time.Time) Status {
	switch {
	case state.CollectedAt.IsZero():
		return StatusFailed
	case now.Sub(state.CollectedAt) > FreshFor:
		return StatusStale
	default:
		return StatusOK
	}
}

// due reports whether a collection should start: the last that worked is older than FreshFor, no other
// run has the turn, and the last try is at least retryAfter ago.
func due(state State, now time.Time) bool {
	return now.Sub(state.CollectedAt) > FreshFor && !now.Before(state.LeaseUntil) && now.Sub(state.TriedAt) >= retryAfter
}

// upToDate returns the source's state, after a collection when one is due. Requests that meet wait for
// the same collection. A failed collection is logged, and the state returned stays old.
func (s *Service) upToDate(ctx context.Context, c *collecting, now time.Time) (State, error) {
	readCtx, cancelRead := context.WithTimeout(ctx, readTimeout)
	defer cancelRead()
	state, err := s.store.State(readCtx, c.source.ID)
	if err != nil || status(state, now) == StatusOK {
		return state, err
	}
	c.turn.Lock()
	defer c.turn.Unlock()
	// The caller may leave; the collection still finishes for the next one.
	runCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), runTimeout)
	claimed, mine, err := s.store.Claim(runCtx, c.source.ID, now, now.Add(leaseFor), func(st State) bool { return due(st, now) })
	if err != nil {
		cancel()
		s.logger.Warn("failed to take the turn to collect avalanche reports", "source", c.source.ID, "error", err)
		return state, nil
	}
	state = claimed
	if !mine {
		cancel()
		return state, nil
	}
	collected, err := s.collectRecent(runCtx, c, state, now)
	if err != nil {
		s.logger.Error("failed to collect avalanche reports; serving what is stored", "source", c.source.ID, "error", err)
		state.LeaseUntil = time.Time{}
		s.save(runCtx, c, state)
		cancel()
		return state, nil
	}
	// Older months come after the answer: they can take longer than a page waits.
	s.backfills.Go(func() {
		defer cancel()
		s.backfill(runCtx, c, collected, now)
	})
	return collected, nil
}

// save stores the state. When it fails, the turn runs out by itself and the work is done again.
func (s *Service) save(ctx context.Context, c *collecting, state State) {
	if err := s.store.SaveState(ctx, c.source.ID, state); err != nil {
		s.logger.Warn("failed to save the avalanche collection state", "source", c.source.ID, "error", err)
	}
}

// collectRecent collects the last RecentDays, stores what changed, marks what the source no longer lists
// and returns the new state. After a longer quiet spell it goes back to the last collection, at most
// MaxDays; any days before that become the state's gap, which backfill fetches.
func (s *Service) collectRecent(ctx context.Context, c *collecting, state State, now time.Time) (State, error) {
	from, today := daysBefore(now, RecentDays), now.Format(time.DateOnly)
	if !state.CollectedAt.IsZero() {
		last := daysBefore(state.CollectedAt, 0)
		from = min(from, max(last, daysBefore(now, MaxDays)))
		if last < from {
			// A gap that isn't done yet grows to hold this one too; reading a day twice is harmless.
			if state.GapFrom == "" {
				state.GapFrom = last
			}
			state.GapTo = from
		}
	}
	got, err := c.collector.Collect(ctx, from, "")
	if err != nil {
		return State{}, err
	}
	if len(got.Reports) == 0 && got.Unreadable > 0 {
		return State{}, fmt.Errorf("none of the %d reports could be read", got.Unreadable)
	}
	stored, err := s.store.Reports(ctx, c.source.ID, from, today)
	if err != nil {
		return State{}, fmt.Errorf("read the stored reports: %w", err)
	}
	changes := changed(stored, got, from, now)
	if err := s.store.Put(ctx, changes); err != nil {
		return State{}, fmt.Errorf("store the reports: %w", err)
	}
	state.CollectedAt = now
	state.Revision++
	if err := s.store.SaveState(ctx, c.source.ID, state); err != nil {
		return State{}, fmt.Errorf("save the collection state: %w", err)
	}
	s.logger.Info("collected avalanche reports", "source", c.source.ID, "reports", len(got.Reports),
		"unreadable", got.Unreadable, "changed", len(changes))
	return state, nil
}

// changed returns the records to write after a collection from a day on, whose days stored covers: each collected
// report that is new or differs from its stored copy (a removed one that is back differs), then each
// stored report the source no longer lists, marked as removed. Only a complete answer can say that a
// report is gone, so an empty one, or one with an unreadable item, marks none. Nor is a
// report of the first day marked: a source may count its days in another time zone, or leave that day out.
func changed(stored []Report, got Collection, from string, now time.Time) []Report {
	before := make(map[string]Report, len(stored))
	for _, r := range stored {
		before[r.SourceID] = r
	}
	listed := make(map[string]bool, len(got.Reports))
	var out []Report
	for _, r := range got.Reports {
		if listed[r.SourceID] {
			continue
		}
		listed[r.SourceID] = true
		if old, ok := before[r.SourceID]; !ok || !same(old, r) {
			out = append(out, r)
		}
	}
	if len(got.Reports) == 0 || got.Unreadable > 0 {
		return out
	}
	for _, r := range stored {
		if !listed[r.SourceID] && r.RemovedAt.IsZero() && r.Date > from {
			r.RemovedAt = now
			out = append(out, r)
		}
	}
	return out
}

// same compares two records as they are stored.
func same(a, b Report) bool {
	x, errX := json.Marshal(a)
	y, errY := json.Marshal(b)
	return errX == nil && errY == nil && bytes.Equal(x, y)
}

// backfill fetches up to monthsPerRun spans of at most MonthDays and gives up the turn: first the gap a
// quiet spell left, then the older months, back from the first collection to BackfillStart. Progress is
// saved after each, so a stopped run repeats at most one. A month
// is read once, so nothing in it is marked as removed. Each month shares its last day with the one after
// it, in case a source leaves the last day out.
func (s *Service) backfill(ctx context.Context, c *collecting, state State, now time.Time) {
	for range monthsPerRun {
		gap := state.GapFrom != ""
		to, oldest := cmp.Or(state.BackfilledTo, daysBefore(now, RecentDays)), BackfillStart
		if gap {
			to, oldest = state.GapTo, state.GapFrom
		}
		if to <= oldest {
			break
		}
		from, err := monthBefore(to, oldest)
		if err == nil {
			err = s.collectMonth(ctx, c, from, to)
		}
		if err != nil {
			s.logger.Warn("failed to collect an older month of avalanche reports", "source", c.source.ID, "to", to, "error", err)
			break
		}
		switch {
		case !gap:
			state.BackfilledTo = from
		case from > state.GapFrom:
			state.GapTo = from
		default:
			state.GapFrom, state.GapTo = "", ""
		}
		if to >= daysBefore(now, MaxDays) {
			state.Revision++
		}
		// The turn is kept until the last month is in.
		s.save(ctx, c, state)
	}
	state.LeaseUntil = time.Time{}
	s.save(ctx, c, state)
}

func (s *Service) collectMonth(ctx context.Context, c *collecting, from, to string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	got, err := c.collector.Collect(ctx, from, to)
	if err != nil {
		return err
	}
	return s.store.Put(ctx, changed(nil, got, from, time.Time{}))
}

// reportsSince returns the source's reports dated from a day on, the removed ones too. It reads the store
// only when a collection may have changed them or an earlier day is asked for.
func (s *Service) reportsSince(ctx context.Context, c *collecting, state State, from string, now time.Time) ([]Report, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.loaded && c.revision == state.Revision && c.from <= from {
		return c.reports, nil
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	list, err := s.store.Reports(ctx, c.source.ID, from, now.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	c.loaded, c.revision, c.from, c.reports = true, state.Revision, from, list
	return list, nil
}

// daysBefore is the UTC day n days before now, YYYY-MM-DD.
func daysBefore(now time.Time, n int) string {
	return now.UTC().AddDate(0, 0, -n).Format(time.DateOnly)
}

// monthBefore is the first day of the MonthDays that end on to, never before oldest.
func monthBefore(to, oldest string) (string, error) {
	day, err := time.Parse(time.DateOnly, to)
	if err != nil {
		return "", errors.New("the stored backfill day is not a date")
	}
	return max(day.AddDate(0, 0, 1-MonthDays).Format(time.DateOnly), oldest), nil
}

// DistanceKm is the great-circle distance between two points.
func DistanceKm(lat1, lon1, lat2, lon2 float64) float64 {
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLon := (lon2 - lon1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earthRadiusKm * math.Asin(math.Min(1, math.Sqrt(a)))
}
