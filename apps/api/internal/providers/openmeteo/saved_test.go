package openmeteo

import (
	"strings"
	"testing"
	"time"
)

func TestForecastKeyPrefixStartsTheKeyTheCacheSavesUnder(t *testing.T) {
	point := RoundPoint(37.8986, -107.7123)
	for _, elevation := range []float64{3000, 3500} {
		key := forecastKey(37.8986, -107.7123, elevation, 14, "America/Denver").storeKey(forecastAnswer)
		if !strings.HasPrefix(key, point.ForecastKeyPrefix()) {
			t.Errorf("key %q doesn't start with %q", key, point.ForecastKeyPrefix())
		}
	}
	if got, want := point.ForecastKeyPrefix(), "v1|forecast|lat=3790|lon=-10771|"; got != want {
		t.Errorf("prefix = %q, want %q; answers saved before this change would not be read", got, want)
	}
	conditions := conditionsKey(37.8986, -107.7123, 3000, 14, "America/Denver").storeKey("conditions")
	if strings.HasPrefix(conditions, point.ForecastKeyPrefix()) {
		t.Error("a conditions answer must not count as a forecast")
	}
}

func TestDecodeForecast(t *testing.T) {
	fetched := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	good := `{"timezone":"America/Denver","hourly":{"time":["2026-12-30T00:00"]}}`
	resp, err := DecodeForecast(StoredAnswer{Body: []byte(good), FetchedAt: fetched})
	if err != nil || !resp.FetchedAt.Equal(fetched) {
		t.Fatalf("resp = %+v, err = %v", resp, err)
	}
	for _, body := range []string{"", "not json", "{}", `{"timezone":"America/Denver"}`, `{"hourly":{"time":["2026-12-30T00:00"]}}`} {
		if _, err := DecodeForecast(StoredAnswer{Body: []byte(body), FetchedAt: fetched}); err == nil {
			t.Errorf("body %q: want an error", body)
		}
	}
}
