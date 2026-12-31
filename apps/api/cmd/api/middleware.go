package main

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"medi/internal/auth"
	"medi/internal/ratelimit"

	"github.com/gin-gonic/gin"
)

// bearerToken returns the token from an `Authorization: Bearer <token>` header.
func bearerToken(header string) (string, bool) {
	scheme, token, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, token != ""
}

// requireSignIn is the API's one Firebase sign-in check (ADR-0062). It sits in front of every route but
// GET /health, GET /ping, the ones registerMCPRoutes leaves off the group and, on a developer machine,
// /swagger. It lets a request through only with a valid Firebase ID token for an invited email, and puts that user in the request context
// (auth.UserFrom). Otherwise it answers 401 unauthenticated, 403 not_invited, 503
// keys_unavailable or 503 invites_unavailable, and the handler never runs.
func (app *App) requireSignIn(c *gin.Context) {
	token, ok := bearerToken(c.GetHeader("Authorization"))
	if !ok {
		c.Header("Cache-Control", "no-store")
		c.Header("WWW-Authenticate", "Bearer")
		c.AbortWithStatusJSON(http.StatusUnauthorized, ErrorResponse{Error: "sign in first", Code: "unauthenticated"})
		return
	}
	user, err := app.meService.Me(c.Request.Context(), token)
	if err == nil {
		c.Request = c.Request.WithContext(auth.WithUser(c.Request.Context(), user))
		c.Next()
		return
	}
	c.Header("Cache-Control", "no-store")
	switch {
	case errors.Is(err, auth.ErrNotInvited):
		c.AbortWithStatusJSON(http.StatusForbidden, ErrorResponse{Error: "this email is not invited", Code: "not_invited"})
	case errors.Is(err, auth.ErrKeysUnavailable):
		app.logger.Error("could not fetch Firebase signing keys", "error", err)
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, ErrorResponse{Error: "sign-in can't be checked right now", Code: "keys_unavailable"})
	case errors.Is(err, auth.ErrInvitesUnavailable):
		// The error never holds the email or its document ID (firestoreinvites).
		app.logger.Error("could not read the invite list", "error", err)
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, ErrorResponse{Error: "sign-in can't be checked right now", Code: "invites_unavailable"})
	default:
		c.Header("WWW-Authenticate", `Bearer error="invalid_token"`)
		c.AbortWithStatusJSON(http.StatusUnauthorized, ErrorResponse{Error: "sign in first", Code: "unauthenticated"})
	}
}

// rateLimit answers 429 rate_limited, with Retry-After in seconds, when the signed-in user has
// sent more requests this minute than the limit allows (MEDI-199). It runs after requireSignIn,
// so it keys on the Firebase user ID.
func (app *App) rateLimit(c *gin.Context) { limitUser(c, app.limiter) }

// limitPushTests does the same for test notifications, which have their own lower limit (MEDI-583).
func (app *App) limitPushTests(c *gin.Context) { limitUser(c, app.pushTestLimiter) }

func limitUser(c *gin.Context, limiter *ratelimit.Limiter) {
	if limiter == nil {
		return
	}
	user, ok := auth.UserFrom(c.Request.Context())
	if !ok {
		return
	}
	allowed, wait := limiter.Allow(user.UID)
	if allowed {
		return
	}
	secs := int((wait + time.Second - 1) / time.Second)
	if secs < 1 {
		secs = 1
	}
	c.Header("Retry-After", strconv.Itoa(secs))
	c.Header("Cache-Control", "no-store")
	c.AbortWithStatusJSON(http.StatusTooManyRequests, ErrorResponse{Error: "too many requests, try again shortly", Code: "rate_limited"})
}
