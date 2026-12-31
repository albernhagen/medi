package main

import (
	"errors"
	"net/http"
	"time"

	"medi/internal/weather"

	"github.com/gin-gonic/gin"
)

// WeatherAlert is one weather alert, from Environment Canada or the National Weather Service (NWS). Name and
// text are the source's own words, as plain text.
type WeatherAlert struct {
	// ID is the source's own id for this message. An update is a new message with a new id.
	ID string `json:"id" example:"urn:oid:2.49.0.1.840.0.0a1b.001.1"`
	// Replaces are the ids of the earlier messages this one updates; empty for a new alert, and always for
	// Environment Canada, which gives none.
	Replaces []string `json:"replaces"`
	Type     string   `json:"type" example:"warning"`
	Name     string   `json:"name" example:"Winter Storm Warning"`
	Text     string   `json:"text"`
	// Status is issued, or continued for an update.
	Status string `json:"status" example:"issued"`
	// Severity is extreme, severe, moderate or minor; null when the source gives none, as Environment Canada
	// does.
	Severity *string `json:"severity" example:"severe"`
	// Areas are the alert's areas that hold the point; from NWS, every area the message covers.
	Areas       []string   `json:"areas"`
	PublishedAt *time.Time `json:"publishedAt"`
	// StartsAt is when the event starts, which may be later than now; null when unknown.
	StartsAt *time.Time `json:"startsAt"`
	// ExpiresAt is when this message stops being valid, often before the event ends.
	ExpiresAt *time.Time `json:"expiresAt"`
	// EventEndsAt is when the event is expected to end; null when the source gives no end.
	EventEndsAt *time.Time `json:"eventEndsAt"`
	Issuer      string     `json:"issuer" example:"NWS Grand Junction CO"`
	// URL is the source's page for the point, which lists the alerts in force there.
	URL string `json:"url" example:"https://forecast.weather.gov/MapClick.php?lat=37.8986&lon=-107.7123"`
	// Avalanche is true for an avalanche warning or watch, which GET /avalanche/forecast has too: show it once.
	Avalanche bool `json:"avalanche" example:"false"`
}

// WeatherAlertsResponse is the National Weather Service's warnings and watches in force at a US point.
type WeatherAlertsResponse struct {
	// Alerts is empty only when NWS answered and has none: a failed lookup is a 502.
	Alerts []WeatherAlert `json:"alerts"`
}

// handleGetWeatherAlerts godoc
// @Summary Get the National Weather Service warnings and watches for a US point
// @Description For a point in the US: the National Weather Service (NWS) warnings and watches in force there, warnings first, then the most severe. Each has the same shape as an Environment Canada alert in GET /weather/town-forecast. Advisories, statements, tests, and cancelled, ended or replaced messages are left out. An empty list means NWS answered and has none. 404 with code not_covered outside the US; 502 with code source_failed when the warnings could not be read, so whether there are any is unknown.
// @Tags weather
// @Produce json
// @Param latitude query number true "Latitude in decimal degrees" minimum(-90) maximum(90) example(37.8986)
// @Param longitude query number true "Longitude in decimal degrees" minimum(-180) maximum(180) example(-107.7123)
// @Success 200 {object} WeatherAlertsResponse
// @Failure 400 {object} ErrorResponse
// @Failure 404 {object} ErrorResponse
// @Failure 502 {object} ErrorResponse
// @Router /weather/alerts [get]
func (app *App) handleGetWeatherAlerts(c *gin.Context) {
	var input GetForecastDiscussionInput
	if err := c.ShouldBindQuery(&input); err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		return
	}
	alerts, err := app.usAlertService.GetAlerts(*input.Latitude, *input.Longitude)
	switch {
	case err == nil:
		c.JSON(http.StatusOK, WeatherAlertsResponse{Alerts: newWeatherAlerts(alerts)})
	case errors.Is(err, weather.ErrInvalidLatitude), errors.Is(err, weather.ErrInvalidLongitude):
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
	case errors.Is(err, weather.ErrNotCovered):
		c.JSON(http.StatusNotFound, ErrorResponse{Error: err.Error(), Code: errorCodeNotCovered})
	default:
		app.logger.Error("failed to get weather alerts", "latitude", *input.Latitude, "longitude", *input.Longitude, "error", err)
		c.JSON(http.StatusBadGateway, ErrorResponse{Error: "the National Weather Service warnings could not be read: whether there are any is unknown", Code: "source_failed"})
	}
}

// newWeatherAlerts maps the alerts of either source; the lists in it are never null.
func newWeatherAlerts(alerts []weather.WeatherAlert) []WeatherAlert {
	items := make([]WeatherAlert, len(alerts))
	for i, a := range alerts {
		items[i] = WeatherAlert{
			ID: a.ID, Replaces: append([]string{}, a.Replaces...),
			Type: a.Type, Name: a.Name, Text: a.Text, Status: a.Status, Areas: append([]string{}, a.Areas...),
			PublishedAt: a.PublishedAt, StartsAt: a.StartsAt, ExpiresAt: a.ExpiresAt, EventEndsAt: a.EventEndsAt,
			Issuer: a.Issuer, URL: a.URL, Avalanche: a.Avalanche,
		}
		if a.Severity != "" {
			severity := a.Severity
			items[i].Severity = &severity
		}
	}
	return items
}
