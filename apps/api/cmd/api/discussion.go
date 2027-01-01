package main

import (
	"errors"
	"net/http"
	"time"

	"medi/internal/weather"

	"github.com/gin-gonic/gin"
)

// GetForecastDiscussionInput defines the query parameters for the forecast discussion endpoint.
// The fields are pointers so that `required` rejects a missing value but accepts 0.
type GetForecastDiscussionInput struct {
	Latitude  *float64 `form:"latitude" binding:"required"`  // Latitude in decimal degrees
	Longitude *float64 `form:"longitude" binding:"required"` // Longitude in decimal degrees
}

// ForecastDiscussionResponse is the National Weather Service forecast discussion for a point.
type ForecastDiscussionResponse struct {
	// OfficeID is the NWS forecast office that wrote the discussion.
	OfficeID string `json:"officeId" example:"GJT"`
	// OfficeName is the office's place name. Empty when the text's heading doesn't give one.
	OfficeName string `json:"officeName" example:"Grand Junction"`
	// ProductName is NWS's name for the product.
	ProductName string `json:"productName" example:"Area Forecast Discussion"`
	// IssuedAt is when the office issued the text.
	IssuedAt time.Time `json:"issuedAt"`
	// Text is the whole product exactly as NWS sent it, with its line breaks and spacing.
	Text string `json:"text"`
	// URL links to the original on forecast.weather.gov.
	URL string `json:"url" example:"https://forecast.weather.gov/product.php?site=GJT&issuedby=GJT&product=AFD"`
}

// handleGetForecastDiscussion godoc
// @Summary Get the NWS forecast discussion for a point
// @Description Returns the latest National Weather Service Area Forecast Discussion for the office that covers a US point: office id and place name, product name, issue time, the whole text unchanged, and a link to the original. 404 with code not_covered means NWS does not cover the point (Canada, other countries); 502 with code source_failed means NWS failed.
// @Tags weather
// @Produce json
// @Param latitude query number true "Latitude in decimal degrees" minimum(-90) maximum(90) example(39.11539)
// @Param longitude query number true "Longitude in decimal degrees" minimum(-180) maximum(180) example(-107.65840)
// @Success 200 {object} ForecastDiscussionResponse
// @Failure 400 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Failure 502 {object} map[string]string
// @Router /weather/discussion [get]
func (app *App) handleGetForecastDiscussion(c *gin.Context) {
	var input GetForecastDiscussionInput
	if err := c.ShouldBindQuery(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	d, err := app.weatherService.GetForecastDiscussion(*input.Latitude, *input.Longitude)
	if err != nil {
		switch {
		case errors.Is(err, weather.ErrInvalidLatitude), errors.Is(err, weather.ErrInvalidLongitude):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		case errors.Is(err, weather.ErrNotCovered):
			// Same code as GET /location/forecast-point uses for a point out of coverage.
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error(), "code": "not_covered"})
		default:
			app.logger.Error("failed to get forecast discussion",
				"latitude", *input.Latitude,
				"longitude", *input.Longitude,
				"error", err,
			)
			c.JSON(http.StatusBadGateway, gin.H{"error": "the forecast discussion source failed", "code": "source_failed"})
		}
		return
	}

	c.JSON(http.StatusOK, newForecastDiscussionResponse(d))
}

func newForecastDiscussionResponse(d *weather.ForecastDiscussion) ForecastDiscussionResponse {
	return ForecastDiscussionResponse{OfficeID: d.OfficeID, OfficeName: d.OfficeName, ProductName: d.ProductName, IssuedAt: d.IssuedAt, Text: d.Text, URL: d.URL}
}
