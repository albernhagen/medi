package snowpack

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"medi/internal/providers/snotel"
)

// mapStation is a SNOTEL station the given miles due north of the test point.
func mapStation(id string, miles float64) snotel.Station {
	return snotel.Station{StationTriplet: id + ":CO:SNTL", StationID: id, NetworkCode: "SNTL", Name: "Station " + id,
		Elevation: 10000, Latitude: redLat + miles/69.0934, Longitude: redLon, DataTimeZone: -8}
}

// depthOn answers for one station with one depth.
func depthOn(id, date string, depth float64) []snotel.StationData {
	return readings(id+":CO:SNTL", map[string][]snotel.Value{"SNWD": {v(date, depth)}})
}

func ids(stations []StationReadings) []string {
	out := []string{}
	for _, r := range stations {
		out = append(out, r.Station.ID)
	}
	return out
}

func TestGetMapStations_EveryStationWithin50MilesNearestFirstFromOneCall(t *testing.T) {
	p := &fakeProvider{
		stations: []snotel.Station{mapStation("4", 49), mapStation("1", 1), mapStation("5", 51), mapStation("3", 30), mapStation("2", 16)},
		readings: map[string][]snotel.StationData{},
	}
	for _, id := range []string{"2", "3", "4", "5"} {
		p.readings[id+":CO:SNTL"] = depthOn(id, "2026-12-26", 30)
	}
	p.readings["1:CO:SNTL"] = readings("1:CO:SNTL", map[string][]snotel.Value{
		"SNWD": {v("2026-12-25", 44), v("2026-12-26", 48)}, "WTEQ": {v("2026-12-26", 12.4)},
	})
	s, _ := newTestService(p)
	got, err := s.GetMapStations(redLat, redLon)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"1", "2", "3", "4"}; !slices.Equal(ids(got.Stations), want) {
		t.Fatalf("stations = %v, want %v", ids(got.Stations), want)
	}
	first := got.Stations[0]
	is(t, "depth", first.DepthIn, 48)
	is(t, "24h", first.NewSnow24hIn, 4)
	is(t, "water", first.WaterIn, 12.4)
	if first.Date != "2026-12-26" || first.Station.DistanceMiles != 1 || !first.FetchedAt.Equal(now) {
		t.Errorf("first = %+v", first)
	}
	isNil(t, "24h with no depth the day before", got.Stations[1].NewSnow24hIn)
	isNil(t, "water not sent", got.Stations[1].WaterIn)
	if len(p.batchCalls) != 1 || len(p.batchCalls[0]) != 4 || len(p.readingCalls) != 0 {
		t.Errorf("batch calls = %v, single calls = %v; want one batch of the 4 stations in range", p.batchCalls, p.readingCalls)
	}
	if p.lastBegin != "2026-12-23" || p.lastEnd != "2026-12-27" || !slices.Equal(p.lastElements, []string{"SNWD", "WTEQ"}) {
		t.Errorf("asked for %v from %s to %s", p.lastElements, p.lastBegin, p.lastEnd)
	}
	if len(got.Sources) != 1 || got.Sources[0].Name != SourceName || got.Sources[0].Failed {
		t.Errorf("sources = %+v", got.Sources)
	}
}

func TestGetMapStations_StaleIsLeftOutAndAMissingDepthIsNil(t *testing.T) {
	p := &fakeProvider{
		stations: []snotel.Station{mapStation("1", 1), mapStation("2", 2), mapStation("3", 3), mapStation("4", 4)},
		readings: map[string][]snotel.StationData{
			// Today is 2026-12-27: 4 days old is stale, 3 is not, and its rise needs the 5th day back.
			"1:CO:SNTL": depthOn("1", "2026-12-23", 40),
			"2:CO:SNTL": readings("2:CO:SNTL", map[string][]snotel.Value{"SNWD": {v("2026-12-23", 40), v("2026-12-24", 43)}}),
			"3:CO:SNTL": readings("3:CO:SNTL", map[string][]snotel.Value{"SNWD": {{Date: "2026-12-26"}}, "WTEQ": {v("2026-12-26", 9)}}),
			// Station 4 sends nothing.
		},
	}
	s, _ := newTestService(p)
	got, err := s.GetMapStations(redLat, redLon)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"2", "3"}; !slices.Equal(ids(got.Stations), want) {
		t.Fatalf("stations = %v, want %v", ids(got.Stations), want)
	}
	is(t, "24h", got.Stations[0].NewSnow24hIn, 3)
	isNil(t, "depth", got.Stations[1].DepthIn)
	isNil(t, "24h", got.Stations[1].NewSnow24hIn)
	is(t, "water", got.Stations[1].WaterIn, 9)
}

func TestGetMapStations_AtMost60TheNearest(t *testing.T) {
	p := &fakeProvider{readings: map[string][]snotel.StationData{}}
	for i := 70; i >= 1; i-- {
		id := fmt.Sprint(i)
		p.stations = append(p.stations, mapStation(id, float64(i)*0.6))
		p.readings[id+":CO:SNTL"] = depthOn(id, "2026-12-26", 10)
	}
	// A triplet the client would refuse, which would fail the whole batch.
	bad := mapStation("99", 0.1)
	bad.StationTriplet = "99:Colorado:SNTL"
	p.stations = append(p.stations, bad)
	s, _ := newTestService(p)
	got, err := s.GetMapStations(redLat, redLon)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Stations) != 60 || got.Stations[0].Station.ID != "1" || got.Stations[59].Station.ID != "60" {
		t.Errorf("got %d stations: %v", len(got.Stations), ids(got.Stations))
	}
	if len(p.batchCalls) != 1 || len(p.batchCalls[0]) != 60 || slices.Contains(p.batchCalls[0], bad.StationTriplet) {
		t.Errorf("batch calls = %v, want one of 60 valid stations", p.batchCalls)
	}
}

func TestGetMapStations_ReadingsAreKeptForAnHourForTheSameStations(t *testing.T) {
	p := &fakeProvider{
		stations: []snotel.Station{mapStation("1", 1), mapStation("2", 10)},
		readings: map[string][]snotel.StationData{"1:CO:SNTL": depthOn("1", "2026-12-26", 10)},
	}
	s, c := newTestService(p)
	ask := func(latitude float64) MapStations {
		t.Helper()
		got, err := s.GetMapStations(latitude, redLon)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	ask(redLat)
	c.t = now.Add(59 * time.Minute)
	// North of both stations they are in the other order: still the same set.
	if got := ask(redLat + 0.2); len(got.Stations) != 1 || !got.Stations[0].FetchedAt.Equal(now) {
		t.Errorf("from the north: %+v", got.Stations)
	}
	if len(p.batchCalls) != 1 {
		t.Errorf("batch calls = %d within the hour, want 1", len(p.batchCalls))
	}
	c.t = now.Add(61 * time.Minute)
	ask(redLat)
	if len(p.batchCalls) != 2 || p.stationCalls != 1 {
		t.Errorf("batch calls %d, station list calls %d after an hour; want 2 and 1", len(p.batchCalls), p.stationCalls)
	}
}

func TestGetMapStations_GivenTheDaysCallsAreSpent_ThenItFailsUntilTheNextDay(t *testing.T) {
	p := &fakeProvider{
		stations: []snotel.Station{mapStation("1", 1)},
		readings: map[string][]snotel.StationData{"1:CO:SNTL": depthOn("1", "2026-12-27", 10)},
	}
	s, c := newTestService(p)
	s.mapCalls.limit = 1
	if _, err := s.GetMapStations(redLat, redLon); err != nil {
		t.Fatal(err)
	}
	c.t = now.Add(2 * time.Hour)
	if _, err := s.GetMapStations(redLat, redLon); !errors.Is(err, errMapDailyCap) || len(p.batchCalls) != 1 {
		t.Errorf("err = %v after %d calls, want the cap and 1 call", err, len(p.batchCalls))
	}
	c.t = now.Add(24 * time.Hour)
	if _, err := s.GetMapStations(redLat, redLon); err != nil || len(p.batchCalls) != 2 {
		t.Errorf("next day: err = %v after %d calls", err, len(p.batchCalls))
	}
}

func TestGetMapStations_NoStationInRangeAndBadPoints(t *testing.T) {
	p := recordedProvider(t)
	bc := newFakeBC()
	s := bcService(p, bc)
	got, err := s.GetMapStations(mtWashLat, mtWashLon)
	if err != nil {
		t.Fatal(err)
	}
	if got.Stations == nil || len(got.Stations) != 0 || len(p.batchCalls) != 0 {
		t.Errorf("got %#v after %d calls, want an empty list and none", got.Stations, len(p.batchCalls))
	}
	if bc.stationCalls != 0 || bc.readingsCalls != 0 {
		t.Errorf("British Columbia asked %d/%d times for a US point", bc.stationCalls, bc.readingsCalls)
	}
	if _, err := s.GetMapStations(91, 0); !errors.Is(err, ErrInvalidLatitude) {
		t.Errorf("err = %v", err)
	}
	if _, err := s.GetMapStations(0, 181); !errors.Is(err, ErrInvalidLongitude) {
		t.Errorf("err = %v", err)
	}
}

// borderMap is the SNOTEL station of borderSnotel and, north of it, British Columbia's stations: one 30
// miles from the point, past the table's 15, and one with no recent reading.
func borderMap() (*fakeProvider, *fakeBC) {
	return borderSnotel(), &fakeBC{
		stations: []NetworkStation{
			{ID: "2B00P", Name: "Far Creek", ElevationFt: 6000, Latitude: 49.43, Longitude: -117.70, URL: BCSourceURL},
			{ID: "2B99P", Name: "Stale Ridge", Latitude: 49.02, Longitude: -117.70},
		},
		readings: NetworkReadings{FetchedAt: bcNow, Stations: map[string]StationSeries{
			"2B00P": {DepthIn: []Reading{hoursAgo(26, 18), hoursAgo(2, 20)}, AirTempF: []Reading{hoursAgo(2, 14)}},
			"2B99P": {DepthIn: []Reading{hoursAgo(49, 3)}},
		}},
	}
}

func TestGetMapStations_GivenAPointNearBritishColumbia_ThenItsStationsAndTheLicence(t *testing.T) {
	p, bc := borderMap()
	got, err := bcService(p, bc).GetMapStations(49.0, -117.70)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"999", "2B00P"}; !slices.Equal(ids(got.Stations), want) {
		t.Fatalf("stations = %v, want %v", ids(got.Stations), want)
	}
	far := got.Stations[1]
	if far.Station.Network != NetworkBC || far.Station.DistanceMiles != 29.7 || far.Date != "2026-12-29" {
		t.Errorf("station = %+v on %s", far.Station, far.Date)
	}
	is(t, "depth", far.DepthIn, 20)
	is(t, "24h", far.NewSnow24hIn, 2)
	isNil(t, "water", far.WaterIn)
	if len(got.Sources) != 2 || got.Sources[1].Attribution != BCAttribution || got.Sources[1].Failed {
		t.Errorf("sources = %+v", got.Sources)
	}
}

func TestGetMapStations_GivenOneSourceFails_ThenTheOthersStationsAndTheFailedOneNamed(t *testing.T) {
	down := errors.New("503")
	tests := []struct {
		name       string
		sourceDown func(*fakeProvider, *fakeBC)
		want       []string
		failed     []bool
	}{
		{"SNOTEL list", func(p *fakeProvider, _ *fakeBC) { p.stationsErr = down }, []string{"2B00P"}, []bool{true, false}},
		{"SNOTEL readings", func(p *fakeProvider, _ *fakeBC) { p.batchErr = down }, []string{"2B00P"}, []bool{true, false}},
		{"British Columbia list", func(_ *fakeProvider, bc *fakeBC) { bc.stationsErr = down }, []string{"999"}, []bool{false, true}},
		{"British Columbia readings", func(_ *fakeProvider, bc *fakeBC) { bc.readingsErr = down }, []string{"999"}, []bool{false, true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, bc := borderMap()
			tt.sourceDown(p, bc)
			got, err := bcService(p, bc).GetMapStations(49.0, -117.70)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(ids(got.Stations), tt.want) {
				t.Errorf("stations = %v, want %v", ids(got.Stations), tt.want)
			}
			if len(got.Sources) != 2 || got.Sources[0].Failed != tt.failed[0] || got.Sources[1].Failed != tt.failed[1] {
				t.Errorf("sources = %+v, want failed %v", got.Sources, tt.failed)
			}
		})
	}
}

func TestGetMapStations_GivenEverySourceFails_ThenAnError(t *testing.T) {
	down := errors.New("503")
	p, bc := borderMap()
	p.batchErr, bc.readingsErr = down, down
	if _, err := bcService(p, bc).GetMapStations(49.0, -117.70); !errors.Is(err, down) {
		t.Errorf("err = %v, want the source's", err)
	}
	s, _ := newTestService(&fakeProvider{stationsErr: down})
	if _, err := s.GetMapStations(redLat, redLon); !errors.Is(err, down) {
		t.Errorf("err = %v, want the list's failure", err)
	}
}
