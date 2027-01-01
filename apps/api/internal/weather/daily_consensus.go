package weather

import (
	"math"
	"time"

	"medi/internal/types"
)

// The forecast page's own numbers across models, for Claude's get_forecast (MEDI-832, ADR-0365). The page works
// them out in the browser, from the same Forecast: its day cards (apps/web/app/forecast/day-strip.ts), its
// terrain-adjusted total (terrain-adjustment.ts) and its charts (toHourly in forecast.ts). Change a rule there
// and here together.

// ConsensusValue is one value across the models in consensus that have it.
type ConsensusValue struct {
	Average float64
	// Middle is the median.
	Middle float64
	// Low and High are the lowest and highest model.
	Low  float64
	High float64
	// Models are the models behind it, by ID, in AllModels order. Never empty.
	Models []string
}

// ConsensusDay is one day across the models. A value no model has is nil.
type ConsensusDay struct {
	// Date is YYYY-MM-DD in the place's time zone.
	Date string
	// Snow is in inches, Water (rain and melted snow) and Rain in inches of water. The page shows their average.
	// These three, the temperatures and the gusts count the models on the day's card: with the whole day, and with
	// a snow total.
	Snow  *ConsensusValue
	Water *ConsensusValue
	Rain  *ConsensusValue
	// AdjustedSnow and AdjustedWater are Snow and Water over the same models, with each model that has a station
	// fit factor adjusted by it and the others as they are. Nil when no fit is used.
	AdjustedSnow  *ConsensusValue
	AdjustedWater *ConsensusValue
	// HighF, LowF and GustMph are the day's high, low and highest gust. The page shows their middle.
	HighF   *ConsensusValue
	LowF    *ConsensusValue
	GustMph *ConsensusValue
	// WindMph is each model's average sustained wind, and FreezingFt its highest freezing level in feet above sea
	// level, in the daytime: the rule of the Areas page's days (GlanceDay). They count every model with all of the
	// day's daytime hours.
	WindMph    *ConsensusValue
	FreezingFt *ConsensusValue
	// Sky is the day card's word, from the point's own weather codes and not from each model. Empty without one.
	Sky SkyWord
}

// ConsensusHour is one hour as the forecast page's charts draw it. A value no model has is nil.
type ConsensusHour struct {
	Start time.Time
	// SnowTotal is the running snow total from the forecast's first hour to the end of this one, in inches. A model
	// is out of it from the first hour it has no snowfall for. The charts show its average.
	SnowTotal *ConsensusValue
	// TemperatureF and SnowDepthIn (on the ground, each model's estimate) show their middle.
	TemperatureF *ConsensusValue
	SnowDepthIn  *ConsensusValue
	// WaterIn is rain and melted snow; SnowWaterIn and RainIn split it. They show their average.
	WaterIn     *ConsensusValue
	SnowWaterIn *ConsensusValue
	RainIn      *ConsensusValue
	// WindMph and GustMph show their middle.
	WindMph *ConsensusValue
	GustMph *ConsensusValue
	// WindFromDeg is the mean direction the wind comes from; nil when none has one or they cancel out.
	WindFromDeg *int
	// FreezingFt is the freezing level of each model that sends it, by model ID, in feet above sea level.
	FreezingFt ModelValues[float64]
	// SnowRatio is the inches of snow an inch of water makes.
	SnowRatio float64
	// Conditions are the point's own values; nil when they did not come back.
	Conditions *PointConditions
}

// consensusOf is the value over the models in consensus that value has one for, or nil for none.
func consensusOf(value func(model string) (float64, bool)) *ConsensusValue {
	var models []string
	var values []float64
	for _, m := range AllModels {
		if !m.InConsensus {
			continue
		}
		if v, ok := value(m.ID); ok {
			models, values = append(models, m.ID), append(values, v)
		}
	}
	if len(values) == 0 {
		return nil
	}
	return &ConsensusValue{Average: mean(values), Middle: median(values), Low: minFloat(values), High: maxFloat(values), Models: models}
}

// DailyConsensus is each day of the forecast. adjustment is the forecast's own (AdjustWater).
func DailyConsensus(f *Forecast, adjustment WaterAdjustment) []ConsensusDay {
	days := make([]ConsensusDay, len(f.DailyForecasts))
	first := 0 // the day's first hour among all of the forecast's, as adjustment's hours are counted
	for i, d := range f.DailyForecasts {
		days[i] = consensusDay(d, adjustment, first)
		first += len(d.HourlyForecasts)
	}
	return days
}

// modelValue is one model's value, and false when it has none.
type modelValue func(model string) (float64, bool)

func consensusDay(d DailyForecast, adjustment WaterAdjustment, first int) ConsensusDay {
	// The card's models: a partial day's totals are too low, and a day with no snow total has no card.
	card := func(value modelValue) *ConsensusValue {
		return consensusOf(func(model string) (float64, bool) {
			if d.PartialDay[model] || !d.TotalSnowfall.HasModel(model) {
				return 0, false
			}
			return value(model)
		})
	}
	snow := func(model string) (float64, bool) { p, ok := d.TotalSnowfall[model]; return p.Inches, ok }
	water := func(model string) (float64, bool) { p, ok := d.TotalPrecipitation[model]; return p.Inches, ok }
	day := ConsensusDay{
		Date: d.Timestamp.Format(time.DateOnly), Snow: card(snow), Water: card(water),
		Rain: card(func(model string) (float64, bool) {
			total := 0.0
			for _, h := range d.HourlyForecasts {
				p, ok := h.RainWater[model]
				if !ok {
					return 0, false
				}
				total += p.Inches
			}
			return total, true
		}),
		HighF: card(func(model string) (float64, bool) { t, ok := d.HighTemperature[model]; return t.Fahrenheit, ok }),
		LowF:  card(func(model string) (float64, bool) { t, ok := d.LowTemperature[model]; return t.Fahrenheit, ok }),
		// A model without gusts has -1.
		GustMph: card(func(model string) (float64, bool) { g, ok := d.MaxWindGusts[model]; return g.Mph, ok && g.Mph >= 0 }),
		WindMph: daytimeConsensus(d, mean, func(h HourlyForecast, model string) (float64, bool) {
			w, ok := h.Wind[model]
			return w.Speed.Mph, ok
		}),
		FreezingFt: daytimeConsensus(d, maxFloat, func(h HourlyForecast, model string) (float64, bool) {
			return h.FreezingLevelHeight.GetForModel(model)
		}),
		Sky: cardSky(d.HourlyForecasts),
	}
	if adjustment.Status == AdjustmentApplied {
		end := first + len(d.HourlyForecasts)
		// A model counts as it is when it has no factor, or an hour with no adjusted value.
		adjusted := func(raw modelValue, pick func(snow, water float64) float64) *ConsensusValue {
			return card(func(model string) (float64, bool) {
				if a, ok := adjustment.Models[model]; ok {
					snow, hasSnow := adjustedSum(a.Snowfall[first:end])
					water, hasWater := adjustedSum(a.Precipitation[first:end])
					if hasSnow && hasWater {
						return pick(snow, water), true
					}
				}
				return raw(model)
			})
		}
		day.AdjustedSnow = adjusted(snow, func(snow, _ float64) float64 { return snow })
		day.AdjustedWater = adjusted(water, func(_, water float64) float64 { return water })
	}
	return day
}

// adjustedSum adds up a day's adjusted hours, and is false when one is missing. Each is rounded to a thousandth
// of an inch first, as in the answer the page adds up, so the two totals are the same.
func adjustedSum(hours []*float64) (float64, bool) {
	total := 0.0
	for _, v := range hours {
		if v == nil {
			return 0, false
		}
		total += math.Round(*v*1000) / 1000
	}
	return total, len(hours) > 0
}

// daytimeConsensus reduces each model's daytime hours to one value, for the models that have them all.
func daytimeConsensus(d DailyForecast, reduce func([]float64) float64, at func(h HourlyForecast, model string) (float64, bool)) *ConsensusValue {
	return consensusOf(func(model string) (float64, bool) {
		var values []float64
		for _, h := range d.HourlyForecasts {
			if hour := h.Start.Hour(); hour < daytimeFromHour || hour >= daytimeToHour {
				continue
			}
			v, ok := at(h, model)
			if !ok {
				return 0, false
			}
			values = append(values, v)
		}
		if len(values) < daytimeToHour-daytimeFromHour {
			return 0, false
		}
		return reduce(values), true
	})
}

// cardSky is a day card's sky word from the hours' WMO weather codes: snow or rain when that falls in at least
// skyWetHours of the day's hours (snow wins a tie), else the sky seen most in the daytime, or in every hour when no
// daytime hour has a code; a shorter wet spell counts as cloudy, and a tie goes to the cloudier word. Empty with
// no code. Medi's own rule for each model is modelSky.
func cardSky(hours []HourlyForecast) SkyWord {
	var snowy, rainy int
	var all, daytime []SkyWord
	for _, h := range hours {
		if h.Conditions == nil || h.Conditions.WeatherCode == nil {
			continue
		}
		word := codeSky(*h.Conditions.WeatherCode)
		switch word {
		case "":
			continue
		case SkySnow:
			snowy, word = snowy+1, SkyCloudy
		case SkyRain:
			rainy, word = rainy+1, SkyCloudy
		}
		all = append(all, word)
		if hour := h.Start.Hour(); hour >= daytimeFromHour && hour < daytimeToHour {
			daytime = append(daytime, word)
		}
	}
	if max(snowy, rainy) >= skyWetHours {
		if snowy >= rainy {
			return SkySnow
		}
		return SkyRain
	}
	if len(daytime) > 0 {
		all = daytime
	}
	if len(all) == 0 {
		return ""
	}
	word, _ := mostCommonSky(all)
	return word
}

// codeSky is one WMO weather code as a sky word; empty for a code Medi doesn't know.
func codeSky(code int) SkyWord {
	switch {
	case code == 0 || code == 1:
		return SkySunny
	case code == 2:
		return SkyPartlyCloudy
	case code == 3 || code == 45 || code == 48:
		return SkyCloudy
	case code >= 71 && code <= 77 || code == 85 || code == 86:
		return SkySnow
	case code >= 51 && code <= 67 || code >= 80 && code <= 82 || code >= 95:
		return SkyRain
	}
	return ""
}

// HourlyConsensus is every hour of the forecast.
func HourlyConsensus(f *Forecast) []ConsensusHour {
	var hours []ConsensusHour
	running := map[string]float64{} // the snow so far of each model with no gap yet
	for _, m := range AllModels {
		running[m.ID] = 0
	}
	for _, d := range f.DailyForecasts {
		for _, h := range d.HourlyForecasts {
			for model := range running {
				if p, ok := h.Snowfall[model]; ok {
					running[model] += p.Inches
				} else {
					delete(running, model)
				}
			}
			inches := func(values ModelValues[types.Precipitation]) *ConsensusValue {
				return consensusOf(func(model string) (float64, bool) { p, ok := values[model]; return p.Inches, ok })
			}
			hour := ConsensusHour{
				Start:        h.Start,
				SnowTotal:    consensusOf(func(model string) (float64, bool) { total, ok := running[model]; return total, ok }),
				TemperatureF: consensusOf(func(model string) (float64, bool) { t, ok := h.Temperature[model]; return t.Fahrenheit, ok }),
				SnowDepthIn:  consensusOf(func(model string) (float64, bool) { s, ok := h.SnowDepth[model]; return s.Feet * 12, ok }),
				WaterIn:      inches(h.Precipitation), SnowWaterIn: inches(h.SnowWater), RainIn: inches(h.RainWater),
				WindMph:    consensusOf(func(model string) (float64, bool) { w, ok := h.Wind[model]; return w.Speed.Mph, ok }),
				GustMph:    consensusOf(func(model string) (float64, bool) { w, ok := h.Wind[model]; return w.Gusts.Mph, ok && w.Gusts.Mph >= 0 }),
				FreezingFt: ModelValues[float64]{}, SnowRatio: h.SnowRatio, Conditions: h.Conditions,
			}
			var directions []int
			for _, m := range AllModels {
				if level, ok := h.FreezingLevelHeight[m.ID]; ok {
					hour.FreezingFt[m.ID] = level
				}
				if w, ok := h.Wind[m.ID]; ok && m.InConsensus && w.Direction.Degrees >= 0 {
					directions = append(directions, int(w.Direction.Degrees))
				}
			}
			if degrees, ok := meanDirection(directions); ok {
				hour.WindFromDeg = &degrees
			}
			hours = append(hours, hour)
		}
	}
	return hours
}

// ConsensusTotal is the days' averages added up, as in the page's total under its snow by model table.
type ConsensusTotal struct {
	// Days is how many days are in it: those up to the first with no snow from any model.
	Days  int
	Snow  float64
	Water *float64 // nil when a counted day has none
	// AdjustedSnow and AdjustedWater are nil when no station fit is used.
	AdjustedSnow  *float64
	AdjustedWater *float64
}

// TotalOf adds up days, or is nil when the first has no snow total.
func TotalOf(days []ConsensusDay) *ConsensusTotal {
	n := 0
	for n < len(days) && days[n].Snow != nil {
		n++
	}
	if n == 0 {
		return nil
	}
	add := func(value func(ConsensusDay) *ConsensusValue) *float64 {
		total := 0.0
		for _, d := range days[:n] {
			v := value(d)
			if v == nil {
				return nil
			}
			total += v.Average
		}
		return &total
	}
	return &ConsensusTotal{
		Days: n, Snow: *add(func(d ConsensusDay) *ConsensusValue { return d.Snow }), Water: add(func(d ConsensusDay) *ConsensusValue { return d.Water }),
		AdjustedSnow:  add(func(d ConsensusDay) *ConsensusValue { return d.AdjustedSnow }),
		AdjustedWater: add(func(d ConsensusDay) *ConsensusValue { return d.AdjustedWater }),
	}
}
