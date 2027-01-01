package bcsnow

import (
	"errors"
	"log/slog"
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

// The samples in testdata are hand-written in the live shape of 2026-12-29: St. Leon Creek's station is the
// real feature, the other stations and every value are made up to cover the edge cases.
var sampleNow = time.Date(2026, 12, 29, 20, 0, 0, 0, time.UTC)

// source serves the files in dir and counts requests by path.
type source struct {
	dir       string
	mu        sync.Mutex
	calls     map[string]int
	userAgent string
	fail      map[string]int
	srv       *httptest.Server
}

func newSource(t *testing.T) *source {
	t.Helper()
	s := &source{dir: "testdata/", calls: map[string]int{}, fail: map[string]int{}}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.calls[r.URL.Path]++
		s.userAgent = r.Header.Get("User-Agent")
		status := s.fail[r.URL.Path]
		s.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/data/")
		if r.URL.Path == "/stations" {
			name = "stations.json"
		}
		body, err := os.ReadFile(s.dir + name)
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *source) count(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls[path]
}

// testClient is a client on the sample server with a clock the test moves.
func testClient(s *source, now *time.Time) *Client {
	return newClient(httpclient.New("medi-test"), s.srv.URL+"/data/", s.srv.URL+"/stations",
		slog.New(slog.DiscardHandler), func() time.Time { return *now })
}

func readingAt(t *testing.T, readings []snowpack.Reading, at string) (float64, bool) {
	t.Helper()
	when, err := time.Parse("2006-01-02 15:04", at)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range readings {
		if r.Time.Equal(when) {
			return r.Value, true
		}
	}
	return 0, false
}

func TestReadings_GivenTheSamples_ThenValuesAreConvertedAndMissingCellsAreLeftOut(t *testing.T) {
	now := sampleNow
	c := testClient(newSource(t), &now)
	got, err := c.Readings()
	if err != nil {
		t.Fatal(err)
	}
	if !got.FetchedAt.Equal(sampleNow) {
		t.Errorf("fetchedAt = %v", got.FetchedAt)
	}
	st := got.Stations["2B08P"]
	checks := []struct {
		name     string
		readings []snowpack.Reading
		at       string
		want     float64
	}{
		{"St. Leon depth", st.DepthIn, "2026-12-29 18:00", 65.0},                      // 165.1 cm
		{"St. Leon water", st.WaterIn, "2026-12-29 19:00", 14.9},                      // 378 mm
		{"Yellowhead temp", got.Stations["1A01P"].AirTempF, "2026-12-29 18:00", 26.2}, // -3.2 C
	}
	for _, c := range checks {
		v, ok := readingAt(t, c.readings, c.at)
		if !ok || v != c.want {
			t.Errorf("%s at %s = %v (present %v), want %v", c.name, c.at, v, ok, c.want)
		}
	}
	// Empty, non-number and negative cells are missing, never 0.
	if _, ok := readingAt(t, got.Stations["1A01P"].WaterIn, "2026-12-29 19:00"); ok {
		t.Error("an empty cell came back as a reading")
	}
	if _, ok := readingAt(t, got.Stations["1A01P"].WaterIn, "2026-12-28 19:00"); ok {
		t.Error(`"abc" came back as a reading`)
	}
	if _, ok := readingAt(t, got.Stations["2B99P"].WaterIn, "2026-12-29 17:00"); ok {
		t.Error("a negative snow water came back as a reading")
	}
	// St. Leon Creek is missing from the temperature file.
	if len(st.AirTempF) != 0 {
		t.Errorf("St. Leon temps = %v, want none", st.AirTempF)
	}
	// The column with no valid id is skipped.
	for id := range got.Stations {
		if !stationIDPattern.MatchString(id) {
			t.Errorf("station id %q came back", id)
		}
	}
}

func TestReadings_GivenACachedFile_ThenNoNewRequestWithinAnHour(t *testing.T) {
	now := sampleNow
	src := newSource(t)
	c := testClient(src, &now)
	for range 3 {
		if _, err := c.Readings(); err != nil {
			t.Fatal(err)
		}
	}
	now = now.Add(59 * time.Minute)
	if _, err := c.Readings(); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"SD", "SW", "TA"} {
		if n := src.count("/data/" + f + ".csv"); n != 1 {
			t.Errorf("%s.csv asked %d times within the hour, want 1", f, n)
		}
	}
	now = sampleNow.Add(ReadingsTTL + time.Minute)
	if _, err := c.Readings(); err != nil {
		t.Fatal(err)
	}
	if n := src.count("/data/SD.csv"); n != 2 {
		t.Errorf("SD.csv asked %d times after the hour, want 2", n)
	}
	if n := src.count("/data/PC.csv"); n != 0 {
		t.Errorf("PC.csv asked %d times for readings, want 0", n)
	}
}

func TestStations_GivenTheSample_ThenOnlyActiveStationsInFeetOnceADay(t *testing.T) {
	now := sampleNow
	src := newSource(t)
	c := testClient(src, &now)
	got, err := c.Stations()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("stations = %v, want 3 (inactive and bad id left out)", got)
	}
	st := got[0]
	if st.ID != "2B08P" || st.Name != "St. Leon Creek" || st.ElevationFt != 5906 ||
		st.Latitude != 50.43417224 || st.Longitude != -117.7012139 || st.URL != snowpack.BCSourceURL {
		t.Errorf("station = %+v", st)
	}
	now = now.Add(23 * time.Hour)
	if _, err := c.Stations(); err != nil {
		t.Fatal(err)
	}
	if n := src.count("/stations"); n != 1 {
		t.Errorf("station list asked %d times within a day, want 1", n)
	}
	if src.userAgent != "medi-test" {
		t.Errorf("User-Agent = %q", src.userAgent)
	}
}

func TestDailyWater_GivenTheSamples_ThenTheLastReadingOfEachUTCDayAndEveryDayInBetween(t *testing.T) {
	now := sampleNow
	c := testClient(newSource(t), &now)
	got, err := c.DailyWater("2B08P")
	if err != nil {
		t.Fatal(err)
	}
	f := func(v float64) *float64 { return &v }
	want := []snowpack.DailyWater{
		{Date: "2026-12-20", WaterIn: f(13.8)},
		// No valid reading from Dec 21 to 25: each day is there, missing, never 0.
		{Date: "2026-12-21"}, {Date: "2026-12-22"}, {Date: "2026-12-23"}, {Date: "2026-12-24"}, {Date: "2026-12-25"},
		{Date: "2026-12-26", WaterIn: f(14.6)},
		{Date: "2026-12-27", WaterIn: f(14.8)},
		{Date: "2026-12-28", WaterIn: f(14.8), PrecipIn: f(30.3)}, // 377 mm; 770 mm at 12:00, 23:00 empty
		{Date: "2026-12-29", WaterIn: f(14.9), PrecipIn: f(30.8)},
	}
	if len(got) != len(want) {
		t.Fatalf("days = %d, want %d: %+v", len(got), len(want), got)
	}
	same := func(a, b *float64) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }
	for i := range want {
		if got[i].Date != want[i].Date || !same(got[i].WaterIn, want[i].WaterIn) || !same(got[i].PrecipIn, want[i].PrecipIn) {
			t.Errorf("day %d = %s %v %v, want %s %v %v", i, got[i].Date, deref(got[i].WaterIn), deref(got[i].PrecipIn),
				want[i].Date, deref(want[i].WaterIn), deref(want[i].PrecipIn))
		}
	}
	none, err := c.DailyWater("9Z99Z")
	if err != nil || len(none) != 0 {
		t.Errorf("unknown station = %v, %v; want no days", none, err)
	}
}

func deref(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}

func TestReadings_GivenAFileFails_ThenAnErrorRetriedAfterAMinute(t *testing.T) {
	now := sampleNow
	src := newSource(t)
	src.fail["/data/TA.csv"] = http.StatusServiceUnavailable
	c := testClient(src, &now)
	if _, err := c.Readings(); err == nil {
		t.Fatal("want an error when a file fails")
	}
	if _, err := c.Readings(); err == nil {
		t.Fatal("want the failure remembered")
	}
	if n := src.count("/data/TA.csv"); n != 1 {
		t.Errorf("TA.csv asked %d times within the minute, want 1", n)
	}
	delete(src.fail, "/data/TA.csv")
	now = now.Add(2 * time.Minute)
	if _, err := c.Readings(); err != nil {
		t.Errorf("after the retry: %v", err)
	}
}

// A source that is down for most of a day must not use up the daily cap: retries back off to once an hour,
// so the first refresh after it recovers still gets through.
func TestDailyWater_GivenTheSourceIsDownForHours_ThenRetriesBackOffAndTheCapIsNotReached(t *testing.T) {
	now := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	src := newSource(t)
	for _, f := range []string{"SW", "PC", "SD", "TA"} {
		src.fail["/data/"+f+".csv"] = http.StatusServiceUnavailable
	}
	src.fail["/stations"] = http.StatusServiceUnavailable
	c := testClient(src, &now)
	// Asked every minute for 22 hours while every file and the list fail.
	for i := 0; i < 22*60; i++ {
		if _, err := c.DailyWater("2B08P"); err == nil {
			t.Fatal("want an error while the source is down")
		}
		_, _ = c.Readings()
		_, _ = c.Stations()
		now = now.Add(time.Minute)
	}
	if n := src.count("/data/SW.csv"); n > 30 {
		t.Errorf("SW.csv asked %d times in 22 hours down, want at most 30", n)
	}
	src.mu.Lock()
	src.fail = map[string]int{}
	src.mu.Unlock()
	now = now.Add(maxRetryTTL)
	if _, err := c.DailyWater("2B08P"); err != nil {
		t.Fatalf("after recovery: %v", err)
	}
	if _, err := c.Readings(); err != nil {
		t.Fatalf("after recovery: %v", err)
	}
	if _, err := c.Stations(); err != nil {
		t.Fatalf("after recovery: %v", err)
	}
}

func TestFailureCount_DoublesUpToTheMaxAndResetsOnSuccess(t *testing.T) {
	f := &failureCount{inRow: map[string]int{}}
	down := errors.New("down")
	want := []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 16 * time.Minute,
		32 * time.Minute, time.Hour, time.Hour}
	for i, w := range want {
		if got := f.ttl("SW", down, ReadingsTTL); got != w {
			t.Errorf("failure %d: ttl = %v, want %v", i+1, got, w)
		}
	}
	if got := f.ttl("PC", down, ReadingsTTL); got != time.Minute {
		t.Errorf("another key's first failure: ttl = %v, want a minute", got)
	}
	if got := f.ttl("SW", nil, ReadingsTTL); got != ReadingsTTL {
		t.Errorf("success: ttl = %v, want %v", got, ReadingsTTL)
	}
	if got := f.ttl("SW", down, ReadingsTTL); got != time.Minute {
		t.Errorf("first failure after a success: ttl = %v, want a minute", got)
	}
}

func TestGet_GivenABodyOverTheCap_ThenAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", MaxStationsBytes+1)))
	}))
	defer srv.Close()
	now := sampleNow
	c := newClient(httpclient.New("medi-test"), srv.URL+"/", srv.URL, slog.New(slog.DiscardHandler), func() time.Time { return now })
	if _, err := c.Stations(); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Errorf("err = %v, want the cap", err)
	}
}

func TestHTTPSOnly_RefusesARedirectOffHTTPS(t *testing.T) {
	plain := &http.Request{URL: &url.URL{Scheme: "http", Host: "example.com"}}
	if err := httpsOnly(plain, nil); err == nil {
		t.Error("a redirect to http was allowed")
	}
	secure := &http.Request{URL: &url.URL{Scheme: "https", Host: "example.com"}}
	if err := httpsOnly(secure, nil); err != nil {
		t.Errorf("a redirect to https was refused: %v", err)
	}
	if err := httpsOnly(secure, make([]*http.Request, 5)); err == nil {
		t.Error("a sixth redirect was allowed")
	}
	if NewClient(slog.New(slog.DiscardHandler), "medi-test").httpClient.CheckRedirect == nil {
		t.Error("the real client has no redirect check")
	}
}

func TestParseReadings_GivenAWrongFirstColumn_ThenAnError(t *testing.T) {
	if _, err := parseReadings([]byte("station,1A01P Yellowhead Lake\n"), SnowWater, sampleNow); err == nil {
		t.Error("want an error for a file without DATE(UTC)")
	}
	if _, err := parseReadings([]byte("\ufeffDATE(UTC),1A01P Yellowhead Lake\n2026-12-29 18:00,201\n"), SnowWater, sampleNow); err != nil {
		t.Errorf("a byte order mark failed the file: %v", err)
	}
}

// An empty active-station list is treated as a failure, remembered for a minute: the live list always has
// stations, even out of season, so an empty one means a broken answer. The service then marks British
// Columbia failed but still answers with SNOTEL's stations.
func TestStations_GivenNoActiveStation_ThenAnErrorRetriedAfterAMinute(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		_, _ = w.Write([]byte(`{"type":"FeatureCollection","features":[]}`))
	}))
	t.Cleanup(srv.Close)
	now := sampleNow
	c := newClient(httpclient.New("medi-test"), srv.URL+"/data/", srv.URL+"/stations",
		slog.New(slog.DiscardHandler), func() time.Time { return now })
	if _, err := c.Stations(); err == nil {
		t.Fatal("want an error for a list with no active station")
	}
	if _, err := c.Stations(); err == nil {
		t.Fatal("want the failure remembered")
	}
	now = now.Add(2 * time.Minute)
	_, _ = c.Stations()
	mu.Lock()
	defer mu.Unlock()
	if calls != 2 {
		t.Errorf("station list asked %d times, want 2 (once, then once after the minute)", calls)
	}
}

func TestDailyWater_GivenManyStations_ThenEachFileIsDownloadedOnce(t *testing.T) {
	now := sampleNow
	src := newSource(t)
	c := testClient(src, &now)
	for _, id := range []string{"1A01P", "2B08P", "2B99P", "9Z99Z"} {
		if _, err := c.DailyWater(id); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"SW", "PC"} {
		if n := src.count("/data/" + f + ".csv"); n != 1 {
			t.Errorf("%s.csv asked %d times for 4 stations, want 1", f, n)
		}
	}
}

func TestDailyWater_GivenAStationWithAGapAtTheEnd_ThenTheLastDaysAreMissing(t *testing.T) {
	// 2B99P's only valid snow water is on Dec 20; its later cells are empty or negative.
	now := sampleNow
	c := testClient(newSource(t), &now)
	got, err := c.DailyWater("2B99P")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 10 || got[0].Date != "2026-12-20" || got[9].Date != "2026-12-29" {
		t.Fatalf("days = %+v, want Dec 20 to 29", got)
	}
	if got[0].WaterIn == nil || *got[0].WaterIn != 3.9 {
		t.Errorf("Dec 20 = %v, want 3.9 (100 mm)", deref(got[0].WaterIn))
	}
	for _, d := range got[1:] {
		if d.WaterIn != nil || d.PrecipIn != nil {
			t.Errorf("%s = %v %v, want missing", d.Date, deref(d.WaterIn), deref(d.PrecipIn))
		}
	}
}

func TestGet_GivenTheDailyCapIsReached_ThenNoMoreCallsUntilTheNextUTCDay(t *testing.T) {
	now := sampleNow
	src := newSource(t)
	c := testClient(src, &now)
	c.calls.limit = 3
	// The list and two files: the whole day's cap, across both hosts.
	if _, err := c.Stations(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.DailyWater("2B08P"); err != nil {
		t.Fatal(err)
	}
	_, err := c.Readings()
	if !errors.Is(err, ErrDailyCap) || !strings.Contains(err.Error(), "daily cap") {
		t.Fatalf("err = %v, want the daily cap", err)
	}
	now = now.Add(2 * time.Minute) // past the failure's retry time, same UTC day
	if _, err := c.Readings(); !errors.Is(err, ErrDailyCap) {
		t.Fatalf("err = %v, want the daily cap still", err)
	}
	for _, f := range []string{"SD", "TA"} {
		if n := src.count("/data/" + f + ".csv"); n != 0 {
			t.Errorf("%s.csv asked %d times over the cap, want 0", f, n)
		}
	}
	now = time.Date(2026, 12, 30, 0, 30, 0, 0, time.UTC)
	if _, err := c.Readings(); err != nil {
		t.Errorf("the next UTC day: %v", err)
	}
	if n := src.count("/data/SD.csv"); n != 1 {
		t.Errorf("SD.csv asked %d times on the next day, want 1", n)
	}
}

func TestGet_GivenASlowAnswer_ThenTheRequestIsAbandoned(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	hc := httpclient.New("medi-test")
	hc.Timeout = 50 * time.Millisecond
	now := sampleNow
	c := newClient(hc, srv.URL+"/data/", srv.URL+"/stations", slog.New(slog.DiscardHandler), func() time.Time { return now })
	start := time.Now()
	if _, err := c.Stations(); err == nil {
		t.Fatal("want an error for a request over the timeout")
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("took %v, want the request abandoned", took)
	}
	if got := NewClient(slog.New(slog.DiscardHandler), "medi-test").httpClient.Timeout; got != Timeout {
		t.Errorf("the real client's timeout = %v, want %v", got, Timeout)
	}
}

// writeFiles is a source that serves the depth, water and temperature files given.
func writeFiles(t *testing.T, depth, water, temp string) *source {
	t.Helper()
	src := newSource(t)
	src.dir = t.TempDir() + "/"
	for name, body := range map[string]string{"SD.csv": depth, "SW.csv": water, "TA.csv": temp} {
		if err := os.WriteFile(src.dir+name, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return src
}

// A depth sensor that fails reads less than the water in the snow, which can't happen (MEDI-934). 3A25P's
// values are the province's; the other stations are made up.
func TestReadings_ADepthLessThanItsWaterIsLeftOut(t *testing.T) {
	const header = "DATE(UTC),3A25P Squamish River Upper,1A01P Under two inches,2B08P Equal," +
		"3B31P Water late,1C20P No water near\n"
	src := writeFiles(t,
		header+
			"2026-12-30 23:00,203,1,59,100,100\n"+
			"2026-12-31 04:00,9,1,59,0.2,9\n",
		header+
			"2026-12-30 23:00,582,40,590,67,500\n"+
			"2026-12-31 02:00,,,,67,\n"+
			"2026-12-31 04:00,590,50.8,590,,\n",
		header+"2026-12-31 04:00,-5,-5,-5,-5,-5\n")
	now := time.Date(2026, 12, 31, 5, 0, 0, 0, time.UTC)
	got, err := testClient(src, &now).Readings()
	if err != nil {
		t.Fatal(err)
	}
	const before, after = "2026-12-30 23:00", "2026-12-31 04:00"
	for _, c := range []struct {
		name, id, at string
		want         float64
		given        bool
	}{
		{"203 cm with 582 mm of water", "3A25P", before, 79.9, true},
		{"9 cm with 590 mm", "3A25P", after, 0, false},
		{"under 2 in of water", "1A01P", before, 0.4, true},
		{"2 in of water", "1A01P", after, 0, false},
		{"as deep as its water", "2B08P", after, 23.2, true},
		{"water 2 hours older", "3B31P", after, 0, false},
		{"no water within hours", "1C20P", after, 3.5, true},
	} {
		v, ok := readingAt(t, got.Stations[c.id].DepthIn, c.at)
		if ok != c.given || v != c.want {
			t.Errorf("%s: depth = %v (given %v), want %v (given %v)", c.name, v, ok, c.want, c.given)
		}
	}
	st := got.Stations["3A25P"]
	if v, ok := readingAt(t, st.WaterIn, after); !ok || v != 23.2 {
		t.Errorf("water = %v (given %v), want 23.2", v, ok)
	}
	if v, ok := readingAt(t, st.AirTempF, after); !ok || v != 23 {
		t.Errorf("temperature = %v (given %v), want 23", v, ok)
	}
}

// The water a depth is checked against: which hour's, and how far away it may be (MEDI-934).
func TestImpossibleDepth_WhichWaterItComparesWith(t *testing.T) {
	at := time.Date(2026, 12, 31, 4, 0, 0, 0, time.UTC)
	water := func(hours int, inches float32) hourValue {
		return hourValue{hour: hourOf(at.Add(time.Duration(hours) * time.Hour)), value: inches}
	}
	for _, c := range []struct {
		name  string
		depth float64
		water []hourValue
		want  bool
	}{
		{"3 hours before", 3.5, []hourValue{water(-3, 23.2)}, true},
		{"3 hours after", 3.5, []hourValue{water(3, 23.2)}, true},
		{"4 hours before", 3.5, []hourValue{water(-4, 23.2)}, false},
		{"4 hours after", 3.5, []hourValue{water(4, 23.2)}, false},
		{"only a later one", 3.5, []hourValue{water(1, 23.2)}, true},
		{"a later one that is closer", 3.5, []hourValue{water(-3, 1), water(1, 23.2)}, true},
		{"two as close, the earlier at 2 in", 0.4, []hourValue{water(-1, 2), water(1, 1)}, true},
		{"two as close, the earlier under 2 in", 0.4, []hourValue{water(-1, 1), water(1, 23.2)}, false},
	} {
		if got := impossibleDepth(c.depth, at, c.water); got != c.want {
			t.Errorf("%s: impossibleDepth = %v, want %v", c.name, got, c.want)
		}
	}
}
