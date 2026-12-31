package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"medi/internal/location"
	"net/http"
	"net/http/httptest"
	"testing"

	"medi/internal/types"

	"github.com/gin-gonic/gin"
)

type stubLocationService struct {
	fp  *types.ForecastPoint
	err error
}

func (s *stubLocationService) GetForecastPoint(latitude, longitude float64) (*types.ForecastPoint, error) {
	return s.fp, s.err
}

func (s *stubLocationService) GetLocationInfo(latitude, longitude float64) (types.LocationInfo, error) {
	if s.err != nil || s.fp == nil {
		return types.LocationInfo{}, s.err
	}
	return s.fp.Location, nil
}

func newTestApp(svc *stubLocationService) *App {
	gin.SetMode(gin.TestMode)
	app := &App{
		router:          gin.New(),
		logger:          slog.New(slog.DiscardHandler),
		locationService: svc,
	}
	app.router.GET("/location/forecast-point", app.handleGetForecastPoint)
	return app
}

func TestHandleGetForecastPoint_ReturnsTimeZone(t *testing.T) {
	app := newTestApp(&stubLocationService{fp: &types.ForecastPoint{TimeZone: "America/Denver"}})

	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/location/forecast-point?latitude=39.1&longitude=-107.6", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["timeZone"] != "America/Denver" {
		t.Errorf("timeZone = %v, want America/Denver", body["timeZone"])
	}
}

func TestHandleGetForecastPoint_TimeZoneErrorIsGeneric500(t *testing.T) {
	app := newTestApp(&stubLocationService{err: errors.New("failed to get time zone: secret detail")})

	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/location/forecast-point?latitude=39.1&longitude=-107.6", nil))

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["error"] != "failed to get forecast point" {
		t.Errorf("error = %q, want generic message", body["error"])
	}
}

func TestHandleGetForecastPoint_AcceptsZeroCoordinates(t *testing.T) {
	app := newTestApp(&stubLocationService{fp: &types.ForecastPoint{}})

	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/location/forecast-point?latitude=0&longitude=0", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body)
	}
}

func TestHandleGetForecastPoint_RejectsMissingCoordinates(t *testing.T) {
	app := newTestApp(&stubLocationService{fp: &types.ForecastPoint{}})

	for _, query := range []string{"", "?latitude=39.1", "?longitude=-107.6"} {
		w := httptest.NewRecorder()
		app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/location/forecast-point"+query, nil))

		if w.Code != http.StatusBadRequest {
			t.Errorf("query %q: status = %d, want 400", query, w.Code)
		}
	}
}

func TestHandleGetForecastPoint_NotCoveredIs404WithCode(t *testing.T) {
	app := newTestApp(&stubLocationService{err: fmt.Errorf("wrapped: %w", location.ErrNotCovered)})

	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/location/forecast-point?latitude=45.9&longitude=6.9", nil))

	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", w.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["code"] != "not_covered" {
		t.Errorf("code = %q, want not_covered", body["code"])
	}
}
