package weather

import (
	"testing"

	"medi/internal/types"
)

// modelSnow is one model's day: its snow, the snow ratio that made it and its rain, in inches.
type modelSnow struct {
	model       string
	snow, ratio float64
	rain        float64
	partial     bool
	noSplit     bool
}

// snowDay is a day of 24 hours with each model's snow and water spread evenly over them.
func snowDay(models ...modelSnow) *DailyForecast {
	d := &DailyForecast{TotalSnowfall: ModelValues[types.Precipitation]{}, PartialDay: ModelValues[bool]{}}
	for range 24 {
		d.HourlyForecasts = append(d.HourlyForecasts, HourlyForecast{
			SnowWater: ModelValues[types.Precipitation]{}, RainWater: ModelValues[types.Precipitation]{}})
	}
	for _, m := range models {
		d.TotalSnowfall[m.model] = types.NewPrecipitationFromInches(m.snow)
		d.PartialDay[m.model] = m.partial
		for i := range d.HourlyForecasts {
			if m.noSplit {
				continue
			}
			d.HourlyForecasts[i].SnowWater[m.model] = types.NewPrecipitationFromInches(m.snow / m.ratio / 24)
			d.HourlyForecasts[i].RainWater[m.model] = types.NewPrecipitationFromInches(m.rain / 24)
		}
	}
	return d
}

func TestSnowTypeNamesTheSnowByItsRatio(t *testing.T) {
	for _, c := range []struct {
		ratio float64
		want  string
	}{{5, "Wet"}, {7.9, "Wet"}, {8, "Dense"}, {10.9, "Dense"}, {11, "Average"}, {14.9, "Average"},
		{15, "Light"}, {19.9, "Light"}, {20, "Very light"}, {25, "Very light"}} {
		for _, snow := range []float64{0.5, 3.3, 11} {
			if got := snowDay(modelSnow{model: ModelGfsSeamless, snow: snow, ratio: c.ratio}).SnowType(); got != c.want {
				t.Errorf("%v in at %v to 1 is %q, want %q", snow, c.ratio, got, c.want)
			}
		}
	}
}

func TestSnowTypeGivenRainOrLittleSnowOrMissingWater(t *testing.T) {
	gfs := func(m modelSnow) modelSnow { m.model = ModelGfsSeamless; return m }
	for _, c := range []struct {
		name   string
		models []modelSnow
		want   string
	}{
		{"no models", nil, ""},
		{"under half an inch", []modelSnow{gfs(modelSnow{snow: 0.49, ratio: 12})}, ""},
		{"snow with rain", []modelSnow{gfs(modelSnow{snow: 4, ratio: 9, rain: 0.3})}, "Rain and snow"},
		{"a little snow with rain", []modelSnow{gfs(modelSnow{snow: 0.4, ratio: 8, rain: 0.02})}, "Rain and snow"},
		{"rain and no snow", []modelSnow{gfs(modelSnow{snow: 0.2, ratio: 8, rain: 0.6})}, "Rain"},
		{"one model of three with rain", []modelSnow{gfs(modelSnow{snow: 4, ratio: 10, rain: 0.2}),
			{model: ModelEcmwIfs, snow: 4, ratio: 10}, {model: ModelGemSeamless, snow: 4, ratio: 10}}, "Dense"},
		{"no split", []modelSnow{gfs(modelSnow{snow: 4, noSplit: true})}, ""},
		// 8 in of average snow over 0.5 in of water, not the average of 8 to 1 and 24 to 1.
		{"average snow over average water", []modelSnow{gfs(modelSnow{snow: 4, ratio: 8}), {model: ModelEcmwIfs, snow: 12, ratio: 24}}, "Light"},
		{"partial and AIGFS left out", []modelSnow{gfs(modelSnow{snow: 4, ratio: 10}),
			{model: ModelEcmwIfs, snow: 40, ratio: 25, partial: true}, {model: ModelNcepAigfs025, snow: 40, ratio: 25}}, "Dense"},
	} {
		if got := snowDay(c.models...).SnowType(); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
