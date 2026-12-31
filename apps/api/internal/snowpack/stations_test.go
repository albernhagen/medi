package snowpack

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"medi/internal/providers/snotel"
)

// recorded reads a sample answer from the SNOTEL adapter's testdata.
func recorded[T any](t *testing.T, name string) T {
	t.Helper()
	body, err := os.ReadFile("../providers/snotel/testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var out T
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// recordedProvider answers the station list and station 713's readings from the sample files. Every other
// station answers with no values.
func recordedProvider(t *testing.T) *fakeProvider {
	t.Helper()
	return &fakeProvider{
		stations: recorded[[]snotel.Station](t, "stations_red_mountain.json"),
		readings: map[string][]snotel.StationData{
			"713:CO:SNTL": recorded[[]snotel.StationData](t, "data_red_mountain_measurements.json"),
		},
	}
}

// readings builds one station's answer to GetDailyData.
func readings(triplet string, byElement map[string][]snotel.Value) []snotel.StationData {
	sd := snotel.StationData{StationTriplet: triplet}
	for code, values := range byElement {
		sd.Data = append(sd.Data, snotel.ElementData{StationElement: snotel.StationElement{ElementCode: code, DurationName: "DAILY"}, Values: values})
	}
	return []snotel.StationData{sd}
}

// nearby returns the stations with readings; the tests that care about failed stations call
// GetNearbyStations themselves.
func nearby(s Service, latitude, longitude float64) ([]StationReadings, error) {
	got, err := s.GetNearbyStations(latitude, longitude)
	return got.Stations, err
}

func is(t *testing.T, name string, got *float64, want float64) {
	t.Helper()
	if got == nil || *got != want {
		t.Errorf("%s = %v, want %v", name, deref(got), want)
	}
}

func isNil(t *testing.T, name string, got *float64) {
	t.Helper()
	if got != nil {
		t.Errorf("%s = %v, want nil", name, *got)
	}
}

func deref(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

func TestGetNearbyStations_RedMountainPassFirstWithItsReadings(t *testing.T) {
	p := recordedProvider(t)
	s, _ := newTestService(p)
	got, err := nearby(s, redLat, redLon)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d stations, want only 713 (the others have no values): %+v", len(got), got)
	}
	r := got[0]
	st := r.Station
	if st.ID != "713" || st.Name != "Red Mountain Pass" || st.ElevationFt != 11060 || st.DistanceMiles != 0.5 ||
		st.Latitude != 37.89168 || st.Longitude != -107.71389 {
		t.Errorf("station = %+v", st)
	}
	if r.Date != "2026-12-26" {
		t.Errorf("date = %s, want 2026-12-26 (today is not reported yet)", r.Date)
	}
	is(t, "depth", r.DepthIn, 48)
	is(t, "24h", r.NewSnow24hIn, 4)
	is(t, "3d", r.NewSnow3dIn, 5)
	is(t, "7d", r.NewSnow7dIn, 5)
	is(t, "water", r.WaterIn, 12.4)
	is(t, "air temp", r.AirTempF, 14)
	if !r.FetchedAt.Equal(now) {
		t.Errorf("fetchedAt = %v", r.FetchedAt)
	}
	if p.lastBegin != "2026-12-17" || p.lastEnd != "2026-12-27" {
		t.Errorf("asked for %s to %s, want 11 days ending on the station's today", p.lastBegin, p.lastEnd)
	}
	if len(p.lastElements) != 3 || p.lastElements[0] != "SNWD" || p.lastElements[1] != "WTEQ" || p.lastElements[2] != "TOBS" {
		t.Errorf("elements = %v", p.lastElements)
	}
}

func TestGetNearbyStations_AtMost3WithinFifteenMilesNearestFirst(t *testing.T) {
	p := recordedProvider(t)
	fresh := map[string][]snotel.Value{"SNWD": {v("2026-12-26", 30)}}
	for _, tr := range []string{"538:CO:SNTL", "629:CO:SNTL", "632:CO:SNTL", "586:CO:SNTL"} {
		p.readings[tr] = readings(tr, fresh)
	}
	s, _ := newTestService(p)
	got, err := nearby(s, redLat, redLon)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Station.ID != "713" || got[1].Station.ID != "538" || got[2].Station.ID != "629" {
		t.Fatalf("got %+v, want 713, 538, 629", got)
	}
	for i, r := range got {
		if r.Station.DistanceMiles > NearbyMaxDistanceMiles {
			t.Errorf("%s is %.1f miles away", r.Station.ID, r.Station.DistanceMiles)
		}
		if i > 0 && r.Station.DistanceMiles < got[i-1].Station.DistanceMiles {
			t.Errorf("not nearest first at %d", i)
		}
	}
	if len(p.readingCalls) != 3 {
		t.Errorf("reading calls = %v, want 3", p.readingCalls)
	}

	// West of Lizard Head Pass, only it is within 15 miles; Mineral Creek, about 20 miles, is not.
	got, err = nearby(s, 37.80, -108.10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Station.ID != "586" {
		t.Errorf("got %+v, want only 586", got)
	}
}

func TestGetNearbyStations_MissingElementIsNilAndAFallIsZeroNewSnow(t *testing.T) {
	p := &fakeProvider{stations: stationsFixture, readings: map[string][]snotel.StationData{
		// Depth settles from 50 to 44 over the week, with one snowy day; no water or temperature element.
		"713:CO:SNTL": readings("713:CO:SNTL", map[string][]snotel.Value{"SNWD": {
			v("2026-12-19", 50), v("2026-12-23", 45), v("2026-12-25", 43), v("2026-12-26", 44),
		}}),
		// Depth today but no day 1, 3 or 7 days before: no new snow can be worked out.
		"1060:CO:SNTL": readings("1060:CO:SNTL", map[string][]snotel.Value{
			"SNWD": {v("2026-12-26", 20)},
			"WTEQ": {{Date: "2026-12-26"}},
			"TOBS": {v("2026-12-26", -4.5)},
		}),
	}}
	s, _ := newTestService(p)
	got, err := nearby(s, redLat, redLon)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	red := got[0]
	is(t, "depth", red.DepthIn, 44)
	is(t, "24h", red.NewSnow24hIn, 1)
	is(t, "3d (fell 1 inch)", red.NewSnow3dIn, 0)
	is(t, "7d (fell 6 inches)", red.NewSnow7dIn, 0)
	isNil(t, "water", red.WaterIn)
	isNil(t, "air temp", red.AirTempF)

	second := got[1]
	is(t, "depth", second.DepthIn, 20)
	isNil(t, "24h", second.NewSnow24hIn)
	isNil(t, "3d", second.NewSnow3dIn)
	isNil(t, "7d", second.NewSnow7dIn)
	isNil(t, "water (sent as null)", second.WaterIn)
	is(t, "air temp below 0", second.AirTempF, -4.5)
}

func TestGetNearbyStations_StaleStationIsLeftOut(t *testing.T) {
	p := &fakeProvider{stations: stationsFixture, readings: map[string][]snotel.StationData{
		// Today is 2026-12-27: 2026-12-24 is 3 days old and kept, 2026-12-23 is 4 days old and left out.
		"713:CO:SNTL":  readings("713:CO:SNTL", map[string][]snotel.Value{"SNWD": {v("2026-12-23", 40)}}),
		"1060:CO:SNTL": readings("1060:CO:SNTL", map[string][]snotel.Value{"SNWD": {v("2026-12-24", 41)}}),
	}}
	s, _ := newTestService(p)
	got, err := nearby(s, redLat, redLon)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Station.ID != "1060" || got[0].Date != "2026-12-24" {
		t.Errorf("got %+v, want only 1060 on 2026-12-24", got)
	}
}

func TestGetNearbyStations_PrefersTheNewestDayWithADepth(t *testing.T) {
	p := &fakeProvider{stations: stationsFixture, readings: map[string][]snotel.StationData{
		"713:CO:SNTL": readings("713:CO:SNTL", map[string][]snotel.Value{
			"SNWD": {v("2026-12-25", 40), v("2026-12-26", 42)},
			"TOBS": {v("2026-12-26", 10), v("2026-12-27", 12)},
		}),
	}}
	s, _ := newTestService(p)
	got, err := nearby(s, redLat, redLon)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Date != "2026-12-26" {
		t.Fatalf("got %+v, want 2026-12-26", got)
	}
	is(t, "depth", got[0].DepthIn, 42)
	is(t, "air temp", got[0].AirTempF, 10)
}

func TestGetNearbyStations_NoStationInRangeIsAnEmptyList(t *testing.T) {
	for name, point := range map[string][2]float64{"Mount Washington NH": {mtWashLat, mtWashLon}, "Banff": {51.18, -115.57}} {
		t.Run(name, func(t *testing.T) {
			p := recordedProvider(t)
			s, _ := newTestService(p)
			got, err := nearby(s, point[0], point[1])
			if err != nil {
				t.Fatal(err)
			}
			if got == nil || len(got) != 0 {
				t.Errorf("got %#v, want an empty list", got)
			}
			if len(p.readingCalls) != 0 {
				t.Errorf("asked for readings: %v", p.readingCalls)
			}
		})
	}
}

func TestGetNearbyStations_SamePointWithinAnHourMakesNoNewCalls(t *testing.T) {
	p := recordedProvider(t)
	s, c := newTestService(p)
	if _, err := nearby(s, redLat, redLon); err != nil {
		t.Fatal(err)
	}
	stationCalls, readingCalls := p.stationCalls, len(p.readingCalls)
	if stationCalls != 1 || readingCalls != 3 {
		t.Fatalf("first request: station calls %d, reading calls %d; want 1 and 3", stationCalls, readingCalls)
	}
	c.t = now.Add(59 * time.Minute)
	if _, err := nearby(s, redLat, redLon); err != nil {
		t.Fatal(err)
	}
	if p.stationCalls != 1 || len(p.readingCalls) != 3 {
		t.Errorf("again within the hour: station calls %d, reading calls %d; want 1 and 3", p.stationCalls, len(p.readingCalls))
	}
	// After the hour the readings are asked again, but the station list is kept for a day.
	c.t = now.Add(61 * time.Minute)
	if _, err := nearby(s, redLat, redLon); err != nil {
		t.Fatal(err)
	}
	if p.stationCalls != 1 || len(p.readingCalls) != 6 {
		t.Errorf("after an hour: station calls %d, reading calls %d; want 1 and 6", p.stationCalls, len(p.readingCalls))
	}
}

func TestGetNearbyStations_SharesTheStationListWithSnowDepth(t *testing.T) {
	p := recordedProvider(t)
	s, _ := newTestService(p)
	if _, err := s.GetSnowDepth(redLat, redLon); err != nil {
		t.Fatal(err)
	}
	if _, err := nearby(s, redLat, redLon); err != nil {
		t.Fatal(err)
	}
	if p.stationCalls != 1 {
		t.Errorf("station calls = %d, want 1", p.stationCalls)
	}
}

func TestGetNearbyStations_Failures(t *testing.T) {
	t.Run("one station failing is named as unavailable and the others answer", func(t *testing.T) {
		p := recordedProvider(t)
		p.readingErrs = map[string]error{"538:CO:SNTL": errors.New("503")}
		s, _ := newTestService(p)
		got, err := s.GetNearbyStations(redLat, redLon)
		if err != nil || len(got.Stations) != 1 || got.Stations[0].Station.ID != "713" {
			t.Errorf("got %+v, err %v; want 713 alone", got.Stations, err)
		}
		if len(got.Unavailable) != 1 || got.Unavailable[0].ID != "538" {
			t.Errorf("unavailable = %+v, want 538 alone", got.Unavailable)
		}
	})
	t.Run("a station with no recent reading is not unavailable", func(t *testing.T) {
		s, _ := newTestService(recordedProvider(t))
		got, err := s.GetNearbyStations(redLat, redLon)
		if err != nil || len(got.Unavailable) != 0 {
			t.Errorf("unavailable = %+v, err %v; want none", got.Unavailable, err)
		}
	})
	t.Run("every station failing is an error", func(t *testing.T) {
		down := errors.New("503")
		p := recordedProvider(t)
		p.readingErrs = map[string]error{"713:CO:SNTL": down, "538:CO:SNTL": down, "629:CO:SNTL": down}
		s, _ := newTestService(p)
		if _, err := nearby(s, redLat, redLon); !errors.Is(err, down) {
			t.Errorf("err = %v, want the provider failure", err)
		}
	})
	t.Run("station list", func(t *testing.T) {
		s, _ := newTestService(&fakeProvider{stationsErr: errors.New("timeout")})
		if _, err := nearby(s, redLat, redLon); err == nil {
			t.Error("want an error")
		}
	})
	t.Run("coordinates", func(t *testing.T) {
		s, _ := newTestService(recordedProvider(t))
		if _, err := nearby(s, 91, 0); !errors.Is(err, ErrInvalidLatitude) {
			t.Errorf("err = %v", err)
		}
		if _, err := nearby(s, 0, -181); !errors.Is(err, ErrInvalidLongitude) {
			t.Errorf("err = %v", err)
		}
	})
}

// TestGetNearbyStations_ReadsARecordedLiveAnswer runs the real AWDB answer recorded on 2026-12-29 through the
// service, so a change in the live shape that the hand-made sample hides would fail here.
func TestGetNearbyStations_ReadsARecordedLiveAnswer(t *testing.T) {
	p := recordedProvider(t)
	p.readings["713:CO:SNTL"] = recorded[[]snotel.StationData](t, "data_red_mountain_live.json")
	s, c := newTestService(p)
	c.t = time.Date(2026, 12, 29, 21, 0, 0, 0, time.UTC)

	got, err := nearby(s, redLat, redLon)
	if err != nil || len(got) != 1 || got[0].Station.ID != "713" {
		t.Fatalf("got %+v, err %v; want 713 alone", got, err)
	}
	r := got[0]
	if r.Date != "2026-12-28" {
		t.Errorf("date = %s, want 2026-12-28", r.Date)
	}
	// The value dated 2026-12-28 closes that day: midnight in the station's UTC-8.
	if want := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC); !r.ReadingAt.Equal(want) {
		t.Errorf("readingAt = %v, want %v", r.ReadingAt, want)
	}
	is(t, "depth", r.DepthIn, 43)
	is(t, "water", r.WaterIn, 11.9)
	is(t, "air temperature", r.AirTempF, 11.1)
	// The depth fell from 44 in on 2026-12-27 to 43 in: no new snow, not a negative number.
	is(t, "24 h new snow", r.NewSnow24hIn, 0)
}

func TestMapReadings_GivenAValueDatedToday_ThenItsTimeIsUnknownNotInTheFuture(t *testing.T) {
	end := time.Date(2026, 12, 27, 7, 0, 0, 0, time.FixedZone("UTC-8", -8*3600))
	data := readings("713:CO:SNTL", map[string][]snotel.Value{"SNWD": {v("2026-12-27", 50)}})
	r, found := mapReadings("713:CO:SNTL", data, end)
	if !found || r.Date != "2026-12-27" || !r.ReadingAt.IsZero() {
		t.Errorf("got %+v, found %v; want 2026-12-27 with no reading time", r, found)
	}
}
