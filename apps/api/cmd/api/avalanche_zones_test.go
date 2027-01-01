package main

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanche"
	"medi/internal/providers/avcan"
	"medi/internal/providers/nac"

	"github.com/gin-gonic/gin"
)

// sampleMapLayer serves the recorded avalanche.org map layer, or err.
type sampleMapLayer struct {
	layer *nac.MapLayerResponse
	err   error
	calls int
}

func (p *sampleMapLayer) GetMapLayer() (*nac.MapLayerResponse, error) {
	p.calls++
	return p.layer, p.err
}

func loadRecordedMapLayer(t *testing.T) *nac.MapLayerResponse {
	t.Helper()
	data, err := os.ReadFile("../../internal/avalanche/testdata/nac_map_layer_response.json")
	if err != nil {
		t.Fatal(err)
	}
	var layer nac.MapLayerResponse
	if err := json.Unmarshal(data, &layer); err != nil {
		t.Fatal(err)
	}
	return &layer
}

func newZonesTestApp(provider avalanche.MapLayerProvider, now *time.Time) *App {
	gin.SetMode(gin.TestMode)
	svc := avalanche.NewZonesServiceWithProvider(slog.New(slog.DiscardHandler), provider, func() time.Time { return *now })
	app := &App{router: gin.New(), logger: slog.New(slog.DiscardHandler), avalancheZonesService: svc}
	app.router.GET("/avalanche/zones", app.handleGetAvalancheZones)
	return app
}

func getZones(app *App) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/avalanche/zones", nil))
	return w
}

type zonesBody struct {
	Type      string    `json:"type"`
	Stale     bool      `json:"stale"`
	FetchedAt time.Time `json:"fetchedAt"`
	Features  []struct {
		Type       string         `json:"type"`
		ID         string         `json:"id"`
		Properties map[string]any `json:"properties"`
		Geometry   struct {
			Type        string           `json:"type"`
			Coordinates [][][][2]float64 `json:"coordinates"`
		} `json:"geometry"`
	} `json:"features"`
}

func TestHandleGetAvalancheZones_GivenRecordedSample_ThenAGeoJSONFeatureCollectionUnder400KB(t *testing.T) {
	now := time.Date(2026, 2, 19, 18, 0, 0, 0, time.UTC)
	w := getZones(newZonesTestApp(&sampleMapLayer{layer: loadRecordedMapLayer(t)}, &now))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	if size := w.Body.Len(); size >= 400_000 {
		t.Errorf("body is %d bytes, want under 400 KB", size)
	} else {
		t.Logf("body is %d bytes", size)
	}
	var body zonesBody
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Type != "FeatureCollection" || body.Stale || len(body.Features) != 93 {
		t.Fatalf("type %q, stale %v, %d features", body.Type, body.Stale, len(body.Features))
	}
	nulls := 0
	for _, f := range body.Features {
		if f.Type != "Feature" || f.Geometry.Type != "MultiPolygon" || len(f.Geometry.Coordinates) == 0 {
			t.Errorf("zone %s: type %q, geometry %q with %d polygons", f.ID, f.Type, f.Geometry.Type, len(f.Geometry.Coordinates))
		}
		for _, key := range []string{"center", "zone", "danger", "link", "validUntil"} {
			if _, ok := f.Properties[key]; !ok {
				t.Errorf("zone %s has no %q", f.ID, key)
			}
		}
		if f.Properties["center"] == "" || f.Properties["zone"] == "" || f.Properties["link"] == "" {
			t.Errorf("zone %s has an empty name or link: %v", f.ID, f.Properties)
		}
		switch d := f.Properties["danger"].(type) {
		case nil:
			nulls++
		case float64:
			if d < 1 || d > 5 {
				t.Errorf("zone %s danger = %v, want 1 to 5", f.ID, d)
			}
		default:
			t.Errorf("zone %s danger = %v", f.ID, d)
		}
	}
	// 22 zones in the sample have "no rating".
	if nulls != 22 {
		t.Errorf("%d zones have danger null, want 22", nulls)
	}
}

func TestHandleGetAvalancheZones_GivenSourceFailsWithRecentCopy_ThenServesItStale(t *testing.T) {
	now := time.Date(2026, 2, 19, 18, 0, 0, 0, time.UTC)
	provider := &sampleMapLayer{layer: loadRecordedMapLayer(t)}
	app := newZonesTestApp(provider, &now)
	if w := getZones(app); w.Code != http.StatusOK {
		t.Fatalf("first status = %d", w.Code)
	}
	if w := getZones(app); w.Code != http.StatusOK || provider.calls != 1 {
		t.Fatalf("second request: status %d, %d calls; want 200 and 1 call", w.Code, provider.calls)
	}
	provider.err = errors.New("avalanche.org is down")
	now = now.Add(2 * time.Hour)
	w := getZones(app)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 with the stale copy", w.Code)
	}
	var body zonesBody
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.Stale || len(body.Features) != 93 {
		t.Errorf("stale = %v with %d features, want true with 93", body.Stale, len(body.Features))
	}
}

func TestHandleGetAvalancheZones_GivenSourceFailsWithNoRecentCopy_Then503(t *testing.T) {
	now := time.Date(2026, 2, 19, 18, 0, 0, 0, time.UTC)
	w := getZones(newZonesTestApp(&sampleMapLayer{err: errors.New("down")}, &now))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", w.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body["code"] != "source_unavailable" {
		t.Errorf("body = %s, want code source_unavailable", w.Body)
	}
}

// sampleCanadaZones serves Avalanche Canada's recorded areas and products, or err for both.
type sampleCanadaZones struct {
	areas    *avcan.AreasResponse
	products []avcan.PointForecastResponse
	err      error
}

func (p *sampleCanadaZones) GetForecastAreas() (*avcan.AreasResponse, error) { return p.areas, p.err }

func (p *sampleCanadaZones) GetForecastProducts() ([]avcan.PointForecastResponse, error) {
	return p.products, p.err
}

func loadRecordedCanadaZones(t *testing.T) *sampleCanadaZones {
	t.Helper()
	out := &sampleCanadaZones{areas: &avcan.AreasResponse{}}
	for file, into := range map[string]any{"avcan_areas_response.json": out.areas, "avcan_products_response.json": &out.products} {
		data, err := os.ReadFile("../../internal/avalanche/testdata/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, into); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func newZonesTestAppWithCanada(us avalanche.MapLayerProvider, canada avalanche.CanadaZonesProvider, now *time.Time) *App {
	gin.SetMode(gin.TestMode)
	svc := avalanche.NewZonesServiceWithSources(slog.New(slog.DiscardHandler), us, canada, func() time.Time { return *now })
	app := &App{router: gin.New(), logger: slog.New(slog.DiscardHandler), avalancheZonesService: svc}
	app.router.GET("/avalanche/zones", app.handleGetAvalancheZones)
	return app
}

type zoneSourcesBody struct {
	Sources []struct {
		ID        string     `json:"id"`
		Name      string     `json:"name"`
		URL       string     `json:"url"`
		Status    string     `json:"status"`
		FetchedAt *time.Time `json:"fetchedAt"`
	} `json:"sources"`
}

func TestHandleGetAvalancheZones_GivenBothSources_ThenCanadianZonesHaveTheSameFieldsAndTheirCredit(t *testing.T) {
	// Noon in British Columbia on the day the Canadian sample was recorded.
	now := time.Date(2026, 12, 29, 20, 0, 0, 0, time.UTC)
	w := getZones(newZonesTestAppWithCanada(&sampleMapLayer{layer: loadRecordedMapLayer(t)}, loadRecordedCanadaZones(t), &now))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	if size := w.Body.Len(); size >= 500_000 {
		t.Errorf("body is %d bytes, want under 500 KB", size)
	} else {
		t.Logf("body is %d bytes", size)
	}
	var body zonesBody
	var sources zoneSourcesBody
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &sources); err != nil {
		t.Fatal(err)
	}
	if len(body.Features) != 93+25 || body.Stale {
		t.Fatalf("%d features, stale %v; want 118 fresh", len(body.Features), body.Stale)
	}
	canadian, byZone := 0, map[string]map[string]any{}
	seen := map[string]bool{}
	for _, f := range body.Features {
		source, _ := f.Properties["source"].(string)
		if seen[source+"/"+f.ID] || f.ID == "" {
			t.Errorf("zone id %q is empty or repeated within %q", f.ID, source)
		}
		seen[source+"/"+f.ID] = true
		if source != "avalanche-canada" {
			if source != "avalanche-org" {
				t.Errorf("zone %s source = %q", f.ID, source)
			}
			continue
		}
		canadian++
		byZone[f.Properties["zone"].(string)] = f.Properties
		if f.Type != "Feature" || f.Geometry.Type != "MultiPolygon" || len(f.Geometry.Coordinates) == 0 {
			t.Errorf("Canadian zone %s: type %q, geometry %q", f.ID, f.Type, f.Geometry.Type)
		}
		// The same properties as a US zone, none empty but danger.
		for _, key := range []string{"center", "centerId", "zone", "link", "validUntil"} {
			if v, ok := f.Properties[key]; !ok || v == nil || v == "" {
				t.Errorf("Canadian zone %s has no %q", f.ID, key)
			}
		}
		if _, ok := f.Properties["danger"]; !ok {
			t.Errorf("Canadian zone %s has no danger member", f.ID)
		}
	}
	if canadian != 25 {
		t.Fatalf("%d Canadian zones, want 25", canadian)
	}
	// High in the alpine, considerable at treeline, moderate below: the zone's level is 4.
	if got := byZone["McGregor-Pine Pass"]["danger"]; got != 4.0 {
		t.Errorf("McGregor-Pine Pass danger = %v, want 4", got)
	}
	// "No rating" on every band is null, never 0.
	if got, has := byZone["Haines Pass"]["danger"]; !has || got != nil {
		t.Errorf("Haines Pass danger = %v, want null", got)
	}

	if len(sources.Sources) != 2 {
		t.Fatalf("sources = %+v", sources.Sources)
	}
	us, ca := sources.Sources[0], sources.Sources[1]
	if us.ID != "avalanche-org" || us.Name != "avalanche.org" || us.URL != "https://avalanche.org/" || us.Status != "ok" {
		t.Errorf("US source = %+v", us)
	}
	if ca.ID != "avalanche-canada" || ca.Name != "Avalanche Canada" || ca.URL != "https://avalanche.ca/" || ca.Status != "ok" ||
		ca.FetchedAt == nil || !ca.FetchedAt.Equal(now) {
		t.Errorf("Canadian source = %+v", ca)
	}
}

func TestHandleGetAvalancheZones_GivenAvalancheCanadaFails_ThenUSZonesWith200AndTheSourceMarkedFailed(t *testing.T) {
	now := time.Date(2026, 12, 29, 20, 0, 0, 0, time.UTC)
	canada := loadRecordedCanadaZones(t)
	app := newZonesTestAppWithCanada(&sampleMapLayer{layer: loadRecordedMapLayer(t)}, canada, &now)
	canada.err = errors.New("avalanche.ca is down")
	w := getZones(app)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 with the US zones", w.Code)
	}
	var body zonesBody
	var sources zoneSourcesBody
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &sources); err != nil {
		t.Fatal(err)
	}
	if len(body.Features) != 93 || body.Stale {
		t.Errorf("%d features, stale %v; want the 93 US zones, not stale", len(body.Features), body.Stale)
	}
	ca := sources.Sources[1]
	if ca.ID != "avalanche-canada" || ca.Status != "failed" || ca.FetchedAt != nil || ca.Name != "Avalanche Canada" {
		t.Errorf("Canadian source = %+v, want failed with its name", ca)
	}
	if sources.Sources[0].Status != "ok" {
		t.Errorf("US source = %+v", sources.Sources[0])
	}

	// It answers again within the hour: its zones are back. Then it fails with that copy in hand: stale.
	canada.err = nil
	now = now.Add(2 * time.Minute)
	if err := json.Unmarshal(getZones(app).Body.Bytes(), &body); err != nil || len(body.Features) != 118 {
		t.Fatalf("after recovery: %d features, err %v", len(body.Features), err)
	}
	canada.err = errors.New("down again")
	now = now.Add(40 * time.Minute)
	w = getZones(app)
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &sources); err != nil {
		t.Fatal(err)
	}
	if !body.Stale || len(body.Features) != 118 || sources.Sources[1].Status != "stale" || sources.Sources[0].Status != "ok" {
		t.Errorf("stale %v, %d features, sources %+v", body.Stale, len(body.Features), sources.Sources)
	}
}

func TestAvalancheZones_GivenARatingForALaterDay_ThenItsDate(t *testing.T) {
	resp := toAvalancheZonesResponse(&avalanche.ZoneMap{Zones: []avalanche.ZoneOutline{
		{ID: "2747", Danger: avalanche.DangerModerate, LaterDate: "2027-01-01"}, {ID: "2852", Danger: avalanche.DangerHigh}}})
	body, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(body), `"ratingDate"`) != 1 || !strings.Contains(string(body), `"danger":2,"ratingDate":"2027-01-01"`) {
		t.Errorf("body = %s, want the date on the later rating alone", body)
	}
}
