package openmeteo

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// fakeClock is a settable clock for tests; it never reads the real time.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeClock(t time.Time) *fakeClock { return &fakeClock{t: t} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func TestRequestCost(t *testing.T) {
	cases := []struct {
		name                    string
		variables, models, days int
		want                    float64
	}{
		{"small request is one call", 5, 1, 7, 1},
		{"10 variables, 14 days is one call", 10, 1, 14, 1},
		{"15 variables is 1.5, rounded up", 15, 1, 14, 2},
		{"each model's variables count", 10, 3, 14, 3},
		{"a started 2-week block counts in full", 10, 1, 15, 2},
		{"medi's request: 25 variables, 7 models, 16 days", 25, 7, 16, 35},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := RequestCost(tc.variables, tc.models, tc.days); got != tc.want {
				t.Errorf("RequestCost(%d, %d, %d) = %v, want %v", tc.variables, tc.models, tc.days, got, tc.want)
			}
		})
	}
}

func TestForecastRequestCostCountsTheRealRequest(t *testing.T) {
	if got := ForecastRequestCost(16); got != 35 {
		t.Errorf("ForecastRequestCost(16) = %v, want 35 (25 variables x 7 models / 10 x 2 two-week blocks)", got)
	}
}

func TestDailyBudgetStopsBeforeTheCap(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC))
	b := NewDailyBudget(100, clock.Now, discardLogger())

	for i := 0; i < 2; i++ {
		if err := b.Spend(35); err != nil {
			t.Fatalf("spend %d: %v", i, err)
		}
	}
	err := b.Spend(35) // 105 would pass the cap of 100
	var limitErr *DailyLimitError
	if !errors.As(err, &limitErr) || !errors.Is(err, ErrDailyLimit) {
		t.Fatalf("err = %v, want a *DailyLimitError matching ErrDailyLimit", err)
	}
	if limitErr.Refused {
		t.Error("Refused = true, want false for Medi's own cap")
	}
	if want := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC); !limitErr.ResetAt.Equal(want) {
		t.Errorf("ResetAt = %v, want %v", limitErr.ResetAt, want)
	}
	if b.Used() != 70 {
		t.Errorf("Used = %v, want 70: a refused spend records nothing", b.Used())
	}
	if err := b.Spend(30); err != nil {
		t.Errorf("spend that lands exactly on the cap: %v", err)
	}
}

func TestDailyBudgetStartsAgainAtMidnightUTC(t *testing.T) {
	// 23:30 UTC is still 16:30 in Denver: the reset follows UTC, not local time.
	clock := newFakeClock(time.Date(2026, 12, 24, 23, 30, 0, 0, time.UTC))
	b := NewDailyBudget(50, clock.Now, discardLogger())
	if err := b.Spend(35); err != nil {
		t.Fatal(err)
	}
	if err := b.Spend(35); !errors.Is(err, ErrDailyLimit) {
		t.Fatalf("err = %v, want ErrDailyLimit before midnight", err)
	}

	clock.Set(time.Date(2026, 12, 24, 23, 59, 59, 0, time.UTC))
	if err := b.Spend(35); !errors.Is(err, ErrDailyLimit) {
		t.Fatalf("err = %v, want ErrDailyLimit one second before midnight", err)
	}

	clock.Set(time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC))
	if b.Used() != 0 {
		t.Errorf("Used = %v after midnight UTC, want 0", b.Used())
	}
	if err := b.Spend(35); err != nil {
		t.Errorf("spend after midnight UTC: %v", err)
	}
}

func TestDailyBudgetRefusedBlocksUntilMidnightUTC(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC))
	b := NewDailyBudget(8000, clock.Now, discardLogger())

	err := b.Refused()
	var limitErr *DailyLimitError
	if !errors.As(err, &limitErr) || !limitErr.Refused {
		t.Fatalf("Refused() = %v, want a *DailyLimitError with Refused set", err)
	}
	clock.Set(time.Date(2026, 12, 24, 23, 59, 0, 0, time.UTC))
	if err := b.Spend(1); !errors.Is(err, ErrDailyLimit) {
		t.Fatalf("spend after a refusal = %v, want ErrDailyLimit", err)
	}
	clock.Set(time.Date(2026, 12, 25, 0, 0, 1, 0, time.UTC))
	if err := b.Spend(1); err != nil {
		t.Errorf("spend after midnight UTC: %v", err)
	}
}

func TestClientReportsTheDailyLimit429(t *testing.T) {
	cases := []struct {
		name      string
		status    int
		body      string
		wantDaily bool
	}{
		{"daily limit", http.StatusTooManyRequests, `{"error":true,"reason":"Daily API request limit exceeded. Please try again tomorrow."}`, true},
		{"minutely limit is a plain failure", http.StatusTooManyRequests, `{"error":true,"reason":"Minutely API request limit exceeded. Please try again in one minute."}`, false},
		{"server error is a plain failure", http.StatusInternalServerError, `oops`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			c := NewClient(discardLogger(), "medi-test (https://example.org/contact)")
			c.baseURL = srv.URL

			_, err := c.GetForecast(39.11, -107.65, 3000, 16, "America/Denver")
			if err == nil {
				t.Fatal("err = nil, want an error")
			}
			if got := errors.Is(err, ErrUpstreamDailyLimit); got != tc.wantDaily {
				t.Errorf("errors.Is(err, ErrUpstreamDailyLimit) = %v, want %v (err: %v)", got, tc.wantDaily, err)
			}
			if !strings.Contains(err.Error(), "limit") && tc.status == http.StatusTooManyRequests {
				t.Errorf("err = %v, want the reason kept", err)
			}
		})
	}
}
