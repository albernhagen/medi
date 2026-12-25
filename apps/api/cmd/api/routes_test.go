package main

import (
	"log/slog"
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

// newRoutesTestApp is the whole router, as NewApp registers it, with local or cloud config. The
// data services are nil: a route that reaches its handler without a token panics, and gin's test
// router has no Recovery, so the walk below fails loudly.
func newRoutesTestApp(t *testing.T, local bool) *App {
	t.Helper()
	gin.SetMode(gin.TestMode)
	verifier, err := auth.NewVerifier(auth.VerifierOptions{
		ProjectID: authtest.ProjectID,
		Keys:      authtest.Keys{},
		Now:       func() time.Time { return meNow },
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	if local {
		cfg.App.Environment = "local"
	} else {
		cfg.App.Environment = "local"
		cfg.App.CloudRunService = "medi-api"
	}
	app := &App{
		router:    gin.New(),
		logger:    slog.New(slog.DiscardHandler),
		meService: auth.NewService(verifier, auth.NewAllowlist("friend@example.com")),
		cfg:       cfg,
	}
	app.registerRoutes()
	return app
}

// concretePath turns a route pattern into a path that matches it: /swagger/*any becomes
// /swagger/index.html, and :id becomes x.
func concretePath(pattern string) string {
	parts := strings.Split(pattern, "/")
	for i, p := range parts {
		switch {
		case strings.HasPrefix(p, "*"):
			parts[i] = "index.html"
		case strings.HasPrefix(p, ":"):
			parts[i] = "x"
		}
	}
	return strings.Join(parts, "/")
}

func TestRoutes_GivenNoToken_ThenEveryRouteButTheOpenOnesAnswers401(t *testing.T) {
	app := newRoutesTestApp(t, true)
	routes := app.router.Routes()
	if len(routes) < len(openRoutes)+2 {
		t.Fatalf("only %d routes registered", len(routes))
	}
	for _, route := range routes {
		key := route.Method + " " + route.Path
		if openRoutes[key] {
			continue
		}
		t.Run(key, func(t *testing.T) {
			w := httptest.NewRecorder()
			app.router.ServeHTTP(w, httptest.NewRequest(route.Method, concretePath(route.Path), nil))
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("%s answered %d without a token, want 401: add the sign-in check, or add it to openRoutes on purpose", key, w.Code)
			}
		})
	}
}

func TestRoutes_GivenNoToken_ThenHealthAndPingAnswerAsBefore(t *testing.T) {
	app := newRoutesTestApp(t, false)
	for _, path := range []string{"/health", "/ping"} {
		w := httptest.NewRecorder()
		app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", path, w.Code)
		}
	}
}

func TestRoutes_GivenTheAPIIsNotLocal_ThenSwaggerIsNotServed(t *testing.T) {
	app := newRoutesTestApp(t, false)
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/swagger/index.html", nil))
	if w.Code != http.StatusNotFound {
		t.Errorf("GET /swagger/index.html = %d off a developer machine, want 404", w.Code)
	}
}

func TestRoutes_GivenTheAPIIsLocal_ThenSwaggerIsServedWithoutAToken(t *testing.T) {
	app := newRoutesTestApp(t, true)
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/swagger/index.html", nil))
	if w.Code != http.StatusOK {
		t.Errorf("GET /swagger/index.html = %d locally, want 200", w.Code)
	}
}

// callProtected sends a request through requireUser to a handler that echoes the user it finds in
// the request context.
func callProtected(t *testing.T, app *App, authorization string) *httptest.ResponseRecorder {
	t.Helper()
	router := gin.New()
	router.GET("/data", app.requireUser(), func(c *gin.Context) {
		user, ok := auth.UserFrom(c.Request.Context())
		if !ok {
			c.String(http.StatusInternalServerError, "no user in context")
			return
		}
		c.String(http.StatusOK, user.UID+" "+user.Email)
	})
	req := httptest.NewRequest(http.MethodGet, "/data", nil)
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestRequireUser_GivenAValidTokenForAnInvitedEmail_ThenPassesTheUserOn(t *testing.T) {
	app := newRoutesTestApp(t, false)
	w := callProtected(t, app, "Bearer "+authtest.Signed(claims("friend@example.com", nil)))
	if w.Code != http.StatusOK || w.Body.String() != "uid-1 friend@example.com" {
		t.Fatalf("status = %d, body %q", w.Code, w.Body)
	}
}

func TestRequireUser_GivenAnExpiredOrBadlySignedToken_Then401(t *testing.T) {
	app := newRoutesTestApp(t, false)
	good := authtest.Signed(claims("friend@example.com", nil))
	dot := strings.LastIndex(good, ".")
	for name, header := range map[string]string{
		"no header":     "",
		"expired":       "Bearer " + authtest.Signed(claims("friend@example.com", func(c map[string]any) { c["exp"] = meNow.Add(-time.Minute).Unix() })),
		"bad signature": "Bearer " + good[:dot+1] + "AAAA" + good[dot+5:],
		"unsigned":      "Bearer " + authtest.Unsigned(claims("friend@example.com", nil)),
	} {
		t.Run(name, func(t *testing.T) {
			w := callProtected(t, app, header)
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", w.Code)
			}
			if !strings.Contains(w.Body.String(), `"unauthenticated"`) {
				t.Errorf("body = %s, want code unauthenticated", w.Body)
			}
		})
	}
}

func TestRequireUser_GivenAValidTokenForAnUninvitedEmail_Then403(t *testing.T) {
	app := newRoutesTestApp(t, false)
	w := callProtected(t, app, "Bearer "+authtest.Signed(claims("stranger@example.com", nil)))
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"not_invited"`) {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
}
