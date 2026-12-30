package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"medi/internal/placeregistry"
)

func decodeNearby(t *testing.T, body string) NearbyPlacesResponse {
	t.Helper()
	var resp NearbyPlacesResponse
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("body %s: %v", body, err)
	}
	return resp
}

func TestGetNearbyPlaces_GivenPlacesNearAndFar_ThenTheOnesWithinAMileNearestFirstWithDistances(t *testing.T) {
	app, _, places := newAreasTestAppWithPlaces(t)
	far := places.Add(placeregistry.Place{Name: "Far side", Kind: "peak", Latitude: 37.8986 + 0.8/69.05, Longitude: -107.7123})
	near := places.Add(placeregistry.Place{Name: "Red Mountain Pass", Kind: "pass", Latitude: 37.8986 + 0.1/69.05, Longitude: -107.7123, ElevationFeet: 11018})
	places.Add(placeregistry.Place{Name: "Silverton", Kind: "town", Latitude: 37.81, Longitude: -107.66})

	w := areasRequest(app, http.MethodGet, "/places/nearby?latitude=37.8986&longitude=-107.7123", tokenFor("uid-1"), "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	got := decodeNearby(t, w.Body.String())
	if len(got.Places) != 2 || got.Places[0].ID != near.ID || got.Places[1].ID != far.ID {
		t.Fatalf("places = %+v", got.Places)
	}
	first := got.Places[0]
	if first.Name != "Red Mountain Pass" || first.Kind != "pass" || first.ElevationFeet != 11018 || first.DistanceMiles < 0.09 || first.DistanceMiles > 0.11 {
		t.Errorf("first = %+v", first)
	}
}

func TestGetNearbyPlaces_GivenNoPlaces_ThenAnEmptyList(t *testing.T) {
	app, _, _ := newAreasTestAppWithPlaces(t)
	w := areasRequest(app, http.MethodGet, "/places/nearby?latitude=40&longitude=-106", tokenFor("uid-1"), "")
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"places":[]}` {
		t.Errorf("status = %d, body %s", w.Code, w.Body)
	}
}

func TestGetNearbyPlaces_GivenAMissingOrBadPoint_Then400InvalidPoint(t *testing.T) {
	app, _, _ := newAreasTestAppWithPlaces(t)
	for _, q := range []string{"", "latitude=40", "latitude=abc&longitude=-106", "latitude=91&longitude=-106", "latitude=NaN&longitude=-106"} {
		w := areasRequest(app, http.MethodGet, "/places/nearby?"+q, tokenFor("uid-1"), "")
		if w.Code != http.StatusBadRequest || errorCode(t, w) != errorCodeInvalidPoint {
			t.Errorf("%q: status = %d, body %s", q, w.Code, w.Body)
		}
	}
}

func TestGetNearbyPlaces_GivenTheStoreFails_Then503(t *testing.T) {
	app, _, places := newAreasTestAppWithPlaces(t)
	places.Err = errors.New("firestore down")
	w := areasRequest(app, http.MethodGet, "/places/nearby?latitude=40&longitude=-106", tokenFor("uid-1"), "")
	if w.Code != http.StatusServiceUnavailable || errorCode(t, w) != errorCodeRegistryDown {
		t.Errorf("status = %d, body %s", w.Code, w.Body)
	}
}

func TestGetNearbyPlaces_GivenNoToken_Then401(t *testing.T) {
	app, _, _ := newAreasTestAppWithPlaces(t)
	if w := areasRequest(app, http.MethodGet, "/places/nearby?latitude=40&longitude=-106", "", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d", w.Code)
	}
}

// Two users save the same place: the nearby answer names the place once and says nothing about who
// saved it.
func TestGetNearbyPlaces_GivenTwoUsersSavedThePlace_ThenTheAnswerHoldsNoUser(t *testing.T) {
	app, _, _ := newAreasTestAppWithPlaces(t)
	w := areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-1"), `{"name":"Red Mountain Pass","kind":"pass","latitude":37.8986,"longitude":-107.7123}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	placeID := decodeArea(t, w).PlaceID
	if w := areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-2"), `{"placeId":"`+placeID+`"}`); w.Code != http.StatusCreated {
		t.Fatalf("second create: %d %s", w.Code, w.Body)
	}
	w = areasRequest(app, http.MethodGet, "/places/nearby?latitude=37.8986&longitude=-107.7123", tokenFor("uid-2"), "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	if got := decodeNearby(t, w.Body.String()); len(got.Places) != 1 || got.Places[0].ID != placeID {
		t.Errorf("places = %+v", got.Places)
	}
	for _, leak := range []string{"uid-1", "uid-2", "friend@example.com", "user"} {
		if strings.Contains(w.Body.String(), leak) {
			t.Errorf("body %s holds %q", w.Body, leak)
		}
	}
}
