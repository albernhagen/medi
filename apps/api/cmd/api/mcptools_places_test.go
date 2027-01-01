package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"medi/internal/location"
	"medi/internal/officialplaces"
	"medi/internal/places"
	"medi/internal/weather"
)

// placeTools is /mcp over the place services and the two countries' weather services.
func placeTools(t *testing.T, provider *placeProvider, point location.Service) *snowTools {
	t.Helper()
	f := newMCPFixture(t, mcpTestIssuer)
	f.app.locationService = point
	f.app.claude.locations = point
	official, err := officialplaces.Load()
	if err != nil {
		t.Fatal(err)
	}
	f.app.officialPlaces = official
	f.app.placesService = places.NewService(provider, provider, official, f.clock)
	return &snowTools{mcpFixture: f, token: f.connect(t, "friend@example.com").AccessToken}
}

func TestFindPlace_GivenAName_ThenTheSearchBoxsPlaces(t *testing.T) {
	candidates := redMountainCandidates()
	candidates[0].Name = "Red Mountain\u200b Pass" // an invisible character
	candidates[0].Latitude = 37.95                 // 3.6 miles from the official place, so it isn't that one
	tools := placeTools(t, &placeProvider{candidates: candidates}, &stubLocationService{fp: testPoint()})
	got, failure := tools.call(t, "find_place", `{"name":"red mountain pass"}`)
	if failure != "" {
		t.Fatal(failure)
	}
	found := got["places"].([]any)
	if len(found) != 2 {
		t.Fatalf("%d places, want the official one and the map's: Mexico isn't covered", len(found))
	}
	wantFields(t, found[0].(map[string]any), map[string]any{"name": "Red Mountain Pass", "official": true, "placeId": "red-mountain-pass-co",
		"region": "San Juans, Colorado, United States", "latitude": 37.898, "longitude": -107.713})
	found = found[1:]
	wantFields(t, found[0].(map[string]any), map[string]any{"name": "Red Mountain Pass", "kind": "pass",
		"region": "San Juan County, Colorado, United States", "latitude": 37.95, "longitude": -107.7123, "official": false})
	if !strings.Contains(got["source"].(string), "OpenStreetMap") {
		t.Errorf("source = %v", got["source"])
	}
	if got, _ = placeTools(t, &placeProvider{}, nil).call(t, "find_place", `{"name":"nowhere"}`); !strings.Contains(got["note"].(string), "No place") {
		t.Errorf("nothing found: %v", got)
	}
}

func TestFindPlace_GivenTheMapSearchFails_ThenTheOfficialPlacesAndWhatIsMissing(t *testing.T) {
	down := &placeProvider{err: errors.New("photon is down at 10.0.0.1")}
	got, failure := placeTools(t, down, nil).call(t, "find_place", `{"name":"molas divide"}`)
	if failure != "" {
		t.Fatal(failure)
	}
	if found := got["places"].([]any); len(found) != 1 || found[0].(map[string]any)["placeId"] != "molas-pass-co" {
		t.Errorf("places = %v, want Molas Pass by its other name", found)
	}
	if missing := got["unavailable"].([]any); len(missing) != 1 || !strings.Contains(missing[0].(string), "the map's places") {
		t.Errorf("unavailable = %v", missing)
	}
}

func TestFindPlace_GivenAPoint_ThenItsElevationAndTheNamedPlacesAsTheSiteHasThem(t *testing.T) {
	provider := &placeProvider{candidates: redMountainNo3()}
	tools := placeTools(t, provider, &stubLocationService{fp: testPoint()})
	got, failure := tools.call(t, "find_place", `{"latitude":37.8986,"longitude":-107.7123}`)
	if failure != "" {
		t.Fatal(failure)
	}
	wantFields(t, got["point"].(map[string]any), map[string]any{"name": "Mesa Lakes", "elevationFeet": 10318.0, "timeZone": "America/Denver"})
	named := got["namedPlaces"].([]any)[0].(map[string]any)
	wantFields(t, named, map[string]any{"name": "Red Mountain No 3", "kind": "peak", "elevationFeet": 12890.0})
	official := got["officialPlaces"].([]any)[0].(map[string]any)
	wantFields(t, official, map[string]any{"name": "Red Mountain Pass", "kind": "pass", "elevationFeet": 11017.0})
	req := placesAround(tools.app, "latitude=37.8986&longitude=-107.7123", true)
	if req.Code != http.StatusOK || !strings.Contains(req.Body.String(), "Red Mountain No 3") {
		t.Errorf("the site: %d %s", req.Code, req.Body)
	}

	// One source down leaves the others, and says so.
	provider = &placeProvider{err: errors.New("photon is down at 10.0.0.1")}
	got, failure = placeTools(t, provider, &stubLocationService{fp: testPoint()}).call(t, "find_place", `{"latitude":37.8986,"longitude":-107.7123}`)
	if failure != "" || got["point"] == nil || len(got["unavailable"].([]any)) != 1 || got["namedPlaces"] != nil {
		t.Errorf("%v %q", got, failure)
	}
}

// siteOfficialPlaces are the places GET /places/official answers.
func siteOfficialPlaces(t *testing.T, tools *snowTools, query string) []OfficialPlace {
	t.Helper()
	w := tools.send(http.MethodGet, "/places/official"+query, tools.firebaseToken("friend@example.com"), "", "")
	var body OfficialPlacesResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK {
		t.Fatalf("the site: %d %s", w.Code, w.Body)
	}
	return body.Places
}

// wantOfficialPlaces checks that find_place gave the site's places, in its order.
func wantOfficialPlaces(t *testing.T, got map[string]any, want []OfficialPlace) {
	t.Helper()
	places, _ := got["officialPlaces"].([]any)
	if len(places) != len(want) || len(want) == 0 {
		t.Fatalf("%d places, the site has %d", len(places), len(want))
	}
	for i, p := range want {
		place := places[i].(map[string]any)
		wantFields(t, place, map[string]any{"name": p.Name, "kind": p.Kind, "latitude": p.Latitude, "longitude": p.Longitude,
			"elevationFeet": p.ElevationFeet, "region": p.Region, "state": p.State})
		if also, _ := place["alsoCalled"].([]any); len(also) != len(p.AlsoCalled) {
			t.Errorf("%s is also called %v, the site has %v", p.Name, also, p.AlsoCalled)
		}
		if distance, ok := place["distanceMiles"].(float64); ok != (p.DistanceMiles != nil) || ok && distance != round2(*p.DistanceMiles) {
			t.Errorf("%s: distance = %v", p.Name, place["distanceMiles"])
		}
	}
}

func TestFindPlace_GivenAState_ThenEveryOfficialPlaceTheSiteHasThere(t *testing.T) {
	// The search is down and there is no point lookup: the list needs neither.
	tools := placeTools(t, &placeProvider{err: errors.New("down")}, nil)
	byState := map[string][]OfficialPlace{}
	for _, p := range siteOfficialPlaces(t, tools, "") {
		byState[p.State] = append(byState[p.State], p)
	}
	byState["ut"] = byState["Utah"]
	for state, want := range byState {
		// call fails the test over 60,000 characters.
		got, failure := tools.call(t, "find_place", `{"state":"`+state+`"}`)
		if failure != "" {
			t.Fatalf("%s: %s", state, failure)
		}
		wantOfficialPlaces(t, got, want)
	}
}

func TestFindPlace_GivenAPointAndARadius_ThenTheOfficialPlacesTheSiteHasThere(t *testing.T) {
	tools := placeTools(t, &placeProvider{}, &stubLocationService{fp: testPoint()})
	for _, miles := range []string{"25", "100"} {
		got, failure := tools.call(t, "find_place", `{"latitude":37.812,"longitude":-107.6645,"radiusMiles":`+miles+`}`)
		if failure != "" {
			t.Fatal(failure)
		}
		wantOfficialPlaces(t, got, siteOfficialPlaces(t, tools, "?latitude=37.812&longitude=-107.6645&radiusMiles="+miles))
	}
	got, failure := tools.call(t, "find_place", `{"latitude":30,"longitude":-98,"radiusMiles":25}`)
	if note, _ := got["note"].(string); failure != "" || got["officialPlaces"] != nil || !strings.Contains(note, "No place on Medi's checked list") {
		t.Errorf("none in range: %v %q", got, failure)
	}
}

func TestFindPlace_GivenAWrongQuestion_ThenTheReason(t *testing.T) {
	down := &placeProvider{err: errors.New("photon is down at 10.0.0.1")}
	for name, c := range map[string]struct {
		point           location.Service
		arguments, want string
	}{
		"nothing":          {nil, `{}`, "give a name"},
		"both":             {nil, `{"name":"Aspen","latitude":39,"longitude":-107}`, "give a name"},
		"half a point":     {nil, `{"latitude":39}`, "both latitude and longitude"},
		"state and name":   {nil, `{"name":"Aspen","state":"Colorado"}`, "state on its own"},
		"state and point":  {nil, `{"state":"Colorado","latitude":39,"longitude":-107}`, "state on its own"},
		"other state":      {nil, `{"state":"Texas"}`, "covers only Alberta, British Columbia, Colorado"},
		"only a radius":    {nil, `{"radiusMiles":25}`, "needs a latitude and longitude"},
		"too far":          {nil, `{"latitude":39,"longitude":-107,"radiusMiles":101}`, "at most 100"},
		"one letter":       {nil, `{"name":"A"}`, "2 to 80"},
		"the search fails": {nil, `{"name":"Moab"}`, searchUnavailableMessage},
		"outside":          {&stubLocationService{err: location.ErrNotCovered}, `{"latitude":19,"longitude":-99}`, "outside the US and Canada"},
	} {
		if _, failure := placeTools(t, down, c.point).call(t, "find_place", c.arguments); !strings.Contains(failure, c.want) || strings.Contains(failure, "10.0.0.1") {
			t.Errorf("%s: %q, want %q", name, failure, c.want)
		}
	}
}

func TestGetWeatherWarnings_GivenEitherCountry_ThenThatServicesWarnings(t *testing.T) {
	tools := placeTools(t, &placeProvider{}, nil)
	warning := weather.WeatherAlert{ID: "1", Type: "warning", Name: "Winter Storm Warning", Text: strings.Repeat("Heavy snow. ", 9000), Issuer: "NWS Grand Junction CO", URL: "https://forecast.weather.gov/"}
	tools.app.usAlertService = stubUSAlertService{alerts: []weather.WeatherAlert{warning, {ID: "2", Name: "Avalanche Watch", Avalanche: true}}}
	// call fails the test over 60,000 characters.
	got, failure := tools.call(t, "get_weather_warnings", `{"latitude":37.9,"longitude":-107.7}`)
	if failure != "" {
		t.Fatal(failure)
	}
	first := got["warnings"].([]any)[0].(map[string]any)
	wantFields(t, first, map[string]any{"name": "Winter Storm Warning", "issuer": "NWS Grand Junction CO", "severity": nil})
	if got["source"] != sourceNWS || got["leftOut"] == nil || got["checkedAt"] != meNow.Format(time.RFC3339) || len(got["warnings"].([]any)) != 2 {
		t.Errorf("source %v, left out %v, checked at %v", got["source"], got["leftOut"], got["checkedAt"])
	}

	tools.app.usAlertService = stubUSAlertService{err: weather.ErrNotCovered}
	canada := &stubCanadaAlertService{alerts: []weather.WeatherAlert{}}
	// No town forecast service: asking it would panic, and its calls would be wasted on warnings.
	tools.app.townForecastService, tools.app.canadaAlertService = nil, canada
	got, failure = tools.call(t, "get_weather_warnings", `{"latitude":51.3,"longitude":-117.5}`)
	if failure != "" || got["source"] != sourceECCC || len(got["warnings"].([]any)) != 0 || got["credit"] == nil {
		t.Errorf("Canada with none: %v %q", got, failure)
	}
	canada.alerts, canada.err = nil, errors.New("10.0.0.1 refused")
	if _, failure = tools.call(t, "get_weather_warnings", `{"latitude":51.3,"longitude":-117.5}`); !strings.Contains(failure, "ask again") || strings.Contains(failure, "10.0.0.1") {
		t.Errorf("a failed lookup: %q, want an error and not an empty list", failure)
	}
	canada.err = weather.ErrNotInCanada
	if _, failure = tools.call(t, "get_weather_warnings", `{"latitude":19,"longitude":-99}`); !strings.Contains(failure, "neither") {
		t.Errorf("Mexico: %q", failure)
	}
}

func TestGetForecastDiscussion_GivenEitherCountry_ThenTheForecastersWords(t *testing.T) {
	tools := placeTools(t, &placeProvider{}, nil)
	issued := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	us := &stubWeatherService{discussion: &weather.ForecastDiscussion{OfficeID: "GJT", OfficeName: "Grand Junction", ProductName: "Area Forecast Discussion", IssuedAt: issued,
		Text: ".DISCUSSION...\nSnow <likely> & windy.", URL: "https://forecast.weather.gov/product.php?site=GJT"}}
	canada := &stubTownForecastService{err: weather.ErrNotInCanada}
	tools.app.weatherService, tools.app.townForecastService = us, canada
	got, failure := tools.call(t, "get_forecast_discussion", `{"latitude":37.9,"longitude":-107.7}`)
	if failure != "" {
		t.Fatal(failure)
	}
	wantFields(t, got["discussion"].(map[string]any), map[string]any{"officeId": "GJT", "officeName": "Grand Junction", "text": ".DISCUSSION...\nSnow <likely> & windy.",
		"issuedAt": "2026-12-25T10:00:00Z", "url": "https://forecast.weather.gov/product.php?site=GJT"})
	us.err = errors.New("10.0.0.1 refused")
	if _, failure = tools.call(t, "get_forecast_discussion", `{"latitude":37.9,"longitude":-107.7}`); !strings.Contains(failure, "ask again") || strings.Contains(failure, "10.0.0.1") {
		t.Errorf("a failed lookup: %q", failure)
	}

	canada.err, canada.report = nil, &weather.TownForecastReport{Town: golden(), AlertsErr: errors.New("down")}
	got, failure = tools.call(t, "get_forecast_discussion", `{"latitude":51.3,"longitude":-117.5}`)
	if failure != "" || got["source"] != sourceECCC || got["note"] != townForecastNote || got["credit"] == nil {
		t.Fatalf("Canada: %v %q", got, failure)
	}
	wantFields(t, got["townForecast"].(map[string]any), map[string]any{"name": "Golden", "distanceKm": 38.2, "issuedAt": "2026-12-25T18:00:00Z"})
	canada.report = &weather.TownForecastReport{TownErr: weather.ErrNoTownNearby}
	if got, failure = tools.call(t, "get_forecast_discussion", `{"latitude":60,"longitude":-130}`); failure != "" || !strings.Contains(got["note"].(string), "no town forecast") {
		t.Errorf("no town: %v %q", got, failure)
	}
}
