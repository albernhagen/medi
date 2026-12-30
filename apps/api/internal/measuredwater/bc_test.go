package measuredwater

import (
	"context"
	"errors"
	"testing"

	"medi/internal/providers/snotel"
	"medi/internal/snowpack"
)

type fakeBC struct {
	stations    []snowpack.NetworkStation
	stationsErr error
	days        map[string][]snowpack.DailyWater
	listCalls   int
	asked       []string
}

func (f *fakeBC) Stations() ([]snowpack.NetworkStation, error) {
	f.listCalls++
	return f.stations, f.stationsErr
}

func (f *fakeBC) DailyWater(id string) ([]snowpack.DailyWater, error) {
	f.asked = append(f.asked, id)
	d, ok := f.days[id]
	if !ok {
		return nil, errors.New("down")
	}
	return d, nil
}

// bcWater is a station's daily readings from 2026-12-21 to 2026-12-29 (UTC): the pillow rises 0.3 a day and
// the gauge 0.2, so each day's water is 0.3.
func bcWater() []snowpack.DailyWater {
	var out []snowpack.DailyWater
	for i := 0; i < 9; i++ {
		out = append(out, snowpack.DailyWater{Date: "2026-12-2" + string(rune('1'+i)),
			WaterIn: ptr(20 + 0.3*float64(i)), PrecipIn: ptr(30 + 0.2*float64(i))})
	}
	return out
}

// rogers is the Rogers Pass benchmark site: 4,364 ft.
var rogers = BenchmarkSites[0]

func TestRun_GivenAnAreaNearBC_ThenStoresItsNearestBCStationInRangeInUTCDays(t *testing.T) {
	bc := &fakeBC{
		stations: []snowpack.NetworkStation{
			{ID: "2A99P", Name: "Near", ElevationFt: 5000, Latitude: 51.33, Longitude: -117.48},
			// Nearer, but 2,000 ft above the site: out of range.
			{ID: "2A98P", Name: "High", ElevationFt: 6400, Latitude: 51.30, Longitude: -117.51},
			// No elevation: left out.
			{ID: "2A97P", Name: "Unknown", Latitude: 51.30, Longitude: -117.52},
		},
		days: map[string][]snowpack.DailyWater{"2A99P": bcWater()},
	}
	store := &fakeStore{}
	// The site's elevation is known, so no lookup is made: the elevations fake has none.
	s := newTestService(&fakeProvider{stations: []snotel.Station{rawStation("713:CO:SNTL", 37.89, -107.71, 11000)}},
		fakeElevations{}, store, Options{BC: bc})
	r, err := s.Run(context.Background(), []Area{rogers})
	if err != nil {
		t.Fatal(err)
	}
	if r.Stations != 1 || r.BCStations != 1 || r.Unmatched != 0 || r.NoElevation != 0 || !r.Complete() {
		t.Errorf("report = %+v", r)
	}
	if len(bc.asked) != 1 || bc.asked[0] != "2A99P" {
		t.Errorf("asked %v, want 2A99P only", bc.asked)
	}
	if len(store.days) != Days {
		t.Fatalf("stored %d days, want %d", len(store.days), Days)
	}
	first, last := store.days[0], store.days[Days-1]
	// now is 2026-12-30 18:00 UTC, so the last whole UTC day is 2026-12-29.
	if first.Date != "2026-12-23" || last.Date != "2026-12-29" || last.Triplet != "BC:2A99P" || last.Network != snowpack.NetworkBC {
		t.Errorf("first %+v, last %+v", first, last)
	}
	if last.WaterIn == nil || *last.WaterIn != 0.3 || *last.PRECGainIn != 0.2 || *last.WTEQGainIn != 0.3 {
		t.Errorf("last = water %s, gauge %s, pillow %s; want 0.3, 0.2, 0.3", show(last.WaterIn), show(last.PRECGainIn), show(last.WTEQGainIn))
	}
}

func TestRun_GivenAUSArea_ThenBCIsNeverAsked(t *testing.T) {
	bc := &fakeBC{}
	p := &fakeProvider{stations: []snotel.Station{rawStation("713:CO:SNTL", 37.89, -107.71, 11000)}}
	r, err := newTestService(p, fakeElevations{{37.9, -107.7}: 10500}, &fakeStore{}, Options{BC: bc}).
		Run(context.Background(), []Area{{Latitude: 37.9, Longitude: -107.7}})
	if err != nil || bc.listCalls != 0 || r.BCStations != 0 || r.Stations != 1 {
		t.Errorf("report %+v, err %v, BC list asked %d times", r, err, bc.listCalls)
	}
}

func TestRun_GivenNoBCStationInRange_ThenTheAreaIsUnmatchedAndTheRunComplete(t *testing.T) {
	bc := &fakeBC{stations: []snowpack.NetworkStation{{ID: "1A01P", ElevationFt: 6000, Latitude: 52.86, Longitude: -118.53}}}
	p := &fakeProvider{stations: []snotel.Station{rawStation("713:CO:SNTL", 37.89, -107.71, 11000)}}
	r, err := newTestService(p, fakeElevations{}, &fakeStore{}, Options{BC: bc}).Run(context.Background(), []Area{rogers})
	if err != nil || r.Unmatched != 1 || r.Stations != 0 || !r.Complete() || len(bc.asked) != 0 {
		t.Errorf("report %+v, err %v, asked %v", r, err, bc.asked)
	}
}

func TestRun_GivenTheBCListOrAStationFails_ThenTheRunIsIncompleteWithNoError(t *testing.T) {
	p := &fakeProvider{stations: []snotel.Station{rawStation("713:CO:SNTL", 37.89, -107.71, 11000)}}
	listDown := &fakeBC{stationsErr: errors.New("cap")}
	r, err := newTestService(p, fakeElevations{}, &fakeStore{}, Options{BC: listDown}).Run(context.Background(), []Area{rogers, rogers})
	if err != nil || !r.BCListFailed || r.Complete() || listDown.listCalls != 1 {
		t.Errorf("list down: report %+v, err %v, list asked %d times", r, err, listDown.listCalls)
	}
	stationDown := &fakeBC{stations: []snowpack.NetworkStation{{ID: "2A99P", ElevationFt: 5000, Latitude: 51.33, Longitude: -117.48}}}
	store := &fakeStore{}
	r, err = newTestService(p, fakeElevations{}, store, Options{BC: stationDown}).Run(context.Background(), []Area{rogers})
	if err != nil || r.Skipped != 1 || r.Complete() || len(store.days) != 0 {
		t.Errorf("station down: report %+v, err %v, stored %d", r, err, len(store.days))
	}
}

func TestBCDays_AMissingDayIsMissingNotZero(t *testing.T) {
	raw := bcWater()
	raw[7].WaterIn, raw[7].PrecipIn = nil, nil // 2026-12-28
	raw[8].PrecipIn = nil                      // 2026-12-29: the pillow alone, but the day before is missing
	days := bcDays("BC:2A99P", raw, now.AddDate(0, 0, -1))
	if d := days[Days-2]; d.WaterIn != nil || d.Date != "2026-12-28" {
		t.Errorf("2026-12-28 = %+v, want missing", d)
	}
	if d := days[Days-1]; d.WaterIn != nil {
		t.Errorf("2026-12-29 = %s, want missing", show(d.WaterIn))
	}
	if got := withReadings(days); len(got) != Days-2 {
		t.Errorf("%d days with readings, want %d", len(got), Days-2)
	}
}

func TestNightly_RecordsTheBenchmarkSitesWithNoSavedAreas(t *testing.T) {
	bc := &fakeBC{
		stations: []snowpack.NetworkStation{{ID: "2A99P", ElevationFt: 5000, Latitude: 51.33, Longitude: -117.48}},
		days:     map[string][]snowpack.DailyWater{"2A99P": bcWater()},
	}
	store := &fakeStore{}
	p := &fakeProvider{stations: []snotel.Station{rawStation("713:CO:SNTL", 37.89, -107.71, 11000)}}
	s := newTestService(p, fakeElevations{}, store, Options{BC: bc})
	r, _, err := s.Nightly(context.Background(), "2026-12-30", &fakeRuns{done: map[string]bool{}},
		func(context.Context) ([]Area, int, error) { return nil, 0, nil })
	if err != nil || r.BCStations != 1 || len(store.days) != Days {
		t.Errorf("report %+v, err %v, stored %d", r, err, len(store.days))
	}
}
