package weather

import (
	"errors"
	"fmt"
	"log/slog"
	"medi/internal/config"
	"medi/internal/providers/nws"
	"medi/internal/providers/openmeteo"
	"medi/internal/timezone"
	"medi/internal/ttlcache"
	"medi/internal/types"
	"time"
)

type ForecastProvider interface {
	// GetForecast fetches the weather forecast for the given latitude, longitude, elevation, and timezone
	GetForecast(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) (*openmeteo.ForecastAPIResponse, error)
}

type ForecastDiscussionProvider interface {
	GetPoint(latitude, longitude float64) (*nws.PointAPIResponse, error)
	GetAreaForecastDiscussion(locationId string) (*nws.AFDAPIResponse, error)
}

type Service interface {
	GetForecast(point types.ForecastPoint) (*Forecast, error)
	// GetForecastDiscussion returns the NWS forecast discussion for a point. ErrNotCovered means NWS has
	// none for the point; ErrInvalidLatitude and ErrInvalidLongitude mean the coordinates are out of range.
	GetForecastDiscussion(latitude, longitude float64) (*ForecastDiscussion, error)
}

type weatherService struct {
	forecastProvider           ForecastProvider
	forecastDiscussionProvider ForecastDiscussionProvider
	timezoneService            timezone.Service
	cfg                        *config.Config
	logger                     *slog.Logger
	// now returns the current time. Tests replace it so "current conditions" do not depend on the real clock.
	now func() time.Time
	// offices maps a point to its NWS forecast office; discussions maps an office to its latest text.
	offices     *ttlcache.Cache[string]
	discussions *ttlcache.Cache[*ForecastDiscussion]
}

// NewWeatherService builds the forecast service. budget is the daily call budget shared with every other
// Open-Meteo caller, such as the probability service. store saves answers for other processes; nil keeps
// them in memory only.
func NewWeatherService(config *config.Config, logger *slog.Logger, budget *openmeteo.DailyBudget, store openmeteo.Store) (Service, error) {
	return NewWeatherServiceWithCache(config, logger, NewForecastCache(config, logger, budget, store))
}

// NewForecastCache is the cached Open-Meteo forecast client. Nothing calls Open-Meteo except through it, or
// another caching client, and the daily budget (ADR-0048). The today service reads the same cache. store is
// the second level behind its memory, shared with the digest and later API instances (ADR-0115); nil
// keeps answers in memory only.
func NewForecastCache(config *config.Config, logger *slog.Logger, budget *openmeteo.DailyBudget, store openmeteo.Store) *openmeteo.CachingClient {
	return openmeteo.NewCachingClient(
		openmeteo.NewClient(logger, config.App.UserAgent),
		budget,
		openmeteo.CacheOptions{TTL: config.OpenMeteo.CacheTTL, StaleTTL: config.OpenMeteo.StaleTTL, Store: store},
		logger,
	)
}

// NewWeatherServiceWithCache builds the forecast service over a forecast cache from NewForecastCache.
func NewWeatherServiceWithCache(config *config.Config, logger *slog.Logger, forecasts *openmeteo.CachingClient) (Service, error) {
	tzSvc, err := timezone.NewService()
	if err != nil {
		return nil, fmt.Errorf("failed to create timezone service: %w", err)
	}
	return NewWeatherServiceWithProvider(forecasts, nws.NewClient(logger, config.App.UserAgent), tzSvc, config, logger), nil
}

func NewWeatherServiceWithProvider(
	forecastProvider ForecastProvider,
	forecastDiscussionProvider ForecastDiscussionProvider,
	timezoneService timezone.Service,
	cfg *config.Config,
	logger *slog.Logger,
) Service {
	return NewWeatherServiceWithClock(forecastProvider, forecastDiscussionProvider, timezoneService, cfg, logger, time.Now)
}

// NewWeatherServiceWithClock is NewWeatherServiceWithProvider with the clock it reads, so tests in other
// packages can build the service on fixtures without the real clock.
func NewWeatherServiceWithClock(
	forecastProvider ForecastProvider,
	forecastDiscussionProvider ForecastDiscussionProvider,
	timezoneService timezone.Service,
	cfg *config.Config,
	logger *slog.Logger,
	now func() time.Time,
) Service {
	return &weatherService{
		forecastProvider:           forecastProvider,
		forecastDiscussionProvider: forecastDiscussionProvider,
		timezoneService:            timezoneService,
		cfg:                        cfg,
		logger:                     logger.With("component", "weather-service"),
		now:                        now,
		offices:                    ttlcache.New[string](MaxCachedOffices),
		discussions:                ttlcache.New[*ForecastDiscussion](MaxCachedDiscussions),
	}
}

func (s *weatherService) GetForecast(forecastPoint types.ForecastPoint) (*Forecast, error) {
	// TODO validate forecastPoint data
	forecastDays := s.cfg.App.ForecastDays

	// TODO improve model selection logic and coordination
	primaryModel := ModelGfsSeamless

	// Look up timezone for the location
	tz, err := s.timezoneService.GetTimezone(forecastPoint.Coordinates.Latitude, forecastPoint.Coordinates.Longitude)
	if err != nil {
		s.logger.Error("failed to determine timezone",
			"latitude", forecastPoint.Coordinates.Latitude,
			"longitude", forecastPoint.Coordinates.Longitude,
			"error", err,
		)
		return nil, fmt.Errorf("failed to determine timezone: %w", err)
	}

	s.logger.Debug("determined timezone for location",
		"latitude", forecastPoint.Coordinates.Latitude,
		"longitude", forecastPoint.Coordinates.Longitude,
		"timezone", tz,
	)

	// Get forecast with timezone
	apiResponse, err := s.forecastProvider.GetForecast(
		forecastPoint.Coordinates.Latitude,
		forecastPoint.Coordinates.Longitude,
		forecastPoint.Elevation.Meters,
		forecastDays,
		tz,
	)
	if errors.Is(err, openmeteo.ErrDailyLimit) {
		// Not a failure: the daily call cap is used up and no recent answer was cached. Callers check
		// errors.Is(err, openmeteo.ErrDailyLimit).
		s.logger.Warn("open-meteo daily limit reached", "error", err)
		return nil, fmt.Errorf("failed to get forecast: %w", err)
	}
	if err != nil {
		s.logger.Error("failed to get forecast from provider", "error", err)
		return nil, fmt.Errorf("failed to get forecast: %w", err)
	}

	return mapForecastAPIResponseToForecast(forecastPoint, primaryModel, apiResponse, s.now())
}

// mapForecastAPIResponseToForecast maps an Open-Meteo response to the domain forecast.
// now picks the hour used for current conditions: the latest hourly entry at or before it.
//
// A model with no value for a time (null, an absent column or a column shorter than the time list) is left
// out of that time's ModelValues, never reported as 0. Daily highs, lows and totals use only the hours
// present; a day with none has no value for that model, and a day with only some is marked in PartialDay.
func mapForecastAPIResponseToForecast(forecastPoint types.ForecastPoint, primaryModel string, apiResponse *openmeteo.ForecastAPIResponse, now time.Time) (*Forecast, error) {
	forecast := &Forecast{
		Timestamp:     now.UTC(),
		FetchedAt:     apiResponse.FetchedAt,
		ForecastPoint: forecastPoint,
		Timezone:      apiResponse.Timezone,
		PrimaryModel:  primaryModel,
	}

	location, err := time.LoadLocation(apiResponse.Timezone)
	if err != nil {
		return nil, fmt.Errorf("failed to load timezone location %s: %w", apiResponse.Timezone, err)
	}
	currentTime := now.In(location)

	// Snowfall is snow depth from each model's water at the hour's ratio, not Open-Meteo's 7:1 (ADR-0109).
	columns, ratios, ratioSources := snowColumns(apiResponse)

	// Parse the hourly times once. Index of the most recent hour at or before now, and the hours of each day.
	nowIndex := 0
	hourStarts := make(map[int]time.Time, len(apiResponse.Hourly.Time))
	hoursByDay := make(map[string][]int)
	for i, t := range apiResponse.Hourly.Time {
		parsedTime, err := time.ParseInLocation("2006-01-02T15:04", t, location)
		if err != nil {
			continue
		}
		hourStarts[i] = parsedTime
		day := parsedTime.Format("2006-01-02")
		hoursByDay[day] = append(hoursByDay[day], i)
		if !parsedTime.After(currentTime) {
			nowIndex = i
		}
	}

	forecast.CurrentConditions = mapCurrentConditions(columns, nowIndex)

	dailyForecasts := make([]DailyForecast, 0, len(apiResponse.Daily.Time))
	for i, day := range apiResponse.Daily.Time {
		dayTime, err := time.ParseInLocation("2006-01-02", day, location)
		if err != nil {
			continue
		}

		hourIndexes := hoursByDay[dayTime.Format("2006-01-02")]
		hourlyForecasts := make([]HourlyForecast, 0, len(hourIndexes))
		for _, j := range hourIndexes {
			hf := mapHourlyForecast(columns, j, hourStarts[j])
			hf.SnowRatio = ratios[j]
			hf.SnowRatioSource = ratioSources[j]
			hourlyForecasts = append(hourlyForecasts, hf)
		}

		dailyForecast := mapDailyForecast(columns, i, hourIndexes)
		dailyForecast.Timestamp = dayTime
		dailyForecast.HourlyForecasts = hourlyForecasts
		dailyForecasts = append(dailyForecasts, dailyForecast)
	}

	forecast.DailyForecasts = dailyForecasts

	return forecast, nil
}

func mapCurrentConditions(columns []modelColumns, i int) CurrentConditions {
	cc := CurrentConditions{
		Temperature:      ModelValues[types.Temperature]{},
		Weather:          ModelValues[types.Weather]{},
		Wind:             ModelValues[types.Wind]{},
		Visibility:       ModelValues[float64]{},
		CloudCover:       ModelValues[float64]{},
		RelativeHumidity: ModelValues[float64]{},
		CloudCoverLow:    ModelValues[float64]{},
		CloudCoverMid:    ModelValues[float64]{},
		CloudCoverHigh:   ModelValues[float64]{},
	}
	for _, c := range columns {
		m, h := c.model, c.hourly
		putAt(cc.Temperature, m, h.temperature, i, types.NewTemperatureFromFahrenheit)
		putAt(cc.Weather, m, h.weatherCode, i, types.NewWeather)
		putWind(cc.Wind, m, h, i)
		putAt(cc.Visibility, m, h.visibility, i, identity[float64])
		putAt(cc.CloudCover, m, h.cloudCover, i, toPercentage)
		putAt(cc.RelativeHumidity, m, h.relativeHumidity, i, toPercentage)
		putAt(cc.CloudCoverLow, m, h.cloudCoverLow, i, toPercentage)
		putAt(cc.CloudCoverMid, m, h.cloudCoverMid, i, toPercentage)
		putAt(cc.CloudCoverHigh, m, h.cloudCoverHigh, i, toPercentage)
	}
	return cc
}

func mapHourlyForecast(columns []modelColumns, j int, start time.Time) HourlyForecast {
	hf := HourlyForecast{
		Start:                    start,
		End:                      start.Add(1 * time.Hour),
		FreezingLevelHeight:      ModelValues[float64]{},
		IsDay:                    ModelValues[bool]{},
		Weather:                  ModelValues[types.Weather]{},
		Temperature:              ModelValues[types.Temperature]{},
		ApparentTemperature:      ModelValues[types.Temperature]{},
		PrecipitationProbability: ModelValues[float64]{},
		Precipitation:            ModelValues[types.Precipitation]{},
		CloudCover:               ModelValues[float64]{},
		CloudCoverLow:            ModelValues[float64]{},
		CloudCoverMid:            ModelValues[float64]{},
		CloudCoverHigh:           ModelValues[float64]{},
		Visibility:               ModelValues[float64]{},
		Wind:                     ModelValues[types.Wind]{},
		RelativeHumidity:         ModelValues[float64]{},
		Rainfall:                 ModelValues[types.Precipitation]{},
		Showers:                  ModelValues[types.Precipitation]{},
		Snowfall:                 ModelValues[types.Precipitation]{},
		SnowDepth:                ModelValues[types.SnowDepth]{},
		LiquidPrecipitation:      ModelValues[types.Precipitation]{},
	}
	for _, c := range columns {
		m, h := c.model, c.hourly
		putAt(hf.FreezingLevelHeight, m, h.freezingLevelHeight, j, identity[float64])
		putAt(hf.IsDay, m, h.isDay, j, func(v int) bool { return v == 1 })
		putAt(hf.Weather, m, h.weatherCode, j, types.NewWeather)
		putAt(hf.Temperature, m, h.temperature, j, types.NewTemperatureFromFahrenheit)
		putAt(hf.ApparentTemperature, m, h.apparentTemperature, j, types.NewTemperatureFromFahrenheit)
		putAt(hf.PrecipitationProbability, m, h.precipitationProbability, j, toPercentage)
		putAt(hf.Precipitation, m, h.precipitation, j, types.NewPrecipitationFromInches)
		putAt(hf.CloudCover, m, h.cloudCover, j, toPercentage)
		putAt(hf.CloudCoverLow, m, h.cloudCoverLow, j, toPercentage)
		putAt(hf.CloudCoverMid, m, h.cloudCoverMid, j, toPercentage)
		putAt(hf.CloudCoverHigh, m, h.cloudCoverHigh, j, toPercentage)
		putAt(hf.Visibility, m, h.visibility, j, identity[float64])
		putWind(hf.Wind, m, h, j)
		putAt(hf.RelativeHumidity, m, h.relativeHumidity, j, toPercentage)
		putAt(hf.Rainfall, m, h.rain, j, types.NewPrecipitationFromInches)
		putAt(hf.Showers, m, h.showers, j, types.NewPrecipitationFromInches)
		putAt(hf.Snowfall, m, h.snowfall, j, types.NewPrecipitationFromInches)
		putAt(hf.SnowDepth, m, h.snowDepth, j, types.NewSnowDepthFromFeet)

		putLiquid(hf.LiquidPrecipitation, m, h, hf.Rainfall, hf.Showers)
	}
	return hf
}

// mapDailyForecast maps day i's daily columns, and the highs, lows and totals over the day's hours.
func mapDailyForecast(columns []modelColumns, i int, hours []int) DailyForecast {
	df := DailyForecast{
		Weather:                      ModelValues[types.Weather]{},
		SnowfallWaterEquivalentSum:   ModelValues[float64]{},
		Sunrise:                      ModelValues[time.Time]{},
		Sunset:                       ModelValues[time.Time]{},
		WindDominantDirection:        ModelValues[types.WindDirection]{},
		HighestFreezingLevelHeightFt: ModelValues[float64]{},
		LowestFreezingLevelHeightFt:  ModelValues[float64]{},
		HighTemperature:              ModelValues[types.Temperature]{},
		LowTemperature:               ModelValues[types.Temperature]{},
		TotalPrecipitation:           ModelValues[types.Precipitation]{},
		TotalRainfall:                ModelValues[types.Precipitation]{},
		TotalShowers:                 ModelValues[types.Precipitation]{},
		TotalSnowfall:                ModelValues[types.Precipitation]{},
		TotalLiquidPrecipitation:     ModelValues[types.Precipitation]{},
		MaxWindSpeed:                 ModelValues[types.WindSpeed]{},
		MinWindSpeed:                 ModelValues[types.WindSpeed]{},
		MaxWindGusts:                 ModelValues[types.WindSpeed]{},
		MinWindGusts:                 ModelValues[types.WindSpeed]{},
		PartialDay:                   ModelValues[bool]{},
	}
	for _, c := range columns {
		m, d, h := c.model, c.daily, c.hourly
		putAt(df.Weather, m, d.weatherCode, i, types.NewWeather)
		putAt(df.SnowfallWaterEquivalentSum, m, d.snowfallWaterEquivalentSum, i, identity[float64])
		putTime(df.Sunrise, m, d.sunrise, i)
		putTime(df.Sunset, m, d.sunset, i)
		putAt(df.WindDominantDirection, m, d.windDirectionDominant, i, types.NewWindDirection)

		putAggregate(df.HighestFreezingLevelHeightFt, m, h.freezingLevelHeight, hours, maxFloat, identity[float64])
		putAggregate(df.LowestFreezingLevelHeightFt, m, h.freezingLevelHeight, hours, minFloat, identity[float64])
		putAggregate(df.HighTemperature, m, h.temperature, hours, maxFloat, types.NewTemperatureFromFahrenheit)
		putAggregate(df.LowTemperature, m, h.temperature, hours, minFloat, types.NewTemperatureFromFahrenheit)
		putAggregate(df.MaxWindSpeed, m, h.windSpeed, hours, maxFloat, types.NewWindSpeedFromMph)
		putAggregate(df.MinWindSpeed, m, h.windSpeed, hours, minFloat, types.NewWindSpeedFromMph)
		putAggregate(df.MaxWindGusts, m, h.windGusts, hours, maxFloat, types.NewWindSpeedFromMph)
		putAggregate(df.MinWindGusts, m, h.windGusts, hours, minFloat, types.NewWindSpeedFromMph)
		putAggregate(df.TotalRainfall, m, h.rain, hours, sum, types.NewPrecipitationFromInches)
		putAggregate(df.TotalPrecipitation, m, h.precipitation, hours, sum, types.NewPrecipitationFromInches)
		putAggregate(df.TotalShowers, m, h.showers, hours, sum, types.NewPrecipitationFromInches)
		putAggregate(df.TotalSnowfall, m, h.snowfall, hours, sum, types.NewPrecipitationFromInches)

		putLiquid(df.TotalLiquidPrecipitation, m, h, df.TotalRainfall, df.TotalShowers)

		if isPartialDay(h, hours) {
			df.PartialDay[m] = true
		}
	}
	return df
}

// putLiquid sets the model's liquid precipitation, rain plus showers. A model that never sends one of the two
// (a model may send no showers) uses the other alone. When it sends both but one is missing here, the sum would be
// too low, so the model is left out.
func putLiquid(values ModelValues[types.Precipitation], model string, h hourlyColumns, rainfall, showers ModelValues[types.Precipitation]) {
	rain, rainOK := rainfall[model]
	shower, showerOK := showers[model]
	if !rainOK && !showerOK {
		return
	}
	if (!rainOK && hasAnyValue(h.rain)) || (!showerOK && hasAnyValue(h.showers)) {
		return
	}
	values[model] = types.NewPrecipitationFromInches(rain.Inches + shower.Inches)
}

// putWind sets the model's wind when it has both speed and direction. Missing gusts are -1, as before.
func putWind(values ModelValues[types.Wind], model string, h hourlyColumns, i int) {
	speed, speedOK := valueAt(h.windSpeed, i)
	direction, directionOK := valueAt(h.windDirection, i)
	if !speedOK || !directionOK {
		return
	}
	gusts, gustsOK := valueAt(h.windGusts, i)
	if !gustsOK {
		gusts = -1
	}
	values[model] = types.NewWind(speed, gusts, direction)
}

// putTime sets the model's time when Open-Meteo gave one that parses.
func putTime(values ModelValues[time.Time], model string, column []*string, i int) {
	v, ok := valueAt(column, i)
	if !ok {
		return
	}
	if t := toTime(v); !t.IsZero() {
		values[model] = t
	}
}

func toPercentage(value int) float64 {
	return float64(value) / 100.0
}

func toTime(value string) time.Time {
	if t, err := time.Parse("2006-01-02T15:04", value); err == nil {
		return t
	}

	return time.Time{}
}

func minFloat(value []float64) float64 {
	if len(value) == 0 {
		return -1
	}

	minValue := value[0]
	for _, v := range value {
		if v < minValue {
			minValue = v
		}
	}
	return minValue
}

func maxFloat(value []float64) float64 {
	if len(value) == 0 {
		return -1
	}

	maxValue := value[0]
	for _, v := range value {
		if v > maxValue {
			maxValue = v
		}
	}
	return maxValue
}

func sum(value []float64) float64 {
	total := 0.0
	for _, v := range value {
		total += v
	}
	return total
}
