package bcsnow

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"medi/internal/benchmark"
	"medi/internal/providers/httpclient"
)

// testdata/rogerspass holds real rows copied from the live files on 2026-12-31, cut to three stations and a
// few times (MEDI-366).
const rogersPassDir = "testdata/rogerspass/"

var rogersPassNow = time.Date(2026, 12, 31, 0, 24, 0, 0, time.UTC)

const (
	currentWaterPath  = "/data/SW.csv"
	currentPrecipPath = "/data/PC.csv"
	precipArchivePath = "/data/" + precipArchiveFile
)

func rogersPassSource(t *testing.T) *source {
	t.Helper()
	s := newSource(t)
	s.dir = rogersPassDir
	return s
}

// changedSource serves the captured files with change applied to the one called name.
func changedSource(t *testing.T, name string, change func(string) string) *source {
	t.Helper()
	s := newSource(t)
	s.dir = t.TempDir() + "/"
	for _, f := range []string{"SW.csv", "PC.csv", waterArchiveFile, precipArchiveFile} {
		body, err := os.ReadFile(rogersPassDir + f)
		if err != nil {
			t.Fatal(err)
		}
		text := string(body)
		if f == name {
			text = change(text)
			if text == string(body) {
				t.Fatalf("the change did nothing to %s", name)
			}
		}
		if err := os.WriteFile(s.dir+f, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// replace is a change that swaps old for new, once.
func replace(old, new string) func(string) string {
	return func(s string) string { return strings.Replace(s, old, new, 1) }
}

// lines writes days as "date water precip", with - for nil, to compare them at once.
func lines(days []benchmark.DailyWater) string {
	show := func(v *float64) string {
		if v == nil {
			return "-"
		}
		return fmt.Sprintf("%.1f", *v)
	}
	var b strings.Builder
	for _, d := range days {
		fmt.Fprintf(&b, "%s %s %s\n", d.Date, show(d.WaterIn), show(d.PrecipIn))
	}
	return strings.TrimSpace(b.String())
}

func wantDays(t *testing.T, c *Client, from, to, want string) {
	t.Helper()
	got, err := c.WaterBetween(benchmark.RogersPassStationID, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if g := lines(got); g != want {
		t.Errorf("%s to %s =\n%s\nwant\n%s", from, to, g, want)
	}
}

func TestWaterBetween_GivenThisSeason_ThenTheLastReadingOfEachDayAndNoArchive(t *testing.T) {
	now := rogersPassNow
	src := rogersPassSource(t)
	// 178, 180 and 200 mm of snow water; 658 (657 at 12:00), 661 and 675 mm in the gauge.
	wantDays(t, testClient(src, &now), "2026-12-20", "2026-12-26", `2026-12-20 7.0 25.9
2026-12-21 7.1 26.0
2026-12-22 - -
2026-12-23 - -
2026-12-24 - -
2026-12-25 7.9 26.6
2026-12-26 - -`)
	if a, p := src.count(archivePath), src.count(precipArchivePath); a != 0 || p != 0 {
		t.Errorf("archives asked %d and %d times for this season, want 0", a, p)
	}
}

func TestWaterBetween_GivenAPastSeason_ThenTheArchives(t *testing.T) {
	now := rogersPassNow
	c := testClient(rogersPassSource(t), &now)
	// January 10's snow water row at 00:00 is empty; 430 and 432 mm at 16:00. The gauge's last hour wins.
	wantDays(t, c, "2026-01-09", "2026-01-12", `2026-01-09 - -
2026-01-10 16.9 37.2
2026-01-11 17.0 37.3
2026-01-12 - -`)
	// The gauge was emptied on February 5, from 1,025 to 279 mm: the day has its last reading.
	wantDays(t, c, "2026-02-05", "2026-02-05", "2026-02-05 - 11.0")
	// A real 0 is a value; September 24's blank snow water is not.
	wantDays(t, c, "2026-09-23", "2026-09-25", `2026-09-23 0.0 13.1
2026-09-24 - 13.1
2026-09-25 0.0 13.5`)
	// October 15, 2025 has snow water and a blank gauge.
	wantDays(t, c, "2025-10-15", "2025-10-15", "2025-10-15 0.1 -")
}

func TestWaterBetween_AcrossOctober1_ThenEachDayOnceAndTheGaugeDoesNotRestart(t *testing.T) {
	now := rogersPassNow
	c := testClient(rogersPassSource(t), &now)
	wantDays(t, c, "2026-09-29", "2026-10-03", `2026-09-29 - -
2026-09-30 0.1 15.5
2026-10-01 0.1 15.5
2026-10-02 0.1 15.9
2026-10-03 - -`)
}

// The archive can also hold days of this season. The season files own them, whatever range is asked, so a day
// never changes with the range.
func TestWaterBetween_GivenADayInBothFiles_ThenTheSeasonFile(t *testing.T) {
	now := rogersPassNow
	src := changedSource(t, waterArchiveFile, func(s string) string {
		return s + "2026-10-01 16:00,9,9,999\n2026-10-03 16:00,9,9,999\n"
	})
	wantDays(t, testClient(src, &now), "2026-09-30", "2026-10-03", `2026-09-30 0.1 15.5
2026-10-01 0.1 15.5
2026-10-02 0.1 15.9
2026-10-03 - -`)
}

// Just after the files start again on October 1 the season file may have no row yet.
func TestWaterBetween_GivenASeasonFileWithNoRow_ThenTheArchives(t *testing.T) {
	now := rogersPassNow
	src := changedSource(t, "SW.csv", func(s string) string { return s[:strings.Index(s, "\n")+1] })
	wantDays(t, testClient(src, &now), "2026-09-30", "2026-10-01", `2026-09-30 0.1 15.5
2026-10-01 - 15.5`)
}

func TestWaterBetween_GivenACellThatIsNotAUsableNumber_ThenMissing(t *testing.T) {
	const day, archiveDay = "2026-12-21", "2026-01-11"
	for _, cell := range []string{"", " ", "n/a", "NaN", "Inf", "-1", "999999"} {
		for _, f := range []struct {
			file, old, new, day, want string
		}{
			{"SW.csv", "23:00,186,323,180", "23:00,186,323," + cell, day, day + " - 26.0"},
			{"PC.csv", "23:00,442,625,661", "23:00,442,625," + cell, day, day + " 7.1 -"},
			{waterArchiveFile, "419,795,432", "419,795," + cell, archiveDay, archiveDay + " - 37.3"},
			// The day's 22:00 reading is still there, so it is the day's last one.
			{precipArchiveFile, "23:00,520,437,948", "23:00,520,437," + cell, archiveDay, archiveDay + " 17.0 37.3"},
		} {
			t.Run(f.file+" "+cell, func(t *testing.T) {
				now := rogersPassNow
				wantDays(t, testClient(changedSource(t, f.file, replace(f.old, f.new)), &now), f.day, f.day, f.want)
			})
		}
	}
}

// A row cut short has no cell for the station: missing, not 0.
func TestWaterBetween_GivenAShortRow_ThenMissing(t *testing.T) {
	now := rogersPassNow
	src := changedSource(t, "SW.csv", replace("23:00,186,323,180", "23:00,186"))
	wantDays(t, testClient(src, &now), "2026-12-21", "2026-12-21", "2026-12-21 - 26.0")
}

func TestWaterBetween_GivenNoColumnForTheStation_ThenAnErrorThatNamesIt(t *testing.T) {
	for _, name := range []string{"SW.csv", "PC.csv", waterArchiveFile, precipArchiveFile} {
		now := rogersPassNow
		c := testClient(changedSource(t, name, replace("2A34P ", "2A35P ")), &now)
		got, err := c.WaterBetween("2A34P", "2026-09-30", "2026-10-02")
		if err == nil || !strings.Contains(err.Error(), "2A34P") || !strings.Contains(err.Error(), name) {
			t.Errorf("no column in %s: got %v, err %v; want an error with the station and file", name, got, err)
		}
	}
	// A season file without the station is no reason to fail a range it has no day of.
	now := rogersPassNow
	c := testClient(changedSource(t, "SW.csv", replace("2A34P ", "2A35P ")), &now)
	wantDays(t, c, "2026-01-10", "2026-01-10", "2026-01-10 16.9 37.2")
}

// A column with no value at all is a station that sent nothing, not one the file does not know.
func TestWaterBetween_GivenAnEmptyColumn_ThenMissingDaysAndNoError(t *testing.T) {
	now := rogersPassNow
	src := changedSource(t, "SW.csv", func(string) string {
		return "DATE(UTC),2A34P Glacier NP Rogers Pass Lower\n2026-10-01 00:00,\n2026-12-21 23:00,\n"
	})
	wantDays(t, testClient(src, &now), "2026-12-21", "2026-12-21", "2026-12-21 - 26.0")
}

func TestWaterBetween_GivenABadRange_ThenAnErrorAndNoCall(t *testing.T) {
	now := rogersPassNow
	src := rogersPassSource(t)
	c := testClient(src, &now)
	for _, r := range [][2]string{
		{"", "2026-12-21"}, {"2026-12-21", "21 Dec"}, {"2026-12-22", "2026-12-21"}, {"2010-01-01", "2026-12-21"},
	} {
		if _, err := c.WaterBetween("2A34P", r[0], r[1]); err == nil {
			t.Errorf("%q to %q: want an error", r[0], r[1])
		}
	}
	if n := src.count(currentWaterPath); n != 0 {
		t.Errorf("SW.csv asked %d times, want 0", n)
	}
}

func TestWaterBetween_GivenAFileAnswersAnError_ThenAnError(t *testing.T) {
	for _, path := range []string{currentWaterPath, currentPrecipPath, archivePath, precipArchivePath} {
		now := rogersPassNow
		src := rogersPassSource(t)
		src.fail[path] = http.StatusServiceUnavailable
		_, err := testClient(src, &now).WaterBetween("2A34P", "2026-09-30", "2026-10-01")
		if err == nil || !strings.Contains(err.Error(), "503") {
			t.Errorf("%s down: err = %v, want the status", path, err)
		}
	}
}

// An archive read before is served, however old, when its refresh fails: the answer has no error.
func TestWaterBetween_GivenAnArchiveRefreshFails_ThenTheOldCopyIsServed(t *testing.T) {
	now := rogersPassNow
	src := rogersPassSource(t)
	c := testClient(src, &now)
	const want = "2026-01-10 16.9 37.2"
	wantDays(t, c, "2026-01-10", "2026-01-10", want)
	src.mu.Lock()
	src.fail[archivePath] = http.StatusServiceUnavailable
	src.fail[precipArchivePath] = http.StatusServiceUnavailable
	src.mu.Unlock()
	now = now.Add(30 * 24 * time.Hour)
	wantDays(t, c, "2026-01-10", "2026-01-10", want)
	if a, p := src.count(archivePath), src.count(precipArchivePath); a != 2 || p != 2 {
		t.Errorf("archives asked %d and %d times, want 2 each: the refresh was tried", a, p)
	}
}

func TestWaterBetween_AsksForEachFileOnce(t *testing.T) {
	now := rogersPassNow
	src := rogersPassSource(t)
	c := testClient(src, &now)
	for range 3 {
		if _, err := c.WaterBetween("2A34P", "2026-09-30", "2026-10-01"); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{currentWaterPath, currentPrecipPath, archivePath, precipArchivePath} {
		if n := src.count(path); n != 1 {
			t.Errorf("%s asked %d times, want 1", path, n)
		}
	}
}

func TestPrecipArchive_HasItsOwnCapsAndTimeout(t *testing.T) {
	if d := precipArchive; d.maxBytes != 256<<20 || d.maxRows != 600000 || d.timeout != 3*time.Minute {
		t.Errorf("precipitation archive = %+v, want 256 MB, 600,000 rows and 3 minutes", d)
	}
	if seasonWater.timeout != Timeout || waterArchive.timeout != Timeout {
		t.Errorf("snow water files' timeouts = %v and %v, want %v", seasonWater.timeout, waterArchive.timeout, Timeout)
	}
	now := rogersPassNow
	c := testClient(rogersPassSource(t), &now)
	small := precipArchive
	small.maxBytes = 50
	if _, err := c.fetchWaterFile(small, now); err == nil || !strings.Contains(err.Error(), "more than 50 bytes") {
		t.Errorf("err = %v, want the byte cap", err)
	}
}

// The timeout is the file's own, not the client's, and covers a body that stops part way.
func TestFetchWaterFile_GivenABodyThatStalls_ThenTheFilesTimeoutEndsIt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("DATE(UTC),2A34P Glacier NP Rogers Pass Lower\n2026-01-10 23:00,946\n"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	now := rogersPassNow
	c := newClient(httpclient.New("medi-test"), srv.URL+"/", srv.URL, slog.New(slog.DiscardHandler), func() time.Time { return now })
	quick := precipArchive
	quick.timeout = 50 * time.Millisecond
	start := time.Now()
	if _, err := c.fetchWaterFile(quick, now); err == nil {
		t.Fatal("want an error for a body that never ends")
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("took %v, want the request abandoned", took)
	}
}

func TestWaterBetween_GivenARedirectOffHTTPS_ThenAnError(t *testing.T) {
	src := rogersPassSource(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, src.srv.URL+r.URL.Path, http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	hc := httpclient.New("medi-test")
	hc.CheckRedirect = httpsOnly // as NewClient sets it
	now := rogersPassNow
	c := newClient(hc, srv.URL+"/data/", srv.URL, slog.New(slog.DiscardHandler), func() time.Time { return now })
	_, err := c.WaterBetween("2A34P", "2026-12-20", "2026-12-21")
	if err == nil || !strings.Contains(err.Error(), "off HTTPS") {
		t.Errorf("err = %v, want the redirect refused", err)
	}
	if n := src.count(currentWaterPath); n != 0 {
		t.Errorf("the redirect was followed %d times", n)
	}
}
