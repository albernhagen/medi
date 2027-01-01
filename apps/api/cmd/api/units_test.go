package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"medi/internal/areas"
	"medi/internal/areas/areastest"
	"medi/internal/timezone"
	"medi/internal/units"
	"medi/internal/units/unitstest"
)

// newUnitsTestApp is an app whose units come from the two stores and the real time zone lookup, and its log.
func newUnitsTestApp(t *testing.T) (*App, *unitstest.Store, *areastest.Store, *bytes.Buffer) {
	t.Helper()
	zones, err := timezone.NewService()
	if err != nil {
		t.Fatal(err)
	}
	app, saved := newAreasTestApp(t)
	choices, log := unitstest.NewStore(), &bytes.Buffer{}
	app.unitsService = units.NewService(choices, areaZones{store: saved, timezones: zones})
	app.logger = slog.New(slog.NewTextHandler(log, nil))
	return app, choices, saved, log
}

// unitsOf is GET /me's units for the user, which must answer 200.
func unitsOf(t *testing.T, app *App, uid string) string {
	t.Helper()
	w := areasRequest(app, http.MethodGet, "/me", tokenFor(uid), "")
	var me MeResponse
	if err := json.Unmarshal(w.Body.Bytes(), &me); err != nil || w.Code != http.StatusOK || me.UID != uid || me.Email != "friend@example.com" {
		t.Fatalf("GET /me: %d %s, %v", w.Code, w.Body, err)
	}
	return me.Units
}

var (
	rogersPass = areas.Area{ID: "a", Latitude: 51.3, Longitude: -117.52}
	whistler   = areas.Area{ID: "b", Latitude: 50.06, Longitude: -122.95}
	vailPoint  = areas.Area{ID: "c", Latitude: 39.53, Longitude: -106.21}
	pacific    = areas.Area{ID: "d", Latitude: 91, Longitude: 200}
)

func savedAreas(list ...areas.Area) map[string]areas.Area {
	out := map[string]areas.Area{}
	for _, a := range list {
		out[a.ID] = a
	}
	return out
}

func TestGetMe_GivenNoChoice_ThenMetricOnlyWhenEverySavedAreaIsInCanada(t *testing.T) {
	for name, tc := range map[string]struct {
		areas []areas.Area
		want  string
	}{
		"no areas":             {nil, "imperial"},
		"all in Canada":        {[]areas.Area{rogersPass, whistler}, "metric"},
		"one in the US":        {[]areas.Area{rogersPass, vailPoint}, "imperial"},
		"a point with no zone": {[]areas.Area{rogersPass, pacific}, "imperial"},
	} {
		t.Run(name, func(t *testing.T) {
			app, _, saved, _ := newUnitsTestApp(t)
			saved.Users["uid-1"] = savedAreas(tc.areas...)
			if got := unitsOf(t, app, "uid-1"); got != tc.want {
				t.Errorf("units = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPutMeUnits_GivenAChoice_ThenItIsTheCallersOwnAndWinsOverTheAreas(t *testing.T) {
	app, choices, saved, _ := newUnitsTestApp(t)
	saved.Users["uid-1"], saved.Users["uid-2"] = savedAreas(whistler), savedAreas(whistler)
	for _, want := range []string{"imperial", "metric", "imperial"} {
		w := areasRequest(app, http.MethodPut, "/me/units", tokenFor("uid-1"), `{"units":"`+want+`"}`)
		if w.Code != http.StatusOK || w.Body.String() != `{"units":"`+want+`"}` || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("PUT %s: %d %s", want, w.Code, w.Body)
		}
		if got := unitsOf(t, app, "uid-1"); got != want {
			t.Errorf("units = %q, want %q", got, want)
		}
	}
	if got := unitsOf(t, app, "uid-2"); got != "metric" || len(choices.Choices) != 1 {
		t.Errorf("another person's units = %q; choices = %v", got, choices.Choices)
	}
}

func TestPutMeUnits_GivenAnythingElse_Then400AndNothingChanges(t *testing.T) {
	app, choices, _, _ := newUnitsTestApp(t)
	choices.Choices["uid-1"] = units.Metric
	for body, code := range map[string]string{
		`{"units":"Imperial"}`: "invalid_units",
		`{"units":""}`:         "invalid_units",
		`{"units":null}`:       "invalid_units",
		`{}`:                   "invalid_units",
		`{"units":1}`:          "invalid_request",
		`"imperial"`:           "invalid_request",
		`imperial`:             "invalid_request",
		`{"units":"imperial","x":"` + strings.Repeat("x", maxAreaBodyBytes) + `"}`: "invalid_request",
	} {
		w := areasRequest(app, http.MethodPut, "/me/units", tokenFor("uid-1"), body)
		if w.Code != http.StatusBadRequest || errorCode(t, w) != code {
			t.Errorf("%.40s: %d %s, want 400 %s", body, w.Code, w.Body, code)
		}
	}
	if len(choices.Choices) != 1 || choices.Choices["uid-1"] != units.Metric {
		t.Errorf("choices = %v", choices.Choices)
	}
}

func TestPutMeUnits_GivenTheStoreFails_Then503(t *testing.T) {
	app, choices, _, log := newUnitsTestApp(t)
	choices.Err = errors.New("firestore answered 503")
	w := areasRequest(app, http.MethodPut, "/me/units", tokenFor("uid-1"), `{"units":"metric"}`)
	if w.Code != http.StatusServiceUnavailable || errorCode(t, w) != "units_unavailable" || strings.Contains(w.Body.String(), "metric") {
		t.Errorf("%d %s, want 503 units_unavailable", w.Code, w.Body)
	}
	if !strings.Contains(log.String(), "firestore answered 503") || strings.Contains(log.String(), "friend@example.com") {
		t.Errorf("log = %s", log)
	}
}

func TestPutMeUnits_GivenAUserIDThatCantBeADocument_Then403(t *testing.T) {
	app, choices, _, _ := newUnitsTestApp(t)
	choices.Err = units.ErrInvalidUser
	if w := areasRequest(app, http.MethodPut, "/me/units", tokenFor("uid-1"), `{"units":"metric"}`); w.Code != http.StatusForbidden || errorCode(t, w) != "invalid_user" {
		t.Errorf("%d %s, want 403 invalid_user", w.Code, w.Body)
	}
}

func TestGetMe_GivenTheChoiceOrTheAreasCantBeRead_Then200WithInchesAndALogWithoutTheEmail(t *testing.T) {
	for name, fail := range map[string]func(*unitstest.Store, *areastest.Store){
		"the choice": func(choices *unitstest.Store, _ *areastest.Store) { choices.Err = errors.New("firestore answered 500") },
		"the areas":  func(_ *unitstest.Store, saved *areastest.Store) { saved.Err = errors.New("firestore answered 500") },
	} {
		t.Run(name, func(t *testing.T) {
			app, choices, saved, log := newUnitsTestApp(t)
			saved.Users["uid-1"] = savedAreas(whistler)
			fail(choices, saved)
			if got := unitsOf(t, app, "uid-1"); got != "imperial" {
				t.Errorf("units = %q, want imperial", got)
			}
			if !strings.Contains(log.String(), "firestore answered 500") || strings.Contains(log.String(), "friend@example.com") {
				t.Errorf("log = %s", log)
			}
		})
	}
}
