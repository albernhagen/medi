package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"medi/internal/alerts"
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
	// errorCodeInvalidElevation (invalid_elevation) is shared with the forecast routes.
	errorCodeTooManyElevations   = "too_many_elevations"
	errorCodeInvalidElevationTag = "invalid_elevation_label"
	errorCodeNoOwnElevation      = "no_own_elevation"
	errorCodeNotAreaElevation    = "not_an_area_elevation"
)

// AreasService is what the areas routes need; *areas.Service satisfies it.
type AreasService interface {
	List(ctx context.Context, userID string) ([]areas.Area, error)
	Get(ctx context.Context, userID, areaID string) (areas.Area, error)
	Create(ctx context.Context, userID string, area areas.NewArea) (areas.Area, error)
	Rename(ctx context.Context, userID, areaID, name string) (areas.Area, error)
	Delete(ctx context.Context, userID, areaID string) error
	SetElevations(ctx context.Context, userID, areaID string, elevations []areas.Elevation) (areas.Area, error)
	SetDefaultElevation(ctx context.Context, userID, areaID string, feet float64) (areas.Area, error)
	SuggestedElevations(ctx context.Context, userID, areaID string) ([]areas.Elevation, error)
	SetAlerts(ctx context.Context, userID, areaID string, choices alerts.Changes) (areas.Area, error)
	SetAllAlerts(ctx context.Context, userID string, choices alerts.Changes) ([]areas.Area, error)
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

// AtPoint finds or makes the shared place at an area's point.
func (r registryPlaces) AtPoint(ctx context.Context, name, kind string, latitude, longitude, elevationFeet float64) (areas.Place, error) {
	p, err := r.registry.AtPoint(ctx, name, kind, latitude, longitude, elevationFeet)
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
	ElevationFeet float64 `json:"elevationFeet" example:"11018"`
	// Elevations are the 1 to 3 elevations followed at the area (MEDI-348). The first is always the
	// place's own, elevationFeet; pass any of them to the forecast routes as elevationFeet. Empty while
	// the area is not linked to its place (placeId is empty), since its own elevation is not known. An
	// elevation that no longer fits the limits for the place's elevation is left out.
	Elevations []AreaElevation `json:"elevations"`
	// DefaultElevationFeet is the feet of the one of elevations that the Areas list and the daily email use
	// (MEDI-652): the place's own until the user picks another. Null while elevations is empty.
	DefaultElevationFeet *float64  `json:"defaultElevationFeet" example:"12518"`
	CreatedAt            time.Time `json:"createdAt" example:"2026-12-26T09:00:00Z"`
}

// AreaElevation is one elevation followed at an area.
type AreaElevation struct {
	Label string  `json:"label" example:"Pass"`
	Feet  float64 `json:"feet" example:"11018"`
}

// AreaElevationRequest is one elevation in a create or set request. Feet is required for every entry but
// the first, which is always the place's own: its feet are ignored.
type AreaElevationRequest struct {
	// Label is at most 60 characters. Empty gives "Place" for the first and the feet for the others.
	Label string   `json:"label" example:"Skin track top"`
	Feet  *float64 `json:"feet" example:"12518"`
}

// SetAreaElevationsRequest is the body of PUT /areas/{id}/elevations: the whole list, 1 to 3 entries.
type SetAreaElevationsRequest struct {
	Elevations []AreaElevationRequest `json:"elevations"`
}

// SuggestedElevationsResponse is the body of GET /areas/{id}/elevations/suggested.
type SuggestedElevationsResponse struct {
	Elevations []AreaElevation `json:"elevations"`
}

// toAreaElevations turns request entries into the domain's. A missing feet on any entry but the first is
// ErrInvalidElevation.
func toAreaElevations(in []AreaElevationRequest) ([]areas.Elevation, error) {
	if len(in) > areas.MaxElevations {
		return nil, areas.ErrTooManyElevations
	}
	out := make([]areas.Elevation, 0, len(in))
	for i, e := range in {
		el := areas.Elevation{Label: e.Label}
		switch {
		case e.Feet != nil:
			el.Feet = *e.Feet
		case i > 0:
			return nil, areas.ErrInvalidElevation
		}
		out = append(out, el)
	}
	return out, nil
}

func newAreaElevations(list []areas.Elevation) []AreaElevation {
	out := make([]AreaElevation, 0, len(list))
	for _, e := range list {
		out = append(out, AreaElevation{Label: e.Label, Feet: e.Feet})
	}
	return out
}

// AreasResponse is the body of GET /areas: the caller's areas, oldest first.
type AreasResponse struct {
	Areas []AreaResponse `json:"areas"`
}

// CreateAreaRequest is the body of POST /areas. With placeId, the area takes that shared place's
// name, point and elevation, and the other fields are ignored. Without it, name, latitude and
// longitude are required, and a new shared place is made at the point, named by the location lookup
// and never by name. Latitude and longitude are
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
	// Elevations are the elevations to follow, 1 to 3; the first is the place's own. Left out, the area
	// follows only the place's own.
	Elevations []AreaElevationRequest `json:"elevations"`
}

// UpdateAreaRequest is the body of PATCH /areas/{id}: exactly one of its fields.
type UpdateAreaRequest struct {
	// Name is the area's new name.
	Name *string `json:"name" example:"Mesa Lakes north"`
	// DefaultElevationFeet is the feet, to the whole foot, of one of the area's elevations: the one the Areas
	// list and the daily email use (MEDI-652). The place's own goes back to no choice.
	DefaultElevationFeet *float64 `json:"defaultElevationFeet" example:"12518"`
}

func newAreaResponse(a areas.Area) AreaResponse {
	var defaultFeet *float64
	if len(a.Elevations) > 0 {
		defaultFeet = &a.Elevations[a.DefaultElevation()].Feet
	}
	return AreaResponse{
		DefaultElevationFeet: defaultFeet,
		ID:                   a.ID,
		Name:                 a.Name,
		Latitude:             a.Latitude,
		Longitude:            a.Longitude,
		PlaceName:            a.PlaceName,
		PlaceID:              a.PlaceID,
		ElevationFeet:        a.ElevationFeet,
		Elevations:           newAreaElevations(a.Elevations),
		CreatedAt:            a.CreatedAt.UTC(),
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
	case errors.Is(err, areas.ErrTooManyElevations):
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: areas.ErrTooManyElevations.Error(), Code: errorCodeTooManyElevations})
	case errors.Is(err, areas.ErrInvalidElevation):
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: areas.ErrInvalidElevation.Error(), Code: errorCodeInvalidElevation})
	case errors.Is(err, areas.ErrInvalidElevationLabel):
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: areas.ErrInvalidElevationLabel.Error(), Code: errorCodeInvalidElevationTag})
	case errors.Is(err, areas.ErrNotAreaElevation):
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: areas.ErrNotAreaElevation.Error(), Code: errorCodeNotAreaElevation})
	case errors.Is(err, areas.ErrNoOwnElevation):
		c.JSON(http.StatusConflict, ErrorResponse{Error: "this area's own elevation is not known yet; try again shortly", Code: errorCodeNoOwnElevation})
	case errors.Is(err, alerts.ErrUnknownType):
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: alerts.ErrUnknownType.Error(), Code: errorCodeInvalidAlertType})
	case errors.Is(err, alerts.ErrInvalidLevel):
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: alerts.ErrInvalidLevel.Error(), Code: errorCodeInvalidAlertLevel})
	case errors.Is(err, alerts.ErrInvalidInches):
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: alerts.ErrInvalidInches.Error(), Code: errorCodeInvalidAlertInches})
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
// @Description  Saves a named point in the US or Canada for the signed-in user. With placeId, the area takes that shared place's name, point and elevation. Without it, the name is trimmed and must be 1 to 60 characters with no control characters, and the area is linked to the shared place at its point, or a new one made from the kind and point when none is there. A new shared place takes the location lookup's name, never the area's, because every signed-in user can see it. The point is looked up (cached) for its place name. A user may save at most 25 areas. No route says which users saved a place. elevations, 1 to 3, are the elevations to follow: the first is always the place's own (its feet are ignored), each other must be 0 to 20,500 ft and within 6,000 ft of it.
// @Tags         areas
// @Accept       json
// @Produce      json
// @Param        Authorization  header    string             true  "Bearer <Firebase ID token>"
// @Param        area           body      CreateAreaRequest  true  "The area"
// @Success      201            {object}  AreaResponse
// @Failure      400            {object}  ErrorResponse  "bad body (invalid_request), name (invalid_name), coordinates (invalid_point), kind (invalid_kind), an unknown placeId (place_not_found), more than 3 elevations (too_many_elevations), an elevation out of range or with no feet (invalid_elevation) or a bad label (invalid_elevation_label)"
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
	elevations, err := toAreaElevations(input.Elevations)
	if err != nil {
		app.writeAreasError(c, err)
		return
	}
	area := areas.NewArea{Name: input.Name, PlaceID: input.PlaceID, Elevations: elevations}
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

// handleUpdateArea godoc
// @Summary      Rename a saved area or set its default elevation
// @Description  Changes one thing about one of the signed-in user's areas: name, or defaultElevationFeet, the elevation the Areas list and the daily email use (MEDI-652). Send one of the two, not both. The shared place keeps its own name. defaultElevationFeet must be the feet, to the whole foot, of one of the area's elevations; any other changes nothing. Another user's area answers 404, like a missing one.
// @Tags         areas
// @Accept       json
// @Produce      json
// @Param        Authorization  header    string             true  "Bearer <Firebase ID token>"
// @Param        id             path      string             true  "Area ID"
// @Param        area           body      UpdateAreaRequest  true  "The new name or default elevation"
// @Success      200            {object}  AreaResponse
// @Failure      400            {object}  ErrorResponse  "bad body or both fields (invalid_request), bad or no name (invalid_name), or a default that is not one of the area's elevations (not_an_area_elevation)"
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      404            {object}  ErrorResponse  "no such area for this user (code not_found)"
// @Failure      409            {object}  ErrorResponse  "a default elevation for an area not linked to its place yet, so its own elevation is unknown (code no_own_elevation)"
// @Failure      503            {object}  ErrorResponse  "the saved areas can't be changed (code areas_unavailable)"
// @Router       /areas/{id} [patch]
func (app *App) handleUpdateArea(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	var input UpdateAreaRequest
	if !bindAreaBody(c, &input) {
		return
	}
	var area areas.Area
	var err error
	switch {
	case input.Name != nil && input.DefaultElevationFeet != nil:
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: "send name or defaultElevationFeet, not both", Code: errorCodeInvalidRequest})
		return
	case input.DefaultElevationFeet != nil:
		area, err = app.areasService.SetDefaultElevation(c.Request.Context(), user.UID, c.Param("id"), *input.DefaultElevationFeet)
	case input.Name != nil:
		area, err = app.areasService.Rename(c.Request.Context(), user.UID, c.Param("id"), *input.Name)
	default:
		err = areas.ErrInvalidName
	}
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

// handleSetAreaElevations godoc
// @Summary      Set the elevations followed at a saved area
// @Description  Replaces the 1 to 3 elevations of one of the signed-in user's areas (MEDI-348). The first is always the place's own: it can be relabelled but not removed, and its feet are ignored. Each other must be 0 to 20,500 ft and within 6,000 ft of the place's own. When any entry is refused, nothing changes. When the area's default elevation is not in the new list, the place's own is the default again. Another user's area answers 404, like a missing one.
// @Tags         areas
// @Accept       json
// @Produce      json
// @Param        Authorization  header    string                    true  "Bearer <Firebase ID token>"
// @Param        id             path      string                    true  "Area ID"
// @Param        elevations     body      SetAreaElevationsRequest  true  "The whole list"
// @Success      200            {object}  AreaResponse
// @Failure      400            {object}  ErrorResponse  "bad body (invalid_request), more than 3 (too_many_elevations), one out of range or with no feet (invalid_elevation) or a bad label (invalid_elevation_label)"
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      404            {object}  ErrorResponse  "no such area for this user (code not_found)"
// @Failure      409            {object}  ErrorResponse  "the area is not linked to its place yet, so its own elevation is unknown (code no_own_elevation)"
// @Failure      503            {object}  ErrorResponse  "the saved areas can't be changed (code areas_unavailable)"
// @Router       /areas/{id}/elevations [put]
func (app *App) handleSetAreaElevations(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	var input SetAreaElevationsRequest
	if !bindAreaBody(c, &input) {
		return
	}
	elevations, err := toAreaElevations(input.Elevations)
	if err != nil {
		app.writeAreasError(c, err)
		return
	}
	area, err := app.areasService.SetElevations(c.Request.Context(), user.UID, c.Param("id"), elevations)
	if err != nil {
		app.writeAreasError(c, err)
		return
	}
	c.JSON(http.StatusOK, newAreaResponse(area))
}

// handleGetSuggestedElevations godoc
// @Summary      Suggest elevations to follow at a saved area
// @Description  Returns the place's own elevation and 1,500 ft above it, when that is within 20,500 ft (MEDI-348). Medi holds no ski area base or top elevations yet, so none are suggested. Reads only what is stored; makes no outside call. Another user's area answers 404, like a missing one.
// @Tags         areas
// @Produce      json
// @Param        Authorization  header    string  true  "Bearer <Firebase ID token>"
// @Param        id             path      string  true  "Area ID"
// @Success      200            {object}  SuggestedElevationsResponse
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      404            {object}  ErrorResponse  "no such area for this user (code not_found)"
// @Failure      409            {object}  ErrorResponse  "the area is not linked to its place yet, so its own elevation is unknown (code no_own_elevation)"
// @Failure      503            {object}  ErrorResponse  "the saved areas can't be read (code areas_unavailable)"
// @Router       /areas/{id}/elevations/suggested [get]
func (app *App) handleGetSuggestedElevations(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	list, err := app.areasService.SuggestedElevations(c.Request.Context(), user.UID, c.Param("id"))
	if err != nil {
		app.writeAreasError(c, err)
		return
	}
	c.JSON(http.StatusOK, SuggestedElevationsResponse{Elevations: newAreaElevations(list)})
}
