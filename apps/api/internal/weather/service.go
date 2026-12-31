package weather

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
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
	// GetForecastAtElevation is the point's forecast at another elevation, worked out from the forecast at
	// the point's own elevation with no Open-Meteo call for the other one (MEDI-348). ErrElevationOutOfRange
	// means the elevation is outside 0 to 20,500 ft or more than 6,000 ft from the point's own.
	GetForecastAtElevation(point types.ForecastPoint, elevationFeet float64) (*Forecast, error)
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
// The days are the dates of the hours, in order. The point's conditions come from apiResponse.Conditions,
// matched to the hours by time; without them the forecast is the same with no conditions.
func mapForecastAPIResponseToForecast(forecastPoint types.ForecastPoint, primaryModel string, apiResponse *openmeteo.ForecastAPIResponse, now time.Time) (*Forecast, error) {
	// Snowfall is snow depth from each model's water at the hour's ratio, not Open-Meteo's 7:1 (ADR-0109).
	columns, ratios, ratioSources := snowColumns(apiResponse)
	return mapForecastColumns(forecastPoint, primaryModel, apiResponse, now, columns, ratios, ratioSources, apiResponse.Conditions)
}

// mapForecastColumns maps the answer's times with the given model columns, snow ratios and point
// conditions: the answer's own, or ones worked out for another elevation (MEDI-348).
func mapForecastColumns(forecastPoint types.ForecastPoint, primaryModel string, apiResponse *openmeteo.ForecastAPIResponse, now time.Time,
	columns []modelColumns, ratios []float64, ratioSources []SnowRatioSource, pointConditions *openmeteo.ConditionsAPIResponse,
) (*Forecast, error) {
	forecast := &Forecast{
		Timestamp:     now.UTC(),
		FetchedAt:     apiResponse.FetchedAt,
		ForecastPoint: forecastPoint,
		Timezone:      apiResponse.Timezone,
		PrimaryModel:  primaryModel,
		HasConditions: apiResponse.Conditions != nil,
	}

	location, err := time.LoadLocation(apiResponse.Timezone)
	if err != nil {
		return nil, fmt.Errorf("failed to load timezone location %s: %w", apiResponse.Timezone, err)
	}
	currentTime := now.In(location)

	conditions := newConditionsIndex(pointConditions, location)

	// Parse the hourly times once. Index of the most recent hour at or before now, and the hours of each day.
	nowIndex := 0
	hourStarts := make(map[int]time.Time, len(apiResponse.Hourly.Time))
	hoursByDay := make(map[string][]int)
	var days []string
	for i, t := range apiResponse.Hourly.Time {
		parsedTime, err := time.ParseInLocation("2006-01-02T15:04", t, location)
		if err != nil {
			continue
		}
		hourStarts[i] = parsedTime
		day := parsedTime.Format(time.DateOnly)
		if _, seen := hoursByDay[day]; !seen {
			days = append(days, day)
		}
		hoursByDay[day] = append(hoursByDay[day], i)
		if !parsedTime.After(currentTime) {
			nowIndex = i
		}
	}

	forecast.CurrentConditions = mapCurrentConditions(columns, nowIndex)

	dailyForecasts := make([]DailyForecast, 0, len(days))
	for _, day := range days {
		dayTime, err := time.ParseInLocation(time.DateOnly, day, location)
		if err != nil {
			continue
		}

		hourIndexes := hoursByDay[day]
		hourlyForecasts := make([]HourlyForecast, 0, len(hourIndexes))
		for _, j := range hourIndexes {
			hf := mapHourlyForecast(columns, j, hourStarts[j])
			hf.SnowRatio = ratios[j]
			hf.SnowRatioSource = ratioSources[j]
			hf.Conditions = conditions.hour(apiResponse.Hourly.Time[j])
			hourlyForecasts = append(hourlyForecasts, hf)
		}

		dailyForecast := mapDailyForecast(columns, hourIndexes)
		dailyForecast.Timestamp = dayTime
		dailyForecast.HourlyForecasts = hourlyForecasts
		dailyForecast.Sunrise, dailyForecast.Sunset = conditions.sun(day)
		dailyForecasts = append(dailyForecasts, dailyForecast)
	}

	forecast.DailyForecasts = dailyForecasts

	return forecast, nil
}

func mapCurrentConditions(columns []modelColumns, i int) CurrentConditions {
	cc := CurrentConditions{
		Temperature: ModelValues[types.Temperature]{},
		Wind:        ModelValues[types.Wind]{},
		CloudCover:  ModelValues[float64]{},
	}
	for _, c := range columns {
		m, h := c.model, c.hourly
		putAt(cc.Temperature, m, h.temperature, i, types.NewTemperatureFromFahrenheit)
		putWind(cc.Wind, m, h, i)
		putAt(cc.CloudCover, m, h.cloudCover, i, toPercentage)
	}
	return cc
}

func mapHourlyForecast(columns []modelColumns, j int, start time.Time) HourlyForecast {
	hf := HourlyForecast{
		Start:               start,
		End:                 start.Add(1 * time.Hour),
		FreezingLevelHeight: ModelValues[float64]{},
		Temperature:         ModelValues[types.Temperature]{},
		Precipitation:       ModelValues[types.Precipitation]{},
		CloudCover:          ModelValues[float64]{},
		Wind:                ModelValues[types.Wind]{},
		Snowfall:            ModelValues[types.Precipitation]{},
		SnowDepth:           ModelValues[types.SnowDepth]{},
		SnowWater:           ModelValues[types.Precipitation]{},
		RainWater:           ModelValues[types.Precipitation]{},
	}
	for _, c := range columns {
		m, h := c.model, c.hourly
		putAt(hf.FreezingLevelHeight, m, h.freezingLevelHeight, j, identity[float64])
		putAt(hf.Temperature, m, h.temperature, j, types.NewTemperatureFromFahrenheit)
		putAt(hf.Precipitation, m, h.precipitation, j, types.NewPrecipitationFromInches)
		putAt(hf.CloudCover, m, h.cloudCover, j, toPercentage)
		putWind(hf.Wind, m, h, j)
		putAt(hf.Snowfall, m, h.snowfall, j, types.NewPrecipitationFromInches)
		putAt(hf.SnowDepth, m, h.snowDepth, j, types.NewSnowDepthFromFeet)
		if snow, rain, ok := splitWater(modelInfo(m).OwnSnowfall, h, j); ok {
			hf.SnowWater[m] = types.NewPrecipitationFromInches(snow)
			hf.RainWater[m] = types.NewPrecipitationFromInches(rain)
		}
	}
	return hf
}

// splitWater splits hour j's water into snow water and rain water, in inches (ADR-0123). For NBM and RRFS,
// which send their own snowfall, rain water is their rain and snow water the rest of the water. For every
// other model snow water is the water that is snow at the point's temperature (splitSnowfall), and rain water the
// rest. Neither is ever below 0. Open-Meteo's showers are not used: in ECMWF and AIFS they include
// convective snow, so a cold storm showed as rain. ok is false when a value needed is missing.
func splitWater(ownSnowfall bool, h hourlyColumns, j int) (snow, rain float64, ok bool) {
	water, ok := valueAt(h.precipitation, j)
	if !ok {
		return 0, 0, false
	}
	if ownSnowfall {
		rain, ok := valueAt(h.rain, j)
		if !ok {
			return 0, 0, false
		}
		return max(0, water-rain), rain, true
	}
	snowfall, ok := valueAt(h.sevenToOneSnowfall, j)
	if !ok {
		return 0, 0, false
	}
	snow = snowfall / OpenMeteoSnowRatio
	return snow, max(0, water-snow), true
}

// mapDailyForecast maps the highs, lows and totals over the day's hours.
func mapDailyForecast(columns []modelColumns, hours []int) DailyForecast {
	df := DailyForecast{
		WindDominantDirection:        ModelValues[types.WindDirection]{},
		HighestFreezingLevelHeightFt: ModelValues[float64]{},
		LowestFreezingLevelHeightFt:  ModelValues[float64]{},
		HighTemperature:              ModelValues[types.Temperature]{},
		LowTemperature:               ModelValues[types.Temperature]{},
		TotalPrecipitation:           ModelValues[types.Precipitation]{},
		TotalSnowfall:                ModelValues[types.Precipitation]{},
		MaxWindSpeed:                 ModelValues[types.WindSpeed]{},
		MinWindSpeed:                 ModelValues[types.WindSpeed]{},
		MaxWindGusts:                 ModelValues[types.WindSpeed]{},
		MinWindGusts:                 ModelValues[types.WindSpeed]{},
		PartialDay:                   ModelValues[bool]{},
	}
	for _, c := range columns {
		m, h := c.model, c.hourly
		putAggregate(df.HighestFreezingLevelHeightFt, m, h.freezingLevelHeight, hours, maxFloat, identity[float64])
		putAggregate(df.LowestFreezingLevelHeightFt, m, h.freezingLevelHeight, hours, minFloat, identity[float64])
		putAggregate(df.HighTemperature, m, h.temperature, hours, maxFloat, types.NewTemperatureFromFahrenheit)
		putAggregate(df.LowTemperature, m, h.temperature, hours, minFloat, types.NewTemperatureFromFahrenheit)
		putAggregate(df.MaxWindSpeed, m, h.windSpeed, hours, maxFloat, types.NewWindSpeedFromMph)
		putAggregate(df.MinWindSpeed, m, h.windSpeed, hours, minFloat, types.NewWindSpeedFromMph)
		putAggregate(df.MaxWindGusts, m, h.windGusts, hours, maxFloat, types.NewWindSpeedFromMph)
		putAggregate(df.MinWindGusts, m, h.windGusts, hours, minFloat, types.NewWindSpeedFromMph)
		putAggregate(df.TotalPrecipitation, m, h.precipitation, hours, sum, types.NewPrecipitationFromInches)
		putAggregate(df.TotalSnowfall, m, h.snowfall, hours, sum, types.NewPrecipitationFromInches)
		if d, ok := meanWindDirection(h.windDirection, hours); ok {
			df.WindDominantDirection[m] = types.NewWindDirection(d)
		}

		if isPartialDay(h, hours) {
			df.PartialDay[m] = true
		}
	}
	return df
}

// meanWindDirection is meanDirection over the hours that have a direction.
func meanWindDirection(column []*int, hours []int) (int, bool) {
	return meanDirection(presentAt(column, hours))
}

// meanDirection is the mean of wind directions in degrees as unit vectors, in whole degrees, so 350° and 10°
// give 0°. ok is false when there are none or they cancel out.
func meanDirection(degrees []int) (int, bool) {
	var x, y float64
	for _, d := range degrees {
		rad := float64(d) * math.Pi / 180
		x += math.Sin(rad)
		y += math.Cos(rad)
	}
	if len(degrees) == 0 || math.Hypot(x, y) < 1e-6 {
		return 0, false
	}
	deg := math.Atan2(x, y) * 180 / math.Pi
	if deg < 0 {
		deg += 360
	}
	return int(math.Round(deg)) % 360, true
}

// conditionsIndex finds the point's conditions by local hour and date.
type conditionsIndex struct {
	resp     *openmeteo.ConditionsAPIResponse
	location *time.Location
	hours    map[string]int
	days     map[string]int
}

// newConditionsIndex indexes resp's hours and days; a nil resp gives no conditions.
func newConditionsIndex(resp *openmeteo.ConditionsAPIResponse, location *time.Location) conditionsIndex {
	idx := conditionsIndex{resp: resp, location: location}
	if resp == nil {
		return idx
	}
	idx.hours = make(map[string]int, len(resp.Hourly.Time))
	for i, t := range resp.Hourly.Time {
		idx.hours[t] = i
	}
	idx.days = make(map[string]int, len(resp.Daily.Time))
	for i, d := range resp.Daily.Time {
		idx.days[d] = i
	}
	return idx
}

// hour returns the conditions for the local hour t ("2006-01-02T15:04"), or nil when there are none.
func (c conditionsIndex) hour(t string) *PointConditions {
	i, ok := c.hours[t]
	if !ok {
		return nil
	}
	h := &c.resp.Hourly
	pc := &PointConditions{
		ApparentTemperatureF:     pointerAt(h.ApparentTemperature, i, identity[float64]),
		RelativeHumidity:         pointerAt(h.RelativeHumidity2M, i, toPercentage),
		PrecipitationProbability: pointerAt(h.PrecipitationProbability, i, toPercentage),
		CloudCoverLow:            pointerAt(h.CloudCoverLow, i, toPercentage),
		CloudCoverMid:            pointerAt(h.CloudCoverMid, i, toPercentage),
		CloudCoverHigh:           pointerAt(h.CloudCoverHigh, i, toPercentage),
		VisibilityFt:             pointerAt(h.Visibility, i, identity[float64]),
		WeatherCode:              pointerAt(h.WeatherCode, i, identity[int]),
		IsDay:                    pointerAt(h.IsDay, i, func(v int) bool { return v == 1 }),
	}
	return pc
}

// sun returns the date's sunrise and sunset, local to the point; nil for a time that is missing or does
// not parse.
func (c conditionsIndex) sun(date string) (*time.Time, *time.Time) {
	i, ok := c.days[date]
	if !ok {
		return nil, nil
	}
	return c.localTime(c.resp.Daily.Sunrise, i), c.localTime(c.resp.Daily.Sunset, i)
}

func (c conditionsIndex) localTime(column []*string, i int) *time.Time {
	v, ok := valueAt(column, i)
	if !ok {
		return nil
	}
	t, err := time.ParseInLocation("2006-01-02T15:04", v, c.location)
	if err != nil {
		return nil
	}
	return &t
}

// pointerAt is column[i] converted, or nil when it is missing.
func pointerAt[V, T any](column []*V, i int, convert func(V) T) *T {
	v, ok := valueAt(column, i)
	if !ok {
		return nil
	}
	out := convert(v)
	return &out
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

func toPercentage(value int) float64 {
	return float64(value) / 100.0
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
