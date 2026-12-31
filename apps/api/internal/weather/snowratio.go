package weather

import (
	"math"

	"medi/internal/providers/openmeteo"
	"medi/internal/types"
)

// Snow depth from snow water (ADR-0109, MEDI-273). Medi splits each hour's water into rain and snow
// by the models' median temperature (splitSnowfall, ADR-0330), for every model but NBM and RRFS and for every
// ensemble member, and keeps the snow water times 7, as Open-Meteo sends it. It divides by 7, then multiplies by
// a ratio worked out for each hour: NBM's own ratio in a cold, wet 6-hour block, else one from
// the models' median temperature and the wind and temperature aloft (ADR-0278). NBM and RRFS send their own
// snowfall, with their own ratios, and are never changed (MEDI-275).
const (
	// OpenMeteoSnowRatio is the fixed inches of snow per inch of water in Open-Meteo's snowfall.
	OpenMeteoSnowRatio = 7.0
	// DefaultSnowRatio is the ratio for an hour with no temperature and no usable NBM ratio.
	DefaultSnowRatio = 12.0

	snowRatioBlockHours = 6
	// nbmMinBlockWater is the least NBM water, in inches, in a block whose ratio is used.
	nbmMinBlockWater = 0.05
	// nbmMaxBlockMeanF is the warmest NBM mean temperature of a block whose ratio is used: warmer blocks mix
	// rain into the water, which makes the ratio wrong.
	nbmMaxBlockMeanF = 28.0
	minSnowRatio     = 5.0
	maxSnowRatio     = 25.0

	// aloftMeters is how far above the point the air aloft is read: Veals et al. (2025) found temperature and
	// wind about 400 m up predict the ratio better than anything at the surface.
	aloftMeters = 400.0
	// warmWindRatioLoss is how much the ratio drops for each mph of wind aloft and each °F that air is warmer
	// than the surface temperature carried up at the standard lapse rate. It is fitted to NBM's ratio at eight
	// mountain points (ADR-0278); snowratio_fit_test.go fits it again from the same data.
	warmWindRatioLoss = 0.0103
	// maxWarmWindRatioLoss is the most the ratio drops for warm wind, just over the most any block of the fit
	// did (5.9). It keeps a deep cold pool under warm air, which the fit has none of, from taking the ratio to its floor.
	maxWarmWindRatioLoss = 6.0
)

// levelMeters is each pressure level's height in the standard atmosphere.
var levelMeters = map[int]float64{850: 1457, 800: 1949, 750: 2466, 700: 3012, 650: 3591}

// temperatureRatioPoints are NBM's median ratios by temperature over 70 days at six mountain sites. Between
// two points the ratio follows a straight line; outside them it stays at the end point.
var temperatureRatioPoints = []struct{ fahrenheit, ratio float64 }{
	{20, 15}, {25, 13}, {30, 9}, {34, 6},
}

// temperatureSnowRatio is the snow ratio for a temperature in °F.
func temperatureSnowRatio(fahrenheit float64) float64 {
	first, last := temperatureRatioPoints[0], temperatureRatioPoints[len(temperatureRatioPoints)-1]
	if fahrenheit <= first.fahrenheit {
		return first.ratio
	}
	if fahrenheit >= last.fahrenheit {
		return last.ratio
	}
	for k := 1; k < len(temperatureRatioPoints); k++ {
		lo, hi := temperatureRatioPoints[k-1], temperatureRatioPoints[k]
		if fahrenheit <= hi.fahrenheit {
			return lo.ratio + (fahrenheit-lo.fahrenheit)/(hi.fahrenheit-lo.fahrenheit)*(hi.ratio-lo.ratio)
		}
	}
	return last.ratio
}

// airAloft is one model's temperature (°F) and wind (mph) at the pressure level nearest aloftMeters above the
// point, one per hour of the forecast. The zero value has no values.
type airAloft struct {
	temperature, wind []*float64
	// lapseF is the temperature change in °F going up from the point to the level at the standard lapse rate:
	// below 0, unless the point is above every level asked for.
	lapseF float64
}

// newAirAloft reads the answer's upper air, matched to its hours by time. Without upper air, or for an hour
// it lacks, there are no values.
func newAirAloft(r *openmeteo.ForecastAPIResponse) airAloft {
	if r.UpperAir == nil {
		return airAloft{}
	}
	level := openmeteo.UpperAirLevels[0]
	for _, l := range openmeteo.UpperAirLevels {
		if math.Abs(levelMeters[l]-r.Elevation-aloftMeters) < math.Abs(levelMeters[level]-r.Elevation-aloftMeters) {
			level = l
		}
	}
	hours := make(map[string]int, len(r.UpperAir.Hourly.Time))
	for i, t := range r.UpperAir.Hourly.Time {
		hours[t] = i
	}
	temperature, wind := r.UpperAir.Level(level)
	a := airAloft{lapseF: TemperatureShiftF(r.Elevation/types.FeetToMeters, levelMeters[level]/types.FeetToMeters),
		temperature: make([]*float64, len(r.Hourly.Time)), wind: make([]*float64, len(r.Hourly.Time))}
	for i, t := range r.Hourly.Time {
		if j, ok := hours[t]; ok && j < len(temperature) && j < len(wind) {
			a.temperature[i], a.wind[i] = temperature[j], wind[j]
		}
	}
	return a
}

// warmWind is hour i's wind aloft in mph times how many °F that air is warmer than the surface temperature
// carried up at the standard lapse rate. It is 0 when the air is no warmer than that, or its temperature or
// wind is missing.
func (a airAloft) warmWind(i int, surfaceF float64) float64 {
	temperature, tOK := valueAt(a.temperature, i)
	wind, wOK := valueAt(a.wind, i)
	if !tOK || !wOK {
		return 0
	}
	return wind * max(0, temperature-(surfaceF+a.lapseF))
}

// ratioLoss is how much hour i's warm wind aloft takes off the ratio, from 0 to maxWarmWindRatioLoss.
func (a airAloft) ratioLoss(i int, surfaceF float64) float64 {
	return min(maxWarmWindRatioLoss, warmWindRatioLoss*a.warmWind(i, surfaceF))
}

// fallbackSnowRatio is an hour's snow ratio with no usable NBM ratio: the surface temperature's, less the loss
// for warm wind aloft (airAloft.ratioLoss), limited to 5 to 25.
func fallbackSnowRatio(surfaceF, loss float64) float64 {
	return limitedSnowRatio(temperatureSnowRatio(surfaceF) - loss)
}

func limitedSnowRatio(ratio float64) float64 {
	return max(minSnowRatio, min(maxSnowRatio, ratio))
}

// SnowRatioSource says where an hour's snow ratio came from.
type SnowRatioSource string

const (
	// SnowRatioFromNbm is NBM's own ratio for a cold, wet 6-hour block. At another elevation it is that ratio
	// changed for the temperature there (movedSnowRatio).
	SnowRatioFromNbm SnowRatioSource = "nbm"
	// SnowRatioFromTemperature is the ratio from the models' median temperature for the hour, lowered for warm
	// wind aloft when the upper air has the hour.
	SnowRatioFromTemperature SnowRatioSource = "temperature"
	// SnowRatioDefault is DefaultSnowRatio, for an hour with no temperature and no usable NBM ratio.
	SnowRatioDefault SnowRatioSource = "default"
)

// snowRatios returns one ratio per hour for the answer's n hours, from its models' columns and the air
// aloft, and where each came from.
func snowRatios(columns []modelColumns, aloft airAloft, n int) ([]float64, []SnowRatioSource) {
	ratios := make([]float64, n)
	sources := make([]SnowRatioSource, n)
	var nbm *hourlyColumns
	for i := range columns {
		if columns[i].model == ModelNcepNbmConus {
			nbm = &columns[i].hourly
		}
	}
	for start := 0; start < n; start += snowRatioBlockHours {
		end := min(start+snowRatioBlockHours, n)
		if ratio, ok := nbmBlockRatio(nbm, start, end); ok {
			for i := start; i < end; i++ {
				ratios[i], sources[i] = ratio, SnowRatioFromNbm
			}
			continue
		}
		for i := start; i < end; i++ {
			ratios[i], sources[i] = hourFallbackRatio(columns, aloft, i)
		}
	}
	return ratios, sources
}

// nbmBlockRatio is NBM's summed snowfall over its summed water for hours start to end, limited to 5 to 25.
// It is usable only for a whole block where every hour has both values and a temperature, the water is at
// least nbmMinBlockWater and the mean temperature at most nbmMaxBlockMeanF.
func nbmBlockRatio(nbm *hourlyColumns, start, end int) (float64, bool) {
	if nbm == nil || end-start < snowRatioBlockHours {
		return 0, false
	}
	var snow, water, temperature float64
	for i := start; i < end; i++ {
		s, sOK := valueAt(nbm.snowfall, i)
		w, wOK := valueAt(nbm.precipitation, i)
		t, tOK := valueAt(nbm.temperature, i)
		if !sOK || !wOK || !tOK {
			return 0, false
		}
		snow, water, temperature = snow+s, water+w, temperature+t
	}
	if water < nbmMinBlockWater || temperature/float64(end-start) > nbmMaxBlockMeanF {
		return 0, false
	}
	return limitedSnowRatio(snow / water), true
}

// hourFallbackRatio is the ratio from hour i's median temperature across the models in consensus that have
// one and the air aloft, or DefaultSnowRatio when no model has a temperature, with the ratio's source.
func hourFallbackRatio(columns []modelColumns, aloft airAloft, i int) (float64, SnowRatioSource) {
	surface, ok := medianTemperature(columns, i)
	if !ok {
		return DefaultSnowRatio, SnowRatioDefault
	}
	return fallbackSnowRatio(surface, aloft.ratioLoss(i, surface)), SnowRatioFromTemperature
}

// medianTemperature is hour i's median temperature in °F across the models in consensus that have one, or
// false when none has.
func medianTemperature(columns []modelColumns, i int) (float64, bool) {
	var temperatures []float64
	for _, c := range columns {
		if !modelInfo(c.model).InConsensus {
			continue
		}
		if t, ok := valueAt(c.hourly.temperature, i); ok {
			temperatures = append(temperatures, t)
		}
	}
	if len(temperatures) == 0 {
		return 0, false
	}
	return median(temperatures), true
}

// withSnowRatios returns the columns with every model's snowfall but NBM's and RRFS's turned into snow at the
// hour's ratio. It builds new snowfall columns: the answer's own, which the cache shares, are never changed.
func withSnowRatios(columns []modelColumns, ratios []float64) []modelColumns {
	out := make([]modelColumns, len(columns))
	copy(out, columns)
	for i := range out {
		if modelInfo(out[i].model).OwnSnowfall {
			continue
		}
		out[i].hourly.snowfall = convertSnowfall(out[i].hourly.snowfall, ratios)
	}
	return out
}

// convertSnowfall turns a column of Open-Meteo 7:1 snowfall into snow at each hour's ratio, in a new slice.
// A missing value stays missing and 0 stays 0. An hour past the end of ratios uses DefaultSnowRatio.
func convertSnowfall(column []*float64, ratios []float64) []*float64 {
	if column == nil {
		return nil
	}
	out := make([]*float64, len(column))
	for i, v := range column {
		if v == nil {
			continue
		}
		snow := *v / OpenMeteoSnowRatio * ratioAt(ratios, i)
		out[i] = &snow
	}
	return out
}

// ratioAt is hour i's ratio, or DefaultSnowRatio past the end of ratios.
func ratioAt(ratios []float64, i int) float64 {
	if i < len(ratios) {
		return ratios[i]
	}
	return DefaultSnowRatio
}

// snowColumns is columnsByModel with snow worked out from each model's water, the hourly ratios used and
// where each ratio came from. It reads only the answer already fetched.
func snowColumns(r *openmeteo.ForecastAPIResponse) ([]modelColumns, []float64, []SnowRatioSource) {
	columns := columnsByModel(r)
	ratios, sources := snowRatios(columns, newAirAloft(r), len(r.Hourly.Time))
	return withSnowRatios(columns, ratios), ratios, sources
}
