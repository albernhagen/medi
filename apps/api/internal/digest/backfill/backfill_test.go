package backfill

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)

type fakeRuns struct {
	// budget is how many calls succeed before ErrBudgetUsedUp; -1 means no limit.
	budget int
	err    error
	calls  []string
	elev   []float64
	spans  [][2]string
}

func (f *fakeRuns) Fetch(_ context.Context, lat, lon, elev float64, start, end string) (*Hourly, error) {
	if f.budget == 0 {
		return nil, ErrBudgetUsedUp
	}
	if f.budget > 0 {
		f.budget--
	}
	f.calls = append(f.calls, Key(lat, lon))
	f.elev = append(f.elev, elev)
	f.spans = append(f.spans, [2]string{start, end})
	if f.err != nil {
		return nil, f.err
	}
	return fullDay(time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC), 0.1), nil
}

// fullDay is 24 hours of v for gfs_seamless, days ahead 1.
func fullDay(day time.Time, v float64) *Hourly {
	h := &Hourly{Values: map[string]map[int][]*float64{"gfs_seamless": {1: nil}}}
	for i := range 24 {
		h.Times = append(h.Times, day.Add(time.Duration(i)*time.Hour))
		x := v
		h.Values["gfs_seamless"][1] = append(h.Values["gfs_seamless"][1], &x)
	}
	return h
}

type fakeElevations struct{ err error }

func (f fakeElevations) ElevationMeters(context.Context, float64, float64) (float64, error) {
	return 3048, f.err
}

type fakeStore struct {
	saved   map[string]History
	saveErr error
	hasErr  error
}

func newStore() *fakeStore { return &fakeStore{saved: map[string]History{}} }

func (f *fakeStore) Has(_ context.Context, key string) (bool, error) {
	_, ok := f.saved[key]
	return ok, f.hasErr
}

func (f *fakeStore) Save(_ context.Context, h History) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	f.saved[h.Key] = h
	return nil
}

func service(runs Runs, elev Elevations, store Store) *Service {
	return NewService(runs, elev, store, slog.New(slog.DiscardHandler))
}

var three = []Location{{39.05, -108.07}, {37.9, -107.71}, {40.1, -105.5}}

func TestRun_GivenPointsWithNoHistory_ThenEachIsFetchedOnceAndStored(t *testing.T) {
	runs, store := &fakeRuns{budget: -1}, newStore()
	// The second area rounds to the first's point.
	locations := append([]Location{{39.051, -108.069}}, three...)

	got := service(runs, fakeElevations{}, store).Run(context.Background(), now, locations)

	if got.Points != 3 || got.Filled != 3 || got.Failed != 0 || got.Left != 0 || got.BudgetUsedUp {
		t.Errorf("report = %+v", got)
	}
	if len(runs.calls) != 3 {
		t.Errorf("calls = %v, want 3", runs.calls)
	}
	if runs.spans[0] != [2]string{"2026-10-29", "2026-12-29"} {
		t.Errorf("span = %v, want the 62 days ending yesterday", runs.spans[0])
	}
	if runs.elev[0] != 3048 {
		t.Errorf("elevation = %v", runs.elev[0])
	}
	h := store.saved["3905_-10807"]
	if len(h.Dates) != SpanDays || h.Dates[0] != "2026-10-29" || h.Dates[SpanDays-1] != "2026-12-29" {
		t.Errorf("dates = %v", h.Dates)
	}
	last := h.WaterIn["gfs_seamless"][1]
	if last[SpanDays-1] == nil || *last[SpanDays-1] != 2.4 || last[0] != nil {
		t.Errorf("water = %v", last)
	}
	if !h.FetchedAt.Equal(now) || h.Latitude != 39.05 || h.Longitude != -108.07 {
		t.Errorf("history = %+v", h)
	}
}

func TestRun_GivenAPointWithAHistory_ThenItIsNeverFetchedAgain(t *testing.T) {
	runs, store := &fakeRuns{budget: -1}, newStore()
	s := service(runs, fakeElevations{}, store)
	s.Run(context.Background(), now, three)

	got := s.Run(context.Background(), now.AddDate(0, 0, 1), three)

	if got.AlreadyDone != 3 || got.Filled != 0 || len(runs.calls) != 3 {
		t.Errorf("report = %+v, calls = %v", got, runs.calls)
	}
}

func TestRun_GivenTheShareRunsOut_ThenItStopsAndALaterDayResumesWithoutRepeating(t *testing.T) {
	runs, store := &fakeRuns{budget: 1}, newStore()
	s := service(runs, fakeElevations{}, store)

	first := s.Run(context.Background(), now, three)
	if !first.BudgetUsedUp || first.Filled != 1 || first.Left != 2 {
		t.Errorf("first day = %+v", first)
	}

	runs.budget = -1
	second := s.Run(context.Background(), now.AddDate(0, 0, 1), three)
	if second.AlreadyDone != 1 || second.Filled != 2 || second.BudgetUsedUp {
		t.Errorf("second day = %+v", second)
	}
	seen := map[string]int{}
	for _, c := range runs.calls {
		seen[c]++
	}
	if len(runs.calls) != 3 || len(seen) != 3 {
		t.Errorf("calls = %v, want each point once", runs.calls)
	}
}

func TestRun_GivenAFailure_ThenThatPointIsLeftForTheNextRunAndTheRestGoOn(t *testing.T) {
	for name, c := range map[string]struct {
		runs  *fakeRuns
		elev  fakeElevations
		store *fakeStore
	}{
		"fetch":     {&fakeRuns{budget: -1, err: errors.New("502")}, fakeElevations{}, newStore()},
		"elevation": {&fakeRuns{budget: -1}, fakeElevations{err: errors.New("usgs")}, newStore()},
		"save":      {&fakeRuns{budget: -1}, fakeElevations{}, &fakeStore{saved: map[string]History{}, saveErr: errors.New("firestore")}},
		"has":       {&fakeRuns{budget: -1}, fakeElevations{}, &fakeStore{saved: map[string]History{}, hasErr: errors.New("firestore")}},
	} {
		t.Run(name, func(t *testing.T) {
			got := service(c.runs, c.elev, c.store).Run(context.Background(), now, three)
			if got.Failed != 3 || got.Filled != 0 || got.BudgetUsedUp || len(c.store.saved) != 0 {
				t.Errorf("report = %+v", got)
			}
		})
	}
}

type emptyRuns struct{ calls int }

func (e *emptyRuns) Fetch(context.Context, float64, float64, float64, string, string) (*Hourly, error) {
	e.calls++
	// One model whose every hour is null: no whole day.
	h := fullDay(time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC), 0)
	h.Values["gfs_seamless"][1] = make([]*float64, len(h.Times))
	return h, nil
}

func TestRun_GivenAnAnswerWithNoWholeDay_ThenNothingIsStoredAndTheNextRunTriesAgain(t *testing.T) {
	for name, runs := range map[string]Runs{
		"no columns": &fakeRunsFunc{h: &Hourly{}},
		"all null":   &emptyRuns{},
	} {
		t.Run(name, func(t *testing.T) {
			store := newStore()
			s := service(runs, fakeElevations{}, store)
			got := s.Run(context.Background(), now, three)
			if got.Failed != 3 || got.Filled != 0 || len(store.saved) != 0 {
				t.Errorf("report = %+v, saved = %d", got, len(store.saved))
			}
			again := s.Run(context.Background(), now, three)
			if again.AlreadyDone != 0 || again.Failed != 3 {
				t.Errorf("second run = %+v, want every point tried again", again)
			}
		})
	}
}

type fakeRunsFunc struct{ h *Hourly }

func (f *fakeRunsFunc) Fetch(context.Context, float64, float64, float64, string, string) (*Hourly, error) {
	return f.h, nil
}

func TestRun_GivenTheRunsTimeIsUp_ThenNoCallIsMade(t *testing.T) {
	runs := &fakeRuns{budget: -1}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got := service(runs, fakeElevations{}, newStore()).Run(ctx, now, three)
	if got.Left != 3 || len(runs.calls) != 0 {
		t.Errorf("report = %+v, calls = %v", got, runs.calls)
	}
}

func TestDaily_GivenAMissingHour_ThenThatDayIsNilNotZero(t *testing.T) {
	start := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	h := fullDay(start, 0.05)
	more := fullDay(start.AddDate(0, 0, 1), 0.1)
	h.Times = append(h.Times, more.Times...)
	h.Values["gfs_seamless"][1] = append(h.Values["gfs_seamless"][1], more.Values["gfs_seamless"][1]...)
	h.Values["gfs_seamless"][1][30] = nil
	// A model with no value on any day is left out.
	h.Values["ecmwf_ifs"] = map[int][]*float64{2: make([]*float64, len(h.Times))}

	got := Daily(h, start, 3)

	days := got["gfs_seamless"][1]
	if days[0] == nil || *days[0] != 1.2 {
		t.Errorf("day 0 = %v, want 1.2", days[0])
	}
	if days[1] != nil || days[2] != nil {
		t.Errorf("days 1 and 2 = %v, %v, want nil", days[1], days[2])
	}
	if _, ok := got["ecmwf_ifs"]; ok {
		t.Error("a model with no values should be left out")
	}
}

func TestKey_RoundsToHundredths(t *testing.T) {
	if got := Key(37.904, -107.7149); got != "3790_-10771" {
		t.Errorf("key = %q", got)
	}
}
