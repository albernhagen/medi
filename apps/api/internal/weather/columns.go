package weather

import "medi/internal/providers/openmeteo"

// modelColumns holds one model's Open-Meteo columns. A nil element is a null from Open-Meteo: the model has
// no value for that time. A column can be nil or shorter than the time list; valueAt treats both as missing.
type modelColumns struct {
	model  string
	hourly hourlyColumns
	daily  dailyColumns
}

type hourlyColumns struct {
	freezingLevelHeight      []*float64
	isDay                    []*int
	temperature              []*float64
	weatherCode              []*int
	apparentTemperature      []*float64
	precipitationProbability []*int
	precipitation            []*float64
	cloudCover               []*int
	cloudCoverLow            []*int
	cloudCoverMid            []*int
	cloudCoverHigh           []*int
	visibility               []*float64
	windSpeed                []*float64
	windDirection            []*int
	windGusts                []*float64
	relativeHumidity         []*int
	rain                     []*float64
	showers                  []*float64
	snowfall                 []*float64
	snowDepth                []*float64
}

type dailyColumns struct {
	snowfallWaterEquivalentSum []*float64
	weatherCode                []*int
	sunrise                    []*string
	sunset                     []*string
	windDirectionDominant      []*int
}

// columnsByModel lists every requested model's columns, in a fixed order.
func columnsByModel(r *openmeteo.ForecastAPIResponse) []modelColumns {
	h := &r.Hourly
	d := &r.Daily
	return []modelColumns{
		{
			model: ModelGemSeamless,
			hourly: hourlyColumns{
				freezingLevelHeight:      h.FreezingLevelHeightGemSeamless,
				isDay:                    h.IsDayGemSeamless,
				temperature:              h.Temperature2MGemSeamless,
				weatherCode:              h.WeatherCodeGemSeamless,
				apparentTemperature:      h.ApparentTemperatureGemSeamless,
				precipitationProbability: h.PrecipitationProbabilityGemSeamless,
				precipitation:            h.PrecipitationGemSeamless,
				cloudCover:               h.CloudCoverGemSeamless,
				cloudCoverLow:            h.CloudCoverLowGemSeamless,
				cloudCoverMid:            h.CloudCoverMidGemSeamless,
				cloudCoverHigh:           h.CloudCoverHighGemSeamless,
				visibility:               h.VisibilityGemSeamless,
				windSpeed:                h.WindSpeed10MGemSeamless,
				windDirection:            h.WindDirection10MGemSeamless,
				windGusts:                h.WindGusts10MGemSeamless,
				relativeHumidity:         h.RelativeHumidity2MGemSeamless,
				rain:                     h.RainGemSeamless,
				showers:                  h.ShowersGemSeamless,
				snowfall:                 h.SnowfallGemSeamless,
				snowDepth:                h.SnowDepthGemSeamless,
			},
			daily: dailyColumns{
				snowfallWaterEquivalentSum: d.SnowfallWaterEquivalentSumGemSeamless,
				weatherCode:                d.WeatherCodeGemSeamless,
				sunrise:                    d.SunriseGemSeamless,
				sunset:                     d.SunsetGemSeamless,
				windDirectionDominant:      d.WindDirection10MDominantGemSeamless,
			},
		},
		{
			model: ModelEcmwIfs,
			hourly: hourlyColumns{
				freezingLevelHeight:      h.FreezingLevelHeightEcmwfIfs,
				isDay:                    h.IsDayEcmwfIfs,
				temperature:              h.Temperature2MEcmwfIfs,
				weatherCode:              h.WeatherCodeEcmwfIfs,
				apparentTemperature:      h.ApparentTemperatureEcmwfIfs,
				precipitationProbability: h.PrecipitationProbabilityEcmwfIfs,
				precipitation:            h.PrecipitationEcmwfIfs,
				cloudCover:               h.CloudCoverEcmwfIfs,
				cloudCoverLow:            h.CloudCoverLowEcmwfIfs,
				cloudCoverMid:            h.CloudCoverMidEcmwfIfs,
				cloudCoverHigh:           h.CloudCoverHighEcmwfIfs,
				visibility:               h.VisibilityEcmwfIfs,
				windSpeed:                h.WindSpeed10MEcmwfIfs,
				windDirection:            h.WindDirection10MEcmwfIfs,
				windGusts:                h.WindGusts10MEcmwfIfs,
				relativeHumidity:         h.RelativeHumidity2MEcmwfIfs,
				rain:                     h.RainEcmwfIfs,
				showers:                  h.ShowersEcmwfIfs,
				snowfall:                 h.SnowfallEcmwfIfs,
				snowDepth:                h.SnowDepthEcmwfIfs,
			},
			daily: dailyColumns{
				snowfallWaterEquivalentSum: d.SnowfallWaterEquivalentSumEcmwfIfs,
				weatherCode:                d.WeatherCodeEcmwfIfs,
				sunrise:                    d.SunriseEcmwfIfs,
				sunset:                     d.SunsetEcmwfIfs,
				windDirectionDominant:      d.WindDirection10MDominantEcmwfIfs,
			},
		},
		{
			model: ModelGfsSeamless,
			hourly: hourlyColumns{
				freezingLevelHeight:      h.FreezingLevelHeightGfsSeamless,
				isDay:                    h.IsDayGfsSeamless,
				temperature:              h.Temperature2MGfsSeamless,
				weatherCode:              h.WeatherCodeGfsSeamless,
				apparentTemperature:      h.ApparentTemperatureGfsSeamless,
				precipitationProbability: h.PrecipitationProbabilityGfsSeamless,
				precipitation:            h.PrecipitationGfsSeamless,
				cloudCover:               h.CloudCoverGfsSeamless,
				cloudCoverLow:            h.CloudCoverLowGfsSeamless,
				cloudCoverMid:            h.CloudCoverMidGfsSeamless,
				cloudCoverHigh:           h.CloudCoverHighGfsSeamless,
				visibility:               h.VisibilityGfsSeamless,
				windSpeed:                h.WindSpeed10MGfsSeamless,
				windDirection:            h.WindDirection10MGfsSeamless,
				windGusts:                h.WindGusts10MGfsSeamless,
				relativeHumidity:         h.RelativeHumidity2MGfsSeamless,
				rain:                     h.RainGfsSeamless,
				showers:                  h.ShowersGfsSeamless,
				snowfall:                 h.SnowfallGfsSeamless,
				snowDepth:                h.SnowDepthGfsSeamless,
			},
			daily: dailyColumns{
				snowfallWaterEquivalentSum: d.SnowfallWaterEquivalentSumGfsSeamless,
				weatherCode:                d.WeatherCodeGfsSeamless,
				sunrise:                    d.SunriseGfsSeamless,
				sunset:                     d.SunsetGfsSeamless,
				windDirectionDominant:      d.WindDirection10MDominantGfsSeamless,
			},
		},
		{
			model: ModelNcepNbmConus,
			hourly: hourlyColumns{
				freezingLevelHeight:      h.FreezingLevelHeightNcepNbmConus,
				isDay:                    h.IsDayNcepNbmConus,
				temperature:              h.Temperature2MNcepNbmConus,
				weatherCode:              h.WeatherCodeNcepNbmConus,
				apparentTemperature:      h.ApparentTemperatureNcepNbmConus,
				precipitationProbability: h.PrecipitationProbabilityNcepNbmConus,
				precipitation:            h.PrecipitationNcepNbmConus,
				cloudCover:               h.CloudCoverNcepNbmConus,
				cloudCoverLow:            h.CloudCoverLowNcepNbmConus,
				cloudCoverMid:            h.CloudCoverMidNcepNbmConus,
				cloudCoverHigh:           h.CloudCoverHighNcepNbmConus,
				visibility:               h.VisibilityNcepNbmConus,
				windSpeed:                h.WindSpeed10MNcepNbmConus,
				windDirection:            h.WindDirection10MNcepNbmConus,
				windGusts:                h.WindGusts10MNcepNbmConus,
				relativeHumidity:         h.RelativeHumidity2MNcepNbmConus,
				rain:                     h.RainNcepNbmConus,
				showers:                  h.ShowersNcepNbmConus,
				snowfall:                 h.SnowfallNcepNbmConus,
				snowDepth:                h.SnowDepthNcepNbmConus,
			},
			daily: dailyColumns{
				snowfallWaterEquivalentSum: d.SnowfallWaterEquivalentSumNcepNbmConus,
				weatherCode:                d.WeatherCodeNcepNbmConus,
				sunrise:                    d.SunriseNcepNbmConus,
				sunset:                     d.SunsetNcepNbmConus,
				windDirectionDominant:      d.WindDirection10MDominantNcepNbmConus,
			},
		},
		{
			model: ModelGfsGraphcast025,
			hourly: hourlyColumns{
				freezingLevelHeight:      h.FreezingLevelHeightGfsGraphcast025,
				isDay:                    h.IsDayGfsGraphcast025,
				temperature:              h.Temperature2MGfsGraphcast025,
				weatherCode:              h.WeatherCodeGfsGraphcast025,
				apparentTemperature:      h.ApparentTemperatureGfsGraphcast025,
				precipitationProbability: h.PrecipitationProbabilityGfsGraphcast025,
				precipitation:            h.PrecipitationGfsGraphcast025,
				cloudCover:               h.CloudCoverGfsGraphcast025,
				cloudCoverLow:            h.CloudCoverLowGfsGraphcast025,
				cloudCoverMid:            h.CloudCoverMidGfsGraphcast025,
				cloudCoverHigh:           h.CloudCoverHighGfsGraphcast025,
				visibility:               h.VisibilityGfsGraphcast025,
				windSpeed:                h.WindSpeed10MGfsGraphcast025,
				windDirection:            h.WindDirection10MGfsGraphcast025,
				windGusts:                h.WindGusts10MGfsGraphcast025,
				relativeHumidity:         h.RelativeHumidity2MGfsGraphcast025,
				rain:                     h.RainGfsGraphcast025,
				showers:                  h.ShowersGfsGraphcast025,
				snowfall:                 h.SnowfallGfsGraphcast025,
				snowDepth:                h.SnowDepthGfsGraphcast025,
			},
			daily: dailyColumns{
				snowfallWaterEquivalentSum: d.SnowfallWaterEquivalentSumGfsGraphcast025,
				weatherCode:                d.WeatherCodeGfsGraphcast025,
				sunrise:                    d.SunriseGfsGraphcast025,
				sunset:                     d.SunsetGfsGraphcast025,
				windDirectionDominant:      d.WindDirection10MDominantGfsGraphcast025,
			},
		},
		{
			model: ModelEcmwfAifs025Single,
			hourly: hourlyColumns{
				freezingLevelHeight:      h.FreezingLevelHeightEcmwfAifs025Single,
				isDay:                    h.IsDayEcmwfAifs025Single,
				temperature:              h.Temperature2MEcmwfAifs025Single,
				weatherCode:              h.WeatherCodeEcmwfAifs025Single,
				apparentTemperature:      h.ApparentTemperatureEcmwfAifs025Single,
				precipitationProbability: h.PrecipitationProbabilityEcmwfAifs025Single,
				precipitation:            h.PrecipitationEcmwfAifs025Single,
				cloudCover:               h.CloudCoverEcmwfAifs025Single,
				cloudCoverLow:            h.CloudCoverLowEcmwfAifs025Single,
				cloudCoverMid:            h.CloudCoverMidEcmwfAifs025Single,
				cloudCoverHigh:           h.CloudCoverHighEcmwfAifs025Single,
				visibility:               h.VisibilityEcmwfAifs025Single,
				windSpeed:                h.WindSpeed10MEcmwfAifs025Single,
				windDirection:            h.WindDirection10MEcmwfAifs025Single,
				windGusts:                h.WindGusts10MEcmwfAifs025Single,
				relativeHumidity:         h.RelativeHumidity2MEcmwfAifs025Single,
				rain:                     h.RainEcmwfAifs025Single,
				showers:                  h.ShowersEcmwfAifs025Single,
				snowfall:                 h.SnowfallEcmwfAifs025Single,
				snowDepth:                h.SnowDepthEcmwfAifs025Single,
			},
			daily: dailyColumns{
				snowfallWaterEquivalentSum: d.SnowfallWaterEquivalentSumEcmwfAifs025Single,
				weatherCode:                d.WeatherCodeEcmwfAifs025Single,
				sunrise:                    d.SunriseEcmwfAifs025Single,
				sunset:                     d.SunsetEcmwfAifs025Single,
				windDirectionDominant:      d.WindDirection10MDominantEcmwfAifs025Single,
			},
		},
		{
			model: ModelNcepNamConus,
			hourly: hourlyColumns{
				freezingLevelHeight:      h.FreezingLevelHeightNcepNamConus,
				isDay:                    h.IsDayNcepNamConus,
				temperature:              h.Temperature2MNcepNamConus,
				weatherCode:              h.WeatherCodeNcepNamConus,
				apparentTemperature:      h.ApparentTemperatureNcepNamConus,
				precipitationProbability: h.PrecipitationProbabilityNcepNamConus,
				precipitation:            h.PrecipitationNcepNamConus,
				cloudCover:               h.CloudCoverNcepNamConus,
				cloudCoverLow:            h.CloudCoverLowNcepNamConus,
				cloudCoverMid:            h.CloudCoverMidNcepNamConus,
				cloudCoverHigh:           h.CloudCoverHighNcepNamConus,
				visibility:               h.VisibilityNcepNamConus,
				windSpeed:                h.WindSpeed10MNcepNamConus,
				windDirection:            h.WindDirection10MNcepNamConus,
				windGusts:                h.WindGusts10MNcepNamConus,
				relativeHumidity:         h.RelativeHumidity2MNcepNamConus,
				rain:                     h.RainNcepNamConus,
				showers:                  h.ShowersNcepNamConus,
				snowfall:                 h.SnowfallNcepNamConus,
				snowDepth:                h.SnowDepthNcepNamConus,
			},
			daily: dailyColumns{
				snowfallWaterEquivalentSum: d.SnowfallWaterEquivalentSumNcepNamConus,
				weatherCode:                d.WeatherCodeNcepNamConus,
				sunrise:                    d.SunriseNcepNamConus,
				sunset:                     d.SunsetNcepNamConus,
				windDirectionDominant:      d.WindDirection10MDominantNcepNamConus,
			},
		},
	}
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
func presentAt(column []*float64, indexes []int) []float64 {
	present := make([]float64, 0, len(indexes))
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
		h.freezingLevelHeight, h.temperature, h.windSpeed, h.windGusts, h.precipitation, h.rain, h.showers, h.snowfall,
	} {
		if n := len(presentAt(column, hours)); n > 0 && n < len(hours) {
			return true
		}
	}
	return false
}

func identity[T any](v T) T { return v }
