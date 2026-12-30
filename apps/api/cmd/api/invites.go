package main

import (
	"context"
	"errors"
	"net/http"

	"medi/internal/auth"
	"medi/internal/invites"

	"github.com/gin-gonic/gin"
)

// InvitesService lists and changes the invite list for the owner (internal/invites).
type InvitesService interface {
	List(ctx context.Context) ([]string, error)
	Invite(ctx context.Context, email string) (string, invites.Welcome, error)
	SendWelcome(ctx context.Context, email string) (string, invites.Welcome, error)
	Remove(ctx context.Context, owner, email string) error
}

// maxInviteBodyBytes caps an invite's JSON body: one address of at most 254 characters.
const maxInviteBodyBytes = 1 << 10

// InvitesResponse is the body of GET /invites: every invited email, in alphabetical order.
type InvitesResponse struct {
	Emails []string `json:"emails" example:"friend@example.com"`
	// Owner is the caller's own email, which can't be removed.
	Owner string `json:"owner" example:"owner@example.com"`
}

// InviteRequest is the body of every POST under /invites.
type InviteRequest struct {
	Email string `json:"email" example:"friend@example.com"`
}

// InviteResponse is the invited email and what came of the welcome email.
type InviteResponse struct {
	Email string `json:"email" example:"friend@example.com"`
	// Welcome is sent, failed, daily_limit (the day's email cap is used up) or off (this API has no
	// mail settings). The invite stands whatever it is.
	Welcome string `json:"welcome" enums:"sent,failed,daily_limit,off" example:"sent"`
}

// isOwner reports whether the signed-in account is the one MEDI_OWNEREMAIL names. With the setting
// empty, nobody is.
func (app *App) isOwner(user auth.User) bool {
	return app.ownerEmail != "" && auth.NormaliseEmail(user.Email) == app.ownerEmail
}

// requireOwner lets only the owner through; everyone else gets 403 not_owner. It runs after
// requireSignIn, so the email is the one Google verified.
func (app *App) requireOwner(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	user, ok := auth.UserFrom(c.Request.Context())
	if !ok || !app.isOwner(user) {
		c.AbortWithStatusJSON(http.StatusForbidden, ErrorResponse{Error: "only Medi's owner can do this", Code: "not_owner"})
	}
}

// bindInviteBody reads the email from the JSON body, or answers 400.
func bindInviteBody(c *gin.Context) (string, bool) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxInviteBodyBytes)
	var body InviteRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: "the body must be a JSON object with an email", Code: errorCodeInvalidRequest})
		return "", false
	}
	return body.Email, true
}

// writeInvitesError answers an error from the invites service. None of them holds an email.
func (app *App) writeInvitesError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, auth.ErrInvalidEmail):
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: auth.ErrInvalidEmail.Error(), Code: "invalid_email"})
	case errors.Is(err, invites.ErrOwnInvite):
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: invites.ErrOwnInvite.Error(), Code: "own_invite"})
	case errors.Is(err, invites.ErrNotInvited):
		c.JSON(http.StatusNotFound, ErrorResponse{Error: invites.ErrNotInvited.Error(), Code: "invite_not_found"})
	case errors.Is(err, invites.ErrLimitReached):
		c.JSON(http.StatusConflict, ErrorResponse{Error: invites.ErrLimitReached.Error(), Code: "invite_limit"})
	default:
		app.logger.Error("could not read or change the invite list", "error", err)
		c.JSON(http.StatusServiceUnavailable, ErrorResponse{Error: "the invite list can't be reached right now", Code: "invites_unavailable"})
	}
}

// handleListInvites godoc
// @Summary      List who may sign in
// @Description  Returns every invited email in alphabetical order. Only for the account MEDI_OWNEREMAIL names; with that unset, for nobody.
// @Tags         invites
// @Produce      json
// @Param        Authorization  header    string  true  "Bearer <Firebase ID token>"
// @Success      200            {object}  InvitesResponse
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      403            {object}  ErrorResponse  "not_owner, or not_invited"
// @Failure      503            {object}  ErrorResponse  "the invite list could not be read"
// @Router       /invites [get]
func (app *App) handleListInvites(c *gin.Context) {
	emails, err := app.invitesService.List(c.Request.Context())
	if err != nil {
		app.writeInvitesError(c, err)
		return
	}
	if emails == nil {
		emails = []string{}
	}
	c.JSON(http.StatusOK, InvitesResponse{Emails: emails, Owner: app.ownerEmail})
}

// handleInvite godoc
// @Summary      Invite someone and send them a welcome email
// @Description  Puts the email on the invite list and sends a welcome email. For someone already invited it only sends the email again. The invite stands when the email isn't sent; welcome says what happened. At most 100 people. Only for the owner.
// @Tags         invites
// @Accept       json
// @Produce      json
// @Param        Authorization  header    string         true  "Bearer <Firebase ID token>"
// @Param        body           body      InviteRequest  true  "who to invite"
// @Success      200            {object}  InviteResponse
// @Failure      400            {object}  ErrorResponse  "invalid_email or invalid_request; nothing changed"
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      403            {object}  ErrorResponse  "not_owner, or not_invited"
// @Failure      409            {object}  ErrorResponse  "invite_limit: 100 people are invited"
// @Failure      503            {object}  ErrorResponse  "the invite list could not be changed"
// @Router       /invites [post]
func (app *App) handleInvite(c *gin.Context) {
	raw, ok := bindInviteBody(c)
	if !ok {
		return
	}
	email, welcome, err := app.invitesService.Invite(c.Request.Context(), raw)
	if err != nil {
		app.writeInvitesError(c, err)
		return
	}
	c.JSON(http.StatusOK, InviteResponse{Email: email, Welcome: string(welcome)})
}

// handleSendWelcome godoc
// @Summary      Send the welcome email again
// @Description  Sends the welcome email to someone already on the invite list. It never adds anyone. At most 20 welcome emails go out in a UTC day. Only for the owner.
// @Tags         invites
// @Accept       json
// @Produce      json
// @Param        Authorization  header    string         true  "Bearer <Firebase ID token>"
// @Param        body           body      InviteRequest  true  "who to send it to"
// @Success      200            {object}  InviteResponse
// @Failure      400            {object}  ErrorResponse  "invalid_email or invalid_request"
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      403            {object}  ErrorResponse  "not_owner, or not_invited"
// @Failure      404            {object}  ErrorResponse  "invite_not_found: the person isn't on the list"
// @Failure      503            {object}  ErrorResponse  "the invite list could not be read"
// @Router       /invites/welcome [post]
func (app *App) handleSendWelcome(c *gin.Context) {
	raw, ok := bindInviteBody(c)
	if !ok {
		return
	}
	email, welcome, err := app.invitesService.SendWelcome(c.Request.Context(), raw)
	if err != nil {
		app.writeInvitesError(c, err)
		return
	}
	c.JSON(http.StatusOK, InviteResponse{Email: email, Welcome: string(welcome)})
}

// handleRemoveInvite godoc
// @Summary      Take someone off the invite list
// @Description  Their requests get 403 not_invited within 60 seconds. Their saved areas stay stored. An email that isn't on the list also answers 204. Only for the owner, who can't remove themselves.
// @Tags         invites
// @Accept       json
// @Param        Authorization  header  string         true  "Bearer <Firebase ID token>"
// @Param        body           body    InviteRequest  true  "who to remove"
// @Success      204
// @Failure      400  {object}  ErrorResponse  "invalid_email, own_invite or invalid_request; nothing changed"
// @Failure      401  {object}  ErrorResponse  "no valid token"
// @Failure      403  {object}  ErrorResponse  "not_owner, or not_invited"
// @Failure      503  {object}  ErrorResponse  "the invite list could not be changed"
// @Router       /invites/remove [post]
func (app *App) handleRemoveInvite(c *gin.Context) {
	raw, ok := bindInviteBody(c)
	if !ok {
		return
	}
	user, _ := auth.UserFrom(c.Request.Context())
	if err := app.invitesService.Remove(c.Request.Context(), user.Email, raw); err != nil {
		app.writeInvitesError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
