package bcsnow

import (
	"errors"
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

// The samples in testdata/rogerspass are written by hand, not captured: the build sandbox can't reach the
// source. The header, times and units follow the live files as the other samples do; every value is made up.
// PC_Archive.csv's name and shape are not checked against the live source yet (R-MEDI-366).
const rogers = benchmark.RogersPassStationID

var betweenFiles = []string{"SW.csv", "PC.csv", waterArchiveFile, precipArchiveFile}

func rogersSource(t *testing.T) *source {
	t.Helper()
	s := newSource(t)
	s.dir = "testdata/rogerspass/"
	return s
}

func checkDays(t *testing.T, got, want []benchmark.WaterDay) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d days, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		g := got[i]
		if g.Date != w.Date || deref(g.WaterIn) != deref(w.WaterIn) || deref(g.PrecipIn) != deref(w.PrecipIn) {
			t.Errorf("day %d = %s %v %v, want %s %v %v", i, g.Date, deref(g.WaterIn), deref(g.PrecipIn),
				w.Date, deref(w.WaterIn), deref(w.PrecipIn))
		}
	}
}

func in(v float64) *float64 { return &v }

func TestWaterBetween_GivenARange_ThenOneEntryADayWithMissingValuesNil(t *testing.T) {
	cases := []struct {
		name, from, to string
		want           []benchmark.WaterDay
	}{
		{"this season", "2026-12-20", "2026-12-26", []benchmark.WaterDay{
			{Date: "2026-12-20", WaterIn: in(12.0), PrecipIn: in(16.0)}, // 305 and 406 mm, the day's last reading
			{Date: "2026-12-21", PrecipIn: in(16.3)},                    // blank pillow
			{Date: "2026-12-22", PrecipIn: in(16.5)},                    // "n/a" pillow
			{Date: "2026-12-23"},                                        // no row
			{Date: "2026-12-24", WaterIn: in(13.0)},                     // blank gauge
			{Date: "2026-12-25", WaterIn: in(13.1), PrecipIn: in(17.6)},
			{Date: "2026-12-26"}, // after the newest row
		}},
		{"archive", "2026-01-10", "2026-01-14", []benchmark.WaterDay{
			{Date: "2026-01-10", WaterIn: in(23.6), PrecipIn: in(31.6)}, // 600 and 803 mm
			{Date: "2026-01-11", WaterIn: in(24.0), PrecipIn: in(32.1)}, // 815 mm at 22:00; 23:00 is blank
			{Date: "2026-01-12", PrecipIn: in(32.7)},
			{Date: "2026-01-13"},
			{Date: "2026-01-14", WaterIn: in(25.2)}, // "bad" gauge
		}},
		// The archive also has October 1, with 999 mm: this season's files have that day, so theirs is used.
		{"across the boundary", "2026-09-29", "2026-10-02", []benchmark.WaterDay{
			{Date: "2026-09-29", WaterIn: in(0), PrecipIn: in(58.7)},
			{Date: "2026-09-30", WaterIn: in(0), PrecipIn: in(58.9)},
			{Date: "2026-10-01", WaterIn: in(0.1), PrecipIn: in(0.2)},
			{Date: "2026-10-02", WaterIn: in(0.2), PrecipIn: in(0.4)},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			now := sampleNow
			got, err := testClient(rogersSource(t), &now).WaterBetween(rogers, tc.from, tc.to)
			if err != nil {
				t.Fatal(err)
			}
			checkDays(t, got, tc.want)
		})
	}
}

func TestWaterBetween_ReadsTheArchivesOnlyForEarlierDaysAndOnceADay(t *testing.T) {
	now := sampleNow
	src := rogersSource(t)
	c := testClient(src, &now)
	if _, err := c.WaterBetween(rogers, "2026-10-01", "2026-12-29"); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{waterArchiveFile, precipArchiveFile} {
		if n := src.count("/data/" + f); n != 0 {
			t.Errorf("%s asked %d times for this season's days, want 0", f, n)
		}
	}
	for range 2 {
		if _, err := c.WaterBetween(rogers, "2026-09-30", "2026-10-01"); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range betweenFiles {
		if n := src.count("/data/" + f); n != 1 {
			t.Errorf("%s asked %d times, want 1", f, n)
		}
	}
}

func TestWaterBetween_GivenNoColumnForTheStation_ThenAnErrorNamingIt(t *testing.T) {
	for _, missing := range betweenFiles {
		t.Run(missing, func(t *testing.T) {
			src := rogersSource(t)
			dir := t.TempDir() + "/"
			for _, f := range betweenFiles {
				body, err := os.ReadFile(src.dir + f)
				if err != nil {
					t.Fatal(err)
				}
				if f == missing {
					body = []byte(strings.ReplaceAll(string(body), rogers+" ", "9Z99P "))
				}
				if err := os.WriteFile(dir+f, body, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			src.dir = dir
			now := sampleNow
			got, err := testClient(src, &now).WaterBetween(rogers, "2026-09-29", "2026-10-02")
			if !errors.Is(err, ErrNoStation) || !strings.Contains(err.Error(), rogers) || !strings.Contains(err.Error(), missing) {
				t.Errorf("got %v, %v; want an error naming %s and %s", got, err, rogers, missing)
			}
		})
	}
}

// A station with a column and no value at all is a station with missing days, not an unknown one.
func TestWaterBetween_GivenAnEmptyColumn_ThenMissingDaysAndNoError(t *testing.T) {
	src := rogersSource(t)
	src.dir = t.TempDir() + "/"
	for _, f := range betweenFiles {
		day := "2026-12-28"
		if strings.Contains(f, "Archive") {
			day = "2026-01-10"
		}
		if err := os.WriteFile(src.dir+f, []byte("DATE(UTC),"+rogers+" Glacier NP Rogers Pass Lower\n"+day+" 23:00,\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	now := sampleNow
	got, err := testClient(src, &now).WaterBetween(rogers, "2026-12-27", "2026-12-28")
	if err != nil {
		t.Fatal(err)
	}
	checkDays(t, got, []benchmark.WaterDay{{Date: "2026-12-27"}, {Date: "2026-12-28"}})
}

func TestWaterBetween_GivenAFileAnswersAnErrorStatus_ThenAnError(t *testing.T) {
	for _, f := range betweenFiles {
		src := rogersSource(t)
		src.fail["/data/"+f] = http.StatusServiceUnavailable
		now := sampleNow
		_, err := testClient(src, &now).WaterBetween(rogers, "2026-09-29", "2026-10-02")
		if err == nil || !strings.Contains(err.Error(), "status 503") {
			t.Errorf("%s down: err = %v, want the status", f, err)
		}
	}
}

func TestWaterBetween_GivenABodyOverTheCap_ThenAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", MaxCSVBytes+1)))
	}))
	defer srv.Close()
	now := sampleNow
	c := newClient(httpclient.New("medi-test"), srv.URL+"/", srv.URL, slog.New(slog.DiscardHandler), func() time.Time { return now })
	if _, err := c.WaterBetween(rogers, "2026-12-20", "2026-12-21"); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Errorf("err = %v, want the cap", err)
	}
	small := precipArchive
	small.maxBytes = 50
	if _, err := testClient(rogersSource(t), &now).loadArchive(small); err == nil || !strings.Contains(err.Error(), "more than 50 bytes") {
		t.Errorf("archive: err = %v, want the cap", err)
	}
}

func TestWaterBetween_GivenARedirectOffHTTPS_ThenAnError(t *testing.T) {
	plain := rogersSource(t)
	srv := httptest.NewTLSServer(http.RedirectHandler(plain.srv.URL+"/data/SW.csv", http.StatusFound))
	defer srv.Close()
	hc := srv.Client()
	hc.CheckRedirect = httpsOnly
	now := sampleNow
	c := newClient(hc, srv.URL+"/", srv.URL, slog.New(slog.DiscardHandler), func() time.Time { return now })
	if _, err := c.WaterBetween(rogers, "2026-12-20", "2026-12-21"); err == nil || !strings.Contains(err.Error(), "off HTTPS") {
		t.Errorf("err = %v, want the redirect refused", err)
	}
	if _, err := c.loadArchive(precipArchive); err == nil || !strings.Contains(err.Error(), "off HTTPS") {
		t.Errorf("archive: err = %v, want the redirect refused", err)
	}
	if n := plain.count("/data/SW.csv"); n != 0 {
		t.Errorf("the plain HTTP address was asked %d times, want 0", n)
	}
}

func TestWaterBetween_GivenNoAnswerInTime_ThenAnError(t *testing.T) {
	for _, stalled := range []string{"SW.csv", precipArchiveFile} {
		t.Run(stalled, func(t *testing.T) {
			src := rogersSource(t)
			release := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/"+stalled) {
					select {
					case <-release:
					case <-r.Context().Done():
					}
					return
				}
				src.srv.Config.Handler.ServeHTTP(w, r)
			}))
			t.Cleanup(srv.Close)
			t.Cleanup(func() { close(release) })
			now := sampleNow
			c := newClient(httpclient.New("medi-test"), srv.URL+"/data/", srv.URL+"/stations",
				slog.New(slog.DiscardHandler), func() time.Time { return now })
			if c.slowClient.Timeout != PrecipArchiveTimeout {
				t.Errorf("the precipitation archive's timeout = %v, want %v", c.slowClient.Timeout, PrecipArchiveTimeout)
			}
			c.httpClient.Timeout, c.slowClient.Timeout = 500*time.Millisecond, 500*time.Millisecond
			if _, err := c.WaterBetween(rogers, "2026-09-29", "2026-10-02"); err == nil || !strings.Contains(err.Error(), "Client.Timeout") {
				t.Errorf("err = %v, want the timeout", err)
			}
		})
	}
}

func TestWaterBetween_GivenABadRange_ThenAnErrorAndNoCall(t *testing.T) {
	now := sampleNow
	src := rogersSource(t)
	c := testClient(src, &now)
	for _, r := range [][2]string{
		{"2026-12-21", "2026-12-20"}, {"1950-01-01", "2026-12-20"}, {"2026-12-20", "2026-12-30"},
		{"12/20/2026", "2026-12-21"}, {"2026-12-20", ""},
	} {
		if _, err := c.WaterBetween(rogers, r[0], r[1]); err == nil {
			t.Errorf("%s to %s: want an error", r[0], r[1])
		}
	}
	if n := src.count("/data/SW.csv"); n != 0 {
		t.Errorf("SW.csv asked %d times, want 0", n)
	}
}
