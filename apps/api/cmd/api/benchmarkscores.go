package main

import (
	"net/http"

	"medi/internal/forecastscore"
	"medi/internal/forecastscore/sources"

	"github.com/gin-gonic/gin"
)

// Benchmark site statuses (MEDI-369).
const (
	// benchmarkScored: at least one model has a counted day.
	benchmarkScored = "ok"
	// benchmarkNoScoredDays: a station is in range, but no day yet has both a measurement and a forecast.
	benchmarkNoScoredDays = "no_scored_days"
	// benchmarkNoStation: no station within 25 miles of the site.
	benchmarkNoStation = forecastscore.StatusNoStation
	// benchmarkUnavailable: a source failed for this site, or Open-Meteo's daily calls are used up.
	benchmarkUnavailable = "unavailable"
)

// newBenchmarkMeasuredWater is the benchmark scores' measured water: the nightly job's larger-of-two rule
// for SNOTEL and British Columbia stations alike.
func newBenchmarkMeasuredWater(snotelData sources.DailyDataProvider, bc sources.BCNetwork) sources.GainsWater {
	return sources.GainsWater{Provider: snotelData, BC: bc}
}

// BenchmarkScoresResponse is the body of GET /forecast-scores/benchmark.
type BenchmarkScoresResponse struct {
	// MinDays and MinMeasuredInches are what a score needs before it has a ratio and correlation.
	MinDays           int                   `json:"minDays" example:"20"`
	MinMeasuredInches float64               `json:"minMeasuredInches" example:"1"`
	Sites             []BenchmarkSiteScores `json:"sites"`
}

// BenchmarkSiteScores is one benchmark site's scores.
type BenchmarkSiteScores struct {
	ID        string  `json:"id" example:"rogers-pass"`
	Name      string  `json:"name" example:"Rogers Pass"`
	Latitude  float64 `json:"latitude" example:"51.3009"`
	Longitude float64 `json:"longitude" example:"-117.5195"`
	// Status is ok when at least one model has a counted day; no_scored_days when a station is in range but
	// no day has both a measurement and a forecast yet; no_station when no station is within 25 miles;
	// unavailable when a source failed for this site. Only ok has scores worth showing.
	Status  string                 `json:"status" example:"ok" enums:"ok,no_scored_days,no_station,unavailable"`
	Station *ForecastScoresStation `json:"station"`
	// From and To are the scored period on the station's calendar, YYYY-MM-DD: the 60 days that end
	// yesterday. Empty with no station.
	From    string                 `json:"from,omitempty" example:"2026-10-31"`
	To      string                 `json:"to,omitempty" example:"2026-12-29"`
	Scores  []ForecastScore        `json:"scores"`
	Sources []ForecastScoresSource `json:"sources"`
}

// handleGetBenchmarkScores godoc
// @Summary Score each weather model's water forecast at the benchmark sites
// @Description For each fixed benchmark site (now Rogers Pass), in order: each model's water forecasts made 1 to 3 days ahead against the nearest SNOTEL station within 25 miles or, with none, the nearest British Columbia snow station within 25 miles, over the 60 days that end yesterday on the station's calendar. A day's measured water is the larger of the gauge gain (precipitation) and the snow pillow gain (snow water), each the day's end-of-day reading minus the day before's, floored at 0; one gain alone where there is only one. A day with no measurement or no forecast is left out, never counted as 0. A score with fewer than 20 days or less than 1 in of measured water has a null ratio and correlation. A site whose source fails is status unavailable; the other sites are still answered. Scores are cached per station for 6 hours.
// @Tags scores
// @Produce json
// @Param Authorization header string true "Bearer <Firebase ID token>"
// @Success 200 {object} BenchmarkScoresResponse
// @Failure 401 {object} ErrorResponse "no valid token"
// @Failure 502 {object} ErrorResponse "the scores are not set up (code source_failed)"
// @Router /forecast-scores/benchmark [get]
func (app *App) handleGetBenchmarkScores(c *gin.Context) {
	if app.benchmarkScores == nil {
		c.JSON(http.StatusBadGateway, ErrorResponse{Error: "benchmark scores are not available", Code: "source_failed"})
		return
	}
	results := forecastscore.Benchmark(app.benchmarkScores, forecastscore.BenchmarkSites)
	resp := BenchmarkScoresResponse{
		MinDays: forecastscore.MinDays, MinMeasuredInches: forecastscore.MinMeasuredInches,
		Sites: make([]BenchmarkSiteScores, 0, len(results)),
	}
	for _, r := range results {
		if r.Err != nil {
			app.logger.Error("failed to score the forecasts at a benchmark site", "site", r.Site.ID, "error", r.Err)
		}
		resp.Sites = append(resp.Sites, newBenchmarkSiteScores(r))
	}
	c.JSON(http.StatusOK, resp)
}

func newBenchmarkSiteScores(r forecastscore.BenchmarkResult) BenchmarkSiteScores {
	site := BenchmarkSiteScores{
		ID: r.Site.ID, Name: r.Site.Name, Latitude: r.Site.Latitude, Longitude: r.Site.Longitude,
		Status: benchmarkUnavailable, Scores: []ForecastScore{}, Sources: forecastScoresSources(""),
	}
	if r.Err != nil {
		return site
	}
	// The saved area answer's shape, without its area ID.
	area := newForecastScoresResponse("", r.Result)
	site.Station, site.From, site.To, site.Sources = area.Station, area.From, area.To, area.Sources
	switch {
	case r.Result.Status == forecastscore.StatusNoStation:
		site.Status = benchmarkNoStation
	case r.Result.Scored():
		site.Status, site.Scores = benchmarkScored, area.Scores
	default:
		site.Status = benchmarkNoScoredDays
	}
	return site
}
