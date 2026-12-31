package main

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/docs"
	"medi/internal/providers/snotel"
	"medi/internal/snowpack"

	"github.com/gin-gonic/gin"
)

// recordedSnotel answers from the SNOTEL adapter's sample files: the station list near Red Mountain Pass and
// station 713's readings. Other stations answer with no values. It counts calls.
type recordedSnotel struct {
	t            *testing.T
	mu           sync.Mutex
	stationCalls int
	dataCalls    int
	batchCalls   int
}

func (r *recordedSnotel) read(name string, out any) {
	r.t.Helper()
	body, err := os.ReadFile("../../internal/providers/snotel/testdata/" + name)
	if err != nil {
		r.t.Fatal(err)
	}
	if err := json.Unmarshal(body, out); err != nil {
		r.t.Fatal(err)
	}
}

func (r *recordedSnotel) GetSnowDepthStations() ([]snotel.Station, error) {
	r.mu.Lock()
	r.stationCalls++
	r.mu.Unlock()
	var out []snotel.Station
	r.read("stations_red_mountain.json", &out)
	return out, nil
}

func (r *recordedSnotel) GetDailySnowDepth(string, string, string) ([]snotel.StationData, error) {
	return nil, errors.New("not used")
}

func (r *recordedSnotel) GetDailyData(triplet string, _ []string, _, _ string) ([]snotel.StationData, error) {
	r.mu.Lock()
	r.dataCalls++
	r.mu.Unlock()
	if triplet != "713:CO:SNTL" {
		return []snotel.StationData{}, nil
	}
	var out []snotel.StationData
	r.read("data_red_mountain_measurements.json", &out)
	return out, nil
}

func (r *recordedSnotel) GetDailyDataForMap(triplets []string, _ []string, _, _ string) ([]snotel.StationData, error) {
	r.mu.Lock()
	r.batchCalls++
	r.mu.Unlock()
	var out []snotel.StationData
	r.read("data_red_mountain_measurements.json", &out)
	return out, nil
}

func getSnowStations(t *testing.T, app *App, query string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/snow/stations"+query, nil))
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %s", w.Body)
	}
	return w, body
}

func newSnowStationsTestApp(svc snowpack.Service) *App {
	gin.SetMode(gin.TestMode)
	app := &App{router: gin.New(), logger: slog.New(slog.DiscardHandler), snowDepthService: svc}
	app.router.GET("/snow/stations", app.handleGetSnowStations)
	return app
}

func recordedSnowService(t *testing.T) (snowpack.Service, *recordedSnotel) {
	p := &recordedSnotel{t: t}
	// 2026-12-27 15:00 UTC is 07:00 on 2026-12-27 at the stations' UTC-8.
	now := time.Date(2026, 12, 27, 15, 0, 0, 0, time.UTC)
	return snowpack.NewServiceWithProvider(p, slog.New(slog.DiscardHandler), func() time.Time { return now }), p
}

func TestHandleGetSnowStations_GivenRedMountainPass_ThenStation713FirstWithItsReadings(t *testing.T) {
	svc, _ := recordedSnowService(t)
	w, body := getSnowStations(t, newSnowStationsTestApp(svc), "?latitude=37.8989&longitude=-107.7128")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	stations, ok := body["stations"].([]any)
	if !ok || len(stations) == 0 {
		t.Fatalf("stations = %v", body["stations"])
	}
	st := stations[0].(map[string]any)
	want := map[string]any{
		"id": "713", "name": "Red Mountain Pass", "elevationFeet": 11060.0, "distanceMiles": 0.5,
		"latitude": 37.89168, "longitude": -107.71389, "url": "https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713",
		"date": "2026-12-26", "readingAt": "2026-12-27T08:00:00Z", "depthInches": 48.0, "newSnow24hInches": 4.0, "newSnow3dInches": 5.0,
		"newSnow7dInches": 5.0, "waterInches": 12.4, "airTempF": 14.0, "fetchedAt": "2026-12-27T15:00:00Z",
	}
	for k, v := range want {
		if st[k] != v {
			t.Errorf("%s = %v, want %v", k, st[k], v)
		}
	}
	if u := part(t, body, "units"); u["snow"] != "in" || u["temperature"] != "F" || u["elevation"] != "ft" || u["distance"] != "mi" {
		t.Errorf("units = %v", u)
	}
	if src := part(t, body, "source"); src["name"] != "USDA NRCS SNOTEL" {
		t.Errorf("source = %v", src)
	}
}

func TestHandleGetSnowStations_GivenAMissingElement_ThenNullNotZero(t *testing.T) {
	stub := &stubSnowDepthService{stations: []snowpack.StationReadings{{
		Station: snowpack.Station{ID: "713", Name: "Red Mountain Pass"}, Date: "2026-12-26",
	}}}
	_, body := getSnowStations(t, newSnowStationsTestApp(stub), "?latitude=37.8989&longitude=-107.7128")
	st := body["stations"].([]any)[0].(map[string]any)
	for _, k := range []string{"readingAt", "depthInches", "newSnow24hInches", "newSnow3dInches", "newSnow7dInches", "waterInches", "airTempF"} {
		if v, has := st[k]; !has || v != nil {
			t.Errorf("%s = %v (present %v), want null", k, v, has)
		}
	}
}

func TestHandleGetSnowStations_GivenNoStationInRange_ThenAnEmptyListWith200(t *testing.T) {
	svc, p := recordedSnowService(t)
	for _, query := range []string{"?latitude=44.2706&longitude=-71.3033", "?latitude=51.18&longitude=-115.57"} {
		w, body := getSnowStations(t, newSnowStationsTestApp(svc), query)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status = %d: %s", query, w.Code, w.Body)
		}
		if !strings.Contains(w.Body.String(), `"stations":[]`) {
			t.Errorf("%s: body = %v, want stations []", query, body)
		}
	}
	if p.dataCalls != 0 {
		t.Errorf("data calls = %d, want 0", p.dataCalls)
	}
}

func TestHandleGetSnowStations_GivenTheSamePointAgain_ThenNoNewOutsideCalls(t *testing.T) {
	svc, p := recordedSnowService(t)
	app := newSnowStationsTestApp(svc)
	getSnowStations(t, app, "?latitude=37.8989&longitude=-107.7128")
	stationCalls, dataCalls := p.stationCalls, p.dataCalls
	getSnowStations(t, app, "?latitude=37.8989&longitude=-107.7128")
	if p.stationCalls != stationCalls || p.dataCalls != dataCalls || stationCalls != 1 || dataCalls != 3 {
		t.Errorf("calls went from %d/%d to %d/%d; want 1/3 both times", stationCalls, dataCalls, p.stationCalls, p.dataCalls)
	}
}

func TestHandleGetSnowStations_Errors(t *testing.T) {
	tests := []struct {
		name     string
		query    string
		svc      *stubSnowDepthService
		wantCode int
		wantBody string
	}{
		{"missing longitude", "?latitude=37.9", &stubSnowDepthService{}, http.StatusBadRequest, ""},
		{"out of range", "?latitude=91&longitude=1", &stubSnowDepthService{err: snowpack.ErrInvalidLatitude}, http.StatusBadRequest, ""},
		{"provider failed", "?latitude=37.9&longitude=-107.7", &stubSnowDepthService{err: errors.New("503")}, http.StatusBadGateway, "source_failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w, body := getSnowStations(t, newSnowStationsTestApp(tt.svc), tt.query)
			if w.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d: %s", w.Code, tt.wantCode, w.Body)
			}
			if tt.wantBody != "" && body["code"] != tt.wantBody {
				t.Errorf("code = %v, want %s", body["code"], tt.wantBody)
			}
			if strings.Contains(w.Body.String(), "503") {
				t.Errorf("body leaks the provider error: %s", w.Body)
			}
		})
	}
}

func TestSwagger_ListsSnowStationsWithItsResponseShape(t *testing.T) {
	doc := docs.SwaggerInfo.ReadDoc()
	for _, want := range []string{`"/snow/stations"`, `"main.SnowStationsResponse"`, `"main.SnowStation"`, `"newSnow24hInches"`, `"airTempF"`, `"main.SnowStationsSource"`} {
		if !strings.Contains(doc, want) {
			t.Errorf("swagger has no %s", want)
		}
	}
}

func TestHandleGetSnowStations_GivenOneStationFailed_ThenItIsNamedAsUnavailable(t *testing.T) {
	stub := &stubSnowDepthService{
		stations: []snowpack.StationReadings{{Station: snowpack.Station{ID: "713", Name: "Red Mountain Pass"}, Date: "2026-12-26"}},
		unavailable: []snowpack.Station{{
			ID: "538", Name: "Idarado", ElevationFt: 9800, DistanceMiles: 2.6, URL: "https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=538",
		}},
	}
	w, body := getSnowStations(t, newSnowStationsTestApp(stub), "?latitude=37.8989&longitude=-107.7128")
	if w.Code != http.StatusOK || len(body["stations"].([]any)) != 1 {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body)
	}
	un, ok := body["unavailable"].([]any)
	if !ok || len(un) != 1 {
		t.Fatalf("unavailable = %v", body["unavailable"])
	}
	st := un[0].(map[string]any)
	if st["id"] != "538" || st["name"] != "Idarado" || st["elevationFeet"] != 9800.0 || st["distanceMiles"] != 2.6 ||
		st["url"] != "https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=538" {
		t.Errorf("unavailable[0] = %v", st)
	}
}

func TestHandleGetSnowStations_GivenEveryStationAnswered_ThenUnavailableIsAnEmptyList(t *testing.T) {
	svc, _ := recordedSnowService(t)
	w, _ := getSnowStations(t, newSnowStationsTestApp(svc), "?latitude=37.8989&longitude=-107.7128")
	if !strings.Contains(w.Body.String(), `"unavailable":[]`) {
		t.Errorf("body = %s, want unavailable []", w.Body)
	}
}

func TestHandleGetSnowStations_GivenABritishColumbiaStation_ThenTheSameShapeWithItsNetworkAndCredit(t *testing.T) {
	depth, rise := 65.0, 5.0
	stub := &stubSnowDepthService{
		stations: []snowpack.StationReadings{{
			Station: snowpack.Station{ID: "2B08P", Network: snowpack.NetworkBC, Name: "St. Leon Creek", ElevationFt: 5906,
				DistanceMiles: 2.4, Latitude: 50.43417, Longitude: -117.70121, URL: snowpack.BCSourceURL},
			Date: "2026-12-29", DepthIn: &depth, NewSnow24hIn: &rise,
		}},
		sources: []snowpack.SourceStatus{
			{Network: snowpack.NetworkSNOTEL, Name: snowpack.SourceName, URL: snowpack.SourceURL},
			{Network: snowpack.NetworkBC, Name: snowpack.BCSourceName, URL: snowpack.BCSourceURL, Attribution: snowpack.BCAttribution},
		},
	}
	w, body := getSnowStations(t, newSnowStationsTestApp(stub), "?latitude=50.40&longitude=-117.70")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	st := body["stations"].([]any)[0].(map[string]any)
	want := map[string]any{
		"id": "2B08P", "network": "BC snow station", "name": "St. Leon Creek", "elevationFeet": 5906.0, "distanceMiles": 2.4,
		"date": "2026-12-29", "depthInches": 65.0, "newSnow24hInches": 5.0, "url": snowpack.BCSourceURL,
	}
	for k, v := range want {
		if st[k] != v {
			t.Errorf("%s = %v, want %v", k, st[k], v)
		}
	}
	for _, k := range []string{"waterInches", "airTempF", "newSnow3dInches", "newSnow7dInches"} {
		if v, has := st[k]; !has || v != nil {
			t.Errorf("%s = %v (present %v), want null", k, v, has)
		}
	}
	sources, ok := body["sources"].([]any)
	if !ok || len(sources) != 2 {
		t.Fatalf("sources = %v", body["sources"])
	}
	bc := sources[1].(map[string]any)
	if bc["name"] != snowpack.BCSourceName || bc["network"] != "BC snow station" || bc["status"] != "ok" ||
		!strings.Contains(bc["attribution"].(string), "Open Government Licence - British Columbia") {
		t.Errorf("British Columbia source = %v", bc)
	}
}

func TestHandleGetSnowStations_GivenBritishColumbiaFailed_ThenSnotelStationsAndAFailedSource(t *testing.T) {
	stub := &stubSnowDepthService{
		stations: []snowpack.StationReadings{{Station: snowpack.Station{ID: "999", Network: snowpack.NetworkSNOTEL, Name: "Border Ridge"}, Date: "2026-12-29"}},
		sources: []snowpack.SourceStatus{
			{Network: snowpack.NetworkSNOTEL, Name: snowpack.SourceName, URL: snowpack.SourceURL},
			{Network: snowpack.NetworkBC, Name: snowpack.BCSourceName, URL: snowpack.BCSourceURL, Failed: true},
		},
	}
	w, body := getSnowStations(t, newSnowStationsTestApp(stub), "?latitude=49.0&longitude=-117.7")
	if w.Code != http.StatusOK || len(body["stations"].([]any)) != 1 {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body)
	}
	sources := body["sources"].([]any)
	if sources[0].(map[string]any)["status"] != "ok" || sources[1].(map[string]any)["status"] != "failed" {
		t.Errorf("sources = %v", sources)
	}
}
