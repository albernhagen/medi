package history

import (
	"math"

	"medi/internal/forecastcheck"
	"medi/internal/weather"
)

// Spread is one value across the models that have it.
type Spread struct {
	Mean, Min, Max float64
	Models         int
}

// Direction is where the wind comes from across the models that have it, in degrees.
type Direction struct {
	// Mean is nil when the models point so far apart that they have no common direction.
	Mean *int
	// Within is how far from the mean the furthest model is, 0 to 180 degrees.
	Within int
	Models int
}

// DayWeather is what the models forecast for a day on the morning of that day. A value no model has is nil.
type DayWeather struct {
	GustMph, WindMph              *Spread
	WindFrom                      *Direction
	LowF, HighF                   *Spread
	FreezingLowFt, FreezingHighFt *Spread
	WaterIn, SnowIn               *Spread
}

// noDirection is the length of the mean of the models' directions, each of length 1, under which they have no
// common one. Two models 169 degrees apart have a mean of this length.
const noDirection = 0.1

// acrossModels works out a day's values, or nil when no model has any. It leaves out the models every other
// low, middle and high on the site leaves out (weather.ModelInfo.InConsensus).
func acrossModels(models map[string]forecastcheck.DayZero) *DayWeather {
	var in []forecastcheck.DayZero
	for _, m := range weather.AllModels {
		if day, ok := models[m.ID]; ok && m.InConsensus {
			in = append(in, day)
		}
	}
	spread := func(value func(forecastcheck.DayZero) *float64) *Spread {
		out := Spread{Min: math.Inf(1), Max: math.Inf(-1)}
		sum := 0.0
		for _, day := range in {
			if v := value(day); v != nil {
				sum += *v
				out.Min, out.Max = min(out.Min, *v), max(out.Max, *v)
				out.Models++
			}
		}
		if out.Models == 0 {
			return nil
		}
		out.Mean = sum / float64(out.Models)
		return &out
	}
	w := DayWeather{
		GustMph:        spread(func(d forecastcheck.DayZero) *float64 { return d.GustMph }),
		WindMph:        spread(func(d forecastcheck.DayZero) *float64 { return d.WindMph }),
		WindFrom:       direction(in),
		LowF:           spread(func(d forecastcheck.DayZero) *float64 { return d.LowF }),
		HighF:          spread(func(d forecastcheck.DayZero) *float64 { return d.HighF }),
		FreezingLowFt:  spread(func(d forecastcheck.DayZero) *float64 { return d.FreezingLowFt }),
		FreezingHighFt: spread(func(d forecastcheck.DayZero) *float64 { return d.FreezingHighFt }),
		WaterIn:        spread(func(d forecastcheck.DayZero) *float64 { return d.WaterIn }),
		SnowIn:         spread(func(d forecastcheck.DayZero) *float64 { return d.SnowIn }),
	}
	if w == (DayWeather{}) {
		return nil
	}
	return &w
}

// direction is the mean of the models' wind directions as arrows of equal length, so that 350 and 10 degrees
// make 0, not 180.
func direction(models []forecastcheck.DayZero) *Direction {
	var x, y float64
	var from []float64
	for _, day := range models {
		if day.WindFromDeg == nil {
			continue
		}
		degrees := float64(*day.WindFromDeg)
		from = append(from, degrees)
		y += math.Sin(degrees * math.Pi / 180)
		x += math.Cos(degrees * math.Pi / 180)
	}
	if len(from) == 0 {
		return nil
	}
	out := &Direction{Models: len(from)}
	if math.Hypot(x, y)/float64(len(from)) < noDirection {
		out.Within = 180
		return out
	}
	mean := math.Mod(math.Atan2(y, x)*180/math.Pi+360, 360)
	for _, degrees := range from {
		apart := math.Abs(math.Mod(degrees-mean+540, 360) - 180)
		out.Within = max(out.Within, int(math.Round(apart)))
	}
	rounded := int(math.Round(mean)) % 360
	out.Mean = &rounded
	return out
}
