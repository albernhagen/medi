package main

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"medi/internal/avalanche"

	"github.com/gin-gonic/gin"
)

// GetAvalancheForecastInput defines the query parameters for the avalanche forecast endpoint.
// The fields are pointers so that `required` rejects a missing value but accepts 0.
type GetAvalancheForecastInput struct {
	Latitude  *float64 `form:"latitude" binding:"required"`  // Latitude in decimal degrees
	Longitude *float64 `form:"longitude" binding:"required"` // Longitude in decimal degrees
}

// AvalancheForecastResponse is the avalanche forecast for a point.
type AvalancheForecastResponse struct {
	Zone   AvalancheZoneResponse   `json:"zone"`
	Center AvalancheCenterResponse `json:"center"`
	Author string                  `json:"author"`
	// IssuedAt is when the center published the forecast.
	IssuedAt time.Time `json:"issuedAt"`
	// ExpiresAt is when the center says the forecast stops being valid. Zero when the center gave none.
	ExpiresAt time.Time `json:"expiresAt"`
	// Expired is true once ExpiresAt has passed, or when there is no expiry time. An expired forecast has an empty danger list.
	Expired bool `json:"expired"`
	// Kind is "forecast", or "summary" when the center published text without danger ratings.
	Kind string `json:"kind" example:"forecast"`
	// LinkOnly is true when the center publishes its forecast only on its own site, as Utah does. The danger, problems and text are then empty: send people to forecastUrl.
	LinkOnly bool `json:"linkOnly"`
	// OverallDanger is the zone's single rating on avalanche.org's map. Given only when linkOnly is true and the forecast has not expired, else null.
	OverallDanger *AvalancheDangerBandResponse `json:"overallDanger"`
	// Danger is the danger by elevation band, today and tomorrow. Empty when expired, for a summary, and when linkOnly is true.
	Danger   []AvalancheDangerDayResponse `json:"danger"`
	Problems []AvalancheProblemResponse   `json:"problems"`
	// BottomLine is the summary, as HTML with only basic formatting tags and http(s) links.
	BottomLine string `json:"bottomLine"`
	// Discussion is the full hazard discussion, as HTML with only basic formatting tags and http(s) links.
	Discussion string `json:"discussion"`
	// ForecastURL links to the original forecast on the center's site.
	ForecastURL string `json:"forecastUrl"`
}

// AvalancheZoneResponse identifies the forecast zone.
type AvalancheZoneResponse struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
	URL   string `json:"url"`
}

// AvalancheCenterResponse identifies the avalanche center that issued the forecast.
type AvalancheCenterResponse struct {
	ID    string `json:"id" example:"CAIC"`
	Name  string `json:"name"`
	URL   string `json:"url"`
	City  string `json:"city"`
	State string `json:"state"`
}

// AvalancheDangerDayResponse is the danger for one day by elevation band.
type AvalancheDangerDayResponse struct {
	// Day is "today" or "tomorrow".
	Day    string                      `json:"day" example:"today"`
	Lower  AvalancheDangerBandResponse `json:"lower"`
	Middle AvalancheDangerBandResponse `json:"middle"`
	Upper  AvalancheDangerBandResponse `json:"upper"`
}

// AvalancheDangerBandResponse is the danger in one elevation band.
type AvalancheDangerBandResponse struct {
	// Level is 1 (Low) to 5 (Extreme), or null when the center gave no rating.
	Level *int `json:"level" example:"3"`
	// Rating is "low", "moderate", "considerable", "high", "extreme" or "noRating".
	Rating string `json:"rating" example:"considerable"`
}

// AvalancheProblemResponse is one avalanche problem.
type AvalancheProblemResponse struct {
	Name string `json:"name" example:"Wind Slab"`
	// Rank is 1 for the primary problem.
	Rank int `json:"rank" example:"1"`
	// Likelihood is "unlikely", "possible", "likely", "veryLikely" or "almostCertain"; null when unknown.
	Likelihood *string `json:"likelihood" example:"likely"`
	// Size is the destructive size range; null when the center gave none.
	Size *AvalancheSizeResponse `json:"size"`
	// Locations are the aspects and elevation bands where the problem exists.
	Locations []AvalancheLocationResponse `json:"locations"`
	// Discussion is HTML with only basic formatting tags and http(s) links.
	Discussion string `json:"discussion"`
}

// AvalancheSizeResponse is a destructive size range.
type AvalancheSizeResponse struct {
	Min float64 `json:"min" example:"1"`
	Max float64 `json:"max" example:"2"`
}

// AvalancheLocationResponse is one aspect at one elevation band.
type AvalancheLocationResponse struct {
	Aspect    string `json:"aspect" example:"northeast"`
	Elevation string `json:"elevation" example:"upper"`
}

// handleGetAvalancheForecast godoc
// @Summary Get the avalanche forecast for a point
// @Description Returns the US avalanche forecast (from avalanche.org) for the zone that covers a point: danger by elevation band for today and tomorrow, problems, bottom line, discussion, issue and expiry times, and a link to the original. 404 with code no_zone, off_season or no_forecast means there is nothing to show here; 502 with code source_failed means avalanche.org failed.
// @Tags avalanche
// @Produce json
// @Param latitude query number true "Latitude in decimal degrees" minimum(-90) maximum(90) example(39.11539)
// @Param longitude query number true "Longitude in decimal degrees" minimum(-180) maximum(180) example(-107.65840)
// @Success 200 {object} AvalancheForecastResponse
// @Failure 400 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Failure 502 {object} map[string]string
// @Router /avalanche/forecast [get]
func (app *App) handleGetAvalancheForecast(c *gin.Context) {
	var input GetAvalancheForecastInput
	if err := c.ShouldBindQuery(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	forecast, err := app.avalancheService.GetForecast(*input.Latitude, *input.Longitude)
	if err != nil {
		switch {
		case errors.Is(err, avalanche.ErrInvalidLatitude), errors.Is(err, avalanche.ErrInvalidLongitude):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		case errors.Is(err, avalanche.ErrNoZone):
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error(), "code": "no_zone"})
		case errors.Is(err, avalanche.ErrOffSeason):
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error(), "code": "off_season"})
		case errors.Is(err, avalanche.ErrNoForecast):
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error(), "code": "no_forecast"})
		default:
			app.logger.Error("failed to get avalanche forecast",
				"latitude", *input.Latitude,
				"longitude", *input.Longitude,
				"error", err,
			)
			c.JSON(http.StatusBadGateway, gin.H{"error": "the avalanche forecast source failed", "code": "source_failed"})
		}
		return
	}

	c.JSON(http.StatusOK, toAvalancheForecastResponse(forecast))
}

func toAvalancheForecastResponse(f *avalanche.AvalancheForecast) AvalancheForecastResponse {
	resp := AvalancheForecastResponse{
		Zone: AvalancheZoneResponse{ID: f.Zone.Id, Name: f.Zone.Name, State: f.Zone.State, URL: f.Zone.URL},
		Center: AvalancheCenterResponse{
			ID: f.Center.Id, Name: f.Center.Name, URL: f.Center.URL, City: f.Center.City, State: f.Center.State,
		},
		Author:      f.Author,
		IssuedAt:    f.PublishedTime,
		ExpiresAt:   f.ExpiresTime,
		Expired:     f.Expired,
		Kind:        string(f.Kind),
		LinkOnly:    f.LinkOnly,
		Danger:      []AvalancheDangerDayResponse{},
		Problems:    make([]AvalancheProblemResponse, 0, len(f.Problems)),
		BottomLine:  f.BottomLine,
		Discussion:  f.HazardDiscussion,
		ForecastURL: f.ForecastURL,
	}
	if f.LinkOnly && !f.Expired {
		overall := toDangerBand(f.OverallDanger)
		resp.OverallDanger = &overall
	}
	if !f.Expired {
		for _, d := range f.DangerRatings {
			resp.Danger = append(resp.Danger, AvalancheDangerDayResponse{
				Day:    dayName(d.ValidDay),
				Lower:  toDangerBand(d.Lower),
				Middle: toDangerBand(d.Middle),
				Upper:  toDangerBand(d.Upper),
			})
		}
	}
	for _, p := range f.Problems {
		resp.Problems = append(resp.Problems, toProblemResponse(p))
	}
	return resp
}

// dayName turns avalanche.org's "current" into "today"; other values pass through.
func dayName(validDay string) string {
	if validDay == "current" {
		return "today"
	}
	return validDay
}

var dangerRatingNames = map[avalanche.DangerLevel]string{
	avalanche.DangerLow:          "low",
	avalanche.DangerModerate:     "moderate",
	avalanche.DangerConsiderable: "considerable",
	avalanche.DangerHigh:         "high",
	avalanche.DangerExtreme:      "extreme",
}

func toDangerBand(d avalanche.DangerLevel) AvalancheDangerBandResponse {
	if !d.Rated() {
		return AvalancheDangerBandResponse{Level: nil, Rating: "noRating"}
	}
	level := int(d)
	return AvalancheDangerBandResponse{Level: &level, Rating: dangerRatingNames[d]}
}

var likelihoodNames = map[avalanche.Likelihood]string{
	avalanche.LikelihoodUnlikely:      "unlikely",
	avalanche.LikelihoodPossible:      "possible",
	avalanche.LikelihoodLikely:        "likely",
	avalanche.LikelihoodVeryLikely:    "veryLikely",
	avalanche.LikelihoodAlmostCertain: "almostCertain",
}

func toProblemResponse(p avalanche.AvalancheProblem) AvalancheProblemResponse {
	resp := AvalancheProblemResponse{
		Name:       p.Name,
		Rank:       p.Rank,
		Locations:  make([]AvalancheLocationResponse, 0, len(p.Location)),
		Discussion: p.Discussion,
	}
	if name, ok := likelihoodNames[p.Likelihood]; ok {
		resp.Likelihood = &name
	}
	if p.Size.Min > 0 || p.Size.Max > 0 {
		resp.Size = &AvalancheSizeResponse{Min: p.Size.Min, Max: p.Size.Max}
	}
	for _, loc := range p.Location {
		resp.Locations = append(resp.Locations, splitLocation(loc))
	}
	return resp
}

// splitLocation splits an avalanche.org location such as "north upper" into its
// aspect and elevation band. A value that does not have both is kept whole as the aspect.
func splitLocation(loc string) AvalancheLocationResponse {
	fields := strings.Fields(loc)
	if len(fields) != 2 {
		return AvalancheLocationResponse{Aspect: strings.TrimSpace(loc)}
	}
	return AvalancheLocationResponse{Aspect: fields[0], Elevation: fields[1]}
}
