package weather

import (
	"math"

	"medi/internal/providers/openmeteo"
)

// modelColumns holds one model's Open-Meteo columns. A nil element is a null from Open-Meteo: the model has
// no value for that time. A column can be nil or shorter than the time list; valueAt treats both as missing.
type modelColumns struct {
	model  string
	hourly hourlyColumns
}

type hourlyColumns struct {
	temperature   []*float64
	precipitation []*float64
	rain          []*float64
	// snowfall is snow at the hour's ratio once snowColumns has run; sevenToOneSnowfall stays the model's snow
	// water times 7, split from its water by temperature (splitSnowfall). NBM's and RRFS's is their own snowfall.
	snowfall            []*float64
	sevenToOneSnowfall  []*float64
	windSpeed           []*float64
	windDirection       []*int
	windGusts           []*float64
	freezingLevelHeight []*float64
	cloudCover          []*int
	snowDepth           []*float64
}

// columnsByModel lists every requested model's columns, in AllModels order, with each model's water split into
// rain and snow at the point's temperature. NBM and RRFS send their own snowfall and keep it.
func columnsByModel(r *openmeteo.ForecastAPIResponse) []modelColumns {
	return columnsSplitAt(r, 0)
}

// columnsSplitAt is columnsByModel with the rain or snow split made where the temperature is shift °F from the
// answer's. The temperature columns stay the answer's.
func columnsSplitAt(r *openmeteo.ForecastAPIResponse, shift float64) []modelColumns {
	columns := sentColumns(r)
	temperatures := make([]float64, len(r.Hourly.Time))
	for i := range temperatures {
		temperatures[i] = math.NaN()
		if t, ok := medianTemperature(columns, i); ok {
			temperatures[i] = t + shift
		}
	}
	for i := range columns {
		if modelInfo(columns[i].model).OwnSnowfall {
			continue
		}
		hourly := &columns[i].hourly
		hourly.snowfall = splitSnowfall(hourly.snowfall, hourly.precipitation, temperatures)
		hourly.sevenToOneSnowfall = hourly.snowfall
	}
	return columns
}

// sentColumns lists every requested model's columns as Open-Meteo sent them, with no snowfall below 0.
func sentColumns(r *openmeteo.ForecastAPIResponse) []modelColumns {
	h := &r.Hourly
	columns := []modelColumns{
		{
			model: ModelNcepNbmConus,
			hourly: hourlyColumns{
				temperature:         h.Temperature2MNcepNbmConus,
				precipitation:       h.PrecipitationNcepNbmConus,
				rain:                h.RainNcepNbmConus,
				snowfall:            h.SnowfallNcepNbmConus,
				windSpeed:           h.WindSpeed10MNcepNbmConus,
				windDirection:       h.WindDirection10MNcepNbmConus,
				windGusts:           h.WindGusts10MNcepNbmConus,
				freezingLevelHeight: h.FreezingLevelHeightNcepNbmConus,
				cloudCover:          h.CloudCoverNcepNbmConus,
				snowDepth:           h.SnowDepthNcepNbmConus,
				sevenToOneSnowfall:  h.SnowfallNcepNbmConus,
			},
		},
		{
			model: ModelEcmwIfs,
			hourly: hourlyColumns{
				temperature:         h.Temperature2MEcmwfIfs,
				precipitation:       h.PrecipitationEcmwfIfs,
				rain:                h.RainEcmwfIfs,
				snowfall:            h.SnowfallEcmwfIfs,
				windSpeed:           h.WindSpeed10MEcmwfIfs,
				windDirection:       h.WindDirection10MEcmwfIfs,
				windGusts:           h.WindGusts10MEcmwfIfs,
				freezingLevelHeight: h.FreezingLevelHeightEcmwfIfs,
				cloudCover:          h.CloudCoverEcmwfIfs,
				snowDepth:           h.SnowDepthEcmwfIfs,
				sevenToOneSnowfall:  h.SnowfallEcmwfIfs,
			},
		},
		{
			model: ModelEcmwfAifs025Single,
			hourly: hourlyColumns{
				temperature:         h.Temperature2MEcmwfAifs025Single,
				precipitation:       h.PrecipitationEcmwfAifs025Single,
				rain:                h.RainEcmwfAifs025Single,
				snowfall:            h.SnowfallEcmwfAifs025Single,
				windSpeed:           h.WindSpeed10MEcmwfAifs025Single,
				windDirection:       h.WindDirection10MEcmwfAifs025Single,
				windGusts:           h.WindGusts10MEcmwfAifs025Single,
				freezingLevelHeight: h.FreezingLevelHeightEcmwfAifs025Single,
				cloudCover:          h.CloudCoverEcmwfAifs025Single,
				snowDepth:           h.SnowDepthEcmwfAifs025Single,
				sevenToOneSnowfall:  h.SnowfallEcmwfAifs025Single,
			},
		},
		{
			model: ModelGfsSeamless,
			hourly: hourlyColumns{
				temperature:         h.Temperature2MGfsSeamless,
				precipitation:       h.PrecipitationGfsSeamless,
				rain:                h.RainGfsSeamless,
				snowfall:            h.SnowfallGfsSeamless,
				windSpeed:           h.WindSpeed10MGfsSeamless,
				windDirection:       h.WindDirection10MGfsSeamless,
				windGusts:           h.WindGusts10MGfsSeamless,
				freezingLevelHeight: h.FreezingLevelHeightGfsSeamless,
				cloudCover:          h.CloudCoverGfsSeamless,
				snowDepth:           h.SnowDepthGfsSeamless,
				sevenToOneSnowfall:  h.SnowfallGfsSeamless,
			},
		},
		{
			model: ModelNcepAigfs025,
			hourly: hourlyColumns{
				temperature:         h.Temperature2MNcepAigfs025,
				precipitation:       h.PrecipitationNcepAigfs025,
				rain:                h.RainNcepAigfs025,
				snowfall:            h.SnowfallNcepAigfs025,
				windSpeed:           h.WindSpeed10MNcepAigfs025,
				windDirection:       h.WindDirection10MNcepAigfs025,
				windGusts:           h.WindGusts10MNcepAigfs025,
				freezingLevelHeight: h.FreezingLevelHeightNcepAigfs025,
				cloudCover:          h.CloudCoverNcepAigfs025,
				snowDepth:           h.SnowDepthNcepAigfs025,
				sevenToOneSnowfall:  h.SnowfallNcepAigfs025,
			},
		},
		{
			model: ModelGemSeamless,
			hourly: hourlyColumns{
				temperature:         h.Temperature2MGemSeamless,
				precipitation:       h.PrecipitationGemSeamless,
				rain:                h.RainGemSeamless,
				snowfall:            h.SnowfallGemSeamless,
				windSpeed:           h.WindSpeed10MGemSeamless,
				windDirection:       h.WindDirection10MGemSeamless,
				windGusts:           h.WindGusts10MGemSeamless,
				freezingLevelHeight: h.FreezingLevelHeightGemSeamless,
				cloudCover:          h.CloudCoverGemSeamless,
				snowDepth:           h.SnowDepthGemSeamless,
				sevenToOneSnowfall:  h.SnowfallGemSeamless,
			},
		},
		{
			model: ModelIconSeamless,
			hourly: hourlyColumns{
				temperature:         h.Temperature2MIconSeamless,
				precipitation:       h.PrecipitationIconSeamless,
				rain:                h.RainIconSeamless,
				snowfall:            h.SnowfallIconSeamless,
				windSpeed:           h.WindSpeed10MIconSeamless,
				windDirection:       h.WindDirection10MIconSeamless,
				windGusts:           h.WindGusts10MIconSeamless,
				freezingLevelHeight: h.FreezingLevelHeightIconSeamless,
				cloudCover:          h.CloudCoverIconSeamless,
				snowDepth:           h.SnowDepthIconSeamless,
				sevenToOneSnowfall:  h.SnowfallIconSeamless,
			},
		},
		{
			model: ModelNcepRrfsConus,
			hourly: hourlyColumns{
				temperature:         h.Temperature2MNcepRrfsConus,
				precipitation:       h.PrecipitationNcepRrfsConus,
				rain:                h.RainNcepRrfsConus,
				snowfall:            h.SnowfallNcepRrfsConus,
				windSpeed:           h.WindSpeed10MNcepRrfsConus,
				windDirection:       h.WindDirection10MNcepRrfsConus,
				windGusts:           h.WindGusts10MNcepRrfsConus,
				freezingLevelHeight: h.FreezingLevelHeightNcepRrfsConus,
				cloudCover:          h.CloudCoverNcepRrfsConus,
				snowDepth:           h.SnowDepthNcepRrfsConus,
				sevenToOneSnowfall:  h.SnowfallNcepRrfsConus,
			},
		},
	}
	for i := range columns {
		hourly := &columns[i].hourly
		hourly.snowfall = notBelowZero(hourly.snowfall)
		hourly.sevenToOneSnowfall = notBelowZero(hourly.sevenToOneSnowfall)
	}
	return columns
}

// notBelowZero is column with every value under 0 read as 0, in a new slice: the answer's own column, which
// the cache shares, is never changed. Open-Meteo sends some snowfall a little below 0 (MEDI-618). A missing
// value stays missing.
func notBelowZero(column []*float64) []*float64 {
	if column == nil {
		return nil
	}
	out := make([]*float64, len(column))
	for i, v := range column {
		if v != nil {
			clamped := max(0, *v)
			out[i] = &clamped
		}
	}
	return out
}

// splitSnowfall is a column of 7:1 snowfall, a model's or an ensemble member's, with the hour's water split into
// rain and snow by Medi's own rule: the water times snowShare at the hour's temperature, in new values (ADR-0330).
// sent is Open-Meteo's snowfall. It stands in for the water where that is missing, and stays as sent where the
// temperature is not known (NaN, or past the end of temperatures). An hour with no snowfall sent stays missing.
func splitSnowfall(sent, water []*float64, temperatures []float64) []*float64 {
	if sent == nil {
		return nil
	}
	out := make([]*float64, len(sent))
	for i, v := range sent {
		if v == nil {
			continue
		}
		snowfall := *v
		if i < len(temperatures) && !math.IsNaN(temperatures[i]) {
			if w, ok := valueAt(water, i); ok {
				snowfall = max(0, w) * OpenMeteoSnowRatio
			}
			snowfall *= snowShare(temperatures[i])
		}
		out[i] = &snowfall
	}
	return out
}

// valueAt returns the value at index i, and false when the column is absent, too short, or null there.
func valueAt[T any](column []*T, i int) (T, bool) {
	var zero T
	if i < 0 || i >= len(column) || column[i] == nil {
		return zero, false
	}
	return *column[i], true
}

// putAt sets values[model] from column[i] when Open-Meteo gave a value; a missing value leaves the model out.
func putAt[V, T any](values ModelValues[T], model string, column []*V, i int, convert func(V) T) {
	if v, ok := valueAt(column, i); ok {
		values[model] = convert(v)
	}
}

// presentAt returns the values the column has at the given indexes, skipping missing ones.
func presentAt[T any](column []*T, indexes []int) []T {
	present := make([]T, 0, len(indexes))
	for _, i := range indexes {
		if v, ok := valueAt(column, i); ok {
			present = append(present, v)
		}
	}
	return present
}

// putAggregate sets values[model] from the column's values at indexes. With no values present the model is
// left out, so a day with no data has no high, low or total rather than -1 or 0.
func putAggregate[T any](values ModelValues[T], model string, column []*float64, indexes []int, aggregate func([]float64) float64, convert func(float64) T) {
	present := presentAt(column, indexes)
	if len(present) == 0 {
		return
	}
	values[model] = convert(aggregate(present))
}

// hasAnyValue reports whether the model sends this column at all.
func hasAnyValue[T any](column []*T) bool {
	for _, v := range column {
		if v != nil {
			return true
		}
	}
	return false
}

// isPartialDay reports whether a model has values for only some of the day's hours in any column that feeds a
// daily high, low or total. A total over part of a day is too low, so callers must not show it as a full day's.
func isPartialDay(h hourlyColumns, hours []int) bool {
	for _, column := range [][]*float64{
		h.freezingLevelHeight, h.temperature, h.windSpeed, h.windGusts, h.precipitation, h.rain, h.snowfall,
	} {
		if n := len(presentAt(column, hours)); n > 0 && n < len(hours) {
			return true
		}
	}
	return false
}

func identity[T any](v T) T { return v }
