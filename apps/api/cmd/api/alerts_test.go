package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

const defaultChoices = `{"daily":{"email":true,"phone":false},"danger":{"email":false,"phone":true,"level":4},` +
	`"avalancheWarning":{"email":false,"phone":true},"newForecast":{"email":false,"phone":false},` +
	`"snow":{"email":false,"phone":false,"inches":6},"weatherWarning":{"email":false,"phone":false},` +
	`"newVideo":{"email":true,"phone":false},"forecastAfterEmail":{"email":true,"phone":false}}`

func saveArea(t *testing.T, app *App, uid, name string) string {
	t.Helper()
	w := areasRequest(app, http.MethodPost, "/areas", tokenFor(uid), fmt.Sprintf(`{"name":%q,"latitude":39.1,"longitude":-107.6}`, name))
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	return decodeArea(t, w).ID
}

// readChoices is what GET /areas/alert-choices answers the user.
func readChoices(t *testing.T, app *App, uid string) string {
	t.Helper()
	w := areasRequest(app, http.MethodGet, "/areas/alert-choices", tokenFor(uid), "")
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("read: %d %s, Cache-Control %q", w.Code, w.Body, w.Header().Get("Cache-Control"))
	}
	return w.Body.String()
}

func wantJSON(t *testing.T, got, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Fatalf("body %s: %v", got, err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("want %s: %v", want, err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func entry(id, choices string) string { return `{"areaId":"` + id + `","choices":` + choices + `}` }

func TestGetAlertChoices_GivenNoneSaved_ThenTheDefaultsForEachOfTheCallersAreas(t *testing.T) {
	app, _ := newAreasTestApp(t)
	wantJSON(t, readChoices(t, app, "uid-1"), `{"areas":[]}`)
	first, second := saveArea(t, app, "uid-1", "first"), saveArea(t, app, "uid-1", "second")
	saveArea(t, app, "uid-2", "theirs")
	wantJSON(t, readChoices(t, app, "uid-1"), `{"areas":[`+entry(first, defaultChoices)+`,`+entry(second, defaultChoices)+`]}`)
}

func TestPutAlertChoices_GivenOneArea_ThenALaterReadHasThemAndNoOtherAreaChanges(t *testing.T) {
	app, _ := newAreasTestApp(t)
	first, second := saveArea(t, app, "uid-1", "first"), saveArea(t, app, "uid-1", "second")
	theirs := saveArea(t, app, "uid-2", "theirs")
	const chosen = `{"daily":{"email":false,"phone":true},"danger":{"email":true,"phone":true,"level":3},` +
		`"avalancheWarning":{"email":true,"phone":false},"newForecast":{"email":true,"phone":false},` +
		`"snow":{"email":true,"phone":true,"inches":12},"weatherWarning":{"email":false,"phone":true},` +
		`"newVideo":{"email":false,"phone":true},"forecastAfterEmail":{"email":false,"phone":true}}`

	w := areasRequest(app, http.MethodPut, "/areas/"+first+"/alert-choices", tokenFor("uid-1"), `{"choices":`+chosen+`}`)
	if w.Code != http.StatusOK {
		t.Fatalf("put: %d %s", w.Code, w.Body)
	}
	wantJSON(t, w.Body.String(), entry(first, chosen))
	wantJSON(t, readChoices(t, app, "uid-1"), `{"areas":[`+entry(first, chosen)+`,`+entry(second, defaultChoices)+`]}`)
	wantJSON(t, readChoices(t, app, "uid-2"), `{"areas":[`+entry(theirs, defaultChoices)+`]}`)

	// A second set replaces the first: what it leaves out is the default again.
	w = areasRequest(app, http.MethodPut, "/areas/"+first+"/alert-choices", tokenFor("uid-1"), `{"choices":{"danger":{"level":5}}}`)
	if w.Code != http.StatusOK {
		t.Fatalf("second put: %d %s", w.Code, w.Body)
	}
	wantJSON(t, w.Body.String(), entry(first, strings.Replace(defaultChoices, `"level":4`, `"level":5`, 1)))
}

func TestPutAllAlertChoices_GivenSeveralAreas_ThenEveryOneOfTheCallersHasThem(t *testing.T) {
	app, _ := newAreasTestApp(t)
	first, second := saveArea(t, app, "uid-1", "first"), saveArea(t, app, "uid-1", "second")
	theirs := saveArea(t, app, "uid-2", "theirs")
	areasRequest(app, http.MethodPut, "/areas/"+first+"/alert-choices", tokenFor("uid-1"), `{"choices":{"danger":{"level":5}}}`)

	w := areasRequest(app, http.MethodPut, "/areas/alert-choices", tokenFor("uid-1"), `{"choices":{"snow":{"inches":36}}}`)
	if w.Code != http.StatusOK {
		t.Fatalf("put: %d %s", w.Code, w.Body)
	}
	chosen := strings.Replace(defaultChoices, `"inches":6`, `"inches":36`, 1)
	want := `{"areas":[` + entry(first, chosen) + `,` + entry(second, chosen) + `]}`
	wantJSON(t, w.Body.String(), want)
	wantJSON(t, readChoices(t, app, "uid-1"), want)
	wantJSON(t, readChoices(t, app, "uid-2"), `{"areas":[`+entry(theirs, defaultChoices)+`]}`)
}

func TestPutAlertChoices_GivenSomethingNotAllowed_Then400AndNothingSaved(t *testing.T) {
	app, _ := newAreasTestApp(t)
	id := saveArea(t, app, "uid-1", "Mesa")
	for body, code := range map[string]string{
		`{"choices":{"daily":{"email":false},"danger":{"level":2}}}`:       errorCodeInvalidAlertLevel,
		`{"choices":{"daily":{"email":false},"danger":{"level":6}}}`:       errorCodeInvalidAlertLevel,
		`{"choices":{"snow":{"level":4}}}`:                                 errorCodeInvalidAlertLevel,
		`{"choices":{"daily":{"email":false},"snow":{"inches":0}}}`:        errorCodeInvalidAlertInches,
		`{"choices":{"daily":{"email":false},"snow":{"inches":37}}}`:       errorCodeInvalidAlertInches,
		`{"choices":{"daily":{"email":false},"earthquake":{}}}`:            errorCodeInvalidAlertType,
		`{"choices":{"danger":{"level":3.5}}}`:                             errorCodeInvalidRequest,
		`{"choices":{"danger":{"levels":3}}}`:                              errorCodeInvalidRequest,
		`{"choices":{"daily":{"email":"no"}}}`:                             errorCodeInvalidRequest,
		`{"daily":{"email":false}}`:                                        errorCodeInvalidRequest,
		`{"choices":null}`:                                                 errorCodeInvalidRequest,
		`{}`:                                                               errorCodeInvalidRequest,
		`not json`:                                                         errorCodeInvalidRequest,
		`{"choices":{"` + strings.Repeat("a", maxAreaBodyBytes) + `":{}}}`: errorCodeInvalidRequest,
	} {
		for _, path := range []string{"/areas/" + id + "/alert-choices", "/areas/alert-choices"} {
			w := areasRequest(app, http.MethodPut, path, tokenFor("uid-1"), body)
			if w.Code != http.StatusBadRequest || errorCode(t, w) != code {
				t.Errorf("%s %.80s: got %d %s, want 400 %s", path, body, w.Code, w.Body, code)
			}
		}
	}
	wantJSON(t, readChoices(t, app, "uid-1"), `{"areas":[`+entry(id, defaultChoices)+`]}`)
}

func TestPutAlertChoices_GivenAnotherUsersOrAMissingArea_Then404(t *testing.T) {
	app, _ := newAreasTestApp(t)
	theirs := saveArea(t, app, "uid-2", "theirs")
	for _, id := range []string{theirs, "AAAAAAAAAAAAAAAAAAAA", "x"} {
		w := areasRequest(app, http.MethodPut, "/areas/"+id+"/alert-choices", tokenFor("uid-1"), `{"choices":{"daily":{"email":false}}}`)
		if w.Code != http.StatusNotFound || errorCode(t, w) != errorCodeAreaNotFound {
			t.Errorf("%s: got %d %s", id, w.Code, w.Body)
		}
	}
	wantJSON(t, readChoices(t, app, "uid-2"), `{"areas":[`+entry(theirs, defaultChoices)+`]}`)
}

func TestDeleteArea_GivenAlertChoices_ThenTheyAreGone(t *testing.T) {
	app, _ := newAreasTestApp(t)
	id := saveArea(t, app, "uid-1", "Mesa")
	path := "/areas/" + id + "/alert-choices"
	areasRequest(app, http.MethodPut, path, tokenFor("uid-1"), `{"choices":{"daily":{"email":false}}}`)
	if w := areasRequest(app, http.MethodDelete, "/areas/"+id, tokenFor("uid-1"), ""); w.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	wantJSON(t, readChoices(t, app, "uid-1"), `{"areas":[]}`)
	if w := areasRequest(app, http.MethodPut, path, tokenFor("uid-1"), `{"choices":{}}`); w.Code != http.StatusNotFound {
		t.Errorf("set after the delete: %d %s", w.Code, w.Body)
	}
	again := saveArea(t, app, "uid-1", "Mesa")
	wantJSON(t, readChoices(t, app, "uid-1"), `{"areas":[`+entry(again, defaultChoices)+`]}`)
}

func TestAlertChoices_GivenNoTokenOrAFailingStore_Then401Or503(t *testing.T) {
	app, store := newAreasTestApp(t)
	requests := []struct{ method, path, body string }{
		{http.MethodGet, "/areas/alert-choices", ""},
		{http.MethodPut, "/areas/alert-choices", `{"choices":{}}`},
		{http.MethodPut, "/areas/AAAAAAAAAAAAAAAAAAAA/alert-choices", `{"choices":{}}`},
	}
	check := func(w *httptest.ResponseRecorder, request string, status int, code string) {
		t.Helper()
		if w.Code != status || errorCode(t, w) != code {
			t.Errorf("%s: got %d %s, want %d %s", request, w.Code, w.Body, status, code)
		}
	}
	store.Err = errors.New("firestore answered 500")
	for _, r := range requests {
		check(areasRequest(app, r.method, r.path, "", r.body), r.method+" "+r.path, http.StatusUnauthorized, "unauthenticated")
		check(areasRequest(app, r.method, r.path, tokenFor("uid-1"), r.body), r.method+" "+r.path, http.StatusServiceUnavailable, errorCodeAreasDown)
	}
}
