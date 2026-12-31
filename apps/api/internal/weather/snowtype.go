package weather

import "math"

// The snow type word (MEDI-426) is what kind of snow a day brings, such as "Light", for the daily email.
// The forecast page works out the same word in apps/web/app/forecast/snow-math.ts: change the two together.
// A web test compares the limits below with the page's.
const (
	// snowTypeNoSnowBelow is the highest model's snow, in inches, under which a day says it has none.
	snowTypeNoSnowBelow = 0.3
	// snowTypeMinInches is the average snow under which a day has no snow type word.
	snowTypeMinInches = 0.5
	// snowTypeRainMinInches is the median model's rain, in inches of water, from which the word is about rain.
	snowTypeRainMinInches = 0.01
)

// snowTypes are the words, wettest first: each is for a snow ratio under its limit.
var snowTypes = []struct {
	word  string
	under float64
}{
	{"Wet", 8},
	{"Dense", 11},
	{"Average", 15},
	{"Light", 20},
	{"Very light", math.Inf(1)},
}

// SnowType is the day's snow type word from the models in consensus that have the whole day: the average
// snow over the average water that fell as snow. With rain it is "Rain and snow", or "Rain" when no model
// has snow worth showing. It is "" with too little of either, or when no model splits its water.
func (d *DailyForecast) SnowType() string {
	var snow, splitSnow, water, rain []float64
	for _, m := range AllModels {
		total, ok := d.TotalSnowfall[m.ID]
		if !m.InConsensus || d.PartialDay[m.ID] || !ok {
			continue
		}
		snow = append(snow, total.Inches)
		var snowWater, rainWater float64
		hasSnowWater, hasRainWater := true, true
		for _, h := range d.HourlyForecasts {
			s, sOK := h.SnowWater[m.ID]
			r, rOK := h.RainWater[m.ID]
			snowWater, rainWater = snowWater+s.Inches, rainWater+r.Inches
			hasSnowWater, hasRainWater = hasSnowWater && sOK, hasRainWater && rOK
		}
		if hasSnowWater {
			splitSnow, water = append(splitSnow, total.Inches), append(water, snowWater)
		}
		if hasRainWater {
			rain = append(rain, rainWater)
		}
	}
	if len(snow) == 0 {
		return ""
	}
	switch {
	case len(rain) > 0 && median(rain) >= snowTypeRainMinInches:
		if maxFloat(snow) < snowTypeNoSnowBelow {
			return "Rain"
		}
		return "Rain and snow"
	case mean(snow) < snowTypeMinInches, len(water) == 0, mean(water) < 0.005:
		return ""
	}
	// To hundredths, as the page does, so 3.3 inches from 0.3 is 11, not 10.999.
	ratio := math.Round(mean(splitSnow)/mean(water)*100) / 100
	for _, t := range snowTypes {
		if ratio < t.under {
			return t.word
		}
	}
	return ""
}
