package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func decodeNearby(t *testing.T, body string) NearbyPlacesResponse {
	t.Helper()
	var resp NearbyPlacesResponse
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("body %s: %v", body, err)
	}
	return resp
}

func TestGetNearbyPlaces_GivenAPointNearAnOfficialPlace_ThenItWithItsDistanceAndNoneBeyondAMile(t *testing.T) {
	app, _ := newAreasTestApp(t)
	// Half a mile north of Red Mountain Pass. Silverton Mountain and Molas Pass are miles away.
	w := areasRequest(app, http.MethodGet, "/places/nearby?latitude=37.90524&longitude=-107.713", tokenFor("uid-1"), "")
	got := decodeNearby(t, w.Body.String())
	if w.Code != http.StatusOK || len(got.Places) != 1 {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	distance := got.Places[0].DistanceMiles
	want := NearbyPlace{ID: "red-mountain-pass-co", Name: "Red Mountain Pass", Kind: "pass", Latitude: 37.898, Longitude: -107.713, ElevationFeet: 11017, DistanceMiles: distance}
	if got.Places[0] != want || distance < 0.49 || distance > 0.51 {
		t.Errorf("place = %+v, want %+v", got.Places[0], want)
	}
}

func TestGetNearbyPlaces_GivenNoneWithinAMile_ThenAnEmptyList(t *testing.T) {
	app, _ := newAreasTestApp(t)
	// The second point is 1.1 miles north of Red Mountain Pass.
	for _, point := range []string{"latitude=40&longitude=-103", "latitude=37.91392&longitude=-107.713"} {
		w := areasRequest(app, http.MethodGet, "/places/nearby?"+point, tokenFor("uid-1"), "")
		if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"places":[]}` {
			t.Errorf("%s: status = %d, body %s", point, w.Code, w.Body)
		}
	}
}

func TestGetNearbyPlaces_GivenAMissingOrBadPoint_Then400InvalidPoint(t *testing.T) {
	app, _ := newAreasTestApp(t)
	for _, q := range []string{"", "latitude=40", "latitude=abc&longitude=-106", "latitude=91&longitude=-106", "latitude=NaN&longitude=-106"} {
		w := areasRequest(app, http.MethodGet, "/places/nearby?"+q, tokenFor("uid-1"), "")
		if w.Code != http.StatusBadRequest || errorCode(t, w) != errorCodeInvalidPoint {
			t.Errorf("%q: status = %d, body %s", q, w.Code, w.Body)
		}
	}
}

func TestGetNearbyPlaces_GivenNoToken_Then401(t *testing.T) {
	app, _ := newAreasTestApp(t)
	if w := areasRequest(app, http.MethodGet, "/places/nearby?latitude=40&longitude=-106", "", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d", w.Code)
	}
}
