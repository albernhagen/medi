package openmeteo

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func newElevationTestClient(t *testing.T, status int, body string, gotQuery *string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if gotQuery != nil {
			*gotQuery = r.URL.RawQuery
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	c := NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test")
	c.elevationURL = srv.URL
	return c
}

func TestGetElevation_GivenAnAnswer_ThenReturnsMetres(t *testing.T) {
	var query string
	c := newElevationTestClient(t, http.StatusOK, `{"elevation":[3145.0]}`, &query)

	got, err := c.GetElevation(39.11539, -107.6584)
	if err != nil {
		t.Fatal(err)
	}
	if got != 3145 {
		t.Errorf("elevation = %v, want 3145", got)
	}
	if query != "latitude=39.115390&longitude=-107.658400" {
		t.Errorf("query = %q", query)
	}
}

func TestGetElevation_GivenAnErrorAnswer_ThenFails(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
	}{
		"400 with reason":   {http.StatusBadRequest, `{"error":true,"reason":"Latitude must be in range of -90 to 90°."}`},
		"200 with reason":   {http.StatusOK, `{"error":true,"reason":"bad"}`},
		"no value":          {http.StatusOK, `{"elevation":[]}`},
		"not json":          {http.StatusOK, `<html>`},
		"504 from upstream": {http.StatusGatewayTimeout, `{"message": "Endpoint request timed out"}`},
	} {
		c := newElevationTestClient(t, tc.status, tc.body, nil)
		if _, err := c.GetElevation(39.1, -107.6); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

func TestBudgetedElevation_SpendsFromTheSharedBudget(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC) }
	budget := NewDailyBudget(2, now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	c := NewBudgetedElevationClient(newElevationTestClient(t, http.StatusOK, `{"elevation":[3145.0]}`, nil), budget)

	for i := 0; i < 2; i++ {
		if _, err := c.GetElevation(39.1, -107.6); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if budget.Used() != 2 {
		t.Errorf("budget used = %v, want 2", budget.Used())
	}
}

func TestBudgetedElevation_GivenBudgetUsedUp_ThenMakesNoCall(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC) }
	budget := NewDailyBudget(0, now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	fetcher := &countingElevationFetcher{}
	c := NewBudgetedElevationClient(fetcher, budget)

	if _, err := c.GetElevation(39.1, -107.6); !errors.Is(err, ErrDailyLimit) {
		t.Errorf("err = %v, want ErrDailyLimit", err)
	}
	if fetcher.calls != 0 {
		t.Errorf("calls = %d, want 0", fetcher.calls)
	}
}

func TestBudgetedElevation_GivenDailyLimit429_ThenStopsEveryCaller(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC) }
	budget := NewDailyBudget(100, now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	c := NewBudgetedElevationClient(newElevationTestClient(t, http.StatusTooManyRequests,
		`{"error":true,"reason":"Daily API request limit exceeded. Please try again tomorrow."}`, nil), budget)

	if _, err := c.GetElevation(39.1, -107.6); !errors.Is(err, ErrDailyLimit) {
		t.Errorf("err = %v, want ErrDailyLimit", err)
	}
	// The forecast shares the budget, so it is stopped too.
	if err := budget.Spend(1); !errors.Is(err, ErrDailyLimit) {
		t.Errorf("spend after refusal: %v, want ErrDailyLimit", err)
	}
}

func TestGetElevation_GivenASlowServer_ThenGivesUpInTimeForThePage(t *testing.T) {
	c := NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test")
	if c.elevationHTTPClient.Timeout != ElevationTimeout {
		t.Errorf("timeout = %v, want %v", c.elevationHTTPClient.Timeout, ElevationTimeout)
	}
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	c.elevationURL = srv.URL
	c.elevationHTTPClient.Timeout = 20 * time.Millisecond
	if _, err := c.GetElevation(39.1, -107.6); err == nil {
		t.Error("want a timeout error")
	}
}

func TestBudgetedElevation_GivenAMinuteOrHour429_ThenPausesWithoutSpending(t *testing.T) {
	start := time.Date(2026, 12, 25, 12, 20, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		hourly bool
		wait   time.Duration
	}{
		"minute": {false, time.Minute},
		"hour":   {true, 40 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			now := start
			clock := func() time.Time { return now }
			budget := NewDailyBudget(100, clock, slog.New(slog.NewTextHandler(io.Discard, nil)))
			fetcher := &countingElevationFetcher{err: &RateLimitError{Hourly: tc.hourly}}
			c := NewBudgetedElevationClient(fetcher, budget)
			c.now = clock

			ask := func() error { _, err := c.GetElevation(39.1, -107.6); return err }
			var limited *RateLimitError
			if err := ask(); !errors.As(err, &limited) {
				t.Fatalf("first call: err = %v, want a RateLimitError", err)
			}
			now = start.Add(tc.wait - time.Second)
			if err := ask(); !errors.As(err, &limited) {
				t.Errorf("while paused: err = %v, want a RateLimitError", err)
			}
			if fetcher.calls != 1 || budget.Used() != 1 {
				t.Errorf("while paused: %d calls, %v spent; want 1 and 1", fetcher.calls, budget.Used())
			}
			now = start.Add(tc.wait)
			fetcher.err = nil
			if err := ask(); err != nil {
				t.Errorf("after the pause: %v", err)
			}
		})
	}
}

type countingElevationFetcher struct {
	calls int
	err   error
}

func (f *countingElevationFetcher) GetElevation(lat, lon float64) (float64, error) {
	f.calls++
	return 1, f.err
}
