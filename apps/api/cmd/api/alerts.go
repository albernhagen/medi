package main

import (
	"encoding/json"
	"net/http"

	"medi/internal/alerts"
	"medi/internal/areas"

	"github.com/gin-gonic/gin"
)

// Codes a client can match in an error body of the alert choices routes, besides the areas ones.
const (
	errorCodeInvalidAlertType   = "invalid_alert_type"
	errorCodeInvalidAlertLevel  = "invalid_alert_level"
	errorCodeInvalidAlertInches = "invalid_alert_inches"
)

// AlertChoice is what the caller gets for one alert type at one area.
type AlertChoice struct {
	Email bool `json:"email" example:"false"`
	Phone bool `json:"phone" example:"true"`
	// Level is the lowest avalanche danger rating to alert for, 3 to 5. Only the danger alert has it.
	Level int `json:"level,omitempty" example:"4"`
	// Inches is the least new snow over the next 24 hours to alert for, 1 to 36. Only the snow alert has it.
	Inches int `json:"inches,omitempty" example:"6"`
}

// AreaAlertChoices is every alert choice for one saved area, with the defaults filled in.
type AreaAlertChoices struct {
	AreaID string `json:"areaId" example:"q3Xk9TzP2mLwR8sVb1Yc"`
	// Choices has every alert type as a key: daily, danger, avalancheWarning, newForecast, snow,
	// weatherWarning, newVideo and forecastAfterEmail.
	Choices map[string]AlertChoice `json:"choices"`
}

// AlertChoicesResponse is the body of GET and PUT /areas/alert-choices: one entry for each of the
// caller's areas, oldest area first.
type AlertChoicesResponse struct {
	Areas []AreaAlertChoices `json:"areas"`
}

// AlertChoiceRequest is what the caller wants for one alert type. Anything left out is the default.
type AlertChoiceRequest struct {
	Email *bool `json:"email" example:"true"`
	Phone *bool `json:"phone" example:"true"`
	// Level is 3 to 5, for the danger alert only.
	Level *int `json:"level" example:"3"`
	// Inches is 1 to 36, for the snow alert only.
	Inches *int `json:"inches" example:"12"`
}

// SetAlertChoicesRequest is the body of the two alert choices PUT routes.
type SetAlertChoicesRequest struct {
	// Choices is required and replaces every earlier choice. Its keys are alert types: daily, danger,
	// avalancheWarning, newForecast, snow, weatherWarning, newVideo and forecastAfterEmail. A type left out goes
	// back to its default.
	Choices map[string]AlertChoiceRequest `json:"choices"`
}

func newAreaAlertChoices(a areas.Area) AreaAlertChoices {
	choices := a.Alerts.Choices()
	out := AreaAlertChoices{AreaID: a.ID, Choices: make(map[string]AlertChoice, len(choices))}
	for t, c := range choices {
		out.Choices[string(t)] = AlertChoice{Email: c.Email, Phone: c.Phone, Level: c.Level, Inches: c.Inches}
	}
	return out
}

func newAlertChoicesResponse(list []areas.Area) AlertChoicesResponse {
	resp := AlertChoicesResponse{Areas: make([]AreaAlertChoices, 0, len(list))}
	for _, a := range list {
		resp.Areas = append(resp.Areas, newAreaAlertChoices(a))
	}
	return resp
}

// bindAlertChoices reads the body of a PUT, or answers 400. Unlike bindAreaBody it refuses a field it
// does not know: a misspelled one would otherwise quietly set that choice to its default.
func bindAlertChoices(c *gin.Context) (alerts.Changes, bool) {
	var input SetAlertChoicesRequest
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, maxAreaBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || input.Choices == nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{
			Error: "the body must be a JSON object with choices, each with only email, phone, level and inches",
			Code:  errorCodeInvalidRequest,
		})
		return nil, false
	}
	asked := make(alerts.Changes, len(input.Choices))
	for t, choice := range input.Choices {
		asked[alerts.Type(t)] = alerts.Change(choice)
	}
	return asked, true
}

// handleGetAlertChoices godoc
// @Summary      Read the alert choices of all the caller's areas
// @Description  Returns, for each of the signed-in user's saved areas, oldest first, which alerts they want and whether by email, phone or both (MEDI-582). Every alert type is present: daily (the daily email), danger (avalanche danger at or above level), avalancheWarning, newForecast (a new avalanche forecast), snow (inches or more forecast over the next 24 hours), weatherWarning, newVideo (a new Chris Tomer video with a summary for the area) and forecastAfterEmail (today's avalanche forecast, when it came out after the daily email). Whatever the user never changed has its default.
// @Tags         areas
// @Produce      json
// @Param        Authorization  header    string  true  "Bearer <Firebase ID token>"
// @Success      200            {object}  AlertChoicesResponse
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      503            {object}  ErrorResponse  "the saved areas can't be read (code areas_unavailable)"
// @Router       /areas/alert-choices [get]
func (app *App) handleGetAlertChoices(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	list, err := app.areasService.List(c.Request.Context(), user.UID)
	if err != nil {
		app.writeAreasError(c, err)
		return
	}
	c.JSON(http.StatusOK, newAlertChoicesResponse(list))
}

// handleSetAlertChoices godoc
// @Summary      Set the alert choices of one saved area
// @Description  Replaces every alert choice of one of the signed-in user's areas (MEDI-582). An alert type, switch or amount left out goes back to its default. When anything is refused, nothing changes. Another user's area answers 404, like a missing one.
// @Tags         areas
// @Accept       json
// @Produce      json
// @Param        Authorization  header    string                  true  "Bearer <Firebase ID token>"
// @Param        id             path      string                  true  "Area ID"
// @Param        choices        body      SetAlertChoicesRequest  true  "The choices"
// @Success      200            {object}  AreaAlertChoices
// @Failure      400            {object}  ErrorResponse  "bad body or an unknown field (invalid_request), an unknown alert type (invalid_alert_type), a level not 3 to 5 or not on danger (invalid_alert_level) or inches not 1 to 36 or not on snow (invalid_alert_inches)"
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      404            {object}  ErrorResponse  "no such area for this user (code not_found)"
// @Failure      503            {object}  ErrorResponse  "the saved areas can't be changed (code areas_unavailable)"
// @Router       /areas/{id}/alert-choices [put]
func (app *App) handleSetAlertChoices(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	asked, ok := bindAlertChoices(c)
	if !ok {
		return
	}
	area, err := app.areasService.SetAlerts(c.Request.Context(), user.UID, c.Param("id"), asked)
	if err != nil {
		app.writeAreasError(c, err)
		return
	}
	c.JSON(http.StatusOK, newAreaAlertChoices(area))
}

// handleSetAllAlertChoices godoc
// @Summary      Set the same alert choices on all the caller's areas
// @Description  Replaces every alert choice of every area the signed-in user has saved, all or none (MEDI-582). An alert type, switch or amount left out goes back to its default. An area saved later starts with the defaults. With no saved areas, nothing changes and the list is empty.
// @Tags         areas
// @Accept       json
// @Produce      json
// @Param        Authorization  header    string                  true  "Bearer <Firebase ID token>"
// @Param        choices        body      SetAlertChoicesRequest  true  "The choices"
// @Success      200            {object}  AlertChoicesResponse
// @Failure      400            {object}  ErrorResponse  "bad body or an unknown field (invalid_request), an unknown alert type (invalid_alert_type), a level not 3 to 5 or not on danger (invalid_alert_level) or inches not 1 to 36 or not on snow (invalid_alert_inches)"
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      503            {object}  ErrorResponse  "the saved areas can't be changed (code areas_unavailable)"
// @Router       /areas/alert-choices [put]
func (app *App) handleSetAllAlertChoices(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	asked, ok := bindAlertChoices(c)
	if !ok {
		return
	}
	list, err := app.areasService.SetAllAlerts(c.Request.Context(), user.UID, asked)
	if err != nil {
		app.writeAreasError(c, err)
		return
	}
	c.JSON(http.StatusOK, newAlertChoicesResponse(list))
}
