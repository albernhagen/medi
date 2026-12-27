package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"medi/internal/auth"
	"medi/internal/ratelimit"

	"github.com/gin-gonic/gin"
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
