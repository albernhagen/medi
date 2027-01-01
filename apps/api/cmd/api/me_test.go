package main

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"medi/internal/areas/areastest"
	"medi/internal/auth"
	"medi/internal/auth/authtest"
	"medi/internal/auth/firestoreinvites/invitestest"
	"medi/internal/config"
	"medi/internal/units"
	"medi/internal/units/unitstest"

	"github.com/gin-gonic/gin"
)

var meNow = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

func newMeTestApp(t *testing.T, keys auth.KeySource) *App {
	t.Helper()
	return newMeTestAppWithInvites(t, keys, authtest.NewInvites("friend@example.com"))
}

func newMeTestAppWithInvites(t *testing.T, keys auth.KeySource, invites auth.InviteList) *App {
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
		router:       gin.New(),
		logger:       slog.New(slog.DiscardHandler),
		meService:    auth.NewService(verifier, invites, func() time.Time { return meNow }, slog.New(slog.DiscardHandler)),
		unitsService: units.NewService(unitstest.NewStore(), areaZones{store: areastest.NewStore()}),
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

func TestHandleGetMe_GivenTheInviteListCantBeRead_Then503AndNobodyIn(t *testing.T) {
	invites := authtest.NewInvites("friend@example.com")
	invites.Err = errors.New("connection refused")
	w := getMe(newMeTestAppWithInvites(t, authtest.Keys{}, invites), "Bearer "+authtest.Signed(claims("friend@example.com", nil)))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", w.Code)
	}
	var body ErrorResponse
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if body.Code != "invites_unavailable" {
		t.Errorf("code = %q, want invites_unavailable", body.Code)
	}
}

// fakeFirestoreEmulator has an invite for friend@example.com only.
func fakeFirestoreEmulator(t *testing.T) string {
	t.Helper()
	return invitestest.Start(t, &invitestest.Server{
		Authorization: "Bearer owner",
		Invited:       func() []string { return []string{"friend@example.com"} },
	}, http.NotFoundHandler())
}

func TestNewMeService_GivenEmulatorConfig_ThenAcceptsEmulatorTokensForEmulatorInvitesOnly(t *testing.T) {
	cfg := &config.Config{
		Auth:      config.AuthConfig{ProjectID: authtest.ProjectID, EmulatorHost: "localhost:9099"},
		Firestore: config.FirestoreConfig{EmulatorHost: fakeFirestoreEmulator(t)},
	}
	store, err := newInviteStore(cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	svc, err := newMeService(cfg, slog.New(slog.DiscardHandler), store, func() time.Time { return meNow })
	if err != nil {
		t.Fatal(err)
	}
	now := meNow
	if _, err := svc.Me(context.Background(), authtest.Unsigned(authtest.Claims("friend@example.com", now))); err != nil {
		t.Errorf("emulator token for an invited email: err = %v", err)
	}
	if _, err := svc.Me(context.Background(), authtest.Unsigned(authtest.Claims("other@example.com", now))); !errors.Is(err, auth.ErrNotInvited) {
		t.Errorf("emulator token for another email: err = %v, want ErrNotInvited", err)
	}
	if _, err := svc.Me(context.Background(), authtest.Signed(authtest.Claims("friend@example.com", now))); err == nil {
		t.Error("signed token accepted in emulator mode")
	}
}

func TestNewMeService_GivenAnUnreachableFirestoreEmulator_ThenInvitesUnavailable(t *testing.T) {
	cfg := &config.Config{
		Auth:      config.AuthConfig{ProjectID: authtest.ProjectID, EmulatorHost: "localhost:9099"},
		Firestore: config.FirestoreConfig{EmulatorHost: "127.0.0.1:1"},
	}
	store, err := newInviteStore(cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	svc, err := newMeService(cfg, slog.New(slog.DiscardHandler), store, func() time.Time { return meNow })
	if err != nil {
		t.Fatal(err)
	}
	// Google's client tries an unreachable server again until the deadline.
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := svc.Me(ctx, authtest.Unsigned(authtest.Claims("friend@example.com", meNow))); !errors.Is(err, auth.ErrInvitesUnavailable) {
		t.Errorf("err = %v, want ErrInvitesUnavailable", err)
	}
}
