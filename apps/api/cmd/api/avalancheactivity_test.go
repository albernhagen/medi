package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medi/internal/auth/authtest"
	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avcanlog"

	"github.com/gin-gonic/gin"
)

// stubAvalancheLog answers with a fixed activity or error.
type stubAvalancheLog struct {
	activity avalanchelog.Activity
	err      error
}

func (s stubAvalancheLog) Near(context.Context, float64, float64, int) (*avalanchelog.Activity, error) {
	return &s.activity, s.err
}

func getActivity(log AvalancheLog, logs *bytes.Buffer, query string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	app := &App{router: gin.New(), logger: slog.New(slog.NewTextHandler(logs, nil)), avalancheLog: log}
	app.router.GET("/avalanche/activity", app.handleGetAvalancheActivity)
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/avalanche/activity"+query, nil))
	return w
}

// The local stack's samples through the real service: what `docker compose up` answers with.
func TestHandleGetAvalancheActivity_GivenTheSampleStore_ThenReportsSummaryAndCredit(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	now := func() time.Time { return time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC) }
	log := avalanchelog.NewService(logger, avalanchelog.NewMemoryStore(), now, avcanlog.New(logger, "medi-test", true, now))
	var got AvalancheActivityResponse
	for days, want := range map[int]struct{ reports, avalanches int }{7: {3, 3}, 30: {4, 4}} {
		w := getActivity(log, &logs, fmt.Sprintf("?latitude=51.3&longitude=-117.52&days=%d", days))
		log.Wait()
		if days == 30 { // the older month may have arrived after the first answer
			w = getActivity(log, &logs, "?latitude=51.3&longitude=-117.52&days=30")
		}
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", w.Code, w.Body)
		}
		for _, leak := range []string{"sample_username", "sample-user-id", "username", "userID", "photo"} {
			if strings.Contains(w.Body.String()+logs.String(), leak) {
				t.Errorf("the answer or the logs hold %q", leak)
			}
		}
		var body AvalancheActivityResponse
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Days != days || body.RadiusKm != 50 || body.Total != want.reports || len(body.Reports) != want.reports || body.Summary.Avalanches != want.avalanches {
			t.Errorf("%d days = %+v; want %+v", days, body, want)
		}
		if days == 7 {
			got = body
		}
	}
	if s := got.Summary; s.LargestSize == nil || *s.LargestSize != 2.5 || s.PersonTriggered != 1 || len(s.Rose) != 4 ||
		s.Rose[0] != (ActivityRoseResponse{Aspect: "N", Band: "above", Count: 1}) {
		t.Errorf("summary = %+v", got.Summary)
	}
	if len(got.Sources) != 1 || got.Sources[0].ID != "avcan" || got.Sources[0].Status != "ok" ||
		got.Sources[0].URL != "https://avalanche.ca/min" || got.Sources[0].Name == "" || got.Sources[0].CollectedAt == nil {
		t.Errorf("sources = %+v", got.Sources)
	}
	r := got.Reports[0]
	if r.Source != "avcan" || r.Date != "2026-12-24" || r.DistanceMiles != 0 || r.Caught == nil || r.Killed != nil ||
		r.Avalanches[0].Trigger != "person" || r.Avalanches[0].Band != "above" || r.Avalanches[0].Problem != "storm_slab" {
		t.Errorf("newest = %+v", r)
	}
}

func TestHandleGetAvalancheActivity_CapsTheListAndCountsThemAll(t *testing.T) {
	stub := stubAvalancheLog{}
	for range maxActivityReports + 5 {
		stub.activity.Reports = append(stub.activity.Reports, avalanchelog.Nearby{Report: avalanchelog.Report{Avalanches: []avalanchelog.Avalanche{{}}}})
	}
	stub.activity.Sources = []avalanchelog.SourceStatus{{Status: avalanchelog.StatusFailed}}
	w := getActivity(stub, &bytes.Buffer{}, "?latitude=51.3&longitude=-117.5&days=7")
	var body AvalancheActivityResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Reports) != maxActivityReports || body.Total != maxActivityReports+5 || body.Summary.Avalanches != maxActivityReports+5 {
		t.Errorf("listed %d of %d, %d avalanches", len(body.Reports), body.Total, body.Summary.Avalanches)
	}
	for _, want := range []string{`"collectedAt":null`, `"largestSize":null`, `"size":null`, `"aspects":[]`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("the answer has no %s", want)
		}
	}
	empty := getActivity(stubAvalancheLog{}, &bytes.Buffer{}, "?latitude=51.3&longitude=-117.5&days=7").Body.String()
	for _, want := range []string{`"reports":[]`, `"rose":[]`, `"sources":[]`} {
		if !strings.Contains(empty, want) {
			t.Errorf("the empty answer has no %s: %s", want, empty)
		}
	}
}

func TestHandleGetAvalancheActivity_MapsErrors(t *testing.T) {
	const point = "?latitude=51.3&longitude=-117.5"
	for _, tc := range []struct {
		query string
		err   error
		want  int
		code  string
	}{
		{point, nil, http.StatusBadRequest, "invalid_request"},
		{point + "&days=14", nil, http.StatusBadRequest, "invalid_request"},
		{"?latitude=51.3&days=7", nil, http.StatusBadRequest, "invalid_request"},
		{"?latitude=91&longitude=0&days=7", avalanchelog.ErrInvalidLatitude, http.StatusBadRequest, "invalid_point"},
		{point + "&days=30", errors.New("firestore answered 503"), http.StatusServiceUnavailable, "avalanche_activity_unavailable"},
	} {
		w := getActivity(stubAvalancheLog{err: tc.err}, &bytes.Buffer{}, tc.query)
		if w.Code != tc.want || !strings.Contains(w.Body.String(), `"`+tc.code+`"`) || strings.Contains(w.Body.String(), "firestore") {
			t.Errorf("%s: %d %s, want %d %s", tc.query, w.Code, w.Body, tc.want, tc.code)
		}
	}
}

func TestHandleGetAvalancheActivity_GivenNoToken_Then401(t *testing.T) {
	app := newMeTestApp(t, authtest.Keys{})
	app.router = gin.New()
	app.avalancheLog = stubAvalancheLog{}
	app.registerRoutes()
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/avalanche/activity?latitude=51.3&longitude=-117.5&days=7", nil))
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", w.Code)
	}
}
