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

type fakeBC struct {
	stations    []snowpack.NetworkStation
	days        []snowpack.DailyWater
	err         error
	stationCall int
	asked       string
}

func (f *fakeBC) Stations() ([]snowpack.NetworkStation, error) {
	f.stationCall++
	return f.stations, f.err
}

func (f *fakeBC) DailyWater(id string) ([]snowpack.DailyWater, error) {
	f.asked = id
	return f.days, f.err
}

// bcStation is about 2.6 miles from a point at Rogers Pass, BC (51.30, -117.52).
var bcStation = snowpack.NetworkStation{ID: "2A99P", Name: "Glacier Ridge", ElevationFt: 6200, Latitude: 51.33, Longitude: -117.48, URL: snowpack.BCSourceURL}

func TestStations_GivenNoSnotelStationNearBC_ThenTheNearestBCStationInUTC(t *testing.T) {
	bc := &fakeBC{stations: []snowpack.NetworkStation{bcStation, {ID: "1A01P", Name: "Far Away", Latitude: 52.86, Longitude: -118.53}}}
	st, err := Stations{Depths: fakeDepths{err: snowpack.ErrNoStation}, BC: bc}.NearestStation(51.30, -117.52)
	if err != nil {
		t.Fatal(err)
	}
	if st.ID != "2A99P" || st.Triplet != "BC:2A99P" || st.Network != snowpack.NetworkBC || st.TimeZone != time.UTC || st.DistanceMiles <= 0 || st.DistanceMiles > 5 {
		t.Errorf("station = %+v", st)
	}
}

func TestStations_GivenASnotelStation_ThenBCIsNeverAsked(t *testing.T) {
	bc := &fakeBC{stations: []snowpack.NetworkStation{bcStation}}
	st, err := Stations{Depths: fakeDepths{depth: &snowpack.SnowDepth{Station: snowpack.Station{ID: "713", Triplet: "713:CO:SNTL"}}}, BC: bc}.NearestStation(49.0, -117.5)
	if err != nil || st.Network != snowpack.NetworkSNOTEL || bc.stationCall != 0 {
		t.Errorf("station = %+v, err = %v, BC asked %d times", st, err, bc.stationCall)
	}
}

func TestStations_GivenNoBCStationInRangeOrAPointFarFromBC_ThenErrNoStation(t *testing.T) {
	bc := &fakeBC{stations: []snowpack.NetworkStation{bcStation}}
	// Calgary is near the province but has no station within 25 miles; Colorado is far from it, so BC is
	// asked only for Calgary.
	for _, p := range [][2]float64{{51.05, -114.07}, {39.1, -107.6}} {
		_, err := Stations{Depths: fakeDepths{err: snowpack.ErrNoStation}, BC: bc}.NearestStation(p[0], p[1])
		if !errors.Is(err, forecastscore.ErrNoStation) {
			t.Errorf("%v: err = %v, want ErrNoStation", p, err)
		}
	}
	if bc.stationCall != 1 {
		t.Errorf("BC asked %d times, want once (Calgary only)", bc.stationCall)
	}
}

func TestStations_GivenTheBCListFails_ThenAnErrorNotNoStation(t *testing.T) {
	cause := errors.New("cap")
	_, err := Stations{Depths: fakeDepths{err: snowpack.ErrNoStation}, BC: &fakeBC{err: cause}}.NearestStation(51.30, -117.52)
	if !errors.Is(err, cause) || errors.Is(err, forecastscore.ErrNoStation) {
		t.Errorf("err = %v, want the cause", err)
	}
}

func TestMeasuredWater_GivenABCStation_ThenTheLargerGainFlooredAtZero(t *testing.T) {
	bc := &fakeBC{days: []snowpack.DailyWater{
		{Date: "2026-12-25", WaterIn: ptr(10), PrecipIn: ptr(20)},
		// Gauge +0.4, pillow +0.6: 0.6.
		{Date: "2026-12-26", WaterIn: ptr(10.6), PrecipIn: ptr(20.4)},
		// No gauge: the pillow alone, -0.2 floored at 0.
		{Date: "2026-12-27", WaterIn: ptr(10.4)},
		// No reading at all: missing, not 0.
		{Date: "2026-12-28"},
		// The day before had no reading: missing.
		{Date: "2026-12-29", WaterIn: ptr(11), PrecipIn: ptr(21)},
		// Outside the period.
		{Date: "2026-12-30", WaterIn: ptr(12), PrecipIn: ptr(22)},
	}}
	st := forecastscore.Station{ID: "2A99P", Triplet: "BC:2A99P", Network: snowpack.NetworkBC}
	got, err := MeasuredWater{BC: bc}.DailyWater(st, "2026-12-26", "2026-12-29")
	if err != nil {
		t.Fatal(err)
	}
	if bc.asked != "2A99P" {
		t.Errorf("asked %q, want the station id", bc.asked)
	}
	want := map[string]float64{"2026-12-26": 0.6, "2026-12-27": 0}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for d, v := range want {
		if g, ok := got[d]; !ok || g != v {
			t.Errorf("%s = %v (present %v), want %v", d, g, ok, v)
		}
	}
}

func TestMeasuredWater_GivenABCStationAndTheSourceFails_ThenAnError(t *testing.T) {
	cause := errors.New("down")
	st := forecastscore.Station{ID: "2A99P", Network: snowpack.NetworkBC}
	if _, err := (MeasuredWater{BC: &fakeBC{err: cause}}).DailyWater(st, "2026-12-26", "2026-12-29"); !errors.Is(err, cause) {
		t.Errorf("err = %v, want the cause", err)
	}
	if _, err := (MeasuredWater{}).DailyWater(st, "2026-12-26", "2026-12-29"); err == nil {
		t.Error("no BC source: want an error")
	}
}
