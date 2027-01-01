package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"medi/internal/areas"
	"medi/internal/timezone"
	"medi/internal/units"

	"github.com/gin-gonic/gin"
)

// Codes a client can match in a units error body.
const (
	errorCodeInvalidUnits = "invalid_units"
	errorCodeUnitsDown    = "units_unavailable"
)

// UnitsService is what GET /me and PUT /me/units need; *units.Service satisfies it.
type UnitsService interface {
	// For always returns units to use, also with an error.
	For(ctx context.Context, userID string) (units.System, error)
	Set(ctx context.Context, userID, system string) (units.System, error)
}

// areaZones adapts the saved areas and the offline time zone lookup to units.Areas. It reads the store, not
// areas.Service, whose List can also look points up and write.
type areaZones struct {
	store interface {
		List(ctx context.Context, userID string) ([]areas.Area, error)
	}
	timezones timezone.Service
}

// Zones returns each saved area's time zone. An area whose zone can't be found is an error.
func (z areaZones) Zones(ctx context.Context, userID string) ([]string, error) {
	list, err := z.store.List(ctx, userID)
	if err != nil {
		return nil, err
	}
	zones := make([]string, 0, len(list))
	for _, a := range list {
		zone, err := z.timezones.GetTimezone(a.Latitude, a.Longitude)
		if err != nil {
			// Not wrapped: its text holds the saved point.
			return nil, fmt.Errorf("no time zone for one of %d saved areas", len(list))
		}
		zones = append(zones, zone)
	}
	return zones, nil
}

// UnitsBody is the body of PUT /me/units and its answer.
type UnitsBody struct {
	Units string `json:"units" example:"metric" enums:"imperial,metric"`
}

// handleSetUnits godoc
// @Summary      Choose the units to read Medi in
// @Description  Saves inches (imperial) or metric on the signed-in user's own account. GET /me then returns it.
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        Authorization  header    string     true  "Bearer <Firebase ID token>"
// @Param        units          body      UnitsBody  true  "The choice"
// @Success      200            {object}  UnitsBody
// @Failure      400            {object}  ErrorResponse  "invalid_request or invalid_units; nothing saved"
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      403            {object}  ErrorResponse  "not_invited, or invalid_user"
// @Failure      503            {object}  ErrorResponse  "units_unavailable: the choice could not be saved"
// @Router       /me/units [put]
func (app *App) handleSetUnits(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	var body UnitsBody
	if !bindAreaBody(c, &body) {
		return
	}
	saved, err := app.unitsService.Set(c.Request.Context(), user.UID, body.Units)
	switch {
	case errors.Is(err, units.ErrInvalid):
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: units.ErrInvalid.Error(), Code: errorCodeInvalidUnits})
	case errors.Is(err, units.ErrInvalidUser):
		c.JSON(http.StatusForbidden, ErrorResponse{Error: units.ErrInvalidUser.Error(), Code: errorCodeInvalidUser})
	case err != nil:
		app.logger.Error("could not save a choice of units", "error", err)
		c.JSON(http.StatusServiceUnavailable, ErrorResponse{Error: "your units can't be saved right now", Code: errorCodeUnitsDown})
	default:
		c.JSON(http.StatusOK, UnitsBody{Units: string(saved)})
	}
}
