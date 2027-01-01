package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"sync"
	"time"

	"medi/internal/config"
	"medi/internal/location"
	"medi/internal/providers/openmeteo"
	"medi/internal/types"
	"medi/internal/weather"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Claude's forecast tools (MEDI-832, ADR-0365): get_forecast and get_snow_chances. They give the forecast page's
// own numbers, from the caches the page uses, and spend any new Open-Meteo call from Claude's share of the day's
// cap. mcptools_places.go and mcptools_weather_words.go have the tools that read words and places.
const (
	// weatherToolMaxDays is how far the forecast and the chances go.
	weatherToolMaxDays = 14
	// weatherToolMaxDetailDays is the most days of hourly or per-model values one call gives.
	weatherToolMaxDetailDays = 3
	// chancesToolMaxPlaces is the most places one get_snow_chances call may ask for: a new one costs about 74
	// weighted Open-Meteo calls.
	chancesToolMaxPlaces = 3
	// weatherToolWait is how long a call waits for its places, under the web server's 60 seconds. One that isn't in
	// by then is marked failed; its answer still fills the cache.
	weatherToolWait = 45 * time.Second
	// weatherToolAtOnce is how many places are looked up at a time. Every Open-Meteo call is counted in one
	// Firestore document a day, where many writes at once get in each other's way.
	weatherToolAtOnce = 4
)

// Details of get_forecast and get_snow_chances.
const (
	detailDaily  = "daily"
	detailHourly = "hourly"
	detailModels = "models"
)

// Statuses of one place.
const (
	weatherPlaceOK         = "ok"
	weatherPlaceNotCovered = "not_covered"
	weatherPlaceFailed     = "failed"
)

// claudeWeather is what a tool that can call Open-Meteo uses in place of the app's own services. They answer from
// the same memory and the same saved answers, and spend from budget alone.
type claudeWeather struct {
	// budget is Claude's share of the API's daily Open-Meteo cap, one for every tool (weather.MCPShare). A tool
	// that needs an Open-Meteo client of its own gives it this budget.
	budget *openmeteo.DailyBudget
	// locations looks up a point; its fallback elevation is an Open-Meteo call.
	locations location.Service
	// forecasts is for GetForecast and GetForecastAtElevation. Discussions make no Open-Meteo call: read them from
	// app.weatherService, which has their cache.
	forecasts weather.Service
	chances   weather.ProbabilityService
}

// newClaudeWeather builds the services on the page's caches.
func newClaudeWeather(cfg *config.Config, logger *slog.Logger, share *openmeteo.DailyBudget, locations location.Service,
	forecasts *openmeteo.CachingClient, ensembles *openmeteo.EnsembleCachingClient, fits weather.StationFits,
) (claudeWeather, error) {
	svc, err := weather.NewWeatherServiceWithCache(cfg, logger, forecasts.SpendingFrom(share))
	if err != nil {
		return claudeWeather{}, err
	}
	// ensembles.Budget() is the ensembles' half of the cap, which holds for the page's and Claude's calls together,
	// so the forecast keeps the other half (ADR-0048, ADR-0052).
	claudeEnsembles := ensembles.SpendingFrom(share.AlsoWithin(ensembles.Budget()))
	return claudeWeather{
		budget: share, locations: locations, forecasts: svc,
		chances: weather.NewProbabilityServiceWithProvider(claudeEnsembles, svc, fits, logger),
	}, nil
}

type weatherToolPlace struct {
	snowToolPlace
	ElevationFeet *float64 `json:"elevationFeet,omitempty" jsonschema:"another elevation of the same place, in feet: 0 to 20,500 and within 6,000 of its own; the place's own when left out"`
}

// weatherToolRange is the days asked for.
type weatherToolRange struct {
	StartDate string `json:"startDate,omitempty" jsonschema:"first day, YYYY-MM-DD in the place's time zone; today when left out"`
	Days      *int   `json:"days,omitempty" jsonschema:"how many days: up to 14 (the default) with detail daily, up to 3 (the default) with any other"`
}

// length checks the range and returns how many days it is.
func (r weatherToolRange) length(detail string, now time.Time) (int, error) {
	most := weatherToolMaxDays
	if detail != detailDaily {
		most = weatherToolMaxDetailDays
	}
	days := most
	if r.Days != nil {
		days = *r.Days
	}
	if days < 1 || days > most {
		return 0, fmt.Errorf("days must be 1 to %d with detail %s, not %d", most, detail, days)
	}
	if r.StartDate == "" {
		return days, nil
	}
	start, err := time.Parse(time.DateOnly, r.StartDate)
	if err != nil {
		return 0, errors.New("startDate must be a day, YYYY-MM-DD")
	}
	// A day either way, because the place's date can differ from the UTC one.
	today := now.UTC().Truncate(24 * time.Hour)
	if start.Before(today.AddDate(0, 0, -1)) || start.After(today.AddDate(0, 0, weatherToolMaxDays)) {
		return 0, fmt.Errorf("startDate must be today or one of the %d days after it: the forecast goes %d days and has no past", weatherToolMaxDays-1, weatherToolMaxDays)
	}
	return days, nil
}

// dates lists the days, from startDate or else today in zone.
func (r weatherToolRange) dates(days int, now time.Time, zone string) []string {
	start, err := time.Parse(time.DateOnly, r.StartDate)
	if err != nil {
		if location, zoneErr := time.LoadLocation(zone); zoneErr == nil {
			now = now.In(location)
		}
		start = now
	}
	out := make([]string, days)
	for i := range out {
		out[i] = start.AddDate(0, 0, i).Format(time.DateOnly)
	}
	return out
}

type getForecastToolInput struct {
	Places []weatherToolPlace `json:"places" jsonschema:"1 to 10 places in the US or Canada; 1 with detail hourly or models"`
	Detail string             `json:"detail,omitempty" jsonschema:"daily (the default), hourly (the models together, hour by hour) or models (each model's own hours)"`
	weatherToolRange
}

type getForecastToolResult struct {
	Detail string                `json:"detail"`
	Places []weatherToolForecast `json:"places" jsonschema:"one entry for each place asked for, in the same order"`
	// ModelSets keeps the answer short: naming the models at every value would more than double it.
	ModelSets [][]string `json:"modelSets" jsonschema:"lists of model names; a number in a models list is a position here, from 0"`
	// Units are for the site's own shapes, whose field names have none.
	Units  *WeatherUnits `json:"units,omitempty" jsonschema:"units of conditions and byModel; every other field has its unit in its name"`
	Source WeatherSource `json:"source" jsonschema:"credit it with the numbers"`
}

// weatherToolPoint is the point an answer is for.
type weatherToolPoint struct {
	Place         string   `json:"place"`
	Latitude      float64  `json:"latitude"`
	Longitude     float64  `json:"longitude"`
	Status        string   `json:"status" jsonschema:"ok, not_covered (outside the US and Canada) or failed (see reason; the other places are not affected)"`
	Reason        string   `json:"reason,omitempty" jsonschema:"why there is no answer for this place"`
	ElevationFeet *float64 `json:"elevationFeet" jsonschema:"the elevation the numbers are for"`
	// ElevationApproximate is for Open-Meteo's 90 m model, used when USGS failed.
	ElevationApproximate bool       `json:"elevationApproximate,omitempty" jsonschema:"true when the elevation can be hundreds of feet off"`
	TimeZone             string     `json:"timeZone,omitempty"`
	FetchedAt            *time.Time `json:"fetchedAt" jsonschema:"when Medi got the data from Open-Meteo, in UTC; say so when it is hours old"`
	Notes                []string   `json:"notes,omitempty" jsonschema:"what changes with the elevation and what doesn't"`
}

type weatherToolForecast struct {
	weatherToolPoint
	Dates []string           `json:"dates,omitempty" jsonschema:"the days, in the place's time zone; every list in daily has one entry for each"`
	Daily *weatherToolDaily  `json:"daily,omitempty"`
	Total *weatherToolTotal  `json:"total,omitempty" jsonschema:"the averages of dates added up"`
	Hours *weatherToolHourly `json:"hourly,omitempty"`
	// ByModel is the site's own shape.
	ByModel *weatherToolByModel `json:"byModel,omitempty"`
	// Adjustment is GET /weather/forecast's.
	Adjustment *WeatherAdjustment `json:"terrainAdjustment,omitempty" jsonschema:"the snow station the adjusted values come from, or why there are none"`
}

// weatherToolSeries is one value over the days or hours. Every list has one entry for each. The tool's description
// says what the lists are: here it would be in the tool's schema twenty times.
type weatherToolSeries struct {
	Average []*float64 `json:"average"`
	// Middle is there only for a value whose median is what the site shows.
	Middle []*float64 `json:"middle,omitempty"`
	Low    []*float64 `json:"low"`
	High   []*float64 `json:"high"`
	// Models are the models behind each value, as a position in ModelSets.
	Models []*int `json:"models"`
}

type weatherToolDaily struct {
	SnowInches          *weatherToolSeries `json:"snowInches" jsonschema:"new snow; the site shows the average"`
	WaterInches         *weatherToolSeries `json:"waterInches" jsonschema:"rain and melted snow"`
	RainInches          *weatherToolSeries `json:"rainInches" jsonschema:"the part of the water that falls as rain"`
	AdjustedSnowInches  *weatherToolSeries `json:"terrainAdjustedSnowInches,omitempty" jsonschema:"snow corrected by what a nearby snow station measured"`
	AdjustedWaterInches *weatherToolSeries `json:"terrainAdjustedWaterInches,omitempty"`
	HighF               *weatherToolSeries `json:"highF"`
	LowF                *weatherToolSeries `json:"lowF"`
	WindMph             *weatherToolSeries `json:"daytimeWindMph" jsonschema:"each model's average sustained wind from 6 AM to 6 PM"`
	GustMph             *weatherToolSeries `json:"gustMph" jsonschema:"the day's strongest gust"`
	FreezingLevelFeet   *weatherToolSeries `json:"freezingLevelFeet" jsonschema:"each model's highest freezing level from 6 AM to 6 PM, in feet above sea level"`
	Sky                 []*string          `json:"sky" jsonschema:"Snow, Rain, Cloudy, Partly cloudy or Sunny, from Open-Meteo's one best value for the place and not from each model"`
}

type weatherToolTotal struct {
	Days                int      `json:"days" jsonschema:"how many days are in the total; it stops before the first day no model covers"`
	SnowInches          float64  `json:"snowInches"`
	WaterInches         *float64 `json:"waterInches"`
	AdjustedSnowInches  *float64 `json:"terrainAdjustedSnowInches,omitempty"`
	AdjustedWaterInches *float64 `json:"terrainAdjustedWaterInches,omitempty"`
}

type weatherToolHourly struct {
	Times             []string              `json:"times" jsonschema:"start of each hour, local time with its offset"`
	SnowTotalInches   *weatherToolSeries    `json:"snowTotalInches" jsonschema:"running total from the first hour of the forecast, midnight of the day it was fetched, and not from the first hour here"`
	TemperatureF      *weatherToolSeries    `json:"temperatureF"`
	SnowDepthInches   *weatherToolSeries    `json:"snowDepthInches" jsonschema:"snow on the ground, as the models estimate it: not measured"`
	WaterInches       *weatherToolSeries    `json:"waterInches" jsonschema:"rain and melted snow in the hour"`
	SnowWaterInches   *weatherToolSeries    `json:"snowWaterInches" jsonschema:"the part of the water that falls as snow"`
	RainInches        *weatherToolSeries    `json:"rainInches"`
	WindMph           *weatherToolSeries    `json:"windMph"`
	GustMph           *weatherToolSeries    `json:"gustMph"`
	WindFromDegrees   []*int                `json:"windFromDegrees" jsonschema:"where the wind comes from, clockwise from north"`
	FreezingLevelFeet map[string][]*float64 `json:"freezingLevelFeet" jsonschema:"by model name, in feet above sea level; a model that isn't here sends none"`
	SnowRatio         []float64             `json:"snowRatio" jsonschema:"inches of snow an inch of water makes"`
	Conditions        *WeatherConditions    `json:"conditions,omitempty" jsonschema:"Open-Meteo's one best value for the place, not each model's"`
}

type weatherToolByModel struct {
	Times  []string              `json:"times" jsonschema:"start of each hour, local time with its offset"`
	Models []weatherToolOneModel `json:"models"`
}

type weatherToolOneModel struct {
	Name string `json:"name"`
	// InConsensus is WeatherModel's.
	InConsensus bool               `json:"inConsensus" jsonschema:"false for a model left out of every average and range"`
	Hourly      WeatherHourlyModel `json:"hourly" jsonschema:"one entry for each time; a whole list is null when the model doesn't send the value on these days"`
	Daily       WeatherDailyModel  `json:"daily" jsonschema:"one entry for each of dates; partial means some hours are missing, so the totals are too low"`
}

type getSnowChancesInput struct {
	Places []weatherToolPlace `json:"places" jsonschema:"1 to 3 places in the US or Canada"`
	Detail string             `json:"detail,omitempty" jsonschema:"daily (the default) or hourly (adds the hours of up to 3 days)"`
	weatherToolRange
}

type getSnowChancesResult struct {
	Detail string               `json:"detail"`
	Places []weatherToolChances `json:"places" jsonschema:"one entry for each place asked for, in the same order"`
	Source WeatherSource        `json:"source" jsonschema:"credit it with the numbers"`
}

type weatherToolChances struct {
	weatherToolPoint
	Dates []string `json:"dates,omitempty" jsonschema:"the days, in the place's time zone; every list in all and ensembles has one entry for each"`
	// All and Ensembles are the page's choices.
	All        *weatherToolEnsemble      `json:"all,omitempty" jsonschema:"every ensemble's runs together, each ensemble weighted equally: the site's default"`
	Ensembles  []weatherToolEnsemble     `json:"ensembles,omitempty" jsonschema:"each ensemble on its own; one that isn't here had no data this time"`
	Hours      *weatherToolChancesHourly `json:"hourly,omitempty" jsonschema:"from every ensemble together"`
	Adjustment *WeatherAdjustment        `json:"terrainAdjustment,omitempty" jsonschema:"the snow station the adjusted chances come from, or why there are none"`
}

// weatherToolEnsemble is the days' chances from one ensemble, or from all.
type weatherToolEnsemble struct {
	Name string `json:"name"`
	// Runs is how many members have each day.
	Runs             []int      `json:"runs" jsonschema:"how many runs cover the day; with 0 every value is null"`
	Snow1InchPercent []*float64 `json:"snowAtLeast1InchPercent"`
	Snow6InchPercent []*float64 `json:"snowAtLeast6InchesPercent"`
	SnowFootPercent  []*float64 `json:"snowAtLeast12InchesPercent"`
	SnowP10Inches    []*float64 `json:"snowP10Inches" jsonschema:"1 run in 10 has less"`
	SnowP50Inches    []*float64 `json:"snowP50Inches"`
	SnowP90Inches    []*float64 `json:"snowP90Inches" jsonschema:"1 run in 10 has more"`
	Gust30Percent    []*float64 `json:"gustAtLeast30MphPercent" jsonschema:"null for an ensemble that sends no gusts"`
	Gust50Percent    []*float64 `json:"gustAtLeast50MphPercent"`
	// The adjusted chances, only when a station fit is used.
	Adjusted1Inch []*float64 `json:"terrainAdjustedSnowAtLeast1InchPercent,omitempty"`
	Adjusted6Inch []*float64 `json:"terrainAdjustedSnowAtLeast6InchesPercent,omitempty"`
	AdjustedFoot  []*float64 `json:"terrainAdjustedSnowAtLeast12InchesPercent,omitempty"`
}

type weatherToolChancesHourly struct {
	Times             []string           `json:"times" jsonschema:"start of each hour, local time with its offset"`
	SnowTotalInches   weatherToolSpread  `json:"snowTotalInches" jsonschema:"running total from the first hour of the forecast, midnight of the day it was fetched, and not from the first hour here"`
	AdjustedSnowTotal *weatherToolSpread `json:"terrainAdjustedSnowTotalInches,omitempty"`
	GustMph           weatherToolSpread  `json:"gustMph"`
	TemperatureF      weatherToolSpread  `json:"temperatureF"`
}

// weatherToolSpread is the percentiles across runs, hour by hour.
type weatherToolSpread struct {
	P10 []*float64 `json:"p10"`
	P25 []*float64 `json:"p25"`
	P50 []*float64 `json:"p50"`
	P75 []*float64 `json:"p75"`
	P90 []*float64 `json:"p90"`
}

func init() {
	addMCPTools(func(app *App, server *mcp.Server) {
		readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(bool)}
		mcp.AddTool(server, &mcp.Tool{
			Name:  "get_forecast",
			Title: "Weather forecast",
			Description: "Returns Medi's forecast for 1 to 10 places in the US and Canada in one call, for up to 14 days: snow, water, rain, high and low, wind, gusts, sky and freezing level, " +
				"with the numbers Medi's site shows. Each value has the average, low and high of the weather models, one a day, and models: the position in modelSets of the models behind it. " +
				"Where middle, the median, is there too, it is the number the site shows. freezingLevelFeet is each model's highest from 6 AM to 6 PM. " +
				"Later days have fewer models: GFS, ICON and RRFS are the only ones that send a freezing level, and ICON and RRFS stop before day 14. " +
				"null means no model has the value, never 0. Compare places on total. Use find_place first when you have only a name. " +
				"Ask for detail hourly or models, for one place and up to 3 days, only when the hours or the single models matter.",
			Annotations: readOnly,
		}, app.mcpGetForecast)
		mcp.AddTool(server, &mcp.Tool{
			Name:  "get_snow_chances",
			Title: "Chances of snow",
			Description: "Returns the chance of at least 1, 6 and 12 inches of snow a day, the likely range of each day's snow and the chance of strong gusts, for 1 to 3 places and up to 14 days, from five ensembles (the same model run many times). " +
				"It is costly: a place asked for the first time spends about 7 times what get_forecast does of a daily limit everyone who uses Claude with Medi shares. Ask only when the person wants chances or odds; get_forecast already has the amounts and the range of the models.",
			Annotations: readOnly,
		}, app.mcpGetSnowChances)
	})
}

// checkPlaces refuses a wrong number of places.
func checkPlaces(n, most int) error {
	if n < 1 || n > most {
		return fmt.Errorf("give 1 to %d places, not %d", most, n)
	}
	return nil
}

func (app *App) mcpGetForecast(ctx context.Context, _ *mcp.CallToolRequest, in getForecastToolInput) (*mcp.CallToolResult, getForecastToolResult, error) {
	none := getForecastToolResult{}
	if in.Detail == "" {
		in.Detail = detailDaily
	}
	if !slices.Contains([]string{detailDaily, detailHourly, detailModels}, in.Detail) {
		return nil, none, errors.New("detail must be daily, hourly or models")
	}
	if err := checkPlaces(len(in.Places), snowToolMaxPlaces); err != nil {
		return nil, none, err
	}
	if in.Detail != detailDaily && len(in.Places) > 1 {
		return nil, none, fmt.Errorf("detail %s is for one place a call", in.Detail)
	}
	now := app.mcp.now()
	days, err := in.length(in.Detail, now)
	if err != nil {
		return nil, none, err
	}

	type found struct {
		forecast   *weather.Forecast
		adjustment weather.WaterAdjustment
	}
	answers, errs := atEachPlace(ctx, app, in.Places, weatherToolWait, func(place weatherToolPlace, point types.ForecastPoint) (found, error) {
		forecast, err := forecastAt(app.claude.forecasts.GetForecast, app.claude.forecasts.GetForecastAtElevation, point, place.ElevationFeet)
		if err != nil {
			return found{}, err
		}
		adjustment, err := weather.AdjustWater(forecast, app.stationFits)
		if err != nil {
			app.logger.Warn("station fit not used for a forecast for Claude", "latitude", place.Latitude, "longitude", place.Longitude, "error", err)
		}
		return found{forecast, adjustment}, nil
	})

	out := getForecastToolResult{Detail: in.Detail, Places: make([]weatherToolForecast, len(in.Places)), ModelSets: [][]string{}, Source: openMeteoSource}
	if in.Detail != detailDaily {
		out.Units = &weatherUnits
	}
	for i, place := range in.Places {
		if errs[i] != nil {
			out.Places[i].weatherToolPoint = app.failedWeatherPlace(place, errs[i])
			continue
		}
		f := answers[i].forecast
		dates := in.dates(days, now, f.Timezone)
		out.Places[i] = out.forecast(f, answers[i].adjustment, in.Detail, dates)
		out.Places[i].weatherToolPoint = newWeatherToolPoint(place, f.ForecastPoint, f.Timezone, f.FetchedAt, f.Derived)
	}
	// Ten places of every day fit with a third to spare, so this is only a guard.
	for i := len(out.Places) - 1; i > 0 && tooLongForClaude(out); i-- {
		out.Places[i] = weatherToolForecast{weatherToolPoint: leftOutWeatherPlace(in.Places[i])}
	}
	return nil, out, nil
}

func (app *App) mcpGetSnowChances(ctx context.Context, _ *mcp.CallToolRequest, in getSnowChancesInput) (*mcp.CallToolResult, getSnowChancesResult, error) {
	none := getSnowChancesResult{}
	if in.Detail == "" {
		in.Detail = detailDaily
	}
	if in.Detail != detailDaily && in.Detail != detailHourly {
		return nil, none, errors.New("detail must be daily or hourly")
	}
	if err := checkPlaces(len(in.Places), chancesToolMaxPlaces); err != nil {
		return nil, none, err
	}
	now := app.mcp.now()
	days, err := in.length(in.Detail, now)
	if err != nil {
		return nil, none, err
	}
	answers, errs := atEachPlace(ctx, app, in.Places, weatherToolWait, func(place weatherToolPlace, point types.ForecastPoint) (*weather.Probabilities, error) {
		return forecastAt(app.claude.chances.GetProbabilities, app.claude.chances.GetProbabilitiesAtElevation, point, place.ElevationFeet)
	})

	out := getSnowChancesResult{Detail: in.Detail, Places: make([]weatherToolChances, len(in.Places)), Source: openMeteoSource}
	for i, place := range in.Places {
		if errs[i] != nil {
			out.Places[i].weatherToolPoint = app.failedWeatherPlace(place, errs[i])
			continue
		}
		p := answers[i]
		// The same mapping as GET /weather/probabilities.
		out.Places[i] = newWeatherToolChances(newWeatherProbabilitiesResponse(p), in.Detail, in.dates(days, now, p.Timezone))
		out.Places[i].weatherToolPoint = newWeatherToolPoint(place, p.ForecastPoint, p.Timezone, p.FetchedAt, p.Derived)
	}
	for i := len(out.Places) - 1; i > 0 && tooLongForClaude(out); i-- {
		out.Places[i] = weatherToolChances{weatherToolPoint: leftOutWeatherPlace(in.Places[i])}
	}
	return nil, out, nil
}

// atEachPlace looks up each place's point and asks do about it, weatherToolAtOnce places at a time. It answers
// within wait: a place that isn't in by then has the context's error.
func atEachPlace[T any](ctx context.Context, app *App, places []weatherToolPlace, wait time.Duration, do func(place weatherToolPlace, point types.ForecastPoint) (T, error)) ([]T, []error) {
	return fewAtOnce(ctx, app, places, wait, func(place weatherToolPlace) (T, error) {
		point, err := app.claude.locations.GetForecastPoint(place.Latitude, place.Longitude)
		if err != nil {
			var none T
			return none, err
		}
		return do(place, *point)
	})
}

// fewAtOnce runs do for each item, weatherToolAtOnce at a time. It answers within wait: an item that isn't in by
// then has the context's error, and one whose lookup panicked errSnowToolPanic.
func fewAtOnce[P, T any](ctx context.Context, app *App, items []P, wait time.Duration, do func(P) (T, error)) ([]T, []error) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	answers, errs := make([]T, len(items)), make([]error, len(items))
	slots := make(chan struct{}, weatherToolAtOnce)
	var wg sync.WaitGroup
	for i, item := range items {
		wg.Go(func() {
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				errs[i] = ctx.Err()
				return
			}
			answers[i], errs[i] = snowToolBefore(ctx, app, func() (T, error) {
				// Freed when the lookup ends, which can be after the answer has gone.
				defer func() { <-slots }()
				return do(item)
			})
		})
	}
	wg.Wait()
	return answers, errs
}

// forecastAt asks for the point's own elevation, or for feet when it is given, as the routes do.
func forecastAt[T any](own func(types.ForecastPoint) (T, error), at func(types.ForecastPoint, float64) (T, error), point types.ForecastPoint, feet *float64) (T, error) {
	if feet == nil {
		return own(point)
	}
	return at(point, *feet)
}

func newWeatherToolPoint(place weatherToolPlace, point types.ForecastPoint, zone string, fetched time.Time, derived *weather.DerivedElevation) weatherToolPoint {
	feet := math.Round(point.Elevation.Feet)
	out := weatherToolPoint{
		Place: place.label(), Latitude: place.Latitude, Longitude: place.Longitude, Status: weatherPlaceOK, ElevationFeet: &feet,
		ElevationApproximate: point.ElevationSource == types.ElevationSourceOpenMeteo, TimeZone: zone, FetchedAt: fetchedAt(fetched),
	}
	if derived != nil {
		out.Notes = derived.Notes
	}
	return out
}

func leftOutWeatherPlace(place weatherToolPlace) weatherToolPoint {
	return weatherToolPoint{Place: place.label(), Latitude: place.Latitude, Longitude: place.Longitude, Status: weatherPlaceFailed,
		Reason: fmt.Sprintf("Left out to keep the answer under %d characters. Ask for this place in a call of its own.", snowToolMaxChars)}
}

// claudeLimitReason says that Claude's share of the day's Open-Meteo calls is used up. A zero resetAt is midnight UTC.
func claudeLimitReason(resetAt time.Time) string {
	when := "at midnight UTC"
	if !resetAt.IsZero() {
		when = "at " + resetAt.UTC().Format(time.RFC3339)
	}
	return "The daily limit of weather calls for Claude is reached, and Medi has nothing recent saved for this place. Calls start again " + when + "."
}

// failedWeatherPlace says in words why a place has no answer. A source's own error goes only to the log.
func (app *App) failedWeatherPlace(place weatherToolPlace, err error) weatherToolPoint {
	out := weatherToolPoint{Place: place.label(), Latitude: place.Latitude, Longitude: place.Longitude, Status: weatherPlaceFailed}
	switch {
	case errors.Is(err, location.ErrInvalidLatitude), errors.Is(err, location.ErrInvalidLongitude), errors.Is(err, weather.ErrElevationOutOfRange):
		out.Reason = err.Error()
	case errors.Is(err, location.ErrNotCovered):
		out.Status, out.Reason = weatherPlaceNotCovered, "Medi covers only the US and Canada."
	case errors.Is(err, openmeteo.ErrDailyLimit):
		var resetAt time.Time
		if limit := (*openmeteo.DailyLimitError)(nil); errors.As(err, &limit) {
			resetAt = limit.ResetAt
		}
		out.Reason = claudeLimitReason(resetAt)
	default:
		app.logger.Error("a weather lookup for Claude failed", "latitude", place.Latitude, "longitude", place.Longitude, "error", err)
		out.Reason = "The weather source failed. Ask for this place again in a minute."
		if errors.Is(err, context.DeadlineExceeded) {
			out.Reason = "The weather source took too long. Ask for this place again in a minute."
		}
	}
	return out
}

// forecast maps one place's forecast for the dates, adding the models it names to r.ModelSets.
func (r *getForecastToolResult) forecast(f *weather.Forecast, adjustment weather.WaterAdjustment, detail string, dates []string) weatherToolForecast {
	out := weatherToolForecast{}
	// Nothing in an hourly answer is adjusted: the charts draw the models' own hours.
	if detail != detailHourly {
		info := newWeatherAdjustment(adjustment)
		out.Adjustment = &info
	}
	switch detail {
	case detailHourly:
		out.Hours = r.hourly(f, dates)
	case detailModels:
		out.Dates, out.ByModel = dates, newWeatherToolByModel(f, adjustment, dates)
	default:
		byDate := map[string]weather.ConsensusDay{}
		for _, day := range weather.DailyConsensus(f, adjustment) {
			byDate[day.Date] = day
		}
		// A date the forecast doesn't have is a day of nulls.
		days := make([]weather.ConsensusDay, len(dates))
		for i, date := range dates {
			days[i] = byDate[date]
		}
		out.Dates, out.Daily, out.Total = dates, r.daily(days, adjustment.Status == weather.AdjustmentApplied), newWeatherToolTotal(days)
	}
	return out
}

func (r *getForecastToolResult) daily(days []weather.ConsensusDay, adjusted bool) *weatherToolDaily {
	list := func(decimals int, middle bool, value func(weather.ConsensusDay) *weather.ConsensusValue) *weatherToolSeries {
		values := make([]*weather.ConsensusValue, len(days))
		for i, day := range days {
			values[i] = value(day)
		}
		return r.series(values, decimals, middle)
	}
	out := &weatherToolDaily{
		SnowInches:        list(2, false, func(d weather.ConsensusDay) *weather.ConsensusValue { return d.Snow }),
		WaterInches:       list(2, false, func(d weather.ConsensusDay) *weather.ConsensusValue { return d.Water }),
		RainInches:        list(2, false, func(d weather.ConsensusDay) *weather.ConsensusValue { return d.Rain }),
		HighF:             list(1, true, func(d weather.ConsensusDay) *weather.ConsensusValue { return d.HighF }),
		LowF:              list(1, true, func(d weather.ConsensusDay) *weather.ConsensusValue { return d.LowF }),
		GustMph:           list(1, true, func(d weather.ConsensusDay) *weather.ConsensusValue { return d.GustMph }),
		WindMph:           list(1, false, func(d weather.ConsensusDay) *weather.ConsensusValue { return d.WindMph }),
		FreezingLevelFeet: list(0, false, func(d weather.ConsensusDay) *weather.ConsensusValue { return d.FreezingFt }),
		Sky:               make([]*string, len(days)),
	}
	if adjusted {
		out.AdjustedSnowInches = list(2, false, func(d weather.ConsensusDay) *weather.ConsensusValue { return d.AdjustedSnow })
		out.AdjustedWaterInches = list(2, false, func(d weather.ConsensusDay) *weather.ConsensusValue { return d.AdjustedWater })
	}
	for i, day := range days {
		if day.Sky != "" {
			out.Sky[i] = new(string(day.Sky))
		}
	}
	return out
}

// series turns the values into lists rounded to decimals. middle adds the median, for a value whose median is
// what the site shows.
func (r *getForecastToolResult) series(values []*weather.ConsensusValue, decimals int, middle bool) *weatherToolSeries {
	n := len(values)
	out := &weatherToolSeries{Average: make([]*float64, n), Low: make([]*float64, n), High: make([]*float64, n), Models: make([]*int, n)}
	if middle {
		out.Middle = make([]*float64, n)
	}
	for i, v := range values {
		if v == nil {
			continue
		}
		out.Average[i], out.Low[i], out.High[i] = rounded(v.Average, decimals), rounded(v.Low, decimals), rounded(v.High, decimals)
		if middle {
			out.Middle[i] = rounded(v.Middle, decimals)
		}
		out.Models[i] = new(r.modelSet(v.Models))
	}
	return out
}

// modelSet is the position of the models' names in r.ModelSets, added when they are new.
func (r *getForecastToolResult) modelSet(ids []string) int {
	names := make([]string, len(ids))
	for i, id := range ids {
		names[i] = modelName(id)
	}
	for i, set := range r.ModelSets {
		if slices.Equal(set, names) {
			return i
		}
	}
	r.ModelSets = append(r.ModelSets, names)
	return len(r.ModelSets) - 1
}

func modelName(id string) string {
	for _, m := range weather.AllModels {
		if m.ID == id {
			return m.Name
		}
	}
	return id
}

func rounded(v float64, decimals int) *float64 {
	scale := math.Pow10(decimals)
	// Adding 0 turns -0 into 0.
	out := math.Round(v*scale)/scale + 0
	return &out
}

func newWeatherToolTotal(days []weather.ConsensusDay) *weatherToolTotal {
	total := weather.TotalOf(days)
	if total == nil {
		return nil
	}
	inches := func(v *float64) *float64 {
		if v == nil {
			return nil
		}
		return rounded(*v, 2)
	}
	return &weatherToolTotal{Days: total.Days, SnowInches: round2(total.Snow), WaterInches: inches(total.Water),
		AdjustedSnowInches: inches(total.AdjustedSnow), AdjustedWaterInches: inches(total.AdjustedWater)}
}

func (r *getForecastToolResult) hourly(f *weather.Forecast, dates []string) *weatherToolHourly {
	hours := weather.HourlyConsensus(f)
	hours = slices.DeleteFunc(hours, func(h weather.ConsensusHour) bool { return !slices.Contains(dates, h.Start.Format(time.DateOnly)) })
	list := func(decimals int, middle bool, value func(weather.ConsensusHour) *weather.ConsensusValue) *weatherToolSeries {
		values := make([]*weather.ConsensusValue, len(hours))
		for i, h := range hours {
			values[i] = value(h)
		}
		return r.series(values, decimals, middle)
	}
	out := &weatherToolHourly{
		Times:           make([]string, len(hours)),
		SnowTotalInches: list(2, false, func(h weather.ConsensusHour) *weather.ConsensusValue { return h.SnowTotal }),
		TemperatureF:    list(1, true, func(h weather.ConsensusHour) *weather.ConsensusValue { return h.TemperatureF }),
		SnowDepthInches: list(1, true, func(h weather.ConsensusHour) *weather.ConsensusValue { return h.SnowDepthIn }),
		WaterInches:     list(3, false, func(h weather.ConsensusHour) *weather.ConsensusValue { return h.WaterIn }),
		SnowWaterInches: list(3, false, func(h weather.ConsensusHour) *weather.ConsensusValue { return h.SnowWaterIn }),
		RainInches:      list(3, false, func(h weather.ConsensusHour) *weather.ConsensusValue { return h.RainIn }),
		WindMph:         list(1, true, func(h weather.ConsensusHour) *weather.ConsensusValue { return h.WindMph }),
		GustMph:         list(1, true, func(h weather.ConsensusHour) *weather.ConsensusValue { return h.GustMph }),
		WindFromDegrees: make([]*int, len(hours)), FreezingLevelFeet: map[string][]*float64{}, SnowRatio: make([]float64, len(hours)),
	}
	points := make([]weather.HourlyForecast, len(hours))
	for i, h := range hours {
		out.Times[i], out.WindFromDegrees[i], out.SnowRatio[i] = h.Start.Format(time.RFC3339), h.WindFromDeg, round2(h.SnowRatio)
		points[i].Conditions = h.Conditions
		for id, level := range h.FreezingFt {
			name := modelName(id)
			if out.FreezingLevelFeet[name] == nil {
				out.FreezingLevelFeet[name] = make([]*float64, len(hours))
			}
			out.FreezingLevelFeet[name][i] = rounded(level, 0)
		}
	}
	if f.HasConditions {
		// The same mapping as GET /weather/forecast.
		out.Conditions = conditions(points)
		roundAll(out.Conditions.ApparentTemperature, 1)
		roundAll(out.Conditions.Visibility, 0)
	}
	return out
}

// roundAll rounds the values of an answer's own list in place. It puts in new values, because the old ones can
// belong to the saved forecast.
func roundAll(values []*float64, decimals int) {
	for i, v := range values {
		if v != nil {
			values[i] = rounded(*v, decimals)
		}
	}
}

// newWeatherToolByModel is GET /weather/forecast's own answer, cut to the dates and rounded.
func newWeatherToolByModel(f *weather.Forecast, adjustment weather.WaterAdjustment, dates []string) *weatherToolByModel {
	site := newWeatherForecastResponse(f)
	addAdjustment(&site, adjustment)
	var hours []int
	out := &weatherToolByModel{Times: []string{}, Models: []weatherToolOneModel{}}
	for i, at := range site.Hourly.Times {
		if slices.Contains(dates, at[:len(time.DateOnly)]) {
			hours, out.Times = append(hours, i), append(out.Times, at)
		}
	}
	days := make([]int, len(dates))
	for i, date := range dates {
		days[i] = slices.Index(site.Daily.Dates, date)
	}
	for i, m := range site.Models {
		h, d := site.Hourly.Models[i], site.Daily.Models[i]
		for _, list := range []struct {
			values   *[]*float64
			at       []int
			decimals int
		}{
			{&h.Temperature, hours, 1}, {&h.Precipitation, hours, 3}, {&h.SnowWater, hours, 3}, {&h.RainWater, hours, 3},
			{&h.Snowfall, hours, 2}, {&h.SnowDepth, hours, 2}, {&h.WindSpeed, hours, 1}, {&h.WindGust, hours, 1},
			{&h.WindDirection, hours, 0}, {&h.FreezingLevel, hours, 0}, {&h.AdjustedPrecipitation, hours, 3}, {&h.AdjustedSnowfall, hours, 2},
			{&d.High, days, 1}, {&d.Low, days, 1}, {&d.Snowfall, days, 2}, {&d.Precipitation, days, 2}, {&d.MaxWindSpeed, days, 1}, {&d.MaxWindGust, days, 1},
		} {
			*list.values = pickAt(*list.values, list.at)
			roundAll(*list.values, list.decimals)
		}
		h.CloudCover = pickAt(h.CloudCover, hours)
		partial := make([]bool, len(days))
		for k, day := range days {
			// A day the forecast doesn't have is missing all its hours.
			partial[k] = day < 0 || d.Partial[day]
		}
		d.Partial = partial
		// Nothing but a model's own hours: it has none on these days.
		if h.Temperature == nil && h.Precipitation == nil && h.WindSpeed == nil && h.CloudCover == nil && h.FreezingLevel == nil {
			continue
		}
		out.Models = append(out.Models, weatherToolOneModel{Name: m.Name, InConsensus: m.InConsensus, Hourly: h, Daily: d})
	}
	return out
}

// pickAt is the values at the indexes, nil where there is none, or a nil list when there are none at all.
func pickAt[T any](values []*T, indexes []int) []*T {
	out := make([]*T, len(indexes))
	found := false
	for i, at := range indexes {
		if at >= 0 && at < len(values) && values[at] != nil {
			out[i], found = values[at], true
		}
	}
	if !found {
		return nil
	}
	return out
}

func newWeatherToolChances(site WeatherProbabilitiesResponse, detail string, dates []string) weatherToolChances {
	days := make([]int, len(dates))
	for i, date := range dates {
		days[i] = slices.Index(site.Daily.Dates, date)
	}
	adjusted := site.Adjustment.Status == string(weather.AdjustmentApplied)
	all := newWeatherToolEnsemble(site.Combined, days, adjusted)
	out := weatherToolChances{Dates: dates, All: &all, Ensembles: make([]weatherToolEnsemble, len(site.Models)), Adjustment: &site.Adjustment}
	for i, m := range site.Models {
		out.Ensembles[i] = newWeatherToolEnsemble(m, days, adjusted)
	}
	if detail != detailHourly {
		return out
	}
	var hours []int
	out.Hours = &weatherToolChancesHourly{Times: []string{}}
	for i, at := range site.Hourly.Times {
		if slices.Contains(dates, at[:len(time.DateOnly)]) {
			hours, out.Hours.Times = append(hours, i), append(out.Hours.Times, at)
		}
	}
	h := site.Combined.Hourly
	out.Hours.SnowTotalInches, out.Hours.GustMph, out.Hours.TemperatureF = spreadAt(h.SnowTotal, hours), spreadAt(h.Gust, hours), spreadAt(h.Temperature, hours)
	if len(h.AdjustedSnowTotal) > 0 {
		spread := spreadAt(h.AdjustedSnowTotal, hours)
		out.Hours.AdjustedSnowTotal = &spread
	}
	return out
}

func spreadAt(values []*ProbabilitySpread, hours []int) weatherToolSpread {
	pick := func(value func(*ProbabilitySpread) *float64) []*float64 {
		out := make([]*float64, len(hours))
		for i, at := range hours {
			if at < len(values) && values[at] != nil {
				out[i] = value(values[at])
			}
		}
		return out
	}
	return weatherToolSpread{
		P10: pick(func(s *ProbabilitySpread) *float64 { return &s.P10 }), P25: pick(func(s *ProbabilitySpread) *float64 { return &s.P25 }),
		P50: pick(func(s *ProbabilitySpread) *float64 { return &s.P50 }), P75: pick(func(s *ProbabilitySpread) *float64 { return &s.P75 }),
		P90: pick(func(s *ProbabilitySpread) *float64 { return &s.P90 }),
	}
}

// newWeatherToolEnsemble lists one ensemble's days; a day of -1 is one it doesn't have.
func newWeatherToolEnsemble(m ProbabilityModel, days []int, adjusted bool) weatherToolEnsemble {
	pick := func(value func(ProbabilityDay) *float64) []*float64 {
		out := make([]*float64, len(days))
		for i, day := range days {
			if day >= 0 && day < len(m.Daily) {
				out[i] = value(m.Daily[day])
			}
		}
		return out
	}
	chance := func(list func(ProbabilityDay) []ProbabilityChance, atLeast float64) []*float64 {
		return pick(func(d ProbabilityDay) *float64 {
			for _, c := range list(d) {
				if c.AtLeast == atLeast {
					return c.Chance
				}
			}
			return nil
		})
	}
	snow := func(d ProbabilityDay) []ProbabilityChance { return d.Snow }
	gust := func(d ProbabilityDay) []ProbabilityChance { return d.Gust }
	out := weatherToolEnsemble{
		Name: m.Name, Runs: make([]int, len(days)),
		Snow1InchPercent: chance(snow, 1), Snow6InchPercent: chance(snow, 6), SnowFootPercent: chance(snow, 12),
		SnowP10Inches: pick(func(d ProbabilityDay) *float64 { return d.Snowfall.P10 }),
		SnowP50Inches: pick(func(d ProbabilityDay) *float64 { return d.Snowfall.P50 }),
		SnowP90Inches: pick(func(d ProbabilityDay) *float64 { return d.Snowfall.P90 }),
		Gust30Percent: chance(gust, 30), Gust50Percent: chance(gust, 50),
	}
	for i, day := range days {
		if day >= 0 && day < len(m.Daily) {
			out.Runs[i] = m.Daily[day].Snowfall.Members
		}
	}
	if adjusted {
		raised := func(d ProbabilityDay) []ProbabilityChance { return d.AdjustedSnow }
		out.Adjusted1Inch, out.Adjusted6Inch, out.AdjustedFoot = chance(raised, 1), chance(raised, 6), chance(raised, 12)
	}
	return out
}
