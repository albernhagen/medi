package openmeteo

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

const previousRunsBody = `{"hourly":{"time":["2026-12-01T00:00","2026-12-01T01:00"],
"precipitation_previous_day1_gfs_seamless":[0.1,null],
"precipitation_previous_day2_gfs_seamless":[0.2,0.3],
"precipitation_previous_day3_gfs_seamless":[0.1],
"precipitation_previous_day1_ecmwf_ifs":[null,null]}}`

func TestGetPreviousRuns_AsksForEveryModelAndDaysAheadAndReadsTheColumns(t *testing.T) {
	var q url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q = r.URL.Query()
		_, _ = w.Write([]byte(previousRunsBody))
	}))
	defer srv.Close()
	c := NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test")
	c.previousRunsURL = srv.URL

	got, err := c.GetPreviousRuns(39, -108, 3048, "2026-12-01", "2026-12-01")
	if err != nil {
		t.Fatal(err)
	}
	if q.Get("hourly") != "precipitation_previous_day1,precipitation_previous_day2,precipitation_previous_day3" ||
		q.Get("start_date") != "2026-12-01" || q.Get("end_date") != "2026-12-01" || q.Get("timezone") != "GMT" ||
		q.Get("precipitation_unit") != "inch" || q.Get("models") == "" {
		t.Errorf("query = %v", q)
	}
	if len(got.Times) != 2 || !got.Times[1].Equal(time.Date(2026, 12, 1, 1, 0, 0, 0, time.UTC)) {
		t.Errorf("times = %v", got.Times)
	}
	gfs := got.Values["gfs_seamless"]
	if gfs[1][0] == nil || *gfs[1][0] != 0.1 || gfs[1][1] != nil || *gfs[2][1] != 0.3 {
		t.Errorf("gfs = %v", gfs)
	}
	if _, ok := gfs[3]; ok {
		t.Error("a short column should be dropped")
	}
	if len(got.Values["ecmwf_ifs"][1]) != 2 {
		t.Errorf("ecmwf = %v", got.Values["ecmwf_ifs"])
	}
}

func TestGetPreviousRuns_RefusesASpanOver70DaysWithoutACall(t *testing.T) {
	c := NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test")
	c.previousRunsURL = "http://127.0.0.1:1"
	for _, span := range [][2]string{{"2026-01-01", "2026-12-01"}, {"2026-12-02", "2026-12-01"}, {"bad", "2026-12-01"}} {
		if _, err := c.GetPreviousRuns(39, -108, 0, span[0], span[1]); err == nil {
			t.Errorf("%v: want an error", span)
		}
	}
}

type fakePreviousRuns struct {
	err   error
	calls int
}

func (f *fakePreviousRuns) GetPreviousRuns(float64, float64, float64, string, string) (*PreviousRuns, error) {
	f.calls++
	return &PreviousRuns{}, f.err
}

func TestBudgetedPreviousRuns_SpendsTheCostAndStopsAtTheCap(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC) }
	budget := NewDailyBudget(15, now, slog.New(slog.DiscardHandler))
	next := &fakePreviousRuns{}
	c := NewBudgetedPreviousRunsClient(next, budget)

	if _, err := c.GetPreviousRuns(39, -108, 0, "2026-10-29", "2026-12-29"); err != nil {
		t.Fatal(err)
	}
	if want := PreviousRunsRequestCost(62); budget.Used() != want {
		t.Errorf("used = %v, want %v", budget.Used(), want)
	}
	if _, err := c.GetPreviousRuns(39, -108, 0, "2026-10-29", "2026-12-29"); !errors.Is(err, ErrDailyLimit) {
		t.Errorf("err = %v, want ErrDailyLimit", err)
	}
	if next.calls != 1 {
		t.Errorf("calls = %d, want 1", next.calls)
	}
}

func TestBudgetedPreviousRuns_GivenOpenMeteosDailyLimit_ThenTheBudgetStopsEveryCaller(t *testing.T) {
	budget := NewDailyBudget(1000, nil, slog.New(slog.DiscardHandler))
	c := NewBudgetedPreviousRunsClient(&fakePreviousRuns{err: ErrUpstreamDailyLimit}, budget)
	if _, err := c.GetPreviousRuns(39, -108, 0, "2026-12-01", "2026-12-02"); !errors.Is(err, ErrDailyLimit) {
		t.Errorf("err = %v, want ErrDailyLimit", err)
	}
	if err := budget.Spend(1); !errors.Is(err, ErrDailyLimit) {
		t.Errorf("after the 429: spend err = %v, want ErrDailyLimit", err)
	}
}

func TestPreviousRunsRequestCost_Is10Point6For62Days(t *testing.T) {
	if got := PreviousRunsRequestCost(62); got < 10.62 || got > 10.63 {
		t.Errorf("cost = %v", got)
	}
}

func TestGetBackfillRuns_AsksForDaysAheadOneToSix(t *testing.T) {
	var q url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q = r.URL.Query()
		_, _ = w.Write([]byte(`{"hourly":{"time":["2026-12-01T00:00"],"precipitation_previous_day6_gfs_seamless":[0.4]}}`))
	}))
	defer srv.Close()
	c := NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test")
	c.previousRunsURL = srv.URL

	got, err := c.GetBackfillRuns(39, -108, 3048, "2026-12-01", "2026-12-01")
	if err != nil {
		t.Fatal(err)
	}
	want := "precipitation_previous_day1,precipitation_previous_day2,precipitation_previous_day3," +
		"precipitation_previous_day4,precipitation_previous_day5,precipitation_previous_day6"
	if q.Get("hourly") != want {
		t.Errorf("hourly = %q, want %q", q.Get("hourly"), want)
	}
	if v := got.Values["gfs_seamless"][6]; len(v) != 1 || v[0] == nil || *v[0] != 0.4 {
		t.Errorf("day 6 = %v", got.Values["gfs_seamless"])
	}
}

type fakeBackfillRuns struct {
	err   error
	calls int
}

func (f *fakeBackfillRuns) GetBackfillRuns(float64, float64, float64, string, string) (*PreviousRuns, error) {
	f.calls++
	return &PreviousRuns{}, f.err
}

func TestBudgetedBackfillRuns_SpendsAbout21For62DaysAndStopsAtTheShare(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC) }
	whole := NewDailyBudget(1000, now, slog.New(slog.DiscardHandler))
	share := whole.Share(30, "backfill")
	next := &fakeBackfillRuns{}
	c := NewBudgetedBackfillRunsClient(next, share)

	if _, err := c.GetBackfillRuns(39, -108, 0, "2026-10-29", "2026-12-29"); err != nil {
		t.Fatal(err)
	}
	if got := whole.Used(); got < 21.2 || got > 21.3 {
		t.Errorf("whole budget used = %v, want about 21.26", got)
	}
	if _, err := c.GetBackfillRuns(39, -108, 0, "2026-10-29", "2026-12-29"); !errors.Is(err, ErrDailyLimit) {
		t.Errorf("err = %v, want ErrDailyLimit", err)
	}
	if next.calls != 1 {
		t.Errorf("calls = %d, want 1", next.calls)
	}
	if err := whole.Spend(900); err != nil {
		t.Errorf("the rest of the whole budget should still spend: %v", err)
	}
}

func TestBudgetedBackfillRuns_GivenOpenMeteosDailyLimit_ThenTheBudgetStopsEveryCaller(t *testing.T) {
	budget := NewDailyBudget(1000, nil, slog.New(slog.DiscardHandler))
	c := NewBudgetedBackfillRunsClient(&fakeBackfillRuns{err: ErrUpstreamDailyLimit}, budget.Share(300, "backfill"))
	if _, err := c.GetBackfillRuns(39, -108, 0, "2026-12-01", "2026-12-02"); !errors.Is(err, ErrDailyLimit) {
		t.Errorf("err = %v, want ErrDailyLimit", err)
	}
	if err := budget.Spend(1); !errors.Is(err, ErrDailyLimit) {
		t.Errorf("after the 429: spend err = %v, want ErrDailyLimit", err)
	}
}
