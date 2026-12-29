package weather

import "medi/internal/providers/openmeteo"

// Snow depth from snow water (ADR-0109, MEDI-273). Open-Meteo's snowfall for every model but NBM, and for
// every ensemble, is the model's snow water times a fixed 7. Medi divides by 7 to get that water back, then
// multiplies by a ratio worked out for each hour: NBM's own ratio in a cold, wet 6-hour block, else one from
// the models' median temperature. NBM sends its own snowfall, with its own ratio, and is never changed.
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
)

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

// SnowRatioSource says where an hour's snow ratio came from.
type SnowRatioSource string

const (
	// SnowRatioFromNbm is NBM's own ratio for a cold, wet 6-hour block.
	SnowRatioFromNbm SnowRatioSource = "nbm"
	// SnowRatioFromTemperature is the ratio from the models' median temperature for the hour.
	SnowRatioFromTemperature SnowRatioSource = "temperature"
	// SnowRatioDefault is DefaultSnowRatio, for an hour with no temperature and no usable NBM ratio.
	SnowRatioDefault SnowRatioSource = "default"
)

// snowRatios returns one ratio per hour for the answer's n hours, from its models' columns.
func snowRatios(columns []modelColumns, n int) []float64 {
	ratios, _ := snowRatiosWithSources(columns, n)
	return ratios
}

// snowRatiosWithSources returns one ratio per hour for the answer's n hours, and where each came from.
func snowRatiosWithSources(columns []modelColumns, n int) ([]float64, []SnowRatioSource) {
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
			ratios[i], sources[i] = hourTemperatureRatio(columns, i)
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
	return max(minSnowRatio, min(maxSnowRatio, snow/water)), true
}

// hourTemperatureRatio is the ratio from hour i's median temperature across the models that have one, or
// DefaultSnowRatio when none has, with the ratio's source.
func hourTemperatureRatio(columns []modelColumns, i int) (float64, SnowRatioSource) {
	var temperatures []float64
	for _, c := range columns {
		if t, ok := valueAt(c.hourly.temperature, i); ok {
			temperatures = append(temperatures, t)
		}
	}
	if len(temperatures) == 0 {
		return DefaultSnowRatio, SnowRatioDefault
	}
	return temperatureSnowRatio(median(temperatures)), SnowRatioFromTemperature
}

// withSnowRatios returns the columns with every model's snowfall but NBM's turned into snow at the hour's
// ratio. It builds new snowfall columns: the answer's own, which the cache shares, are never changed.
func withSnowRatios(columns []modelColumns, ratios []float64) []modelColumns {
	out := make([]modelColumns, len(columns))
	copy(out, columns)
	for i := range out {
		if out[i].model == ModelNcepNbmConus {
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
		ratio := DefaultSnowRatio
		if i < len(ratios) {
			ratio = ratios[i]
		}
		snow := *v / OpenMeteoSnowRatio * ratio
		out[i] = &snow
	}
	return out
}

// snowColumns is columnsByModel with snow worked out from each model's water, the hourly ratios used and
// where each ratio came from. It reads only the answer already fetched.
func snowColumns(r *openmeteo.ForecastAPIResponse) ([]modelColumns, []float64, []SnowRatioSource) {
	columns := columnsByModel(r)
	ratios, sources := snowRatiosWithSources(columns, len(r.Hourly.Time))
	return withSnowRatios(columns, ratios), ratios, sources
}
