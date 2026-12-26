package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medi/internal/areas"
	"medi/internal/areas/areastest"
	"medi/internal/auth/authtest"
	"medi/internal/location"
	"medi/internal/types"
)

// areasLocator answers like the location service: out-of-range coordinates, not covered east of
// -50° longitude, else a point named "Grand Mesa".
type areasLocator struct{}

func (areasLocator) GetForecastPoint(lat, lon float64) (*types.ForecastPoint, error) {
	switch {
	case lat < -90 || lat > 90:
		return nil, location.ErrInvalidLatitude
	case lon < -180 || lon > 180:
		return nil, location.ErrInvalidLongitude
	case lon > -50:
		return nil, location.ErrNotCovered
	}
	return &types.ForecastPoint{Location: types.LocationInfo{Name: "Grand Mesa"}}, nil
}

func newAreasTestApp(t *testing.T) (*App, *areastest.Store) {
	t.Helper()
	app := newMeTestAppWithInvites(t, authtest.Keys{}, authtest.NewInvites("friend@example.com", "other@example.com"))
	store := areastest.NewStore()
	now := meNow
	app.areasService = areas.NewService(store, areaLocator{locations: areasLocator{}}, func() time.Time { now = now.Add(time.Second); return now })
	return app, store
}

// tokenFor is a valid token for the user ID, with an invited email.
func tokenFor(uid string) string {
	return "Bearer " + authtest.Signed(claims("friend@example.com", func(c map[string]any) { c["sub"] = uid }))
}

func areasRequest(app *App, method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, req)
	return w
}

func decodeArea(t *testing.T, w *httptest.ResponseRecorder) AreaResponse {
	t.Helper()
	var a AreaResponse
	if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil {
		t.Fatalf("body %s: %v", w.Body, err)
	}
	return a
}

func errorCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var e ErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil {
		t.Fatalf("body %s: %v", w.Body, err)
	}
	return e.Code
}

func TestPostAreas_GivenANameAndAValidPoint_Then201AndSavedUnderTheTokensUser(t *testing.T) {
	app, store := newAreasTestApp(t)
	w := areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-1"),
		`{"name":" Mesa Lakes ","latitude":39.11539,"longitude":-107.6584,"userId":"uid-2"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	a := decodeArea(t, w)
	if a.ID == "" || a.Name != "Mesa Lakes" || a.PlaceName != "Grand Mesa" || a.Latitude != 39.11539 || a.Longitude != -107.6584 || a.CreatedAt.IsZero() {
		t.Errorf("area = %+v", a)
	}
	if _, ok := store.Users["uid-1"][a.ID]; !ok || len(store.Users["uid-2"]) != 0 {
		t.Errorf("saved under the wrong user: %+v", store.Users)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", w.Header().Get("Cache-Control"))
	}
}

func TestGetAreas_GivenTwoUsersAreas_ThenOnlyTheCallersOldestFirst(t *testing.T) {
	app, _ := newAreasTestApp(t)
	for _, name := range []string{"first", "second", "third"} {
		if w := areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-1"), fmt.Sprintf(`{"name":%q,"latitude":39,"longitude":-107}`, name)); w.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", w.Code, w.Body)
		}
	}
	areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-2"), `{"name":"theirs","latitude":39,"longitude":-107}`)

	w := areasRequest(app, http.MethodGet, "/areas", tokenFor("uid-1"), "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	var body AreasResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, a := range body.Areas {
		names = append(names, a.Name)
	}
	if strings.Join(names, ",") != "first,second,third" {
		t.Errorf("names = %v", names)
	}
}

func TestGetAreas_GivenNoAreas_ThenAnEmptyList(t *testing.T) {
	app, _ := newAreasTestApp(t)
	w := areasRequest(app, http.MethodGet, "/areas", tokenFor("uid-1"), "")
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"areas":[]}` {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
}

func TestPatchAndDeleteAreas_GivenAnotherUsersArea_Then404(t *testing.T) {
	app, store := newAreasTestApp(t)
	theirs := decodeArea(t, areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-2"), `{"name":"Theirs","latitude":39,"longitude":-107}`))
	for _, id := range []string{theirs.ID, "AAAAAAAAAAAAAAAAAAAA", "x"} {
		w := areasRequest(app, http.MethodPatch, "/areas/"+id, tokenFor("uid-1"), `{"name":"Mine now"}`)
		if w.Code != http.StatusNotFound || errorCode(t, w) != "not_found" {
			t.Errorf("patch %s: %d %s", id, w.Code, w.Body)
		}
		w = areasRequest(app, http.MethodDelete, "/areas/"+id, tokenFor("uid-1"), "")
		if w.Code != http.StatusNotFound || errorCode(t, w) != "not_found" {
			t.Errorf("delete %s: %d %s", id, w.Code, w.Body)
		}
	}
	if store.Users["uid-2"][theirs.ID].Name != "Theirs" {
		t.Error("another user's area changed")
	}
}

func TestPatchAndDeleteAreas_GivenTheOwner_ThenRenamedThenDeleted(t *testing.T) {
	app, store := newAreasTestApp(t)
	mine := decodeArea(t, areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-1"), `{"name":"Old","latitude":39,"longitude":-107}`))
	w := areasRequest(app, http.MethodPatch, "/areas/"+mine.ID, tokenFor("uid-1"), `{"name":"New","latitude":10}`)
	if w.Code != http.StatusOK {
		t.Fatalf("patch: %d %s", w.Code, w.Body)
	}
	if got := decodeArea(t, w); got.Name != "New" || got.Latitude != 39 {
		t.Errorf("renamed = %+v", got)
	}
	if w := areasRequest(app, http.MethodDelete, "/areas/"+mine.ID, tokenFor("uid-1"), ""); w.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if len(store.Users["uid-1"]) != 0 {
		t.Error("area not deleted")
	}
}

func TestPostAreas_GivenABadNameOrPoint_Then400(t *testing.T) {
	app, _ := newAreasTestApp(t)
	for name, tc := range map[string]struct{ body, code string }{
		"empty name":          {`{"name":"","latitude":39,"longitude":-107}`, "invalid_name"},
		"blank name":          {`{"name":"   ","latitude":39,"longitude":-107}`, "invalid_name"},
		"no name":             {`{"latitude":39,"longitude":-107}`, "invalid_name"},
		"61 character name":   {`{"name":"` + strings.Repeat("a", 61) + `","latitude":39,"longitude":-107}`, "invalid_name"},
		"control character":   {`{"name":"a\u0007b","latitude":39,"longitude":-107}`, "invalid_name"},
		"latitude 91":         {`{"name":"x","latitude":91,"longitude":-107}`, "invalid_point"},
		"longitude -181":      {`{"name":"x","latitude":39,"longitude":-181}`, "invalid_point"},
		"no latitude":         {`{"name":"x","longitude":-107}`, "invalid_point"},
		"latitude a string":   {`{"name":"x","latitude":"39","longitude":-107}`, "invalid_request"},
		"not JSON":            {`name=x`, "invalid_request"},
		"body over the limit": {`{"name":"` + strings.Repeat("a", maxAreaBodyBytes) + `"}`, "invalid_request"},
	} {
		t.Run(name, func(t *testing.T) {
			w := areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-1"), tc.body)
			if w.Code != http.StatusBadRequest || errorCode(t, w) != tc.code {
				t.Errorf("got %d %s, want 400 %s", w.Code, w.Body, tc.code)
			}
		})
	}
}

func TestPatchAreas_GivenABadName_Then400(t *testing.T) {
	app, _ := newAreasTestApp(t)
	mine := decodeArea(t, areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-1"), `{"name":"Old","latitude":39,"longitude":-107}`))
	for _, body := range []string{`{"name":""}`, `{}`, `{"name":"` + strings.Repeat("b", 61) + `"}`} {
		w := areasRequest(app, http.MethodPatch, "/areas/"+mine.ID, tokenFor("uid-1"), body)
		if w.Code != http.StatusBadRequest || errorCode(t, w) != "invalid_name" {
			t.Errorf("%s: got %d %s", body, w.Code, w.Body)
		}
	}
}

func TestPostAreas_GivenAPointOutsideTheUSAndCanada_Then422NotCovered(t *testing.T) {
	app, store := newAreasTestApp(t)
	w := areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-1"), `{"name":"Chamonix","latitude":45.9,"longitude":6.9}`)
	if w.Code != http.StatusUnprocessableEntity || errorCode(t, w) != "not_covered" {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
	if len(store.Users["uid-1"]) != 0 {
		t.Error("saved anyway")
	}
}

func TestPostAreas_GivenTheUserHas25Areas_Then409AreaLimit(t *testing.T) {
	app, _ := newAreasTestApp(t)
	for i := range areas.MaxAreas {
		if w := areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-1"), fmt.Sprintf(`{"name":"Area %d","latitude":39,"longitude":-107}`, i)); w.Code != http.StatusCreated {
			t.Fatalf("create %d: %d %s", i, w.Code, w.Body)
		}
	}
	w := areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-1"), `{"name":"One more","latitude":39,"longitude":-107}`)
	if w.Code != http.StatusConflict || errorCode(t, w) != "area_limit" {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
}

func TestAreas_GivenNoValidToken_Then401(t *testing.T) {
	app, _ := newAreasTestApp(t)
	expired := "Bearer " + authtest.Signed(claims("friend@example.com", func(c map[string]any) { c["exp"] = meNow.Add(-time.Minute).Unix() }))
	for _, token := range []string{"", "Bearer nonsense", expired} {
		for _, r := range []struct{ method, path, body string }{
			{http.MethodGet, "/areas", ""},
			{http.MethodPost, "/areas", `{"name":"x","latitude":39,"longitude":-107}`},
			{http.MethodPatch, "/areas/AAAAAAAAAAAAAAAAAAAA", `{"name":"x"}`},
			{http.MethodDelete, "/areas/AAAAAAAAAAAAAAAAAAAA", ""},
		} {
			w := areasRequest(app, r.method, r.path, token, r.body)
			if w.Code != http.StatusUnauthorized || errorCode(t, w) != "unauthenticated" {
				t.Errorf("%s %s with %q: got %d %s", r.method, r.path, token, w.Code, w.Body)
			}
		}
	}
}

func TestAreas_GivenAUserIDWithASlash_Then403InvalidUser(t *testing.T) {
	app, store := newAreasTestApp(t)
	w := areasRequest(app, http.MethodPost, "/areas", tokenFor("a/b"), `{"name":"x","latitude":39,"longitude":-107}`)
	if w.Code != http.StatusForbidden || errorCode(t, w) != "invalid_user" {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
	if len(store.Users) != 0 {
		t.Errorf("saved: %+v", store.Users)
	}
}

func TestAreas_GivenTheStoreFails_Then503AreasUnavailable(t *testing.T) {
	app, store := newAreasTestApp(t)
	store.Err = errors.New("firestore answered 500")
	w := areasRequest(app, http.MethodGet, "/areas", tokenFor("uid-1"), "")
	if w.Code != http.StatusServiceUnavailable || errorCode(t, w) != "areas_unavailable" {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
}
