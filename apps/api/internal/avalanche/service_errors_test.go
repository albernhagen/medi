package avalanche

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"

	"medi/internal/providers/nac"
)

func loadMapLayerSnapshot(t *testing.T) *nac.MapLayerResponse {
	t.Helper()
	data, err := os.ReadFile("testdata/nac_map_layer_response.json")
	if err != nil {
		t.Fatalf("read testdata: %v", err)
	}
	var mapLayer nac.MapLayerResponse
	if err := json.Unmarshal(data, &mapLayer); err != nil {
		t.Fatalf("unmarshal testdata: %v", err)
	}
	return &mapLayer
}

func TestAvalancheService_GetForecast_Errors(t *testing.T) {
	mapLayer := loadMapLayerSnapshot(t)

	tests := []struct {
		name     string
		lat, lon float64
		mapLayer *mockMapLayerProvider
		forecast *mockForecastProvider
		wantErr  string
	}{
		{
			name:     "map layer fails",
			lat:      39.11539,
			lon:      -107.65840,
			mapLayer: &mockMapLayerProvider{err: errors.New("upstream down")},
			forecast: &mockForecastProvider{},
			wantErr:  "failed to get map layer",
		},
		{
			name:     "no zone covers the point",
			lat:      0,
			lon:      0,
			mapLayer: &mockMapLayerProvider{response: mapLayer},
			forecast: &mockForecastProvider{},
			wantErr:  "no avalanche forecast zone found",
		},
		{
			name:     "forecast fails",
			lat:      39.11539,
			lon:      -107.65840,
			mapLayer: &mockMapLayerProvider{response: mapLayer},
			forecast: &mockForecastProvider{err: errors.New("upstream down")},
			wantErr:  "failed to get forecast",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := NewAvalancheServiceWithProviders(slog.New(slog.DiscardHandler), tt.mapLayer, tt.forecast)

			_, err := svc.GetForecast(tt.lat, tt.lon)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want one containing %q", err, tt.wantErr)
			}
		})
	}
}
