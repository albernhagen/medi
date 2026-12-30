package sources

import (
	"errors"
	"testing"
	"time"

	"medi/internal/forecastscore"
	"medi/internal/providers/openmeteo"
	"medi/internal/providers/snotel"
	"medi/internal/snowpack"
)

type fakeDepths struct {
	depth *snowpack.SnowDepth
	err   error
}

func (f fakeDepths) GetSnowDepth(float64, float64) (*snowpack.SnowDepth, error) {
	return f.depth, f.err
}

func TestStations_GivenNoSnotelStation_ThenErrNoStation(t *testing.T) {
	_, err := Stations{Depths: fakeDepths{err: snowpack.ErrNoStation}}.NearestStation(40, -80)
	if !errors.Is(err, forecastscore.ErrNoStation) {
		t.Errorf("err = %v, want ErrNoStation", err)
	}
	cause := errors.New("down")
	if _, err := (Stations{Depths: fakeDepths{err: cause}}).NearestStation(40, -80); !errors.Is(err, cause) {
		t.Errorf("err = %v, want the cause", err)
	}
}

func TestStations_GivenAStation_ThenItsFieldsAndTimeZone(t *testing.T) {
	st, err := Stations{Depths: fakeDepths{depth: &snowpack.SnowDepth{Station: snowpack.Station{
		ID: "713", Triplet: "713:CO:SNTL", Name: "Red Mountain Pass", ElevationFt: 11060, DistanceMiles: 0.5,
	}}}}.NearestStation(37.9, -107.7)
	if err != nil {
		t.Fatal(err)
	}
	if st.Triplet != "713:CO:SNTL" || st.ElevationFt != 11060 || st.DistanceMiles != 0.5 || st.TimeZone != time.UTC {
		t.Errorf("station = %+v", st)
	}
}

type fakeDaily struct {
	data     []snotel.StationData
	elements []string
}

func (f *fakeDaily) GetDailyData(_ string, elements []string, _, _ string) ([]snotel.StationData, error) {
	f.elements = elements
	return f.data, nil
}

func ptr(v float64) *float64 { return &v }

func TestMeasuredWater_KeepsPlausibleReadingsOnly(t *testing.T) {
	p := &fakeDaily{data: []snotel.StationData{{StationTriplet: "713:CO:SNTL", Data: []snotel.ElementData{{
		StationElement: snotel.StationElement{ElementCode: "PRCP"},
		Values: []snotel.Value{
			{Date: "2026-12-01", Value: ptr(0.3)},
			{Date: "2026-12-02", Value: nil},
			{Date: "2026-12-03", Value: ptr(-0.1)},
			{Date: "2026-12-04", Value: ptr(99)},
			{Date: "2026-12-05", Value: ptr(0)},
		},
	}}}}}
	got, err := MeasuredWater{Provider: p}.DailyWater(forecastscore.Station{Triplet: "713:CO:SNTL"}, "2026-12-01", "2026-12-05")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.elements) != 1 || p.elements[0] != snotel.PrecipIncrementElement {
		t.Errorf("elements = %v", p.elements)
	}
	if len(got) != 2 || got["2026-12-01"] != 0.3 || got["2026-12-05"] != 0 {
		t.Errorf("water = %v, want Dec 1 and Dec 5 only", got)
	}
}

type fakeRuns struct {
	runs        *openmeteo.PreviousRuns
	start, stop string
}

func (f *fakeRuns) GetPreviousRuns(_, _, _ float64, start, end string) (*openmeteo.PreviousRuns, error) {
	f.start, f.stop = start, end
	return f.runs, nil
}

// hourly returns the hours from start, n of them, with value(i) at each.
func hourly(start time.Time, n int, value func(i int) *float64) ([]time.Time, []*float64) {
	times := make([]time.Time, n)
	values := make([]*float64, n)
	for i := range times {
		times[i] = start.Add(time.Duration(i) * time.Hour)
		values[i] = value(i)
	}
	return times, values
}

func TestForecasts_SumsWholeStationDaysAndLeavesOutDaysWithAMissingHour(t *testing.T) {
	mountain := time.FixedZone("UTC-7", -7*3600)
	// Hours from 00:00 UTC on Nov 30 for three days: 0.01 in each, except one null on Dec 2.
	times, values := hourly(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), 72, func(i int) *float64 {
		if i == 60 {
			return nil
		}
		return ptr(0.01)
	})
	runs := &fakeRuns{runs: &openmeteo.PreviousRuns{Times: times, Values: map[string]map[int][]*float64{
		"gfs_seamless": {1: values},
	}}}
	got, err := Forecasts{Provider: runs}.PastForecasts(forecastscore.Station{TimeZone: mountain}, "2026-12-01", "2026-12-02")
	if err != nil {
		t.Fatal(err)
	}
	if runs.start != "2026-11-30" || runs.stop != "2026-12-03" {
		t.Errorf("asked for %s to %s", runs.start, runs.stop)
	}
	if want := len(openmeteo.PreviousRunsModels()) * len(openmeteo.PreviousRunsDaysAhead); len(got) != want {
		t.Fatalf("got %d forecasts, want %d", len(got), want)
	}
	var gfs1 map[string]float64
	for _, f := range got {
		if f.Model == "gfs_seamless" && f.DaysAhead == 1 {
			gfs1 = f.Daily
		} else if len(f.Daily) != 0 {
			t.Errorf("%s day %d: %v, want no values", f.Model, f.DaysAhead, f.Daily)
		}
	}
	// Dec 1 at the station is 07:00 UTC Dec 1 to 07:00 UTC Dec 2: hour stamps 08:00 Dec 1 to 07:00 Dec 2.
	if v, ok := gfs1["2026-12-01"]; !ok || v < 0.2399 || v > 0.2401 {
		t.Errorf("Dec 1 = %v (%v), want 0.24", v, ok)
	}
	// Hour 60 (12:00 UTC Dec 2) is in the station's Dec 2: left out, not 0.
	if _, ok := gfs1["2026-12-02"]; ok {
		t.Errorf("Dec 2 = %v, want no value", gfs1["2026-12-02"])
	}
}
