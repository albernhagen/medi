package main

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"medi/internal/types"
	"medi/internal/weather"

	"github.com/gin-gonic/gin"
)

type stubWeatherService struct {
	discussion *weather.ForecastDiscussion
	err        error
}

func (s *stubWeatherService) GetForecast(types.ForecastPoint) (*weather.Forecast, error) {
	return nil, errors.New("not used")
}

func (s *stubWeatherService) GetForecastDiscussion(float64, float64) (*weather.ForecastDiscussion, error) {
	return s.discussion, s.err
}

func getDiscussion(t *testing.T, svc weather.Service, query string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	app := &App{router: gin.New(), logger: slog.New(slog.DiscardHandler), weatherService: svc}
	app.router.GET("/weather/discussion", app.handleGetForecastDiscussion)
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/weather/discussion"+query, nil))
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %s", w.Body)
	}
	return w, body
}

func TestHandleGetForecastDiscussion_ReturnsTextUnchanged(t *testing.T) {
	text := "\n.DISCUSSION...\n  Snow  <likely> & windy.\n\nTEMP  LOW\n 12    -3\n"
	svc := &stubWeatherService{discussion: &weather.ForecastDiscussion{
		OfficeID: "GJT", ProductName: "Area Forecast Discussion",
		IssuedAt: time.Date(2026, 2, 19, 12, 0, 0, 0, time.UTC), Text: text,
		URL: "https://forecast.weather.gov/product.php?site=GJT&issuedby=GJT&product=AFD",
	}}
	w, body := getDiscussion(t, svc, "?latitude=39.11539&longitude=-107.65840")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	if body["text"] != text {
		t.Errorf("text = %q, want %q", body["text"], text)
	}
	for k, want := range map[string]string{
		"officeId": "GJT", "productName": "Area Forecast Discussion", "issuedAt": "2026-02-19T12:00:00Z",
		"url": "https://forecast.weather.gov/product.php?site=GJT&issuedby=GJT&product=AFD",
	} {
		if body[k] != want {
			t.Errorf("%s = %v, want %q", k, body[k], want)
		}
	}
}

func TestHandleGetForecastDiscussion_Errors(t *testing.T) {
	tests := []struct {
		name     string
		query    string
		err      error
		wantCode int
		wantBody string
	}{
		{"missing latitude", "?longitude=1", nil, http.StatusBadRequest, ""},
		{"out of range", "?latitude=91&longitude=1", weather.ErrInvalidLatitude, http.StatusBadRequest, ""},
		{"not covered", "?latitude=51.18&longitude=-115.57", weather.ErrNotCovered, http.StatusNotFound, "not_covered"},
		{"source failed", "?latitude=39&longitude=-107", errors.New("boom"), http.StatusBadGateway, "source_failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w, body := getDiscussion(t, &stubWeatherService{err: tt.err}, tt.query)
			if w.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d: %s", w.Code, tt.wantCode, w.Body)
			}
			if tt.wantBody != "" && body["code"] != tt.wantBody {
				t.Errorf("code = %v, want %s", body["code"], tt.wantBody)
			}
		})
	}
}
