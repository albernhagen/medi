package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"medi/internal/forecastscore"
	"medi/internal/providers/openmeteo"
	"medi/internal/providers/snotel"
	"medi/internal/snowpack"
)

func getBenchmarkScores(t *testing.T, svc *stubForecastScores, token string) (int, BenchmarkScoresResponse) {
	t.Helper()
	app, _ := newAreasTestApp(t)
	if svc != nil {
		app.benchmarkScores = svc
	}
	w := areasRequest(app, http.MethodGet, "/forecast-scores/benchmark", token, "")
	var body BenchmarkScoresResponse
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
	}
	return w.Code, body
}

func TestGetBenchmarkScores_GivenASignedInUser_ThenEachSiteWithItsStationAndScores(t *testing.T) {
	svc := &stubForecastScores{result: forecastscore.Result{
		Status: forecastscore.StatusOK,
		Station: &forecastscore.Station{ID: "2A99P", Name: "Glacier Ridge", Network: snowpack.NetworkBC,
			ElevationFt: 6200, DistanceMiles: 2.6, URL: "https://open.canada.ca/data/en/dataset/x"},
		From: "2026-10-31", To: "2026-12-29",
		Scores: []forecastscore.ModelScore{
			{Model: "gfs_seamless", DaysAhead: 1, Score: forecastscore.Score{Days: 54, MeasuredInches: 6.234, ForecastInches: 7.1, Ratio: f64(1.1389), Correlation: f64(0.8123)}},
			{Model: "gfs_seamless", DaysAhead: 2, Score: forecastscore.Score{Days: 0}},
		},
	}}

	code, body := getBenchmarkScores(t, svc, tokenFor("uid-1"))
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if svc.lat != 51.3009 || svc.lon != -117.5195 {
		t.Errorf("scored %v, %v; want Rogers Pass", svc.lat, svc.lon)
	}
	if body.MinDays != 20 || body.MinMeasuredInches != 1 || len(body.Sites) != len(forecastscore.BenchmarkSites) {
		t.Fatalf("body = %+v", body)
	}
	site := body.Sites[0]
	if site.ID != "rogers-pass" || site.Name != "Rogers Pass" || site.Status != "ok" || site.From != "2026-10-31" || site.To != "2026-12-29" {
		t.Errorf("site = %+v", site)
	}
	if site.Station == nil || site.Station.Network != snowpack.NetworkBC || site.Station.ID != "2A99P" || site.Station.Distance != 2.6 {
		t.Errorf("station = %+v", site.Station)
	}
	if len(site.Sources) != 2 || site.Sources[0].Attribution == "" {
		t.Errorf("sources = %+v, want the province's licence first", site.Sources)
	}
	if len(site.Scores) != 2 || site.Scores[0].DaysAhead != 1 || site.Scores[0].MeasuredInches != 6.23 || *site.Scores[0].Ratio != 1.14 {
		t.Errorf("scores = %+v", site.Scores)
	}
	if site.Scores[1].Days != 0 || site.Scores[1].Ratio != nil {
		t.Errorf("scores[1] = %+v, want 0 days and no ratio", site.Scores[1])
	}
}

func TestGetBenchmarkScores_GivenAStationWithNoCountedDays_ThenNoScoredDaysAndNoScores(t *testing.T) {
	svc := &stubForecastScores{result: forecastscore.Result{
		Status:  forecastscore.StatusOK,
		Station: &forecastscore.Station{ID: "2A99P", Name: "Glacier Ridge", Network: snowpack.NetworkBC},
		From:    "2026-10-31", To: "2026-12-29",
		Scores: []forecastscore.ModelScore{{Model: "gfs_seamless", DaysAhead: 1}},
	}}
	_, body := getBenchmarkScores(t, svc, tokenFor("uid-1"))
	site := body.Sites[0]
	if site.Status != "no_scored_days" || len(site.Scores) != 0 || site.Station == nil {
		t.Errorf("site = %+v, want no_scored_days with the station and no scores", site)
	}
}

func TestGetBenchmarkScores_GivenNoStation_ThenNoStation(t *testing.T) {
	svc := &stubForecastScores{result: forecastscore.Result{Status: forecastscore.StatusNoStation, Scores: []forecastscore.ModelScore{}}}
	_, body := getBenchmarkScores(t, svc, tokenFor("uid-1"))
	if s := body.Sites[0]; s.Status != "no_station" || s.Station != nil || len(s.Scores) != 0 {
		t.Errorf("site = %+v", s)
	}
}

func TestGetBenchmarkScores_GivenASourceFailsOrTheDailyLimit_ThenThatSiteIsUnavailableIn200(t *testing.T) {
	for name, err := range map[string]error{"failure": errors.New("down"), "daily limit": openmeteo.ErrDailyLimit} {
		t.Run(name, func(t *testing.T) {
			code, body := getBenchmarkScores(t, &stubForecastScores{err: err}, tokenFor("uid-1"))
			if code != http.StatusOK {
				t.Fatalf("status = %d, want 200", code)
			}
			if s := body.Sites[0]; s.Status != "unavailable" || s.Station != nil || s.Scores == nil || len(s.Scores) != 0 {
				t.Errorf("site = %+v", s)
			}
		})
	}
}

func TestGetBenchmarkScores_GivenNoSignIn_Then401AndNothingScored(t *testing.T) {
	svc := &stubForecastScores{}
	code, _ := getBenchmarkScores(t, svc, "")
	if code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", code)
	}
	if svc.calls != 0 {
		t.Errorf("scored %d times without a sign-in", svc.calls)
	}
}

func TestGetBenchmarkScores_GivenNoService_Then502(t *testing.T) {
	code, _ := getBenchmarkScores(t, nil, tokenFor("uid-1"))
	if code != http.StatusBadGateway {
		t.Errorf("status = %d, want 502", code)
	}
}

type wiringSNOTEL struct{ elements []string }

func (s *wiringSNOTEL) GetDailyData(_ string, elements []string, _, _ string) ([]snotel.StationData, error) {
	s.elements = elements
	w0, w1, p0, p1 := 10.0, 10.2, 20.0, 20.5
	return []snotel.StationData{{StationTriplet: "713:CO:SNTL", Data: []snotel.ElementData{
		{StationElement: snotel.StationElement{ElementCode: "WTEQ"}, Values: []snotel.Value{{Date: "2026-12-27", Value: &w0}, {Date: "2026-12-28", Value: &w1}}},
		{StationElement: snotel.StationElement{ElementCode: "PREC"}, Values: []snotel.Value{{Date: "2026-12-27", Value: &p0}, {Date: "2026-12-28", Value: &p1}}},
	}}}, nil
}

// The benchmark's measured water uses the nightly job's rule for a US station (the larger of the pillow and
// gauge gains) and the BC source for a British Columbia one.
func TestNewBenchmarkMeasuredWater_UsesTheLargerOfTwoRuleForSNOTELAndTheBCSource(t *testing.T) {
	us, bc := &wiringSNOTEL{}, &wiringBC{}
	water := newBenchmarkMeasuredWater(us, bc)

	got, err := water.DailyWater(forecastscore.Station{Triplet: "713:CO:SNTL", Network: snowpack.NetworkSNOTEL}, "2026-12-28", "2026-12-28")
	if err != nil {
		t.Fatal(err)
	}
	if len(us.elements) != 2 || got["2026-12-28"] != 0.5 {
		t.Errorf("elements %v, water %v; want WTEQ and PREC, and the gauge's 0.5", us.elements, got)
	}
	got, err = water.DailyWater(forecastscore.Station{ID: "2A99P", Network: snowpack.NetworkBC}, "2026-12-28", "2026-12-28")
	if err != nil || bc.dailyCalls != 1 || got["2026-12-28"] != 0.5 {
		t.Errorf("BC water %v, err %v, calls %d", got, err, bc.dailyCalls)
	}
}
