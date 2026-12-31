package main

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"medi/docs"
	"medi/internal/snowpack"

	"github.com/gin-gonic/gin"
)

func getSnowStationsMap(t *testing.T, svc snowpack.Service, query string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	app := &App{router: gin.New(), logger: slog.New(slog.DiscardHandler), snowDepthService: svc}
	app.router.GET("/snow/stations/map", app.handleGetSnowStationsMap)
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/snow/stations/map"+query, nil))
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %s", w.Body)
	}
	return w, body
}

func TestHandleGetSnowStationsMap_GivenRedMountainPass_ThenStation713WithItsReadingsFromOneCall(t *testing.T) {
	svc, p := recordedSnowService(t)
	w, body := getSnowStationsMap(t, svc, "?latitude=37.8989&longitude=-107.7128")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	st := body["stations"].([]any)[0].(map[string]any)
	want := map[string]any{
		"id": "713", "network": "SNOTEL", "name": "Red Mountain Pass", "latitude": 37.89168, "longitude": -107.71389,
		"elevationFeet": 11060.0, "distanceMiles": 0.5, "depthInches": 48.0, "newSnow24hInches": 4.0, "waterInches": 12.4,
		"date": "2026-12-26", "url": "https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713",
	}
	for k, v := range want {
		if st[k] != v {
			t.Errorf("%s = %v, want %v", k, st[k], v)
		}
	}
	if len(st) != len(want) {
		t.Errorf("station has %d fields, want %d: %v", len(st), len(want), st)
	}
	if u := part(t, body, "units"); u["snow"] != "in" || u["elevation"] != "ft" || u["distance"] != "mi" {
		t.Errorf("units = %v", u)
	}
	if src := body["sources"].([]any); len(src) != 1 || src[0].(map[string]any)["status"] != "ok" {
		t.Errorf("sources = %v", src)
	}
	if p.batchCalls != 1 || p.dataCalls != 0 {
		t.Errorf("batch calls %d, single calls %d; want 1 and 0", p.batchCalls, p.dataCalls)
	}
}

func TestHandleGetSnowStationsMap_GivenMissingValues_ThenNullNotZero(t *testing.T) {
	stub := &stubSnowDepthService{
		stations: []snowpack.StationReadings{{
			Station: snowpack.Station{ID: "2B08P", Network: snowpack.NetworkBC}, Date: "2026-12-26",
		}},
		sources: []snowpack.SourceStatus{
			{Network: snowpack.NetworkSNOTEL, Name: snowpack.SourceName, URL: snowpack.SourceURL, Failed: true},
			{Network: snowpack.NetworkBC, Name: snowpack.BCSourceName, URL: snowpack.BCSourceURL, Attribution: snowpack.BCAttribution},
		},
	}
	_, body := getSnowStationsMap(t, stub, "?latitude=50.4&longitude=-117.7")
	st := body["stations"].([]any)[0].(map[string]any)
	for _, k := range []string{"elevationFeet", "depthInches", "newSnow24hInches", "waterInches"} {
		if v, has := st[k]; !has || v != nil {
			t.Errorf("%s = %v (present %v), want null", k, v, has)
		}
	}
	sources := body["sources"].([]any)
	snotel, bc := sources[0].(map[string]any), sources[1].(map[string]any)
	if snotel["status"] != "failed" || bc["status"] != "ok" || bc["attribution"] != snowpack.BCAttribution {
		t.Errorf("sources = %v", sources)
	}
}

func TestHandleGetSnowStationsMap_Errors(t *testing.T) {
	svc, _ := recordedSnowService(t)
	if w, _ := getSnowStationsMap(t, svc, "?latitude=44.2706&longitude=-71.3033"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"stations":[]`) {
		t.Errorf("no station in range: status = %d, body = %s", w.Code, w.Body)
	}
	for _, query := range []string{"?latitude=37.9", "?latitude=91&longitude=1"} {
		if w, _ := getSnowStationsMap(t, svc, query); w.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d: %s", query, w.Code, w.Body)
		}
	}
	w, body := getSnowStationsMap(t, &stubSnowDepthService{err: errors.New("503")}, "?latitude=37.9&longitude=-107.7")
	if w.Code != http.StatusBadGateway || body["code"] != "source_failed" || strings.Contains(w.Body.String(), "503") {
		t.Errorf("status = %d, body = %s", w.Code, w.Body)
	}
}

func TestSwagger_ListsTheSnowStationsMapWithItsResponseShape(t *testing.T) {
	doc := docs.SwaggerInfo.ReadDoc()
	for _, want := range []string{`"/snow/stations/map"`, `"main.SnowStationsMapResponse"`, `"main.MapSnowStation"`} {
		if !strings.Contains(doc, want) {
			t.Errorf("swagger has no %s", want)
		}
	}
}
