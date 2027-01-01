package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"medi/internal/auth/authtest"
	"medi/internal/officialplaces"
	"medi/internal/places"
)

// placeProvider is a fake Photon: it counts calls and answers with its candidates or its error.
type placeProvider struct {
	calls       int
	candidates  []places.Candidate
	err         error
	noElevation bool
}

func (p *placeProvider) Search(string, int) ([]places.Candidate, error) {
	p.calls++
	return p.candidates, p.err
}

func (p *placeProvider) Near(float64, float64, float64, int) ([]places.Candidate, error) {
	p.calls++
	return p.candidates, p.err
}

// ElevationFeet stands in for USGS: every place is as high as Red Mountain No 3, unless the elevation is off.
func (p *placeProvider) ElevationFeet(float64, float64) (float64, error) {
	if p.noElevation {
		return 0, errors.New("usgs is down")
	}
	return 12890, nil
}

func newPlacesTestApp(t *testing.T, provider *placeProvider) *App {
	t.Helper()
	app := newMeTestApp(t, authtest.Keys{})
	official, err := officialplaces.Load()
	if err != nil {
		t.Fatal(err)
	}
	app.placesService = places.NewService(provider, provider, official, func() time.Time { return meNow })
	return app
}

func searchPlaces(app *App, rawQuery string, signedIn bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/places/search?"+rawQuery, nil)
	if signedIn {
		req.Header.Set("Authorization", "Bearer "+authtest.Signed(claims("friend@example.com", nil)))
	}
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, req)
	return w
}

func redMountainCandidates() []places.Candidate {
	return []places.Candidate{
		{Name: "Red Mountain Pass", OSMKey: "mountain_pass", OSMValue: "yes", County: "San Juan County", State: "Colorado", Country: "United States", CountryCode: "US", Latitude: 37.8986, Longitude: -107.7123},
		{Name: "Cerro Colorado", OSMKey: "natural", OSMValue: "peak", Country: "Mexico", CountryCode: "MX", Latitude: 19.4, Longitude: -99.1},
	}
}

func TestHandleSearchPlaces_GivenASignedInUser_Then200WithTheOfficialPlaceBeforeTheMaps(t *testing.T) {
	// The first is the official place itself, the second a place of the same name somewhere else.
	elsewhere := redMountainCandidates()[0]
	elsewhere.State, elsewhere.County, elsewhere.Latitude, elsewhere.Longitude = "Montana", "", 47.1, -112.5
	provider := &placeProvider{candidates: append(redMountainCandidates(), elsewhere)}
	w := searchPlaces(newPlacesTestApp(t, provider), "q=red+mountain+pass&limit=8", true)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	var body PlaceSearchResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	want := []PlaceResult{
		{Name: "Red Mountain Pass", Kind: "pass", Region: "San Juans, Colorado, United States", Latitude: 37.898, Longitude: -107.713, Official: true, PlaceID: "red-mountain-pass-co"},
		{Name: "Red Mountain Pass", Kind: "pass", Region: "Montana, United States", Latitude: 47.1, Longitude: -112.5},
	}
	if !slices.Equal(body.Places, want) || body.MapUnavailable {
		t.Errorf("body = %+v, want %+v", body, want)
	}
	if strings.Count(w.Body.String(), `"placeId"`) != 1 {
		t.Errorf("body %s: only an official place has a placeId", w.Body)
	}
	for _, field := range []string{`"name"`, `"kind"`, `"region"`, `"latitude"`, `"longitude"`, `"official":false`, `"mapUnavailable":false`} {
		if !strings.Contains(w.Body.String(), field) {
			t.Errorf("body %s has no %s", w.Body, field)
		}
	}
}

func TestHandleSearchPlaces_GivenNothingMatches_ThenAnEmptyList(t *testing.T) {
	w := searchPlaces(newPlacesTestApp(t, &placeProvider{}), "q=zzzz", true)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"places":[]`) {
		t.Fatalf("status = %d, body %s, want 200 with an empty list", w.Code, w.Body)
	}
}

func TestHandleSearchPlaces_GivenCoordinates_ThenThatPointWithoutAnOutsideCall(t *testing.T) {
	provider := &placeProvider{}
	w := searchPlaces(newPlacesTestApp(t, provider), "q=39.1%2C+-107.6", true)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	var body PlaceSearchResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Places) != 1 || body.Places[0].Latitude != 39.1 || body.Places[0].Longitude != -107.6 {
		t.Errorf("places = %+v, want the one point", body.Places)
	}
	if provider.calls != 0 {
		t.Errorf("provider called %d times, want 0", provider.calls)
	}
}

func TestHandleSearchPlaces_GivenABadQueryOrLimit_Then400WithoutACall(t *testing.T) {
	provider := &placeProvider{}
	app := newPlacesTestApp(t, provider)
	for _, q := range []string{"", "q=a", "q=" + strings.Repeat("b", 81), "q=red&limit=0", "q=red&limit=x", "q=red&limit=-2"} {
		w := searchPlaces(app, q, true)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"invalid_query"`) {
			t.Errorf("%q: status = %d, body %s, want 400 invalid_query", q, w.Code, w.Body)
		}
	}
	if provider.calls != 0 {
		t.Errorf("provider called %d times, want 0", provider.calls)
	}
}

func TestHandleSearchPlaces_GivenPhotonFails_ThenTheOfficialPlacesStillAnswer(t *testing.T) {
	provider := &placeProvider{err: errors.New(`Get "https://photon.komoot.io/api/": context deadline exceeded`)}
	w := searchPlaces(newPlacesTestApp(t, provider), "q=red+mountain+pass", true)
	var body PlaceSearchResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s, want 200", w.Code, w.Body)
	}
	if !body.MapUnavailable || len(body.Places) != 1 || body.Places[0].PlaceID != "red-mountain-pass-co" {
		t.Errorf("body = %+v, want Red Mountain Pass and mapUnavailable", body)
	}
	if strings.Contains(w.Body.String(), "photon") {
		t.Errorf("body %s holds the provider's error", w.Body)
	}
}

func TestHandleSearchPlaces_GivenPhotonFailsAndNoOfficialPlaceMatches_Then503WithTheFixedMessage(t *testing.T) {
	provider := &placeProvider{err: errors.New(`Get "https://photon.komoot.io/api/": context deadline exceeded`)}
	w := searchPlaces(newPlacesTestApp(t, provider), "q=moab", true)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", w.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["error"] != searchUnavailableMessage || body["code"] != "search_unavailable" {
		t.Errorf("body = %v, want the fixed message", body)
	}
}

func TestHandleSearchPlaces_GivenTheSameQueryAgain_ThenOneOutsideCall(t *testing.T) {
	provider := &placeProvider{candidates: redMountainCandidates()}
	app := newPlacesTestApp(t, provider)
	for _, q := range []string{"q=Red+Mountain+Pass", "q=red+mountain+pass", "q=red++mountain+pass&limit=2"} {
		if w := searchPlaces(app, q, true); w.Code != http.StatusOK {
			t.Fatalf("%q: status = %d", q, w.Code)
		}
	}
	if provider.calls != 1 {
		t.Errorf("provider called %d times, want 1", provider.calls)
	}
}

func TestHandleSearchPlaces_GivenNoSignIn_Then401WithoutACall(t *testing.T) {
	provider := &placeProvider{candidates: redMountainCandidates()}
	w := searchPlaces(newPlacesTestApp(t, provider), "q=red+mountain+pass", false)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	if provider.calls != 0 {
		t.Errorf("provider called %d times, want 0", provider.calls)
	}
}
