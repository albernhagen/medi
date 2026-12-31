package bcsnow

import (
	"math"
	"net/http"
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
