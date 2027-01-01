package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"medi/internal/modelnotes"
	"medi/internal/modelnotes/modelnotestest"
	"medi/internal/timezone"
	"medi/internal/weather"
)

// newNotesTestApp is an app with the real notes service over in-memory stores, in which uid-1 has the area
// "c" in Colorado, and its log. It is 11 PM on December 29 in Colorado.
func newNotesTestApp(t *testing.T) (*App, *modelnotestest.Store, *bytes.Buffer) {
	t.Helper()
	zones, err := timezone.NewService()
	if err != nil {
		t.Fatal(err)
	}
	app, saved := newAreasTestApp(t)
	saved.Users["uid-1"] = savedAreas(vailPoint)
	notes, log := modelnotestest.NewStore(), &bytes.Buffer{}
	now := time.Date(2026, 12, 30, 6, 0, 0, 0, time.UTC)
	app.modelNotesService = modelnotes.NewService(notes, noteAreas{store: saved, timezones: zones}, forecastModelIDs(), func() time.Time { return now })
	app.logger = slog.New(slog.NewTextHandler(log, nil))
	return app, notes, log
}

const notesPath = "/areas/c/model-notes"

func noteBody(model, date, text string) string {
	raw, _ := json.Marshal(AddModelNoteRequest{Model: model, Date: date, Text: text})
	return string(raw)
}

func TestModelNotes_GivenANoteIsAddedThenDeleted_ThenTheListFollows(t *testing.T) {
	app, _, _ := newNotesTestApp(t)
	w := areasRequest(app, http.MethodPost, notesPath, tokenFor("uid-1"), noteBody("EcmwIfs", "2026-12-29", " Ran <b>low</b> "))
	var added ModelNoteResponse
	if err := json.Unmarshal(w.Body.Bytes(), &added); err != nil || w.Code != http.StatusCreated {
		t.Fatalf("POST: %d %s, %v", w.Code, w.Body, err)
	}
	if added.ID == "" || added.Model != "EcmwIfs" || added.ModelName != "ECMWF" || added.Date != "2026-12-29" || added.Text != "Ran <b>low</b>" {
		t.Errorf("note = %+v", added)
	}
	list := func() ModelNotesResponse {
		t.Helper()
		w := areasRequest(app, http.MethodGet, notesPath, tokenFor("uid-1"), "")
		var body ModelNotesResponse
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("GET: %d %s, %v", w.Code, w.Body, err)
		}
		return body
	}
	got := list()
	if !reflect.DeepEqual(got.Notes, []ModelNoteResponse{added}) || got.TimeZone != "America/Denver" || len(got.Models) != len(weather.AllModels) ||
		got.Models[1] != (NoteModel{ID: "EcmwIfs", Name: "ECMWF"}) {
		t.Errorf("list = %+v", got)
	}
	if w := areasRequest(app, http.MethodDelete, notesPath+"/"+added.ID, tokenFor("uid-1"), ""); w.Code != http.StatusNoContent {
		t.Fatalf("DELETE: %d %s", w.Code, w.Body)
	}
	if got := list(); got.Notes == nil || len(got.Notes) != 0 {
		t.Errorf("after the delete: %+v", got.Notes)
	}
}

func TestPostModelNote_GivenABadNote_Then400WithACodeAndNothingStored(t *testing.T) {
	app, notes, _ := newNotesTestApp(t)
	for name, tc := range map[string]struct{ body, code string }{
		"no text":           {noteBody("EcmwIfs", "2026-12-29", " \n "), "invalid_text"},
		"501 characters":    {noteBody("EcmwIfs", "2026-12-29", strings.Repeat("é", 501)), "invalid_text"},
		"20,000 characters": {noteBody("EcmwIfs", "2026-12-29", strings.Repeat("a", 20_000)), "invalid_text"},
		"another model":     {noteBody("ECMWF", "2026-12-29", "x"), "invalid_model"},
		"no such day":       {noteBody("EcmwIfs", "2026-02-30", "x"), "invalid_date"},
		"tomorrow there":    {noteBody("EcmwIfs", "2026-12-30", "x"), "future_date"},
		"not JSON":          {"x", "invalid_request"},
		"a number as text":  {`{"model":"EcmwIfs","date":"2026-12-29","text":1}`, "invalid_request"},
	} {
		w := areasRequest(app, http.MethodPost, notesPath, tokenFor("uid-1"), tc.body)
		if w.Code != http.StatusBadRequest || errorCode(t, w) != tc.code {
			t.Errorf("%s: %d %s, want 400 %s", name, w.Code, w.Body, tc.code)
		}
	}
	if len(notes.Notes) != 0 {
		t.Errorf("stored %v", notes.Notes)
	}
}

func TestPostModelNote_Given100Notes_Then409AndNothingStored(t *testing.T) {
	app, notes, _ := newNotesTestApp(t)
	key := [2]string{"uid-1", "c"}
	notes.Notes[key] = make([]modelnotes.Note, 100)
	w := areasRequest(app, http.MethodPost, notesPath, tokenFor("uid-1"), noteBody("EcmwIfs", "2026-12-29", "x"))
	if w.Code != http.StatusConflict || errorCode(t, w) != "note_limit" || len(notes.Notes[key]) != 100 {
		t.Errorf("%d %s, %d notes", w.Code, w.Body, len(notes.Notes[key]))
	}
}

func TestModelNotes_GivenAnotherUsersOrAMissingArea_Then404AndNothingChanges(t *testing.T) {
	app, notes, _ := newNotesTestApp(t)
	key := [2]string{"uid-1", "c"}
	notes.Notes[key] = []modelnotes.Note{{ID: "n1", Model: "EcmwIfs", Date: "2026-12-29", Text: "mine"}}
	for _, who := range []struct{ uid, area string }{{"uid-2", "c"}, {"uid-1", "nope"}} {
		path := "/areas/" + who.area + "/model-notes"
		for _, ask := range []struct{ method, path, body string }{
			{http.MethodGet, path, ""}, {http.MethodPost, path, noteBody("EcmwIfs", "2026-12-29", "x")}, {http.MethodDelete, path + "/n1", ""},
		} {
			w := areasRequest(app, ask.method, ask.path, tokenFor(who.uid), ask.body)
			if w.Code != http.StatusNotFound || errorCode(t, w) != "not_found" || strings.Contains(w.Body.String(), "mine") {
				t.Errorf("%s %s as %s: %d %s", ask.method, ask.path, who.uid, w.Code, w.Body)
			}
		}
	}
	if len(notes.Notes) != 1 || len(notes.Notes[key]) != 1 {
		t.Errorf("notes = %v", notes.Notes)
	}
}

func TestModelNotes_GivenNoSignIn_Then401(t *testing.T) {
	app, notes, _ := newNotesTestApp(t)
	for _, ask := range []struct{ method, path string }{{http.MethodGet, notesPath}, {http.MethodPost, notesPath}, {http.MethodDelete, notesPath + "/n1"}} {
		if w := areasRequest(app, ask.method, ask.path, "", noteBody("EcmwIfs", "2026-12-29", "x")); w.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d %s", ask.method, w.Code, w.Body)
		}
	}
	if len(notes.Notes) != 0 {
		t.Errorf("stored %v", notes.Notes)
	}
}

func TestModelNotes_GivenTheStoreFails_Then503AndTheLogNeverHoldsTheText(t *testing.T) {
	app, notes, log := newNotesTestApp(t)
	// Bad notes are refused first, so their text has had every chance to be logged too.
	for _, text := range []string{"secret words", "secret words" + strings.Repeat("x", 20_000)} {
		areasRequest(app, http.MethodPost, notesPath, tokenFor("uid-1"), noteBody("nope", "2026-12-29", text))
	}
	notes.Err = errors.New("firestore answered 500")
	for _, ask := range []struct{ method, path string }{{http.MethodGet, notesPath}, {http.MethodPost, notesPath}, {http.MethodDelete, notesPath + "/n1"}} {
		w := areasRequest(app, ask.method, ask.path, tokenFor("uid-1"), noteBody("EcmwIfs", "2026-12-29", "secret words"))
		if w.Code != http.StatusServiceUnavailable || errorCode(t, w) != "notes_unavailable" {
			t.Errorf("%s: %d %s", ask.method, w.Code, w.Body)
		}
	}
	if got := log.String(); !strings.Contains(got, "firestore answered 500") || strings.Contains(got, "secret") {
		t.Errorf("log = %s", got)
	}
}

func TestListModelNotes_GivenAModelTheForecastDropped_ThenItsIDIsItsName(t *testing.T) {
	app, notes, _ := newNotesTestApp(t)
	notes.Notes[[2]string{"uid-1", "c"}] = []modelnotes.Note{{ID: "n1", Model: "OldModel", Date: "2025-12-29", Text: "x"}}
	w := areasRequest(app, http.MethodGet, notesPath, tokenFor("uid-1"), "")
	if want := fmt.Sprintf(`"modelName":%q`, "OldModel"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), want) {
		t.Errorf("%d %s, want %s", w.Code, w.Body, want)
	}
}
