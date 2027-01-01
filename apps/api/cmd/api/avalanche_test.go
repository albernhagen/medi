package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanche"

	"github.com/gin-gonic/gin"
)

type stubAvalancheService struct {
	forecast *avalanche.AvalancheForecast
	err      error
}

func (s *stubAvalancheService) GetForecast(latitude, longitude float64) (*avalanche.AvalancheForecast, error) {
	return s.forecast, s.err
}

func TestGetAvalancheForecast_GivenTheEvening_ThenTodaysDangerIsApartFromTheNewForecasts(t *testing.T) {
	for _, tc := range []struct {
		center string
		saved  *avalanche.SavedDay
		want   string
	}{
		{"CAIC", savedThisMorning(), `"endedToday":{"danger":{"day":"today","date":"2026-12-31","label":"","lower":{"level":2,`},
		{"CAIC", nil, `"endedToday":null`},
		{"BTAC", savedThisMorning(), `"endedToday":null`},
	} {
		svc, _ := eveningAt1815(tc.center, tc.saved)
		w := httptest.NewRecorder()
		newAvalancheTestApp(svc).router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/avalanche/forecast?latitude=39.1&longitude=-107.6", nil))
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), tc.want) || strings.Count(w.Body.String(), `"date":null`) != 2 {
			t.Errorf("%s: %d %s, want %s beside the forecast's own two days", tc.center, w.Code, w.Body, tc.want)
		}
	}
}

func newAvalancheTestApp(svc avalanche.Service) *App {
	gin.SetMode(gin.TestMode)
	app := &App{router: gin.New(), logger: slog.New(slog.DiscardHandler), avalancheService: svc}
	app.router.GET("/avalanche/forecast", app.handleGetAvalancheForecast)
	return app
}

func getAvalanche(t *testing.T, app *App, query string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/avalanche/forecast"+query, nil))
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %s", w.Body)
	}
	return w, body
}

func sampleForecast() *avalanche.AvalancheForecast {
	return &avalanche.AvalancheForecast{
		Zone:             avalanche.ForecastZone{Id: "2690", Name: "Aspen", State: "CO", URL: "https://example.org/aspen"},
		Center:           avalanche.AvalancheCenter{Id: "CAIC", Name: "Colorado Avalanche Information Center"},
		PublishedTime:    time.Date(2026, 2, 19, 23, 30, 0, 0, time.UTC),
		ExpiresTime:      time.Date(2026, 2, 20, 23, 30, 0, 0, time.UTC),
		Author:           "Ben Pritchett",
		BottomLine:       "<p>Travel in avalanche terrain is not recommended.</p>",
		HazardDiscussion: "<p>The whole discussion.</p>",
		DangerRatings: []avalanche.DangerRating{
			{ValidDay: "current", Lower: avalanche.DangerNone, Middle: avalanche.DangerHigh, Upper: avalanche.DangerExtreme},
			{ValidDay: "tomorrow", Lower: avalanche.DangerConsiderable, Middle: avalanche.DangerConsiderable, Upper: avalanche.DangerConsiderable},
		},
		Problems: []avalanche.AvalancheProblem{{
			Name: "Persistent Slab", Rank: 1, Likelihood: avalanche.LikelihoodVeryLikely,
			Location: []string{"north upper", "northeast middle"}, Size: avalanche.AvalancheSize{Min: 1, Max: 2},
			Discussion: "<p>Weak layers.</p>",
		}},
		ForecastURL: "https://avalanche.state.co.us/forecasts/aspen",
	}
}

func TestHandleGetAvalancheForecast_ReturnsForecast(t *testing.T) {
	w, body := getAvalanche(t, newAvalancheTestApp(&stubAvalancheService{forecast: sampleForecast()}), "?latitude=39.1&longitude=-107.6")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body)
	}
	for _, key := range []string{"zone", "center", "author", "issuedAt", "expiresAt", "bottomLine", "discussion", "forecastUrl", "problems"} {
		if _, ok := body[key]; !ok {
			t.Errorf("response has no %q", key)
		}
	}
	if body["expired"] != false {
		t.Errorf("expired = %v, want false", body["expired"])
	}
	danger := body["danger"].([]any)
	if len(danger) != 2 {
		t.Fatalf("danger days = %d, want 2", len(danger))
	}
	today := danger[0].(map[string]any)
	if today["day"] != "today" {
		t.Errorf("day = %v, want today", today["day"])
	}
	lower := today["lower"].(map[string]any)
	if lower["level"] != nil || lower["rating"] != "noRating" {
		t.Errorf("lower = %v, want no rating with a null level", lower)
	}
	upper := today["upper"].(map[string]any)
	if upper["level"] != float64(5) || upper["rating"] != "extreme" {
		t.Errorf("upper = %v, want level 5 extreme", upper)
	}
	problem := body["problems"].([]any)[0].(map[string]any)
	if problem["likelihood"] != "veryLikely" || problem["rank"] != float64(1) {
		t.Errorf("problem = %v", problem)
	}
	loc := problem["locations"].([]any)[1].(map[string]any)
	if loc["aspect"] != "northeast" || loc["elevation"] != "middle" {
		t.Errorf("location = %v, want northeast middle", loc)
	}
}

func TestHandleGetAvalancheForecast_ExpiredHasNoDanger(t *testing.T) {
	f := sampleForecast()
	f.Expired = true // the handler must not trust ratings left on an expired forecast
	_, body := getAvalanche(t, newAvalancheTestApp(&stubAvalancheService{forecast: f}), "?latitude=39.1&longitude=-107.6")
	if body["expired"] != true {
		t.Errorf("expired = %v, want true", body["expired"])
	}
	if danger, ok := body["danger"].([]any); !ok || len(danger) != 0 {
		t.Errorf("danger = %v, want an empty list", body["danger"])
	}
}

func TestHandleGetAvalancheForecast_LinkOnly(t *testing.T) {
	f := sampleForecast()
	f.Kind, f.LinkOnly, f.OverallDanger, f.DangerRatings = avalanche.KindForecast, true, avalanche.DangerModerate, nil
	_, body := getAvalanche(t, newAvalancheTestApp(&stubAvalancheService{forecast: f}), "?latitude=39.1&longitude=-107.6")
	overall, _ := body["overallDanger"].(map[string]any)
	if body["linkOnly"] != true || body["kind"] != "forecast" || overall["rating"] != "moderate" {
		t.Errorf("linkOnly=%v kind=%v overallDanger=%v, want true, forecast and moderate", body["linkOnly"], body["kind"], overall)
	}

	f.Expired = true
	_, body = getAvalanche(t, newAvalancheTestApp(&stubAvalancheService{forecast: f}), "?latitude=39.1&longitude=-107.6")
	if body["overallDanger"] != nil {
		t.Errorf("expired overallDanger = %v, want null", body["overallDanger"])
	}
}

func TestHandleGetAvalancheForecast_Answers(t *testing.T) {
	tests := []struct {
		err      error
		status   int
		wantCode string
	}{
		{fmt.Errorf("wrapped: %w", avalanche.ErrNoZone), http.StatusNotFound, "no_zone"},
		{avalanche.ErrOffSeason, http.StatusNotFound, "off_season"},
		{avalanche.ErrNoForecast, http.StatusNotFound, "no_forecast"},
		{fmt.Errorf("%w: connection refused", avalanche.ErrSourceFailed), http.StatusBadGateway, "source_failed"},
		{errors.New("anything else"), http.StatusBadGateway, "source_failed"},
		{avalanche.ErrInvalidLatitude, http.StatusBadRequest, ""},
	}
	for _, tt := range tests {
		t.Run(tt.err.Error(), func(t *testing.T) {
			w, body := getAvalanche(t, newAvalancheTestApp(&stubAvalancheService{err: tt.err}), "?latitude=39.1&longitude=-107.6")
			if w.Code != tt.status {
				t.Errorf("status = %d, want %d", w.Code, tt.status)
			}
			if tt.wantCode != "" && body["code"] != tt.wantCode {
				t.Errorf("code = %v, want %s", body["code"], tt.wantCode)
			}
		})
	}
}

func TestHandleGetAvalancheForecast_FailureHidesDetail(t *testing.T) {
	_, body := getAvalanche(t, newAvalancheTestApp(&stubAvalancheService{err: errors.New("status 500: secret body")}), "?latitude=39.1&longitude=-107.6")
	if body["error"] != "the avalanche forecast source failed" {
		t.Errorf("error = %v, want the fixed message", body["error"])
	}
}

func TestHandleGetAvalancheForecast_RejectsMissingCoordinates(t *testing.T) {
	app := newAvalancheTestApp(&stubAvalancheService{forecast: sampleForecast()})
	for _, query := range []string{"", "?latitude=39.1", "?longitude=-107.6", "?latitude=abc&longitude=1"} {
		w, _ := getAvalanche(t, app, query)
		if w.Code != http.StatusBadRequest {
			t.Errorf("query %q: status = %d, want 400", query, w.Code)
		}
	}
}

func TestHandleGetAvalancheForecast_AcceptsZeroCoordinates(t *testing.T) {
	w, _ := getAvalanche(t, newAvalancheTestApp(&stubAvalancheService{err: avalanche.ErrNoZone}), "?latitude=0&longitude=0")
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404 (no zone), not 400", w.Code)
	}
}

func TestAvalancheForecast_GivenACanadianForecast_ThenItsDaysStatesAndTextsAreReturned(t *testing.T) {
	f := &avalanche.AvalancheForecast{
		Zone:          avalanche.ForecastZone{Id: "abc-long-id", Name: "Glacier National Park", URL: "https://avalanche.ca/forecasts/glacier"},
		Center:        avalanche.AvalancheCenter{Id: "parks-glacier", Name: "Parks Canada"},
		PublishedTime: time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC),
		ExpiresTime:   time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC),
		Kind:          avalanche.KindForecast,
		ForecastURL:   "https://avalanche.ca/forecasts/glacier",
		Source:        avalanche.Source{Name: "Avalanche Canada", URL: "https://avalanche.ca/"},
		BandNames:     avalanche.BandNames{Upper: "Alpine", Middle: "Treeline", Lower: "Below Treeline"},
		Confidence:    "Moderate",
		TravelAdvice:  []string{"Avoid avalanche terrain."},
		Summaries:     []avalanche.TextSection{{Title: "Snowpack Summary", Content: "<p>40 cm.</p>"}},
		Notices:       []avalanche.Notice{{Kind: avalanche.NoticeWarning, Content: "<p>Warning.</p>"}},
		OtherForecast: &avalanche.Link{Name: "Border Zone", URL: "https://example.org/border"},
		DangerRatings: []avalanche.DangerRating{{
			ValidDay: "current", Date: "2026-12-26", DayName: "Saturday",
			Upper: avalanche.DangerConsiderable, UpperDetail: avalanche.BandDetail{State: avalanche.StateRated, Display: "3 - Considerable"},
			MiddleDetail: avalanche.BandDetail{State: avalanche.StateEarlySeason, Display: "Early Season"},
			LowerDetail:  avalanche.BandDetail{State: avalanche.StateUnknown, Display: "Spring"},
		}, {ValidDay: "later", Date: "2026-12-28", DayName: "Monday"}},
		Problems: []avalanche.AvalancheProblem{{Name: "Storm Slab", Rank: 1, LikelihoodText: "Very likely to likely"}},
	}
	w, body := getAvalanche(t, newAvalancheTestApp(&stubAvalancheService{forecast: f}), "?latitude=51.3&longitude=-117.5")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	got, _ := json.Marshal(body)
	for _, want := range []string{
		`"id":"abc-long-id"`,
		`"source":{"name":"Avalanche Canada","url":"https://avalanche.ca/"}`,
		`"bandNames":{"lower":"Below Treeline","middle":"Treeline","upper":"Alpine"}`,
		`"confidence":"Moderate"`,
		`"travelAdvice":["Avoid avalanche terrain."]`,
		`"kind":"warning"`,
		`"otherForecast":{"name":"Border Zone","url":"https://example.org/border"}`,
		`"date":"2026-12-26","day":"today","label":"Saturday"`,
		`"upper":{"display":"3 - Considerable","level":3,"rating":"considerable"}`,
		`"middle":{"display":"Early Season","level":null,"rating":"earlySeason"}`,
		`"lower":{"display":"Spring","level":null,"rating":"unknown"}`,
		`"day":"later"`,
		`"likelihood":null,"likelihoodText":"Very likely to likely"`,
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("body lacks %s\n%s", want, got)
		}
	}
}
