package weather

import (
	"encoding/json"
	"math"
	"os"
	"testing"
	"time"

	"medi/internal/providers/openmeteo"
	"medi/internal/types"
)

func TestDailyWaterAndSnowMatchesTheForecastPageOnWholeDays(t *testing.T) {
	raw, err := os.ReadFile("testdata/openmeteo_forecast_response.json")
	if err != nil {
		t.Fatal(err)
	}
	var resp openmeteo.ForecastAPIResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	page, err := mapForecastAPIResponseToForecast(types.ForecastPoint{}, ModelGfsSeamless, &resp, time.Date(2026, 2, 19, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	days := DailyWaterAndSnow(&resp)
	if len(days) != 16 || days[0].Date != "2026-02-19" || days[15].Date != "2026-03-06" {
		t.Fatalf("got %d days: %+v", len(days), days)
	}
	for i, day := range days {
		for model, inches := range day.Water {
			if want := page.DailyForecasts[i].TotalPrecipitation[model].Inches; math.Abs(inches-want) > 1e-9 {
				t.Errorf("%s %s water = %v, the page shows %v", day.Date, model, inches, want)
			}
		}
		for model, inches := range day.Snow {
			if want := page.DailyForecasts[i].TotalSnowfall[model].Inches; math.Abs(inches-want) > 1e-9 {
				t.Errorf("%s %s snow = %v, the page shows %v", day.Date, model, inches, want)
			}
		}
	}
	// GEM's values stop 8 hours into day 10, so day 9 is its last whole one. GFS has every hour.
	if _, ok := days[9].Water[ModelGemSeamless]; !ok {
		t.Error("GEM has every hour of day 9")
	}
	for _, i := range []int{10, 11} {
		if v, ok := days[i].Water[ModelGemSeamless]; ok {
			t.Errorf("GEM day %d = %v, want none", i, v)
		}
		if v, ok := days[i].Snow[ModelGemSeamless]; ok {
			t.Errorf("GEM day %d snow = %v, want none", i, v)
		}
	}
	if _, ok := days[15].Water[ModelGfsSeamless]; !ok {
		t.Error("GFS has every hour of day 15")
	}
}

func TestDailyWaterAndSnowSplitsTheSnowWater(t *testing.T) {
	resp := &openmeteo.ForecastAPIResponse{Timezone: "America/Denver"}
	for i := range 48 {
		resp.Hourly.Time = append(resp.Hourly.Time, time.Date(2026, 12, 30, i, 0, 0, 0, time.UTC).Format("2006-01-02T15:04"))
	}
	resp.Hourly.PrecipitationGfsSeamless = constant(48, 0.2)
	resp.Hourly.SnowfallGfsSeamless = constant(47, 0.7) // half the water, at Open-Meteo's 7 to 1; the last hour is missing
	resp.Hourly.PrecipitationNcepNbmConus = constant(48, 0.2)
	resp.Hourly.RainNcepNbmConus = constant(48, 0.05)
	days := DailyWaterAndSnow(resp)
	if len(days) != 2 || !near(days[0].SnowWater[ModelGfsSeamless], 2.4) || !near(days[0].SnowWater[ModelNcepNbmConus], 3.6) {
		t.Fatalf("days = %+v, want 2.4 inches of snow water from GFS and 3.6 from NBM", days)
	}
	if v, ok := days[1].SnowWater[ModelGfsSeamless]; ok {
		t.Errorf("a day with an hour missing has %v, want none", v)
	}
}

func TestWeatherOnReadsTheRecordedForecast(t *testing.T) {
	raw, err := os.ReadFile("testdata/openmeteo_forecast_response.json")
	if err != nil {
		t.Fatal(err)
	}
	var resp openmeteo.ForecastAPIResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	got := WeatherOn(&resp, "2026-02-19")
	if len(got) != len(AllModels) {
		t.Errorf("%d models, want all %d", len(got), len(AllModels))
	}
	gfs := got[ModelGfsSeamless]
	nearPtr(t, "GFS gust", gfs.GustMph, 28)
	nearPtr(t, "GFS mean wind", gfs.WindMph, 243.8/24)
	nearPtr(t, "GFS low", gfs.LowF, 23.1)
	nearPtr(t, "GFS high", gfs.HighF, 36.9)
	nearPtr(t, "GFS rain", gfs.RainIn, 0.0029333333) // from the few hours the models' median is over 32°F
	nearPtr(t, "GFS lowest freezing level", gfs.FreezingLowFt, 229.659)
	nearPtr(t, "GFS highest freezing level", gfs.FreezingHighFt, 4133.858)
	if gfs.WindFromDeg == nil || *gfs.WindFromDeg != 274 {
		t.Errorf("GFS direction = %v, want 274", gfs.WindFromDeg)
	}
	// ECMWF sends no freezing level. AIFS sends no gusts either: its direction is at its strongest wind.
	ecmwf := got[ModelEcmwIfs]
	nearPtr(t, "ECMWF gust", ecmwf.GustMph, 32.9)
	if ecmwf.FreezingLowFt != nil || ecmwf.FreezingHighFt != nil {
		t.Errorf("ECMWF freezing level = %v to %v, want none", ecmwf.FreezingLowFt, ecmwf.FreezingHighFt)
	}
	aifs := got[ModelEcmwfAifs025Single]
	nearPtr(t, "AIFS mean wind", aifs.WindMph, 3.1)
	if aifs.GustMph != nil {
		t.Errorf("AIFS gust = %v, want none", *aifs.GustMph)
	}
	if aifs.WindFromDeg == nil || *aifs.WindFromDeg != 234 {
		t.Errorf("AIFS direction = %v, want 234", aifs.WindFromDeg)
	}
	// ICON's values stop 6 hours into 2026-02-26, so nothing can be worked out for it.
	if w, ok := WeatherOn(&resp, "2026-02-26")[ModelIconSeamless]; ok {
		t.Errorf("ICON on its part day = %+v, want none", w)
	}
}

// Each column with one hour missing takes away only the values worked out from it.
func TestWeatherOnLeavesOutWhatAPartColumnFeeds(t *testing.T) {
	const day = "2026-12-30"
	whole := func() *openmeteo.ForecastAPIResponse {
		resp := &openmeteo.ForecastAPIResponse{Timezone: "America/Denver"}
		h := &resp.Hourly
		for i := range 24 {
			h.Time = append(h.Time, time.Date(2026, 12, 30, i, 0, 0, 0, time.UTC).Format("2006-01-02T15:04"))
			deg := i * 10
			h.WindDirection10MGfsSeamless = append(h.WindDirection10MGfsSeamless, &deg)
		}
		h.WindGusts10MGfsSeamless, h.WindSpeed10MGfsSeamless = constant(24, 20), constant(24, 10)
		*h.WindGusts10MGfsSeamless[5], *h.WindSpeed10MGfsSeamless[7] = 50, 34
		h.Temperature2MGfsSeamless = constant(24, 35)
		h.PrecipitationGfsSeamless, h.SnowfallGfsSeamless = constant(24, 0.2), constant(24, 0.7) // half rain at 35°F
		h.FreezingLevelHeightGfsSeamless = constant(24, 9000)
		return resp
	}
	f := func(v float64) *float64 { return &v }
	d := func(v int) *int { return &v }
	full := func() DayWeather {
		return DayWeather{GustMph: f(50), WindMph: f(11), WindFromDeg: d(50), LowF: f(35), HighF: f(35), RainIn: f(2.4),
			FreezingLowFt: f(9000), FreezingHighFt: f(9000)}
	}
	cases := map[string]struct {
		cut  func(*openmeteo.ForecastAPIResponse)
		want func(*DayWeather)
	}{
		"nothing missing": {func(*openmeteo.ForecastAPIResponse) {}, func(*DayWeather) {}},
		"gusts": {func(r *openmeteo.ForecastAPIResponse) { r.Hourly.WindGusts10MGfsSeamless[5] = nil },
			func(w *DayWeather) { w.GustMph, w.WindFromDeg = nil, d(70) }}, // the strongest wind's hour
		"wind speed":  {func(r *openmeteo.ForecastAPIResponse) { r.Hourly.WindSpeed10MGfsSeamless[0] = nil }, func(w *DayWeather) { w.WindMph = nil }},
		"direction":   {func(r *openmeteo.ForecastAPIResponse) { r.Hourly.WindDirection10MGfsSeamless[0] = nil }, func(w *DayWeather) { w.WindFromDeg = nil }},
		"temperature": {func(r *openmeteo.ForecastAPIResponse) { r.Hourly.Temperature2MGfsSeamless[23] = nil }, func(w *DayWeather) { w.LowF, w.HighF = nil, nil }},
		"water":       {func(r *openmeteo.ForecastAPIResponse) { r.Hourly.PrecipitationGfsSeamless[23] = nil }, func(w *DayWeather) { w.RainIn = nil }},
		"a short column": {func(r *openmeteo.ForecastAPIResponse) {
			r.Hourly.FreezingLevelHeightGfsSeamless = r.Hourly.FreezingLevelHeightGfsSeamless[:20]
		}, func(w *DayWeather) { w.FreezingLowFt, w.FreezingHighFt = nil, nil }},
	}
	// To six decimals: a sum of 24 hours is a rounding error off.
	shown := func(w DayWeather) string {
		for _, p := range []*float64{w.GustMph, w.WindMph, w.LowF, w.HighF, w.RainIn, w.FreezingLowFt, w.FreezingHighFt} {
			if p != nil {
				*p = math.Round(*p*1e6) / 1e6
			}
		}
		raw, err := json.Marshal(w)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resp, want := whole(), full()
			tc.cut(resp)
			tc.want(&want)
			got := WeatherOn(resp, day)
			if g, w := shown(got[ModelGfsSeamless]), shown(want); g != w {
				t.Errorf("got  %s\nwant %s", g, w)
			}
			if len(got) != 1 {
				t.Errorf("%d models, want only the one with values", len(got))
			}
		})
	}
	if got := WeatherOn(whole(), "2026-12-31"); len(got) != 0 {
		t.Errorf("a date the answer lacks gave %+v", got)
	}
}
