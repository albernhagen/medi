package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"medi/internal/auth/authtest"
	"medi/internal/places"
)

func placesAround(app *App, rawQuery string, signedIn bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/places/around?"+rawQuery, nil)
	if signedIn {
		req.Header.Set("Authorization", "Bearer "+authtest.Signed(claims("friend@example.com", nil)))
	}
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, req)
	return w
}

const passPoint = "latitude=37.8986&longitude=-107.7123"

func redMountainNo3() []places.Candidate {
	return []places.Candidate{{
		Name: "Red Mountain No 3", OSMKey: "natural", OSMValue: "peak", CountryCode: "US",
		Latitude: 37.9124, Longitude: -107.7187,
	}}
}

func TestHandleGetPlacesAround_GivenAPeakNearby_Then200WithElevationDistanceAndBearing(t *testing.T) {
	w := placesAround(newPlacesTestApp(t, &placeProvider{candidates: redMountainNo3()}), passPoint, true)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	want := `{"places":[{"name":"Red Mountain No 3","kind":"peak","latitude":37.9124,"longitude":-107.7187,"elevationFeet":12890,"distanceMiles":1,"bearingDegrees":340}]}`
	if w.Body.String() != want {
		t.Errorf("body = %s, want %s", w.Body, want)
	}
}

func TestHandleGetPlacesAround_GivenNoElevation_ThenNullNeverZero(t *testing.T) {
	w := placesAround(newPlacesTestApp(t, &placeProvider{candidates: redMountainNo3(), noElevation: true}), passPoint, true)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"elevationFeet":null`) {
		t.Fatalf("status = %d, body %s, want 200 with a null elevation", w.Code, w.Body)
	}
}

func TestHandleGetPlacesAround_GivenNothingNear_ThenAnEmptyList(t *testing.T) {
	w := placesAround(newPlacesTestApp(t, &placeProvider{}), passPoint, true)
	if w.Code != http.StatusOK || w.Body.String() != `{"places":[]}` {
		t.Fatalf("status = %d, body %s, want 200 with an empty list", w.Code, w.Body)
	}
}

func TestHandleGetPlacesAround_GivenABadPoint_Then400WithoutACall(t *testing.T) {
	provider := &placeProvider{}
	app := newPlacesTestApp(t, provider)
	for _, q := range []string{"", "latitude=37.9", "latitude=x&longitude=-107", "latitude=91&longitude=0", "latitude=NaN&longitude=0", "latitude=0&longitude=181"} {
		w := placesAround(app, q, true)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"invalid_point"`) {
			t.Errorf("%q: status = %d, body %s, want 400 invalid_point", q, w.Code, w.Body)
		}
	}
	if provider.calls != 0 {
		t.Errorf("provider called %d times, want 0", provider.calls)
	}
}

func TestHandleGetPlacesAround_GivenPhotonFails_Then503WithTheFixedMessage(t *testing.T) {
	provider := &placeProvider{err: errors.New("photon at 37.8986 is down")}
	w := placesAround(newPlacesTestApp(t, provider), passPoint, true)
	var body ErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusServiceUnavailable || body.Error != searchUnavailableMessage || body.Code != "search_unavailable" {
		t.Errorf("status = %d, body = %+v, want 503 with the fixed message", w.Code, body)
	}
}

func TestHandleGetPlacesAround_GivenNoSignIn_Then401WithoutACall(t *testing.T) {
	provider := &placeProvider{candidates: redMountainNo3()}
	if w := placesAround(newPlacesTestApp(t, provider), passPoint, false); w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	if provider.calls != 0 {
		t.Errorf("provider called %d times, want 0", provider.calls)
	}
}
