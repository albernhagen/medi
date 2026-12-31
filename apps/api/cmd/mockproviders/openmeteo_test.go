package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"medi/internal/providers/openmeteo"
	"medi/internal/weather"
)

func TestEverySeededAreaHasUpperAirForItsSnowRatios(t *testing.T) {
	mustNotMissAny(t)
	var logs bytes.Buffer
	// The production cache, which adds the upper air to each forecast and only logs when that call fails.
	forecasts := weather.NewForecastCache(testConfig, slog.New(slog.NewTextHandler(&logs, nil)), budget(), nil)
	for _, area := range seeded {
		forecast, err := forecasts.GetForecast(area.lat, area.lon, 3000, 14, "America/Denver")
		if err != nil {
			t.Fatalf("%s: %v", area.name, err)
		}
		if forecast.UpperAir == nil {
			t.Errorf("%s: the forecast has no upper air", area.name)
			continue
		}
		// The snow ratio matches the two answers' hours by their time.
		if got, want := strings.Join(forecast.UpperAir.Hourly.Time, ","), strings.Join(forecast.Hourly.Time, ","); got != want {
			t.Errorf("%s: the upper air's hours are not the forecast's", area.name)
		}
		for _, level := range openmeteo.UpperAirLevels {
			temperature, wind := forecast.UpperAir.Level(level)
			for name, column := range map[string][]*float64{"temperature": temperature, "wind speed": wind} {
				if len(column) != len(forecast.Hourly.Time) {
					t.Errorf("%s: %d hPa %s has %d hours", area.name, level, name, len(column))
					continue
				}
				for hour, value := range column {
					if value == nil {
						t.Errorf("%s: %d hPa %s is empty at hour %d", area.name, level, name, hour)
						break
					}
				}
			}
		}
		// Higher air is colder and windier.
		low, lowWind := forecast.UpperAir.Level(850)
		high, highWind := forecast.UpperAir.Level(650)
		if len(low) > 0 && len(high) > 0 && len(lowWind) > 0 && len(highWind) > 0 &&
			(*high[0] >= *low[0] || *highWind[0] <= *lowWind[0]) {
			t.Errorf("%s: 650 hPa %v°F %v mph, 850 hPa %v°F %v mph", area.name, *high[0], *highWind[0], *low[0], *lowWind[0])
		}
	}
	if strings.Contains(logs.String(), "no upper air") {
		t.Errorf("the log says the upper air is missing:\n%s", logs.String())
	}
}
