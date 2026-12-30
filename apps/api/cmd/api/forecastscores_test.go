package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"medi/internal/forecastscore"
	"medi/internal/providers/openmeteo"
	"medi/internal/snowpack"
)

type stubForecastScores struct {
	result   forecastscore.Result
	err      error
	calls    int
	lat, lon float64
}

func (s *stubForecastScores) Scores(latitude, longitude float64) (forecastscore.Result, error) {
	s.calls++
	s.lat, s.lon = latitude, longitude
	return s.result, s.err
}

// newScoresTestApp has one area for uid-1 at 39.1, -107.6 and returns its ID.
func newScoresTestApp(t *testing.T, svc *stubForecastScores) (*App, string) {
	t.Helper()
	app, _ := newAreasTestApp(t)
	app.forecastScoresService = svc
	w := areasRequest(app, http.MethodPost, "/areas", tokenFor("uid-1"), `{"name":"Mesa Lakes","latitude":39.1,"longitude":-107.6}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	return app, decodeArea(t, w).ID
}

func f64(v float64) *float64 { return &v }

func TestGetForecastScores_GivenTheOwner_ThenEachModelAndDaysAheadWithRatioCorrelationAndDays(t *testing.T) {
	svc := &stubForecastScores{result: forecastscore.Result{
		Status:  forecastscore.StatusOK,
		Station: &forecastscore.Station{ID: "713", Name: "Mesa Lakes", ElevationFt: 9800, DistanceMiles: 0.8, URL: "https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713"},
		From:    "2026-10-31", To: "2026-12-29",
		Scores: []forecastscore.ModelScore{
			{Model: "gfs_seamless", DaysAhead: 1, Score: forecastscore.Score{Days: 54, MeasuredInches: 6.234, ForecastInches: 7.1, Ratio: f64(1.1389), Correlation: f64(0.8123)}},
			{Model: "gfs_seamless", DaysAhead: 2, Score: forecastscore.Score{Days: 12, MeasuredInches: 0.5}},
		},
	}}
	app, id := newScoresTestApp(t, svc)

	w := areasRequest(app, http.MethodGet, "/areas/"+id+"/forecast-scores", tokenFor("uid-1"), "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d %s", w.Code, w.Body)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", w.Header().Get("Cache-Control"))
	}
	if svc.lat != 39.1 || svc.lon != -107.6 {
		t.Errorf("scored %v, %v; want the area's point", svc.lat, svc.lon)
	}
	var body ForecastScoresResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.AreaID != id || body.Status != "ok" || body.Station == nil || body.Station.Name != "Mesa Lakes" || body.From != "2026-10-31" || body.To != "2026-12-29" {
		t.Errorf("body = %+v", body)
	}
	if body.MinDays != 20 || body.MinMeasuredInches != 1 || len(body.Sources) != 2 {
		t.Errorf("limits = %d, %v; sources = %v", body.MinDays, body.MinMeasuredInches, body.Sources)
	}
	if len(body.Scores) != 2 {
		t.Fatalf("scores = %+v", body.Scores)
	}
	s := body.Scores[0]
	if s.Model != "gfs_seamless" || s.DaysAhead != 1 || s.Days != 54 || s.MeasuredInches != 6.23 || *s.Ratio != 1.14 || *s.Correlation != 0.81 {
		t.Errorf("scores[0] = %+v", s)
	}

	// A withheld score is null, with its days still there.
	var raw struct {
		Scores []map[string]any `json:"scores"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &raw)
	withheld := raw.Scores[1]
	if r, ok := withheld["ratio"]; !ok || r != nil {
		t.Errorf("withheld ratio = %v (present %v), want null", r, ok)
	}
	if c, ok := withheld["correlation"]; !ok || c != nil {
		t.Errorf("withheld correlation = %v (present %v), want null", c, ok)
	}
	if withheld["days"] != 12.0 {
		t.Errorf("withheld days = %v, want 12", withheld["days"])
	}
}

func TestGetForecastScores_GivenABCStation_ThenItNamesTheNetworkAndCarriesTheLicenceAttribution(t *testing.T) {
	svc := &stubForecastScores{result: forecastscore.Result{
		Status: forecastscore.StatusOK,
		Station: &forecastscore.Station{ID: "2A06P", Triplet: "BC:2A06P", Network: snowpack.NetworkBC, Name: "Mount Abbott",
			ElevationFt: 6500, DistanceMiles: 4.2, URL: snowpack.BCSourceURL},
		From: "2026-10-31", To: "2026-12-29", Scores: []forecastscore.ModelScore{},
	}}
	app, id := newScoresTestApp(t, svc)
	w := areasRequest(app, http.MethodGet, "/areas/"+id+"/forecast-scores", tokenFor("uid-1"), "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d %s", w.Code, w.Body)
	}
	var body ForecastScoresResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Station == nil || body.Station.Network != "BC snow station" || body.Station.ID != "2A06P" {
		t.Errorf("station = %+v", body.Station)
	}
	if len(body.Sources) != 2 || body.Sources[0].Name != snowpack.BCSourceName || body.Sources[0].Attribution != snowpack.BCAttribution {
		t.Errorf("sources = %+v, want British Columbia's with its attribution first", body.Sources)
	}
}

func TestGetForecastScores_GivenASNOTELStation_ThenNetworkIsSNOTELAndNoAttribution(t *testing.T) {
	svc := &stubForecastScores{result: forecastscore.Result{
		Status:  forecastscore.StatusOK,
		Station: &forecastscore.Station{ID: "713", Triplet: "713:CO:SNTL", Name: "Mesa Lakes"},
		Scores:  []forecastscore.ModelScore{},
	}}
	app, id := newScoresTestApp(t, svc)
	w := areasRequest(app, http.MethodGet, "/areas/"+id+"/forecast-scores", tokenFor("uid-1"), "")
	var body ForecastScoresResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Station == nil || body.Station.Network != "SNOTEL" || body.Sources[0].Name != snowpack.SourceName || body.Sources[0].Attribution != "" {
		t.Errorf("station = %+v, sources = %+v", body.Station, body.Sources)
	}
}

func TestGetForecastScores_GivenNoStation_Then200WithNoScoresAndStatusNoStation(t *testing.T) {
	app, id := newScoresTestApp(t, &stubForecastScores{result: forecastscore.Result{Status: forecastscore.StatusNoStation}})
	w := areasRequest(app, http.MethodGet, "/areas/"+id+"/forecast-scores", tokenFor("uid-1"), "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	var raw map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &raw)
	if raw["status"] != "no_station" || raw["station"] != nil {
		t.Errorf("body = %v", raw)
	}
	if scores, ok := raw["scores"].([]any); !ok || len(scores) != 0 {
		t.Errorf("scores = %v, want an empty list", raw["scores"])
	}
}

func TestGetForecastScores_GivenAnotherUsersOrAMissingArea_Then404WithoutScoring(t *testing.T) {
	svc := &stubForecastScores{}
	app, id := newScoresTestApp(t, svc)
	for _, tc := range []struct{ id, uid string }{{id, "uid-2"}, {"AAAAAAAAAAAAAAAAAAAA", "uid-1"}} {
		w := areasRequest(app, http.MethodGet, "/areas/"+tc.id+"/forecast-scores", tokenFor(tc.uid), "")
		if w.Code != http.StatusNotFound {
			t.Errorf("%s as %s: status = %d, want 404", tc.id, tc.uid, w.Code)
		}
		var body ErrorResponse
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		if body.Code != errorCodeAreaNotFound {
			t.Errorf("code = %q, want %q", body.Code, errorCodeAreaNotFound)
		}
	}
	if svc.calls != 0 {
		t.Errorf("scored %d times, want 0", svc.calls)
	}
}

func TestGetForecastScores_GivenNoToken_Then401(t *testing.T) {
	app, id := newScoresTestApp(t, &stubForecastScores{})
	if w := areasRequest(app, http.MethodGet, "/areas/"+id+"/forecast-scores", "", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", w.Code)
	}
}

func TestGetForecastScores_GivenTheDailyLimitOrAFailure_Then503Or502(t *testing.T) {
	limit := &openmeteo.DailyLimitError{ResetAt: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)}
	for _, tc := range []struct {
		err  error
		code int
		want string
	}{
		{limit, http.StatusServiceUnavailable, errorCodeDailyLimit},
		{errors.New("snotel down"), http.StatusBadGateway, "source_failed"},
	} {
		app, id := newScoresTestApp(t, &stubForecastScores{err: tc.err})
		w := areasRequest(app, http.MethodGet, "/areas/"+id+"/forecast-scores", tokenFor("uid-1"), "")
		var body ErrorResponse
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		if w.Code != tc.code || body.Code != tc.want {
			t.Errorf("%v: %d %q, want %d %q", tc.err, w.Code, body.Code, tc.code, tc.want)
		}
	}
}
