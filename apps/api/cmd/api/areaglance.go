package main

import (
	"context"
	"errors"
	"math"
	"net/http"
	"sync"
	"time"

	"medi/internal/areas"
	"medi/internal/avalanche"
	"medi/internal/avalanchelog"
	"medi/internal/location"
	"medi/internal/providers/openmeteo"
	"medi/internal/snowpack"
	"medi/internal/weather"

	"github.com/gin-gonic/gin"
)

// Statuses of the weather part of an area's glance.
const (
	glanceWeatherOK         = "ok"
	glanceWeatherDailyLimit = "daily_limit"
	glanceWeatherNotCovered = "not_covered"
	glanceWeatherFailed     = "failed"
)

// Statuses of the snowpack part of an area's glance.
const (
	glanceSnowpackOK        = "ok"
	glanceSnowpackNoStation = "no_station"
	glanceSnowpackFailed    = "failed"
)

// AreaGlanceResponse is the body of GET /areas/{id}/glance: one saved area's snow, wind, freezing level,
// avalanche danger and nearest SNOTEL station, for the Areas page's row and table. Each part has its own
// status, so one failing never hides the other. A value that can't be worked out is null, or left out of
// a day, never 0. It has no chances of snow: those cost about five times a forecast.
type AreaGlanceResponse struct {
	AreaID string `json:"areaId" example:"q3Xk9TzP2mLwR8sVb1Yc"`
	// ElevationFeet is the area's point's elevation, rounded; null when the point can't be looked up.
	ElevationFeet *float64 `json:"elevationFeet" example:"10318"`
	// Weather, GoodSnow and ThawNote are for the area's default elevation (MEDI-652), the entry of Elevations
	// marked default.
	Weather   AreaGlanceWeather   `json:"weather"`
	Avalanche AreaGlanceAvalanche `json:"avalanche"`
	// Station is the nearest SNOTEL station with a recent reading, within 15 miles; null when there is none
	// or SNOTEL failed.
	Station *AreaGlanceStation `json:"station"`
	// Elevations are the snow ranges at each elevation the area follows (MEDI-350), the place's own first. The
	// others are worked out from the same stored forecast, with no Open-Meteo call (ADR-0161). Exactly one is
	// marked default, with the same numbers as weather. Empty when the weather has no numbers.
	Elevations []AreaGlanceElevation `json:"elevations"`
	// Snowpack is the snow water now against normal at the nearest SNOTEL, British Columbia or Alberta station
	// with a normal, within 50 miles (MEDI-475). When the source failed or took over 4 seconds
	// (glanceSnowpackWait) it is the last one saved for the point, while its reading is at most 3 days old
	// (MEDI-816). Null unless snowpackStatus is ok.
	Snowpack *AreaGlanceSnowpack `json:"snowpack"`
	// SnowpackStatus says why snowpack is null: no_station when no station within 50 miles has a recent reading
	// and a normal, failed when the source failed or was slow and no recent enough one is saved.
	SnowpackStatus string `json:"snowpackStatus" example:"ok" enums:"ok,no_station,failed"`
	// GoodSnow is there only when the next 3 days meet every good-snow rule (MEDI-636,
	// internal/weather/goodsnow.go), with avalanche danger today and tomorrow known and below High.
	GoodSnow *AreaGlanceGoodSnow `json:"goodSnow,omitempty"`
	// ThawNote is there only when the freezing level is above the area's default elevation in the next 3 days.
	ThawNote *AreaGlanceThawNote `json:"thawNote,omitempty"`
	// RowDanger is the higher of today's and tomorrow's avalanche danger, 1 (Low) to 5 (Extreme); left out
	// when neither is known.
	RowDanger *int `json:"rowDanger,omitempty" example:"3"`
	// RecentAvalanches is what was reported near the area in the last 7 days (MEDI-694), the same for every account:
	// CAIC's records are never in it. It is read from Medi's store alone, with no new collection (ADR-0694). Null
	// when the store can't be read, or its sources weren't read in the last 24 hours.
	RecentAvalanches *AreaGlanceAvalanches `json:"recentAvalanches"`
	Source           WeatherSource         `json:"source"`
}

// AreaGlanceAvalanches counts the avalanches reported within 50 km of the area in the last 7 days.
type AreaGlanceAvalanches struct {
	// Count is 0 when none was reported, which doesn't mean that none happened.
	Count int `json:"count" example:"6"`
	// LargestSize is the largest destructive size, 1 to 5; null when no report has one.
	LargestSize *float64 `json:"largestSize" example:"2.5"`
	// Sources are the ones that were counted, each to be credited with its link.
	Sources []AreaGlanceReportSource `json:"sources"`
}

// AreaGlanceReportSource credits one source of avalanche reports.
type AreaGlanceReportSource struct {
	Name string `json:"name" example:"Avalanche Canada Mountain Information Network"`
	URL  string `json:"url" example:"https://avalanche.ca/min"`
}

// AreaGlanceGoodSnow says why the area's next 3 days are good snow.
type AreaGlanceGoodSnow struct {
	// Reason is one short plain sentence.
	Reason string `json:"reason" example:"9″ of dry snow by Friday, light wind"`
	// AverageInches and LastDay are the sentence's snow, before rounding, and its day, so a client can write it
	// in its own units (MEDI-897).
	AverageInches float64 `json:"averageInches" example:"9.2"`
	LastDay       string  `json:"lastDay" example:"Friday" enums:"Sunday,Monday,Tuesday,Wednesday,Thursday,Friday,Saturday"`
}

// AreaGlanceThawNote is the first day the freezing level is above the area's default elevation.
type AreaGlanceThawNote struct {
	// Date is that day, YYYY-MM-DD in the area's time zone.
	Date string `json:"date" example:"2026-12-31"`
	// Precipitation is true when precipitation falls that day while the freezing level is above the area.
	Precipitation bool `json:"precipitation" example:"true"`
	// Text is the note in a few words: "Rain possible" with precipitation, else "Thaw", and when.
	Text string `json:"text" example:"Rain possible Thu afternoon"`
}

// AreaGlanceSnowpack is the numbers of GET /snow/season's summary, from the cheap summary call only: it never
// asks for the station's full record.
type AreaGlanceSnowpack struct {
	// PercentOfNormal is water over normal, a whole number; null with PercentReason too_early when the normal
	// is under 1.0 inch.
	PercentOfNormal *int    `json:"percentOfNormal" example:"124"`
	PercentReason   *string `json:"percentReason" example:"too_early"`
	WaterInches     float64 `json:"waterInches" example:"11.8"`
	NormalInches    float64 `json:"normalInches" example:"9.5"`
	// PercentOfPeak is water now over the station's usual peak, a whole number; null without a peak.
	PercentOfPeak *int `json:"percentOfPeak" example:"47"`
	// Date is the station's day the numbers are from, YYYY-MM-DD.
	Date          string  `json:"date" example:"2026-12-29"`
	StationName   string  `json:"stationName" example:"Red Mountain Pass"`
	DistanceMiles float64 `json:"distanceMiles" example:"0.5"`
	// Source credits the station's network, with the licence's attribution statement where it asks for one.
	Source SnowSeasonSource `json:"source"`
}

// glanceSnowpackWait is the longest the glance waits for its snowpack part, from the request's start, once
// the other parts are done. After it the point's saved summary is used; the slower answer still fills the
// summary's cache and is saved.
const glanceSnowpackWait = 4 * time.Second

// glanceAvalanchesWait is the longest the glance waits for the store of avalanche reports.
const glanceAvalanchesWait = 4 * time.Second

// AreaGlanceElevation is one followed elevation's snow ranges over the next 24 hours, 3, 7 and 14 days.
type AreaGlanceElevation struct {
	Label string  `json:"label" example:"Ski line"`
	Feet  float64 `json:"feet" example:"12500"`
	// Default is true for the one elevation the main values are for: the area's default, or the place's own
	// when none is set or the default is out of range for the point.
	Default bool                 `json:"default" example:"true"`
	Next24h *AreaGlanceSnowRange `json:"next24h"`
	Next3d  *AreaGlanceSnowRange `json:"next3d"`
	Next7d  *AreaGlanceSnowRange `json:"next7d"`
	// Next14d is as in weather.
	Next14d *AreaGlanceSnowRange `json:"next14d,omitempty"`
}

// AreaGlanceStation is the nearest SNOTEL station's latest measured snow.
type AreaGlanceStation struct {
	Name          string  `json:"name" example:"Mesa Lakes"`
	DistanceMiles float64 `json:"distanceMiles" example:"0.8"`
	// Date is the station's day the readings are from, YYYY-MM-DD.
	Date string `json:"date" example:"2026-12-26"`
	// NewSnow24hInches is the rise in depth over the last 24 hours, never below 0; null when not measured.
	NewSnow24hInches *float64 `json:"newSnow24hInches" example:"4"`
	// DepthInches is the snow depth; null when not measured.
	DepthInches *float64 `json:"depthInches" example:"48"`
}

// AreaGlanceSnowRange is the lowest and highest model's snow over a window, in inches, from the models that
// cover the whole window.
type AreaGlanceSnowRange struct {
	Low  float64 `json:"low" example:"2.1"`
	High float64 `json:"high" example:"6.4"`
	// Models is how many models cover the whole window.
	Models int `json:"models" example:"6"`
	AreaGlanceLikelySnow
}

// AreaGlanceLikelySnow is a snow period's main number and likely range across its models, in inches.
type AreaGlanceLikelySnow struct {
	// Average is the mean of the models' totals: the main number.
	Average float64 `json:"average" example:"4.2"`
	// LikelyLow and LikelyHigh are the 25th and 75th percentile of the models' totals; the lowest and
	// highest model with fewer than 4 models.
	LikelyLow  float64 `json:"likelyLow" example:"3.4"`
	LikelyHigh float64 `json:"likelyHigh" example:"5.1"`
	// ModelsSplit is true when the highest model is at least twice the lowest and 4 inches or more above it.
	ModelsSplit bool `json:"modelsSplit" example:"true"`
}

// AreaGlanceBands is one day's danger by elevation band: 1 (Low) to 5 (Extreme), or null for a band with
// no rating (including early season).
type AreaGlanceBands struct {
	Above *int `json:"above" example:"3"`
	Near  *int `json:"near" example:"3"`
	Below *int `json:"below" example:"2"`
}

// AreaGlanceWeather is today's snowfall and strongest gust, the snow windows and the next 3 days, in the
// area's time zone.
type AreaGlanceWeather struct {
	// Status is ok, daily_limit (Open-Meteo's daily calls are used up and nothing recent is cached),
	// not_covered or failed. Only ok has values.
	Status string `json:"status" example:"ok" enums:"ok,daily_limit,not_covered,failed"`
	// Date is today, YYYY-MM-DD in TimeZone.
	Date     string `json:"date,omitempty" example:"2026-12-26"`
	TimeZone string `json:"timeZone,omitempty" example:"America/Denver"`
	// FetchedAt is when the data came from Open-Meteo, in UTC.
	FetchedAt *time.Time `json:"fetchedAt,omitempty" example:"2026-12-26T15:00:00Z"`
	// Snow is today's snowfall in inches across the models with the whole day; null when none has it.
	Snow *AreaGlanceSnow `json:"snow"`
	// NoSnow is true when the highest model rounds to 0.0 inches.
	NoSnow bool `json:"noSnow" example:"false"`
	// ModelsDisagree is true when the high is more than twice the low and over 1 inch above it: show the range.
	ModelsDisagree bool `json:"modelsDisagree" example:"false"`
	// GustMph is the middle of the models' strongest gusts today; null when no model has gusts.
	GustMph *float64 `json:"gustMph" example:"34"`
	// ResetAt is when Open-Meteo calls start again, for daily_limit.
	ResetAt *time.Time `json:"resetAt,omitempty" example:"2026-12-27T00:00:00Z"`
	// Next24h, Next3d and Next7d are the snow ranges from the current hour; a model that doesn't cover the
	// whole window is left out of it. Null when no model covers it.
	Next24h *AreaGlanceSnowRange `json:"next24h"`
	Next3d  *AreaGlanceSnowRange `json:"next3d"`
	Next7d  *AreaGlanceSnowRange `json:"next7d"`
	// Next14d is the snow from the current hour to the end of the saved forecast's 14th day, from the models
	// with every hour of it. Left out with fewer than 2 such models.
	Next14d *AreaGlanceSnowRange `json:"next14d,omitempty"`
	// FreezingToday and FreezingTomorrow are each day's lowest and highest freezing level in feet above sea
	// level, the middle of the models; null when no model has it for the whole day.
	FreezingToday    *AreaGlanceFreezing `json:"freezingToday"`
	FreezingTomorrow *AreaGlanceFreezing `json:"freezingTomorrow"`
	// Days are today, tomorrow and the day after in TimeZone, in that order; left out unless status is ok.
	Days []AreaGlanceDay `json:"days,omitempty"`
}

// AreaGlanceDay is one day's temperature, sky, wind and freezing level at the area's default elevation,
// across the models in consensus. A model that lacks an hour a value needs is left out of that value; a value
// no model has is left out.
type AreaGlanceDay struct {
	// Date is the day, YYYY-MM-DD in the area's time zone.
	Date string `json:"date" example:"2026-12-26"`
	// High and Low are the day's highest and lowest temperature, in °F.
	High *AreaGlanceLikely `json:"high,omitempty"`
	Low  *AreaGlanceLikely `json:"low,omitempty"`
	Sky  *AreaGlanceSky    `json:"sky,omitempty"`
	// Gust is the day's strongest gust, in mph.
	Gust *AreaGlanceGust `json:"gust,omitempty"`
	// Wind is the average sustained wind from 06:00 to 18:00, in mph.
	Wind *AreaGlanceLikely `json:"wind,omitempty"`
	// Freezing is the highest freezing level from 06:00 to 18:00, in feet above sea level.
	Freezing *AreaGlanceLikely `json:"freezing,omitempty"`
}

// AreaGlanceLikely is the average of the models' values and their likely range.
type AreaGlanceLikely struct {
	Average float64 `json:"average" example:"24.5"`
	// LikelyLow and LikelyHigh are the 25th and 75th percentile of the models' values; the lowest and highest
	// with fewer than 4 models.
	LikelyLow  float64 `json:"likelyLow" example:"22"`
	LikelyHigh float64 `json:"likelyHigh" example:"27.5"`
}

// AreaGlanceSky is the sky word most models have from 06:00 to 18:00.
type AreaGlanceSky struct {
	Word string `json:"word" example:"Partly cloudy" enums:"Snow,Rain,Cloudy,Partly cloudy,Sunny"`
	// Agree is how many of the Models models have this word.
	Agree  int `json:"agree" example:"5"`
	Models int `json:"models" example:"7"`
}

// AreaGlanceGust is the strongest gust and when it comes.
type AreaGlanceGust struct {
	AreaGlanceLikely
	// PeaksAt is the start of the hour the average of the models is highest, local with its UTC offset (RFC 3339).
	PeaksAt string `json:"peaksAt" example:"2026-12-26T14:00:00-07:00"`
	// WindFromDeg is where the wind comes from in that hour, in degrees, the mean of the models; left out when
	// no model has a direction or they cancel out.
	WindFromDeg *int `json:"windFromDeg,omitempty" example:"270"`
}

// AreaGlanceFreezing is one day's lowest and highest freezing level, in feet above sea level.
type AreaGlanceFreezing struct {
	LowFt  float64 `json:"lowFt" example:"8200"`
	HighFt float64 `json:"highFt" example:"10400"`
	// Models is how many models have the level for every hour of the day.
	Models int `json:"models" example:"6"`
}

// AreaGlanceSnow is the low, middle and high of the models' snowfall, in inches. The middle is the average of the
// models in consensus; the low and high are the lowest and highest model.
type AreaGlanceSnow struct {
	Low    float64 `json:"low" example:"1.2"`
	Middle float64 `json:"middle" example:"2.4"`
	High   float64 `json:"high" example:"3.1"`
	AreaGlanceLikelySnow
}

// AreaGlanceAvalanche is the highest danger of the forecast's first rated day.
type AreaGlanceAvalanche struct {
	// Status is rated, no_rating, early_season, summary (text without ratings), expired, link_only,
	// no_zone, off_season, no_forecast or failed. Only rated, and link_only with the zone's map rating,
	// have a level.
	Status string `json:"status" example:"rated" enums:"rated,no_rating,early_season,summary,expired,link_only,no_zone,off_season,no_forecast,failed"`
	// Level is 1 (Low) to 5 (Extreme), or null.
	Level *int `json:"level" example:"3"`
	// Rating is the level's word, such as considerable; empty with no level.
	Rating string `json:"rating,omitempty" example:"considerable"`
	// Day is today, tomorrow or later for the rated day. An evening forecast starts tomorrow; today is then the
	// rating of the one it replaced, when Medi saved it (endedToday).
	Day string `json:"day,omitempty" example:"today"`
	// Date is the rated day, YYYY-MM-DD, when the source gives one.
	Date string `json:"date,omitempty" example:"2026-12-26"`
	// DayName is the center's name for the day, such as Saturday, when it gives one.
	DayName string `json:"dayName,omitempty" example:"Saturday"`
	// Center is the avalanche center's name, when a forecast came back.
	Center string `json:"center,omitempty" example:"Colorado Avalanche Information Center"`
	// CenterShortName is the center's short name, such as CAIC, when a forecast came back.
	CenterShortName string `json:"centerShortName,omitempty" example:"CAIC"`
	// Today and Tomorrow are each day's danger by band; null when the forecast has no such day or no
	// ratings (expired, link_only, summary and every status without a forecast).
	Today    *AreaGlanceBands `json:"today"`
	Tomorrow *AreaGlanceBands `json:"tomorrow"`
	// EndedToday is there only when today, and the level with it, are from the center's earlier forecast: this
	// one starts tomorrow. Say beside the rating that its forecast has ended. Without it, a null today beside a
	// rated tomorrow means Medi saved no rating for today.
	EndedToday *AreaGlanceEndedToday `json:"endedToday,omitempty"`
	// Problems are the forecast's avalanche problem names, primary first; empty when it has none, or covers neither today nor tomorrow.
	Problems []string `json:"problems"`
	// IssuedDate is the day the center published the forecast, YYYY-MM-DD in the area's time zone; left out
	// when unknown. For expired, the page says "No new avalanche forecast since" that day.
	IssuedDate string `json:"issuedDate,omitempty" example:"2026-12-25"`
	// ExpiresAt is when the center says the forecast stops being valid; left out when unknown.
	ExpiresAt *time.Time `json:"expiresAt,omitempty" example:"2026-12-27T00:00:00Z"`
	// Warning is true when the center has an avalanche warning in effect for the zone.
	Warning bool `json:"warning" example:"false"`
	// Bulletin is "watch" for an avalanche watch or "special" for a special avalanche bulletin in effect; left out when there is none, or when warning is true.
	Bulletin string `json:"bulletin,omitempty" example:"watch"`
	// ForecastURL links to the center's forecast.
	ForecastURL string `json:"forecastUrl,omitempty"`
}

// AreaGlanceEndedToday says when the forecast that rated today ended, both local with their UTC offset (RFC 3339).
type AreaGlanceEndedToday struct {
	// EndedAt is when the forecast ended: its own end, or when the center published the newer one.
	EndedAt string `json:"endedAt" example:"2026-12-31T16:30:00-07:00"`
	// Until is midnight at the end of today, when the rating no longer holds.
	Until string `json:"until" example:"2027-01-01T00:00:00-07:00"`
}

// handleGetAreaGlance godoc
// @Summary      Snow, wind, freezing level, avalanche danger and the nearest station for a saved area
// @Description  For one of the signed-in user's areas: its elevation; today's snowfall (low, middle and high of the models), strongest gust and freezing level (today and tomorrow) in the area's time zone; the snow range and model count for the next 24 hours, 3 days and 7 days, leaving out a model that doesn't cover the whole window; the same from the current hour to the end of the saved forecast's 14th day, left out with fewer than 2 models that reach it; the highest avalanche danger of the first rated day, and today's and tomorrow's danger by band with the forecast's problems; the nearest SNOTEL station's new snow and depth; and the snowpack against normal at the nearest station with a normal within 50 miles, from the summary call only, or the last one saved for the point, at most 3 days old, when the source failed or took over 4 seconds (null when there is none, with snowpackStatus saying why). Each snow period also has the average of its models, the likely range (25th to 75th percentile, or the lowest and highest with fewer than 4 models) and whether the models are split. Today, tomorrow and the day after each have, at the default elevation, the high and low temperature, the strongest gust with its hour and direction, the daytime wind and the daytime high freezing level, each as the models' average and likely range, and the most common daytime sky word with how many models agree. The area's elevations each have their snow ranges, and one is marked default: the snow, goodSnow and thawNote are worked out at that elevation (defaultElevationFeet of the area, else the place's own). The answer has goodSnow, thawNote and rowDanger only when they apply. recentAvalanches is the number of avalanches reported within 50 km in the last 7 days and the largest size, from Medi's stored reports alone, with no call to their sources and without CAIC's records; null when those sources weren't read in the last 24 hours. Each part has its own status, and a value that can't be worked out is null, or left out of a day. The weather comes from the point's full forecast: the forecast page's cache, else the forecast saved in Firestore, with no Open-Meteo call; only a forecast not saved in the last 3 hours costs a call, from the glance's quarter of the daily cap. No chances of snow. Another user's area answers 404, like a missing one.
// @Tags         areas
// @Produce      json
// @Param        Authorization  header    string  true  "Bearer <Firebase ID token>"
// @Param        id             path      string  true  "Area ID"
// @Success      200            {object}  AreaGlanceResponse
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      404            {object}  ErrorResponse  "no such area for this user (code not_found)"
// @Failure      503            {object}  ErrorResponse  "the saved areas can't be read (code areas_unavailable)"
// @Router       /areas/{id}/glance [get]
func (app *App) handleGetAreaGlance(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	area, err := app.areasService.Get(c.Request.Context(), user.UID, c.Param("id"))
	if err != nil {
		app.writeAreasError(c, err)
		return
	}

	// Beside the glance's other parts. Claude's compare_areas doesn't give this one, so it isn't in areaGlance.
	recent := make(chan *AreaGlanceAvalanches, 1)
	go func() { recent <- app.glanceAvalanches(c.Request.Context(), area) }()
	resp := app.areaGlance(area, glanceSources{locations: app.locationService, today: app.todayService})
	resp.RecentAvalanches = <-recent
	c.JSON(http.StatusOK, resp)
}

// glanceAvalanches is what was reported near the area in the last 7 days, or nil when nobody can say.
func (app *App) glanceAvalanches(ctx context.Context, area areas.Area) *AreaGlanceAvalanches {
	if app.avalancheLog == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, glanceAvalanchesWait)
	defer cancel()
	recent, err := app.avalancheLog.Recent(ctx, area.Latitude, area.Longitude)
	if err != nil {
		app.logger.Warn("failed to read the recent avalanches near a saved area", "error", err)
	}
	return newAreaGlanceAvalanches(recent)
}

func newAreaGlanceAvalanches(recent *avalanchelog.Recent) *AreaGlanceAvalanches {
	if recent == nil {
		return nil
	}
	out := &AreaGlanceAvalanches{Count: recent.Avalanches, LargestSize: recent.LargestSize, Sources: []AreaGlanceReportSource{}}
	for _, source := range recent.Sources {
		out.Sources = append(out.Sources, AreaGlanceReportSource{Name: source.Name, URL: source.URL})
	}
	return out
}

// glanceSources are the parts of a glance that can call Open-Meteo: the site's, or the ones that spend from
// Claude's share of the day's cap (compare_areas, MEDI-835).
type glanceSources struct {
	locations forecastPointLookup
	today     weather.TodayService
}

// areaGlance puts one area's glance together, for the Areas page and for Claude.
func (app *App) areaGlance(area areas.Area, from glanceSources) AreaGlanceResponse {
	resp := AreaGlanceResponse{AreaID: area.ID, Source: openMeteoSource, Elevations: []AreaGlanceElevation{}}
	// The snowpack runs beside the other parts and is read only once they are done, so a slow or failed
	// snowpack source never holds them back or changes them.
	var pendingSnowpack *snowpack.PendingSummary
	if app.snowpackSummaries != nil {
		pendingSnowpack = app.snowpackSummaries.Start(area.Latitude, area.Longitude, app.snowpackWait())
	}
	var today *weather.Today
	var danger avalanche.DangerGlance
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		resp.Weather, resp.ElevationFeet, resp.Elevations, today = app.glanceWeather(area, from)
	}()
	go func() {
		defer wg.Done()
		resp.Station = app.glanceStation(area)
	}()
	go func() {
		defer wg.Done()
		f, err := app.avalancheService.GetForecast(area.Latitude, area.Longitude)
		if err != nil && !errors.Is(err, avalanche.ErrNoZone) && !errors.Is(err, avalanche.ErrNoForecast) {
			app.logger.Error("failed to get the avalanche forecast for a saved area", "error", err)
		}
		zone := ""
		if f != nil {
			zone = app.forecastZone(f, area.Latitude, area.Longitude)
		}
		danger = avalanche.Glance(f.OnDay(app.clock(), zone), err)
		resp.Avalanche = newAreaGlanceAvalanche(danger)
		if f != nil {
			resp.Avalanche.IssuedDate = avalanche.PublishedDay(f.PublishedTime, zone)
		}
	}()
	wg.Wait()
	resp.GoodSnow, resp.ThawNote = newAreaGlanceGoodSnow(today, danger), newAreaGlanceThawNote(today)
	resp.RowDanger = dangerLevelOrNil(danger.RowDanger())
	resp.Snowpack, resp.SnowpackStatus = newGlanceSnowpackPart(pendingSnowpack)
	return resp
}

// clock is the current time, or the test's own.
func (app *App) clock() time.Time {
	if app.glanceNow != nil {
		return app.glanceNow()
	}
	return time.Now()
}

// snowpackWait is glanceSnowpackWait, or the test's own wait.
func (app *App) snowpackWait() time.Duration {
	if app.glanceSnowpackWait > 0 {
		return app.glanceSnowpackWait
	}
	return glanceSnowpackWait
}

// newGlanceSnowpackPart waits for the snowpack and gives it its status. pending is nil in an app without a
// snowpack source.
func newGlanceSnowpackPart(pending *snowpack.PendingSummary) (*AreaGlanceSnowpack, string) {
	if pending == nil {
		return nil, glanceSnowpackFailed
	}
	sum, err := pending.Wait()
	switch {
	case errors.Is(err, snowpack.ErrNoNormalStation):
		return nil, glanceSnowpackNoStation
	case err != nil:
		return nil, glanceSnowpackFailed
	}
	return newAreaGlanceSnowpack(sum), glanceSnowpackOK
}

func newAreaGlanceSnowpack(sum *snowpack.SnowpackSummary) *AreaGlanceSnowpack {
	s := &AreaGlanceSnowpack{
		PercentOfNormal: sum.PercentOfNormal, WaterInches: sum.WaterIn, NormalInches: sum.NormalIn,
		PercentOfPeak: sum.PercentOfPeak, Date: sum.Date, StationName: sum.Station.Name,
		DistanceMiles: sum.Station.DistanceMiles,
		Source:        SnowSeasonSource{Name: sum.Source.Name, URL: sum.Source.URL, Attribution: sum.Source.Attribution},
	}
	if sum.PercentReason != "" {
		reason := sum.PercentReason
		s.PercentReason = &reason
	}
	return s
}

// forecastZone is the time zone to name a forecast's days in: the forecast's own, else its point's
// (an offline lookup); "" when neither is known.
func (app *App) forecastZone(f *avalanche.AvalancheForecast, latitude, longitude float64) string {
	if f.TimeZone != "" || app.timezones == nil {
		return f.TimeZone
	}
	zone, err := app.timezones.GetTimezone(latitude, longitude)
	if err != nil {
		return ""
	}
	return zone
}

// glanceWeather looks the area's point up (cached) and reads its weather at the area's default elevation,
// with the snow ranges at each elevation the area follows. The elevation is the point's own, nil when the
// point can't be looked up. The last value is the weather at the default elevation, nil when there is none.
func (app *App) glanceWeather(area areas.Area, from glanceSources) (AreaGlanceWeather, *float64, []AreaGlanceElevation, *weather.Today) {
	none := []AreaGlanceElevation{}
	point, err := from.locations.GetForecastPoint(area.Latitude, area.Longitude)
	switch {
	case errors.Is(err, location.ErrNotCovered):
		return AreaGlanceWeather{Status: glanceWeatherNotCovered}, nil, none, nil
	case errors.Is(err, openmeteo.ErrDailyLimit):
		// USGS failed and the fallback elevation call was refused at the limit.
		return newGlanceDailyLimit(err), nil, none, nil
	case err != nil || point == nil:
		app.logger.Error("failed to look up the point of a saved area", "error", err)
		return AreaGlanceWeather{Status: glanceWeatherFailed}, nil, none, nil
	}
	elevation := math.Round(point.Elevation.Feet)
	var others []float64
	for i, e := range area.Elevations {
		if i > 0 {
			others = append(others, e.Feet)
		}
	}
	today, err := from.today.GetToday(*point, others...)
	if errors.Is(err, openmeteo.ErrDailyLimit) {
		return newGlanceDailyLimit(err), &elevation, none, nil
	}
	if err != nil {
		app.logger.Error("failed to get the weather for a saved area", "error", err)
		return AreaGlanceWeather{Status: glanceWeatherFailed}, &elevation, none, nil
	}
	if len(area.Elevations) == 0 {
		// The area's own elevation is not known yet: the point's elevation is the only one there is.
		area.Elevations = []areas.Elevation{{Label: areas.OwnElevationLabel, Feet: elevation}}
	}
	elevations, shown := newAreaGlanceElevations(area, today)
	return newAreaGlanceWeather(shown), &elevation, elevations, shown
}

// newAreaGlanceElevations pairs the area's elevations with their snow ranges: the place's own takes the
// glance's own, each other the one worked out for its feet. An elevation out of range for this point is left
// out. It marks the area's default, or the place's own when the default is out of range, and returns the
// weather at the one it marks.
func newAreaGlanceElevations(area areas.Area, own *weather.Today) ([]AreaGlanceElevation, *weather.Today) {
	out := []AreaGlanceElevation{}
	shown, marked := own, 0
	for i, e := range area.Elevations {
		at := own
		if i > 0 {
			at = own.AtElevation(e.Feet)
		}
		if at == nil {
			continue
		}
		if i == area.DefaultElevation() {
			shown, marked = at, len(out)
		}
		out = append(out, AreaGlanceElevation{
			Label: e.Label, Feet: e.Feet,
			Next24h: newAreaGlanceSnowRange(at.Next24h), Next3d: newAreaGlanceSnowRange(at.Next3d), Next7d: newAreaGlanceSnowRange(at.Next7d),
			Next14d: newAreaGlanceSnowRange(at.Next14d),
		})
	}
	out[marked].Default = true
	return out, shown
}

// glanceStation is the nearest SNOTEL station with a recent reading, or nil when there is none or SNOTEL
// failed. Other networks' stations (British Columbia's, ADR-0174) are never asked: the Areas page labels the
// station SNOTEL and shows no other network's credit, and nearer ones must not push the SNOTEL station out.
func (app *App) glanceStation(area areas.Area) *AreaGlanceStation {
	if app.snowDepthService == nil {
		return nil
	}
	nearby, err := app.snowDepthService.GetNearbySNOTELStations(area.Latitude, area.Longitude)
	if err != nil {
		app.logger.Warn("failed to get the nearest snow station for a saved area", "error", err)
		return nil
	}
	for _, r := range nearby.Stations {
		if r.Station.Network != snowpack.NetworkSNOTEL {
			continue
		}
		return &AreaGlanceStation{
			Name: r.Station.Name, DistanceMiles: r.Station.DistanceMiles, Date: r.Date,
			NewSnow24hInches: r.NewSnow24hIn, DepthInches: r.DepthIn,
		}
	}
	return nil
}

func newGlanceDailyLimit(err error) AreaGlanceWeather {
	w := AreaGlanceWeather{Status: glanceWeatherDailyLimit}
	var limit *openmeteo.DailyLimitError
	if errors.As(err, &limit) && !limit.ResetAt.IsZero() {
		reset := limit.ResetAt.UTC()
		w.ResetAt = &reset
	}
	return w
}

func newAreaGlanceWeather(t *weather.Today) AreaGlanceWeather {
	w := AreaGlanceWeather{
		Status:           glanceWeatherOK,
		Date:             t.Date,
		TimeZone:         t.TimeZone,
		FetchedAt:        fetchedAt(t.FetchedAt),
		NoSnow:           t.NoSnow(),
		ModelsDisagree:   t.ModelsDisagree(),
		GustMph:          t.GustMph,
		Next24h:          newAreaGlanceSnowRange(t.Next24h),
		Next3d:           newAreaGlanceSnowRange(t.Next3d),
		Next7d:           newAreaGlanceSnowRange(t.Next7d),
		Next14d:          newAreaGlanceSnowRange(t.Next14d),
		FreezingToday:    newAreaGlanceFreezing(t.FreezingToday),
		FreezingTomorrow: newAreaGlanceFreezing(t.FreezingTomorrow),
	}
	for _, d := range t.Days {
		w.Days = append(w.Days, newAreaGlanceDay(d))
	}
	if t.Snow != nil {
		w.Snow = &AreaGlanceSnow{Low: t.Snow.Low, Middle: t.Snow.Average, High: t.Snow.High, AreaGlanceLikelySnow: newAreaGlanceLikelySnow(t.Snow)}
	}
	return w
}

func newAreaGlanceDay(d weather.GlanceDay) AreaGlanceDay {
	day := AreaGlanceDay{
		Date: d.Date, High: newAreaGlanceLikely(d.HighF), Low: newAreaGlanceLikely(d.LowF),
		Wind: newAreaGlanceLikely(d.WindMph), Freezing: newAreaGlanceLikely(d.FreezingFt),
	}
	if d.Sky != nil {
		day.Sky = &AreaGlanceSky{Word: string(d.Sky.Word), Agree: d.Sky.Agree, Models: d.Sky.Models}
	}
	if d.Gust != nil {
		day.Gust = &AreaGlanceGust{
			AreaGlanceLikely: AreaGlanceLikely(d.Gust.LikelyRange),
			PeaksAt:          d.Gust.PeaksAt.Format(time.RFC3339), WindFromDeg: d.Gust.WindFromDeg,
		}
	}
	return day
}

func newAreaGlanceLikely(r *weather.LikelyRange) *AreaGlanceLikely {
	if r == nil {
		return nil
	}
	likely := AreaGlanceLikely(*r)
	return &likely
}

func newAreaGlanceFreezing(r *weather.FreezingRange) *AreaGlanceFreezing {
	if r == nil {
		return nil
	}
	return &AreaGlanceFreezing{LowFt: r.LowFt, HighFt: r.HighFt, Models: r.Models}
}

func newAreaGlanceSnowRange(r *weather.SnowRange) *AreaGlanceSnowRange {
	if r == nil {
		return nil
	}
	return &AreaGlanceSnowRange{Low: r.Low, High: r.High, Models: r.Models, AreaGlanceLikelySnow: newAreaGlanceLikelySnow(r)}
}

func newAreaGlanceLikelySnow(r *weather.SnowRange) AreaGlanceLikelySnow {
	return AreaGlanceLikelySnow{Average: r.Average, LikelyLow: r.LikelyLow, LikelyHigh: r.LikelyHigh, ModelsSplit: r.Split}
}

// newAreaGlanceGoodSnow gives the weather's good-snow rule the avalanche danger; nil when it isn't met or
// there is no weather.
func newAreaGlanceGoodSnow(t *weather.Today, g avalanche.DangerGlance) *AreaGlanceGoodSnow {
	if t == nil {
		return nil
	}
	todayDanger, tomorrowDanger := g.KnownDanger(t.Date, t.TimeZone)
	reason := t.GoodSnowReason(weather.AvalancheDanger{Today: int(todayDanger), Tomorrow: int(tomorrowDanger), Warning: g.Warning})
	if reason == "" {
		return nil
	}
	return &AreaGlanceGoodSnow{Reason: reason, AverageInches: t.GoodSnow.AverageInches, LastDay: t.GoodSnow.LastDay.String()}
}

func newAreaGlanceThawNote(t *weather.Today) *AreaGlanceThawNote {
	if t == nil || t.Thaw == nil {
		return nil
	}
	return &AreaGlanceThawNote{Date: t.Thaw.Date(), Precipitation: t.Thaw.Precipitation, Text: t.Thaw.Text()}
}

// dangerLevelOrNil is the level as a number, 1 to 5, or nil when it isn't rated.
func dangerLevelOrNil(l avalanche.DangerLevel) *int {
	if !l.Rated() {
		return nil
	}
	n := int(l)
	return &n
}

func newAreaGlanceBands(b *avalanche.BandDangers) *AreaGlanceBands {
	if b == nil {
		return nil
	}
	return &AreaGlanceBands{Above: dangerLevelOrNil(b.Upper), Near: dangerLevelOrNil(b.Middle), Below: dangerLevelOrNil(b.Lower)}
}

func newAreaGlanceAvalanche(g avalanche.DangerGlance) AreaGlanceAvalanche {
	a := AreaGlanceAvalanche{
		Status:          string(g.Status),
		Day:             g.ValidDay,
		Date:            g.Date,
		DayName:         g.DayName,
		Center:          g.CenterName,
		CenterShortName: g.CenterShortName,
		ForecastURL:     g.ForecastURL,
		Warning:         g.Warning,
		Bulletin:        string(g.Bulletin),
		Today:           newAreaGlanceBands(g.Today),
		Tomorrow:        newAreaGlanceBands(g.Tomorrow),
		Problems:        g.Problems,
	}
	if a.Problems == nil {
		a.Problems = []string{}
	}
	if e := g.EndedToday; e != nil {
		a.EndedToday = &AreaGlanceEndedToday{EndedAt: e.EndedAt.In(e.Until.Location()).Format(time.RFC3339), Until: e.Until.Format(time.RFC3339)}
	}
	if g.Level.Rated() {
		a.Level = dangerLevelOrNil(g.Level)
		a.Rating = dangerRatingNames[g.Level]
	}
	if !g.ExpiresAt.IsZero() {
		expires := g.ExpiresAt.UTC()
		a.ExpiresAt = &expires
	}
	return a
}
