package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"medi/internal/areas"
	"medi/internal/auth"
	"medi/internal/location"
	"medi/internal/placeregistry"
	"medi/internal/types"

	"github.com/gin-gonic/gin"
)

// maxAreaBodyBytes caps a create or rename body; a valid one is under 200 bytes.
const maxAreaBodyBytes = 4 << 10

// Codes a client can match in an areas error body. not_covered is shared with the forecast routes.
const (
	errorCodeInvalidName    = "invalid_name"
	errorCodeInvalidPoint   = "invalid_point"
	errorCodeAreaLimit      = "area_limit"
	errorCodeAreaNotFound   = "not_found"
	errorCodeInvalidUser    = "invalid_user"
	errorCodeAreasDown      = "areas_unavailable"
	errorCodeInvalidRequest = "invalid_request"
	errorCodeInvalidKind    = "invalid_kind"
	errorCodePlaceNotFound  = "place_not_found"
)

// AreasService is what the areas routes need; *areas.Service satisfies it.
type AreasService interface {
	List(ctx context.Context, userID string) ([]areas.Area, error)
	Get(ctx context.Context, userID, areaID string) (areas.Area, error)
	Create(ctx context.Context, userID string, area areas.NewArea) (areas.Area, error)
	Rename(ctx context.Context, userID, areaID, name string) (areas.Area, error)
	Delete(ctx context.Context, userID, areaID string) error
}

// forecastPointLookup is what areaLocator needs; location.Service satisfies it.
type forecastPointLookup interface {
	GetForecastPoint(latitude, longitude float64) (*types.ForecastPoint, error)
}

// areaLocator adapts the cached location service to the areas.Locator port: the same coordinate
// rules and US and Canada coverage as the forecast routes, in the areas package's errors.
type areaLocator struct {
	locations forecastPointLookup
}

// Lookup looks the point up and returns the location service's name and elevation for it.
func (l areaLocator) Lookup(latitude, longitude float64) (areas.Lookup, error) {
	point, err := l.locations.GetForecastPoint(latitude, longitude)
	switch {
	case errors.Is(err, location.ErrInvalidLatitude) || errors.Is(err, location.ErrInvalidLongitude):
		return areas.Lookup{}, fmt.Errorf("%w: %v", areas.ErrInvalidPoint, err)
	case errors.Is(err, location.ErrNotCovered):
		return areas.Lookup{}, areas.ErrNotCovered
	case err != nil:
		return areas.Lookup{}, err
	case point == nil:
		return areas.Lookup{}, errors.New("location service gave no point")
	}
	return areas.Lookup{PlaceName: point.Location.Name, ElevationFeet: point.Elevation.Feet}, nil
}

// registryPlaces adapts the shared place registry to the areas.Places port (MEDI-347, ADR-0135).
type registryPlaces struct {
	registry *placeregistry.Service
}

func toAreaPlace(p placeregistry.Place) areas.Place {
	return areas.Place{ID: p.ID, Name: p.Name, Latitude: p.Latitude, Longitude: p.Longitude, ElevationFeet: p.ElevationFeet}
}

// Get returns a shared place; an unknown ID is areas.ErrPlaceNotFound.
func (r registryPlaces) Get(ctx context.Context, placeID string) (areas.Place, error) {
	p, err := r.registry.Get(ctx, placeID)
	if errors.Is(err, placeregistry.ErrNotFound) {
		return areas.Place{}, areas.ErrPlaceNotFound
	}
	if err != nil {
		return areas.Place{}, err
	}
	return toAreaPlace(p), nil
}

// Create makes a shared place from a new area.
func (r registryPlaces) Create(ctx context.Context, name, kind string, latitude, longitude, elevationFeet float64) (areas.Place, error) {
	p, err := r.registry.Create(ctx, name, kind, latitude, longitude, elevationFeet)
	if err != nil {
		return areas.Place{}, err
	}
	return toAreaPlace(p), nil
}

// AtPoint finds or makes the shared place at an old area's point.
func (r registryPlaces) AtPoint(ctx context.Context, name string, latitude, longitude, elevationFeet float64) (areas.Place, error) {
	p, err := r.registry.AtPoint(ctx, name, latitude, longitude, elevationFeet)
	if err != nil {
		return areas.Place{}, err
	}
	return toAreaPlace(p), nil
}

// AreaResponse is one saved area.
type AreaResponse struct {
	ID        string  `json:"id" example:"q3Xk9TzP2mLwR8sVb1Yc"`
	Name      string  `json:"name" example:"Mesa Lakes"`
	Latitude  float64 `json:"latitude" example:"39.11539"`
	Longitude float64 `json:"longitude" example:"-107.6584"`
	// PlaceName is the name the location service gave the point when the area was saved.
	PlaceName string `json:"placeName" example:"Grand Mesa"`
	// PlaceID is the shared place the area points at (MEDI-347). Empty only when an area saved
	// before shared places could not be linked on this read; the next read tries again.
	PlaceID string `json:"placeId" example:"Hq2LmX8sVb1YcT9zP3kR"`
	// ElevationFeet is the shared place's elevation; 0 until the area is linked.
	ElevationFeet float64   `json:"elevationFeet" example:"11018"`
	CreatedAt     time.Time `json:"createdAt" example:"2026-12-26T09:00:00Z"`
}

// AreasResponse is the body of GET /areas: the caller's areas, oldest first.
type AreasResponse struct {
	Areas []AreaResponse `json:"areas"`
}

// CreateAreaRequest is the body of POST /areas. With placeId, the area takes that shared place's
// name, point and elevation, and the other fields are ignored. Without it, name, latitude and
// longitude are required and a new shared place is made from them. Latitude and longitude are
// pointers so a missing one is refused but 0 is accepted.
type CreateAreaRequest struct {
	Name      string   `json:"name" example:"Mesa Lakes"`
	Latitude  *float64 `json:"latitude" example:"39.11539"`
	Longitude *float64 `json:"longitude" example:"-107.6584"`
	// PlaceID is a shared place from GET /places/nearby to reuse.
	PlaceID string `json:"placeId" example:"Hq2LmX8sVb1YcT9zP3kR"`
	// Kind is the new place's kind: peak, pass, ski area, town, trailhead, lake or other (the
	// default). Ignored with placeId.
	Kind string `json:"kind" example:"lake"`
}

// RenameAreaRequest is the body of PATCH /areas/{id}.
type RenameAreaRequest struct {
	Name *string `json:"name" example:"Mesa Lakes north"`
}

func newAreaResponse(a areas.Area) AreaResponse {
	return AreaResponse{
		ID:            a.ID,
		Name:          a.Name,
		Latitude:      a.Latitude,
		Longitude:     a.Longitude,
		PlaceName:     a.PlaceName,
		PlaceID:       a.PlaceID,
		ElevationFeet: a.ElevationFeet,
		CreatedAt:     a.CreatedAt.UTC(),
	}
}

// areasUser returns the signed-in user, set by requireSignIn, with no-store set on the answer.
func areasUser(c *gin.Context) (auth.User, bool) {
	c.Header("Cache-Control", "no-store")
	user, ok := auth.UserFrom(c.Request.Context())
	if !ok {
		// Only reachable if the route is registered without requireSignIn.
		c.Header("WWW-Authenticate", "Bearer")
		c.JSON(http.StatusUnauthorized, ErrorResponse{Error: "sign in first", Code: "unauthenticated"})
	}
	return user, ok
}

// bindAreaBody reads a JSON body of at most maxAreaBodyBytes into v, or answers 400.
func bindAreaBody(c *gin.Context, v any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxAreaBodyBytes)
	if err := c.ShouldBindJSON(v); err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: "the body must be a JSON object", Code: errorCodeInvalidRequest})
		return false
	}
	return true
}

// writeAreasError answers an error from the areas service.
func (app *App) writeAreasError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, areas.ErrInvalidName):
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: areas.ErrInvalidName.Error(), Code: errorCodeInvalidName})
	case errors.Is(err, areas.ErrInvalidPoint):
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: areas.ErrInvalidPoint.Error(), Code: errorCodeInvalidPoint})
	case errors.Is(err, areas.ErrNotCovered):
		c.JSON(http.StatusUnprocessableEntity, ErrorResponse{Error: areas.ErrNotCovered.Error(), Code: errorCodeNotCovered})
	case errors.Is(err, areas.ErrLimitReached):
		c.JSON(http.StatusConflict, ErrorResponse{Error: "you have the most saved areas allowed; delete one first", Code: errorCodeAreaLimit})
	case errors.Is(err, areas.ErrPlaceNotFound):
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: areas.ErrPlaceNotFound.Error(), Code: errorCodePlaceNotFound})
	case errors.Is(err, placeregistry.ErrInvalidKind):
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: placeregistry.ErrInvalidKind.Error(), Code: errorCodeInvalidKind})
	case errors.Is(err, placeregistry.ErrInvalidName):
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: areas.ErrInvalidName.Error(), Code: errorCodeInvalidName})
	case errors.Is(err, areas.ErrNotFound):
		c.JSON(http.StatusNotFound, ErrorResponse{Error: areas.ErrNotFound.Error(), Code: errorCodeAreaNotFound})
	case errors.Is(err, areas.ErrInvalidUser):
		c.JSON(http.StatusForbidden, ErrorResponse{Error: areas.ErrInvalidUser.Error(), Code: errorCodeInvalidUser})
	case errors.Is(err, areas.ErrLookupFailed):
		app.logger.Error("could not look up the point for a saved area", "error", err)
		c.JSON(http.StatusBadGateway, ErrorResponse{Error: "failed to look up the point"})
	default:
		// The store's errors never hold the user ID or the URL (firestorerest).
		app.logger.Error("could not read or change saved areas", "path", c.FullPath(), "error", err)
		c.JSON(http.StatusServiceUnavailable, ErrorResponse{Error: "saved areas can't be reached right now", Code: errorCodeAreasDown})
	}
}

// handleListAreas godoc
// @Summary      List the caller's saved areas
// @Description  Returns the signed-in user's saved areas, oldest first, at most 25. The user comes only from the token.
// @Tags         areas
// @Produce      json
// @Param        Authorization  header    string  true  "Bearer <Firebase ID token>"
// @Success      200            {object}  AreasResponse
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      503            {object}  ErrorResponse  "the saved areas can't be read (code areas_unavailable)"
// @Router       /areas [get]
func (app *App) handleListAreas(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	list, err := app.areasService.List(c.Request.Context(), user.UID)
	if err != nil {
		app.writeAreasError(c, err)
		return
	}
	resp := AreasResponse{Areas: make([]AreaResponse, 0, len(list))}
	for _, a := range list {
		resp.Areas = append(resp.Areas, newAreaResponse(a))
	}
	c.JSON(http.StatusOK, resp)
}

// handleCreateArea godoc
// @Summary      Save an area
// @Description  Saves a named point in the US or Canada for the signed-in user. With placeId, the area takes that shared place's name, point and elevation. Without it, the name is trimmed and must be 1 to 60 characters with no control characters, and a new shared place is made from the name, kind and point (place names are seen by every signed-in user). The point is looked up (cached) for its place name. A user may save at most 25 areas. No route says which users saved a place.
// @Tags         areas
// @Accept       json
// @Produce      json
// @Param        Authorization  header    string             true  "Bearer <Firebase ID token>"
// @Param        area           body      CreateAreaRequest  true  "The area"
// @Success      201            {object}  AreaResponse
// @Failure      400            {object}  ErrorResponse  "bad body (invalid_request), name (invalid_name), coordinates (invalid_point), kind (invalid_kind) or an unknown placeId (place_not_found)"
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      409            {object}  ErrorResponse  "the user has 25 areas already (code area_limit)"
// @Failure      422            {object}  ErrorResponse  "the point is outside the US and Canada (code not_covered)"
// @Failure      502            {object}  ErrorResponse  "the point could not be looked up"
// @Failure      503            {object}  ErrorResponse  "the saved areas can't be changed (code areas_unavailable)"
// @Router       /areas [post]
func (app *App) handleCreateArea(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	var input CreateAreaRequest
	if !bindAreaBody(c, &input) {
		return
	}
	area := areas.NewArea{Name: input.Name, PlaceID: input.PlaceID}
	if input.PlaceID == "" {
		if input.Latitude == nil || input.Longitude == nil {
			c.JSON(http.StatusBadRequest, ErrorResponse{Error: "latitude and longitude are required", Code: errorCodeInvalidPoint})
			return
		}
		kind, err := placeregistry.NormaliseKind(input.Kind)
		if err != nil {
			app.writeAreasError(c, err)
			return
		}
		area.Kind, area.Latitude, area.Longitude = kind, *input.Latitude, *input.Longitude
	}
	created, err := app.areasService.Create(c.Request.Context(), user.UID, area)
	if err != nil {
		app.writeAreasError(c, err)
		return
	}
	c.JSON(http.StatusCreated, newAreaResponse(created))
}

// handleRenameArea godoc
// @Summary      Rename a saved area
// @Description  Changes the name of one of the signed-in user's areas; nothing else can change, and the shared place keeps its own name. Another user's area answers 404, like a missing one.
// @Tags         areas
// @Accept       json
// @Produce      json
// @Param        Authorization  header    string             true  "Bearer <Firebase ID token>"
// @Param        id             path      string             true  "Area ID"
// @Param        area           body      RenameAreaRequest  true  "The new name"
// @Success      200            {object}  AreaResponse
// @Failure      400            {object}  ErrorResponse  "bad body (invalid_request) or name (invalid_name)"
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      404            {object}  ErrorResponse  "no such area for this user (code not_found)"
// @Failure      503            {object}  ErrorResponse  "the saved areas can't be changed (code areas_unavailable)"
// @Router       /areas/{id} [patch]
func (app *App) handleRenameArea(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	var input RenameAreaRequest
	if !bindAreaBody(c, &input) {
		return
	}
	if input.Name == nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: areas.ErrInvalidName.Error(), Code: errorCodeInvalidName})
		return
	}
	area, err := app.areasService.Rename(c.Request.Context(), user.UID, c.Param("id"), *input.Name)
	if err != nil {
		app.writeAreasError(c, err)
		return
	}
	c.JSON(http.StatusOK, newAreaResponse(area))
}

// handleDeleteArea godoc
// @Summary      Delete a saved area
// @Description  Deletes one of the signed-in user's areas; the shared place stays. Another user's area answers 404, like a missing one.
// @Tags         areas
// @Param        Authorization  header    string  true  "Bearer <Firebase ID token>"
// @Param        id             path      string  true  "Area ID"
// @Success      204
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      404            {object}  ErrorResponse  "no such area for this user (code not_found)"
// @Failure      503            {object}  ErrorResponse  "the saved areas can't be changed (code areas_unavailable)"
// @Router       /areas/{id} [delete]
func (app *App) handleDeleteArea(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	if err := app.areasService.Delete(c.Request.Context(), user.UID, c.Param("id")); err != nil {
		app.writeAreasError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
