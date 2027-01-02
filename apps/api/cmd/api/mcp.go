package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"medi/internal/auth"
	"medi/internal/config"
	"medi/internal/firestorerest"
	"medi/internal/mcpauth"
	"medi/internal/mcpauth/clientdocs"
	"medi/internal/mcpauth/firestoregrants"
	"medi/internal/prodlogs"
	"medi/internal/ratelimit"

	"github.com/gin-gonic/gin"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// mcpCallsPerMinute is how many calls one user may send to /mcp in a minute, counted apart from the site's
	// own limit so a long chat doesn't use that up.
	mcpCallsPerMinute = 60
	// mcpMaxBodyBytes caps one call's body. A tool's arguments are a few short values.
	mcpMaxBodyBytes = 64 << 10
)

// mcpConnection is what the routes that connect Claude to Medi need (MEDI-830, ADR-0333).
type mcpConnection struct {
	oauth   *mcpauth.Service
	invites mcpauth.InviteChecker
	limiter *ratelimit.Limiter
	// now is the clock for tools that take dates.
	now func() time.Time
	// logs answers the owner's read_logs (MEDI-904).
	logs *prodlogs.Reader
}

// newMCPConnection returns nil, and so no route for Claude exists, when there is no Firebase project or
// MEDI_PUBLIC_URL is not the site's https address. transport is nil outside tests.
func newMCPConnection(cfg *config.Config, logger *slog.Logger, client *firestorerest.Client, invites mcpauth.InviteChecker, transport http.RoundTripper) *mcpConnection {
	if strings.TrimSpace(cfg.Auth.ProjectID) == "" || strings.TrimSpace(cfg.Invites.PublicURL) == "" {
		return nil
	}
	issuer, err := mcpauth.Origin(cfg.Invites.PublicURL, cfg.IsLocal())
	if err != nil {
		logger.Error("Claude can't connect: MEDI_PUBLIC_URL is not the site's https address", "error", err)
		return nil
	}
	return &mcpConnection{
		oauth: mcpauth.NewService(mcpauth.Options{
			Issuer: issuer, Store: firestoregrants.New(client), Documents: clientdocs.New(cfg.App.UserAgent, transport),
			Invites: invites, Now: time.Now,
		}),
		invites: invites,
		limiter: ratelimit.New(ratelimit.PerInstance(mcpCallsPerMinute, cfg.RateLimit.MaxInstances), time.Now),
		now:     time.Now,
		logs:    newLogReader(cfg),
	}
}

// registerMCPRoutes adds the routes that connect Claude to Medi. The discovery addresses and the token address
// are open: they are how a client without a token gets one, and they return none of Medi's data.
func (app *App) registerMCPRoutes(signedIn gin.IRoutes) {
	app.router.GET("/.well-known/oauth-protected-resource", app.handleGetResourceMetadata)
	app.router.GET("/.well-known/oauth-protected-resource/mcp", app.handleGetResourceMetadata)
	app.router.GET("/.well-known/oauth-authorization-server", app.handleGetServerMetadata)
	app.router.POST("/oauth/token", app.handleOAuthToken)

	signedIn.GET("/oauth/request", app.handleGetOAuthRequest)
	signedIn.POST("/oauth/approve", app.handleApproveOAuth)

	// An MCP token opens /mcp and nothing else. GET and DELETE get the protocol's 405 (Medi keeps no sessions
	// and starts no messages), behind the same check.
	handler := gin.WrapH(app.newMCPHandler())
	for _, method := range []string{http.MethodPost, http.MethodGet, http.MethodDelete} {
		app.router.Handle(method, "/mcp", app.requireMCPToken, app.limitMCP, refuseMCPBatch, handler)
	}
}

// requireMCPToken is the sign-in check in front of /mcp. It lets a call through only with an access token from
// /oauth/token whose email is still on the invite list, and puts that user in the request context, where
// auth.UserFrom finds it as on every other route.
func (app *App) requireMCPToken(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	challenge := fmt.Sprintf("Bearer resource_metadata=%q", app.mcp.oauth.ResourceMetadataURL())
	token, ok := bearerToken(c.GetHeader("Authorization"))
	if !ok {
		c.Header("WWW-Authenticate", challenge)
		c.AbortWithStatusJSON(http.StatusUnauthorized, ErrorResponse{Error: "connect to Medi first", Code: "unauthenticated"})
		return
	}
	user, err := app.mcp.oauth.User(c.Request.Context(), token)
	if err == nil {
		err = app.mcp.invites.CheckInvited(c.Request.Context(), user.Email)
	}
	switch {
	case err == nil:
		c.Request = c.Request.WithContext(auth.WithUser(c.Request.Context(), user))
	case errors.Is(err, mcpauth.ErrInvalidToken):
		c.Header("WWW-Authenticate", challenge+`, error="invalid_token"`)
		c.AbortWithStatusJSON(http.StatusUnauthorized, ErrorResponse{Error: "connect to Medi first", Code: "unauthenticated"})
	case errors.Is(err, mcpauth.ErrTokenBusy):
		c.Header("Retry-After", retryAfterSeconds)
		c.AbortWithStatusJSON(http.StatusTooManyRequests, ErrorResponse{Error: "too many requests, try again shortly", Code: "rate_limited"})
	case errors.Is(err, auth.ErrNotInvited):
		c.AbortWithStatusJSON(http.StatusForbidden, ErrorResponse{Error: "this email is not invited", Code: "not_invited"})
	default:
		app.logMCPOutage(err)
		c.Header("Retry-After", retryAfterSeconds)
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, ErrorResponse{Error: "sign-in can't be checked right now", Code: errorCodeTemporarilyUnavailable})
	}
}

// logMCPOutage logs why a sign-in couldn't be checked, but not a cap that was reached: anyone can cause that,
// as often as they like. The errors never hold a token, code, email or document ID.
func (app *App) logMCPOutage(err error) {
	if !errors.Is(err, mcpauth.ErrBusy) {
		app.logger.Error("could not check a sign-in for Claude", "error", err)
	}
}

// limitMCP answers 429 when the user has sent more than mcpCallsPerMinute calls this minute.
func (app *App) limitMCP(c *gin.Context) { limitUser(c, app.mcp.limiter) }

// refuseMCPBatch answers 400 to a JSON-RPC batch: a list of calls in one body, which limitMCP would count as
// one. MCP dropped batches in 2025-06-18, but the SDK still runs them for a client that names an older version,
// or none.
func refuseMCPBatch(c *gin.Context) {
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, mcpMaxBodyBytes))
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, ErrorResponse{Error: "the body is too large", Code: errorCodeInvalidRequest})
	case err != nil:
		c.AbortWithStatusJSON(http.StatusBadRequest, ErrorResponse{Error: "the body can't be read", Code: errorCodeInvalidRequest})
	case bytes.HasPrefix(bytes.TrimLeft(body, " \t\r\n"), []byte("[")):
		c.AbortWithStatusJSON(http.StatusBadRequest, ErrorResponse{Error: "send one call at a time, not a batch", Code: errorCodeInvalidRequest})
	default:
		c.Request.Body = io.NopCloser(bytes.NewReader(body))
	}
}

// newMCPServer is a server with the groups' tools.
func (app *App) newMCPServer(groups ...func(app *App, server *mcp.Server)) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "medi", Title: "Medi", Version: "1"}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
	})
	server.AddReceivingMiddleware(app.recoverMCP)
	for _, add := range groups {
		add(app, server)
	}
	return server
}

// newMCPHandler serves the tools over Streamable HTTP, MCP's transport. It keeps nothing between calls, so any
// API instance can answer any call. Medi's owner gets a server with the owner's tools too, chosen on each call
// by the account requireMCPToken found.
func (app *App) newMCPHandler() http.Handler {
	everyones := app.newMCPServer(mcpToolGroups...)
	owners := app.newMCPServer(slices.Concat(mcpToolGroups, mcpOwnerToolGroups)...)
	serverFor := func(r *http.Request) *mcp.Server {
		if user, ok := auth.UserFrom(r.Context()); ok && app.isOwner(user) {
			return owners
		}
		return everyones
	}
	return mcp.NewStreamableHTTPHandler(serverFor, &mcp.StreamableHTTPOptions{
		Stateless:           true,
		JSONResponse:        true,
		MaxRequestBodyBytes: mcpMaxBodyBytes,
		// The SDK refuses a call that reaches it over the loopback address with the site's own host name, to
		// protect servers on a person's computer that ask for no token. A proxy in the same container calls that
		// way, and here every call needs a token.
		DisableLocalhostProtection: true,
	})
}

// recoverMCP turns a panic in a tool into an error for that call. The SDK runs tools on their own goroutine,
// where gin.Recovery can't reach and a panic would stop the whole API.
func (app *App) recoverMCP(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (result mcp.Result, err error) {
		defer func() {
			if r := recover(); r != nil {
				app.logger.Error("an MCP call panicked", "method", method, "panic", r)
				result, err = nil, errors.New("something went wrong in Medi")
			}
		}()
		return next(ctx, method, req)
	}
}
