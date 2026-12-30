package snowpack

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"medi/internal/providers/snotel"
)

// The live answer for station 713 on 2026-12-30, with centralTendencyType=ALL (MEDI-473).
const normalsFixture = "../providers/snotel/testdata/data_red_mountain_normals.json"

func loadNormalsFixture(t *testing.T) []snotel.StationData {
	t.Helper()
	body, err := os.ReadFile(normalsFixture)
	if err != nil {
		t.Fatal(err)
	}
	var data []snotel.StationData
	if err := json.Unmarshal(body, &data); err != nil {
		t.Fatal(err)
	}
	return data
}

// fakeNormalsProvider answers the two AWDB calls the SNOTEL normals source makes, by triplet.
type fakeNormalsProvider struct {
	mu          sync.Mutex
	recent      map[string][]snotel.StationData
	recentErr   map[string]error
	record      map[string][]snotel.StationData
	recordErr   error
	recentCalls []string
	recordCalls []string
	lastBegin   string
	lastEnd     string
}

func (f *fakeNormalsProvider) GetDailyDataWithNormals(triplet string, _ []string, begin, end string) ([]snotel.StationData, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.recentCalls = append(f.recentCalls, triplet)
	f.lastBegin, f.lastEnd = begin, end
	if err := f.recentErr[triplet]; err != nil {
		return nil, err
	}
	return f.recent[triplet], nil
}

func (f *fakeNormalsProvider) GetDailyRecord(triplet, _, begin, end string) ([]snotel.StationData, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.recordCalls = append(f.recordCalls, triplet+" "+begin+" "+end)
	if f.recordErr != nil {
		return nil, f.recordErr
	}
	return f.record[triplet], nil
}

type fakeLister struct {
	stations []Station
	err      error
}

func (l fakeLister) ListStations() ([]Station, error) { return l.stations, l.err }

// redNow is 08:00 on 2026-12-30 at the station's UTC-8.
var redNow = time.Date(2026, 12, 30, 16, 0, 0, 0, time.UTC)

func newSeasonTestService(stations []snotel.Station, p *fakeNormalsProvider, c *clock) SeasonService {
	return NewSeasonServiceWithSource(fakeLister{stations: mapStations(stations)}, NewSNOTELNormals(p), slog.New(slog.DiscardHandler), c.now)
}

// waterDays is a WTEQ answer for one station: values and medians by date, nil for absent.
func waterDays(triplet string, peak *snotel.TimingCentralTendencies, days ...snotel.Value) []snotel.StationData {
	return []snotel.StationData{{StationTriplet: triplet, Data: []snotel.ElementData{{
		StationElement:          snotel.StationElement{ElementCode: snotel.WaterEquivalentElement},
		TimingCentralTendencies: peak,
		Values:                  days,
	}}}}
}

func f64(v float64) *float64 { return &v }

func TestGetSnowpackSummary_RedMountainIs124PercentOfNormalAnd47PercentOfPeak(t *testing.T) {
	p := &fakeNormalsProvider{recent: map[string][]snotel.StationData{"713:CO:SNTL": loadNormalsFixture(t)}}
	s := newSeasonTestService(stationsFixture, p, &clock{redNow})
	got, err := s.GetSnowpackSummary(redLat, redLon)
	if err != nil {
		t.Fatal(err)
	}
	if got.Station.Triplet != "713:CO:SNTL" || got.Station.Network != "SNOTEL" || got.Station.DistanceMiles != 0.5 || got.Station.ElevationFt != 11060 {
		t.Errorf("station = %+v", got.Station)
	}
	if got.Date != "2026-12-29" || got.WaterIn != 11.8 || got.NormalIn != 9.5 {
		t.Errorf("summary = %+v", got)
	}
	if got.PercentOfNormal == nil || *got.PercentOfNormal != 124 || got.PercentReason != "" {
		t.Errorf("percent of normal = %v (%q), want 124", got.PercentOfNormal, got.PercentReason)
	}
	if got.Peak == nil || got.Peak.WaterIn != 25 || got.Peak.Month != 4 || got.Peak.Day != 25 {
		t.Errorf("peak = %+v, want 25.0 in on April 25", got.Peak)
	}
	if got.PercentOfPeak == nil || *got.PercentOfPeak != 47 {
		t.Errorf("percent of peak = %v, want 47", got.PercentOfPeak)
	}
	// The station's last 3 days and today, on its own calendar.
	if p.lastBegin != "2026-12-27" || p.lastEnd != "2026-12-30" {
		t.Errorf("asked %s to %s", p.lastBegin, p.lastEnd)
	}
	if len(p.recordCalls) != 0 {
		t.Errorf("the summary asked for the full record: %v", p.recordCalls)
	}
}

func TestGetSnowpackSummary_NormalUnder1InchGivesNoPercentAndTooEarly(t *testing.T) {
	p := &fakeNormalsProvider{recent: map[string][]snotel.StationData{
		"713:CO:SNTL": waterDays("713:CO:SNTL", nil, snotel.Value{Date: "2026-12-29", Value: f64(0.4), Median: f64(0.9)}),
	}}
	got, err := newSeasonTestService(stationsFixture, p, &clock{redNow}).GetSnowpackSummary(redLat, redLon)
	if err != nil {
		t.Fatal(err)
	}
	if got.PercentOfNormal != nil || got.PercentReason != ReasonTooEarly || got.NormalIn != 0.9 {
		t.Errorf("summary = %+v, want no percent and too_early", got)
	}
	if got.Peak != nil || got.PercentOfPeak != nil {
		t.Errorf("peak = %+v %v, want none without timing", got.Peak, got.PercentOfPeak)
	}
}

func TestGetSnowpackSummary_SkipsStationsWithoutRecentWaterOrNormal(t *testing.T) {
	p := &fakeNormalsProvider{recent: map[string][]snotel.StationData{
		// The nearest has water but no normal.
		"713:CO:SNTL": waterDays("713:CO:SNTL", nil, snotel.Value{Date: "2026-12-29", Value: f64(11.8)}),
		// The second's newest water with a normal is 4 days old.
		"1060:CO:SNTL": waterDays("1060:CO:SNTL", nil, snotel.Value{Date: "2026-12-26", Value: f64(8), Median: f64(7)}),
		"586:CO:SNTL":  waterDays("586:CO:SNTL", nil, snotel.Value{Date: "2026-12-28", Value: f64(6), Median: f64(5)}),
	}}
	got, err := newSeasonTestService(stationsFixture, p, &clock{redNow}).GetSnowpackSummary(redLat, redLon)
	if err != nil {
		t.Fatal(err)
	}
	if got.Station.Triplet != "586:CO:SNTL" || *got.PercentOfNormal != 120 {
		t.Errorf("summary = %+v, want station 586 at 120%%", got)
	}
	if want := []string{"713:CO:SNTL", "1060:CO:SNTL", "586:CO:SNTL"}; fmt.Sprint(p.recentCalls) != fmt.Sprint(want) {
		t.Errorf("asked %v, want %v", p.recentCalls, want)
	}
}

func TestGetSnowpackSummary_AsksAtMost5StationsWithin50Miles(t *testing.T) {
	// Seven stations, 1 to 7 tenths of a degree of latitude north (about 7 to 48 miles), and one 60 miles off.
	var stations []snotel.Station
	for i := 1; i <= 7; i++ {
		stations = append(stations, snotel.Station{StationTriplet: fmt.Sprintf("%d:CO:SNTL", i), StationID: fmt.Sprint(i),
			NetworkCode: "SNTL", Latitude: 37.9 + float64(i)/10, Longitude: -107.7})
	}
	stations = append(stations, snotel.Station{StationTriplet: "99:CO:SNTL", StationID: "99", NetworkCode: "SNTL", Latitude: 38.77, Longitude: -107.7})
	p := &fakeNormalsProvider{}
	_, err := newSeasonTestService(stations, p, &clock{redNow}).GetSnowpackSummary(37.9, -107.7)
	if !errors.Is(err, ErrNoNormalStation) {
		t.Fatalf("err = %v, want ErrNoNormalStation", err)
	}
	if want := "[1:CO:SNTL 2:CO:SNTL 3:CO:SNTL 4:CO:SNTL 5:CO:SNTL]"; fmt.Sprint(p.recentCalls) != want {
		t.Errorf("asked %v, want %s", p.recentCalls, want)
	}
}

func TestGetSnowpackSummary_NoStationInRangeAsksNothing(t *testing.T) {
	p := &fakeNormalsProvider{}
	_, err := newSeasonTestService(stationsFixture, p, &clock{redNow}).GetSnowpackSummary(mtWashLat, mtWashLon)
	if !errors.Is(err, ErrNoNormalStation) || len(p.recentCalls) != 0 {
		t.Errorf("err = %v, calls %v", err, p.recentCalls)
	}
}

func TestGetSnowpackSummary_AFailedStationStopsTheSearch(t *testing.T) {
	p := &fakeNormalsProvider{
		recentErr: map[string]error{"713:CO:SNTL": errors.New("503")},
		recent:    map[string][]snotel.StationData{"1060:CO:SNTL": loadNormalsFixture(t)},
	}
	_, err := newSeasonTestService(stationsFixture, p, &clock{redNow}).GetSnowpackSummary(redLat, redLon)
	if err == nil || errors.Is(err, ErrNoNormalStation) {
		t.Fatalf("err = %v, want the source's failure", err)
	}
	if len(p.recentCalls) != 1 {
		t.Errorf("asked %v after a failure, want only the nearest", p.recentCalls)
	}
}

func TestGetSnowpackSummary_BadPointsAndStationListFailure(t *testing.T) {
	s := NewSeasonServiceWithSource(fakeLister{err: errors.New("down")}, NewSNOTELNormals(&fakeNormalsProvider{}), slog.New(slog.DiscardHandler), time.Now)
	if _, err := s.GetSnowpackSummary(91, 0); !errors.Is(err, ErrInvalidLatitude) {
		t.Errorf("latitude 91: %v", err)
	}
	if _, err := s.GetSnowSeason(0, 181); !errors.Is(err, ErrInvalidLongitude) {
		t.Errorf("longitude 181: %v", err)
	}
	if _, err := s.GetSnowpackSummary(redLat, redLon); err == nil || errors.Is(err, ErrNoNormalStation) {
		t.Errorf("station list down: %v", err)
	}
}

func TestSeasonService_CachedAnswersMakeNoNewRequest(t *testing.T) {
	p := &fakeNormalsProvider{
		recent: map[string][]snotel.StationData{"713:CO:SNTL": loadNormalsFixture(t)},
		record: map[string][]snotel.StationData{"713:CO:SNTL": recordFixture()},
	}
	c := &clock{redNow}
	s := newSeasonTestService(stationsFixture, p, c)
	for range 3 {
		if _, err := s.GetSnowpackSummary(redLat, redLon); err != nil {
			t.Fatal(err)
		}
		if _, err := s.GetSnowSeason(redLat, redLon); err != nil {
			t.Fatal(err)
		}
	}
	if len(p.recentCalls) != 1 || len(p.recordCalls) != 1 {
		t.Fatalf("calls: recent %v, record %v, want one each", p.recentCalls, p.recordCalls)
	}
	if want := "713:CO:SNTL 1979-10-01 2026-12-30"; p.recordCalls[0] != want {
		t.Errorf("record call = %q, want %q", p.recordCalls[0], want)
	}

	// After an hour the summary is asked again; the record lasts 6 hours.
	c.t = redNow.Add(SummaryTTL + time.Minute)
	if _, err := s.GetSnowSeason(redLat, redLon); err != nil {
		t.Fatal(err)
	}
	if len(p.recentCalls) != 2 || len(p.recordCalls) != 1 {
		t.Errorf("after an hour: recent %d, record %d calls, want 2 and 1", len(p.recentCalls), len(p.recordCalls))
	}
	c.t = redNow.Add(RecordTTL + time.Minute)
	if _, err := s.GetSnowSeason(redLat, redLon); err != nil {
		t.Fatal(err)
	}
	if len(p.recordCalls) != 2 {
		t.Errorf("after 6 hours: record %d calls, want 2", len(p.recordCalls))
	}
}

func TestSeasonService_AFailureIsRememberedForAMinute(t *testing.T) {
	p := &fakeNormalsProvider{
		recent:    map[string][]snotel.StationData{"713:CO:SNTL": loadNormalsFixture(t)},
		recordErr: errors.New("503"),
	}
	c := &clock{redNow}
	s := newSeasonTestService(stationsFixture, p, c)
	for range 2 {
		if _, err := s.GetSnowSeason(redLat, redLon); err == nil {
			t.Fatal("want the record's failure")
		}
	}
	if len(p.recordCalls) != 1 {
		t.Errorf("record calls = %d within a minute, want 1", len(p.recordCalls))
	}
	c.t = redNow.Add(retryTTL + time.Second)
	_, _ = s.GetSnowSeason(redLat, redLon)
	if len(p.recordCalls) != 2 {
		t.Errorf("record calls = %d after a minute, want 2", len(p.recordCalls))
	}
}

func TestGetSnowSeason_SameStationAsTheSummaryWithItsHistory(t *testing.T) {
	p := &fakeNormalsProvider{
		recent: map[string][]snotel.StationData{"713:CO:SNTL": loadNormalsFixture(t)},
		record: map[string][]snotel.StationData{"713:CO:SNTL": recordFixture()},
	}
	got, err := newSeasonTestService(stationsFixture, p, &clock{redNow}).GetSnowSeason(redLat, redLon)
	if err != nil {
		t.Fatal(err)
	}
	if got.Summary.Station.Triplet != "713:CO:SNTL" || *got.Summary.PercentOfNormal != 124 {
		t.Errorf("summary = %+v", got.Summary)
	}
	if got.Season != 2027 || len(got.Days) != 365 || got.Days[0].Date != "2026-10-01" || got.Days[364].Date != "2027-09-30" {
		t.Fatalf("season %d with %d days, %s to %s", got.Season, len(got.Days), got.Days[0].Date, got.Days[len(got.Days)-1].Date)
	}
	if d := got.Days[89]; d.Date != "2026-12-29" || d.WaterIn == nil || *d.WaterIn != 11.8 {
		t.Errorf("Dec 29 = %+v, want this season's 11.8", d)
	}
	if len(got.PastSeasons) != 11 {
		t.Errorf("past seasons = %d, want 10 recent and the lowest", len(got.PastSeasons))
	}
}

// recordFixture is a station record shaped from the live sample: seasons ending 1981 to 2026 each hold the
// same water all season, 1 inch for 1981 up to 46 for 2026, and this season holds the live values of
// December 27 to 29, 2026.
func recordFixture() []snotel.StationData {
	var values []snotel.Value
	for season := 1981; season <= 2026; season++ {
		start := seasonStart(season)
		for d := start; d.Before(seasonStart(season + 1)); d = d.AddDate(0, 0, 1) {
			values = append(values, snotel.Value{Date: d.Format(dateLayout), Value: f64(float64(season - 1980))})
		}
	}
	values = append(values,
		snotel.Value{Date: "2026-12-27", Value: f64(11.8)},
		snotel.Value{Date: "2026-12-28", Value: f64(11.9)},
		snotel.Value{Date: "2026-12-29", Value: f64(11.8)},
	)
	return waterDays("713:CO:SNTL", nil, values...)
}

func TestSNOTELNormals_DropsOtherStationsElementsAndBadValues(t *testing.T) {
	data := waterDays("713:CO:SNTL", &snotel.TimingCentralTendencies{MedianPeak: &snotel.DayOfYearValue{Month: 13, Day: 1, Value: f64(20)}},
		snotel.Value{Date: "2026-12-28", Value: f64(-1), Median: f64(5)},
		snotel.Value{Date: "2026-12-29", Value: f64(3)},
	)
	data = append(data, waterDays("1:CO:SNTL", nil, snotel.Value{Date: "2026-12-29", Value: f64(9), Median: f64(9)})...)
	data[0].Data = append(data[0].Data, snotel.ElementData{StationElement: snotel.StationElement{ElementCode: "SNWD"},
		Values: []snotel.Value{{Date: "2026-12-29", Value: f64(50), Median: f64(40)}}})
	src := NewSNOTELNormals(&fakeNormalsProvider{recent: map[string][]snotel.StationData{"713:CO:SNTL": data}})
	got, err := src.RecentWater(Station{Triplet: "713:CO:SNTL"}, "2026-12-27", "2026-12-30")
	if err != nil {
		t.Fatal(err)
	}
	if got.Peak != nil {
		t.Errorf("peak = %+v, want none for month 13", got.Peak)
	}
	if len(got.Days) != 2 || got.Days[0].WaterIn != nil || *got.Days[0].NormalIn != 5 || *got.Days[1].WaterIn != 3 || got.Days[1].NormalIn != nil {
		t.Errorf("days = %+v", got.Days)
	}
}
