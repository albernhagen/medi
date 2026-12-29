package main

import (
	"errors"
	"net/http"
	"sync"
	"time"

	"medi/internal/areas"
	"medi/internal/avalanche"
	"medi/internal/location"
	"medi/internal/providers/openmeteo"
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

// AreaGlanceResponse is the body of GET /areas/{id}/glance: today's snow and wind and the avalanche
// danger for one saved area. Each part has its own status, so one failing never hides the other.
type AreaGlanceResponse struct {
	AreaID    string              `json:"areaId" example:"q3Xk9TzP2mLwR8sVb1Yc"`
	Weather   AreaGlanceWeather   `json:"weather"`
	Avalanche AreaGlanceAvalanche `json:"avalanche"`
	Source    WeatherSource       `json:"source"`
}

// AreaGlanceWeather is today's snowfall and strongest gust, in the area's time zone.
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
}

// AreaGlanceSnow is the low, middle (median) and high of the models' snowfall, in inches.
type AreaGlanceSnow struct {
	Low    float64 `json:"low" example:"1.2"`
	Middle float64 `json:"middle" example:"2.4"`
	High   float64 `json:"high" example:"3.1"`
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
	// Day is today, tomorrow or later for the rated day. Avalanche Canada's evening forecast starts tomorrow.
	Day string `json:"day,omitempty" example:"today"`
	// Date is the rated day, YYYY-MM-DD, when the source gives one.
	Date string `json:"date,omitempty" example:"2026-12-26"`
	// DayName is the center's name for the day, such as Saturday, when it gives one.
	DayName string `json:"dayName,omitempty" example:"Saturday"`
	// Center is the avalanche center's name, when a forecast came back.
	Center string `json:"center,omitempty" example:"Colorado Avalanche Information Center"`
	// ExpiresAt is when the center says the forecast stops being valid; left out when unknown.
	ExpiresAt *time.Time `json:"expiresAt,omitempty" example:"2026-12-27T00:00:00Z"`
	// Warning is true when the center has a special public avalanche warning in effect for the zone.
	Warning bool `json:"warning" example:"false"`
	// ForecastURL links to the center's forecast.
	ForecastURL string `json:"forecastUrl,omitempty"`
}

// handleGetAreaGlance godoc
// @Summary      Today's snow, wind and avalanche danger for a saved area
// @Description  For one of the signed-in user's areas: today's snowfall (low, middle and high of the models) and strongest gust in the area's time zone, and the highest avalanche danger of the first rated day. Each part has its own status. The weather comes from the cached full forecast when there is one, else from a small Open-Meteo request (2 weighted calls, cached for an hour). Another user's area answers 404, like a missing one.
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

	resp := AreaGlanceResponse{AreaID: area.ID, Source: openMeteoSource}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		resp.Weather = app.glanceWeather(area)
	}()
	go func() {
		defer wg.Done()
		f, err := app.avalancheService.GetForecast(area.Latitude, area.Longitude)
		if err != nil && !errors.Is(err, avalanche.ErrNoZone) && !errors.Is(err, avalanche.ErrNoForecast) {
			app.logger.Error("failed to get the avalanche forecast for a saved area", "error", err)
		}
		resp.Avalanche = newAreaGlanceAvalanche(avalanche.Glance(f, err))
	}()
	wg.Wait()
	c.JSON(http.StatusOK, resp)
}

// glanceWeather looks the area's point up (cached) and reads today's snow and wind.
func (app *App) glanceWeather(area areas.Area) AreaGlanceWeather {
	point, err := app.locationService.GetForecastPoint(area.Latitude, area.Longitude)
	switch {
	case errors.Is(err, location.ErrNotCovered):
		return AreaGlanceWeather{Status: glanceWeatherNotCovered}
	case errors.Is(err, openmeteo.ErrDailyLimit):
		// USGS failed and the fallback elevation call was refused at the limit.
		return newGlanceDailyLimit(err)
	case err != nil || point == nil:
		app.logger.Error("failed to look up the point of a saved area", "error", err)
		return AreaGlanceWeather{Status: glanceWeatherFailed}
	}
	today, err := app.todayService.GetToday(*point)
	if errors.Is(err, openmeteo.ErrDailyLimit) {
		return newGlanceDailyLimit(err)
	}
	if err != nil {
		app.logger.Error("failed to get today's snow and wind for a saved area", "error", err)
		return AreaGlanceWeather{Status: glanceWeatherFailed}
	}
	return newAreaGlanceWeather(today)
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
		Status:         glanceWeatherOK,
		Date:           t.Date,
		TimeZone:       t.TimeZone,
		FetchedAt:      fetchedAt(t.FetchedAt),
		NoSnow:         t.NoSnow(),
		ModelsDisagree: t.ModelsDisagree(),
		GustMph:        t.GustMph,
	}
	if t.Snow != nil {
		w.Snow = &AreaGlanceSnow{Low: t.Snow.Low, Middle: t.Snow.Middle, High: t.Snow.High}
	}
	return w
}

func newAreaGlanceAvalanche(g avalanche.DangerGlance) AreaGlanceAvalanche {
	a := AreaGlanceAvalanche{
		Status:      string(g.Status),
		Day:         g.ValidDay,
		Date:        g.Date,
		DayName:     g.DayName,
		Center:      g.CenterName,
		ForecastURL: g.ForecastURL,
		Warning:     g.Warning,
	}
	if g.Level.Rated() {
		level := int(g.Level)
		a.Level = &level
		a.Rating = dangerRatingNames[g.Level]
	}
	if !g.ExpiresAt.IsZero() {
		expires := g.ExpiresAt.UTC()
		a.ExpiresAt = &expires
	}
	return a
}
