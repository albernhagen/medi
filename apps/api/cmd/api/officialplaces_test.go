package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"medi/internal/officialplaces"
	"medi/internal/ratelimit"
)

func newOfficialPlacesTestApp(t *testing.T) *App {
	t.Helper()
	app, _ := newAreasTestApp(t)
	list, err := officialplaces.Load()
	if err != nil {
		t.Fatal(err)
	}
	app.officialPlaces = list
	return app
}

func getOfficialPlaces(t *testing.T, app *App, query string) []OfficialPlace {
	t.Helper()
	w := areasRequest(app, http.MethodGet, "/places/official"+query, tokenFor("uid-1"), "")
	if w.Code != http.StatusOK {
		t.Fatalf("%q: status = %d, body %s", query, w.Code, w.Body)
	}
	var resp OfficialPlacesResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	return resp.Places
}

func TestGetOfficialPlaces_GivenNoToken_Then401(t *testing.T) {
	app := newOfficialPlacesTestApp(t)
	for _, token := range []string{"", "Bearer not-a-token"} {
		if w := areasRequest(app, http.MethodGet, "/places/official", token, ""); w.Code != http.StatusUnauthorized {
			t.Errorf("token %q: status = %d", token, w.Code)
		}
	}
}

func TestGetOfficialPlaces_GivenNoPoint_ThenEveryPlaceWithoutDistances(t *testing.T) {
	app := newOfficialPlacesTestApp(t)
	got := getOfficialPlaces(t, app, "")
	if len(got) != len(app.officialPlaces.All()) || len(got) < 200 {
		t.Fatalf("%d places", len(got))
	}
	first := got[0]
	if first.ID != "red-mountain-pass-co" || first.Name != "Red Mountain Pass" || first.AlsoCalled == nil || first.Kind != "pass" ||
		first.Latitude != 37.898 || first.Longitude != -107.713 || first.ElevationFeet != 11017 ||
		first.Region != "San Juans" || first.State != "Colorado" || first.Country != "US" {
		t.Errorf("first = %+v", first)
	}
	for _, p := range got {
		if p.DistanceMiles != nil {
			t.Fatalf("%s has a distance", p.ID)
		}
	}
	// A radius alone asks about no point.
	if got := getOfficialPlaces(t, app, "?radiusMiles=5"); len(got) != len(app.officialPlaces.All()) {
		t.Errorf("with a radius alone: %d places", len(got))
	}
}

func TestGetOfficialPlaces_GivenAPoint_ThenThoseWithinTheRadiusNearestFirstWithDistances(t *testing.T) {
	app := newOfficialPlacesTestApp(t)
	const point = "?latitude=37.898&longitude=-107.713"
	within := func(query string, miles float64) int {
		got := getOfficialPlaces(t, app, query)
		if len(got) == 0 || got[0].ID != "red-mountain-pass-co" {
			t.Fatalf("%s: %+v", query, got)
		}
		last := 0.0
		for _, p := range got {
			if p.DistanceMiles == nil || *p.DistanceMiles < last || *p.DistanceMiles > miles {
				t.Fatalf("%s: %s has distance %v after %v", query, p.ID, p.DistanceMiles, last)
			}
			last = *p.DistanceMiles
		}
		return len(got)
	}
	byDefault := within(point, 25)
	if exact := within(point+"&radiusMiles=25", 25); byDefault != exact {
		t.Errorf("%d places by default, %d within 25 miles", byDefault, exact)
	}
	if near, far := within(point+"&radiusMiles=0.5", 0.5), within(point+"&radiusMiles=100", 100); near != 1 || near >= byDefault || byDefault >= far {
		t.Errorf("%d places within 0.5 miles, %d within 25, %d within 100", near, byDefault, far)
	}
}

func TestGetOfficialPlaces_GivenAPointFarFromAll_ThenAnEmptyList(t *testing.T) {
	w := areasRequest(newOfficialPlacesTestApp(t), http.MethodGet, "/places/official?latitude=0&longitude=0", tokenFor("uid-1"), "")
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"places":[]}` {
		t.Errorf("status = %d, body %s", w.Code, w.Body)
	}
}

func TestGetOfficialPlaces_GivenABadPointOrRadius_Then400WithACode(t *testing.T) {
	app := newOfficialPlacesTestApp(t)
	for query, code := range map[string]string{
		"latitude=40":                                   "invalid_point",
		"longitude=-106":                                "invalid_point",
		"latitude=40&longitude=":                        "invalid_point",
		"latitude=&longitude=":                          "invalid_point",
		"latitude=abc&longitude=-106":                   "invalid_point",
		"latitude=91&longitude=-106":                    "invalid_point",
		"latitude=40&longitude=-181":                    "invalid_point",
		"latitude=NaN&longitude=-106":                   "invalid_point",
		"latitude=40&longitude=-106&radiusMiles=0":      "invalid_radius",
		"latitude=40&longitude=-106&radiusMiles=-1":     "invalid_radius",
		"latitude=40&longitude=-106&radiusMiles=100.5":  "invalid_radius",
		"latitude=40&longitude=-106&radiusMiles=NaN":    "invalid_radius",
		"latitude=40&longitude=-106&radiusMiles=Inf":    "invalid_radius",
		"latitude=40&longitude=-106&radiusMiles=twenty": "invalid_radius",
		"latitude=40&longitude=-106&radiusMiles=":       "invalid_radius",
		"radiusMiles=0":                                 "invalid_radius",
	} {
		w := areasRequest(app, http.MethodGet, "/places/official?"+query, tokenFor("uid-1"), "")
		if w.Code != http.StatusBadRequest || errorCode(t, w) != code {
			t.Errorf("%q: status = %d, body %s", query, w.Code, w.Body)
		}
	}
}

func TestGetOfficialPlaces_GivenOverTheRateLimit_Then429(t *testing.T) {
	app := newOfficialPlacesTestApp(t)
	app.limiter = ratelimit.New(1, func() time.Time { return time.Unix(1000, 0) })
	getOfficialPlaces(t, app, "")
	if w := areasRequest(app, http.MethodGet, "/places/official", tokenFor("uid-1"), ""); w.Code != http.StatusTooManyRequests {
		t.Errorf("status = %d, want 429", w.Code)
	}
}
