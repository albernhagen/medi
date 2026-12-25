package openmeteo

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestForecastAPIResponse_NullIsNotZero(t *testing.T) {
	body := []byte(`{
		"hourly": {
			"time": ["2025-01-23T00:00", "2025-01-23T01:00", "2025-01-23T02:00"],
			"temperature_2m_ncep_nam_conus": [12.5, null, 0],
			"weather_code_ncep_nam_conus": [null, 0, 3]
		},
		"daily": {
			"time": ["2025-01-23"],
			"sunrise_ncep_nam_conus": [null]
		}
	}`)

	var r ForecastAPIResponse
	if err := json.Unmarshal(body, &r); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	temps := r.Hourly.Temperature2MNcepNamConus
	if len(temps) != 3 {
		t.Fatalf("temperature column has %d values, want 3", len(temps))
	}
	if temps[0] == nil || *temps[0] != 12.5 {
		t.Errorf("temperature[0] = %v, want 12.5", temps[0])
	}
	if temps[1] != nil {
		t.Errorf("temperature[1] = %v, want nil for a null", *temps[1])
	}
	if temps[2] == nil || *temps[2] != 0 {
		t.Errorf("temperature[2] = %v, want a real 0", temps[2])
	}

	codes := r.Hourly.WeatherCodeNcepNamConus
	if codes[0] != nil {
		t.Errorf("weather code[0] = %v, want nil for a null", *codes[0])
	}
	if codes[1] == nil || *codes[1] != 0 {
		t.Errorf("weather code[1] = %v, want a real 0", codes[1])
	}
	if r.Daily.SunriseNcepNamConus[0] != nil {
		t.Errorf("sunrise[0] = %q, want nil for a null", *r.Daily.SunriseNcepNamConus[0])
	}

	// A column Open-Meteo did not send stays nil.
	if r.Hourly.Temperature2MGemSeamless != nil {
		t.Errorf("absent GEM temperature column = %v, want nil", r.Hourly.Temperature2MGemSeamless)
	}
}

func TestClient_GetForecastRawKeepsNulls(t *testing.T) {
	const payload = `{"hourly":{"time":["2025-01-23T00:00"],"temperature_2m_ncep_nam_conus":[null]}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(payload))
	}))
	defer srv.Close()

	c := NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test")
	c.baseURL = srv.URL

	body, err := c.GetForecastRaw(1, 2, 3, 1, "GMT")
	if err != nil {
		t.Fatalf("GetForecastRaw: %v", err)
	}
	if string(body) != payload {
		t.Errorf("body = %s, want the response unchanged", body)
	}

	resp, err := c.GetForecast(1, 2, 3, 1, "GMT")
	if err != nil {
		t.Fatalf("GetForecast: %v", err)
	}
	if got := resp.Hourly.Temperature2MNcepNamConus; len(got) != 1 || got[0] != nil {
		t.Errorf("decoded NAM temperature = %v, want one nil", got)
	}
}
