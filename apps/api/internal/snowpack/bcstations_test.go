package snowpack

import (
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"medi/internal/providers/snotel"
)

// bcNow is 2026-12-29 20:00 UTC, 12:00 in British Columbia's UTC-8.
var bcNow = time.Date(2026, 12, 29, 20, 0, 0, 0, time.UTC)

// fakeBC is a British Columbia network with two active stations near St. Leon Creek and one far north.
type fakeBC struct {
	mu            sync.Mutex
	stations      []NetworkStation
	stationsErr   error
	readings      NetworkReadings
	readingsErr   error
	stationCalls  int
	readingsCalls int
}

func (f *fakeBC) Stations() ([]NetworkStation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stationCalls++
	return f.stations, f.stationsErr
}

func (f *fakeBC) Readings() (NetworkReadings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.readingsCalls++
	return f.readings, f.readingsErr
}

func (f *fakeBC) DailyWater(string) ([]DailyWater, error) { return nil, nil }

// hoursAgo is a reading the given hours before bcNow.
func hoursAgo(h int, value float64) Reading {
	return Reading{Time: bcNow.Add(-time.Duration(h) * time.Hour), Value: value}
}

func newFakeBC() *fakeBC {
	return &fakeBC{
		stations: []NetworkStation{
			{ID: "2B08P", Name: "St. Leon Creek", ElevationFt: 5906, Latitude: 50.43417, Longitude: -117.70121, URL: BCSourceURL},
			{ID: "2B99P", Name: "Stale Ridge", ElevationFt: 6890, Latitude: 50.45, Longitude: -117.65, URL: BCSourceURL},
			{ID: "1A01P", Name: "Yellowhead Lake", ElevationFt: 6060, Latitude: 52.86, Longitude: -118.53, URL: BCSourceURL},
		},
		readings: NetworkReadings{FetchedAt: bcNow.Add(-10 * time.Minute), Stations: map[string]StationSeries{
			"2B08P": {
				// Newest depth 2 hours ago; 24, 72 and 168 hours before it.
				DepthIn: []Reading{hoursAgo(170, 55.1), hoursAgo(74, 59.1), hoursAgo(26, 60), hoursAgo(2, 65)},
				WaterIn: []Reading{hoursAgo(26, 14.8), hoursAgo(1, 14.9)},
				// No temperature: St. Leon Creek is missing from the temperature file.
			},
			// Only a reading older than 48 hours.
			"2B99P": {WaterIn: []Reading{hoursAgo(49, 3.9)}},
		}},
	}
}

// stLeon is a point about 2.3 miles south of St. Leon Creek.
const stLeonLat, stLeonLon = 50.40, -117.70

func bcService(snotelProvider *fakeProvider, bc *fakeBC) Service {
	return NewServiceWithProviders(snotelProvider, bc, slog.New(slog.DiscardHandler), func() time.Time { return bcNow })
}

func TestGetNearbyStations_GivenAPointInBritishColumbia_ThenItsStationsInTheSameShape(t *testing.T) {
	bc := newFakeBC()
	got, err := bcService(&fakeProvider{stations: []snotel.Station{}}, bc).GetNearbyStations(stLeonLat, stLeonLon)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Stations) != 1 {
		t.Fatalf("stations = %+v, want only St. Leon Creek (Stale Ridge has no reading in 48 hours)", got.Stations)
	}
	r := got.Stations[0]
	st := r.Station
	if st.ID != "2B08P" || st.Network != NetworkBC || st.Name != "St. Leon Creek" || st.ElevationFt != 5906 ||
		st.DistanceMiles != 2.4 || st.URL != BCSourceURL {
		t.Errorf("station = %+v", st)
	}
	if r.Date != "2026-12-29" || !r.ReadingAt.Equal(bcNow.Add(-2*time.Hour)) || !r.FetchedAt.Equal(bcNow.Add(-10*time.Minute)) {
		t.Errorf("date = %s, readingAt = %v, fetchedAt = %v", r.Date, r.ReadingAt, r.FetchedAt)
	}
	is(t, "depth", r.DepthIn, 65)
	is(t, "24h", r.NewSnow24hIn, 5)
	is(t, "3d", r.NewSnow3dIn, 5.9)
	is(t, "7d", r.NewSnow7dIn, 9.9)
	is(t, "water", r.WaterIn, 14.9)
	if r.AirTempF != nil {
		t.Errorf("air temp = %v, want nil: a missing value is never 0", *r.AirTempF)
	}
	if len(got.Unavailable) != 0 {
		t.Errorf("unavailable = %+v", got.Unavailable)
	}
	if len(got.Sources) != 2 || got.Sources[0].Network != NetworkSNOTEL || got.Sources[1].Network != NetworkBC ||
		got.Sources[1].Failed || got.Sources[1].Attribution != BCAttribution || got.Sources[1].Name != BCSourceName {
		t.Errorf("sources = %+v", got.Sources)
	}
}

func TestGetNearbyStations_GivenAPointInColorado_ThenBritishColumbiaIsNotAsked(t *testing.T) {
	bc := newFakeBC()
	got, err := bcService(recordedProvider(t), bc).GetNearbyStations(37.8989, -107.7128)
	if err != nil {
		t.Fatal(err)
	}
	if bc.stationCalls != 0 || bc.readingsCalls != 0 {
		t.Errorf("British Columbia asked %d/%d times, want none", bc.stationCalls, bc.readingsCalls)
	}
	if len(got.Sources) != 1 || got.Sources[0].Name != SourceName || got.Sources[0].Failed {
		t.Errorf("sources = %+v, want SNOTEL only", got.Sources)
	}
}

// borderSnotel is one SNOTEL station just south of the border, with a depth today.
func borderSnotel() *fakeProvider {
	return &fakeProvider{
		stations: []snotel.Station{{StationTriplet: "999:WA:SNTL", StationID: "999", NetworkCode: "SNTL", Name: "Border Ridge",
			Latitude: 48.99, Longitude: -117.70, Elevation: 5000, DataTimeZone: -8}},
		readings: map[string][]snotel.StationData{"999:WA:SNTL": readings("999:WA:SNTL", map[string][]snotel.Value{
			snotel.SnowDepthElement: {v("2026-12-29", 30)},
		})},
	}
}

func TestGetNearbyStations_GivenBritishColumbiaFails_ThenSnotelStationsStillComeBack(t *testing.T) {
	for name, bc := range map[string]*fakeBC{
		"station list": {stationsErr: errors.New("503")},
		"readings": func() *fakeBC {
			f := newFakeBC()
			f.stations = append(f.stations, NetworkStation{ID: "2B00P", Name: "Border Creek", Latitude: 49.01, Longitude: -117.70})
			f.readingsErr = errors.New("503")
			return f
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			got, err := bcService(borderSnotel(), bc).GetNearbyStations(49.0, -117.70)
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Stations) != 1 || got.Stations[0].Station.ID != "999" || got.Stations[0].Station.Network != NetworkSNOTEL {
				t.Errorf("stations = %+v, want the SNOTEL station", got.Stations)
			}
			if len(got.Sources) != 2 || got.Sources[0].Failed || !got.Sources[1].Failed {
				t.Errorf("sources = %+v, want British Columbia failed", got.Sources)
			}
			if name == "readings" && (len(got.Unavailable) != 1 || got.Unavailable[0].ID != "2B00P") {
				t.Errorf("unavailable = %+v, want Border Creek", got.Unavailable)
			}
		})
	}
}

func TestGetNearbyStations_GivenTheSnotelListFails_ThenBritishColumbiaStationsStillComeBack(t *testing.T) {
	got, err := bcService(&fakeProvider{stationsErr: errors.New("503")}, newFakeBC()).GetNearbyStations(stLeonLat, stLeonLon)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Stations) != 1 || got.Stations[0].Station.ID != "2B08P" {
		t.Errorf("stations = %+v", got.Stations)
	}
	if !got.Sources[0].Failed || got.Sources[1].Failed {
		t.Errorf("sources = %+v, want SNOTEL failed", got.Sources)
	}
}

func TestGetNearbyStations_GivenNoStationCameBackAndASourceFailed_ThenAnError(t *testing.T) {
	bc := newFakeBC()
	bc.readingsErr = errors.New("503")
	if _, err := bcService(&fakeProvider{stations: []snotel.Station{}}, bc).GetNearbyStations(stLeonLat, stLeonLon); err == nil {
		t.Error("want an error when British Columbia fails and nothing came back")
	}
	both := bcService(&fakeProvider{stationsErr: errors.New("503")}, &fakeBC{stationsErr: errors.New("503")})
	if _, err := both.GetNearbyStations(stLeonLat, stLeonLon); err == nil {
		t.Error("want an error when both sources fail")
	}
}

func TestGetNearbyStations_GivenBothNetworksInRange_ThenNearestFirstAcrossThem(t *testing.T) {
	bc := newFakeBC()
	bc.stations = append(bc.stations, NetworkStation{ID: "2B00P", Name: "Border Creek", Latitude: 49.05, Longitude: -117.70})
	bc.readings.Stations["2B00P"] = StationSeries{DepthIn: []Reading{hoursAgo(3, 20)}}
	got, err := bcService(borderSnotel(), bc).GetNearbyStations(49.0, -117.70)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Stations) != 2 || got.Stations[0].Station.ID != "999" || got.Stations[1].Station.ID != "2B00P" {
		t.Errorf("stations = %+v, want Border Ridge then Border Creek", got.Stations)
	}
	if bc.readingsCalls != 1 {
		t.Errorf("British Columbia readings asked %d times, want 1", bc.readingsCalls)
	}
}

func TestGetNearbySNOTELStations_GivenThreeNearerBCStations_ThenTheSnotelStationAndBCNotAsked(t *testing.T) {
	bc := newFakeBC()
	// Three fresh British Columbia stations, all nearer the point than Border Ridge (about 6.9 miles south).
	bc.stations = []NetworkStation{
		{ID: "B1", Name: "BC 1", Latitude: 49.09, Longitude: -117.70},
		{ID: "B2", Name: "BC 2", Latitude: 49.10, Longitude: -117.70},
		{ID: "B3", Name: "BC 3", Latitude: 49.11, Longitude: -117.70},
	}
	bc.readings.Stations = map[string]StationSeries{
		"B1": {DepthIn: []Reading{hoursAgo(1, 40)}},
		"B2": {DepthIn: []Reading{hoursAgo(1, 40)}},
		"B3": {DepthIn: []Reading{hoursAgo(1, 40)}},
	}
	svc := bcService(borderSnotel(), bc)

	merged, err := svc.GetNearbyStations(49.09, -117.70)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range merged.Stations {
		if r.Station.Network != NetworkBC {
			t.Fatalf("merged stations = %+v, want the three British Columbia stations only", merged.Stations)
		}
	}

	bc.stationCalls, bc.readingsCalls = 0, 0
	got, err := svc.GetNearbySNOTELStations(49.09, -117.70)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Stations) != 1 || got.Stations[0].Station.ID != "999" {
		t.Errorf("stations = %+v, want Border Ridge", got.Stations)
	}
	if len(got.Sources) != 1 || got.Sources[0].Network != NetworkSNOTEL {
		t.Errorf("sources = %+v, want SNOTEL only", got.Sources)
	}
	if bc.stationCalls != 0 || bc.readingsCalls != 0 {
		t.Errorf("British Columbia asked %d/%d times, want none", bc.stationCalls, bc.readingsCalls)
	}
}

func TestMapHourly(t *testing.T) {
	t.Run("a fall in depth is 0, never below", func(t *testing.T) {
		r, ok := mapHourly(StationSeries{DepthIn: []Reading{hoursAgo(25, 50), hoursAgo(1, 45)}}, bcNow)
		if !ok {
			t.Fatal("not found")
		}
		is(t, "24h", r.NewSnow24hIn, 0)
		if r.NewSnow3dIn != nil || r.NewSnow7dIn != nil {
			t.Errorf("3d/7d = %v/%v, want nil with no depth then", r.NewSnow3dIn, r.NewSnow7dIn)
		}
	})
	t.Run("the newest non-empty value of each, and the date from the depth", func(t *testing.T) {
		// 2026-12-29 04:00 UTC is 2026-12-28 20:00 in UTC-8.
		r, ok := mapHourly(StationSeries{
			DepthIn:  []Reading{hoursAgo(16, 40)},
			WaterIn:  []Reading{hoursAgo(3, 10), hoursAgo(1, 10.1)},
			AirTempF: []Reading{hoursAgo(2, -4.5)},
		}, bcNow)
		if !ok || r.Date != "2026-12-28" {
			t.Fatalf("found %v, date %s", ok, r.Date)
		}
		is(t, "water", r.WaterIn, 10.1)
		is(t, "temp", r.AirTempF, -4.5)
		if r.NewSnow24hIn != nil {
			t.Errorf("24h = %v, want nil", *r.NewSnow24hIn)
		}
	})
	t.Run("no depth: the date of the newest reading, depth nil", func(t *testing.T) {
		r, ok := mapHourly(StationSeries{AirTempF: []Reading{hoursAgo(1, 20)}}, bcNow)
		if !ok || r.DepthIn != nil || r.Date != "2026-12-29" {
			t.Errorf("found %v, depth %v, date %s", ok, r.DepthIn, r.Date)
		}
	})
	t.Run("nothing within 48 hours, or only in the future, is left out", func(t *testing.T) {
		if _, ok := mapHourly(StationSeries{DepthIn: []Reading{hoursAgo(49, 40), hoursAgo(-3, 40)}}, bcNow); ok {
			t.Error("found a station with no reading in 48 hours")
		}
		if _, ok := mapHourly(StationSeries{}, bcNow); ok {
			t.Error("found a station with no readings")
		}
	})
}

func TestMapNetworkStations_DropsStationsWithoutAnIdOrPosition(t *testing.T) {
	got := mapNetworkStations([]NetworkStation{
		{ID: "", Latitude: 50, Longitude: -117},
		{ID: "A", Latitude: 0, Longitude: 0},
		{ID: "B", Latitude: 91, Longitude: -117},
		{ID: "C", Latitude: 50, Longitude: -117},
	})
	if len(got) != 1 || got[0].ID != "C" || got[0].Network != NetworkBC {
		t.Errorf("stations = %+v", got)
	}
}

func TestGetNearbyStations_GivenAUSPointInTheBoxAndTheBCListFails_ThenAnEmptyAnswerNotAnError(t *testing.T) {
	// Northern Idaho: inside bcArea, Border Ridge more than 15 miles away, and British Columbia's list fails.
	got, err := bcService(borderSnotel(), &fakeBC{stationsErr: errors.New("503")}).
		GetNearbyStations(48.5, -116.5)
	if err != nil {
		t.Fatalf("want an empty answer, got %v", err)
	}
	if len(got.Stations) != 0 || len(got.Sources) != 2 || got.Sources[0].Failed || !got.Sources[1].Failed {
		t.Errorf("answer = %+v, want no station and British Columbia marked failed", got)
	}
}

func TestGetNearbyStations_GivenTheNearestBCStationsAreStale_ThenAFresherOneFurtherAway(t *testing.T) {
	bc := newFakeBC()
	bc.stations = []NetworkStation{
		{ID: "S1", Name: "Stale 1", Latitude: 50.401, Longitude: -117.70},
		{ID: "S2", Name: "Stale 2", Latitude: 50.402, Longitude: -117.70},
		{ID: "S3", Name: "Stale 3", Latitude: 50.403, Longitude: -117.70},
		{ID: "F4", Name: "Fresh 4", Latitude: 50.50, Longitude: -117.70},
	}
	bc.readings.Stations = map[string]StationSeries{
		"S1": {DepthIn: []Reading{hoursAgo(60, 40)}},
		"F4": {DepthIn: []Reading{hoursAgo(1, 50)}},
	}
	got, err := bcService(&fakeProvider{stations: []snotel.Station{}}, bc).GetNearbyStations(stLeonLat, stLeonLon)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Stations) != 1 || got.Stations[0].Station.ID != "F4" {
		t.Errorf("stations = %+v, want Fresh 4", got.Stations)
	}
}

// MEDI-934: the adapter leaves out a depth that is less than the water in its snow.
func TestMapHourly_GivenADepthLeftOut(t *testing.T) {
	series := func(leftOut time.Time, depth ...Reading) StationSeries {
		return StationSeries{DepthIn: depth, WaterIn: []Reading{hoursAgo(1, 23.2)}, DepthLeftOut: []time.Time{leftOut}}
	}
	t.Run("the newest: no depth or new snow, not the older one, and the water stands", func(t *testing.T) {
		for _, depth := range [][]Reading{{hoursAgo(26, 79), hoursAgo(5, 79.9)}, nil} {
			r, ok := mapHourly(series(hoursAgo(2, 0).Time, depth...), bcNow)
			if !ok || r.DepthIn != nil || !r.DepthLeftOut || r.NewSnow24hIn != nil {
				t.Errorf("found %v, depth %v, left out %v, 24h %v", ok, r.DepthIn, r.DepthLeftOut, r.NewSnow24hIn)
			}
			is(t, "water", r.WaterIn, 23.2)
			if !r.ReadingAt.Equal(hoursAgo(1, 0).Time) {
				t.Errorf("reading at %v, want the water's hour", r.ReadingAt)
			}
		}
	})
	t.Run("an older one: the newer depth stands", func(t *testing.T) {
		r, ok := mapHourly(series(hoursAgo(5, 0).Time, hoursAgo(1, 79.9)), bcNow)
		if !ok || r.DepthLeftOut {
			t.Fatalf("found %v, left out %v", ok, r.DepthLeftOut)
		}
		is(t, "depth", r.DepthIn, 79.9)
	})
}
