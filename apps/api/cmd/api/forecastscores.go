package main

import (
	"errors"
	"net/http"

	"medi/internal/forecastscore"
	"medi/internal/forecastscore/sources"
	"medi/internal/providers/openmeteo"
	"medi/internal/snowpack"

	"github.com/gin-gonic/gin"
)

// newForecastScoreSources builds the station finder and the measured water reader for the forecast scores.
// Both get the same British Columbia source, so a Canadian area with no SNOTEL station in range is scored
// against the nearest British Columbia station (MEDI-373).
func newForecastScoreSources(depths sources.SnowDepthFinder, bc sources.BCNetwork, snotelData sources.DailyDataProvider) (sources.Stations, sources.MeasuredWater) {
	return sources.Stations{Depths: depths, BC: bc}, sources.MeasuredWater{Provider: snotelData, BC: bc}
}

// ForecastScoresService scores each model's past water forecasts for a point against the nearest SNOTEL
// station (MEDI-345, ADR-0160). *forecastscore.Service implements it.
type ForecastScoresService interface {
	Scores(latitude, longitude float64) (forecastscore.Result, error)
}

// ForecastScoresResponse is the body of GET /areas/{id}/forecast-scores.
type ForecastScoresResponse struct {
	AreaID string `json:"areaId" example:"q3Xk9TzP2mLwR8sVb1Yc"`
	// Status is ok, or no_station when no SNOTEL station is within 25 miles: then there is no station, no
	// period and no scores.
	Status  string                 `json:"status" example:"ok" enums:"ok,no_station"`
	Station *ForecastScoresStation `json:"station"`
	// From and To are the scored period's first and last day on the station's calendar, YYYY-MM-DD: the
	// 60 days that end yesterday.
	From string `json:"from,omitempty" example:"2026-10-31"`
	To   string `json:"to,omitempty" example:"2026-12-29"`
	// MinDays and MinMeasuredInches are what a score needs before it has a ratio and correlation.
	MinDays           int                    `json:"minDays" example:"20"`
	MinMeasuredInches float64                `json:"minMeasuredInches" example:"1"`
	Scores            []ForecastScore        `json:"scores"`
	Sources           []ForecastScoresSource `json:"sources"`
}

// ForecastScoresStation is the station the scores compare against: SNOTEL, or a British Columbia station
// where no SNOTEL station is in range (MEDI-373).
type ForecastScoresStation struct {
	ID   string `json:"id" example:"713"`
	Name string `json:"name" example:"Red Mountain Pass"`
	// Network is the station's network: SNOTEL or BC snow station.
	Network string `json:"network" example:"SNOTEL" enums:"SNOTEL,BC snow station"`
	// Elevation is in feet.
	Elevation float64 `json:"elevation" example:"11060"`
	// Distance is from the area's point, in miles, in a straight line.
	Distance float64 `json:"distance" example:"0.5"`
	URL      string  `json:"url" example:"https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713"`
}

// ForecastScore is one model's score for forecasts made daysAhead days before each day.
type ForecastScore struct {
	Model     string `json:"model" example:"gfs_seamless"`
	DaysAhead int    `json:"daysAhead" example:"1"`
	// Days is how many days had both a measured reading and a forecast value.
	Days int `json:"days" example:"54"`
	// MeasuredInches and ForecastInches are the water summed over those days.
	MeasuredInches float64 `json:"measuredInches" example:"6.2"`
	ForecastInches float64 `json:"forecastInches" example:"7.1"`
	// Ratio is forecast water divided by measured water: above 1 forecast too much. Null with fewer than
	// minDays days or less than minMeasuredInches measured.
	Ratio *float64 `json:"ratio" example:"1.15"`
	// Correlation is the daily Pearson correlation, -1 to 1. Null when the ratio is, or when the daily
	// water did not vary.
	Correlation *float64 `json:"correlation" example:"0.81"`
}

// ForecastScoresSource credits one source. Attribution is the licence's statement, which must be shown
// with the data; it is empty when the source asks for none.
type ForecastScoresSource struct {
	Name        string `json:"name" example:"USDA NRCS SNOTEL"`
	URL         string `json:"url" example:"https://wcc.sc.egov.usda.gov/"`
	Attribution string `json:"attribution,omitempty" example:"Contains information licensed under the Open Government Licence - British Columbia."`
}

// forecastScoresSources credits the station's network, then Open-Meteo. No station means SNOTEL's, as
// before British Columbia's stations were added.
func forecastScoresSources(network string) []ForecastScoresSource {
	measured := ForecastScoresSource{Name: snowpack.SourceName, URL: snowpack.SourceURL}
	if network == snowpack.NetworkBC {
		measured = ForecastScoresSource{Name: snowpack.BCSourceName, URL: snowpack.BCSourceURL, Attribution: snowpack.BCAttribution}
	}
	return []ForecastScoresSource{measured, {Name: openMeteoSource.Name, URL: openMeteoSource.URL}}
}

// handleGetForecastScores godoc
// @Summary Score each weather model's water forecast against the nearest SNOTEL or British Columbia station
// @Description For one of the caller's saved areas: for each model and each days-ahead value (1 to 3), over the 60 days that end yesterday at the nearest SNOTEL station within 25 miles (or, with none, the nearest British Columbia snow station within 25 miles, its days in UTC and its water the larger of the day's precipitation and snow water gains; its source carries the Open Government Licence - British Columbia attribution), the forecast water divided by the measured water, the daily correlation and the days counted. A day with no reading or no forecast is left out, never counted as 0. A score with fewer than 20 days or less than 1 in of measured water has a null ratio and correlation. The past forecasts are Open-Meteo's previous runs at the station's point and elevation. No station in range is a 200 with status no_station. Scores are cached per station for 6 hours.
// @Tags areas
// @Produce json
// @Param Authorization header string true "Bearer <Firebase ID token>"
// @Param id path string true "Area ID"
// @Success 200 {object} ForecastScoresResponse
// @Failure 401 {object} ErrorResponse "no valid token"
// @Failure 404 {object} ErrorResponse "no such area for this user (code not_found)"
// @Failure 502 {object} ErrorResponse "SNOTEL, British Columbia's source or Open-Meteo failed (code source_failed)"
// @Failure 503 {object} ErrorResponse "Open-Meteo's daily calls are used up (code daily_limit)"
// @Router /areas/{id}/forecast-scores [get]
func (app *App) handleGetForecastScores(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	area, err := app.areasService.Get(c.Request.Context(), user.UID, c.Param("id"))
	if err != nil {
		app.writeAreasError(c, err)
		return
	}
	if app.forecastScoresService == nil {
		c.JSON(http.StatusBadGateway, ErrorResponse{Error: "forecast scores are not available", Code: "source_failed"})
		return
	}
	got, err := app.forecastScoresService.Scores(area.Latitude, area.Longitude)
	switch {
	case errors.Is(err, openmeteo.ErrDailyLimit):
		writeDailyLimit(c, err)
		return
	case err != nil:
		app.logger.Error("failed to score the forecasts for a saved area", "error", err)
		c.JSON(http.StatusBadGateway, ErrorResponse{Error: "the forecast scores source failed", Code: "source_failed"})
		return
	}
	c.JSON(http.StatusOK, newForecastScoresResponse(area.ID, got))
}

func newForecastScoresResponse(areaID string, r forecastscore.Result) ForecastScoresResponse {
	resp := ForecastScoresResponse{
		AreaID: areaID, Status: r.Status, From: r.From, To: r.To,
		MinDays: forecastscore.MinDays, MinMeasuredInches: forecastscore.MinMeasuredInches,
		Scores: make([]ForecastScore, 0, len(r.Scores)), Sources: forecastScoresSources(""),
	}
	if r.Station != nil {
		st := r.Station
		network := st.Network
		if network == "" {
			network = snowpack.NetworkSNOTEL
		}
		resp.Station = &ForecastScoresStation{ID: st.ID, Name: st.Name, Network: network, Elevation: st.ElevationFt, Distance: st.DistanceMiles, URL: st.URL}
		resp.Sources = forecastScoresSources(network)
	}
	for _, s := range r.Scores {
		resp.Scores = append(resp.Scores, ForecastScore{
			Model: s.Model, DaysAhead: s.DaysAhead, Days: s.Days,
			MeasuredInches: round2(s.MeasuredInches), ForecastInches: round2(s.ForecastInches),
			Ratio: round2Ptr(s.Ratio), Correlation: round2Ptr(s.Correlation),
		})
	}
	return resp
}

// round2Ptr rounds a value to 2 decimals; nil stays nil.
func round2Ptr(v *float64) *float64 {
	if v == nil {
		return nil
	}
	r := round2(*v)
	return &r
}
