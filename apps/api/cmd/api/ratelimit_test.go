package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"medi/internal/auth"
	"medi/internal/config"
	"medi/internal/ratelimit"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

func rateLimitRouter(limit int, now func() time.Time) *gin.Engine {
	app := &App{limiter: ratelimit.New(limit, now)}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		// Stands in for requireSignIn: the user ID comes from a test header.
		c.Request = c.Request.WithContext(auth.WithUser(c.Request.Context(), auth.User{UID: c.GetHeader("X-Uid")}))
	})
	r.GET("/x", app.rateLimit, func(c *gin.Context) { c.Status(http.StatusOK) })
	return r
}

func hit(r *gin.Engine, uid string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("X-Uid", uid)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestRateLimit_GivenOverTheLimit_Then429WithRetryAfterAndOthersServed(t *testing.T) {
	now := time.Unix(1000, 0)
	r := rateLimitRouter(2, func() time.Time { return now })
	hit(r, "a")
	hit(r, "a")
	now = now.Add(15 * time.Second)
	w := hit(r, "a")
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", w.Code)
	}
	if got := w.Header().Get("Retry-After"); got != "45" {
		t.Errorf("Retry-After = %q, want 45", got)
	}
	if body := w.Body.String(); body != `{"error":"too many requests, try again shortly","code":"rate_limited"}` {
		t.Errorf("body = %s", body)
	}
	if w := hit(r, "b"); w.Code != http.StatusOK {
		t.Errorf("other user status = %d, want 200", w.Code)
	}
	now = now.Add(45 * time.Second)
	if w := hit(r, "a"); w.Code != http.StatusOK {
		t.Errorf("after reset status = %d, want 200", w.Code)
	}
}

// The API requests the web app makes for each step (MEDI-487), counted by
// apps/web/app/areas/request-count.test.tsx and listed in docs/features/rate-limit.md. A save
// is counted with the eight official places nearby, the most it offers, added after it (MEDI-846), 14
// requests: 4 for the save, 2 for the list of places, then 1 for each Add. A rename is one. A save's Done
// then opens a forecast page, counted as two of its views (MEDI-706), each loaded in full: Overview, 8
// requests, then Snowpack, the busiest, 10 for a Canadian area. A view loaded in full includes the owner
// check (MEDI-639), and every view asks what the sub nav's Discussion and Tomer tabs need (MEDI-757,
// ADR-0315). Next.js renders one view in the rename's answer (ADR-0263).
const (
	busiestViewRequests  = 10
	forecastPageRequests = 8 + busiestViewRequests
	saveRequests         = 14 + forecastPageRequests
	renameRequests       = 1 + busiestViewRequests
)

// areasPageRequests is the list, one glance per area, the owner check, and the map's avalanche zones and
// official places (MEDI-847).
func areasPageRequests(areas int) int { return 1 + areas + 1 + 2 }

// defaultLimiterRouter is the rate limit as the API builds it from the default settings.
func defaultLimiterRouter(t *testing.T, now func() time.Time) *gin.Engine {
	t.Helper()
	viper.Reset()
	t.Cleanup(viper.Reset)
	t.Setenv("MEDI_APP_USERAGENT", "medi (https://example.org/contact)")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	return rateLimitRouter(ratelimit.PerInstance(cfg.RateLimit.PerMinute, cfg.RateLimit.MaxInstances), now)
}

// send makes n requests at once for the user and fails the test on any refusal.
func send(t *testing.T, r *gin.Engine, n int, step string) {
	t.Helper()
	for i := 0; i < n; i++ {
		if w := hit(r, "a"); w.Code != http.StatusOK {
			t.Fatalf("%s: request %d of %d refused with %d", step, i+1, n, w.Code)
		}
	}
}

func TestRateLimit_GivenTheDefaultLimit_WhenFiveAreasAreSavedAndRenamedInThreeMinutesThenAreasOpens_ThenNoneIsRefused(t *testing.T) {
	// The 2026-12-30 report: one account opened, saved and renamed five areas over about three
	// minutes. Each area's steps come all at once, 36 seconds apart.
	start := time.Unix(1000, 0)
	now := start
	r := defaultLimiterRouter(t, func() time.Time { return now })
	for i := 0; i < 5; i++ {
		now = start.Add(time.Duration(i) * 36 * time.Second)
		send(t, r, forecastPageRequests, "open a forecast")
		send(t, r, saveRequests, "save it")
		send(t, r, renameRequests, "rename it")
	}
	now = start.Add(3 * time.Minute)
	send(t, r, areasPageRequests(5), "open Areas")
}

func TestRateLimit_GivenTheDefaultLimit_WhenAreasWith25OpensThenThreeForecastsInAMinute_ThenNoneIsRefused(t *testing.T) {
	now := time.Unix(1000, 0)
	r := defaultLimiterRouter(t, func() time.Time { return now })
	send(t, r, areasPageRequests(25), "open Areas")
	for i := 0; i < 3; i++ {
		now = now.Add(15 * time.Second)
		send(t, r, forecastPageRequests, "open a forecast")
	}
}

func TestRateLimit_GivenTheDefaultLimit_WhenOneUserKeepsSending_Then429PastTheLimit(t *testing.T) {
	now := time.Unix(1000, 0)
	r := defaultLimiterRouter(t, func() time.Time { return now })
	served := 0
	for i := 0; i < 1000; i++ {
		w := hit(r, "a")
		if w.Code == http.StatusTooManyRequests {
			if w.Header().Get("Retry-After") != "60" {
				t.Errorf("Retry-After = %q, want 60", w.Header().Get("Retry-After"))
			}
			break
		}
		served++
	}
	if served != 140 {
		t.Fatalf("served %d requests in one minute, want 140 then 429", served)
	}
}
