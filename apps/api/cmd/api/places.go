package main

import (
	"errors"
	"net/http"
	"strconv"

	"medi/internal/places"

	"github.com/gin-gonic/gin"
)

const (
	// errorCodeInvalidQuery is the code of the 400 for a query or limit out of bounds.
	errorCodeInvalidQuery = "invalid_query"
	// errorCodeSearchUnavailable is the code of the 503 when the search provider failed or timed out.
	errorCodeSearchUnavailable = "search_unavailable"
	// searchUnavailableMessage is the fixed text of that 503. The provider's error goes only to the log.
	searchUnavailableMessage = "place search is unavailable right now; try again shortly"
)

// PlacesService finds places by name (MEDI-283, ADR-0114) and round a point (MEDI-306, ADR-0206). places.Service implements it.
type PlacesService interface {
	// Search can return official places together with ErrUnavailable.
	Search(query string, limit int) ([]places.Place, error)
	SearchMap(query string) ([]places.Place, error)
	Nearby(latitude, longitude float64) ([]places.NearbyPlace, error)
}

// PlaceSearchResponse is the body of GET /places/search.
type PlaceSearchResponse struct {
	// Places are at most 8: the official ones, at most 5, then the map's, each best first. Empty when nothing in
	// the US or Canada matches.
	Places []PlaceResult `json:"places"`
	// MapUnavailable is true when the map couldn't be searched, so the places are the official ones only.
	MapUnavailable bool `json:"mapUnavailable" example:"false"`
}

// PlaceResult is one place. Elevation and avalanche data are not included: the forecast page looks them
// up when the place is opened.
type PlaceResult struct {
	Name string `json:"name" example:"Red Mountain Pass"`
	// Kind is one of: peak, pass, town, ski area, trailhead, lake, other.
	Kind string `json:"kind" example:"pass"`
	// Region is the county or district, state or province, and country; empty for typed coordinates. An official
	// place has its mountain region in place of the county.
	Region    string  `json:"region" example:"San Juan County, Colorado, United States"`
	Latitude  float64 `json:"latitude" example:"37.8986"`
	Longitude float64 `json:"longitude" example:"-107.7123"`
	// Official is true for a place on Medi's checked list of well-known places (GET /places/official).
	Official bool `json:"official" example:"false"`
	// PlaceID is the official place's ID, such as red-mountain-pass-co. Left out when official is false.
	PlaceID string `json:"placeId,omitempty" example:"red-mountain-pass-co"`
}

// handleSearchPlaces godoc
// @Summary Search places by name
// @Description Places in the US and Canada whose name matches q. Official places whose name or other names match come first, at most 5, then the map's, from Photon (OpenStreetMap data), without those that are one of the listed official places. On the map, peaks, passes, ski areas, towns, trailheads and lakes come before streets and shops. A q that reads as "latitude, longitude" answers that one point without a search. Each normalised query is cached for 24 hours. When Photon fails, the official places still come back with mapUnavailable true; with none of those it is 503.
// @Tags places
// @Produce json
// @Param q query string true "Place name, 2 to 80 characters, or a latitude and longitude pair" example(red mountain pass)
// @Param limit query int false "Most places to answer, 1 to 8 (larger asks are cut to 8)" default(8)
// @Success 200 {object} PlaceSearchResponse
// @Failure 400 {object} map[string]string
// @Failure 503 {object} map[string]string
// @Router /places/search [get]
func (app *App) handleSearchPlaces(c *gin.Context) {
	limit := places.MaxResults
	if raw, ok := c.GetQuery("limit"); ok {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "limit must be a whole number from 1 to 8", "code": errorCodeInvalidQuery})
			return
		}
		limit = min(n, places.MaxResults)
	}

	found, err := app.placesService.Search(c.Query("q"), limit)
	if errors.Is(err, places.ErrInvalidQuery) {
		c.JSON(http.StatusBadRequest, gin.H{"error": places.ErrInvalidQuery.Error(), "code": errorCodeInvalidQuery})
		return
	}
	if err != nil {
		app.logger.Warn("place search failed", "error", err, "officialPlaces", len(found))
	}
	// The official places still answer a search the map couldn't.
	if err != nil && len(found) == 0 {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": searchUnavailableMessage, "code": errorCodeSearchUnavailable})
		return
	}

	resp := PlaceSearchResponse{Places: make([]PlaceResult, 0, len(found)), MapUnavailable: err != nil}
	for _, p := range found {
		resp.Places = append(resp.Places, PlaceResult(p))
	}
	c.JSON(http.StatusOK, resp)
}
