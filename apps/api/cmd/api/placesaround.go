package main

import (
	"errors"
	"net/http"
	"strconv"

	"medi/internal/places"
	"medi/internal/providers/usgs"

	"github.com/gin-gonic/gin"
)

// PlacesAroundResponse is the body of GET /places/around.
type PlacesAroundResponse struct {
	// Places are at most 5, nearest first. Empty when none is within 10 miles.
	Places []PlaceAround `json:"places"`
}

// PlaceAround is one named peak, pass or ski area near the asked point.
type PlaceAround struct {
	Name string `json:"name" example:"Red Mountain No 3"`
	// Kind is one of: peak, pass, ski area.
	Kind      string  `json:"kind" example:"peak"`
	Latitude  float64 `json:"latitude" example:"37.9124"`
	Longitude float64 `json:"longitude" example:"-107.7187"`
	// ElevationFeet is null when USGS did not answer, never 0.
	ElevationFeet *float64 `json:"elevationFeet" example:"12890"`
	// DistanceMiles is from the asked point, in a straight line, to one decimal.
	DistanceMiles float64 `json:"distanceMiles" example:"1"`
	// BearingDegrees is the direction from the asked point to the place, clockwise from north.
	BearingDegrees int `json:"bearingDegrees" example:"339"`
}

// usgsElevations adapts the USGS client to places.ElevationProvider.
type usgsElevations struct{ client *usgs.Client }

func (e usgsElevations) ElevationFeet(latitude, longitude float64) (float64, error) {
	// USGS answers in feet: the client asks for units=Feet.
	point, err := e.client.GetElevationPoint(latitude, longitude)
	if err != nil {
		return 0, err
	}
	return point.Value, nil
}

// handleGetPlacesAround godoc
// @Summary Get the named peaks, passes and ski areas near a point
// @Description At most 5 named peaks, passes and ski areas in the US and Canada within 10 miles of the point in a straight line, nearest first, from Photon (OpenStreetMap data), each with its elevation from USGS, distance and direction. The place at the point itself is left out. An elevation USGS did not give is null, never 0. Each point's answer is cached for 24 hours, or 1 hour when an elevation is missing.
// @Tags places
// @Produce json
// @Param Authorization header string true "Bearer <Firebase ID token>"
// @Param latitude query number true "Latitude in decimal degrees" minimum(-90) maximum(90) example(37.8986)
// @Param longitude query number true "Longitude in decimal degrees" minimum(-180) maximum(180) example(-107.7123)
// @Success 200 {object} PlacesAroundResponse
// @Failure 400 {object} ErrorResponse "a missing or out-of-range point (code invalid_point)"
// @Failure 401 {object} ErrorResponse "no valid token"
// @Failure 503 {object} ErrorResponse "the place search source failed (code search_unavailable)"
// @Router /places/around [get]
func (app *App) handleGetPlacesAround(c *gin.Context) {
	lat, latErr := strconv.ParseFloat(c.Query("latitude"), 64)
	lon, lonErr := strconv.ParseFloat(c.Query("longitude"), 64)
	if latErr != nil || lonErr != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: places.ErrInvalidPoint.Error(), Code: errorCodeInvalidPoint})
		return
	}
	near, err := app.placesService.Nearby(lat, lon)
	if errors.Is(err, places.ErrInvalidPoint) {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: places.ErrInvalidPoint.Error(), Code: errorCodeInvalidPoint})
		return
	}
	if err != nil {
		app.logger.Warn("nearby place search failed", "error", err)
		c.JSON(http.StatusServiceUnavailable, ErrorResponse{Error: searchUnavailableMessage, Code: errorCodeSearchUnavailable})
		return
	}
	resp := PlacesAroundResponse{Places: make([]PlaceAround, 0, len(near))}
	for _, p := range near {
		resp.Places = append(resp.Places, PlaceAround(p))
	}
	c.JSON(http.StatusOK, resp)
}
