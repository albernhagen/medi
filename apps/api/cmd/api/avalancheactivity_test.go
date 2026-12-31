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
	"medi/internal/avalanchelog/memorylog"
	"medi/internal/config"

	"github.com/gin-gonic/gin"
)

func activityNow() time.Time { return time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC) }

// newTestAvalancheLog is the real avalanche log, in memory, over a stand-in for Avalanche Canada.
func newTestAvalancheLog(client avcanlog.Client, logger *slog.Logger) *avalanchelog.Service {
	return avalanchelog.NewService(memorylog.New(), []avalanchelog.Source{avcanlog.New(client, activityNow)},
		avalanchelog.Options{Now: activityNow, Logger: logger})
}

type stubAvalancheLog struct {
	found avalanchelog.Found
	err   error
}

func (s stubAvalancheLog) Near(context.Context, float64, float64, int) (avalanchelog.Found, error) {
	return s.found, s.err
}

// getActivity asks the whole router, signed in.
func getActivity(t *testing.T, log AvalancheLog, query string) *httptest.ResponseRecorder {
	t.Helper()
	app := newMeTestApp(t, authtest.Keys{})
	app.router = gin.New()
	app.avalancheLog = log
	app.registerRoutes()
	req := httptest.NewRequest(http.MethodGet, "/avalanche/activity"+query, nil)
	req.Header.Set("Authorization", "Bearer "+authtest.Signed(claims("friend@example.com", nil)))
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, req)
	return w
}

func activityBody(t *testing.T, w *httptest.ResponseRecorder) AvalancheActivityResponse {
	t.Helper()
	var body AvalancheActivityResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); w.Code != http.StatusOK || err != nil {
		t.Fatalf("status = %d, %v: %s", w.Code, err, w.Body)
	}
	return body
}

func TestHandleGetAvalancheActivity_GivenTheSamples_ThenReportsSummaryAndCredit(t *testing.T) {
	log := newTestAvalancheLog(avcanlog.Samples{Now: activityNow}, slog.New(slog.DiscardHandler))
	week := activityBody(t, getActivity(t, log, "?latitude=51.3014&longitude=-117.52&days=7"))
	if week.Total != 2 || len(week.Reports) != 2 || week.RadiusKm != 50 || week.Days != 7 {
		t.Fatalf("week = %+v", week)
	}
	first := week.Reports[0]
	if first.Source != "avcan" || first.URL != "https://avalanche.ca/min" || first.Date != "2026-12-25" || *first.Caught != 1 || first.Killed != nil {
		t.Errorf("report = %+v", first)
	}
	if a := first.Avalanches[0]; *a.Size != 2.5 || a.RelativeSize != nil || a.Trigger != "person" || a.Type != "slab" || a.Problem != "stormSlab" ||
		strings.Join(a.Aspects, " ") != "N NE" || strings.Join(a.Elevations, " ") != "aboveTreeline" {
		t.Errorf("avalanche = %+v", a)
	}
	if s := week.Summary; s.Avalanches != 2 || *s.LargestSize != 2.5 || s.PersonTriggered != 1 || len(s.Rose) != 3 ||
		s.Rose[2] != (ActivityRoseResponse{Aspect: "E", Elevation: "nearTreeline", Count: 1}) {
		t.Errorf("summary = %+v", s)
	}
	if len(week.Sources) != 1 || week.Sources[0].Status != "ok" || !week.Sources[0].CollectedAt.Equal(activityNow()) || week.Sources[0].Name == "" {
		t.Errorf("sources = %+v", week.Sources)
	}

	month := activityBody(t, getActivity(t, log, "?latitude=51.3014&longitude=-117.52&days=30"))
	if month.Total != 4 || month.Summary.Avalanches != 3 || *month.Summary.LargestSize != 3 {
		t.Errorf("month = %+v", month)
	}
}

func TestHandleGetAvalancheActivity_GivenManyReports_ThenAtMost200AndCountsOfAll(t *testing.T) {
	found := avalanchelog.Found{Credits: []avalanchelog.Credit{{Info: avalanchelog.Info{ID: "avcan"}, Status: avalanchelog.StatusFailed}}}
	for i := range 230 {
		found.Reports = append(found.Reports, avalanchelog.Nearby{Report: avalanchelog.Report{SourceID: fmt.Sprint(i),
			Avalanches: []avalanchelog.Avalanche{{Trigger: avalanchelog.TriggerNatural}}}})
	}
	w := getActivity(t, stubAvalancheLog{found: found}, "?latitude=51.3&longitude=-117.52&days=30")
	body := activityBody(t, w)
	if len(body.Reports) != 200 || body.Total != 230 || body.Summary.Avalanches != 230 || body.Summary.LargestSize != nil {
		t.Errorf("%d reports, total %d, summary %+v", len(body.Reports), body.Total, body.Summary)
	}
	if body.Sources[0].Status != "failed" || body.Sources[0].CollectedAt != nil || !strings.Contains(w.Body.String(), `"aspects":[]`) {
		t.Errorf("sources = %+v", body.Sources)
	}
}

func TestHandleGetAvalancheActivity_NeverAnswersOrLogsThePoster(t *testing.T) {
	var logs bytes.Buffer
	log := newTestAvalancheLog(fakeSubmissions{}, slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	w := getActivity(t, log, "?latitude=51.3&longitude=-117.52&days=7")
	if body := activityBody(t, w); body.Total != 1 {
		t.Fatalf("body = %+v", body)
	}
	for _, leak := range []string{"secret_name", "secret-user-id", "username", "userID", "images", "p.jpg"} {
		if strings.Contains(w.Body.String(), leak) || strings.Contains(logs.String(), leak) {
			t.Errorf("the answer or the logs hold %q", leak)
		}
	}
}

func TestHandleGetAvalancheActivity_MapsErrors(t *testing.T) {
	for _, tc := range []struct {
		query string
		err   error
		want  int
	}{
		{"?latitude=51.3&longitude=-117.5", nil, http.StatusBadRequest},
		{"?latitude=51.3&longitude=-117.5&days=14", nil, http.StatusBadRequest},
		{"?latitude=91&longitude=-117.5&days=7", nil, http.StatusBadRequest},
		{"?latitude=NaN&longitude=-117.5&days=7", nil, http.StatusBadRequest},
		{"?longitude=-117.5&days=7", nil, http.StatusBadRequest},
		{"?latitude=51.3&longitude=-117.5&days=7", errors.New("firestore answered 503"), http.StatusServiceUnavailable},
	} {
		w := getActivity(t, stubAvalancheLog{err: tc.err}, tc.query)
		if w.Code != tc.want {
			t.Errorf("%s: status = %d, want %d", tc.query, w.Code, tc.want)
		}
		if tc.err != nil && (!strings.Contains(w.Body.String(), `"store_unavailable"`) || strings.Contains(w.Body.String(), "firestore")) {
			t.Errorf("body = %s", w.Body)
		}
	}
}

func TestNewAvalancheLog_GivenTheSamplesSetting_ThenNoLiveSite(t *testing.T) {
	cfg := &config.Config{Avalanche: config.AvalancheConfig{Samples: true}}
	log := newAvalancheLog(cfg, slog.New(slog.DiscardHandler), memorylog.New())
	found, err := log.Near(context.Background(), 51.3014, -117.52, 30)
	if err != nil || len(found.Reports) != 4 || !strings.HasPrefix(found.Reports[0].Title, "Sample: ") {
		t.Errorf("found %+v, %v; want the samples", found, err)
	}
}
