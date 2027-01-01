package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/docs"
	"medi/internal/auth/authtest"
	"medi/internal/avalanchehistory"
	"medi/internal/avalanchehistory/firestorehistory"
	"medi/internal/avalanchehistory/sources"
	"medi/internal/firestorerest"
	"medi/internal/firestorerest/firestoretest"
	"medi/internal/forecastcheck"
	"medi/internal/forecastcheck/firestorerecords"
	"medi/internal/history"
	"medi/internal/providers/openmeteo"
	"medi/internal/ratelimit"
	"medi/internal/snowpack"
	"medi/internal/summary"
	"medi/internal/summary/firestoresummaries"
	"medi/internal/timezone"
	"medi/internal/weather"

	"github.com/gin-gonic/gin"
)

type stubHistoryService struct {
	history *history.History
	err     error
	calls   int
}

func (s *stubHistoryService) Get(context.Context, float64, float64, string, string) (*history.History, error) {
	s.calls++
	return s.history, s.err
}

// stubStationHistory answers with one station and these days.
type stubStationHistory []snowpack.HistoryDay

func (s stubStationHistory) GetStationHistory(float64, float64, string, string) (*snowpack.StationHistory, error) {
	return &snowpack.StationHistory{Days: s,
		Station:     snowpack.Station{ID: "2A06P", Name: "Mount Revelstoke", Network: snowpack.NetworkBC, ElevationFt: 6017, DistanceMiles: 20.5, URL: snowpack.BCSourceURL},
		Source:      snowpack.Credit{Name: snowpack.BCSourceName, URL: snowpack.BCSourceURL, Attribution: snowpack.BCAttribution},
		Unavailable: []snowpack.HistoryGap{{Field: snowpack.HistoryDepth, From: "2026-12-28", To: "2026-12-28"}}}, nil
}

// getHistory asks as the invited account, through the sign-in check and the rate limit.
func getHistory(t *testing.T, app *App, query string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/history"+query, nil)
	req.Header.Set("Authorization", "Bearer "+authtest.Signed(claims("friend@example.com", nil)))
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, req)
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %s", w.Body)
	}
	return w, body
}

// firestoreInMemory keeps what the adapters write and answers their reads.
func firestoreInMemory(t *testing.T) (*firestorerest.Client, string) {
	t.Helper()
	const root = "projects/demo-medi/databases/(default)/documents/"
	var mu sync.Mutex
	docs := map[string]json.RawMessage{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if strings.HasSuffix(r.URL.Path, ":runQuery") {
			firestoretest.AnswerRange(w, r, docs)
			return
		}
		var body struct {
			Documents []string
			Fields    json.RawMessage
			Writes    []struct {
				Update struct {
					Name   string
					Fields json.RawMessage
				}
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		name := strings.TrimPrefix(r.URL.Path, "/v1/"+root)
		switch {
		case strings.HasSuffix(r.URL.Path, ":batchGet"):
			answers := []map[string]any{}
			for _, d := range body.Documents {
				answers = append(answers, map[string]any{"missing": d})
			}
			_ = json.NewEncoder(w).Encode(answers)
			return
		case strings.HasSuffix(r.URL.Path, ":commit"):
			for _, write := range body.Writes {
				docs[strings.TrimPrefix(write.Update.Name, root)] = write.Update.Fields
			}
		case r.Method == http.MethodPost:
			docs[path.Join(name, r.URL.Query().Get("documentId"))] = body.Fields
		default:
			docs[name] = body.Fields
		}
		_, _ = io.WriteString(w, "{}")
	}))
	t.Cleanup(server.Close)
	host := strings.TrimPrefix(server.URL, "http://")
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	return client, host
}

// refuseOtherHosts fails the test when anything calls a host but the one given.
type refuseOtherHosts struct {
	host string
	next http.RoundTripper
	t    *testing.T
}

func (o refuseOtherHosts) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != o.host {
		o.t.Errorf("called %s", r.URL)
		return nil, errors.New("no network in this test")
	}
	return o.next.RoundTrip(r)
}

// The whole way: what the morning jobs store, from Avalanche Canada's recorded answers, comes back for a point
// on Rogers Pass, with no call to any host but Firestore.
func TestGetHistory_GivenWhatTheJobsStored_ThenEachDaysPartsWithoutCallingASource(t *testing.T) {
	ctx, logger := context.Background(), slog.New(slog.DiscardHandler)
	client, host := firestoreInMemory(t)
	transport := http.DefaultTransport
	http.DefaultTransport = refuseOtherHosts{host: host, next: transport, t: t}
	defer func() { http.DefaultTransport = transport }()
	const lat, lon = 51.3, -117.52
	tz, err := timezone.NewService()
	if err != nil {
		t.Fatal(err)
	}

	morning := func() time.Time { return time.Date(2026, 12, 29, 12, 30, 0, 0, time.UTC) }
	avalanches := firestorehistory.New(client, morning)
	if report, err := avalanchehistory.NewService(sources.NewCanada(sources.Recorded{}), sources.NewUS(sources.Recorded{}), avalanches, logger,
		avalanchehistory.Options{Pause: time.Nanosecond, Now: morning}).Run(ctx); err != nil || report.MapsFailed+report.NotStored > 0 {
		t.Fatal(report, err)
	}
	records := firestorerecords.New(client, morning)
	if err := records.Put(ctx, forecastcheck.Record{Point: openmeteo.RoundPoint(lat, lon), IssueDate: "2026-12-29", TimeZone: "America/Vancouver",
		Models: map[string]forecastcheck.ModelDays{
			weather.ModelGfsSeamless:  {Water: map[int]float64{0: 0.4}, Snow: map[int]float64{0: 5, 1: 99}, Today: weather.DayWeather{GustMph: ptr(40.0), WindFromDeg: ptr(270)}},
			weather.ModelIconSeamless: {Water: map[int]float64{0: 0.2}, Today: weather.DayWeather{GustMph: ptr(25.0), WindFromDeg: ptr(250)}},
		}}); err != nil {
		t.Fatal(err)
	}
	summaries := firestoresummaries.New(client)
	zoneID := "b2a14eb464567902bcdf5b0cf1efe870416fee4de1d80d5b1f6d9cbc1b3bd73a"
	key := summary.ShareKey(&summary.Bundle{TimeZone: "America/Vancouver", Point: summary.Point{Latitude: 51.3, Longitude: -117.52},
		Avalanche: summary.AvalancheSection{Source: "Avalanche Canada", CenterID: "parks-glacier", ZoneID: zoneID}})
	if err := summaries.PutDated(ctx, summary.Point{Latitude: 51.3, Longitude: -117.52}, summary.DatedCopy{ShareKey: key, Date: "2026-12-29"}); err != nil {
		t.Fatal(err)
	}

	app := newMeTestApp(t, authtest.Keys{})
	app.historyService = history.NewService(avalanches, records, summaries,
		stubStationHistory{{Date: "2026-12-28"}, {Date: "2026-12-29", DepthIn: ptr(90.0), NewSnowIn: ptr(0.0), HighF: ptr(33.0)}}, tz, logger, morning)
	w, body := getHistory(t, app, fmt.Sprintf("?latitude=%v&longitude=%v&from=2026-12-28&to=2026-12-29", lat, lon))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	days := body["days"].([]any)
	if len(days) != 2 || body["timeZone"] != "America/Vancouver" || body["from"] != "2026-12-28" || body["stationStatus"] != "ok" {
		t.Fatalf("body = %s", w.Body)
	}
	empty, day := days[0].(map[string]any), days[1].(map[string]any)
	for _, k := range []string{"avalanche", "weather", "station"} {
		if v, has := empty[k]; !has || v != nil {
			t.Errorf("a day with nothing stored has %s = %v, want null", k, v)
		}
	}
	if empty["hasSummary"] != false || day["hasSummary"] != true {
		t.Errorf("hasSummary = %v, %v", empty["hasSummary"], day["hasSummary"])
	}

	forecast := part(t, day, "avalanche")
	if part(t, forecast, "center")["id"] != "parks-glacier" || part(t, forecast, "zone")["id"] != zoneID ||
		!strings.HasPrefix(forecast["url"].(string), "https://avalanche.ca/forecasts/") || forecast["bottomLine"] == "" || forecast["issuedAt"] != "2026-12-28T23:00:00Z" {
		t.Errorf("avalanche = %v", forecast)
	}
	if upper := part(t, part(t, forecast, "danger"), "upper"); upper["level"] != 3.0 || upper["rating"] != "considerable" {
		t.Errorf("upper = %v", upper)
	}
	problems := forecast["problems"].([]any)
	if p := problems[0].(map[string]any); len(problems) != 3 || p["name"] == "" || p["size"] == nil || len(p["locations"].([]any)) == 0 ||
		(p["likelihood"] == nil) == (p["likelihoodText"] == nil) {
		t.Errorf("problems = %v", problems)
	}

	forecastWeather := part(t, day, "weather")
	if g := part(t, forecastWeather, "gustMph"); g["mean"] != 32.5 || g["min"] != 25.0 || g["max"] != 40.0 || g["models"] != 2.0 {
		t.Errorf("gust = %v", g)
	}
	if from := part(t, forecastWeather, "windFrom"); from["meanDegrees"] != 260.0 || from["withinDegrees"] != 10.0 {
		t.Errorf("wind from = %v", from)
	}
	if part(t, forecastWeather, "waterInches")["mean"] != 0.3 || part(t, forecastWeather, "snowInches")["max"] != 5.0 || forecastWeather["lowF"] != nil {
		t.Errorf("weather = %v", forecastWeather)
	}
	if s := part(t, day, "station"); s["depthInches"] != 90.0 || s["newSnowInches"] != 0.0 || s["waterInches"] != nil {
		t.Errorf("station day = %v", s)
	}
	if s := part(t, body, "station"); s["name"] != "Mount Revelstoke" || s["elevationFeet"] != 6017.0 || s["distanceMiles"] != 20.5 ||
		part(t, s, "source")["attribution"] != snowpack.BCAttribution || len(s["unavailable"].([]any)) != 1 {
		t.Errorf("station = %v", s)
	}

	season := part(t, body, "season")
	if part(t, season, "dangerDays")["considerable"] != 1.0 || part(t, season, "dangerDays")["low"] != 0.0 || len(season["problems"].([]any)) != 3 ||
		season["lastAboveFreezing"] != "2026-12-29" || part(t, season, "drySpell")["days"] != 1.0 || len(season["highDays"].([]any)) != 0 {
		t.Errorf("season = %v", season)
	}
}

// Stored days are dated on the calendar of the zone they were stored under. A time zone data update must not
// move a point near Rogers Pass off that calendar, and a range over them holds each day once (ADR-0946).
func TestGetHistory_GivenDaysStoredNearRogersPass_ThenEachComesBackOnce(t *testing.T) {
	ctx, logger := context.Background(), slog.New(slog.DiscardHandler)
	client, _ := firestoreInMemory(t)
	const lat, lon = 51.3015, -117.516
	tz, err := timezone.NewService()
	if err != nil {
		t.Fatal(err)
	}
	now := func() time.Time { return time.Date(2027, 1, 1, 12, 30, 0, 0, time.UTC) }
	records := firestorerecords.New(client, now)
	stored := map[string]float64{"2026-12-30": 0.1, "2026-12-31": 0.2, "2027-01-01": 0.3}
	for date, water := range stored {
		if err := records.Put(ctx, forecastcheck.Record{Point: openmeteo.RoundPoint(lat, lon), IssueDate: date, TimeZone: "America/Vancouver",
			Models: map[string]forecastcheck.ModelDays{weather.ModelGfsSeamless: {Water: map[int]float64{0: water}}}}); err != nil {
			t.Fatal(err)
		}
	}

	app := newMeTestApp(t, authtest.Keys{})
	app.historyService = history.NewService(firestorehistory.New(client, now), records, firestoresummaries.New(client),
		stubStationHistory{}, tz, logger, now)
	w, body := getHistory(t, app, fmt.Sprintf("?latitude=%v&longitude=%v&from=2026-12-29&to=2027-01-01", lat, lon))
	if w.Code != http.StatusOK || body["timeZone"] != "America/Vancouver" {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var dates []string
	for _, d := range body["days"].([]any) {
		day := d.(map[string]any)
		date := day["date"].(string)
		dates = append(dates, date)
		water, has := stored[date]
		if !has {
			if day["weather"] != nil {
				t.Errorf("%s has weather %v, want none", date, day["weather"])
			}
		} else if got := part(t, part(t, day, "weather"), "waterInches")["mean"]; got != water {
			t.Errorf("%s water = %v, want %v", date, got, water)
		}
	}
	if want := []string{"2026-12-29", "2026-12-30", "2026-12-31", "2027-01-01"}; !slices.Equal(dates, want) {
		t.Errorf("days = %v, want %v", dates, want)
	}
}

func TestGetHistory_KeepsRatingsOffTheDangerScaleApart(t *testing.T) {
	band := func(level int, given string) avalanchehistory.Band {
		return avalanchehistory.Band{Level: level, Given: given}
	}
	app := newMeTestApp(t, authtest.Keys{})
	app.historyService = &stubHistoryService{history: &history.History{StationStatus: history.StationNone, Days: []history.Day{
		{Date: "2026-11-20", Avalanche: &history.Avalanches{Today: &avalanchehistory.DangerDay{Upper: band(0, "earlyseason"), Middle: band(0, "norating"), Lower: band(0, "-1")}}},
		{Date: "2026-11-21", Avalanche: &history.Avalanches{Record: avalanchehistory.Record{Problems: []avalanchehistory.Problem{{Name: "Wind Slab", Likelihood: "veryLikely_likely", Sizes: []string{"", ""}}}}}},
	}}}
	_, body := getHistory(t, app, "?latitude=51.3&longitude=-117.52&from=2026-11-20&to=2026-11-21")
	days := body["days"].([]any)
	danger := part(t, part(t, days[0].(map[string]any), "avalanche"), "danger")
	for name, want := range map[string]string{"upper": "earlySeason", "middle": "noRating", "lower": "noRating"} {
		if b := part(t, danger, name); b["level"] != nil || b["rating"] != want {
			t.Errorf("%s = %v, want %s and no level", name, b, want)
		}
	}
	unrated := part(t, days[1].(map[string]any), "avalanche")
	if d, has := unrated["danger"]; !has || d != nil || unrated["expiresAt"] != nil {
		t.Errorf("a forecast that doesn't rate the day = %v", unrated)
	}
	if p := unrated["problems"].([]any)[0].(map[string]any); p["likelihood"] != nil || p["likelihoodText"] != "Very likely to likely" || p["size"] != nil {
		t.Errorf("problem = %v", p)
	}
	if body["station"] != nil || body["stationStatus"] != "none" {
		t.Errorf("station = %v, %v", body["station"], body["stationStatus"])
	}
}

func TestGetHistory_GivenProblemsMediDidNotRead_ThenTheyAreNullAndNotEmpty(t *testing.T) {
	app := newMeTestApp(t, authtest.Keys{})
	app.historyService = &stubHistoryService{history: &history.History{StationStatus: history.StationNone, Days: []history.Day{
		{Date: "2026-12-30", Avalanche: &history.Avalanches{Record: avalanchehistory.Record{ProblemsSkipped: true, BottomLine: "<p>x</p>"}}},
		{Date: "2026-12-31", Avalanche: &history.Avalanches{}},
	}}}
	_, body := getHistory(t, app, "?latitude=37.9&longitude=-107.7&from=2026-12-30&to=2026-12-31")
	days := body["days"].([]any)
	unread := part(t, days[0].(map[string]any), "avalanche")
	if p, has := unread["problems"]; !has || p != nil || unread["bottomLine"] != "<p>x</p>" {
		t.Errorf("problems not read = %v, want null", unread)
	}
	if p, ok := part(t, days[1].(map[string]any), "avalanche")["problems"].([]any); !ok || len(p) != 0 {
		t.Errorf("no problems listed = %v, want an empty list", p)
	}
}

func TestGetHistory_Errors(t *testing.T) {
	const good = "?latitude=37.9&longitude=-107.7&from=2026-12-01&to=2026-12-02"
	for name, tc := range map[string]struct {
		query    string
		err      error
		want     int
		wantCode any
	}{
		"no longitude":  {"?latitude=37.9&from=2026-12-01&to=2026-12-02", nil, http.StatusBadRequest, nil},
		"no last day":   {"?latitude=37.9&longitude=-107.7&from=2026-12-01", nil, http.StatusBadRequest, nil},
		"bad range":     {good, history.ErrInvalidRange, http.StatusBadRequest, nil},
		"bad point":     {good, history.ErrInvalidPoint, http.StatusBadRequest, nil},
		"day's cap":     {good, history.ErrDailyCap, http.StatusServiceUnavailable, "daily_limit"},
		"store refused": {good, errors.New("firestore answered 503"), http.StatusServiceUnavailable, "history_unavailable"},
	} {
		app := newMeTestApp(t, authtest.Keys{})
		app.historyService = &stubHistoryService{err: tc.err}
		w, body := getHistory(t, app, tc.query)
		if w.Code != tc.want || body["code"] != tc.wantCode || strings.Contains(w.Body.String(), "firestore") {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}

func TestGetHistory_GivenNoSignInOrTooManyRequests_ThenNothingIsRead(t *testing.T) {
	const query = "?latitude=37.9&longitude=-107.7&from=2026-12-01&to=2026-12-02"
	app := newMeTestApp(t, authtest.Keys{})
	app.router = gin.New()
	app.limiter = ratelimit.New(1, time.Now)
	app.registerRoutes()
	stub := &stubHistoryService{history: &history.History{}}
	app.historyService = stub
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/history"+query, nil))
	if w.Code != http.StatusUnauthorized || stub.calls != 0 {
		t.Errorf("no sign-in: %d after %d reads", w.Code, stub.calls)
	}
	if w, _ := getHistory(t, app, query); w.Code != http.StatusOK {
		t.Errorf("signed in: %d", w.Code)
	}
	if w, _ := getHistory(t, app, query); w.Code != http.StatusTooManyRequests || stub.calls != 1 {
		t.Errorf("over the limit: %d after %d reads", w.Code, stub.calls)
	}
}

func TestSwagger_ListsHistoryWithItsResponseShape(t *testing.T) {
	doc := docs.SwaggerInfo.ReadDoc()
	for _, want := range []string{`"/history"`, `"main.HistoryResponse"`, `"hasSummary"`, `"dangerDays"`, `"withinDegrees"`} {
		if !strings.Contains(doc, want) {
			t.Errorf("swagger has no %s", want)
		}
	}
}
