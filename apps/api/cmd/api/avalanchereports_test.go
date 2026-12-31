package main

import (
	"bytes"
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
	"medi/internal/avalanche"
	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avcanlog"
	"medi/internal/providers/avcan"

	"github.com/gin-gonic/gin"
)

type stubReportsService struct {
	reports *avalanche.PublicReports
	err     error
}

func (s *stubReportsService) GetPublicReports(_, _ float64) (*avalanche.PublicReports, error) {
	return s.reports, s.err
}

func newReportsTestApp(svc avalanche.ReportsService, logs *bytes.Buffer) *App {
	gin.SetMode(gin.TestMode)
	app := &App{router: gin.New(), logger: slog.New(slog.NewTextHandler(logs, nil)), reportsService: svc}
	app.router.GET("/avalanche/reports", app.handleGetAvalancheReports)
	return app
}

func getReports(app *App, query string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/avalanche/reports"+query, nil))
	return w
}

// fakeSubmissions answers with one report that carries a username, as Avalanche Canada's does.
type fakeSubmissions struct{}

func (fakeSubmissions) GetSubmissions(string, string) (avcan.Submissions, error) {
	var raw = `{"items":[{"submissionID":"abc","title":"<b>Bold</b> day","date":"2026-12-24","submissionDatetime":"2026-12-24T20:00:00Z",
		"activities":["skiing"],"location":{"latitude":51.3,"longitude":-117.5},"region":"Selkirks","sawAvalanche":"yes",
		"instability":["whumpfing"],"comments":"Line one\nLine two","userID":"secret-user-id","username":"secret_name",
		"avalanches":[{"startedBy":["natural"],"aspect":["W"],"elevation":"belowTreeline","size":"1","problem":"stormSlab"}],
		"caught":1,"incident":1,"images":[{"url":"https://example.invalid/p.jpg"}]}]}`
	return avcan.DecodeSubmissions([]byte(raw))
}

type vancouver struct{}

func (vancouver) GetTimezone(_, _ float64) (string, error) { return "America/Vancouver", nil }

func TestHandleGetAvalancheReports_ReturnsTheReportsWithoutTheUser(t *testing.T) {
	var logs bytes.Buffer
	now := func() time.Time { return time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC) }
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	log := avalanchelog.NewService(logger, avalanchelog.NewMemoryStore(), now, avcanlog.NewWithProvider(fakeSubmissions{}, now))
	svc := avalanche.NewReportsService(logger, log, vancouver{}, now)
	w := getReports(newReportsTestApp(svc, &logs), "?latitude=51.3&longitude=-117.52")
	log.Wait() // the older months log too
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	var body AvalancheReportsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Total != 1 || len(body.Reports) != 1 || body.Source.URL != "https://avalanche.ca/min" {
		t.Fatalf("body = %+v", body)
	}
	r := body.Reports[0]
	if r.Title != "<b>Bold</b> day" || r.Comments != "Line one\nLine two" || !r.SawAvalanche ||
		r.Date != "2026-12-24" || r.Avalanches[0].Trigger != "natural" || r.Avalanches[0].Elevation != "belowTreeline" {
		t.Errorf("report = %+v", r)
	}
	for _, leak := range []string{"secret_name", "secret-user-id", "username", "userID", "caught", "incident", "images", "p.jpg"} {
		if strings.Contains(w.Body.String(), leak) {
			t.Errorf("answer holds %q: %s", leak, w.Body)
		}
		if strings.Contains(logs.String(), leak) {
			t.Errorf("logs hold %q", leak)
		}
	}
}

func TestHandleGetAvalancheReports_GivenNoReports_ThenAnEmptyList(t *testing.T) {
	var logs bytes.Buffer
	w := getReports(newReportsTestApp(&stubReportsService{reports: &avalanche.PublicReports{}}, &logs), "?latitude=39.6&longitude=-106")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"reports":[]`) || !strings.Contains(w.Body.String(), `"total":0`) {
		t.Errorf("status = %d body = %s", w.Code, w.Body)
	}
}

func TestHandleGetAvalancheReports_MapsErrors(t *testing.T) {
	for _, tc := range []struct {
		query string
		err   error
		want  int
	}{
		{"?latitude=51.3", nil, http.StatusBadRequest},
		{"?latitude=91&longitude=0", avalanche.ErrInvalidLatitude, http.StatusBadRequest},
		{"?latitude=51.3&longitude=-117.5", fmt.Errorf("%w: down", avalanche.ErrSourceFailed), http.StatusBadGateway},
		{"?latitude=51.3&longitude=-117.5", errors.New("other"), http.StatusBadGateway},
	} {
		var logs bytes.Buffer
		w := getReports(newReportsTestApp(&stubReportsService{err: tc.err}, &logs), tc.query)
		if w.Code != tc.want {
			t.Errorf("%s %v: status = %d, want %d", tc.query, tc.err, w.Code, tc.want)
		}
		if tc.want == http.StatusBadGateway && !strings.Contains(w.Body.String(), `"source_failed"`) {
			t.Errorf("body = %s, want code source_failed", w.Body)
		}
	}
}

func TestHandleGetAvalancheReports_GivenNoToken_Then401(t *testing.T) {
	app := newMeTestApp(t, authtest.Keys{})
	app.router = gin.New()
	app.reportsService = &stubReportsService{reports: &avalanche.PublicReports{}}
	app.registerRoutes()
	w := getReports(app, "?latitude=51.3&longitude=-117.5")
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", w.Code)
	}
}
