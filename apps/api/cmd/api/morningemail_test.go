package main

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"medi/internal/morningemail"
	"medi/internal/morningemail/morningemailtest"
)

const (
	morningEmailPath    = "/me/morning-email"
	defaultMorningEmail = `{"sendAt":"06:00","timeZone":"America/Denver","waitUntil":"06:00"}`
	savedMorningEmail   = `{"sendAt":"05:30","timeZone":"Europe/Zurich","waitUntil":"07:00"}`
)

func newMorningEmailTestApp(t *testing.T) (*App, *morningemailtest.Store, *bytes.Buffer) {
	t.Helper()
	app, _ := newAreasTestApp(t)
	store, log := morningemailtest.NewStore(), &bytes.Buffer{}
	app.morningEmailService = morningemail.NewService(store)
	app.logger = slog.New(slog.NewTextHandler(log, nil))
	return app, store, log
}

func TestMorningEmail_GivenSettingsAreSaved_ThenTheyAreTheCallersOwn(t *testing.T) {
	app, _, _ := newMorningEmailTestApp(t)
	if w := areasRequest(app, http.MethodGet, morningEmailPath, tokenFor("uid-1"), ""); w.Code != http.StatusOK || w.Body.String() != defaultMorningEmail {
		t.Fatalf("nothing saved: %d %s", w.Code, w.Body)
	}
	w := areasRequest(app, http.MethodPut, morningEmailPath, tokenFor("uid-1"), savedMorningEmail)
	if w.Code != http.StatusOK || w.Body.String() != savedMorningEmail || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("PUT: %d %s", w.Code, w.Body)
	}
	for uid, want := range map[string]string{"uid-1": savedMorningEmail, "uid-2": defaultMorningEmail} {
		if w := areasRequest(app, http.MethodGet, morningEmailPath, tokenFor(uid), ""); w.Code != http.StatusOK || w.Body.String() != want {
			t.Errorf("%s: %d %s, want %s", uid, w.Code, w.Body, want)
		}
	}
	w = areasRequest(app, http.MethodPut, morningEmailPath, tokenFor("uid-1"), `{"sendAt":"08:00","timeZone":"America/Denver"}`)
	if want := `{"sendAt":"08:00","timeZone":"America/Denver","waitUntil":"08:00"}`; w.Code != http.StatusOK || w.Body.String() != want {
		t.Errorf("no waitUntil: %d %s, want %s", w.Code, w.Body, want)
	}
}

func TestPutMorningEmail_GivenSettingsOutOfRange_Then400AndNothingChanges(t *testing.T) {
	app, store, _ := newMorningEmailTestApp(t)
	before := morningemail.Default()
	store.Saved["uid-1"] = before
	for body, code := range map[string]string{
		`{"sendAt":"03:45","timeZone":"America/Denver","waitUntil":"03:45"}`: "invalid_morning_email",
		`{"sendAt":"10:15","timeZone":"America/Denver","waitUntil":"10:15"}`: "invalid_morning_email",
		`{"sendAt":"06:10","timeZone":"America/Denver","waitUntil":"06:10"}`: "invalid_morning_email",
		`{"sendAt":"06:00","timeZone":"America/Denver","waitUntil":"05:45"}`: "invalid_morning_email",
		`{"sendAt":"06:00","timeZone":"Mars/Olympus","waitUntil":"06:00"}`:   "invalid_morning_email",
		`{}`: "invalid_morning_email",
		`{"sendAt":6,"timeZone":"America/Denver"}`: "invalid_request",
		`06:00`: "invalid_request",
		`{"sendAt":"05:00","timeZone":"America/Denver","x":"` + strings.Repeat("x", maxAreaBodyBytes) + `"}`: "invalid_request",
	} {
		w := areasRequest(app, http.MethodPut, morningEmailPath, tokenFor("uid-1"), body)
		if w.Code != http.StatusBadRequest || errorCode(t, w) != code {
			t.Errorf("%.70s: %d %s, want 400 %s", body, w.Code, w.Body, code)
		}
	}
	if len(store.Saved) != 1 || store.Saved["uid-1"] != before {
		t.Errorf("saved = %v", store.Saved)
	}
}

func TestMorningEmail_GivenTheStoreFails_ThenTheStatusSaysWhoseFaultItIs(t *testing.T) {
	app, store, log := newMorningEmailTestApp(t)
	for err, want := range map[error]struct {
		status int
		code   string
	}{
		errors.New("firestore answered 503"): {http.StatusServiceUnavailable, "morning_email_unavailable"},
		morningemail.ErrInvalidUser:          {http.StatusForbidden, "invalid_user"},
	} {
		store.Err = err
		for _, method := range []string{http.MethodGet, http.MethodPut} {
			if w := areasRequest(app, method, morningEmailPath, tokenFor("uid-1"), savedMorningEmail); w.Code != want.status || errorCode(t, w) != want.code {
				t.Errorf("%s with %v: %d %s, want %d %s", method, err, w.Code, w.Body, want.status, want.code)
			}
		}
	}
	if !strings.Contains(log.String(), "firestore answered 503") || strings.Contains(log.String(), "friend@example.com") {
		t.Errorf("log = %s", log)
	}
}

func TestGetMorningEmail_GivenStoredSettingsItCantRead_ThenTheDefaultsAndALog(t *testing.T) {
	app, store, log := newMorningEmailTestApp(t)
	store.Err = morningemail.ErrStored
	if w := areasRequest(app, http.MethodGet, morningEmailPath, tokenFor("uid-1"), ""); w.Code != http.StatusOK || w.Body.String() != defaultMorningEmail {
		t.Errorf("%d %s, want the defaults", w.Code, w.Body)
	}
	if !strings.Contains(log.String(), "answering the defaults") {
		t.Errorf("log = %s", log)
	}
}
