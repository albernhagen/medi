package main

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"medi/internal/auth"

	"github.com/gin-gonic/gin"
)

// MeService answers who the caller is from their Firebase ID token.
type MeService interface {
	Me(ctx context.Context, token string) (auth.User, error)
}

// MeResponse is the signed-in, invited user.
type MeResponse struct {
	UID   string `json:"uid" example:"Hk3x9"`
	Email string `json:"email" example:"friend@example.com"`
}

// bearerToken returns the token from an `Authorization: Bearer <token>` header.
func bearerToken(header string) (string, bool) {
	scheme, token, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, token != ""
}

// requireUser is the sign-in check in front of every route but GET /health and GET /ping
// (ADR-0062). It lets a request through only with a valid Firebase ID token for an invited email,
// and puts that user in the request context (auth.UserFrom). Otherwise it answers 401
// unauthenticated, 403 not_invited or 503 keys_unavailable and stops the request.
func (app *App) requireUser() gin.HandlerFunc {
	return func(c *gin.Context) {
		// Answers depend on who asks, so no cache may keep one.
		c.Header("Cache-Control", "no-store")
		token, ok := bearerToken(c.GetHeader("Authorization"))
		if !ok {
			c.Header("WWW-Authenticate", "Bearer")
			c.AbortWithStatusJSON(http.StatusUnauthorized, ErrorResponse{Error: "sign in first", Code: "unauthenticated"})
			return
		}
		user, err := app.meService.Me(c.Request.Context(), token)
		switch {
		case err == nil:
			c.Request = c.Request.WithContext(auth.WithUser(c.Request.Context(), user))
			c.Next()
		case errors.Is(err, auth.ErrNotInvited):
			c.AbortWithStatusJSON(http.StatusForbidden, ErrorResponse{Error: "this email is not invited", Code: "not_invited"})
		case errors.Is(err, auth.ErrKeysUnavailable):
			app.logger.Error("could not fetch Firebase signing keys", "error", err)
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, ErrorResponse{Error: "sign-in can't be checked right now", Code: "keys_unavailable"})
		default:
			c.Header("WWW-Authenticate", `Bearer error="invalid_token"`)
			c.AbortWithStatusJSON(http.StatusUnauthorized, ErrorResponse{Error: "sign in first", Code: "unauthenticated"})
		}
	}
}

// handleGetMe godoc
// @Summary      Who is signed in
// @Description  Verifies the Firebase ID token (signature, issuer, audience, expiry and a verified email) and checks the email against the invite list.
// @Tags         auth
// @Produce      json
// @Param        Authorization  header    string  true  "Bearer <Firebase ID token>"
// @Success      200            {object}  MeResponse
// @Failure      401            {object}  ErrorResponse  "no token, or one that is malformed, unsigned, expired or made for another project"
// @Failure      403            {object}  ErrorResponse  "valid token, but the email is not invited"
// @Failure      503            {object}  ErrorResponse  "Google's signing keys could not be fetched"
// @Router       /me [get]
func (app *App) handleGetMe(c *gin.Context) {
	user, ok := auth.UserFrom(c.Request.Context())
	if !ok {
		// Only reachable if the route lost its sign-in check.
		c.JSON(http.StatusUnauthorized, ErrorResponse{Error: "sign in first", Code: "unauthenticated"})
		return
	}
	c.JSON(http.StatusOK, MeResponse{UID: user.UID, Email: user.Email})
}
