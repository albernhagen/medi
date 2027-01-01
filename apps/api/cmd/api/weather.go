package main

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"medi/internal/location"
	"medi/internal/providers/openmeteo"
	"medi/internal/types"
	"medi/internal/weather"

	"github.com/gin-gonic/gin"
)

// Codes a client can match in an error body.
const (
	errorCodeNotCovered       = "not_covered"
	errorCodeDailyLimit       = "daily_limit"
	errorCodeInvalidElevation = "invalid_elevation"
)

// DerivedElevationInfo says whether an answer was worked out at another elevation from the one at the
// place's own (MEDI-348). It is part of the forecast and the chances bodies.
type DerivedElevationInfo struct {
	// Derived is true when the answer is for point.elevation but was worked out from the stored forecast at
	// derivedFromElevation, with no new Open-Meteo call.
	Derived bool `json:"derived" example:"true"`
	// DerivedFromElevation is the place's own elevation, in feet, the answer was worked out from. Left out
	// when the answer is not derived.
	DerivedFromElevation *float64 `json:"derivedFromElevation,omitempty" example:"11018"`
	// Notes are plain sentences about what moves with the height and what does not. Left out when the
	// answer is not derived.
	Notes []string `json:"notes,omitempty" example:"Worked out from the forecast at 11,018 ft. Temperature and the rain or snow line follow the height. Water and wind are the same at every elevation, because the models can't tell them apart."`
}

func newDerivedElevationInfo(d *weather.DerivedElevation) DerivedElevationInfo {
	if d == nil {
		return DerivedElevationInfo{}
	}
	from := d.FromFeet
	return DerivedElevationInfo{Derived: true, DerivedFromElevation: &from, Notes: append([]string(nil), d.Notes...)}
}

// elevationQuery reads the optional elevationFeet query. A value that is not a number answers 400
// invalid_elevation and returns false; no value is nil.
func elevationQuery(c *gin.Context) (*float64, bool) {
	raw, ok := c.GetQuery("elevationFeet")
	if !ok {
		return nil, true
	}
	feet, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(feet) || math.IsInf(feet, 0) {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: "elevationFeet must be a number of feet", Code: errorCodeInvalidElevation})
		return nil, false
	}
	return &feet, true
}

// writeElevationOutOfRange answers 400 invalid_elevation for an elevation the forecast can't be worked out at.
func writeElevationOutOfRange(c *gin.Context) {
	c.JSON(http.StatusBadRequest, ErrorResponse{Error: weather.ErrElevationOutOfRange.Error(), Code: errorCodeInvalidElevation})
}

// WeatherForecastResponse is the body of GET /weather/forecast. Every value is in US units, named in Units.
// A missing value is null, never 0.
type WeatherForecastResponse struct {
	Point  WeatherForecastPoint `json:"point"`
	Models []WeatherModel       `json:"models"`
	Units  WeatherUnits         `json:"units"`
	Hourly WeatherHourly        `json:"hourly"`
	// Conditions is one value set for the point per hour, aligned with hourly.times. Left out when Open-Meteo
	// did not send it: the models' forecast is still there.
	Conditions *WeatherConditions `json:"conditions,omitempty"`
	Daily      WeatherDaily       `json:"daily"`
	// FetchedAt is when the data came from Open-Meteo, in UTC. It can be up to 6 hours old while the daily
	// call limit is reached or Open-Meteo fails. Left out when unknown.
	FetchedAt *time.Time    `json:"fetchedAt,omitempty" example:"2026-02-19T20:00:00Z"`
	Source    WeatherSource `json:"source"`
	// Adjustment says whether the models' water was adjusted by a stored station fit, and with which fit
	// (MEDI-357). The adjusted values are in each hourly model.
	Adjustment WeatherAdjustment `json:"adjustment"`
	DerivedElevationInfo
}

// WeatherAdjustment describes the station fit behind the adjusted values: the forecast's hourly water and
// snow, or the probabilities' day chances (MEDI-339). Reading it makes no weather or station call: only the
// stored fit is read.
type WeatherAdjustment struct {
	// Status is adjusted when at least one model has a factor; no_fit when no station fit is stored for the
	// point; no_factor when the fit has no usable factor for any model; unavailable when the stored fit could
	// not be read. With any status but adjusted, the forecast has no adjusted values and the probabilities'
	// adjusted numbers equal the unadjusted ones (snow, not rawSnow, which is before the anchor).
	Status string `json:"status" enums:"adjusted,no_fit,no_factor,unavailable" example:"adjusted"`
	// Reason says in a sentence why some or all models have no adjusted values. Left out when every model
	// with water has them.
	Reason string `json:"reason,omitempty" example:"The station fit has no factor for the models listed, so they have no adjusted values."`
	// StationName is the measuring station the factors were fitted against. Left out for no_fit and unavailable.
	StationName string `json:"stationName,omitempty" example:"Red Mountain Pass"`
	// From and To are the fit window's first and last day, YYYY-MM-DD. Left out for no_fit and unavailable.
	From string `json:"from,omitempty" example:"2026-10-31"`
	To   string `json:"to,omitempty" example:"2026-12-29"`
	// ModelsWithoutFactor are the models (for probabilities, the ensembles) with data but no usable factor.
	ModelsWithoutFactor []string `json:"modelsWithoutFactor" example:"EcmwIfs"`
}

// WeatherForecastPoint is the point the forecast is for.
type WeatherForecastPoint struct {
	Latitude  float64 `json:"latitude" example:"39.11539"`
	Longitude float64 `json:"longitude" example:"-107.6584"`
	Elevation float64 `json:"elevation" example:"10318"`
	// ElevationSource is usgs, or open-meteo when USGS failed and the elevation is Open-Meteo's 90 m model:
	// approximate, and on steep ground it can be hundreds of feet off.
	ElevationSource string `json:"elevationSource" example:"usgs" enums:"usgs,open-meteo"`
	Name            string `json:"name" example:"Mesa Lakes"`
	County          string `json:"county" example:"Mesa County"`
	State           string `json:"state" example:"Colorado"`
	Country         string `json:"country" example:"United States"`
	CountryCode     string `json:"countryCode" example:"us"`
	TimeZone        string `json:"timeZone" example:"America/Denver"`
}

// WeatherModel is one model that has data in this forecast.
type WeatherModel struct {
	ID      string `json:"id" example:"NcepNbmConus"`
	Name    string `json:"name" example:"NBM"`
	Primary bool   `json:"primary" example:"false"`
	// Kind is how the model is made: blend (NBM), conventional (physics) or ai (machine-learned).
	Kind string `json:"kind" enums:"blend,conventional,ai" example:"blend"`
	// InConsensus is false for a model left out of every low, middle and high across models. It is still
	// drawn as its own line and table row. False only for AIGFS.
	InConsensus bool `json:"inConsensus" example:"true"`
}

// WeatherUnits names the unit of each kind of value.
type WeatherUnits struct {
	Temperature              string `json:"temperature" example:"°F"`
	Precipitation            string `json:"precipitation" example:"in"`
	Snowfall                 string `json:"snowfall" example:"in"`
	SnowDepth                string `json:"snowDepth" example:"ft"`
	WindSpeed                string `json:"windSpeed" example:"mph"`
	WindDirection            string `json:"windDirection" example:"°"`
	CloudCover               string `json:"cloudCover" example:"%"`
	FreezingLevel            string `json:"freezingLevel" example:"ft"`
	PrecipitationProbability string `json:"precipitationProbability" example:"%"`
	RelativeHumidity         string `json:"relativeHumidity" example:"%"`
	Visibility               string `json:"visibility" example:"ft"`
	Elevation                string `json:"elevation" example:"ft"`
	WeatherCode              string `json:"weatherCode" example:"wmo code"`
}

// WeatherHourly holds the hours and each model's values for them. Every model array has one entry per time.
type WeatherHourly struct {
	// Times are the start of each hour, local to the point, with their UTC offset (RFC 3339).
	Times []string `json:"times" example:"2026-02-19T00:00:00-07:00"`
	// SnowRatio is the inches of snow per inch of water Medi used for each hour, one per time. Every model's
	// snowfall but NBM's and RRFS's is its water times this ratio, in place of Open-Meteo's fixed 7. Those two
	// keep the snowfall they send; when derived is true, it is changed for the temperature at this elevation.
	SnowRatio []float64 `json:"snowRatio" example:"12"`
	// SnowRatioSource says where each hour's snowRatio came from, one per time: "nbm" (NBM's own ratio for a
	// cold, wet 6-hour block), "temperature" (from the models' median temperature, up to 6 lower when warm
	// wind blows about 400 m above the point) or "default" (12, with no temperature). When derived is true it
	// names where the ratio started, at the place's own elevation, before it was changed for the temperature at
	// this one: with "nbm" the ratio is no longer NBM's own.
	SnowRatioSource []string             `json:"snowRatioSource" enums:"nbm,temperature,default" example:"nbm"`
	Models          []WeatherHourlyModel `json:"models"`
}

// WeatherHourlyModel is one model's hourly values. null means the model has no value for that hour.
type WeatherHourlyModel struct {
	Model         string     `json:"model" example:"NcepNbmConus"`
	Temperature   []*float64 `json:"temperature"`
	Precipitation []*float64 `json:"precipitation"`
	// SnowWater and RainWater split precipitation into the water that fell as snow and as rain. For NBM and
	// RRFS rain water is the model's rain; the others' water is all snow when the models' median temperature
	// is 32°F or colder, all rain at 38°F or warmer, and in between a share of each.
	SnowWater     []*float64 `json:"snowWater"`
	RainWater     []*float64 `json:"rainWater"`
	Snowfall      []*float64 `json:"snowfall"`
	SnowDepth     []*float64 `json:"snowDepth"`
	WindSpeed     []*float64 `json:"windSpeed"`
	WindGust      []*float64 `json:"windGust"`
	WindDirection []*float64 `json:"windDirection"`
	CloudCover    []*int     `json:"cloudCover"`
	FreezingLevel []*float64 `json:"freezingLevel"`
	// AdjustmentFactor is what this model's water is multiplied by, from the station fit in adjustment.
	// Left out, with both adjusted arrays, when the model has no factor.
	AdjustmentFactor *float64 `json:"adjustmentFactor,omitempty" example:"0.82"`
	// AdjustedPrecipitation is precipitation times adjustmentFactor, in inches, one per time.
	AdjustedPrecipitation []*float64 `json:"adjustedPrecipitation,omitempty"`
	// AdjustedSnowfall is snowWater times adjustmentFactor times the hour's snowRatio, in inches, one per
	// time: the snow the adjusted water makes at the same ratio as snowfall. Rain water makes no snow.
	AdjustedSnowfall []*float64 `json:"adjustedSnowfall,omitempty"`
}

// WeatherConditions is one value set for the point per hour, from Open-Meteo's best match rather than each
// model. Every array has one entry per hourly time; null means no value for that hour.
type WeatherConditions struct {
	ApparentTemperature      []*float64 `json:"apparentTemperature"`
	RelativeHumidity         []*int     `json:"relativeHumidity"`
	PrecipitationProbability []*int     `json:"precipitationProbability"`
	CloudCoverLow            []*int     `json:"cloudCoverLow"`
	CloudCoverMid            []*int     `json:"cloudCoverMid"`
	CloudCoverHigh           []*int     `json:"cloudCoverHigh"`
	Visibility               []*float64 `json:"visibility"`
	WeatherCode              []*int     `json:"weatherCode"`
	IsDay                    []*bool    `json:"isDay"`
}

// WeatherDaily holds the days and each model's values for them. Every model array has one entry per date.
type WeatherDaily struct {
	// Dates are local to the point.
	Dates []string `json:"dates" example:"2026-02-19"`
	// Sunrise and Sunset are the point's, one per date, local with their UTC offset (RFC 3339); null when
	// Open-Meteo did not send them.
	Sunrise []*string           `json:"sunrise" example:"2026-02-19T06:58:00-07:00"`
	Sunset  []*string           `json:"sunset" example:"2026-02-19T17:47:00-07:00"`
	Models  []WeatherDailyModel `json:"models"`
}

// WeatherDailyModel is one model's daily values, taken from its hours. null means the model has no hour
// with a value that day.
type WeatherDailyModel struct {
	Model string `json:"model" example:"NcepNbmConus"`
	// Partial is true when the model has values for only some of the day's hours: its totals are too low
	// to show as the day's.
	Partial       []bool     `json:"partial"`
	High          []*float64 `json:"high"`
	Low           []*float64 `json:"low"`
	Snowfall      []*float64 `json:"snowfall"`
	Precipitation []*float64 `json:"precipitation"`
	MaxWindSpeed  []*float64 `json:"maxWindSpeed"`
	MaxWindGust   []*float64 `json:"maxWindGust"`
}

// WeatherSource is the credit line Open-Meteo's licence asks for.
type WeatherSource struct {
	Name       string `json:"name" example:"Open-Meteo"`
	URL        string `json:"url" example:"https://open-meteo.com/"`
	Licence    string `json:"licence" example:"CC BY 4.0"`
	LicenceURL string `json:"licenceUrl" example:"https://creativecommons.org/licenses/by/4.0/"`
}

// ErrorResponse is the body of a failed request. Code is set when a client can act on the failure.
type ErrorResponse struct {
	Error string `json:"error" example:"failed to get forecast"`
	Code  string `json:"code,omitempty" example:"daily_limit"`
}

var weatherUnits = WeatherUnits{
	Temperature:              "°F",
	Precipitation:            "in",
	Snowfall:                 "in",
	SnowDepth:                "ft",
	WindSpeed:                "mph",
	WindDirection:            "°",
	CloudCover:               "%",
	FreezingLevel:            "ft",
	PrecipitationProbability: "%",
	RelativeHumidity:         "%",
	Visibility:               "ft",
	Elevation:                "ft",
	WeatherCode:              "wmo code",
}

var openMeteoSource = WeatherSource{
	Name:       "Open-Meteo",
	URL:        "https://open-meteo.com/",
	Licence:    "CC BY 4.0",
	LicenceURL: "https://creativecommons.org/licenses/by/4.0/",
}

// handleGetWeatherForecast godoc
// @Summary Get every model's hourly and daily forecast for a point
// @Description Looks up the point (elevation, place, time zone), then the forecast at that elevation from each weather model. Values are in US units, named in `units`; a missing value is null, never 0. Each call can spend Open-Meteo calls, up to the daily cap. With elevationFeet, the forecast is worked out at that elevation from the one at the point's own (derived true): temperature, feels-like, the rain or snow split, the snow ratio and snowfall follow the height; water, wind, gusts, cloud, humidity and freezing level do not. No Open-Meteo call is made for the other elevation. When a station fit is stored for the point, each model with a factor also gets adjustedPrecipitation (water times its factor) and adjustedSnowfall (snow water times its factor times the hour's snowRatio); adjustment names the station and the fit window, or says why there are no adjusted values. The fit is read from storage: it costs no Open-Meteo or station call.
// @Tags weather
// @Produce json
// @Param latitude query number true "Latitude in decimal degrees" minimum(-90) maximum(90) example(39.11539)
// @Param longitude query number true "Longitude in decimal degrees" minimum(-180) maximum(180) example(-107.65840)
// @Param elevationFeet query number false "Elevation in feet to work the forecast out at: 0 to 20,500 and within 6,000 of the point's own" example(12518)
// @Success 200 {object} WeatherForecastResponse
// @Failure 400 {object} ErrorResponse "latitude or longitude missing or out of range, or elevationFeet not a number or out of range (code invalid_elevation)"
// @Failure 404 {object} ErrorResponse "the point is outside the US and Canada (code not_covered)"
// @Failure 502 {object} ErrorResponse "a provider failed"
// @Failure 503 {object} ErrorResponse "the Open-Meteo daily call limit is reached (code daily_limit); Retry-After says when calls start again"
// @Router /weather/forecast [get]
func (app *App) handleGetWeatherForecast(c *gin.Context) {
	var input GetForecastPointInput
	if err := c.ShouldBindQuery(&input); err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		return
	}

	elevation, ok := elevationQuery(c)
	if !ok {
		return
	}

	point, ok := app.forecastPointFor(c, input)
	if !ok {
		return
	}

	var forecast *weather.Forecast
	var err error
	if elevation != nil {
		forecast, err = app.weatherService.GetForecastAtElevation(*point, *elevation)
	} else {
		forecast, err = app.weatherService.GetForecast(*point)
	}
	if err != nil {
		if errors.Is(err, weather.ErrElevationOutOfRange) {
			writeElevationOutOfRange(c)
			return
		}
		if errors.Is(err, openmeteo.ErrDailyLimit) {
			writeDailyLimit(c, err)
			return
		}
		app.logger.Error("failed to get weather forecast",
			"latitude", *input.Latitude, "longitude", *input.Longitude, "error", err)
		c.JSON(http.StatusBadGateway, ErrorResponse{Error: "failed to get forecast"})
		return
	}

	// The adjusted water reads only the stored station fit: no Open-Meteo or station call (MEDI-357). A
	// failed read leaves the forecast as it is, with adjustment.status unavailable.
	adjustment, err := weather.AdjustWater(forecast, app.stationFits)
	if err != nil {
		app.logger.Warn("station fit not used for adjusted water",
			"latitude", *input.Latitude, "longitude", *input.Longitude, "error", err)
	}

	resp := newWeatherForecastResponse(forecast)
	addAdjustment(&resp, adjustment)
	c.JSON(http.StatusOK, resp)
}

// addAdjustment puts the adjusted water into the response: the fit in resp.Adjustment and each adjusted
// model's factor and arrays in its hourly model. Values are rounded to a thousandth of an inch.
func addAdjustment(resp *WeatherForecastResponse, a weather.WaterAdjustment) {
	resp.Adjustment = newWeatherAdjustment(a)
	for i := range resp.Hourly.Models {
		m := &resp.Hourly.Models[i]
		adj, ok := a.Models[m.Model]
		if !ok {
			continue
		}
		factor := adj.Factor
		m.AdjustmentFactor = &factor
		m.AdjustedPrecipitation = roundedThousandths(adj.Precipitation)
		m.AdjustedSnowfall = roundedThousandths(adj.Snowfall)
	}
}

func newWeatherAdjustment(a weather.WaterAdjustment) WeatherAdjustment {
	return WeatherAdjustment{
		Status:              string(a.Status),
		Reason:              a.Reason,
		StationName:         a.StationName,
		From:                a.From,
		To:                  a.To,
		ModelsWithoutFactor: append([]string{}, a.ModelsWithoutFactor...),
	}
}

// roundedThousandths copies values rounded to 3 decimals; nil stays nil.
func roundedThousandths(values []*float64) []*float64 {
	out := make([]*float64, len(values))
	for i, v := range values {
		if v != nil {
			r := math.Round(*v*1000) / 1000
			out[i] = &r
		}
	}
	return out
}

// forecastPointFor looks up the point for a weather route. When it fails it writes the error response and
// returns false: 400 for bad coordinates, 404 not_covered outside coverage,
// 503 daily_limit when the elevation fallback was refused at the limit, else 502.
func (app *App) forecastPointFor(c *gin.Context, input GetForecastPointInput) (*types.ForecastPoint, bool) {
	point, err := app.locationService.GetForecastPoint(*input.Latitude, *input.Longitude)
	if err != nil {
		switch {
		case errors.Is(err, location.ErrInvalidLatitude) || errors.Is(err, location.ErrInvalidLongitude):
			c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		case errors.Is(err, location.ErrNotCovered):
			c.JSON(http.StatusNotFound, ErrorResponse{Error: err.Error(), Code: errorCodeNotCovered})
		case errors.Is(err, openmeteo.ErrDailyLimit):
			writeDailyLimit(c, err)
		default:
			app.logger.Error("failed to look up forecast point for weather route",
				"path", c.FullPath(), "latitude", *input.Latitude, "longitude", *input.Longitude, "error", err)
			c.JSON(http.StatusBadGateway, ErrorResponse{Error: "failed to look up the point"})
		}
		return nil, false
	}
	return point, true
}

// writeDailyLimit answers 503 daily_limit, with Retry-After when the reset time is known.
func writeDailyLimit(c *gin.Context, err error) {
	var limit *openmeteo.DailyLimitError
	if errors.As(err, &limit) && !limit.ResetAt.IsZero() {
		c.Header("Retry-After", limit.ResetAt.UTC().Format(http.TimeFormat))
	}
	c.JSON(http.StatusServiceUnavailable, ErrorResponse{
		Error: "the daily limit of weather data calls is reached; try again later",
		Code:  errorCodeDailyLimit,
	})
}

// newWeatherForecastResponse turns the domain forecast into the response. A model with no value at all is
// left out; the others stay, whichever model is primary.
func newWeatherForecastResponse(f *weather.Forecast) WeatherForecastResponse {
	resp := WeatherForecastResponse{
		Point:  newWeatherForecastPoint(f.ForecastPoint, f.Timezone),
		Models: []WeatherModel{},
		Units:  weatherUnits,
		Hourly: WeatherHourly{
			Times: []string{}, SnowRatio: []float64{}, SnowRatioSource: []string{}, Models: []WeatherHourlyModel{},
		},
		Daily:                WeatherDaily{Dates: []string{}, Sunrise: []*string{}, Sunset: []*string{}, Models: []WeatherDailyModel{}},
		Source:               openMeteoSource,
		DerivedElevationInfo: newDerivedElevationInfo(f.Derived),
	}
	resp.FetchedAt = fetchedAt(f.FetchedAt)

	var hours []weather.HourlyForecast
	for _, day := range f.DailyForecasts {
		resp.Daily.Dates = append(resp.Daily.Dates, day.Timestamp.Format(time.DateOnly))
		resp.Daily.Sunrise = append(resp.Daily.Sunrise, localTime(day.Sunrise))
		resp.Daily.Sunset = append(resp.Daily.Sunset, localTime(day.Sunset))
		for _, h := range day.HourlyForecasts {
			resp.Hourly.Times = append(resp.Hourly.Times, h.Start.Format(time.RFC3339))
			resp.Hourly.SnowRatio = append(resp.Hourly.SnowRatio, round2(h.SnowRatio))
			resp.Hourly.SnowRatioSource = append(resp.Hourly.SnowRatioSource, snowRatioSource(h.SnowRatioSource))
			hours = append(hours, h)
		}
	}

	for _, m := range weather.AllModels {
		hourly, hourlyOK := hourlyModel(m.ID, hours)
		daily, dailyOK := dailyModel(m.ID, f.DailyForecasts)
		if !hourlyOK && !dailyOK {
			continue
		}
		resp.Models = append(resp.Models, WeatherModel{
			ID: m.ID, Name: m.Name, Primary: m.ID == f.PrimaryModel, Kind: string(m.Kind), InConsensus: m.InConsensus,
		})
		resp.Hourly.Models = append(resp.Hourly.Models, hourly)
		resp.Daily.Models = append(resp.Daily.Models, daily)
	}
	if f.HasConditions {
		resp.Conditions = conditions(hours)
	}
	return resp
}

// localTime is t in RFC 3339 with its offset, or nil.
func localTime(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(time.RFC3339)
	return &s
}

// conditions builds the point's arrays, one entry per hour.
func conditions(hours []weather.HourlyForecast) *WeatherConditions {
	n := len(hours)
	c := &WeatherConditions{
		ApparentTemperature:      make([]*float64, n),
		RelativeHumidity:         make([]*int, n),
		PrecipitationProbability: make([]*int, n),
		CloudCoverLow:            make([]*int, n),
		CloudCoverMid:            make([]*int, n),
		CloudCoverHigh:           make([]*int, n),
		Visibility:               make([]*float64, n),
		WeatherCode:              make([]*int, n),
		IsDay:                    make([]*bool, n),
	}
	pct := func(v *float64) *int {
		if v == nil {
			return nil
		}
		p := percent(*v)
		return &p
	}
	for i, h := range hours {
		pc := h.Conditions
		if pc == nil {
			continue
		}
		c.ApparentTemperature[i] = pc.ApparentTemperatureF
		c.RelativeHumidity[i] = pct(pc.RelativeHumidity)
		c.PrecipitationProbability[i] = pct(pc.PrecipitationProbability)
		c.CloudCoverLow[i] = pct(pc.CloudCoverLow)
		c.CloudCoverMid[i] = pct(pc.CloudCoverMid)
		c.CloudCoverHigh[i] = pct(pc.CloudCoverHigh)
		c.Visibility[i] = pc.VisibilityFt
		c.WeatherCode[i] = pc.WeatherCode
		c.IsDay[i] = pc.IsDay
	}
	return c
}

// snowRatioSource is the source's name in the response; an hour with none set used the default ratio.
func snowRatioSource(s weather.SnowRatioSource) string {
	if s == "" {
		return string(weather.SnowRatioDefault)
	}
	return string(s)
}

// newWeatherForecastPoint describes the point; timezone fills in a point with no time zone of its own.
func newWeatherForecastPoint(fp types.ForecastPoint, timezone string) WeatherForecastPoint {
	p := WeatherForecastPoint{
		Latitude:        fp.Coordinates.Latitude,
		Longitude:       fp.Coordinates.Longitude,
		Elevation:       fp.Elevation.Feet,
		ElevationSource: string(fp.ElevationSource),
		Name:            fp.Location.Name,
		County:          fp.Location.County,
		State:           fp.Location.State,
		Country:         fp.Location.Country,
		CountryCode:     fp.Location.CountryCode,
		TimeZone:        fp.TimeZone,
	}
	if p.TimeZone == "" {
		p.TimeZone = timezone
	}
	return p
}

// fetchedAt is t in UTC, or nil when it is unknown.
func fetchedAt(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	utc := t.UTC()
	return &utc
}

// hourlyModel builds one model's hourly arrays and reports whether it has any value.
func hourlyModel(model string, hours []weather.HourlyForecast) (WeatherHourlyModel, bool) {
	n := len(hours)
	s := WeatherHourlyModel{
		Model:         model,
		Temperature:   make([]*float64, n),
		Precipitation: make([]*float64, n),
		SnowWater:     make([]*float64, n),
		RainWater:     make([]*float64, n),
		Snowfall:      make([]*float64, n),
		SnowDepth:     make([]*float64, n),
		WindSpeed:     make([]*float64, n),
		WindGust:      make([]*float64, n),
		WindDirection: make([]*float64, n),
		CloudCover:    make([]*int, n),
		FreezingLevel: make([]*float64, n),
	}
	found := false
	set := func(dst []*float64, i int, v float64, ok bool) {
		if ok {
			dst[i] = &v
			found = true
		}
	}
	setInt := func(dst []*int, i int, v int, ok bool) {
		if ok {
			dst[i] = &v
			found = true
		}
	}
	for i, h := range hours {
		if t, ok := h.Temperature[model]; ok {
			set(s.Temperature, i, t.Fahrenheit, true)
		}
		if p, ok := h.Precipitation[model]; ok {
			set(s.Precipitation, i, p.Inches, true)
		}
		if p, ok := h.SnowWater[model]; ok {
			set(s.SnowWater, i, p.Inches, true)
		}
		if p, ok := h.RainWater[model]; ok {
			set(s.RainWater, i, p.Inches, true)
		}
		if p, ok := h.Snowfall[model]; ok {
			set(s.Snowfall, i, p.Inches, true)
		}
		if d, ok := h.SnowDepth[model]; ok {
			set(s.SnowDepth, i, d.Feet, true)
		}
		if w, ok := h.Wind[model]; ok {
			set(s.WindSpeed, i, w.Speed.Mph, true)
			// The domain sends a gust of -1 for a model without gusts: that is missing, not a value.
			set(s.WindGust, i, w.Gusts.Mph, w.Gusts.Mph >= 0)
			// An out-of-range direction comes as -1.
			set(s.WindDirection, i, w.Direction.Degrees, w.Direction.Degrees >= 0)
		}
		if v, ok := h.CloudCover[model]; ok {
			setInt(s.CloudCover, i, percent(v), true)
		}
		if v, ok := h.FreezingLevelHeight[model]; ok {
			set(s.FreezingLevel, i, v, true)
		}
	}
	return s, found
}

// dailyModel builds one model's daily arrays and reports whether it has any value.
func dailyModel(model string, days []weather.DailyForecast) (WeatherDailyModel, bool) {
	n := len(days)
	s := WeatherDailyModel{
		Model:         model,
		Partial:       make([]bool, n),
		High:          make([]*float64, n),
		Low:           make([]*float64, n),
		Snowfall:      make([]*float64, n),
		Precipitation: make([]*float64, n),
		MaxWindSpeed:  make([]*float64, n),
		MaxWindGust:   make([]*float64, n),
	}
	found := false
	set := func(dst []*float64, i int, v float64) {
		dst[i] = &v
		found = true
	}
	for i, d := range days {
		s.Partial[i] = d.PartialDay[model]
		if t, ok := d.HighTemperature[model]; ok {
			set(s.High, i, t.Fahrenheit)
		}
		if t, ok := d.LowTemperature[model]; ok {
			set(s.Low, i, t.Fahrenheit)
		}
		if p, ok := d.TotalSnowfall[model]; ok {
			set(s.Snowfall, i, p.Inches)
		}
		if p, ok := d.TotalPrecipitation[model]; ok {
			set(s.Precipitation, i, p.Inches)
		}
		if w, ok := d.MaxWindSpeed[model]; ok {
			set(s.MaxWindSpeed, i, w.Mph)
		}
		if w, ok := d.MaxWindGusts[model]; ok && w.Mph >= 0 {
			set(s.MaxWindGust, i, w.Mph)
		}
	}
	return s, found
}

// percent turns the domain's 0 to 1 fraction back into a whole percentage.
func percent(fraction float64) int {
	return int(math.Round(fraction * 100))
}
