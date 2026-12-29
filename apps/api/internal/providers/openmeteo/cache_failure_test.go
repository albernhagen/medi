package openmeteo

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCacheDoesNotRetryAFailedPointForAMinute(t *testing.T) {
	c, fetcher, clock, budget := newTestCache(t, 8000, CacheOptions{})
	boom := errors.New("fetch returned status 500: oops")
	fetcher.SetErr(boom)

	for i := 0; i < 5; i++ {
		if _, err := get(c, 39.11); !errors.Is(err, boom) {
			t.Fatalf("request %d: err = %v, want the failure", i, err)
		}
	}
	if fetcher.Calls() != 1 || budget.Used() != forecastCost {
		t.Errorf("calls = %d, weighted = %v; want 1 and %v: retries must not spend the budget", fetcher.Calls(), budget.Used(), forecastCost)
	}

	fetcher.SetErr(nil)
	if _, err := get(c, 39.21); err != nil {
		t.Errorf("another point: %v, want an answer: only the failed point waits", err)
	}
	clock.Advance(FailurePause)
	if _, err := get(c, 39.11); err != nil {
		t.Errorf("after the pause: %v", err)
	}
}

func TestCacheStopsEveryPointAfterAShort429(t *testing.T) {
	for name, tc := range map[string]struct {
		hourly bool
		pause  time.Duration
	}{
		"minute limit": {false, FailurePause},
		"hour limit":   {true, 45 * time.Minute}, // from 15:15 to 16:00
	} {
		t.Run(name, func(t *testing.T) {
			c, fetcher, clock, budget := newTestCache(t, 8000, CacheOptions{})
			clock.Advance(15 * time.Minute)
			fetcher.SetErr(&RateLimitError{Hourly: tc.hourly})
			if _, err := get(c, 39.11); err == nil || errors.Is(err, ErrDailyLimit) {
				t.Fatalf("err = %v, want a failure that is not the daily limit", err)
			}
			fetcher.SetErr(nil)

			clock.Advance(tc.pause - time.Second)
			var limited *RateLimitError
			if _, err := get(c, 39.21); !errors.As(err, &limited) {
				t.Errorf("err = %v, want the rate limit error during the pause", err)
			}
			if fetcher.Calls() != 1 || budget.Used() != forecastCost {
				t.Errorf("calls = %d, weighted = %v; want 1 and %v", fetcher.Calls(), budget.Used(), forecastCost)
			}
			clock.Advance(time.Second)
			if _, err := get(c, 39.21); err != nil {
				t.Errorf("after the pause: %v", err)
			}
		})
	}
}

func TestCacheServesAnOlderAnswerAfterAFailure(t *testing.T) {
	c, fetcher, clock, _ := newTestCache(t, 8000, CacheOptions{})
	if _, err := get(c, 39.11); err != nil {
		t.Fatal(err)
	}
	clock.Advance(11 * time.Hour)
	fetcher.SetErr(errors.New("fetch returned status 502"))
	resp, err := get(c, 39.11)
	if err != nil || !resp.FetchedAt.Equal(cacheStart) {
		t.Errorf("got %v, %v; want the answer fetched at %v", resp, err, cacheStart)
	}
}

func TestCacheForgetsEndedFailures(t *testing.T) {
	c, fetcher, clock, _ := newTestCache(t, 8000, CacheOptions{})
	fetcher.SetErr(errors.New("down"))
	for _, lat := range []float64{39.11, 39.21, 39.31} {
		_, _ = get(c, lat)
	}
	clock.Advance(FailurePause)
	_, _ = get(c, 39.41)
	if len(c.failures) != 1 {
		t.Errorf("remembered failures = %d, want 1", len(c.failures))
	}
}

func TestClientTellsTheHourLimitFromTheMinuteLimit(t *testing.T) {
	for body, hourly := range map[string]bool{
		`{"error":true,"reason":"Minutely API request limit exceeded. Please try again in one minute."}`:  false,
		`{"error":true,"reason":"Hourly API request limit exceeded. Please try again in the next hour."}`: true,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(body))
		}))
		c := NewClient(discardLogger(), "test")
		c.baseURL = srv.URL
		_, err := c.GetForecast(39.11, -107.65, 3000, 16, "GMT")
		srv.Close()
		var limited *RateLimitError
		if !errors.As(err, &limited) || limited.Hourly != hourly {
			t.Errorf("body %s: err = %v, want a RateLimitError with Hourly %v", body, err, hourly)
		}
	}
}
