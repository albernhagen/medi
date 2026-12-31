package waterfactor

import (
	"context"
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"medi/internal/forecastscore"
)

// fixed is the run's clock: 30 December 2026, 15:00 UTC.
var fixed = time.Date(2026, 12, 30, 15, 0, 0, 0, time.UTC)

func clock() time.Time { return fixed }

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func score(model string, ahead, days int, measured, forecast float64) forecastscore.ModelScore {
	return forecastscore.ModelScore{Model: model, DaysAhead: ahead,
		Score: forecastscore.Score{Days: days, MeasuredInches: measured, ForecastInches: forecast}}
}

func ok(scores ...forecastscore.ModelScore) forecastscore.Result {
	return forecastscore.Result{Status: forecastscore.StatusOK,
		Station: &forecastscore.Station{Triplet: "713:CO:SNTL", Network: "SNOTEL"},
		From:    "2026-10-31", To: "2026-12-29", Scores: scores}
}

type fakeScores struct {
	latest []LocationScores
	err    error
}

func (f fakeScores) Latest(context.Context) ([]LocationScores, error) { return f.latest, f.err }

// fakeStore keeps factors in memory. A failing read or write changes nothing.
type fakeStore struct {
	entries  map[Point]Factors
	readErr  error
	writeErr error
	applies  int
}

func newStore(points ...Point) *fakeStore {
	s := &fakeStore{entries: map[Point]Factors{}}
	for _, p := range points {
		s.entries[p] = Factors{Point: p, Models: []ModelFactor{{Model: "old", Factor: 1.5}}}
	}
	return s
}

func (s *fakeStore) Points(context.Context) ([]Point, error) {
	if s.readErr != nil {
		return nil, s.readErr
	}
	var out []Point
	for p := range s.entries {
		out = append(out, p)
	}
	return out, nil
}

func (s *fakeStore) Apply(_ context.Context, put []Factors, remove []Point) error {
	s.applies++
	if s.writeErr != nil {
		return s.writeErr
	}
	for _, p := range remove {
		delete(s.entries, p)
	}
	for _, f := range put {
		s.entries[f.Point] = f
	}
	return nil
}

var (
	red    = Point{LatE2: 3790, LonE2: -10771}
	rogers = Point{LatE2: 5130, LonE2: -11752}
	empty  = Point{LatE2: 4000, LonE2: -10500}
)

func TestFactorIsMeasuredOverForecastPulledTowardOne(t *testing.T) {
	// 12 in measured against 8 in forecast: a raw factor of 1.5, weighted 12 / (12 + 4) = 0.75.
	got, qualifies := FactorFor(score("gfs_seamless", 1, 55, 12, 8))
	if !qualifies || !near(got.Factor, 1.375) || got.Days != 55 || got.MeasuredInches != 12 || got.ForecastInches != 8 {
		t.Errorf("FactorFor = %+v, %v; want factor 1.375", got, qualifies)
	}
}

func TestLittleMeasuredWaterShrinksTheFactorTowardOne(t *testing.T) {
	// The same raw factor, 1.5, from less and less water.
	plenty := Shrink(1.5, 40)
	some := Shrink(1.5, 4)
	little := Shrink(1.5, 0.4)
	none := Shrink(1.5, 0)
	if !(plenty > some && some > little && little > none) {
		t.Errorf("factors = %v, %v, %v, %v; want each closer to 1", plenty, some, little, none)
	}
	if !near(some, 1.25) || !near(none, 1) {
		t.Errorf("Shrink(1.5, 4) = %v, want 1.25; Shrink(1.5, 0) = %v, want 1", some, none)
	}
	// Too much forecast water is pulled toward 1 from below as well.
	if got := Shrink(0.9, 4); !near(got, 0.95) {
		t.Errorf("Shrink(0.9, 4) = %v, want 0.95", got)
	}
}

func TestEveryFactorIsLimitedToPointEightToTwo(t *testing.T) {
	cases := []struct {
		measured, forecast float64
		want               float64
	}{
		{40, 5, 2.0},  // raw 8
		{4, 40, 0.8},  // raw 0.1
		{100, 1, 2.0}, // raw 100
		{2, 50, 0.8},  // raw 0.04
	}
	for _, tc := range cases {
		got, qualifies := FactorFor(score("ecmwf_ifs025", 1, 60, tc.measured, tc.forecast))
		if !qualifies || got.Factor != tc.want {
			t.Errorf("measured %v, forecast %v: factor %v, want %v", tc.measured, tc.forecast, got.Factor, tc.want)
		}
	}
	for _, raw := range []float64{-5, 0, 0.5, 1, 1.9, 3, 1e9} {
		if got := Clamp(raw); got < MinFactor || got > MaxFactor {
			t.Errorf("Clamp(%v) = %v", raw, got)
		}
	}
}

func TestAScoreWithTooLittleGivesNoFactor(t *testing.T) {
	cases := map[string]forecastscore.ModelScore{
		"model does not cover the point": score("ncep_nbm_conus", 1, 0, 0, 0),
		"too few days":                   score("gfs_seamless", 1, MinDays-1, 10, 8),
		"no forecast water":              score("gfs_seamless", 1, 60, 3, 0),
		"not a number":                   score("gfs_seamless", 1, 60, math.NaN(), 8),
		"negative":                       score("gfs_seamless", 1, 60, 5, -1),
	}
	for name, s := range cases {
		if got, qualifies := FactorFor(s); qualifies {
			t.Errorf("%s: factor %+v, want none", name, got)
		}
	}
}

func TestRunStoresAFactorPerModelForEachLocationWithAStation(t *testing.T) {
	store := newStore()
	scores := fakeScores{latest: []LocationScores{
		{Point: red, Result: ok(
			score("ncep_nbm_conus", 1, 58, 12, 8),
			score("ncep_nbm_conus", 2, 58, 12, 6), // a longer lead is not used
			score("gfs_seamless", 1, 58, 12, 12),
		)},
		// NBM and RRFS do not reach British Columbia: no forecast days, so no factor.
		{Point: rogers, Result: ok(
			score("ncep_nbm_conus", 1, 0, 0, 0),
			score("ncep_rrfs_conus", 1, 0, 0, 0),
			score("gem_seamless", 1, 60, 20, 10),
		)},
		{Point: empty, Result: forecastscore.Result{Status: forecastscore.StatusNoStation}},
		{Point: red, Result: ok(score("gfs_seamless", 1, 58, 1, 50))}, // a repeat is ignored
	}}
	report, err := NewService(scores, store, clock).Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := Report{Locations: 3, Stored: 2, Factors: 3, NoStation: 1}
	if report != want {
		t.Errorf("report = %+v, want %+v", report, want)
	}
	got := store.entries[red]
	if got.Station != "713:CO:SNTL" || got.Network != "SNOTEL" || got.From != "2026-10-31" || got.To != "2026-12-29" ||
		!got.ComputedAt.Equal(fixed) || len(got.Models) != 2 ||
		got.Models[0].Model != "ncep_nbm_conus" || !near(got.Models[0].Factor, 1.375) ||
		got.Models[1].Model != "gfs_seamless" || !near(got.Models[1].Factor, 1) {
		t.Errorf("red = %+v", got)
	}
	bc := store.entries[rogers]
	if len(bc.Models) != 1 || bc.Models[0].Model != "gem_seamless" {
		t.Errorf("rogers models = %+v, want gem_seamless only", bc.Models)
	}
	if _, has := store.entries[empty]; has {
		t.Error("a location with no station got factors")
	}
}

func TestScoresThatDoNotQualifyGiveNoFactor(t *testing.T) {
	short := ok(score("gfs_seamless", 1, 30, 10, 8))
	short.From = "2026-11-30" // 30 days
	long := ok(score("gfs_seamless", 1, 60, 10, 8))
	long.From = "2026-09-01" // 120 days
	old := ok(score("gfs_seamless", 1, 60, 10, 8))
	old.From, old.To = "2026-10-01", "2026-11-29"
	noStation := ok(score("gfs_seamless", 1, 60, 10, 8))
	noStation.Station = nil
	badDate := ok(score("gfs_seamless", 1, 60, 10, 8))
	badDate.To = "yesterday"
	for name, r := range map[string]forecastscore.Result{
		"period too short": short, "period too long": long, "scores too old": old,
		"no station": noStation, "bad date": badDate,
	} {
		store := newStore()
		report, err := NewService(fakeScores{latest: []LocationScores{{Point: red, Result: r}}}, store, clock).Run(context.Background())
		if err != nil || report.NoStation != 1 || len(store.entries) != 0 {
			t.Errorf("%s: report %+v, err %v, stored %d", name, report, err, len(store.entries))
		}
	}
	// 90 days ending 3 days ago still qualifies.
	edge := ok(score("gfs_seamless", 1, 60, 10, 8))
	edge.From, edge.To = "2026-09-29", "2026-12-27"
	store := newStore()
	if _, err := NewService(fakeScores{latest: []LocationScores{{Point: red, Result: edge}}}, store, clock).Run(context.Background()); err != nil || len(store.entries) != 1 {
		t.Errorf("90 days ending 3 days ago: err %v, stored %d", err, len(store.entries))
	}
}

func TestRunRemovesFactorsThatNoLongerQualify(t *testing.T) {
	gone := Point{LatE2: 3900, LonE2: -10600} // no longer a saved location
	store := newStore(red, rogers, gone)
	scores := fakeScores{latest: []LocationScores{
		{Point: red, Result: ok(score("gfs_seamless", 1, 58, 12, 8))},
		{Point: rogers, Result: ok(score("gem_seamless", 1, 10, 2, 1))}, // too few days now
	}}
	report, err := NewService(scores, store, clock).Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if report.Removed != 2 || report.NoModel != 1 || report.Stored != 1 {
		t.Errorf("report = %+v", report)
	}
	if len(store.entries) != 1 {
		t.Fatalf("entries = %+v, want red only", store.entries)
	}
	// The model "old" no longer has a score, so it is gone from red's entry.
	if models := store.entries[red].Models; len(models) != 1 || models[0].Model != "gfs_seamless" {
		t.Errorf("red models = %+v", models)
	}
}

func TestAFailedReadOrWriteLeavesEarlierFactorsUnchanged(t *testing.T) {
	scores := fakeScores{latest: []LocationScores{{Point: red, Result: ok(score("gfs_seamless", 1, 58, 12, 8))}}}
	boom := errors.New("firestore answered 503")
	cases := map[string]struct {
		scores fakeScores
		store  func() *fakeStore
	}{
		"scores unreadable": {fakeScores{err: boom}, func() *fakeStore { return newStore(red, rogers) }},
		"store unreadable": {scores, func() *fakeStore {
			s := newStore(red, rogers)
			s.readErr = boom
			return s
		}},
		"store unwritable": {scores, func() *fakeStore {
			s := newStore(red, rogers)
			s.writeErr = boom
			return s
		}},
	}
	for name, tc := range cases {
		store := tc.store()
		before := map[Point]Factors{}
		for p, f := range store.entries {
			before[p] = f
		}
		_, err := NewService(tc.scores, store, clock).Run(context.Background())
		if !errors.Is(err, boom) {
			t.Errorf("%s: err = %v, want the failure reported", name, err)
		}
		if !reflect.DeepEqual(store.entries, before) {
			t.Errorf("%s: entries changed to %+v", name, store.entries)
		}
	}
}

func TestRunWritesNothingOverTheCap(t *testing.T) {
	var latest []LocationScores
	for i := range MaxWrites + 1 {
		latest = append(latest, LocationScores{Point: Point{LatE2: int64(i), LonE2: 0}, Result: ok(score("gfs_seamless", 1, 58, 12, 8))})
	}
	store := newStore()
	_, err := NewService(fakeScores{latest: latest}, store, clock).Run(context.Background())
	if !errors.Is(err, ErrTooManyWrites) || store.applies != 0 {
		t.Errorf("err = %v after %d writes, want ErrTooManyWrites and none", err, store.applies)
	}
}

func TestRunWithNothingToChangeMakesNoWrite(t *testing.T) {
	store := newStore()
	report, err := NewService(fakeScores{}, store, clock).Run(context.Background())
	if err != nil || store.applies != 0 || report != (Report{}) {
		t.Errorf("report %+v, err %v, %d writes", report, err, store.applies)
	}
}

func TestAllStaleScoresKeepEveryStoredFactor(t *testing.T) {
	old := aged(20) // the nightly job stopped 20 days ago
	for name, latest := range map[string][]LocationScores{
		"all stale":            {{Point: red, Result: old}, {Point: rogers, Result: old}},
		"stale and no station": {{Point: red, Result: old}, {Point: rogers, Result: forecastscore.Result{Status: forecastscore.StatusNoStation}}},
	} {
		store := newStore(red, rogers)
		_, err := NewService(fakeScores{latest: latest}, store, clock).Run(context.Background())
		if !errors.Is(err, ErrNoScoresQualify) || store.applies != 0 || len(store.entries) != 2 {
			t.Errorf("%s: err %v, %d writes, %d entries; want ErrNoScoresQualify and both kept", name, err, store.applies, len(store.entries))
		}
	}
}

// aged is scores that would qualify but for their last day, which is days before the fixed clock's date.
func aged(days int) forecastscore.Result {
	r := ok(score("gfs_seamless", 1, 58, 12, 8))
	to := fixed.AddDate(0, 0, -days)
	r.From, r.To = to.AddDate(0, 0, -59).Format(time.DateOnly), to.Format(time.DateOnly)
	return r
}

func TestADeadStationsFactorIsKeptForThirtyDaysThenRemoved(t *testing.T) {
	// The only saved location's station reports up to 29 December, then never again.
	scores := fakeScores{latest: []LocationScores{{Point: red, Result: ok(score("gfs_seamless", 1, 58, 12, 8))}}}
	store := newStore()
	for age := 1; age <= MaxKeepDays+2; age++ {
		now := fixed.AddDate(0, 0, age-1)
		applies := store.applies
		report, err := NewService(scores, store, func() time.Time { return now }).Run(context.Background())
		_, stored := store.entries[red]
		switch {
		case age <= MaxStaleDays: // still fresh
			if err != nil || !stored || report.Stored != 1 {
				t.Errorf("age %d: report %+v, err %v; want the factor stored", age, report, err)
			}
		case age <= MaxKeepDays: // looks like a stopped job
			if !errors.Is(err, ErrNoScoresQualify) || !stored || store.applies != applies {
				t.Errorf("age %d: err %v, stored %v; want ErrNoScoresQualify and the factor kept", age, err, stored)
			}
		case age == MaxKeepDays+1:
			if err != nil || stored || report.Removed != 1 {
				t.Errorf("age %d: report %+v, err %v; want the factor removed", age, report, err)
			}
		default: // nothing is left to keep, so no more errors
			if err != nil || store.applies != applies {
				t.Errorf("age %d: err %v, %d writes; want neither", age, err, store.applies-applies)
			}
		}
	}
}

func TestAFreshLocationMeansAStaleOnesFactorIsRemoved(t *testing.T) {
	shortPeriod := ok(score("gfs_seamless", 1, 30, 10, 8))
	shortPeriod.From = "2026-11-30" // 30 days: fresh, but gives no factor
	for name, tc := range map[string]struct {
		fresh forecastscore.Result
		want  Report
	}{
		"fresh with a factor": {ok(score("gfs_seamless", 1, 58, 12, 8)),
			Report{Locations: 2, Stored: 1, Factors: 1, NoStation: 1, Removed: 1}},
		"fresh with no qualifying model": {ok(score("gfs_seamless", 1, 10, 2, 1)),
			Report{Locations: 2, NoModel: 1, NoStation: 1, Removed: 1}},
		"fresh with too short a period": {shortPeriod,
			Report{Locations: 2, NoStation: 2, Removed: 1}},
	} {
		// The stale location is one day past fresh, well inside the keep limit, and listed first.
		latest := []LocationScores{{Point: red, Result: aged(MaxStaleDays + 1)}, {Point: rogers, Result: tc.fresh}}
		store := newStore(red)
		report, err := NewService(fakeScores{latest: latest}, store, clock).Run(context.Background())
		if err != nil || report != tc.want {
			t.Errorf("%s: report %+v, err %v; want %+v", name, report, err, tc.want)
		}
		if _, stored := store.entries[red]; stored {
			t.Errorf("%s: the stale location kept its factor", name)
		}
	}
}

func TestAStoppedJobRemovesOnlyFactorsPastTheKeepLimit(t *testing.T) {
	gone := Point{LatE2: 3900, LonE2: -10600} // stored, but no longer in the scores
	latest := []LocationScores{
		{Point: red, Result: aged(MaxKeepDays)},
		{Point: rogers, Result: aged(MaxKeepDays + 1)},
	}
	store := newStore(red, rogers, gone)
	report, err := NewService(fakeScores{latest: latest}, store, clock).Run(context.Background())
	if !errors.Is(err, ErrNoScoresQualify) || report.Removed != 1 {
		t.Errorf("report %+v, err %v; want ErrNoScoresQualify and one removed", report, err)
	}
	_, hasRed := store.entries[red]
	_, hasRogers := store.entries[rogers]
	_, hasGone := store.entries[gone]
	if !hasRed || hasRogers || !hasGone {
		t.Errorf("entries = %+v, want only rogers removed", store.entries)
	}

	// A failed write is reported as itself, and nothing changes.
	boom := errors.New("firestore answered 503")
	store = newStore(red, rogers)
	store.writeErr = boom
	if _, err := NewService(fakeScores{latest: latest}, store, clock).Run(context.Background()); !errors.Is(err, boom) || len(store.entries) != 2 {
		t.Errorf("err %v, %d entries; want the write failure and both kept", err, len(store.entries))
	}
}

func TestAPointListedTwiceIsKeptWhileEitherEntryIsWithinTheKeepLimit(t *testing.T) {
	store := newStore(red)
	latest := []LocationScores{{Point: red, Result: aged(MaxKeepDays + 1)}, {Point: red, Result: aged(MaxKeepDays)}}
	_, err := NewService(fakeScores{latest: latest}, store, clock).Run(context.Background())
	if !errors.Is(err, ErrNoScoresQualify) || len(store.entries) != 1 {
		t.Errorf("err %v, %d entries; want ErrNoScoresQualify and red kept", err, len(store.entries))
	}
}

func TestAnEmptyScoresListKeepsEveryStoredFactor(t *testing.T) {
	for name, latest := range map[string][]LocationScores{
		"nil list":   nil,
		"empty list": {},
	} {
		store := newStore(red, rogers)
		_, err := NewService(fakeScores{latest: latest}, store, clock).Run(context.Background())
		if !errors.Is(err, ErrNoScoresQualify) || store.applies != 0 || len(store.entries) != 2 {
			t.Errorf("%s: err %v, %d writes, %d entries; want ErrNoScoresQualify and both kept", name, err, store.applies, len(store.entries))
		}
	}
}

func TestTheLastLocationsFactorsAreRemovedWhenItLosesItsStation(t *testing.T) {
	store := newStore(red)
	latest := []LocationScores{{Point: red, Result: forecastscore.Result{Status: forecastscore.StatusNoStation}}}
	report, err := NewService(fakeScores{latest: latest}, store, clock).Run(context.Background())
	if err != nil || report.Removed != 1 || len(store.entries) != 0 {
		t.Errorf("report %+v, err %v, %d entries; want red removed", report, err, len(store.entries))
	}
}

func TestADuplicatePointUsesTheEntryThatQualifies(t *testing.T) {
	store := newStore(red)
	scores := fakeScores{latest: []LocationScores{
		{Point: red, Result: forecastscore.Result{Status: forecastscore.StatusNoStation}},
		{Point: red, Result: ok(score("gfs_seamless", 1, 58, 12, 8))},
	}}
	report, err := NewService(scores, store, clock).Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := (Report{Locations: 1, Stored: 1, Factors: 1}); report != want {
		t.Errorf("report = %+v, want %+v", report, want)
	}
	if models := store.entries[red].Models; len(models) != 1 || models[0].Model != "gfs_seamless" {
		t.Errorf("red models = %+v, want gfs_seamless", models)
	}
}
