package main

import (
	"context"
	"net/http"

	"medi/internal/auth"

	"github.com/gin-gonic/gin"
)

// MeService answers who the caller is from their Firebase ID token. The sign-in middleware
// (requireSignIn) calls it for every route behind it.
type MeService interface {
	Me(ctx context.Context, token string) (auth.User, error)
}

// MeResponse is the signed-in, invited user.
type MeResponse struct {
	UID   string `json:"uid" example:"Hk3x9"`
	Email string `json:"email" example:"friend@example.com"`
	// Owner is true only for the account MEDI_OWNEREMAIL names, which manages the invite list.
	Owner bool `json:"owner" example:"false"`
	// Units are what this account reads Medi in: its saved choice; else metric when it has saved areas and all
	// are in Canada; else imperial, also when Medi could not find out within 2 seconds.
	Units string `json:"units" example:"imperial" enums:"imperial,metric"`
}

// handleGetMe godoc
// @Summary      Who is signed in
// @Description  Returns the caller the sign-in check found: a Firebase ID token (signature, issuer, audience, expiry and a verified email) for an email on the invite list, and the units the account reads Medi in. Every route but /health, /ping, /mcp and the open OAuth ones makes the same check and gives the same 401, 403 and 503 answers.
// @Tags         auth
// @Produce      json
// @Param        Authorization  header    string  true  "Bearer <Firebase ID token>"
// @Success      200            {object}  MeResponse
// @Failure      401            {object}  ErrorResponse  "no token, or one that is malformed, unsigned, expired or made for another project"
// @Failure      403            {object}  ErrorResponse  "valid token, but the email is not invited"
// @Failure      503            {object}  ErrorResponse  "Google's signing keys or the invite list could not be read"
// @Router       /me [get]
func (app *App) handleGetMe(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	user, ok := auth.UserFrom(c.Request.Context())
	if !ok {
		// Only reachable if the route is registered without requireSignIn.
		c.Header("WWW-Authenticate", "Bearer")
		c.JSON(http.StatusUnauthorized, ErrorResponse{Error: "sign in first", Code: "unauthenticated"})
		return
	}
	system, err := app.unitsService.For(c.Request.Context(), user.UID)
	if err != nil {
		// The error holds no email. Sign-in must not depend on the units, so the answer goes out with inches.
		app.logger.Warn("could not work out an account's units; using inches", "error", err)
	}
	c.JSON(http.StatusOK, MeResponse{UID: user.UID, Email: user.Email, Owner: app.isOwner(user), Units: string(system)})
}
