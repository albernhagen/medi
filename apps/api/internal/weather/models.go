package weather

import (
	"medi/internal/types"
	"time"
)

const (
	TimezoneDenver = "America/Denver"
)

// Weather model names
const (
	ModelGemSeamless        = "GemSeamless"
	ModelEcmwIfs            = "EcmwIfs"
	ModelGfsSeamless        = "GfsSeamless"
	ModelNcepNbmConus       = "NcepNbmConus"
	ModelEcmwfAifs025Single = "EcmwfAifs025Single"
)

// ModelInfo names a weather model for people.
type ModelInfo struct {
	// ID is the model name constant, the key in ModelValues.
	ID string
	// Name is the short name shown to people.
	Name string
}

// AllModels lists every model the service asks Open-Meteo for, in the order design.md draws them: the four
// named models (NBM, ECMWF, GEM, GFS) first, then the rest.
var AllModels = []ModelInfo{
	{ID: ModelNcepNbmConus, Name: "NBM"},
	{ID: ModelEcmwIfs, Name: "ECMWF"},
	{ID: ModelGemSeamless, Name: "GEM"},
	{ID: ModelGfsSeamless, Name: "GFS"},
	{ID: ModelEcmwfAifs025Single, Name: "AIFS"},
}

// ModelValues maps weather model names to their values
type ModelValues[T any] map[string]T

// GetForModel retrieves the value for a specific weather model
func (w ModelValues[T]) GetForModel(model string) (T, bool) {
	val, ok := w[model]
	return val, ok
}

// Models returns a slice of all model names in the map
func (w ModelValues[T]) Models() []string {
	models := make([]string, 0, len(w))
	for model := range w {
		models = append(models, model)
	}
	return models
}

// HasModel checks if a model exists in the map
func (w ModelValues[T]) HasModel(model string) bool {
	_, ok := w[model]
	return ok
}

type Forecast struct {
	Timestamp time.Time
	// FetchedAt is when the model data came from Open-Meteo. It can be up to 6 hours old when the daily
	// call limit is reached or Open-Meteo fails (ADR-0048); zero when the provider did not say.
	FetchedAt         time.Time
	ForecastPoint     types.ForecastPoint
	Timezone          string
	PrimaryModel      string
	CurrentConditions CurrentConditions
	DailyForecasts    []DailyForecast
}

type CurrentConditions struct {
	Temperature      ModelValues[types.Temperature]
	Weather          ModelValues[types.Weather]
	Wind             ModelValues[types.Wind]
	Visibility       ModelValues[float64]
	CloudCover       ModelValues[float64]
	RelativeHumidity ModelValues[float64]
	CloudCoverLow    ModelValues[float64]
	CloudCoverMid    ModelValues[float64]
	CloudCoverHigh   ModelValues[float64]
}

type DailyForecast struct {
	Timestamp       time.Time
	HourlyForecasts []HourlyForecast

	Weather                    ModelValues[types.Weather]
	SnowfallWaterEquivalentSum ModelValues[float64]
	Sunrise                    ModelValues[time.Time]
	Sunset                     ModelValues[time.Time]
	WindDominantDirection      ModelValues[types.WindDirection]

	HighestFreezingLevelHeightFt ModelValues[float64]
	LowestFreezingLevelHeightFt  ModelValues[float64]
	HighTemperature              ModelValues[types.Temperature]
	LowTemperature               ModelValues[types.Temperature]
	TotalPrecipitation           ModelValues[types.Precipitation]
	TotalRainfall                ModelValues[types.Precipitation]
	TotalShowers                 ModelValues[types.Precipitation]
	TotalSnowfall                ModelValues[types.Precipitation]
	TotalLiquidPrecipitation     ModelValues[types.Precipitation]
	MaxWindSpeed                 ModelValues[types.WindSpeed]
	MinWindSpeed                 ModelValues[types.WindSpeed]
	MaxWindGusts                 ModelValues[types.WindSpeed]
	MinWindGusts                 ModelValues[types.WindSpeed]

	// PartialDay is true for a model whose values stop or have gaps partway through the day. Its highs, lows and
	// totals cover only the hours it has, so a total is too low to show as the day's.
	PartialDay ModelValues[bool]
}

// TODO openmeteo precip note: Some variables like precipitation are calculated from the preceding hour as an average or sum.
type HourlyForecast struct {
	Start time.Time
	End   time.Time
	// SnowRatio is the inches of snow per inch of water used for this hour's snowfall, for every model but
	// NBM, whose own snowfall is kept (ADR-0109).
	SnowRatio float64
	// SnowRatioSource says where SnowRatio came from: NBM's own ratio, the models' temperature or the default.
	SnowRatioSource          SnowRatioSource
	FreezingLevelHeight      ModelValues[float64]
	IsDay                    ModelValues[bool]
	Weather                  ModelValues[types.Weather]
	Temperature              ModelValues[types.Temperature]
	ApparentTemperature      ModelValues[types.Temperature]
	PrecipitationProbability ModelValues[float64]
	Precipitation            ModelValues[types.Precipitation]
	CloudCover               ModelValues[float64]
	CloudCoverLow            ModelValues[float64]
	CloudCoverMid            ModelValues[float64]
	CloudCoverHigh           ModelValues[float64]
	Visibility               ModelValues[float64]
	Wind                     ModelValues[types.Wind]
	RelativeHumidity         ModelValues[float64]
	Rainfall                 ModelValues[types.Precipitation]
	Showers                  ModelValues[types.Precipitation]
	Snowfall                 ModelValues[types.Precipitation]
	SnowDepth                ModelValues[types.SnowDepth]

	// Sum of Rainfall and Showers
	LiquidPrecipitation ModelValues[types.Precipitation]
}
