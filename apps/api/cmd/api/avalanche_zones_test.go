package main

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"medi/internal/avalanche"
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
		ID         int            `json:"id"`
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
			t.Errorf("zone %d: type %q, geometry %q with %d polygons", f.ID, f.Type, f.Geometry.Type, len(f.Geometry.Coordinates))
		}
		for _, key := range []string{"center", "zone", "danger", "link", "validUntil"} {
			if _, ok := f.Properties[key]; !ok {
				t.Errorf("zone %d has no %q", f.ID, key)
			}
		}
		if f.Properties["center"] == "" || f.Properties["zone"] == "" || f.Properties["link"] == "" {
			t.Errorf("zone %d has an empty name or link: %v", f.ID, f.Properties)
		}
		switch d := f.Properties["danger"].(type) {
		case nil:
			nulls++
		case float64:
			if d < 1 || d > 5 {
				t.Errorf("zone %d danger = %v, want 1 to 5", f.ID, d)
			}
		default:
			t.Errorf("zone %d danger = %v", f.ID, d)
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
