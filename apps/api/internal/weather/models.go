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
	ModelNcepAigfs025       = "NcepAigfs025"
	ModelIconSeamless       = "IconSeamless"
	ModelNcepRrfsConus      = "NcepRrfsConus"
)

// ModelKind says how a model is made.
type ModelKind string

const (
	// ModelKindBlend mixes other models' output (NBM).
	ModelKindBlend ModelKind = "blend"
	// ModelKindConventional solves the physics of the atmosphere.
	ModelKindConventional ModelKind = "conventional"
	// ModelKindAI is a machine-learned model (AIFS, AIGFS).
	ModelKindAI ModelKind = "ai"
)

// ModelInfo names a weather model for people.
type ModelInfo struct {
	// ID is the model name constant, the key in ModelValues.
	ID string
	// Name is the short name shown to people.
	Name string
	Kind ModelKind
	// InConsensus is false for a model left out of every low, middle and high across models (the page's
	// shading and headline, and the snow ratio's median temperature). It is still shown as its own line.
	// AIGFS is out: against 28 SNOTEL stations in November and December 2026 it gave 33% to 250% of the
	// measured water by site, the least consistent of the eight (ADR-0123).
	InConsensus bool
	// OwnSnowfall is true for a model whose snowfall comes with its own snow ratio (NBM, RRFS): Medi keeps it
	// as sent and never converts it (ADR-0109).
	OwnSnowfall bool
}

// AllModels lists every model the service asks Open-Meteo for, in the order the page shows them.
var AllModels = []ModelInfo{
	{ID: ModelNcepNbmConus, Name: "NBM", Kind: ModelKindBlend, InConsensus: true, OwnSnowfall: true},
	{ID: ModelEcmwIfs, Name: "ECMWF", Kind: ModelKindConventional, InConsensus: true},
	{ID: ModelEcmwfAifs025Single, Name: "AIFS", Kind: ModelKindAI, InConsensus: true},
	{ID: ModelGfsSeamless, Name: "GFS", Kind: ModelKindConventional, InConsensus: true},
	{ID: ModelNcepAigfs025, Name: "AIGFS", Kind: ModelKindAI, InConsensus: false},
	{ID: ModelGemSeamless, Name: "GEM", Kind: ModelKindConventional, InConsensus: true},
	{ID: ModelIconSeamless, Name: "ICON", Kind: ModelKindConventional, InConsensus: true},
	{ID: ModelNcepRrfsConus, Name: "RRFS", Kind: ModelKindConventional, InConsensus: true, OwnSnowfall: true},
}

// modelInfo returns the model's entry in AllModels; an unknown model is in consensus with no own snowfall.
func modelInfo(id string) ModelInfo {
	for _, m := range AllModels {
		if m.ID == id {
			return m
		}
	}
	return ModelInfo{ID: id, Name: id, Kind: ModelKindConventional, InConsensus: true}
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
	// HasConditions is false when the point's conditions (the second Open-Meteo request) did not come back:
	// every hour's Conditions and every day's Sunrise and Sunset are then nil.
	HasConditions bool
	// Derived is set when the forecast was worked out at another elevation from the one at the point's own
	// (MEDI-348); ForecastPoint then carries the other elevation. Nil for a forecast as fetched.
	Derived *DerivedElevation
}

type CurrentConditions struct {
	Temperature ModelValues[types.Temperature]
	Wind        ModelValues[types.Wind]
	CloudCover  ModelValues[float64]
}

// PointConditions is one hour's single value set for the point, from Open-Meteo's best match rather than
// each model. A nil field is a value Open-Meteo did not send.
type PointConditions struct {
	ApparentTemperatureF     *float64
	RelativeHumidity         *float64 // 0 to 1
	PrecipitationProbability *float64 // 0 to 1
	CloudCoverLow            *float64 // 0 to 1
	CloudCoverMid            *float64 // 0 to 1
	CloudCoverHigh           *float64 // 0 to 1
	VisibilityFt             *float64
	WeatherCode              *int
	IsDay                    *bool
}

type DailyForecast struct {
	Timestamp       time.Time
	HourlyForecasts []HourlyForecast

	// Sunrise and Sunset are the point's, local to it; nil when the conditions did not come back.
	Sunrise *time.Time
	Sunset  *time.Time
	// WindDominantDirection is the mean of the day's hourly wind directions as unit vectors.
	WindDominantDirection ModelValues[types.WindDirection]

	HighestFreezingLevelHeightFt ModelValues[float64]
	LowestFreezingLevelHeightFt  ModelValues[float64]
	HighTemperature              ModelValues[types.Temperature]
	LowTemperature               ModelValues[types.Temperature]
	TotalPrecipitation           ModelValues[types.Precipitation]
	TotalSnowfall                ModelValues[types.Precipitation]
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
	// NBM and RRFS, whose own snowfall is kept (ADR-0109).
	SnowRatio float64
	// SnowRatioSource says where SnowRatio came from: NBM's own ratio, Medi's temperature and warm wind rule or the default.
	// When the forecast is Derived, it says where the ratio started before it was changed for the temperature.
	SnowRatioSource     SnowRatioSource
	FreezingLevelHeight ModelValues[float64]
	Temperature         ModelValues[types.Temperature]
	Precipitation       ModelValues[types.Precipitation]
	CloudCover          ModelValues[float64]
	Wind                ModelValues[types.Wind]
	Snowfall            ModelValues[types.Precipitation]
	SnowDepth           ModelValues[types.SnowDepth]
	// SnowWater and RainWater split Precipitation into the water that fell as snow and as rain (ADR-0123).
	SnowWater ModelValues[types.Precipitation]
	RainWater ModelValues[types.Precipitation]

	// Conditions is the point's single value set for the hour; nil when it did not come back.
	Conditions *PointConditions
}
