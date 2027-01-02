//go:build integration

package snapshot

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"medi/internal/livetest"
	"medi/internal/providers/httpclient"
	"medi/internal/providers/nac"
	"medi/internal/providers/nws"
	"medi/internal/providers/openmeteo"
	"medi/internal/providers/openstreetmap"
	"medi/internal/providers/usgs"
)

func TestMain(m *testing.M) { livetest.Main(m) }

const (
	aspenLat = 39.11539
	aspenLon = -107.65840
)

// repoRoot returns the path to the Go module root (where go.mod lives).
func repoRoot() string {
	_, filename, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(filename), "..", "..")
}

// saveJSON marshals v as indented JSON and writes it to path, creating
// directories as needed.
func saveJSON(t *testing.T, path string, v any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	t.Logf("saved %s (%d bytes)", path, len(data))
}

// saveRawJSON fetches a URL and saves the raw JSON response to path.
// This preserves the exact API response without any marshal/unmarshal
// round-trip issues (e.g., for types with custom UnmarshalJSON).
func saveRawJSON(t *testing.T, path string, url string) []byte {
	t.Helper()
	resp, err := httpclient.New("medi-integration-test").Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("GET %s returned %d: %s", url, resp.StatusCode, string(body))
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return writeRawJSON(t, path, data)
}

// writeRawJSON re-indents a raw JSON body for readability and writes it to path. Values, including nulls,
// are kept as the API sent them. A body that isn't JSON, such as an error page sent with status 200, fails
// and leaves the sample as it was.
func writeRawJSON(t *testing.T, path string, data []byte) []byte {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	data, err := json.MarshalIndent(json.RawMessage(data), "", "  ")
	if err != nil {
		t.Fatalf("the answer for %s is not JSON: %v", filepath.Base(path), err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	t.Logf("saved %s (%d bytes)", path, len(data))
	return data
}

// ensembleFixtureHours keeps 2 full local days and 3 hours of the third, so the fixture has a day the
// ensemble doesn't fully cover.
const ensembleFixtureHours = 51

// trimHourly cuts every array under "hourly" to its first n entries, keeping the values as sent.
func trimHourly(t *testing.T, body []byte, n int) []byte {
	t.Helper()
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatalf("decode ensemble: %v", err)
	}
	var hourly map[string][]json.RawMessage
	if err := json.Unmarshal(doc["hourly"], &hourly); err != nil {
		t.Fatalf("decode ensemble hourly: %v", err)
	}
	for k, v := range hourly {
		if len(v) > n {
			hourly[k] = v[:n]
		}
	}
	trimmed, err := json.Marshal(hourly)
	if err != nil {
		t.Fatalf("encode ensemble hourly: %v", err)
	}
	doc["hourly"] = trimmed
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("encode ensemble: %v", err)
	}
	return out
}

func TestCaptureSnapshots(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	}))
	root := repoRoot()

	// --- OpenMeteo forecast (save raw: decoding turns a null into 0 for some fields and would hide missing values) ---
	t.Run("openmeteo_forecast", func(t *testing.T) {
		client := openmeteo.NewClient(logger, "medi-integration-test")
		body, err := client.GetForecastRaw(aspenLat, aspenLon, 2743.5*0.3048, 16, "America/Denver")
		if err != nil {
			t.Fatalf("openmeteo GetForecastRaw: %v", err)
		}
		writeRawJSON(t, filepath.Join(root, "internal/weather/testdata/openmeteo_forecast_response.json"), body)
	})

	// --- OpenMeteo ensembles, both requests, trimmed to the first ensembleFixtureHours hours to keep the fixtures small ---
	t.Run("openmeteo_ensemble", func(t *testing.T) {
		client := openmeteo.NewClient(logger, "medi-integration-test")
		files := map[string]openmeteo.EnsembleRequest{
			"openmeteo_ensemble_response.json":               openmeteo.EnsembleWithGusts,
			"openmeteo_ensemble_without_gusts_response.json": openmeteo.EnsembleWithoutGusts,
		}
		for name, request := range files {
			body, err := client.GetEnsembleRaw(request, 39.12, -107.66, 3145, openmeteo.EnsembleForecastDays, "America/Denver")
			if err != nil {
				t.Fatalf("openmeteo GetEnsembleRaw %s: %v", request.Name, err)
			}
			writeRawJSON(t, filepath.Join(root, "internal/weather/testdata", name), trimHourly(t, body, ensembleFixtureHours))
		}
	})

	// --- NAC map layer (save raw to preserve geometry coordinates) ---
	var nacMap nac.MapLayerResponse
	var nacZone *nac.MapLayerFeature
	t.Run("nac_map_layer", func(t *testing.T) {
		path := filepath.Join(root, "internal/avalanche/testdata/nac_map_layer_response.json")
		rawData := saveRawJSON(t, path, "https://api.avalanche.org/v2/public/products/map-layer")

		// Parse it to find the zone for subsequent steps
		if err := json.Unmarshal(rawData, &nacMap); err != nil {
			t.Fatalf("unmarshal map layer: %v", err)
		}
		nacZone = nac.FindZone(aspenLat, aspenLon, &nacMap)
		if nacZone == nil {
			t.Fatal("no NAC zone found for Aspen coordinates")
		}
		t.Logf("found zone: id=%d name=%s center=%s", nacZone.Id, nacZone.Properties.Name, nacZone.Properties.CenterId)
	})

	// --- NAC forecast (save raw to preserve json.RawMessage fields) ---
	t.Run("nac_forecast", func(t *testing.T) {
		if nacZone == nil {
			t.Skip("no zone found in previous step")
		}
		url := fmt.Sprintf("https://api.avalanche.org/v2/public/product?type=forecast&center_id=%s&zone_id=%d",
			nacZone.Properties.CenterId, nacZone.Id)
		saveRawJSON(t, filepath.Join(root, "internal/avalanche/testdata/nac_forecast_response.json"), url)
	})

	// --- NAC avalanche warning, watch or bulletin of the first zone that has one. Most days none has, and the
	// sample is left as it is.
	t.Run("nac_warning", func(t *testing.T) {
		for _, zone := range nacMap.Features {
			product := zone.Properties.Warning.Product
			if product == "" {
				continue
			}
			t.Logf("%s has a %q in effect", zone.Properties.Name, product)
			q := url.Values{"type": {product}, "center_id": {zone.Properties.CenterId}, "zone_id": {strconv.Itoa(zone.Id)}}
			saveRawJSON(t, filepath.Join(root, "internal/avalanche/testdata/nac_warning_response.json"),
				"https://api.avalanche.org/v2/public/product?"+q.Encode())
			return
		}
		t.Skip("no zone has a warning in effect")
	})

	// --- NAC product list and one product by its ID, Colorado's of the last week, for the avalanche history
	// (MEDI-674). The README beside the files says what to change after a recording.
	t.Run("nac_products", func(t *testing.T) {
		dir := filepath.Join(root, "internal/avalanchehistory/sources/samples")
		now := time.Now().UTC()
		data := saveRawJSON(t, filepath.Join(dir, "nac_products_CAIC.json"),
			fmt.Sprintf("https://api.avalanche.org/v2/public/products?avalanche_center_id=CAIC&date_start=%s&date_end=%s",
				now.AddDate(0, 0, -7).Format(time.DateOnly), now.Format(time.DateOnly)))
		var products []nac.Product
		if err := json.Unmarshal(data, &products); err != nil {
			t.Fatalf("unmarshal products: %v", err)
		}
		for _, p := range products {
			if p.ProductType == "forecast" {
				saveRawJSON(t, filepath.Join(dir, fmt.Sprintf("nac_product_%d.json", p.Id)),
					fmt.Sprintf("https://api.avalanche.org/v2/public/product/%d", p.Id))
				return
			}
		}
		t.Fatal("the last week has no forecast")
	})

	// --- Avalanche Canada forecast areas (outlines) and forecast products (danger ratings), for the
	// zones route's Canadian zones (MEDI-352). Saved raw: the adapter and the zones tests read them. Both
	// paths answered 200 with these layouts when the samples were recorded on 2026-12-29.
	t.Run("avcan_areas", func(t *testing.T) {
		saveRawJSON(t, filepath.Join(root, "internal/avalanche/testdata/avcan_areas_response.json"),
			"https://api.avalanche.ca/forecasts/en/areas")
	})
	t.Run("avcan_products", func(t *testing.T) {
		saveRawJSON(t, filepath.Join(root, "internal/avalanche/testdata/avcan_products_response.json"),
			"https://api.avalanche.ca/forecasts/en/products")
	})

	// --- Photon place search, the request in search_red_mountain_pass_request.json ---
	t.Run("photon_search", func(t *testing.T) {
		q := url.Values{"q": {"red mountain pass"}, "limit": {"20"}, "lang": {"en"}, "bbox": {"-180,14,-50,84"}}
		saveRawJSON(t, filepath.Join(root, "internal/providers/photon/testdata/search_red_mountain_pass.json"),
			"https://photon.komoot.io/api/?"+q.Encode())
	})

	// --- USGS elevation ---
	t.Run("usgs_elevation", func(t *testing.T) {
		client := usgs.NewClient(logger, "medi-integration-test")
		resp, err := client.GetElevationPoint(aspenLat, aspenLon)
		if err != nil {
			t.Fatalf("usgs GetElevationPoint: %v", err)
		}
		saveJSON(t, filepath.Join(root, "internal/location/testdata/usgs_elevation_response.json"), resp)
	})

	// --- OpenStreetMap reverse geocode ---
	t.Run("openstreetmap_lookup", func(t *testing.T) {
		client := openstreetmap.NewClient(logger, "medi-integration-test")
		resp, err := client.Lookup(aspenLat, aspenLon)
		if err != nil {
			t.Fatalf("openstreetmap Lookup: %v", err)
		}
		saveJSON(t, filepath.Join(root, "internal/location/testdata/openstreetmap_lookup_response.json"), resp)
	})

	// --- NWS point ---
	var cwa string
	t.Run("nws_point", func(t *testing.T) {
		client := nws.NewClient(logger, "medi-integration-test")
		resp, err := client.GetPoint(aspenLat, aspenLon)
		if err != nil {
			t.Fatalf("nws GetPoint: %v", err)
		}
		saveJSON(t, filepath.Join(root, "internal/weather/testdata/nws_point_response.json"), resp)
		cwa = resp.Properties.Cwa
		t.Logf("CWA: %s", cwa)
	})

	// --- NWS area forecast discussion ---
	t.Run("nws_afd", func(t *testing.T) {
		if cwa == "" {
			t.Skip("no CWA found in previous step")
		}
		client := nws.NewClient(logger, "medi-integration-test")
		resp, err := client.GetAreaForecastDiscussion(cwa)
		if err != nil {
			t.Fatalf("nws GetAreaForecastDiscussion: %v", err)
		}
		saveJSON(t, filepath.Join(root, "internal/weather/testdata/nws_afd_response.json"), resp)
	})
}
