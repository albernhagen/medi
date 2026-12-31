package snowpack

import (
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"medi/internal/providers/snotel"
)

// The points the ticket checked live: station 713 is 0.5 miles from Red Mountain Pass, 672 is 3.5 miles
// from Snoqualmie, and Mount Washington NH has none in range.
const (
	redLat, redLon       = 37.8989, -107.7128
	snoqLat, snoqLon     = 47.42, -121.41
	mtWashLat, mtWashLon = 44.2706, -71.3033
)

var stationsFixture = []snotel.Station{
	{StationTriplet: "713:CO:SNTL", StationID: "713", StateCode: "CO", NetworkCode: "SNTL", Name: "Red Mountain Pass",
		Elevation: 11060, Latitude: 37.89168, Longitude: -107.71389, DataTimeZone: -8},
	// About 2 and 9 miles from Red Mountain Pass.
	{StationTriplet: "1060:CO:SNTL", StationID: "1060", NetworkCode: "SNTL", Name: "Second", Latitude: 37.92, Longitude: -107.73, DataTimeZone: -8},
	{StationTriplet: "586:CO:SNTL", StationID: "586", NetworkCode: "SNTL", Name: "Third", Latitude: 38.02, Longitude: -107.70, DataTimeZone: -8},
	// About 14 miles away: a fourth station in range, never tried.
	{StationTriplet: "629:CO:SNTL", StationID: "629", NetworkCode: "SNTL", Name: "Fourth", Latitude: 38.10, Longitude: -107.75, DataTimeZone: -8},
	{StationTriplet: "672:WA:SNTL", StationID: "672", StateCode: "WA", NetworkCode: "SNTL", Name: "Olallie Meadows",
		Elevation: 4010, Latitude: 47.37417, Longitude: -121.44233, DataTimeZone: -8},
}

type fakeProvider struct {
	mu          sync.Mutex
	stations    []snotel.Station
	stationsErr error
	data        map[string][]snotel.Value
	dataErr     error
	// dataErrs fails single stations, by triplet.
	dataErrs     map[string]error
	stationCalls int
	dataCalls    []string
	lastBegin    string
	lastEnd      string

	// readings answers GetDailyData: the whole answer by triplet. readingErrs fails single stations.
	readings     map[string][]snotel.StationData
	readingErrs  map[string]error
	readingCalls []string
	lastElements []string

	// batchCalls are the triplets of each GetDailyDataForMap call, which answers from readings.
	batchCalls [][]string
	batchErr   error
}

func (f *fakeProvider) GetDailyDataForMap(triplets []string, elements []string, begin, end string) ([]snotel.StationData, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.batchCalls = append(f.batchCalls, triplets)
	f.lastBegin, f.lastEnd, f.lastElements = begin, end, elements
	if f.batchErr != nil {
		return nil, f.batchErr
	}
	var out []snotel.StationData
	for _, triplet := range triplets {
		out = append(out, f.readings[triplet]...)
	}
	return out, nil
}

func (f *fakeProvider) GetDailyData(triplet string, elements []string, begin, end string) ([]snotel.StationData, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.readingCalls = append(f.readingCalls, triplet)
	f.lastBegin, f.lastEnd, f.lastElements = begin, end, elements
	if err := f.readingErrs[triplet]; err != nil {
		return nil, err
	}
	return f.readings[triplet], nil
}

func (f *fakeProvider) GetSnowDepthStations() ([]snotel.Station, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stationCalls++
	return f.stations, f.stationsErr
}

func (f *fakeProvider) GetDailySnowDepth(triplet, begin, end string) ([]snotel.StationData, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dataCalls = append(f.dataCalls, triplet)
	f.lastBegin, f.lastEnd = begin, end
	if f.dataErr != nil {
		return nil, f.dataErr
	}
	if err := f.dataErrs[triplet]; err != nil {
		return nil, err
	}
	values, ok := f.data[triplet]
	if !ok {
		return []snotel.StationData{}, nil
	}
	return []snotel.StationData{{StationTriplet: triplet, Data: []snotel.ElementData{{
		StationElement: snotel.StationElement{ElementCode: "SNWD", DurationName: "DAILY", StoredUnitCode: "in"},
		Values:         values,
	}}}}, nil
}

func v(date string, value float64) snotel.Value { return snotel.Value{Date: date, Value: &value} }

// now is 2026-12-27 15:00 UTC: 07:00 on 2026-12-27 at UTC-8.
var now = time.Date(2026, 12, 27, 15, 0, 0, 0, time.UTC)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newTestService(p *fakeProvider) (*service, *clock) {
	c := &clock{t: now}
	return NewServiceWithProvider(p, slog.New(slog.DiscardHandler), c.now).(*service), c
}

func redValues() []snotel.Value {
	return []snotel.Value{v("2026-12-14", 40), v("2026-12-15", 41), v("2026-12-25", 44), v("2026-12-26", 44)}
}

func TestGetSnowDepth_NearestStationAnd30DaysOldestFirst(t *testing.T) {
	p := &fakeProvider{stations: stationsFixture, data: map[string][]snotel.Value{"713:CO:SNTL": redValues()}}
	s, _ := newTestService(p)
	got, err := s.GetSnowDepth(redLat, redLon)
	if err != nil {
		t.Fatal(err)
	}
	st := got.Station
	if st.ID != "713" || st.Triplet != "713:CO:SNTL" || st.Name != "Red Mountain Pass" || st.ElevationFt != 11060 ||
		st.DistanceMiles != 0.5 || st.URL != "https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713" {
		t.Errorf("station = %+v", st)
	}
	if len(got.Days) != Days {
		t.Fatalf("got %d days, want %d", len(got.Days), Days)
	}
	if got.Days[0].Date != "2026-11-28" || got.Days[Days-1].Date != "2026-12-27" {
		t.Errorf("days run %s to %s, want 2026-11-28 to 2026-12-27", got.Days[0].Date, got.Days[Days-1].Date)
	}
	if p.lastBegin != "2026-11-28" || p.lastEnd != "2026-12-27" {
		t.Errorf("asked for %s to %s", p.lastBegin, p.lastEnd)
	}
	for i := 1; i < Days; i++ {
		if got.Days[i-1].Date >= got.Days[i].Date {
			t.Fatalf("days not oldest first at %d: %s, %s", i, got.Days[i-1].Date, got.Days[i].Date)
		}
	}
	if d := got.Days[16]; d.Date != "2026-12-14" || d.DepthIn == nil || *d.DepthIn != 40 {
		t.Errorf("2026-12-14 = %+v, want 40", d)
	}
	if got.Latest == nil || got.Latest.Date != "2026-12-26" || *got.Latest.DepthIn != 44 {
		t.Errorf("latest = %+v, want 2026-12-26 at 44", got.Latest)
	}
	if !got.FetchedAt.Equal(now) {
		t.Errorf("fetchedAt = %v", got.FetchedAt)
	}
}

func TestGetSnowDepth_MissingDaysAreNilNeverZero(t *testing.T) {
	values := []snotel.Value{v("2026-12-20", 0), {Date: "2026-12-21"}, v("2026-12-22", -3), v("2026-12-23", 12.5)}
	p := &fakeProvider{stations: stationsFixture, data: map[string][]snotel.Value{"713:CO:SNTL": values}}
	s, _ := newTestService(p)
	got, err := s.GetSnowDepth(redLat, redLon)
	if err != nil {
		t.Fatal(err)
	}
	byDate := map[string]*float64{}
	for _, d := range got.Days {
		byDate[d.Date] = d.DepthIn
	}
	if d := byDate["2026-12-20"]; d == nil || *d != 0 {
		t.Errorf("a measured 0 = %v, want 0", d)
	}
	for _, date := range []string{"2026-12-21", "2026-12-22", "2026-12-19", "2026-12-27"} {
		if byDate[date] != nil {
			t.Errorf("%s = %v, want nil (no value, below 0, skipped or today)", date, *byDate[date])
		}
	}
	if d := byDate["2026-12-23"]; d == nil || *d != 12.5 {
		t.Errorf("2026-12-23 = %v, want 12.5 unchanged", d)
	}
}

func TestGetSnowDepth_NoStationWithin25Miles(t *testing.T) {
	p := &fakeProvider{stations: stationsFixture}
	s, _ := newTestService(p)
	if _, err := s.GetSnowDepth(mtWashLat, mtWashLon); !errors.Is(err, ErrNoStation) {
		t.Errorf("err = %v, want ErrNoStation", err)
	}
	if len(p.dataCalls) != 0 {
		t.Errorf("asked for data: %v", p.dataCalls)
	}
}

func TestGetSnowDepth_Snoqualmie(t *testing.T) {
	p := &fakeProvider{stations: stationsFixture, data: map[string][]snotel.Value{"672:WA:SNTL": {v("2026-12-26", 30)}}}
	s, _ := newTestService(p)
	got, err := s.GetSnowDepth(snoqLat, snoqLon)
	if err != nil {
		t.Fatal(err)
	}
	if got.Station.ID != "672" || got.Station.DistanceMiles != 3.5 {
		t.Errorf("station = %+v, want 672 at 3.5 miles", got.Station)
	}
}

func TestGetSnowDepth_EmptyNearestFallsBackToNext(t *testing.T) {
	p := &fakeProvider{stations: stationsFixture, data: map[string][]snotel.Value{
		"713:CO:SNTL":  {{Date: "2026-12-26"}, v("2026-12-25", -1)},
		"1060:CO:SNTL": {v("2026-12-26", 50)},
	}}
	s, _ := newTestService(p)
	got, err := s.GetSnowDepth(redLat, redLon)
	if err != nil {
		t.Fatal(err)
	}
	if got.Station.ID != "1060" || got.Latest == nil || *got.Latest.DepthIn != 50 {
		t.Errorf("got station %s latest %+v, want 1060 at 50", got.Station.ID, got.Latest)
	}
	if len(p.dataCalls) != 2 {
		t.Errorf("data calls = %v, want 713 then 1060", p.dataCalls)
	}
}

func TestGetSnowDepth_TriesAtMost3Stations(t *testing.T) {
	p := &fakeProvider{stations: stationsFixture, data: map[string][]snotel.Value{"629:CO:SNTL": {v("2026-12-26", 50)}}}
	s, _ := newTestService(p)
	got, err := s.GetSnowDepth(redLat, redLon)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"713:CO:SNTL", "1060:CO:SNTL", "586:CO:SNTL"}
	if len(p.dataCalls) != 3 || p.dataCalls[0] != want[0] || p.dataCalls[1] != want[1] || p.dataCalls[2] != want[2] {
		t.Errorf("data calls = %v, want %v", p.dataCalls, want)
	}
	if got.Station.ID != "713" || got.Latest != nil || len(got.Days) != Days {
		t.Errorf("got station %s latest %+v days %d, want the nearest with every day missing", got.Station.ID, got.Latest, len(got.Days))
	}
	for _, d := range got.Days {
		if d.DepthIn != nil {
			t.Fatalf("%s = %v, want nil", d.Date, *d.DepthIn)
		}
	}
}

func TestGetSnowDepth_FailedFallbackStation(t *testing.T) {
	down := map[string]error{"1060:CO:SNTL": errors.New("503")}
	t.Run("the next station is still tried", func(t *testing.T) {
		p := &fakeProvider{stations: stationsFixture, dataErrs: down, data: map[string][]snotel.Value{"586:CO:SNTL": {v("2026-12-26", 50)}}}
		s, _ := newTestService(p)
		got, err := s.GetSnowDepth(redLat, redLon)
		if err != nil {
			t.Fatal(err)
		}
		if got.Station.ID != "586" {
			t.Errorf("got station %s, want 586", got.Station.ID)
		}
	})
	t.Run("with no reading anywhere the nearest comes back empty", func(t *testing.T) {
		s, _ := newTestService(&fakeProvider{stations: stationsFixture, dataErrs: down})
		got, err := s.GetSnowDepth(redLat, redLon)
		if err != nil {
			t.Fatal(err)
		}
		if got.Station.ID != "713" || got.Latest != nil {
			t.Errorf("got station %s latest %+v, want 713 with no reading", got.Station.ID, got.Latest)
		}
	})
}

func TestGetSnowDepth_SamePointWithinAnHourMakesNoNewCalls(t *testing.T) {
	p := &fakeProvider{stations: stationsFixture, data: map[string][]snotel.Value{"713:CO:SNTL": redValues()}}
	s, c := newTestService(p)
	if _, err := s.GetSnowDepth(redLat, redLon); err != nil {
		t.Fatal(err)
	}
	c.t = now.Add(59 * time.Minute)
	if _, err := s.GetSnowDepth(redLat, redLon); err != nil {
		t.Fatal(err)
	}
	if p.stationCalls != 1 || len(p.dataCalls) != 1 {
		t.Errorf("station calls %d, data calls %d; want 1 and 1", p.stationCalls, len(p.dataCalls))
	}
	c.t = now.Add(61 * time.Minute)
	if _, err := s.GetSnowDepth(redLat, redLon); err != nil {
		t.Fatal(err)
	}
	if p.stationCalls != 1 || len(p.dataCalls) != 2 {
		t.Errorf("after an hour: station calls %d, data calls %d; want 1 and 2", p.stationCalls, len(p.dataCalls))
	}
}

func TestGetSnowDepth_ConcurrentCallersShareOneFetch(t *testing.T) {
	p := &fakeProvider{stations: stationsFixture, data: map[string][]snotel.Value{"713:CO:SNTL": redValues()}}
	s, _ := newTestService(p)
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.GetSnowDepth(redLat, redLon); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if p.stationCalls != 1 || len(p.dataCalls) != 1 {
		t.Errorf("station calls %d, data calls %d; want 1 and 1", p.stationCalls, len(p.dataCalls))
	}
}

func TestGetSnowDepth_FailedRefreshServesTheOldStationList(t *testing.T) {
	p := &fakeProvider{stations: stationsFixture, data: map[string][]snotel.Value{"713:CO:SNTL": redValues()}}
	s, c := newTestService(p)
	if _, err := s.GetSnowDepth(redLat, redLon); err != nil {
		t.Fatal(err)
	}
	p.stations, p.stationsErr = nil, errors.New("503")
	c.t = now.Add(25 * time.Hour)
	got, err := s.GetSnowDepth(redLat, redLon)
	if err != nil {
		t.Fatalf("err = %v, want the old list served", err)
	}
	if got.Station.ID != "713" || p.stationCalls != 2 {
		t.Errorf("station %s, station calls %d", got.Station.ID, p.stationCalls)
	}
	// The old list is kept for StaleStationListRetry, then refreshed again.
	c.t = c.t.Add(StaleStationListRetry + time.Second)
	p.stations, p.stationsErr = stationsFixture, nil
	if _, err := s.GetSnowDepth(redLat, redLon); err != nil {
		t.Fatal(err)
	}
	if p.stationCalls != 3 {
		t.Errorf("station calls = %d, want a retry after %v", p.stationCalls, StaleStationListRetry)
	}
}

func TestGetSnowDepth_ProviderFailures(t *testing.T) {
	t.Run("station list with nothing to fall back on", func(t *testing.T) {
		s, _ := newTestService(&fakeProvider{stationsErr: errors.New("timeout")})
		if _, err := s.GetSnowDepth(redLat, redLon); err == nil || errors.Is(err, ErrNoStation) {
			t.Errorf("err = %v, want a provider failure", err)
		}
	})
	t.Run("empty station list", func(t *testing.T) {
		s, _ := newTestService(&fakeProvider{stations: []snotel.Station{}})
		if _, err := s.GetSnowDepth(redLat, redLon); err == nil || errors.Is(err, ErrNoStation) {
			t.Errorf("err = %v, want a provider failure", err)
		}
	})
	t.Run("data", func(t *testing.T) {
		s, _ := newTestService(&fakeProvider{stations: stationsFixture, dataErr: errors.New("500")})
		if _, err := s.GetSnowDepth(redLat, redLon); err == nil || errors.Is(err, ErrNoStation) {
			t.Errorf("err = %v, want a provider failure", err)
		}
	})
}

func TestGetSnowDepth_InvalidCoordinates(t *testing.T) {
	s, _ := newTestService(&fakeProvider{stations: stationsFixture})
	if _, err := s.GetSnowDepth(91, 0); !errors.Is(err, ErrInvalidLatitude) {
		t.Errorf("err = %v", err)
	}
	if _, err := s.GetSnowDepth(0, -181); !errors.Is(err, ErrInvalidLongitude) {
		t.Errorf("err = %v", err)
	}
}

func TestDepthAt_TodayIsTheStationsDate(t *testing.T) {
	// 03:00 UTC on 2026-12-28 is still 2026-12-27 at UTC-8.
	p := &fakeProvider{stations: stationsFixture}
	s, c := newTestService(p)
	c.t = time.Date(2026, 12, 28, 3, 0, 0, 0, time.UTC)
	got, err := s.GetSnowDepth(redLat, redLon)
	if err != nil {
		t.Fatal(err)
	}
	if last := got.Days[Days-1].Date; last != "2026-12-27" {
		t.Errorf("last day = %s, want 2026-12-27", last)
	}
}

func TestMapStations_SkipsUnusableStations(t *testing.T) {
	got := mapStations([]snotel.Station{
		{StationTriplet: "1:CO:SNTL", StationID: "1", NetworkCode: "SNTL", Latitude: 40, Longitude: -105},
		{StationTriplet: "2:CO:SNTL", StationID: "2", NetworkCode: "SNTL"},
		{StationTriplet: "3:CO:SCAN", StationID: "3", NetworkCode: "SCAN", Latitude: 40, Longitude: -105},
		{StationTriplet: "", StationID: "4", NetworkCode: "SNTL", Latitude: 40, Longitude: -105},
		{StationTriplet: "5:CO:SNTL", StationID: "5", NetworkCode: "SNTL", Latitude: 95, Longitude: -105},
	})
	if len(got) != 1 || got[0].ID != "1" {
		t.Errorf("got %+v, want only station 1", got)
	}
}
