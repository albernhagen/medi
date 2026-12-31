package snowpack

import (
	"errors"
	"slices"
	"testing"
	"time"

	"medi/internal/providers/snotel"
)

func TestGetStationReadings_TheTablesReadingsFromItsCache(t *testing.T) {
	p := &fakeProvider{stations: []snotel.Station{mapStation("1", 1)}, readings: map[string][]snotel.StationData{"1:CO:SNTL": depthOn("1", "2026-12-26", 30)}}
	s, _ := newTestService(p)
	table, err := s.GetNearbyStations(redLat, redLon)
	if err != nil || len(table.Stations) != 1 {
		t.Fatalf("%+v, %v", table, err)
	}
	got, err := s.GetStationReadings(table.Stations[0].Station)
	if err != nil || got == nil || got.Date != "2026-12-26" {
		t.Fatalf("%+v, %v", got, err)
	}
	is(t, "depth", got.DepthIn, 30)
	if len(p.readingCalls) != 1 {
		t.Errorf("%d calls, want the table's one", len(p.readingCalls))
	}
}

func TestGetStationReadings_BritishColumbiaAlbertaAndFailures(t *testing.T) {
	bc := newFakeBC()
	s := bcService(&fakeProvider{}, bc)
	got, err := s.GetStationReadings(Station{ID: "2B08P", Network: NetworkBC})
	if err != nil || got == nil || !got.ReadingAt.Equal(bcNow.Add(-2*time.Hour)) {
		t.Fatalf("%+v, %v", got, err)
	}
	is(t, "depth", got.DepthIn, 65)
	for name, st := range map[string]Station{"stale": {ID: "2B99P", Network: NetworkBC}, "Alberta": {ID: "05BB803", Network: NetworkAB}} {
		if got, err := s.GetStationReadings(st); got != nil || err != nil {
			t.Errorf("%s: %+v, %v, want nothing", name, got, err)
		}
	}
	bc.readingsErr = errors.New("down")
	if _, err := s.GetStationReadings(Station{ID: "2B08P", Network: NetworkBC}); !errors.Is(err, bc.readingsErr) {
		t.Errorf("err = %v", err)
	}
}

func TestStationsAround_TheTablesStationsThenTheMapsEachOnce(t *testing.T) {
	p := &fakeProvider{readings: map[string][]snotel.StationData{}}
	for _, st := range []struct {
		id    string
		miles float64
	}{{"1", 1}, {"2", 2}, {"3", 3}, {"4", 4}, {"5", 40}} {
		p.stations = append(p.stations, mapStation(st.id, st.miles))
		p.readings[st.id+":CO:SNTL"] = readings(st.id+":CO:SNTL", map[string][]snotel.Value{"SNWD": {v("2026-12-23", 25), v("2026-12-26", 30)}})
	}
	s, _ := newTestService(p)
	got, err := StationsAround(s, redLat, redLon, 50)
	if err != nil || !slices.Equal(ids(got.Stations), []string{"1", "2", "3", "4", "5"}) {
		t.Fatalf("%v, %v", ids(got.Stations), err)
	}
	is(t, "a table station's 3-day snow", got.Stations[2].NewSnow3dIn, 5)
	isNil(t, "a map station's 3-day snow", got.Stations[3].NewSnow3dIn)
	is(t, "a map station's depth", got.Stations[3].DepthIn, 30)
	if len(got.Sources) != 1 || got.Sources[0].Failed {
		t.Errorf("sources = %+v", got.Sources)
	}
	if got, err = StationsAround(s, redLat, redLon, 3); err != nil || !slices.Equal(ids(got.Stations), []string{"1", "2", "3"}) {
		t.Errorf("within 3 miles: %v, %v", ids(got.Stations), err)
	}
	if _, err := StationsAround(s, 91, 0, 50); !errors.Is(err, ErrInvalidLatitude) {
		t.Errorf("a bad latitude: %v", err)
	}
}

// halfService answers one of the two calls and fails the other.
type halfService struct {
	Service
	near               NearbyStations
	around             MapStations
	nearErr, aroundErr error
}

func (h halfService) GetNearbyStations(float64, float64) (NearbyStations, error) {
	return h.near, h.nearErr
}
func (h halfService) GetMapStations(float64, float64) (MapStations, error) {
	return h.around, h.aroundErr
}

func TestStationsAround_OneFailedAnswerLeavesTheOthersStationsAndMarksTheSources(t *testing.T) {
	down := errors.New("down")
	one := []StationReadings{{Station: Station{ID: "1", Network: NetworkSNOTEL, DistanceMiles: 1}}}
	unavailable := []Station{{ID: "1", Network: NetworkSNOTEL, DistanceMiles: 1}, {ID: "2", Network: NetworkSNOTEL, DistanceMiles: 2}}
	sources := []SourceStatus{{Network: NetworkSNOTEL}}

	got, err := StationsAround(halfService{near: NearbyStations{Stations: one, Sources: sources}, aroundErr: down}, 0, 0, 50)
	if err != nil || len(got.Stations) != 1 || len(got.Sources) != 1 || !got.Sources[0].Failed {
		t.Errorf("the map failed: %+v, %v", got, err)
	}
	got, err = StationsAround(halfService{around: MapStations{Stations: one, Sources: sources}, nearErr: down}, 0, 0, 50)
	if err != nil || len(got.Stations) != 1 || !got.Sources[0].Failed {
		t.Errorf("the table failed: %+v, %v", got, err)
	}
	if _, err = StationsAround(halfService{nearErr: down, aroundErr: down}, 0, 0, 50); !errors.Is(err, down) {
		t.Errorf("both failed: %v", err)
	}
	// The map has station 1's readings, so only station 2 is missing.
	got, err = StationsAround(halfService{near: NearbyStations{Unavailable: unavailable, Sources: sources}, around: MapStations{Stations: one, Sources: sources}}, 0, 0, 50)
	if err != nil || len(got.Unavailable) != 1 || got.Unavailable[0].ID != "2" {
		t.Errorf("unavailable = %+v, %v", got.Unavailable, err)
	}
}
