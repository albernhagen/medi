package main

import (
	"errors"
	"net/http"

	"medi/internal/chartmodels"

	"github.com/gin-gonic/gin"
)

// ChartModelsBody is the caller's choice of weather models for the forecast charts, read and saved alike.
type ChartModelsBody struct {
	// Hidden holds the ids of the models that are off, as GET /weather/forecast names them, at most 20. Empty
	// shows every model. Null in an answer means the caller never saved a choice; a save needs a list.
	Hidden []string `json:"hidden" example:"GfsSeamless,IconSeamless"`
}

// writeChartModelsError answers an error from the chart models service.
func (app *App) writeChartModelsError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, chartmodels.ErrInvalidModels):
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error(), Code: "invalid_models"})
	case errors.Is(err, chartmodels.ErrInvalidUser):
		c.JSON(http.StatusForbidden, ErrorResponse{Error: err.Error(), Code: errorCodeInvalidUser})
	default:
		// The store's errors never hold the user ID or the URL (firestorerest).
		app.logger.Error("could not read or save a choice of chart models", "method", c.Request.Method, "error", err)
		c.JSON(http.StatusServiceUnavailable, ErrorResponse{Error: "the choice of models can't be reached right now", Code: "chart_models_unavailable"})
	}
}

// handleGetChartModels godoc
// @Summary      Get the caller's choice of models for the forecast charts
// @Description  Returns the ids of the weather models the signed-in user has switched off on the forecast charts. hidden is null when they never saved a choice, and empty when they chose every model. The user comes only from the token.
// @Tags         chart-models
// @Produce      json
// @Param        Authorization  header    string  true  "Bearer <Firebase ID token>"
// @Success      200            {object}  ChartModelsBody
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      503            {object}  ErrorResponse  "the choice can't be read (code chart_models_unavailable)"
// @Router       /chart-models [get]
func (app *App) handleGetChartModels(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	hidden, err := app.chartModels.Hidden(c.Request.Context(), user.UID)
	if err != nil {
		app.writeChartModelsError(c, err)
		return
	}
	c.JSON(http.StatusOK, ChartModelsBody{Hidden: hidden})
}

// handleSetChartModels godoc
// @Summary      Save the caller's choice of models for the forecast charts
// @Description  Replaces the list of weather models the signed-in user has switched off. At most 20 ids, each 1 to 64 letters and digits. An id Medi doesn't know is kept. Of two saves, the later one stays.
// @Tags         chart-models
// @Accept       json
// @Produce      json
// @Param        Authorization  header    string           true  "Bearer <Firebase ID token>"
// @Param        models         body      ChartModelsBody  true  "The models that are off"
// @Success      200            {object}  ChartModelsBody
// @Failure      400            {object}  ErrorResponse  "a body with no list of ids (invalid_request), or too many or a bad id (invalid_models); nothing saved"
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      503            {object}  ErrorResponse  "the choice can't be saved (code chart_models_unavailable)"
// @Router       /chart-models [put]
func (app *App) handleSetChartModels(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	var body ChartModelsBody
	if !bindAreaBody(c, &body) {
		return
	}
	if body.Hidden == nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: "hidden must be a list of model ids", Code: errorCodeInvalidRequest})
		return
	}
	if err := app.chartModels.SetHidden(c.Request.Context(), user.UID, body.Hidden); err != nil {
		app.writeChartModelsError(c, err)
		return
	}
	c.JSON(http.StatusOK, body)
}
