package main

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"medi/internal/auth"
	"medi/internal/auth/authtest"
	"medi/internal/config"

	"github.com/gin-gonic/gin"
)

var meNow = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

func newMeTestApp(t *testing.T, keys auth.KeySource) *App {
	t.Helper()
	gin.SetMode(gin.TestMode)
	verifier, err := auth.NewVerifier(auth.VerifierOptions{
		ProjectID: authtest.ProjectID,
		Keys:      keys,
		Now:       func() time.Time { return meNow },
	})
	if err != nil {
		t.Fatal(err)
	}
	app := &App{
		router:    gin.New(),
		logger:    slog.New(slog.DiscardHandler),
		meService: auth.NewService(verifier, auth.NewAllowlist("friend@example.com")),
	}
	app.registerRoutes()
	return app
}

func getMe(app *App, authorization string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/me", nil)
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, req)
	return w
}

func claims(email string, change func(map[string]any)) map[string]any {
	c := authtest.Claims(email, meNow)
	if change != nil {
		change(c)
	}
	return c
}

func TestHandleGetMe_GivenAValidTokenForTheInvitedEmail_Then200WithTheEmail(t *testing.T) {
	w := getMe(newMeTestApp(t, authtest.Keys{}), "Bearer "+authtest.Signed(claims("friend@example.com", nil)))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	var body MeResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Email != "friend@example.com" || body.UID != "uid-1" {
		t.Errorf("body = %+v", body)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", w.Header().Get("Cache-Control"))
	}
}

func TestHandleGetMe_GivenAValidTokenForAnUninvitedEmail_Then403(t *testing.T) {
	w := getMe(newMeTestApp(t, authtest.Keys{}), "Bearer "+authtest.Signed(claims("stranger@example.com", nil)))
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", w.Code)
	}
	var body ErrorResponse
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if body.Code != "not_invited" {
		t.Errorf("code = %q, want not_invited", body.Code)
	}
}

func TestHandleGetMe_GivenNoExpiredUnsignedOrOtherProjectToken_Then401(t *testing.T) {
	app := newMeTestApp(t, authtest.Keys{})
	for name, header := range map[string]string{
		"no header":       "",
		"not bearer":      "Basic " + authtest.Signed(claims("friend@example.com", nil)),
		"empty bearer":    "Bearer ",
		"expired":         "Bearer " + authtest.Signed(claims("friend@example.com", func(c map[string]any) { c["exp"] = meNow.Add(-time.Minute).Unix() })),
		"unsigned":        "Bearer " + authtest.Unsigned(claims("friend@example.com", nil)),
		"another project": "Bearer " + authtest.Signed(claims("friend@example.com", func(c map[string]any) { c["aud"] = "other-project" })),
	} {
		t.Run(name, func(t *testing.T) {
			w := getMe(app, header)
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", w.Code)
			}
			if w.Header().Get("WWW-Authenticate") == "" {
				t.Error("no WWW-Authenticate header")
			}
		})
	}
}

type unavailableKeys struct{}

func (unavailableKeys) PublicKey(context.Context, string) (*rsa.PublicKey, error) {
	return nil, auth.ErrKeysUnavailable
}

func TestHandleGetMe_GivenSigningKeysUnavailable_Then503(t *testing.T) {
	w := getMe(newMeTestApp(t, unavailableKeys{}), "Bearer "+authtest.Signed(claims("friend@example.com", nil)))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", w.Code)
	}
}

func TestNewMeService_GivenEmulatorConfig_ThenAcceptsEmulatorTokensOnly(t *testing.T) {
	cfg := &config.Config{Auth: config.AuthConfig{ProjectID: authtest.ProjectID, AllowedEmail: "friend@example.com", EmulatorHost: "localhost:9099"}}
	svc, err := newMeService(cfg, slog.New(slog.DiscardHandler), func() time.Time { return meNow })
	if err != nil {
		t.Fatal(err)
	}
	now := meNow
	if _, err := svc.Me(context.Background(), authtest.Unsigned(authtest.Claims("friend@example.com", now))); err != nil {
		t.Errorf("emulator token: err = %v", err)
	}
	if _, err := svc.Me(context.Background(), authtest.Signed(authtest.Claims("friend@example.com", now))); err == nil {
		t.Error("signed token accepted in emulator mode")
	}
}
