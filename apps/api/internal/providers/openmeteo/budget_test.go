package openmeteo

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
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
		{"15 variables is 1.5, not rounded", 15, 1, 14, 1.5},
		{"each model's variables count", 10, 3, 14, 3},
		// The four requests measured against X-RateLimit-Cost on 2026-12-29.
		{"25 variables, 5 models, 16 days", 25, 5, 16, 14.29},
		{"25 variables, 5 models, 14 days", 25, 5, 14, 12.5},
		{"10 variables, 8 models, 14 days", 10, 8, 14, 8.0},
		{"ensemble: 4 variables, 103 members, 7 days", 4, 103, 7, 41.2},
		{"ensemble: 4 variables, 103 members, 14 days", 4, 103, 14, 41.2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := RequestCost(tc.variables, tc.models, tc.days); math.Abs(got-tc.want) > 0.01 {
				t.Errorf("RequestCost(%d, %d, %d) = %v, want %v", tc.variables, tc.models, tc.days, got, tc.want)
			}
		})
	}
}

func TestForecastRequestCostCountsTheRealRequest(t *testing.T) {
	if got := ForecastRequestCost(14); math.Abs(got-8.0) > 1e-9 {
		t.Errorf("ForecastRequestCost(14) = %v, want 8.0 (10 variables x 8 models / 10)", got)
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

func TestDailyBudgetShareLeavesTheRestToOtherCallers(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC))
	total := NewDailyBudget(100, clock.Now, discardLogger())
	share := total.Share(50, "ensemble")

	if err := share.Spend(42); err != nil {
		t.Fatalf("first share call: %v", err)
	}
	if err := share.Spend(42); !errors.Is(err, ErrDailyLimit) {
		t.Fatalf("past the share: got %v, want ErrDailyLimit", err)
	}
	if got := total.Used(); got != 42 {
		t.Errorf("total used %v, want 42: a share's calls count toward the total, refused ones don't", got)
	}
	if err := total.Spend(50); err != nil {
		t.Errorf("the forecast's part must stay free: %v", err)
	}
	if err := share.Spend(8); err != nil {
		t.Errorf("share has 8 left and so does the total: %v", err)
	}
}

func TestDailyBudgetShareStopsWhenTheTotalIsUsedUp(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC))
	total := NewDailyBudget(100, clock.Now, discardLogger())
	share := total.Share(50, "ensemble")
	if err := total.Spend(90); err != nil {
		t.Fatal(err)
	}
	if err := share.Spend(42); !errors.Is(err, ErrDailyLimit) {
		t.Fatalf("got %v, want ErrDailyLimit", err)
	}
	if got := share.Used(); got != 0 {
		t.Errorf("share used %v, want 0 for a call that was not made", got)
	}
}

func TestDailyBudgetShareRefusalStopsEveryCaller(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC))
	total := NewDailyBudget(100, clock.Now, discardLogger())
	share := total.Share(50, "ensemble")
	_ = share.Refused()
	var limit *DailyLimitError
	if err := total.Spend(1); !errors.As(err, &limit) || !limit.Refused {
		t.Errorf("total after the share was refused: got %v, want a refused DailyLimitError", err)
	}
	if err := share.Spend(1); !errors.As(err, &limit) || !limit.Refused {
		t.Errorf("share after it was refused: got %v, want a refused DailyLimitError", err)
	}
}

// memoryTotal is a SharedTotal in memory, standing in for the Firestore one.
type memoryTotal struct {
	mu   sync.Mutex
	used map[string]float64
	err  error
}

func (m *memoryTotal) Spend(_ context.Context, day string, cost, limit float64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	if m.used == nil {
		m.used = map[string]float64{}
	}
	if m.used[day]+cost > limit {
		return ErrDailyLimit
	}
	m.used[day] += cost
	return nil
}

func TestDailyBudgetWithSharedTotalHoldsTheCapAcrossProcesses(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC))
	total := &memoryTotal{}
	// Two runs of the digest: each starts at 0 in memory, but they share the day's total.
	first := NewDailyBudget(100, clock.Now, discardLogger()).WithSharedTotal(total)
	if err := first.Spend(70); err != nil {
		t.Fatal(err)
	}
	second := NewDailyBudget(100, clock.Now, discardLogger()).WithSharedTotal(total)
	if err := second.Spend(40); !errors.Is(err, ErrDailyLimit) {
		t.Fatalf("second run past the shared total: got %v, want ErrDailyLimit", err)
	}
	if got := second.Used(); got != 0 {
		t.Errorf("second run used %v, want 0 for a refused call", got)
	}
	if err := second.Spend(30); err != nil {
		t.Errorf("30 are left in the shared total: %v", err)
	}
	if got := total.used["2026-01-05"]; got != 100 {
		t.Errorf("shared total %v, want 100", got)
	}
	clock.Advance(24 * time.Hour)
	if err := second.Spend(40); err != nil {
		t.Errorf("a new UTC day starts at 0: %v", err)
	}
	if got := total.used["2026-01-06"]; got != 40 {
		t.Errorf("next day's shared total %v, want 40", got)
	}
}

func TestDailyBudgetWithSharedTotalFailsClosed(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC))
	b := NewDailyBudget(100, clock.Now, discardLogger()).WithSharedTotal(&memoryTotal{err: errors.New("firestore answered 503")})
	err := b.Spend(10)
	if err == nil || errors.Is(err, ErrDailyLimit) {
		t.Fatalf("got %v, want a non-limit error", err)
	}
	if got := b.Used(); got != 0 {
		t.Errorf("used %v, want 0: no call was made", got)
	}
}

func TestDailyBudgetShareSpendsFromTheParentsSharedTotal(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC))
	total := &memoryTotal{}
	share := NewDailyBudget(100, clock.Now, discardLogger()).WithSharedTotal(total).Share(50, "ensemble")
	if err := share.Spend(20); err != nil {
		t.Fatal(err)
	}
	if got := total.used["2026-01-05"]; got != 20 {
		t.Errorf("shared total %v, want 20", got)
	}
}

func TestDailyBudgetAlsoWithinHoldsBothSharesAndChargesTheParentOnce(t *testing.T) {
	clock := &fakeClock{t: time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)}
	whole := NewDailyBudget(100, clock.Now, discardLogger())
	half, mcp := whole.Share(50, "ensemble"), whole.Share(25, "mcp")
	both := mcp.AlsoWithin(half)

	if err := both.Spend(20); err != nil {
		t.Fatal(err)
	}
	if whole.Used() != 20 || half.Used() != 20 || mcp.Used() != 20 {
		t.Fatalf("used %v, half %v, mcp %v, want 20 in each", whole.Used(), half.Used(), mcp.Used())
	}
	// Past mcp's limit: nothing stays counted in the half.
	if err := both.Spend(10); !errors.Is(err, ErrDailyLimit) {
		t.Fatalf("past the share: %v", err)
	}
	if whole.Used() != 20 || half.Used() != 20 {
		t.Errorf("after a refusal by the share: used %v, half %v, want 20", whole.Used(), half.Used())
	}
	// Past the half: nothing is counted in the share.
	if err := half.Spend(29); err != nil {
		t.Fatal(err)
	}
	if err := both.Spend(2); !errors.Is(err, ErrDailyLimit) {
		t.Fatalf("past the half: %v", err)
	}
	if whole.Used() != 49 || mcp.Used() != 20 {
		t.Errorf("after a refusal by the half: used %v, mcp %v, want 49 and 20", whole.Used(), mcp.Used())
	}
}

// slowTotal is a SharedTotal whose Spend waits until release is closed, like a slow Firestore.
type slowTotal struct {
	started chan struct{}
	release chan struct{}
	err     error
}

func (s *slowTotal) Spend(context.Context, string, float64, float64) error {
	s.started <- struct{}{}
	<-s.release
	return s.err
}

func TestDailyBudgetSlowSharedTotalHoldsUpNoOtherCall(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 1, 5, 12, 0, 0, 0, time.UTC))
	total := &slowTotal{started: make(chan struct{}, 3), release: make(chan struct{}), err: errors.New("firestore timed out")}
	b := NewDailyBudget(100, clock.Now, discardLogger()).WithSharedTotal(total)

	results := make(chan error, 2)
	for range 2 {
		go func() { results <- b.Spend(40) }()
	}
	// Both calls reach the shared total together: neither waits for the other.
	for range 2 {
		select {
		case <-total.started:
		case <-time.After(5 * time.Second):
			t.Fatal("a call waited for another call's shared total")
		}
	}
	// The 80 they reserved count against the cap while they wait.
	if err := b.Spend(40); !errors.Is(err, ErrDailyLimit) {
		t.Errorf("a third call past the cap: got %v, want ErrDailyLimit", err)
	}
	close(total.release)
	for range 2 {
		if err := <-results; err == nil || errors.Is(err, ErrDailyLimit) {
			t.Errorf("got %v, want the shared total's error", err)
		}
	}
	if got := b.Used(); got != 0 {
		t.Errorf("used %v, want 0: both reservations are given back", got)
	}
}
