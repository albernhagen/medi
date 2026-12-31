package absnow

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/providers/httpclient"
	"medi/internal/snowpack"
)

// testdata/envdata_05BB803_table.json is hand-written in the live shape of 2026-12-30, shortened to a few
// rows a day. Its third column is a manual survey (SW-SS) with a different value, so reading it by mistake
// shows. Its December 29 ends at 179 mm, the ticket's hand-checked value. sampleNow is 22:00 on December 29,
// Mountain Standard Time.
var sampleNow = time.Date(2026, 12, 30, 5, 0, 0, 0, time.UTC)

// Near Banff, Alberta.
const banffLat, banffLon = 51.1784, -115.5708

// source serves testdata files by name and counts requests.
type source struct {
	mu        sync.Mutex
	calls     map[string]int
	userAgent string
	status    int
	body      []byte
	srv       *httptest.Server
}

func newSource(t *testing.T) *source {
	t.Helper()
	s := &source{calls: map[string]int{}}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.calls[r.URL.Path]++
		s.userAgent = r.Header.Get("User-Agent")
		status, override := s.status, s.body
		s.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		if override != nil {
			_, _ = w.Write(override)
			return
		}
		body, err := os.ReadFile("testdata/" + strings.TrimPrefix(r.URL.Path, "/envdata/"))
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *source) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, c := range s.calls {
		n += c
	}
	return n
}

func testClient(s *source, now *time.Time) *Client {
	return newClient(httpclient.New("medi-test"), s.srv.URL+"/envdata/", slog.New(slog.DiscardHandler),
		func() time.Time { return *now })
}

func waterOn(values []snowpack.WaterValue, date string) (float64, bool) {
	for _, v := range values {
		if v.Date == date {
			return math.Round(v.WaterIn*25.4*10) / 10, true
		}
	}
	return 0, false
}

func TestStations_AreTheDataFilesWithNoCall(t *testing.T) {
	src := newSource(t)
	now := sampleNow
	stations, err := testClient(src, &now).Stations()
	if err != nil {
		t.Fatal(err)
	}
	if len(stations) != 16 {
		t.Fatalf("stations = %d, want the data file's 16", len(stations))
	}
	var sunshine *snowpack.NetworkStation
	for i := range stations {
		if stations[i].ID == "05BB803" {
			sunshine = &stations[i]
		}
	}
	if sunshine == nil || sunshine.Name != "Sunshine Village" || sunshine.ElevationFt != 7316 ||
		sunshine.Latitude != 51.077454 || sunshine.URL != StationPageURL {
		t.Errorf("Sunshine Village = %+v", sunshine)
	}
	if src.count() != 0 {
		t.Errorf("calls = %d, want none", src.count())
	}
}

func TestWaterHistory_JoinsPastYearsAndTheLast5Days(t *testing.T) {
	src := newSource(t)
	now := sampleNow
	c := testClient(src, &now)
	got, err := c.WaterHistory("05BB803")
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Date > "1990-01-01" {
		t.Errorf("first day = %s, want the record from the 1980s", got[0].Date)
	}
	for i := 1; i < len(got); i++ {
		if got[i].Date <= got[i-1].Date {
			t.Fatalf("not oldest first at %s", got[i].Date)
		}
	}
	// The last reading of each Mountain Standard Time day, from the SW column, never the manual survey.
	for date, want := range map[string]float64{"2026-12-25": 170, "2026-12-26": 172, "2026-12-28": 176, "2026-12-29": 179} {
		if v, ok := waterOn(got, date); !ok || v != want {
			t.Errorf("%s = %v mm (%v), want %v", date, v, ok, want)
		}
	}
	for _, date := range []string{"2026-12-27", "2026-12-30", "2026-12-24", "2025-12-29"} {
		if v, ok := waterOn(got, date); ok {
			t.Errorf("%s = %v mm, want missing, not 0", date, v)
		}
	}
	if v, ok := waterOn(got, "2024-12-29"); !ok || v <= 0 {
		t.Errorf("2024-12-29 = %v (%v), want the data file's past value", v, ok)
	}
	if src.userAgent != "medi-test" {
		t.Errorf("User-Agent = %q", src.userAgent)
	}
}

func TestWaterHistory_ReusesAStationsFileForAnHour(t *testing.T) {
	src := newSource(t)
	now := sampleNow
	c := testClient(src, &now)
	for range 3 {
		if _, err := c.WaterHistory("05BB803"); err != nil {
			t.Fatal(err)
		}
	}
	if src.count() != 1 {
		t.Fatalf("calls = %d, want 1", src.count())
	}
	now = now.Add(ReadingsTTL)
	if _, err := c.WaterHistory("05BB803"); err != nil {
		t.Fatal(err)
	}
	if src.count() != 2 {
		t.Errorf("calls after an hour = %d, want 2", src.count())
	}
}

func TestWaterHistory_AsksOnlyForStationsInTheDataFile(t *testing.T) {
	src := newSource(t)
	now := sampleNow
	c := testClient(src, &now)
	for _, id := range []string{"05ZZ999", "../../x", "05bb803", "", "05BB803?x=1"} {
		got, err := c.WaterHistory(id)
		if err != nil || len(got) != 0 {
			t.Errorf("%q = %d values, %v; want none", id, len(got), err)
		}
	}
	if src.count() != 0 {
		t.Errorf("calls = %d, want none", src.count())
	}
}

func TestWaterHistory_FailsWhenTheSourceFailsAndBacksOff(t *testing.T) {
	src := newSource(t)
	src.status = http.StatusBadGateway
	now := sampleNow
	c := testClient(src, &now)
	if _, err := c.WaterHistory("05BB803"); err == nil {
		t.Fatal("want an error")
	}
	if _, err := c.WaterHistory("05BB803"); err == nil {
		t.Fatal("want the remembered error")
	}
	if src.count() != 1 {
		t.Errorf("calls = %d, want the failure kept a minute", src.count())
	}
}

func TestWaterHistory_RefusesABodyOver1MB(t *testing.T) {
	src := newSource(t)
	src.body = []byte(strings.Repeat(" ", MaxFileBytes+1))
	now := sampleNow
	if _, err := testClient(src, &now).WaterHistory("05BB803"); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Errorf("err = %v, want the size cap", err)
	}
}

func TestWaterHistory_StopsAtTheDailyCap(t *testing.T) {
	src := newSource(t)
	now := sampleNow
	c := testClient(src, &now)
	c.used, c.day = DailyCallCap, now.UTC().Format(dateLayout)
	if _, err := c.WaterHistory("05BB803"); !errors.Is(err, ErrDailyCap) {
		t.Fatalf("err = %v, want ErrDailyCap", err)
	}
	if src.count() != 0 {
		t.Errorf("calls = %d, want none over the cap", src.count())
	}
}

func TestHTTPSOnly_RefusesARedirectOffHTTPS(t *testing.T) {
	plain := &http.Request{URL: &url.URL{Scheme: "http", Host: "example.com"}}
	if err := httpsOnly(plain, nil); err == nil {
		t.Error("want a redirect to http refused")
	}
	secure := &http.Request{URL: &url.URL{Scheme: "https", Host: "rivers.alberta.ca"}}
	if err := httpsOnly(secure, nil); err != nil {
		t.Errorf("https redirect: %v", err)
	}
	if err := httpsOnly(secure, make([]*http.Request, 5)); err == nil {
		t.Error("want a stop after 5 redirects")
	}
}

func TestRecentReadings_GivesEachDaysLastReadingInOneCall(t *testing.T) {
	src := newSource(t)
	now := sampleNow
	c := testClient(src, &now)
	got, err := c.RecentReadings(context.Background(), "05BB803")
	if err != nil {
		t.Fatal(err)
	}
	// December 27 has no reading, and the rows after now are ignored.
	want := map[string]float64{"2026-12-25": 170, "2026-12-26": 172, "2026-12-28": 176, "2026-12-29": 179}
	if len(got) != len(want) {
		t.Errorf("got %+v, want %d days", got, len(want))
	}
	for _, r := range got {
		if r.WaterMM != want[r.Date] {
			t.Errorf("%s = %v mm, want %v", r.Date, r.WaterMM, want[r.Date])
		}
	}
	// 21:45 on December 29, Mountain Standard Time.
	if last := got[len(got)-1]; !last.ReadAt.Equal(time.Date(2026, 12, 30, 4, 45, 0, 0, time.UTC)) {
		t.Errorf("read at %v", last.ReadAt)
	}
	if src.count() != 1 {
		t.Errorf("calls = %d, want 1", src.count())
	}
	if none, err := c.RecentReadings(context.Background(), "../../x"); err != nil || none != nil || src.count() != 1 {
		t.Errorf("an unknown station = %v, %v after %d calls; want none and no call", none, err, src.count())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.RecentReadings(ctx, "05BB803"); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want the caller's time limit to stop the call", err)
	}
}

func TestStations_FitTheNightlyLimit(t *testing.T) {
	now := sampleNow
	stations, err := testClient(newSource(t), &now).Stations()
	if err != nil || len(stations) > snowpack.MaxStationsSaved {
		t.Errorf("%d stations, %v; the digest command saves at most %d", len(stations), err, snowpack.MaxStationsSaved)
	}
}

func TestParseLive_FindsSnowWaterByItsParameterName(t *testing.T) {
	// SW is listed first but sits in the second column; SW-SS and SD-SS are manual and never read.
	body := []byte(`{"station_no":"05CA805","ts_metadata":[
		{"ts_data_sequence":2,"parameter_name":"SW","ts_units":"mm"},
		{"ts_data_sequence":1,"parameter_name":"SW-SS","ts_units":"mm"},
		{"ts_data_sequence":3,"parameter_name":"SD-SS","ts_units":"cm"}],
		"data":[{"values":["2026-12-29 20:45:00",500.0,114.0,90.0]}]}`)
	got, err := parseLive(body, "05CA805", sampleNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Date != "2026-12-29" || got[0].WaterMM != 114 {
		t.Errorf("got %+v, want 114 mm on December 29 from the SW column", got)
	}
}

func TestParseLive_RejectsFilesItCannotTrust(t *testing.T) {
	tests := map[string]string{
		"another station": `{"station_no":"05BB803","ts_metadata":[{"ts_data_sequence":1,"parameter_name":"SW","ts_units":"mm"}],"data":[]}`,
		"no SW column":    `{"station_no":"05CA805","ts_metadata":[{"ts_data_sequence":1,"parameter_name":"SW-SS","ts_units":"mm"}],"data":[]}`,
		"SW not in mm":    `{"station_no":"05CA805","ts_metadata":[{"ts_data_sequence":1,"parameter_name":"SW","ts_units":"in"}],"data":[]}`,
		"two SW columns":  `{"station_no":"05CA805","ts_metadata":[{"ts_data_sequence":1,"parameter_name":"SW","ts_units":"mm"},{"ts_data_sequence":2,"parameter_name":"SW","ts_units":"mm"}],"data":[]}`,
		"SW out of range": `{"station_no":"05CA805","ts_metadata":[{"ts_data_sequence":0,"parameter_name":"SW","ts_units":"mm"}],"data":[]}`,
		"not JSON":        `<html>`,
	}
	for name, body := range tests {
		if _, err := parseLive([]byte(body), "05CA805", sampleNow); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestParseLive_SkipsValuesThatAreNotReadings(t *testing.T) {
	body := []byte(`{"station_no":"05CA805","ts_metadata":[{"ts_data_sequence":1,"parameter_name":"SW","ts_units":"mm"}],
		"data":[{"values":["2026-12-28 10:00:00",-5]},{"values":["2026-12-28 11:00:00",9000]},
		{"values":["2026-12-28 12:00:00","x"]},{"values":["yesterday",100]},{"values":["2026-12-28 13:00:00"]},
		{"values":["2026-12-29 10:00:00",110.0]},{"values":["2026-12-29 11:00:00",null]}]}`)
	got, err := parseLive(body, "05CA805", sampleNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Date != "2026-12-29" {
		t.Errorf("got %+v, want only December 29's 110 mm", got)
	}
}

func TestParsePast_ChecksTheDataFile(t *testing.T) {
	if _, err := parsePast(stationsCSV, pastWaterCSV); err != nil {
		t.Fatalf("embedded data: %v", err)
	}
	bad := map[string][2]string{
		"bad id":         {"id,name,latitude,longitude,elevation_m\nX,Y,1,2,3\n", "date\n"},
		"unknown column": {"id,name,latitude,longitude,elevation_m\n05BB803,S,51,-115,2230\n", "date,05ZZ999\n"},
		"bad date":       {"id,name,latitude,longitude,elevation_m\n05BB803,S,51,-115,2230\n", "date,05BB803\nsoon,1\n"},
	}
	for name, files := range bad {
		if _, err := parsePast([]byte(files[0]), []byte(files[1])); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}
