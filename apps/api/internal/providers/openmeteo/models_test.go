package openmeteo

import (
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestForecastAPIResponse_NullIsNotZero(t *testing.T) {
	body := []byte(`{
		"hourly": {
			"time": ["2025-01-23T00:00", "2025-01-23T01:00", "2025-01-23T02:00"],
			"temperature_2m_ncep_nbm_conus": [12.5, null, 0],
			"wind_direction_10m_ncep_nbm_conus": [null, 0, 3]
		}
	}`)

	var r ForecastAPIResponse
	if err := json.Unmarshal(body, &r); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	temps := r.Hourly.Temperature2MNcepNbmConus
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

	directions := r.Hourly.WindDirection10MNcepNbmConus
	if directions[0] != nil {
		t.Errorf("wind direction[0] = %v, want nil for a null", *directions[0])
	}
	if directions[1] == nil || *directions[1] != 0 {
		t.Errorf("wind direction[1] = %v, want a real 0", directions[1])
	}

	// A column Open-Meteo did not send stays nil.
	if r.Hourly.Temperature2MGemSeamless != nil {
		t.Errorf("absent GEM temperature column = %v, want nil", r.Hourly.Temperature2MGemSeamless)
	}
}

func TestClient_GetForecastRawKeepsNulls(t *testing.T) {
	const payload = `{"hourly":{"time":["2025-01-23T00:00"],"temperature_2m_ncep_nbm_conus":[null]}}`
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
	if got := resp.Hourly.Temperature2MNcepNbmConus; len(got) != 1 || got[0] != nil {
		t.Errorf("decoded NBM temperature = %v, want one nil", got)
	}
}

// queryOf records the query of the one request a test client makes.
func queryOf(t *testing.T, call func(c *Client)) url.Values {
	t.Helper()
	var got url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Query()
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c := NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test")
	c.baseURL = srv.URL
	call(c)
	return got
}

func TestClient_ForecastRequestAsksForEightModelsTenVariablesAndCostsEight(t *testing.T) {
	q := queryOf(t, func(c *Client) { _, _ = c.GetForecastRaw(1, 2, 3, 14, "GMT") })
	wantModels := "ncep_nbm_conus,ecmwf_ifs,ecmwf_aifs025_single,gfs_seamless,ncep_aigfs025,gem_seamless,icon_seamless,ncep_rrfs_conus"
	if got := q.Get("models"); got != wantModels {
		t.Errorf("models = %q, want %q", got, wantModels)
	}
	wantHourly := "temperature_2m,precipitation,rain,snowfall,wind_speed_10m,wind_direction_10m,wind_gusts_10m,freezing_level_height,cloud_cover,snow_depth"
	if got := q.Get("hourly"); got != wantHourly {
		t.Errorf("hourly = %q, want %q", got, wantHourly)
	}
	if q.Has("daily") {
		t.Errorf("daily = %q, want none", q.Get("daily"))
	}
	if got := q.Get("forecast_days"); got != "14" {
		t.Errorf("forecast_days = %q, want 14", got)
	}
	if got := ForecastRequestCost(14); math.Abs(got-8.0) > 1e-9 {
		t.Errorf("ForecastRequestCost(14) = %v, want 8.0", got)
	}
}

func TestClient_ConditionsRequestHasNoModelsAndCostsOnePointOne(t *testing.T) {
	q := queryOf(t, func(c *Client) { _, _ = c.GetConditionsRaw(1, 2, 3, 14, "GMT") })
	if q.Has("models") {
		t.Errorf("models = %q, want none: Open-Meteo's best match", q.Get("models"))
	}
	wantHourly := "apparent_temperature,relative_humidity_2m,precipitation_probability,cloud_cover_low,cloud_cover_mid,cloud_cover_high,visibility,weather_code,is_day"
	if got := q.Get("hourly"); got != wantHourly {
		t.Errorf("hourly = %q, want %q", got, wantHourly)
	}
	if got := q.Get("daily"); got != "sunrise,sunset" {
		t.Errorf("daily = %q, want sunrise,sunset", got)
	}
	if got := ConditionsRequestCost(14); math.Abs(got-1.1) > 1e-9 {
		t.Errorf("ConditionsRequestCost(14) = %v, want 1.1", got)
	}
}

func TestClient_SnowWindRequestKeepsTheDashboardsFiveModels(t *testing.T) {
	q := queryOf(t, func(c *Client) { _, _ = c.GetSnowWindRaw(1, 2, 3, "GMT") })
	models := strings.Split(q.Get("models"), ",")
	if len(models) != 5 || strings.Contains(q.Get("models"), "aigfs") {
		t.Errorf("models = %v, want the dashboard's five", models)
	}
	if got := SnowWindRequestCost(); got != 2 {
		t.Errorf("SnowWindRequestCost() = %v, want 2", got)
	}
}
