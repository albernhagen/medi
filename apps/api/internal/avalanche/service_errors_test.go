package avalanche

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"medi/internal/providers/nac"
	"os"
	"testing"
)

func loadMapLayerSnapshot(t *testing.T) *nac.MapLayerResponse {
	t.Helper()
	data, err := os.ReadFile("testdata/nac_map_layer_response.json")
	if err != nil {
		t.Fatalf("read map layer testdata: %v", err)
	}
	var mapLayer nac.MapLayerResponse
	if err := json.Unmarshal(data, &mapLayer); err != nil {
		t.Fatalf("unmarshal map layer: %v", err)
	}
	return &mapLayer
}

// countingForecastProvider records whether the service asked for a forecast.
type countingForecastProvider struct {
	calls int
	err   error
}

func (c *countingForecastProvider) GetForecast(centerId string, zoneId int) (*nac.ForecastResponse, error) {
	c.calls++
	return nil, c.err
}

func (c *countingForecastProvider) GetWarning(string, int, string) (*nac.WarningResponse, error) {
	return nil, c.err
}

func TestAvalancheService_GetForecast_MapLayerError(t *testing.T) {
	layerErr := errors.New("map layer down")
	fp := &countingForecastProvider{}
	svc := NewAvalancheServiceWithProviders(slog.New(slog.NewTextHandler(io.Discard, nil)),
		&mockMapLayerProvider{err: layerErr}, fp)

	_, err := svc.GetForecast(39.11539, -107.65840)
	if !errors.Is(err, layerErr) {
		t.Fatalf("error = %v, want it to wrap %v", err, layerErr)
	}
	if fp.calls != 0 {
		t.Errorf("forecast provider called %d times, want 0", fp.calls)
	}
}

func TestAvalancheService_GetForecast_NoZoneForPoint(t *testing.T) {
	fp := &countingForecastProvider{}
	svc := NewAvalancheServiceWithProviders(slog.New(slog.NewTextHandler(io.Discard, nil)),
		&mockMapLayerProvider{response: loadMapLayerSnapshot(t)}, fp)

	// Middle of the Atlantic Ocean: no avalanche forecast zone.
	_, err := svc.GetForecast(30.0, -40.0)
	if err == nil {
		t.Fatal("expected an error for a point outside every zone, got nil")
	}
	if fp.calls != 0 {
		t.Errorf("forecast provider called %d times, want 0", fp.calls)
	}
}

func TestAvalancheService_GetForecast_ForecastError(t *testing.T) {
	forecastErr := errors.New("forecast down")
	fp := &countingForecastProvider{err: forecastErr}
	svc := NewAvalancheServiceWithProviders(slog.New(slog.NewTextHandler(io.Discard, nil)),
		&mockMapLayerProvider{response: loadMapLayerSnapshot(t)}, fp)

	_, err := svc.GetForecast(39.11539, -107.65840)
	if !errors.Is(err, forecastErr) {
		t.Fatalf("error = %v, want it to wrap %v", err, forecastErr)
	}
	if fp.calls != 1 {
		t.Errorf("forecast provider called %d times, want 1", fp.calls)
	}
}
