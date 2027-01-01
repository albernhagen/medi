package bcsnow

import (
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/snowpack"
)

// The daily snow water samples are hand-written in the live shape of 2026-12-30: the two files have different
// columns in a different order, the archive's rows are at 16:00 and the daily file's at 00:00, and the newest
// daily row is empty.

const (
	archivePath = "/data/" + waterArchiveFile
	dailyPath   = "/data/" + dailyWaterFile
)

func inches(mm float64) float64 { return mm / 25.4 }

func waterOn(values []snowpack.WaterValue, date string) (float64, bool) {
	for _, v := range values {
		if v.Date == date {
			return v.WaterIn, true
		}
	}
	return 0, false
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestWaterHistory_JoinsBothFilesByStationIDAndCalendarDate(t *testing.T) {
	now := sampleNow
	c := testClient(newSource(t), &now)
	got, err := c.WaterHistory("2A06P")
	if err != nil {
		t.Fatal(err)
	}
	// December 28, 2025 is an empty cell: missing, not 0. The daily file's 530 mm wins over the archive's
	// 520.5 on December 29, 2025.
	want := []snowpack.WaterValue{
		{Date: "2025-12-27", WaterIn: inches(500)},
		{Date: "2025-12-29", WaterIn: inches(530)},
		{Date: "2026-12-28", WaterIn: inches(371)},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i].Date != want[i].Date || !near(got[i].WaterIn, want[i].WaterIn) {
			t.Errorf("day %d = %+v, want %+v", i, got[i], want[i])
		}
	}

	// Yellowhead Lake is the archive's second column and the daily file's first.
	got, err = c.WaterHistory("1A01P")
	if err != nil {
		t.Fatal(err)
	}
	if w, ok := waterOn(got, "2025-12-28"); !ok || !near(w, inches(185)) {
		t.Errorf("Yellowhead Dec 28, 2025 = %v (present %v), want 185 mm", w, ok)
	}
	if w, ok := waterOn(got, "2026-12-28"); !ok || !near(w, inches(199)) {
		t.Errorf("Yellowhead Dec 28, 2026 = %v (present %v), want 199 mm", w, ok)
	}
	if _, ok := waterOn(got, "2026-12-29"); ok {
		t.Error("the empty newest row came back as a value")
	}
}

func TestWaterHistory_DropsNegativeOverRangeAndNonNumberValues(t *testing.T) {
	now := sampleNow
	c := testClient(newSource(t), &now)
	got, err := c.WaterHistory("2A98P")
	if err != nil {
		t.Fatal(err)
	}
	// -3 and 9,000 mm are missing; only the 10 mm stays.
	if len(got) != 1 || got[0].Date != "2025-12-27" || !near(got[0].WaterIn, inches(10)) {
		t.Errorf("got %+v, want only December 27's 10 mm", got)
	}
	if got, _ := c.WaterHistory("9Z99P"); len(got) != 0 {
		t.Errorf("unknown station = %+v, want none", got)
	}
}

func TestWaterHistory_FetchesTheDailyFileHourlyAndTheArchiveDaily(t *testing.T) {
	now := sampleNow
	src := newSource(t)
	c := testClient(src, &now)
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.WaterHistory("2A06P"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if src.count(archivePath) != 1 || src.count(dailyPath) != 1 {
		t.Fatalf("10 callers at once: archive %d, daily %d requests, want 1 each", src.count(archivePath), src.count(dailyPath))
	}
	now = sampleNow.Add(DailyWaterTTL + time.Minute)
	if _, err := c.WaterHistory("2A06P"); err != nil {
		t.Fatal(err)
	}
	if src.count(archivePath) != 1 || src.count(dailyPath) != 2 {
		t.Errorf("after an hour: archive %d, daily %d, want 1 and 2", src.count(archivePath), src.count(dailyPath))
	}
	now = sampleNow.Add(ArchiveTTL + time.Minute)
	if _, err := c.WaterHistory("2A06P"); err != nil {
		t.Fatal(err)
	}
	if src.count(archivePath) != 2 {
		t.Errorf("after a day: archive %d requests, want 2", src.count(archivePath))
	}
}

func TestWaterHistory_ServesTheLastGoodArchiveWhenARefreshFails(t *testing.T) {
	now := sampleNow
	src := newSource(t)
	c := testClient(src, &now)
	if _, err := c.WaterHistory("2A06P"); err != nil {
		t.Fatal(err)
	}
	src.mu.Lock()
	src.fail[archivePath] = http.StatusServiceUnavailable
	src.mu.Unlock()
	now = sampleNow.Add(ArchiveTTL + time.Minute)
	got, err := c.WaterHistory("2A06P")
	if err != nil {
		t.Fatalf("err = %v, want the last good archive", err)
	}
	if _, ok := waterOn(got, "2025-12-27"); !ok {
		t.Errorf("got %+v, want the archive's days", got)
	}
	// The failure backs off: no new request within the minute.
	before := src.count(archivePath)
	if _, err := c.WaterHistory("2A06P"); err != nil {
		t.Fatal(err)
	}
	if src.count(archivePath) != before {
		t.Errorf("asked the archive again at once after a failure")
	}
}

func TestWaterHistory_FailsWithNoArchiveOrNoDailyFile(t *testing.T) {
	for _, path := range []string{archivePath, dailyPath} {
		now := sampleNow
		src := newSource(t)
		src.fail[path] = http.StatusInternalServerError
		if _, err := testClient(src, &now).WaterHistory("2A06P"); err == nil {
			t.Errorf("%s down: want an error", path)
		}
	}
}

func TestFetchWaterFile_RefusesAFileOverItsCap(t *testing.T) {
	now := sampleNow
	c := testClient(newSource(t), &now)
	small := seasonWater
	small.maxBytes = 50
	_, err := c.fetchWaterFile(small, now)
	if err == nil || !strings.Contains(err.Error(), "more than 50 bytes") {
		t.Errorf("err = %v, want the byte cap", err)
	}
	if MaxDailyWaterBytes != 1<<20 || MaxArchiveBytes != 20<<20 {
		t.Errorf("caps = %d and %d, want 1 MB and 20 MB", MaxDailyWaterBytes, MaxArchiveBytes)
	}
}

func TestParseWaterFile_RefusesABadHeaderAndTooManyRows(t *testing.T) {
	ten, two := dailyFile{values: SnowWater, maxRows: 10}, dailyFile{values: SnowWater, maxRows: 2}
	if _, err := parseWaterFile(strings.NewReader("TIME,1A01P X\n"), ten, sampleNow); err == nil {
		t.Error("want an error for a first column that is not DATE(UTC)")
	}
	body := "DATE(UTC),1A01P X\n2026-12-01 00:00,1\n2026-12-02 00:00,2\n2026-12-03 00:00,3\n"
	if _, err := parseWaterFile(strings.NewReader(body), two, sampleNow); err == nil {
		t.Error("want an error for more rows than the cap")
	}
	// Days out of order still land on their dates.
	f, err := parseWaterFile(strings.NewReader("DATE(UTC),1A01P X\n2026-12-03 00:00,3\n2026-12-01 00:00,1\n"), ten, sampleNow)
	if err != nil {
		t.Fatal(err)
	}
	s := f.stations["1A01P"]
	if len(s.mm) != 3 || s.mm[0] != 1 || !math.IsNaN(float64(s.mm[1])) || s.mm[2] != 3 {
		t.Errorf("series = %v from day %d", s.mm, s.first)
	}
}

// seasonFile is a current-season file: one row an hour from October 1, 00:00 UTC, through hours rows, with
// value's cell for station 2A06P. The header has a second, always empty station.
func seasonFile(hours int, value func(at time.Time) string) []byte {
	var b strings.Builder
	b.WriteString("DATE(UTC),2A06P Mount Revelstoke,2B99P Stale Ridge\n")
	for h := range hours {
		at := time.Date(2026, 10, 1, h, 0, 0, 0, time.UTC)
		b.WriteString(at.Format(timeLayout) + "," + value(at) + ",\n")
	}
	return []byte(b.String())
}

func parsed(t *testing.T, body []byte, f File, at time.Time) *table {
	t.Helper()
	tbl, err := parseReadings(body, f, at)
	if err != nil {
		t.Fatal(err)
	}
	return tbl
}

func TestParseReadings_LocalDaysHoldTheLastLowestAndHighestReading(t *testing.T) {
	// Each cell is its hour at UTC-8, in degrees C, with 2 hours empty on October 2.
	tbl := parsed(t, seasonFile(96, func(at time.Time) string {
		local := at.In(snowpack.BCDayZone())
		if local.Day() == 2 && local.Hour() >= 22 {
			return ""
		}
		return strconv.Itoa(local.Hour() - 10)
	}), AirTemp, sampleNow)
	if tbl.firstFullDay != "2026-10-01" {
		t.Errorf("first full day = %q, want 2026-10-01: the file starts at 16:00 on September 30", tbl.firstFullDay)
	}
	days := tbl.localDays["2A06P"]
	// -10 to 13 C is 14 to 55.4 F.
	if d := days["2026-10-01"]; d.count != 24 || d.low != 14 || d.high != 55.4 || d.last != 55.4 {
		t.Errorf("October 1 = %+v, want 24 readings from 14 to 55.4 F", d)
	}
	if d := days["2026-10-02"]; d.count != 22 || d.high != 51.8 || d.last != 51.8 {
		t.Errorf("October 2 = %+v, want 22 readings up to 51.8 F", d)
	}
}

func TestParseReadings_PrecipitationKeepsNoLocalDays(t *testing.T) {
	body := seasonFile(48, func(time.Time) string { return "10" })
	for f, want := range map[File]int{SnowDepth: 1, SnowWater: 1, AirTemp: 1, Precipitation: 0} {
		tbl := parsed(t, body, f, sampleNow)
		if len(tbl.localDays) != want || len(tbl.daily["2A06P"]) == 0 {
			t.Errorf("%s: local days of %d stations, want %d; %d UTC days", f, len(tbl.localDays), want, len(tbl.daily["2A06P"]))
		}
	}
}

func TestFirstFullDay(t *testing.T) {
	for at, want := range map[string]string{
		"2026-10-01 00:00": "2026-10-01", "2026-10-01 08:00": "2026-10-01", "2026-10-01 09:00": "2026-10-02",
	} {
		when, _ := time.Parse(timeLayout, at)
		if got := firstFullDay(when); got != want {
			t.Errorf("%s UTC: %s, want %s", at, got, want)
		}
	}
}

// seasonSource serves this season's three files for 2A06P, through 08:00 UTC on October 4, midnight in British
// Columbia: 100 cm falling 1 cm a day, 200 mm rising 10 mm a day, and temperatures from 0 to -23 C each day,
// with only 17 readings on October 2. The temperature file has no 2B99P column.
func seasonSource(t *testing.T) *source {
	t.Helper()
	const hours = 3*24 + 8
	local := func(at time.Time) time.Time { return at.In(snowpack.BCDayZone()) }
	files := map[string][]byte{
		"/data/SD.csv": seasonFile(hours, func(at time.Time) string { return strconv.Itoa(100 - local(at).Day()%30) }),
		"/data/SW.csv": seasonFile(hours, func(at time.Time) string { return strconv.Itoa(200 + 10*(local(at).Day()%30)) }),
		"/data/TA.csv": []byte(strings.ReplaceAll(string(seasonFile(hours, func(at time.Time) string {
			if local(at).Day() == 2 && local(at).Hour() >= 17 {
				return ""
			}
			return strconv.Itoa(-local(at).Hour())
		})), ",2B99P Stale Ridge", "")),
	}
	s := &source{calls: map[string]int{}, fail: map[string]int{}}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.calls[r.URL.Path]++
		status := s.fail[r.URL.Path]
		s.mu.Unlock()
		body, ok := files[r.URL.Path]
		switch {
		case status != 0:
			w.WriteHeader(status)
		case !ok:
			w.WriteHeader(http.StatusNotFound)
		default:
			_, _ = w.Write(body)
		}
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func TestDailySeason_GivesEachLocalDaysDepthWaterAndTemperatures(t *testing.T) {
	now := time.Date(2026, 10, 4, 8, 30, 0, 0, time.UTC)
	src := seasonSource(t)
	c := testClient(src, &now)
	got, err := c.DailySeason("2A06P")
	if err != nil {
		t.Fatal(err)
	}
	if got.DepthFrom != "2026-10-01" || got.WaterFrom != "2026-10-01" || got.TempFrom != "2026-10-01" {
		t.Errorf("held from %s, %s, %s; want 2026-10-01", got.DepthFrom, got.WaterFrom, got.TempFrom)
	}
	// 99 cm is 39.0 in, 210 mm is 8.3 in, 0 C is 32 F and -23 C is -9.4 F.
	d := got.Days["2026-10-01"]
	if d.DepthIn == nil || *d.DepthIn != 39 || d.WaterIn == nil || *d.WaterIn != 8.3 ||
		d.HighF == nil || *d.HighF != 32 || d.LowF == nil || *d.LowF != -9.4 {
		t.Errorf("October 1 = %+v", d)
	}
	// 17 of 24 readings are too few for a low and high; the depth still counts.
	if d := got.Days["2026-10-02"]; d.LowF != nil || d.HighF != nil || d.DepthIn == nil {
		t.Errorf("October 2 = %+v, want a depth and no temperatures", d)
	}
	// Three files serve every station, and a second station costs no call.
	other, err := c.DailySeason("2B99P")
	if err != nil {
		t.Fatal(err)
	}
	if other.DepthFrom != "2026-10-01" || other.TempFrom != "" || len(other.Days) != 0 {
		t.Errorf("Stale Ridge = %+v, want no days, and no temperatures held", other)
	}
	for _, f := range []string{"SD", "SW", "TA"} {
		if n := src.count("/data/" + f + ".csv"); n != 1 {
			t.Errorf("%s.csv: %d requests, want 1", f, n)
		}
	}
}

// testdata/nodepth holds the start of the province's depth file, cut, which has no column for 2A06P (see its
// README).
func TestDailySeason_AStationWithNoDepthColumnHasWaterAndTemperaturesOnly(t *testing.T) {
	now := time.Date(2026, 10, 1, 2, 0, 0, 0, time.UTC)
	src := newSource(t)
	src.dir = "testdata/nodepth/"
	c := testClient(src, &now)
	got, err := c.DailySeason("2A06P")
	if err != nil {
		t.Fatal(err)
	}
	if got.DepthFrom != "" || got.WaterFrom != "2026-10-01" || got.TempFrom != "2026-10-01" {
		t.Errorf("held from %q, %q, %q; want no depth, then 2026-10-01 twice", got.DepthFrom, got.WaterFrom, got.TempFrom)
	}
	// Both rows are on September 30 in British Columbia. 12 mm is 0.5 in.
	if d := got.Days["2026-09-30"]; d.DepthIn != nil || d.WaterIn == nil || *d.WaterIn != 0.5 {
		t.Errorf("September 30 = %+v, want 0.5 in of water and no depth", d)
	}
	// A station with a column in the same file has its depth, and a measured 0 stays 0.
	other, err := c.DailySeason("1A01P")
	if err != nil {
		t.Fatal(err)
	}
	if d := other.Days["2026-09-30"]; other.DepthFrom != "2026-10-01" || d.DepthIn == nil || *d.DepthIn != 0 {
		t.Errorf("Yellowhead Lake = %+v, want a depth of 0 from 2026-10-01", other)
	}
}

func TestDailySeason_FailsWhenAFileFails(t *testing.T) {
	now := time.Date(2026, 10, 4, 8, 30, 0, 0, time.UTC)
	src := seasonSource(t)
	src.fail["/data/TA.csv"] = http.StatusServiceUnavailable
	if _, err := testClient(src, &now).DailySeason("2A06P"); err == nil {
		t.Error("want an error when the temperature file fails")
	}
}

// MEDI-934: a day's depth is its last reading, and is missing, not an earlier one, when that is less than the
// water in the snow.
func TestDailySeason_ADepthLessThanItsWaterIsLeftOut(t *testing.T) {
	const header = "DATE(UTC),3A25P Squamish River Upper\n"
	src := writeFiles(t,
		header+
			"2026-12-29 23:00,203\n"+
			"2026-12-31 04:00,9\n"+
			"2026-12-31 18:00,200\n"+
			"2026-12-31 23:00,9\n",
		header+
			"2026-12-29 23:00,582\n"+
			"2026-12-31 04:00,590\n"+
			"2026-12-31 18:00,600\n"+
			"2026-12-31 22:00,601\n",
		header)
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	got, err := testClient(src, &now).DailySeason("3A25P")
	if err != nil {
		t.Fatal(err)
	}
	if d := got.Days["2026-12-29"]; d.DepthIn == nil || *d.DepthIn != 79.9 || d.WaterIn == nil || *d.WaterIn != 22.9 {
		t.Errorf("December 29 = %v in of depth, %v of water; want 79.9 and 22.9", deref(d.DepthIn), deref(d.WaterIn))
	}
	// 04:00 UTC on the 31st is 20:00 on the 30th in British Columbia.
	for date, water := range map[string]float64{"2026-12-30": 23.2, "2026-12-31": 23.7} {
		if d := got.Days[date]; d.DepthIn != nil || d.WaterIn == nil || *d.WaterIn != water {
			t.Errorf("%s = %v in of depth, %v of water; want no depth and %v", date, deref(d.DepthIn), deref(d.WaterIn), water)
		}
	}
}
