package main

import (
	"net/http"
	"strconv"

	"medi/internal/officialplaces"

	"github.com/gin-gonic/gin"
)

// NearbyPlacesResponse is the body of GET /places/nearby.
type NearbyPlacesResponse struct {
	// Places are the official places within 1 mile, nearest first, at most 5. Empty when none.
	Places []NearbyPlace `json:"places"`
}

// NearbyPlace is one official place near a point.
type NearbyPlace struct {
	ID   string `json:"id" example:"red-mountain-pass-co"`
	Name string `json:"name" example:"Red Mountain Pass"`
	// Kind is one of: peak, pass, ski area, town, trailhead, lake, other.
	Kind          string  `json:"kind" example:"pass"`
	Latitude      float64 `json:"latitude" example:"37.898"`
	Longitude     float64 `json:"longitude" example:"-107.713"`
	ElevationFeet float64 `json:"elevationFeet" example:"11017"`
	DistanceMiles float64 `json:"distanceMiles" example:"0.31"`
}

// handleGetNearbyPlaces godoc
// @Summary      Official places near a point
// @Description  The official places within 1 mile of the point, nearest first, at most 5, each with its distance in miles, to offer before saving an area. Never a place a user made. The list is built into the API: no outside call. GET /places/official answers the same places with more about each and a radius of your choice.
// @Tags         places
// @Produce      json
// @Param        Authorization  header    string  true  "Bearer <Firebase ID token>"
// @Param        latitude       query     number  true  "Latitude in decimal degrees" minimum(-90) maximum(90) example(37.8986)
// @Param        longitude      query     number  true  "Longitude in decimal degrees" minimum(-180) maximum(180) example(-107.7123)
// @Success      200            {object}  NearbyPlacesResponse
// @Failure      400            {object}  ErrorResponse  "a missing or out-of-range point (code invalid_point)"
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Router       /places/nearby [get]
func (app *App) handleGetNearbyPlaces(c *gin.Context) {
	lat, latErr := strconv.ParseFloat(c.Query("latitude"), 64)
	lon, lonErr := strconv.ParseFloat(c.Query("longitude"), 64)
	if latErr != nil || lonErr != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: officialplaces.ErrInvalidPoint.Error(), Code: errorCodeInvalidPoint})
		return
	}
	near, err := app.officialPlaces.Nearby(lat, lon)
	if err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error(), Code: errorCodeInvalidPoint})
		return
	}
	resp := NearbyPlacesResponse{Places: make([]NearbyPlace, 0, len(near))}
	for _, p := range near {
		resp.Places = append(resp.Places, NearbyPlace{
			ID: p.ID, Name: p.Name, Kind: p.Kind, Latitude: p.Latitude, Longitude: p.Longitude,
			ElevationFeet: p.ElevationFeet, DistanceMiles: p.DistanceMiles,
		})
	}
	c.JSON(http.StatusOK, resp)
}
