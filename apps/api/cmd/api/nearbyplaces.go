package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"medi/internal/placeregistry"

	"github.com/gin-gonic/gin"
)

// errorCodeRegistryDown is the code of the 503 when the shared places can't be read.
const errorCodeRegistryDown = "places_unavailable"

// NearbyPlacesService finds the shared places near a point (MEDI-347, ADR-0135);
// *placeregistry.Service satisfies it.
type NearbyPlacesService interface {
	NearbyPlaces(ctx context.Context, latitude, longitude float64) ([]placeregistry.Nearby, error)
}

// NearbyPlacesResponse is the body of GET /places/nearby.
type NearbyPlacesResponse struct {
	// Places are the shared places within 1 mile, nearest first, at most 5. Empty when none.
	Places []NearbyPlace `json:"places"`
}

// NearbyPlace is one shared place. It says nothing about who saved it.
type NearbyPlace struct {
	ID   string `json:"id" example:"Hq2LmX8sVb1YcT9zP3kR"`
	Name string `json:"name" example:"Red Mountain Pass"`
	// Kind is one of: peak, pass, ski area, town, trailhead, lake, other.
	Kind          string  `json:"kind" example:"pass"`
	Latitude      float64 `json:"latitude" example:"37.8986"`
	Longitude     float64 `json:"longitude" example:"-107.7123"`
	ElevationFeet float64 `json:"elevationFeet" example:"11018"`
	DistanceMiles float64 `json:"distanceMiles" example:"0.31"`
}

// handleGetNearbyPlaces godoc
// @Summary      Shared places near a point
// @Description  The shared places within 1 mile of the point, nearest first, at most 5, each with its distance in miles. Read from Medi's own store only: no outside call. Place names are written by users and seen by every signed-in user. Nothing in the answer says who saved a place.
// @Tags         places
// @Produce      json
// @Param        Authorization  header    string  true  "Bearer <Firebase ID token>"
// @Param        latitude       query     number  true  "Latitude in decimal degrees" minimum(-90) maximum(90) example(37.8986)
// @Param        longitude      query     number  true  "Longitude in decimal degrees" minimum(-180) maximum(180) example(-107.7123)
// @Success      200            {object}  NearbyPlacesResponse
// @Failure      400            {object}  ErrorResponse  "a missing or out-of-range point (code invalid_point)"
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      503            {object}  ErrorResponse  "the shared places can't be read (code places_unavailable)"
// @Router       /places/nearby [get]
func (app *App) handleGetNearbyPlaces(c *gin.Context) {
	lat, latErr := strconv.ParseFloat(c.Query("latitude"), 64)
	lon, lonErr := strconv.ParseFloat(c.Query("longitude"), 64)
	if latErr != nil || lonErr != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: placeregistry.ErrInvalidPoint.Error(), Code: errorCodeInvalidPoint})
		return
	}
	near, err := app.nearbyPlacesService.NearbyPlaces(c.Request.Context(), lat, lon)
	if errors.Is(err, placeregistry.ErrInvalidPoint) {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: placeregistry.ErrInvalidPoint.Error(), Code: errorCodeInvalidPoint})
		return
	}
	if err != nil {
		app.logger.Error("could not read the shared places", "error", err)
		c.JSON(http.StatusServiceUnavailable, ErrorResponse{Error: "shared places can't be reached right now", Code: errorCodeRegistryDown})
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
