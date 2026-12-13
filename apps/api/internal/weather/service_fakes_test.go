package weather

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"medi/internal/config"
	"medi/internal/providers/nws"
	"medi/internal/providers/openmeteo"
	"medi/internal/types"
)

// snapshotNow is a fixed clock inside the Open-Meteo snapshot in testdata (it starts at
// 2026-02-19T00:00 America/Denver), so mapping tests don't depend on the real time.
var snapshotNow = time.Date(2026, 2, 19, 19, 30, 0, 0, time.UTC) // 12:30 in Denver (UTC-7)

type fakeForecastProvider struct {
	resp *openmeteo.ForecastAPIResponse
	err  error

	gotTimezone     string
	gotForecastDays int
}

func (f *fakeForecastProvider) GetForecast(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) (*openmeteo.ForecastAPIResponse, error) {
	f.gotTimezone = timezone
	f.gotForecastDays = forecastDays
	return f.resp, f.err
}

type fakeDiscussionProvider struct {
	point    *nws.PointAPIResponse
	pointErr error
	afd      *nws.AFDAPIResponse
	afdErr   error

	gotLocationID string
}

func (f *fakeDiscussionProvider) GetPoint(latitude, longitude float64) (*nws.PointAPIResponse, error) {
	return f.point, f.pointErr
}

func (f *fakeDiscussionProvider) GetAreaForecastDiscussion(locationId string) (*nws.AFDAPIResponse, error) {
	f.gotLocationID = locationId
	return f.afd, f.afdErr
}

type fakeTimezoneService struct {
	tz  string
	err error
}

func (f fakeTimezoneService) GetTimezone(latitude, longitude float64) (string, error) {
	return f.tz, f.err
}

func loadForecastSnapshot(t *testing.T) *openmeteo.ForecastAPIResponse {
	t.Helper()
	data, err := os.ReadFile("testdata/openmeteo_forecast_response.json")
	if err != nil {
		t.Fatalf("read testdata: %v", err)
	}
	var resp openmeteo.ForecastAPIResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		t.Fatalf("unmarshal testdata: %v", err)
	}
	return &resp
}

func newTestWeatherService(fp ForecastProvider, dp ForecastDiscussionProvider, tz fakeTimezoneService) *weatherService {
	cfg := &config.Config{App: config.AppConfig{ForecastDays: 16}}
	svc := NewWeatherServiceWithProvider(fp, dp, tz, cfg, slog.New(slog.DiscardHandler)).(*weatherService)
	svc.now = func() time.Time { return snapshotNow }
	return svc
}

func aspenPoint() types.ForecastPoint {
	return types.ForecastPoint{Coordinates: types.NewCoords(39.11539, -107.6584)}
}

func TestMapForecastAPIResponseToForecast_CurrentConditionsUseGivenTime(t *testing.T) {
	forecast, err := mapForecastAPIResponseToForecast(aspenPoint(), ModelGfsSeamless, loadForecastSnapshot(t), snapshotNow)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !forecast.Timestamp.Equal(snapshotNow) {
		t.Errorf("Timestamp = %v, want %v", forecast.Timestamp, snapshotNow)
	}
	// 12:30 local picks the 12:00 hour (index 12) of the snapshot: 34.6°F for GFS.
	if got := forecast.CurrentConditions.Temperature[ModelGfsSeamless].Fahrenheit; got != 34.6 {
		t.Errorf("current GFS temperature = %v°F, want 34.6", got)
	}
	if got := len(forecast.DailyForecasts[0].HourlyForecasts); got != 24 {
		t.Errorf("first day has %d hourly forecasts, want 24", got)
	}
}

func TestWeatherService_GetForecast(t *testing.T) {
	fp := &fakeForecastProvider{resp: loadForecastSnapshot(t)}
	svc := newTestWeatherService(fp, &fakeDiscussionProvider{}, fakeTimezoneService{tz: "America/Denver"})

	forecast, err := svc.GetForecast(aspenPoint())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if fp.gotTimezone != "America/Denver" {
		t.Errorf("provider got timezone %q, want America/Denver", fp.gotTimezone)
	}
	if fp.gotForecastDays != 16 {
		t.Errorf("provider got forecastDays %d, want 16", fp.gotForecastDays)
	}
	if forecast.PrimaryModel != ModelGfsSeamless {
		t.Errorf("PrimaryModel = %q, want %q", forecast.PrimaryModel, ModelGfsSeamless)
	}
	if !forecast.Timestamp.Equal(snapshotNow) {
		t.Errorf("Timestamp = %v, want the injected clock %v", forecast.Timestamp, snapshotNow)
	}
}

func TestWeatherService_GetForecast_Errors(t *testing.T) {
	tests := []struct {
		name        string
		tz          fakeTimezoneService
		providerErr error
		wantErr     string
	}{
		{
			name:    "timezone lookup fails",
			tz:      fakeTimezoneService{err: errors.New("no zone")},
			wantErr: "failed to determine timezone",
		},
		{
			name:        "forecast provider fails",
			tz:          fakeTimezoneService{tz: "America/Denver"},
			providerErr: errors.New("upstream down"),
			wantErr:     "failed to get forecast",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fp := &fakeForecastProvider{err: tt.providerErr}
			svc := newTestWeatherService(fp, &fakeDiscussionProvider{}, tt.tz)

			_, err := svc.GetForecast(aspenPoint())
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want one containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestWeatherService_GetForecastDiscussion(t *testing.T) {
	point := &nws.PointAPIResponse{}
	point.Properties.Cwa = "GJT"
	dp := &fakeDiscussionProvider{point: point, afd: &nws.AFDAPIResponse{ProductText: "discussion text"}}
	svc := newTestWeatherService(&fakeForecastProvider{}, dp, fakeTimezoneService{})

	text, err := svc.GetForecastDiscussion(aspenPoint())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if text != "discussion text" {
		t.Errorf("text = %q, want %q", text, "discussion text")
	}
	if dp.gotLocationID != "GJT" {
		t.Errorf("AFD requested for %q, want the point's office GJT", dp.gotLocationID)
	}
}

func TestWeatherService_GetForecastDiscussion_Errors(t *testing.T) {
	point := &nws.PointAPIResponse{}
	point.Properties.Cwa = "GJT"

	tests := []struct {
		name    string
		dp      *fakeDiscussionProvider
		wantErr string
	}{
		{
			name:    "point lookup fails",
			dp:      &fakeDiscussionProvider{pointErr: errors.New("boom")},
			wantErr: "failed to get NWS point data",
		},
		{
			name:    "discussion lookup fails",
			dp:      &fakeDiscussionProvider{point: point, afdErr: errors.New("boom")},
			wantErr: "failed to get NWS area forecast discussion",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := newTestWeatherService(&fakeForecastProvider{}, tt.dp, fakeTimezoneService{})

			_, err := svc.GetForecastDiscussion(aspenPoint())
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want one containing %q", err, tt.wantErr)
			}
		})
	}
}
