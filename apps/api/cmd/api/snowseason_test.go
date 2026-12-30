package main

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medi/docs"
	"medi/internal/snowpack"

	"github.com/gin-gonic/gin"
)

type stubSnowSeasonService struct {
	season *snowpack.SnowSeason
	err    error
}

func (s *stubSnowSeasonService) GetSnowpackSummary(float64, float64) (*snowpack.SnowpackSummary, error) {
	if s.err != nil {
		return nil, s.err
	}
	return &s.season.Summary, nil
}

func (s *stubSnowSeasonService) GetSnowSeason(float64, float64) (*snowpack.SnowSeason, error) {
	return s.season, s.err
}

func getSnowSeason(t *testing.T, svc snowpack.SeasonService, query string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	app := &App{router: gin.New(), logger: slog.New(slog.DiscardHandler), snowSeasonService: svc}
	app.router.GET("/snow/season", app.handleGetSnowSeason)
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/snow/season"+query, nil))
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %s", w.Body)
	}
	return w, body
}

func ptr[T any](v T) *T { return &v }

func redMountainSeason() *snowpack.SnowSeason {
	return &snowpack.SnowSeason{
		Summary: snowpack.SnowpackSummary{
			Station: snowpack.Station{ID: "713", Triplet: "713:CO:SNTL", Network: "SNOTEL", Name: "Red Mountain Pass",
				ElevationFt: 11060, DistanceMiles: 0.5, URL: "https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713"},
			Date: "2026-12-29", WaterIn: 11.8, NormalIn: 9.5, PercentOfNormal: ptr(124),
			Peak: &snowpack.UsualPeak{WaterIn: 25, Month: 4, Day: 25}, PercentOfPeak: ptr(47),
			Normal: snowpack.NormalInfo{Kind: snowpack.NormalKind, Period: snowpack.NormalPeriod},
			Source: snowpack.Credit{Name: snowpack.SourceName, URL: snowpack.SourceURL},
		},
		Season: 2027,
		Days: []snowpack.SeasonDay{
			{Date: "2026-10-01"},
			{Date: "2026-12-29", WaterIn: ptr(11.8), NormalIn: ptr(9.5), P10In: ptr(5.2), P90In: ptr(13.4), MinIn: ptr(0.0), MaxIn: ptr(17.0)},
		},
		PastSeasons: []snowpack.PastSeason{{Season: 2026, Start: "2025-10-01", WaterIn: []*float64{nil, ptr(0.1)},
			PeakIn: 22.4, PeakDate: "2026-04-12", Recent: true, LowestPeak: true}},
		FetchedAt: time.Date(2026, 12, 30, 8, 0, 0, 0, time.FixedZone("UTC-8", -8*3600)),
	}
}

func TestHandleGetSnowSeason_ReturnsStationSummaryNormalDaysAndPastSeasons(t *testing.T) {
	w, body := getSnowSeason(t, &stubSnowSeasonService{season: redMountainSeason()}, "?latitude=37.8989&longitude=-107.7128")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	st := part(t, body, "station")
	if st["id"] != "713" || st["name"] != "Red Mountain Pass" || st["network"] != "SNOTEL" || st["elevationFeet"] != 11060.0 ||
		st["distanceMiles"] != 0.5 || st["url"] != "https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713" {
		t.Errorf("station = %v", st)
	}
	sum := part(t, body, "summary")
	if sum["date"] != "2026-12-29" || sum["waterInches"] != 11.8 || sum["normalInches"] != 9.5 || sum["percentOfNormal"] != 124.0 ||
		sum["percentOfPeak"] != 47.0 {
		t.Errorf("summary = %v", sum)
	}
	if r, has := sum["percentReason"]; !has || r != nil {
		t.Errorf("percentReason = %v, want null", r)
	}
	if peak := sum["usualPeak"].(map[string]any); peak["waterInches"] != 25.0 || peak["month"] != 4.0 || peak["day"] != 25.0 {
		t.Errorf("usualPeak = %v", peak)
	}
	if n := part(t, body, "normal"); n["kind"] != "median" || n["period"] != "1991-2020" || n["years"] != nil {
		t.Errorf("normal = %v", n)
	}
	if body["season"] != 2027.0 || body["seasonLabel"] != "2026-27" {
		t.Errorf("season = %v %v", body["season"], body["seasonLabel"])
	}
	days := body["days"].([]any)
	empty, full := days[0].(map[string]any), days[1].(map[string]any)
	for _, k := range []string{"waterInches", "normalInches", "p10Inches", "p90Inches", "lowestInches", "highestInches"} {
		if v, has := empty[k]; !has || v != nil {
			t.Errorf("an empty day's %s = %v, want null", k, v)
		}
	}
	if full["p10Inches"] != 5.2 || full["p90Inches"] != 13.4 || full["lowestInches"] != 0.0 || full["highestInches"] != 17.0 {
		t.Errorf("Dec 29 = %v", full)
	}
	ps := body["pastSeasons"].([]any)[0].(map[string]any)
	if ps["season"] != 2026.0 || ps["label"] != "2025-26" || ps["start"] != "2025-10-01" || ps["recent"] != true ||
		ps["lowestPeak"] != true || ps["highestPeak"] != false || ps["peakInches"] != 22.4 || ps["peakDate"] != "2026-04-12" {
		t.Errorf("past season = %v", ps)
	}
	if water := ps["waterInches"].([]any); water[0] != nil || water[1] != 0.1 {
		t.Errorf("past water = %v", water)
	}
	if u := part(t, body, "units"); u["water"] != "in" || u["elevation"] != "ft" || u["distance"] != "mi" {
		t.Errorf("units = %v", u)
	}
	if src := part(t, body, "source"); src["name"] != "USDA NRCS SNOTEL" || src["attribution"] != "" {
		t.Errorf("source = %v", src)
	}
	if body["fetchedAt"] != "2026-12-30T16:00:00Z" {
		t.Errorf("fetchedAt = %v", body["fetchedAt"])
	}
}

func TestHandleGetSnowSeason_ABCStationGivesItsYearsAndCreditsTheProvince(t *testing.T) {
	s := redMountainSeason()
	s.Summary.Station = snowpack.Station{ID: "2A06P", Network: snowpack.NetworkBC, Name: "Mount Revelstoke",
		ElevationFt: 6017, DistanceMiles: 3.5, URL: snowpack.BCSourceURL}
	s.Summary.Normal = snowpack.NormalInfo{Kind: snowpack.NormalKind, Period: snowpack.BCNormalPeriod, Years: ptr(32)}
	s.Summary.Source = snowpack.Credit{Name: snowpack.BCSourceName, URL: snowpack.BCSourceURL, Attribution: snowpack.BCAttribution}
	w, body := getSnowSeason(t, &stubSnowSeasonService{season: s}, "?latitude=50.998&longitude=-118.196")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	if st := part(t, body, "station"); st["id"] != "2A06P" || st["network"] != "BC snow station" {
		t.Errorf("station = %v", st)
	}
	if n := part(t, body, "normal"); n["kind"] != "median" || n["period"] != "all years on record" || n["years"] != 32.0 {
		t.Errorf("normal = %v", n)
	}
	src := part(t, body, "source")
	if !strings.Contains(src["name"].(string), "Province of British Columbia") ||
		src["attribution"] != "Contains information licensed under the Open Government Licence - British Columbia." {
		t.Errorf("source = %v", src)
	}
}

func TestHandleGetSnowSeason_TooEarlyGivesNullPercentAndTheReason(t *testing.T) {
	s := redMountainSeason()
	s.Summary.PercentOfNormal, s.Summary.PercentReason, s.Summary.Peak, s.Summary.PercentOfPeak = nil, snowpack.ReasonTooEarly, nil, nil
	_, body := getSnowSeason(t, &stubSnowSeasonService{season: s}, "?latitude=37.8989&longitude=-107.7128")
	sum := part(t, body, "summary")
	if sum["percentOfNormal"] != nil || sum["percentReason"] != "too_early" || sum["usualPeak"] != nil || sum["percentOfPeak"] != nil {
		t.Errorf("summary = %v", sum)
	}
}

func TestHandleGetSnowSeason_Errors(t *testing.T) {
	tests := []struct {
		name     string
		query    string
		err      error
		wantCode int
		wantBody string
	}{
		{"missing longitude", "?latitude=37.9", nil, http.StatusBadRequest, ""},
		{"out of range", "?latitude=91&longitude=1", snowpack.ErrInvalidLatitude, http.StatusBadRequest, ""},
		{"no station", "?latitude=44.27&longitude=-71.30", snowpack.ErrNoNormalStation, http.StatusNotFound, "no_station"},
		{"provider failed", "?latitude=37.9&longitude=-107.7", errors.New("503 from AWDB"), http.StatusBadGateway, "source_failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w, body := getSnowSeason(t, &stubSnowSeasonService{err: tt.err}, tt.query)
			if w.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d: %s", w.Code, tt.wantCode, w.Body)
			}
			if tt.wantBody != "" && body["code"] != tt.wantBody {
				t.Errorf("code = %v, want %s", body["code"], tt.wantBody)
			}
			if strings.Contains(w.Body.String(), "AWDB") {
				t.Errorf("body leaks the provider error: %s", w.Body)
			}
		})
	}
}

func TestSwagger_ListsSnowSeasonWithItsResponseShape(t *testing.T) {
	doc := docs.SwaggerInfo.ReadDoc()
	for _, want := range []string{`"/snow/season"`, `"main.SnowSeasonResponse"`, `"percentOfNormal"`, `"pastSeasons"`, `"p90Inches"`} {
		if !strings.Contains(doc, want) {
			t.Errorf("swagger has no %s", want)
		}
	}
}
