package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medi/internal/auth"
	"medi/internal/auth/authtest"
	"medi/internal/config"

	"github.com/gin-gonic/gin"
)

// openRoutes are the only routes that answer without a token. Adding one here is a decision:
// it needs a reason in the PR and an update to docs/security/signed-in-api.md.
var openRoutes = map[string]bool{
	"GET /ping":         true,
	"GET /health":       true,
	"GET /swagger/*any": true, // registered only when cfg.IsLocal()
	// Claude has no token until it has read these and sent a code to the last one. They hold none of Medi's
	// data (ADR-0333).
	"GET /.well-known/oauth-protected-resource":     true,
	"GET /.well-known/oauth-protected-resource/mcp": true,
	"GET /.well-known/oauth-authorization-server":   true,
	"POST /oauth/token":                             true,
}

// concretePath fills a route's :param and *wildcard parts so the request matches it.
func concretePath(path string) string {
	parts := strings.Split(path, "/")
	for i, p := range parts {
		if strings.HasPrefix(p, ":") || strings.HasPrefix(p, "*") {
			parts[i] = "x"
		}
	}
	return strings.Join(parts, "/")
}

func TestRoutes_GivenNoToken_ThenEveryRouteButTheOpenOnesAnswers401(t *testing.T) {
	app := newMeTestApp(t, authtest.Keys{})
	app.router = gin.New()
	app.cfg = &config.Config{App: config.AppConfig{Environment: "local"}}
	app.mcp = newMCPFixture(t, mcpTestIssuer).app.mcp
	app.registerRoutes()

	routes := app.router.Routes()
	if len(routes) < 8 {
		t.Fatalf("only %d routes registered", len(routes))
	}
	registered := map[string]bool{}
	for _, route := range routes {
		registered[route.Method+" "+route.Path] = true
	}
	for key := range openRoutes {
		if !registered[key] {
			t.Errorf("open route %s is not registered: take it off the list", key)
		}
	}
	for _, route := range routes {
		key := route.Method + " " + route.Path
		if openRoutes[key] {
			continue
		}
		t.Run(key, func(t *testing.T) {
			w := httptest.NewRecorder()
			app.router.ServeHTTP(w, httptest.NewRequest(route.Method, concretePath(route.Path)+"?latitude=40&longitude=-105", nil))
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("%s without a token: status = %d, want 401. Put the route on the signedIn group, or add it to openRoutes with a reason", key, w.Code)
			}
			if !strings.Contains(w.Body.String(), `"unauthenticated"`) {
				t.Errorf("body = %s, want code unauthenticated", w.Body)
			}
		})
	}
}

func TestRoutes_GivenNotLocal_ThenSwaggerIsNotServed(t *testing.T) {
	for name, cfg := range map[string]*config.Config{
		"production": {App: config.AppConfig{Environment: "production"}},
		"cloud run":  {App: config.AppConfig{Environment: "local", CloudRunService: "medi-api"}},
	} {
		t.Run(name, func(t *testing.T) {
			app := newMeTestApp(t, authtest.Keys{})
			app.router = gin.New()
			app.cfg = cfg
			app.registerRoutes()
			for _, route := range app.router.Routes() {
				if strings.HasPrefix(route.Path, "/swagger") {
					t.Fatalf("swagger route %s registered outside local", route.Path)
				}
			}
		})
	}
}

func TestRoutes_GivenLocal_ThenSwaggerAnswersWithoutAToken(t *testing.T) {
	app := newMeTestApp(t, authtest.Keys{})
	app.router = gin.New()
	app.cfg = &config.Config{App: config.AppConfig{Environment: "local"}}
	app.registerRoutes()
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/swagger/", nil))
	if w.Code != http.StatusMovedPermanently {
		t.Fatalf("status = %d, want 301 to index.html", w.Code)
	}
}

// signedInEcho is a route behind requireSignIn that writes the user it finds in the context.
func signedInEcho(t *testing.T, keys auth.KeySource) *gin.Engine {
	t.Helper()
	app := newMeTestApp(t, keys)
	r := gin.New()
	r.GET("/echo", app.requireSignIn, func(c *gin.Context) {
		user, ok := auth.UserFrom(c.Request.Context())
		if !ok {
			c.String(http.StatusInternalServerError, "no user in context")
			return
		}
		c.String(http.StatusOK, user.UID+" "+user.Email)
	})
	return r
}

func echo(r *gin.Engine, authorization string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/echo", nil)
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestRequireSignIn_GivenAValidTokenForTheInvitedEmail_ThenPassesTheUserOn(t *testing.T) {
	w := echo(signedInEcho(t, authtest.Keys{}), "Bearer "+authtest.Signed(claims("friend@example.com", nil)))
	if w.Code != http.StatusOK || w.Body.String() != "uid-1 friend@example.com" {
		t.Fatalf("status = %d, body %q", w.Code, w.Body)
	}
}

func TestRequireSignIn_GivenABadToken_Then401AndTheHandlerNeverRuns(t *testing.T) {
	r := signedInEcho(t, authtest.Keys{})
	for name, header := range map[string]string{
		"no header":  "",
		"expired":    "Bearer " + authtest.Signed(claims("friend@example.com", func(c map[string]any) { c["exp"] = meNow.Add(-time.Minute).Unix() })),
		"bad sig":    "Bearer " + authtest.Signed(claims("friend@example.com", nil)) + "x",
		"unsigned":   "Bearer " + authtest.Unsigned(claims("friend@example.com", nil)),
		"not bearer": "Token abc",
	} {
		t.Run(name, func(t *testing.T) {
			w := echo(r, header)
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", w.Code)
			}
			if strings.Contains(w.Body.String(), "friend@example.com") {
				t.Error("handler ran")
			}
		})
	}
}

func TestRequireSignIn_GivenAnUninvitedEmail_Then403(t *testing.T) {
	w := echo(signedInEcho(t, authtest.Keys{}), "Bearer "+authtest.Signed(claims("stranger@example.com", nil)))
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"not_invited"`) {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
}

func TestRequireSignIn_GivenSigningKeysUnavailable_Then503(t *testing.T) {
	w := echo(signedInEcho(t, unavailableKeys{}), "Bearer "+authtest.Signed(claims("friend@example.com", nil)))
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), `"keys_unavailable"`) {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
}

func TestHealth_GivenNoToken_ThenAnswersAsBefore(t *testing.T) {
	app := newMeTestApp(t, authtest.Keys{})
	for _, path := range []string{"/health", "/ping"} {
		w := httptest.NewRecorder()
		app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK {
			t.Errorf("%s: status = %d, want 200", path, w.Code)
		}
	}
}
