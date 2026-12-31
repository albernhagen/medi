package waterfactor

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"medi/internal/forecastscore"
)

type fakeLocations struct {
	list []Location
	err  error
}

func (f fakeLocations) Locations(context.Context) ([]Location, error) { return f.list, f.err }

// fakeHistory holds daily water by station, and by point and model.
type fakeHistory struct {
	measured    map[string]map[string]float64
	forecast    map[Point]map[string]map[string]float64
	measuredErr error
	forecastErr error
	reads       []string
}

func (f *fakeHistory) MeasuredWater(_ context.Context, station string, _ []string) (map[string]float64, error) {
	f.reads = append(f.reads, station)
	return f.measured[station], f.measuredErr
}

func (f *fakeHistory) ForecastWater(_ context.Context, p Point, _ []string) (map[string]map[string]float64, error) {
	return f.forecast[p], f.forecastErr
}

// The fixed clock's days: the fit is 60 days, then 14 are held out, ending yesterday.
var (
	fitDays  = forecastscore.Window(fixed.AddDate(0, 0, -HoldoutDays), nil)
	heldDays = forecastscore.Window(fixed, nil)[forecastscore.WindowDays-HoldoutDays:]
)

// series gives every fit day one value and every held-out day another.
func series(fit, held float64) map[string]float64 {
	out := map[string]float64{}
	for _, d := range fitDays {
		out[d] = fit
	}
	for _, d := range heldDays {
		out[d] = held
	}
	return out
}

const (
	stationA = "713:CO:SNTL"
	stationB = "BC:2A06P"
)

func TestTheHeldOutDaysFollowTheFitDaysAndDoNotOverlap(t *testing.T) {
	got, err := CompareHeldOut(context.Background(), fakeLocations{}, &fakeHistory{}, []string{"gfs_seamless"}, fixed)
	if err != nil {
		t.Fatal(err)
	}
	if got.FitFrom != "2026-10-17" || got.FitTo != "2026-12-15" || got.HeldOutFrom != "2026-12-16" || got.HeldOutTo != "2026-12-29" {
		t.Errorf("days = %+v", got)
	}
	if len(got.Pairs) != 0 || got.All != (Tally{}) {
		t.Errorf("no locations gave %+v", got)
	}
}

func TestTheFactorIsFittedWithoutTheHeldOutDays(t *testing.T) {
	// Fit days: 12 in measured against 6 in forecast, a raw factor of 2 weighted 12/16: 1.75.
	// Held-out days: 0.35 a day measured against 0.2. Were they in the fit, the factor would differ.
	history := &fakeHistory{
		measured: map[string]map[string]float64{stationA: series(0.2, 0.35)},
		forecast: map[Point]map[string]map[string]float64{red: {"gfs_seamless": series(0.1, 0.2)}},
	}
	got, err := CompareHeldOut(context.Background(), fakeLocations{list: []Location{{red, stationA}}}, history, []string{"gfs_seamless"}, fixed)
	if err != nil {
		t.Fatal(err)
	}
	p := got.Pairs[0]
	if !near(p.Factor, 1.75) || p.Days != HoldoutDays || !near(p.MeasuredInches, 4.9) || !near(p.RawInches, 2.8) ||
		!near(p.AdjustedInches, 4.9) || !near(p.RawError, 2.1) || !near(p.AdjustedError, 0) || p.Outcome != AdjustedBetter {
		t.Errorf("pair = %+v", p)
	}

	// Changing only the held-out days changes the totals and never the factor.
	history.measured[stationA] = series(0.2, 0.05)
	again, err := CompareHeldOut(context.Background(), fakeLocations{list: []Location{{red, stationA}}}, history, []string{"gfs_seamless"}, fixed)
	if err != nil {
		t.Fatal(err)
	}
	if q := again.Pairs[0]; q.Factor != p.Factor || q.Outcome != RawBetter {
		t.Errorf("pair = %+v, want the same factor and raw better", q)
	}
}

func TestLocationsAreCountedForTheSideWithTheSmallerError(t *testing.T) {
	history := &fakeHistory{
		measured: map[string]map[string]float64{stationA: series(0.2, 0.2), stationB: series(0.2, 0.1)},
		forecast: map[Point]map[string]map[string]float64{
			// Too dry in both periods: adjusted wins (factor 1.75).
			red: {"gfs_seamless": series(0.1, 0.1), "gem_seamless": series(0.2, 0.2)},
			// Too dry in the fit, right in the held-out days: raw wins.
			rogers: {"gfs_seamless": series(0.1, 0.1)},
		},
	}
	got, err := CompareHeldOut(context.Background(), fakeLocations{list: []Location{{rogers, stationB}, {red, stationA}}},
		history, []string{"gfs_seamless", "gem_seamless"}, fixed)
	if err != nil {
		t.Fatal(err)
	}
	gfs, gem := got.Models[0], got.Models[1]
	if gfs.Model != "gfs_seamless" || gfs.Compared != 2 || gfs.AdjustedBetter != 1 || gfs.RawBetter != 1 || gfs.Tied != 0 ||
		!near(gfs.MeanRawError, 0.7) || !near(gfs.MeanAdjustedError, 0.7) {
		// red: raw 1.4, adjusted 0.35. rogers: raw 0, adjusted 1.05.
		t.Errorf("gfs = %+v", gfs)
	}
	// A factor of exactly 1 changes nothing: a tie. Rogers has no gem forecast.
	if gem.Compared != 1 || gem.Tied != 1 || gem.NoData != 1 {
		t.Errorf("gem = %+v", gem)
	}
	// All models: red by its two models' summed error, rogers by gfs alone.
	if a := got.All; a.Compared != 2 || a.AdjustedBetter != 1 || a.RawBetter != 1 || a.NoData != 0 || !near(a.MeanRawError, 1.4/3) {
		t.Errorf("all = %+v", a)
	}
	var order []string
	for _, p := range got.Pairs {
		order = append(order, p.Station+" "+p.Model)
	}
	if want := []string{stationA + " gfs_seamless", stationA + " gem_seamless", stationB + " gfs_seamless", stationB + " gem_seamless"}; !reflect.DeepEqual(order, want) {
		t.Errorf("order = %v", order)
	}
}

func TestAPairWithNoHeldOutDaysHasNoDataAndNoErrorOfZero(t *testing.T) {
	only := func(dates []string, v float64) map[string]float64 {
		out := map[string]float64{}
		for _, d := range dates {
			out[d] = v
		}
		return out
	}
	cases := map[string]struct {
		measured, forecast map[string]float64
		want               Outcome
	}{
		"nothing stored":          {nil, nil, NoData},
		"no held-out measurement": {only(fitDays, 0.2), series(0.1, 0.1), NoData},
		"no held-out forecast":    {series(0.2, 0.2), only(fitDays, 0.1), NoData},
		"never on the same day":   {only(heldDays[:7], 0.2), only(heldDays[7:], 0.1), NoData},
		"too few fit days":        {series(0.2, 0.2), only(append(append([]string{}, fitDays[:MinDays-1]...), heldDays...), 0.1), NoFactor},
	}
	for name, tc := range cases {
		history := &fakeHistory{
			measured: map[string]map[string]float64{stationA: tc.measured},
			forecast: map[Point]map[string]map[string]float64{red: {"gfs_seamless": tc.forecast}},
		}
		got, err := CompareHeldOut(context.Background(), fakeLocations{list: []Location{{red, stationA}}}, history, []string{"gfs_seamless"}, fixed)
		if err != nil {
			t.Fatal(err)
		}
		p, m := got.Pairs[0], got.Models[0]
		if p.Outcome != tc.want || p.Outcome.Compared() || m.Compared != 0 || m.Tied != 0 || m.NoData+m.NoFactor != 1 || got.All.Compared != 0 {
			t.Errorf("%s: pair %+v, model %+v", name, p, m)
		}
	}
}

func TestAStationSharedByTwoLocationsIsReadOnce(t *testing.T) {
	history := &fakeHistory{}
	got, err := CompareHeldOut(context.Background(), fakeLocations{list: []Location{{red, stationA}, {empty, stationA}}}, history, []string{"gfs_seamless"}, fixed)
	if err != nil || len(got.Pairs) != 2 || len(history.reads) != 1 {
		t.Errorf("%d pairs, reads %v, err %v", len(got.Pairs), history.reads, err)
	}
}

func TestAFailedReadGivesNoComparison(t *testing.T) {
	boom := errors.New("firestore answered 503")
	one := []Location{{red, stationA}}
	cases := map[string]struct {
		locations fakeLocations
		history   *fakeHistory
		names     string
	}{
		"factors":   {fakeLocations{err: boom}, &fakeHistory{}, "stored water factors"},
		"measured":  {fakeLocations{list: one}, &fakeHistory{measuredErr: boom}, "measured water of station 713:CO:SNTL"},
		"forecasts": {fakeLocations{list: one}, &fakeHistory{forecastErr: boom}, "stored forecasts for 37.90, -107.71"},
	}
	for name, tc := range cases {
		got, err := CompareHeldOut(context.Background(), tc.locations, tc.history, []string{"gfs_seamless"}, fixed)
		if !errors.Is(err, boom) || !strings.Contains(err.Error(), tc.names) || !reflect.DeepEqual(got, Comparison{}) {
			t.Errorf("%s: %+v, err %v", name, got, err)
		}
	}
	history := &fakeHistory{}
	if _, err := CompareHeldOut(context.Background(), fakeLocations{list: make([]Location, MaxLocations+1)}, history, nil, fixed); !errors.Is(err, ErrTooManyLocations) || len(history.reads) != 0 {
		t.Errorf("over the cap: err %v after %d reads", err, len(history.reads))
	}
}
