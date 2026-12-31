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
	"medi/internal/placeregistry"
	"medi/internal/placeregistry/placeregistrytest"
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
	return &types.ForecastPoint{Location: types.LocationInfo{Name: "Grand Mesa"}, Elevation: types.NewElevationFromFeet(10000)}, nil
}

func newAreasTestApp(t *testing.T) (*App, *areastest.Store) {
	t.Helper()
	app, store, _ := newAreasTestAppWithPlaces(t)
	return app, store
}

// newAreasTestAppWithPlaces wires the real place registry over an in-memory store, as app.go does.
func newAreasTestAppWithPlaces(t *testing.T) (*App, *areastest.Store, *placeregistrytest.Store) {
	t.Helper()
	app := newMeTestAppWithInvites(t, authtest.Keys{}, authtest.NewInvites("friend@example.com", "other@example.com"))
	store, placeStore := areastest.NewStore(), placeregistrytest.NewStore()
	now := meNow
	clock := func() time.Time { now = now.Add(time.Second); return now }
	registry := placeregistry.NewService(placeStore, clock)
	app.areasService = areas.NewService(store, registryPlaces{registry: registry}, areaLocator{locations: areasLocator{}}, clock)
	app.nearbyPlacesService = registry
	return app, store, placeStore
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

func TestPostAreas_GivenAPlaceID_Then201WithThePlacesNamePointAndElevation(t *testing.T) {
	app, store, places := newAreasTestAppWithPlaces(t)
	pass := places.Add(placeregistry.Place{Name: "Red Mountain Pass", Kind: "pass", Latitude: 37.8986, Longitude: -107.7123, ElevationFeet: 11018})
	w := areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-1"), `{"placeId":"`+pass.ID+`","name":"ignored","latitude":1,"longitude":1}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	a := decodeArea(t, w)
	if a.PlaceID != pass.ID || a.Name != "Red Mountain Pass" || a.Latitude != 37.8986 || a.Longitude != -107.7123 || a.ElevationFeet != 11018 {
		t.Errorf("area = %+v", a)
	}
	if len(places.Places) != 1 || len(store.Users["uid-1"]) != 1 {
		t.Errorf("places = %d, areas = %d", len(places.Places), len(store.Users["uid-1"]))
	}
}

func TestPostAreas_GivenNoPlaceID_ThenASharedPlaceNamedByTheLookupIsMadeAndLinked(t *testing.T) {
	app, _, places := newAreasTestAppWithPlaces(t)
	w := areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-1"), `{"name":"Mesa Lakes","kind":"lake","latitude":39.11539,"longitude":-107.6584}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	a := decodeArea(t, w)
	p, ok := places.Places[a.PlaceID]
	if !ok || a.Name != "Mesa Lakes" || p.Name != "Grand Mesa" || p.Kind != "lake" || p.Latitude != 39.11539 || p.Longitude != -107.6584 || p.ElevationFeet != 10000 || a.ElevationFeet != 10000 {
		t.Errorf("area = %+v, place = %+v", a, p)
	}
}

func TestPostAreas_GivenAPlaceIDThatDoesNotExist_Then400AndNothingSaved(t *testing.T) {
	app, store, places := newAreasTestAppWithPlaces(t)
	for _, id := range []string{"P0000000000000000099", "../../users/uid-2"} {
		w := areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-1"), `{"placeId":"`+id+`","name":"Mesa","latitude":39,"longitude":-107}`)
		if w.Code != http.StatusBadRequest || errorCode(t, w) != errorCodePlaceNotFound {
			t.Errorf("%q: status = %d, body %s", id, w.Code, w.Body)
		}
	}
	if len(store.Users["uid-1"]) != 0 || places.Creates != 0 {
		t.Errorf("saved areas %v, places created %d", store.Users, places.Creates)
	}
}

func TestPostAreas_GivenAnUnknownKind_Then400InvalidKindAndNothingSaved(t *testing.T) {
	app, store, places := newAreasTestAppWithPlaces(t)
	w := areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-1"), `{"name":"Mesa","kind":"volcano","latitude":39,"longitude":-107}`)
	if w.Code != http.StatusBadRequest || errorCode(t, w) != errorCodeInvalidKind {
		t.Errorf("status = %d, body %s", w.Code, w.Body)
	}
	if len(store.Users["uid-1"]) != 0 || places.Creates != 0 {
		t.Errorf("saved areas %v, places created %d", store.Users, places.Creates)
	}
}

func TestPatchAndDeleteAreas_GivenAnAreaOnASharedPlace_ThenThePlaceIsUnchanged(t *testing.T) {
	app, _, places := newAreasTestAppWithPlaces(t)
	pass := places.Add(placeregistry.Place{Name: "Red Mountain Pass", Kind: "pass", Latitude: 37.8986, Longitude: -107.7123, ElevationFeet: 11018})
	a := decodeArea(t, areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-1"), `{"placeId":"`+pass.ID+`"}`))
	w := areasRequest(app, http.MethodPatch, "/areas/"+a.ID, tokenFor("uid-1"), `{"name":"My pass"}`)
	if w.Code != http.StatusOK || decodeArea(t, w).Name != "My pass" {
		t.Fatalf("rename: %d %s", w.Code, w.Body)
	}
	if got := places.Places[pass.ID]; got != pass {
		t.Errorf("after rename place = %+v, want %+v", got, pass)
	}
	if w := areasRequest(app, http.MethodDelete, "/areas/"+a.ID, tokenFor("uid-1"), ""); w.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if got, ok := places.Places[pass.ID]; !ok || got != pass {
		t.Errorf("after delete place = %+v, %v", got, ok)
	}
}

func TestGetAreas_GivenAnAreaSavedBeforePlaces_ThenItIsLinkedToAPlaceNamedByTheLookup(t *testing.T) {
	app, store, places := newAreasTestAppWithPlaces(t)
	store.Users["uid-1"] = map[string]areas.Area{
		"A0000000000000000001": {ID: "A0000000000000000001", Name: "Old area", Latitude: 39, Longitude: -107, CreatedAt: meNow},
	}
	w := areasRequest(app, http.MethodGet, "/areas", tokenFor("uid-1"), "")
	var body AreasResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || len(body.Areas) != 1 {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	got := body.Areas[0]
	p, ok := places.Places[got.PlaceID]
	if !ok || p.Name != "Grand Mesa" || got.Name != "Old area" || p.Latitude != 39 || p.Longitude != -107 || got.ElevationFeet != 10000 {
		t.Errorf("area = %+v, place = %+v", got, p)
	}
	if store.Users["uid-1"]["A0000000000000000001"].PlaceID != got.PlaceID {
		t.Error("the link was not saved")
	}
}

func TestPostAreas_GivenElevations_Then201WithThePlacesOwnFirst(t *testing.T) {
	app, store := newAreasTestApp(t)
	w := areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-1"),
		`{"name":"Red Mountain Pass","latitude":37.9,"longitude":-107.7,"kind":"pass","elevations":[{"label":"Pass"},{"label":"Skin top","feet":11500}]}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	a := decodeArea(t, w)
	want := []AreaElevation{{Label: "Pass", Feet: 10000}, {Label: "Skin top", Feet: 11500}}
	if fmt.Sprint(a.Elevations) != fmt.Sprint(want) {
		t.Errorf("elevations = %+v, want %+v", a.Elevations, want)
	}
	if got := store.Users["uid-1"][a.ID].Elevations; len(got) != 2 {
		t.Errorf("stored = %+v", got)
	}
}

func TestPostAreas_GivenAFourthOrBadElevation_Then400AndNothingSaved(t *testing.T) {
	cases := map[string]string{
		`[{},{"feet":11000},{"feet":12000},{"feet":13000}]`: errorCodeTooManyElevations,
		`[{},{"feet":16500}]`:                               errorCodeInvalidElevation,
		`[{},{"label":"no feet"}]`:                          errorCodeInvalidElevation,
	}
	for list, code := range cases {
		app, store := newAreasTestApp(t)
		w := areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-1"),
			`{"name":"Mesa","latitude":39.1,"longitude":-107.6,"elevations":`+list+`}`)
		if w.Code != http.StatusBadRequest || errorCode(t, w) != code {
			t.Errorf("%s: status %d, body %s; want 400 %s", list, w.Code, w.Body, code)
		}
		if len(store.Users["uid-1"]) != 0 {
			t.Errorf("%s: an area was saved", list)
		}
	}
}

func TestPutAreaElevations_GivenTheOwner_ThenReplacedAndAFourthChangesNothing(t *testing.T) {
	app, store := newAreasTestApp(t)
	a := decodeArea(t, areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-1"), `{"name":"Mesa","latitude":39.1,"longitude":-107.6}`))
	if len(a.Elevations) != 1 || a.Elevations[0].Feet != 10000 {
		t.Fatalf("elevations at create = %+v, want the place's own only", a.Elevations)
	}
	path := "/areas/" + a.ID + "/elevations"

	w := areasRequest(app, http.MethodPut, path, tokenFor("uid-1"), `{"elevations":[{"label":"Lake"},{"label":"Ridge","feet":11500},{"label":"Trailhead","feet":9000}]}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	got := decodeArea(t, w)
	if len(got.Elevations) != 3 || got.Elevations[0] != (AreaElevation{Label: "Lake", Feet: 10000}) || got.Elevations[2].Feet != 9000 {
		t.Errorf("elevations = %+v", got.Elevations)
	}
	before := fmt.Sprint(store.Users["uid-1"][a.ID].Elevations)

	for body, code := range map[string]string{
		`{"elevations":[{},{"feet":11000},{"feet":12000},{"feet":13000}]}`: errorCodeTooManyElevations,
		`{"elevations":[{},{"feet":3000}]}`:                                errorCodeInvalidElevation,
		`{"elevations":[{},{"feet":21000}]}`:                               errorCodeInvalidElevation,
		`not json`:                                                         errorCodeInvalidRequest,
	} {
		w := areasRequest(app, http.MethodPut, path, tokenFor("uid-1"), body)
		if w.Code != http.StatusBadRequest || errorCode(t, w) != code {
			t.Errorf("%s: status %d, body %s; want 400 %s", body, w.Code, w.Body, code)
		}
	}
	if after := fmt.Sprint(store.Users["uid-1"][a.ID].Elevations); after != before {
		t.Errorf("elevations changed: %s, was %s", after, before)
	}

	if w := areasRequest(app, http.MethodPut, path, tokenFor("uid-2"), `{"elevations":[{}]}`); w.Code != http.StatusNotFound {
		t.Errorf("another user: status %d, want 404", w.Code)
	}
}

func TestGetSuggestedElevations_GivenTheOwner_ThenOwnAnd1500FeetUp(t *testing.T) {
	app, _ := newAreasTestApp(t)
	a := decodeArea(t, areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-1"), `{"name":"Mesa","latitude":39.1,"longitude":-107.6}`))
	w := areasRequest(app, http.MethodGet, "/areas/"+a.ID+"/elevations/suggested", tokenFor("uid-1"), "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	var body SuggestedElevationsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	want := []AreaElevation{{Label: "Place", Feet: 10000}, {Label: "1,500 ft up", Feet: 11500}}
	if fmt.Sprint(body.Elevations) != fmt.Sprint(want) {
		t.Errorf("suggested = %+v, want %+v", body.Elevations, want)
	}
	if w := areasRequest(app, http.MethodGet, "/areas/"+a.ID+"/elevations/suggested", tokenFor("uid-2"), ""); w.Code != http.StatusNotFound {
		t.Errorf("another user: status %d, want 404", w.Code)
	}
}

func TestPatchAreas_GivenADefaultElevation_ThenStoredForThatUserAndReturnedLater(t *testing.T) {
	app, store := newAreasTestApp(t)
	const body = `{"name":"Mesa","latitude":39.1,"longitude":-107.6,"elevations":[{"label":"Lake"},{"label":"Ridge","feet":11500}]}`
	mine := decodeArea(t, areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-1"), body))
	theirs := decodeArea(t, areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-2"), body))
	if mine.DefaultElevationFeet == nil || *mine.DefaultElevationFeet != 10000 || mine.PlaceID != theirs.PlaceID {
		t.Fatalf("new area = %+v, want the place's own as the default", mine)
	}
	listed := func(uid string) float64 {
		t.Helper()
		var list AreasResponse
		w := areasRequest(app, http.MethodGet, "/areas", tokenFor(uid), "")
		if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list.Areas) != 1 || list.Areas[0].DefaultElevationFeet == nil {
			t.Fatalf("list: %d %s", w.Code, w.Body)
		}
		return *list.Areas[0].DefaultElevationFeet
	}
	w := areasRequest(app, http.MethodPatch, "/areas/"+mine.ID, tokenFor("uid-1"), `{"defaultElevationFeet":11500}`)
	if w.Code != http.StatusOK || *decodeArea(t, w).DefaultElevationFeet != 11500 || decodeArea(t, w).Name != "Mesa" {
		t.Fatalf("set: %d %s", w.Code, w.Body)
	}
	if got, other := listed("uid-1"), listed("uid-2"); got != 11500 || other != 10000 {
		t.Errorf("listed defaults = %v and %v, want 11500 and the other user's 10000", got, other)
	}

	for body, code := range map[string]string{
		`{"defaultElevationFeet":12000}`:                errorCodeNotAreaElevation,
		`{"defaultElevationFeet":"11500"}`:              errorCodeInvalidRequest,
		`{"name":"New","defaultElevationFeet":10000}`:   errorCodeInvalidRequest,
		`{"name":null,"defaultElevationFeet":null}`:     errorCodeInvalidName,
		`{"defaultElevationFeet":11500.9,"name":"New"}`: errorCodeInvalidRequest,
	} {
		w := areasRequest(app, http.MethodPatch, "/areas/"+mine.ID, tokenFor("uid-1"), body)
		if w.Code != http.StatusBadRequest || errorCode(t, w) != code {
			t.Errorf("%s: %d %s, want 400 %s", body, w.Code, w.Body, code)
		}
	}
	if a := store.Users["uid-1"][mine.ID]; a.Name != "Mesa" || a.DefaultElevationFeet == nil || *a.DefaultElevationFeet != 11500 {
		t.Errorf("after the refusals the area is %+v", a)
	}

	// Removing the default elevation goes back to the place's own.
	w = areasRequest(app, http.MethodPut, "/areas/"+mine.ID+"/elevations", tokenFor("uid-1"), `{"elevations":[{"label":"Lake"}]}`)
	if w.Code != http.StatusOK || *decodeArea(t, w).DefaultElevationFeet != 10000 || listed("uid-1") != 10000 {
		t.Errorf("after removing it: %d %s", w.Code, w.Body)
	}
}

func TestPatchAreas_GivenADefaultForAnotherUsersNoSessionOrAnUnlinkedArea_ThenRefused(t *testing.T) {
	app, store, places := newAreasTestAppWithPlaces(t)
	const id, body = "A0000000000000000001", `{"defaultElevationFeet":10000}`
	store.Users["uid-1"] = map[string]areas.Area{id: {ID: id, Name: "Old area", Latitude: 39, Longitude: -107, CreatedAt: meNow}}
	places.Err = errors.New("places are down")
	for _, c := range []struct {
		name, token string
		status      int
		code        string
	}{
		{"no session", "", http.StatusUnauthorized, "unauthenticated"},
		{"another user", tokenFor("uid-2"), http.StatusNotFound, errorCodeAreaNotFound},
		{"not linked", tokenFor("uid-1"), http.StatusConflict, errorCodeNoOwnElevation},
	} {
		if w := areasRequest(app, http.MethodPatch, "/areas/"+id, c.token, body); w.Code != c.status || errorCode(t, w) != c.code {
			t.Errorf("%s: %d %s, want %d %s", c.name, w.Code, w.Body, c.status, c.code)
		}
	}
	if w := areasRequest(app, http.MethodGet, "/areas", tokenFor("uid-1"), ""); !strings.Contains(w.Body.String(), `"defaultElevationFeet":null`) {
		t.Errorf("unlinked area = %s, want a null default", w.Body)
	}
}
