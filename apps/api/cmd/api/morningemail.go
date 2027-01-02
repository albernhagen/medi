package main

import (
	"context"
	"errors"
	"net/http"

	"medi/internal/morningemail"

	"github.com/gin-gonic/gin"
)

// Codes a client can match in a morning email error body.
const (
	errorCodeInvalidMorningEmail = "invalid_morning_email"
	errorCodeMorningEmailDown    = "morning_email_unavailable"
)

// MorningEmailService is what GET and PUT /me/morning-email need; *morningemail.Service satisfies it.
type MorningEmailService interface {
	For(ctx context.Context, userID string) (morningemail.Settings, error)
	Set(ctx context.Context, userID, sendAt, timeZone, waitUntil string) (morningemail.Settings, error)
}

// MorningEmailBody is the body of PUT /me/morning-email and the answer of both routes.
type MorningEmailBody struct {
	// SendAt is HH:MM from 04:00 to 10:00, in 15 minute steps, in TimeZone.
	SendAt string `json:"sendAt" example:"06:00"`
	// TimeZone is an IANA name.
	TimeZone string `json:"timeZone" example:"America/Denver"`
	// WaitUntil is when the email stops waiting for a missing avalanche forecast: HH:MM in 15 minute steps, from
	// SendAt, which means don't wait, to 4 hours after it. Left out of a PUT, it is SendAt.
	WaitUntil string `json:"waitUntil" example:"06:00"`
}

func morningEmailBody(s morningemail.Settings) MorningEmailBody {
	return MorningEmailBody{SendAt: s.SendAt.String(), TimeZone: s.Zone.String(), WaitUntil: s.WaitUntil.String()}
}

// handleGetMorningEmail godoc
// @Summary      When the daily email goes out
// @Description  Returns when the signed-in user gets the daily email: the send time, its time zone and how long it waits for an avalanche forecast that is not out (MEDI-780). A user who saved nothing has 06:00 America/Denver without waiting.
// @Tags         auth
// @Produce      json
// @Param        Authorization  header    string  true  "Bearer <Firebase ID token>"
// @Success      200            {object}  MorningEmailBody
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      403            {object}  ErrorResponse  "not_invited, or invalid_user"
// @Failure      503            {object}  ErrorResponse  "morning_email_unavailable: the settings could not be read"
// @Router       /me/morning-email [get]
func (app *App) handleGetMorningEmail(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	settings, err := app.morningEmailService.For(c.Request.Context(), user.UID)
	if errors.Is(err, morningemail.ErrStored) {
		// The email goes by the defaults then, so the page shows those and the person can save again.
		app.logger.Warn("stored morning email settings can't be read; answering the defaults", "error", err)
		err = nil
	}
	if err != nil {
		app.writeMorningEmailError(c, err)
		return
	}
	c.JSON(http.StatusOK, morningEmailBody(settings))
}

// handleSetMorningEmail godoc
// @Summary      Choose when the daily email goes out
// @Description  Saves the send time, its time zone and how long to wait for a missing avalanche forecast, on the signed-in user's own account. The next run of the daily email uses them.
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        Authorization  header    string            true  "Bearer <Firebase ID token>"
// @Param        settings       body      MorningEmailBody  true  "All of the settings"
// @Success      200            {object}  MorningEmailBody
// @Failure      400            {object}  ErrorResponse  "invalid_request or invalid_morning_email; nothing saved"
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      403            {object}  ErrorResponse  "not_invited, or invalid_user"
// @Failure      503            {object}  ErrorResponse  "morning_email_unavailable: the settings could not be saved"
// @Router       /me/morning-email [put]
func (app *App) handleSetMorningEmail(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	var body MorningEmailBody
	if !bindAreaBody(c, &body) {
		return
	}
	saved, err := app.morningEmailService.Set(c.Request.Context(), user.UID, body.SendAt, body.TimeZone, body.WaitUntil)
	if err != nil {
		app.writeMorningEmailError(c, err)
		return
	}
	c.JSON(http.StatusOK, morningEmailBody(saved))
}

func (app *App) writeMorningEmailError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, morningemail.ErrInvalid):
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error(), Code: errorCodeInvalidMorningEmail})
	case errors.Is(err, morningemail.ErrInvalidUser):
		c.JSON(http.StatusForbidden, ErrorResponse{Error: morningemail.ErrInvalidUser.Error(), Code: errorCodeInvalidUser})
	default:
		app.logger.Error("could not read or save morning email settings", "route", c.Request.Method+" "+c.FullPath(), "error", err)
		c.JSON(http.StatusServiceUnavailable, ErrorResponse{Error: "your morning email settings can't be reached right now", Code: errorCodeMorningEmailDown})
	}
}
