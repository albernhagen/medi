package main

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanche"
	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/caiclog/caicfeedtest"
	"medi/internal/avalanchelog/memorylog"
	"medi/internal/invites"
)

// zoneForecasts is the avalanche service with one answer for each whole degree of latitude. A latitude
// without one makes it panic, and one in hang never answers before release is closed.
type zoneForecasts struct {
	forecasts map[int]*avalanche.AvalancheForecast
	errs      map[int]error
	hang      map[int]bool
	release   chan struct{}
}

func (z *zoneForecasts) GetForecast(latitude, _ float64) (*avalanche.AvalancheForecast, error) {
	if z.hang[int(latitude)] {
		<-z.release
	}
	if err := z.errs[int(latitude)]; err != nil {
		return nil, err
	}
	return z.forecasts[int(latitude)], nil
}

var (
	toolIssued  = time.Date(2026, 12, 25, 23, 30, 0, 0, time.UTC)
	toolExpires = time.Date(2026, 12, 26, 23, 30, 0, 0, time.UTC)
)

func toolForecast() *avalanche.AvalancheForecast {
	day := func(name string, lower, middle, upper avalanche.DangerLevel) avalanche.DangerRating {
		return avalanche.DangerRating{ValidDay: name, Lower: lower, Middle: middle, Upper: upper,
			UpperDetail: avalanche.BandDetail{State: avalanche.StateRated, Display: "3 - Considerable"}}
	}
	later := day("later", 1, 1, 1)
	later.Date = "2026-12-28"
	return &avalanche.AvalancheForecast{
		Zone: avalanche.ForecastZone{Name: "Northern San Juan"}, Center: avalanche.AvalancheCenter{Id: "CAIC", Name: "Invented Center", URL: "https://center.example/"},
		PublishedTime: toolIssued, ExpiresTime: toolExpires, ForecastURL: "https://center.example/forecast", Kind: avalanche.KindForecast,
		Source:        avalanche.Source{Name: "avalanche.org", URL: "https://avalanche.org/"},
		BottomLine:    "<p>Wind slabs are <b>touchy</b> &amp; deep.</p>",
		DangerRatings: []avalanche.DangerRating{day("current", 1, 2, 3), day("tomorrow", 1, 1, 2), later},
		Problems: []avalanche.AvalancheProblem{{Name: "Wind Slab", Rank: 1, Likelihood: avalanche.LikelihoodLikely, Size: avalanche.AvalancheSize{Min: 1, Max: 2},
			Location: []string{"north upper", "east upper", "north middle"}, Discussion: "<p>Problem words.</p>"}},
		Notices:          []avalanche.Notice{{Kind: avalanche.NoticeWarning, Content: "<p>Avalanche warning.</p>"}},
		HazardDiscussion: "<p>Discussion words.</p>", TravelAdvice: []string{"Avoid wind-loaded slopes."},
		Summaries: []avalanche.TextSection{{Title: "Snowpack Summary", Content: "<p>Snowpack words.</p>"}}, Confidence: "Moderate",
	}
}

// newAvalancheTools is /mcp for friend@example.com, who reads CAIC only when readers names them.
func newAvalancheTools(t *testing.T, readers ...string) *snowTools {
	t.Helper()
	tools := newSnowTools(t, nil, nil)
	tools.app.invitesService = invites.NewService(invites.Options{Store: &memoryInvites{}, CAICReaders: readers, Logger: tools.app.logger})
	return tools
}

func toolPlaces(t *testing.T, got map[string]any) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, p := range got["places"].([]any) {
		out = append(out, p.(map[string]any))
	}
	return out
}

// answerText is the answer's text, as Claude reads it.
func (s *snowTools) answerText(tool, arguments string) string {
	w := s.send(http.MethodPost, "/mcp", s.token, "application/json",
		fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, tool, arguments))
	return w.Body.String()
}

func TestGetAvalancheForecast_GivenOnePlace_ThenDangerProblemsTimesAndTheLink(t *testing.T) {
	tools := newAvalancheTools(t)
	tools.app.avalancheService = &stubAvalancheService{forecast: toolForecast()}
	got, failed := tools.call(t, "get_avalanche_forecast", `{"places":[{"name":"Red Mountain Pass","latitude":37.9,"longitude":-107.7}]}`)
	if failed != "" {
		t.Fatal(failed)
	}
	place := toolPlaces(t, got)[0]
	wantFields(t, place, map[string]any{"place": "Red Mountain Pass", "status": "ok"})
	if got["expiredNotice"] != nil || place["expiredNotice"] != nil || got["leftOut"] != nil {
		t.Errorf("a current forecast = %v", got)
	}
	f := part(t, place, "forecast")
	wantFields(t, f, map[string]any{"zone": "Northern San Juan", "forecastUrl": "https://center.example/forecast", "issuedAt": "2026-12-25T23:30:00Z",
		"expiresAt": "2026-12-26T23:30:00Z", "bottomLine": "Wind slabs are touchy & deep.", "fullText": nil})
	days := f["danger"].([]any)
	if len(days) != 2 || days[0].(map[string]any)["day"] != "today" || days[1].(map[string]any)["day"] != "tomorrow" {
		t.Fatalf("danger = %v, want today and tomorrow only", days)
	}
	wantFields(t, part(t, days[0].(map[string]any), "upper"), map[string]any{"level": 3.0, "display": "3 - Considerable"})
	problem := f["problems"].([]any)[0].(map[string]any)
	wantFields(t, problem, map[string]any{"name": "Wind Slab", "likelihood": "likely"})
	if problem["discussion"] != nil {
		t.Errorf("a problem's text without fullText: %v", problem)
	}
	if where := fmt.Sprint(problem["locations"]); where != "[map[aspects:[north east] elevation:upper] map[aspects:[north] elevation:middle]]" {
		t.Errorf("locations = %s", where)
	}
	if notice := f["notices"].([]any)[0].(map[string]any); notice["kind"] != "warning" || notice["text"] != "Avalanche warning." {
		t.Errorf("notice = %v", notice)
	}
}

func TestGetAvalancheForecast_GivenFullText_ThenAllTheCentersWordsForOnePlaceOnly(t *testing.T) {
	tools := newAvalancheTools(t)
	tools.app.avalancheService = &stubAvalancheService{forecast: toolForecast()}
	got, _ := tools.call(t, "get_avalanche_forecast", `{"places":[{"latitude":37.9,"longitude":-107.7}],"fullText":true}`)
	f := part(t, toolPlaces(t, got)[0], "forecast")
	full := part(t, f, "fullText")
	wantFields(t, full, map[string]any{"discussion": "Discussion words.", "confidence": "Moderate"})
	wantFields(t, f["problems"].([]any)[0].(map[string]any), map[string]any{"discussion": "Problem words."})
	if fmt.Sprint(full["summaries"]) != "[map[content:Snowpack words. title:Snowpack Summary]]" || fmt.Sprint(full["travelAdvice"]) != "[Avoid wind-loaded slopes.]" {
		t.Errorf("full text = %v", f)
	}
	for arguments, want := range map[string]string{
		`{"places":[{"latitude":37.9,"longitude":-107.7},{"latitude":38,"longitude":-107}],"fullText":true}`: "one place a call",
		`{"places":[]}`:   "1 to 10 places",
		passArguments(11): "1 to 10 places",
	} {
		if _, failed := tools.call(t, "get_avalanche_forecast", arguments); !strings.Contains(failed, want) {
			t.Errorf("%q, want %q", failed, want)
		}
	}
}

func TestGetAvalancheForecast_GivenTheEvening_ThenTodaysDangerIsFromTheForecastThatEnded(t *testing.T) {
	for _, tc := range []struct {
		name, center string
		saved        *avalanche.SavedDay
		days, note   string
	}{
		{"saved", "CAIC", savedThisMorning(), "[tomorrow later]", "Today's danger is from its earlier forecast, which ended at 2026-12-31T16:30:00-07:00."},
		{"none saved", "CAIC", nil, "[tomorrow later]", noSavedTodayNote},
		{"a morning forecast", "BTAC", savedThisMorning(), "[today tomorrow]", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tools := newAvalancheTools(t)
			tools.app.avalancheService, tools.app.glanceNow = eveningAt1815(tc.center, tc.saved)
			tools.app.timezones = denverTimezone{}
			got, failed := tools.call(t, "get_avalanche_forecast", `{"places":[{"latitude":39.1,"longitude":-107.6}]}`)
			if failed != "" {
				t.Fatal(failed)
			}
			place := toolPlaces(t, got)[0]
			f := part(t, place, "forecast")
			var days []any
			for _, d := range f["danger"].([]any) {
				days = append(days, d.(map[string]any)["day"])
			}
			note, _ := place["note"].(string)
			if fmt.Sprint(days) != tc.days || !strings.HasSuffix(note, tc.note) || (note == "") != (tc.note == "") {
				t.Errorf("days %v, note %q; want %s, %q", days, note, tc.days, tc.note)
			}
			if (f["endedToday"] != nil) != (tc.name == "saved") {
				t.Fatalf("endedToday = %v", f["endedToday"])
			}
			if tc.name == "saved" {
				ended := part(t, f, "endedToday")
				wantFields(t, ended, map[string]any{"endedAt": "2026-12-31T23:30:00Z", "until": "2027-01-01T07:00:00Z"})
				day := part(t, ended, "danger")
				wantFields(t, day, map[string]any{"day": "today", "date": "2026-12-31"})
				wantFields(t, part(t, day, "upper"), map[string]any{"level": 4.0, "rating": "high"})
			}
		})
	}
}

func TestGetAvalancheForecast_GivenAnExpiredForecast_ThenTheAnswerStartsWithThatAndHasNoDanger(t *testing.T) {
	expired, current := toolForecast(), toolForecast()
	expired.Expired = true
	tools := newAvalancheTools(t)
	tools.app.avalancheService = &zoneForecasts{forecasts: map[int]*avalanche.AvalancheForecast{37: current, 38: expired}}
	if text := tools.answerText("get_avalanche_forecast", passArguments(2)); !strings.Contains(text, `"text":"{\"expiredNotice\":\"Expired, so there is no current avalanche forecast for: Place 1.\"`) ||
		!strings.Contains(text, `"structuredContent":{"expiredNotice"`) {
		t.Errorf("the answer doesn't start with the notice: %.600s", text)
	}
	got, _ := tools.call(t, "get_avalanche_forecast", passArguments(2))
	both := toolPlaces(t, got)
	if both[0]["expiredNotice"] != nil {
		t.Errorf("the current forecast has a notice: %v", both[0])
	}
	if notice, _ := both[1]["expiredNotice"].(string); !strings.Contains(notice, "expired at 2026-12-26T23:30:00Z") || len(part(t, both[1], "forecast")["danger"].([]any)) != 0 {
		t.Errorf("expired = %v", both[1])
	}

	expired.ExpiresTime = time.Time{}
	got, _ = tools.call(t, "get_avalanche_forecast", `{"places":[{"latitude":38,"longitude":-107}]}`)
	place := toolPlaces(t, got)[0]
	if notice, _ := place["expiredNotice"].(string); !strings.Contains(notice, "no expiry time") || part(t, place, "forecast")["expiresAt"] != nil {
		t.Errorf("no expiry time = %v", place)
	}
}

func TestGetAvalancheForecast_GivenTenLongForecasts_ThenOneAnswerThatFitsAndSaysWhatWasCut(t *testing.T) {
	long := toolForecast()
	long.BottomLine = "<p>" + strings.Repeat("Günstige Hänge. ", 2_000) + "</p>"
	long.Notices = []avalanche.Notice{{Kind: avalanche.NoticeWarning, Content: long.BottomLine}, {Kind: avalanche.NoticeInfo, Content: long.BottomLine}}
	long.Problems = nil
	for rank := range 5 {
		p := avalanche.AvalancheProblem{Name: "Persistent Slab", Rank: rank + 1, LikelihoodText: "Very likely to almost certain", Size: avalanche.AvalancheSize{Min: 1.5, Max: 3.5}}
		for _, band := range []string{"upper", "middle", "lower"} {
			for _, aspect := range []string{"north", "northeast", "east", "southeast", "south", "southwest", "west", "northwest"} {
				p.Location = append(p.Location, aspect+" "+band)
			}
		}
		long.Problems = append(long.Problems, p)
	}
	tools := newAvalancheTools(t)
	tools.app.avalancheService = &stubAvalancheService{forecast: long}
	// call fails the test for an answer over 60,000 characters.
	got, failed := tools.call(t, "get_avalanche_forecast", passArguments(10))
	if failed != "" || len(toolPlaces(t, got)) != 10 {
		t.Fatalf("%q", failed)
	}
	for i, place := range toolPlaces(t, got) {
		f := part(t, place, "forecast")
		if text := f["bottomLine"].(string); place["place"] != fmt.Sprintf("Place %d", i) || len(f["danger"].([]any)) != 2 || len(f["problems"].([]any)) != 5 ||
			!strings.HasPrefix(text, "Günstige Hänge.") || !strings.HasSuffix(text, avalancheToolCutMark) {
			t.Errorf("place %d = %v", i, place)
		}
	}
	if leftOut, _ := got["leftOut"].(string); !strings.Contains(leftOut, "were cut") {
		t.Errorf("leftOut = %q", leftOut)
	}
}

func TestGetAvalancheForecast_GivenPlacesItCantDo_ThenTheReasonAndTheOthersStillAnswer(t *testing.T) {
	linkOnly := toolForecast()
	linkOnly.LinkOnly, linkOnly.OverallDanger, linkOnly.DangerRatings = true, avalanche.DangerHigh, nil
	textOnly := toolForecast()
	textOnly.DangerRatings = nil
	z := &zoneForecasts{
		forecasts: map[int]*avalanche.AvalancheForecast{37: toolForecast(), 38: linkOnly, 39: textOnly},
		errs: map[int]error{40: avalanche.ErrNoZone, 41: avalanche.ErrOffSeason, 42: avalanche.ErrNoForecast,
			43: errors.New("503 from the map layer"), 44: avalanche.ErrInvalidLatitude},
		hang: map[int]bool{46: true}, release: make(chan struct{}),
	}
	defer close(z.release)
	tools := newAvalancheTools(t)
	tools.app.avalancheService = z
	// 45 panics, on a goroutine recoverMCP can't reach.
	got, _ := tools.call(t, "get_avalanche_forecast", passArguments(9))
	for i, want := range []struct{ status, note string }{
		{"ok", ""}, {"ok", "only on its own site"}, {"ok", "no danger rating"}, {"no_zone", "says nothing about the danger"}, {"off_season", "off-season"},
		{"no_forecast", "no forecast"}, {"failed", "source failed"}, {"failed", "latitude must be between"}, {"failed", "source failed"},
	} {
		place := toolPlaces(t, got)[i]
		note, _ := place["note"].(string)
		if place["status"] != want.status || !strings.Contains(note, want.note) || strings.Contains(note, "503") || (place["forecast"] == nil) != (want.status != "ok") {
			t.Errorf("place %d = %v, want %v", i, place, want)
		}
	}
	if overall := part(t, part(t, toolPlaces(t, got)[1], "forecast"), "overallDanger"); overall["level"] != 4.0 {
		t.Errorf("overallDanger = %v", overall)
	}
	slow := tools.app.avalancheForecastsAt(t.Context(), []snowToolPlace{{Latitude: 37}, {Latitude: 46}}, false, 200*time.Millisecond)
	if slow.Places[0].Status != "ok" || slow.Places[1].Status != "failed" || !strings.Contains(slow.Places[1].Note, "too long") {
		t.Errorf("slow = %+v", slow.Places)
	}
}

// zonesAt is the site's recorded zones at a time.
func zonesAt(t *testing.T, now time.Time) *snowTools {
	t.Helper()
	tools := newAvalancheTools(t)
	tools.app.avalancheZonesService = avalanche.NewZonesServiceWithSources(tools.app.logger, &sampleMapLayer{layer: loadRecordedMapLayer(t)},
		loadRecordedCanadaZones(t), func() time.Time { return now })
	return tools
}

func zoneList(t *testing.T, got map[string]any) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, z := range got["zones"].([]any) {
		out = append(out, z.(map[string]any))
	}
	return out
}

func TestListAvalancheDanger_GivenARegionOrABox_ThenItsZonesWithDangerAndNoOutlines(t *testing.T) {
	tools := zonesAt(t, time.Date(2026, 2, 20, 18, 0, 0, 0, time.UTC))
	for arguments, want := range map[string]struct {
		zones int
		state string
	}{
		`{"region":"caic"}`:     {12, "CO"},
		`{"region":"Colorado"}`: {12, "CO"},
		`{"region":" mt "}`:     {16, "MT"},
		`{"region":"CO","box":{"south":30,"west":-120,"north":36,"east":-100}}`: {0, ""},
	} {
		got, failed := tools.call(t, "list_avalanche_danger", arguments)
		if want.zones == 0 {
			if !strings.Contains(failed, "no avalanche zone matches") || !strings.Contains(failed, "Northwest Avalanche Center") {
				t.Errorf("%s: %q", arguments, failed)
			}
			continue
		}
		zones := zoneList(t, got)
		if len(zones) != want.zones {
			t.Errorf("%s: %d zones, want %d", arguments, len(zones), want.zones)
		}
		for _, z := range zones {
			if z["state"] != want.state || z["zone"] == "" {
				t.Errorf("%s: zone = %v", arguments, z)
			}
		}
		if text := fmt.Sprint(got); strings.Contains(text, "coordinates") || strings.Contains(text, "olygon") {
			t.Errorf("%s: the answer has outlines", arguments)
		}
	}
	// A small box in the San Juans.
	got, _ := tools.call(t, "list_avalanche_danger", `{"box":{"south":37.85,"west":-107.8,"north":37.95,"east":-107.7}}`)
	zones := zoneList(t, got)
	if len(zones) == 0 || len(zones) > 3 || got["expiredNotice"] != nil {
		t.Fatalf("box = %v", got)
	}
	wantFields(t, zones[0], map[string]any{"centerId": "CAIC", "center": "Colorado Avalanche Information Center", "validUntil": "2026-02-21T06:30:00Z"})
	if zones[0]["danger"] == nil || zones[0]["rating"] == "" || zones[0]["latitude"].(float64) < 36 || zones[0]["longitude"].(float64) > -106 {
		t.Errorf("zone = %v", zones[0])
	}

	for arguments, want := range map[string]string{
		`{}`: "a region, a box or both",
		`{"box":{"south":38,"west":-108,"north":37,"east":-107}}`: "south below north",
	} {
		if _, failed := tools.call(t, "list_avalanche_danger", arguments); !strings.Contains(failed, want) {
			t.Errorf("%s: %q, want %q", arguments, failed, want)
		}
	}
}

func TestListAvalancheDanger_GivenExpiredRatings_ThenTheAnswerStartsWithThat(t *testing.T) {
	// The recorded US ratings are from February, and Canada's from this day.
	tools := zonesAt(t, time.Date(2026, 12, 29, 20, 0, 0, 0, time.UTC))
	if text := tools.answerText("list_avalanche_danger", `{"region":"CAIC"}`); !strings.Contains(text, `"text":"{\"expiredNotice\":\"Expired: 12 of these 12 zones`) {
		t.Errorf("the answer doesn't start with the notice: %.400s", text)
	}
	got, _ := tools.call(t, "list_avalanche_danger", `{"region":"CAIC"}`)
	wantFields(t, zoneList(t, got)[0], map[string]any{"danger": nil, "rating": "expired"})

	// The whole map is the longest answer there is; call checks its length.
	got, failed := tools.call(t, "list_avalanche_danger", `{"box":{"south":-90,"west":-180,"north":90,"east":180}}`)
	if zones := zoneList(t, got); failed != "" || len(zones) != 93+25 || got["leftOut"] != nil {
		t.Errorf("%d zones, %q, left out %v", len(zones), failed, got["leftOut"])
	}
	if sources := got["sources"].([]any); len(sources) != 2 || sources[1].(map[string]any)["url"] != "https://avalanche.ca/" {
		t.Errorf("sources = %v", sources)
	}
}

func TestListAvalancheDanger_GivenARatingForTomorrow_ThenItsDateIsThere(t *testing.T) {
	tools := newAvalancheTools(t)
	tools.app.avalancheZonesService = stubZones{zones: &avalanche.ZoneMap{Zones: []avalanche.ZoneOutline{
		{CenterID: "CAIC", Danger: avalanche.DangerModerate, LaterDate: "2027-01-01"}, {CenterID: "BTAC", Danger: avalanche.DangerHigh}}}}
	for region, want := range map[string]any{"CAIC": "2027-01-01", "BTAC": nil} {
		got, _ := tools.call(t, "list_avalanche_danger", fmt.Sprintf(`{"region":%q}`, region))
		if date := zoneList(t, got)[0]["ratingDate"]; date != want {
			t.Errorf("%s: ratingDate = %v, want %v", region, date, want)
		}
	}
}

func TestListAvalancheDanger_GivenNoZonesOrTooMany_ThenItSaysSo(t *testing.T) {
	tools := newAvalancheTools(t)
	tools.app.avalancheZonesService = stubZones{err: avalanche.ErrZonesUnavailable}
	if _, failed := tools.call(t, "list_avalanche_danger", `{"region":"CAIC"}`); !strings.Contains(failed, "can't be read right now") {
		t.Errorf("failed = %q", failed)
	}
	many := &avalanche.ZoneMap{}
	for i := range 100 {
		many.Zones = append(many.Zones, avalanche.ZoneOutline{CenterID: "X", Zone: fmt.Sprint(i, strings.Repeat("x", 1000))})
	}
	tools.app.avalancheZonesService = stubZones{zones: many}
	got, _ := tools.call(t, "list_avalanche_danger", `{"region":"X"}`)
	kept := len(zoneList(t, got))
	if leftOut, _ := got["leftOut"].(string); kept == 0 || kept == 100 || !strings.Contains(leftOut, fmt.Sprintf("%d of the 100 zones", 100-kept)) {
		t.Errorf("%d zones, left out %q", kept, leftOut)
	}
}

func TestListAvalancheDanger_GivenAStatesFullName_ThenThatStatesZonesOnly(t *testing.T) {
	tools := zonesAt(t, time.Date(2026, 2, 20, 18, 0, 0, 0, time.UTC))
	// "wyoming" is also in a center's name, and "washington" in New Hampshire's Mount Washington.
	for region, want := range map[string]struct {
		zones int
		state string
	}{"Wyoming": {7, "WY"}, "Washington": {9, "WA"}, "Montana": {16, "MT"}, "New Hampshire": {1, "NH"}, "Mount Washington": {1, "NH"}} {
		got, failed := tools.call(t, "list_avalanche_danger", fmt.Sprintf(`{"region":%q}`, region))
		if failed != "" {
			t.Errorf("%s: %q", region, failed)
			continue
		}
		zones := zoneList(t, got)
		if len(zones) != want.zones {
			t.Errorf("%s: %d zones, want %d", region, len(zones), want.zones)
		}
		for _, z := range zones {
			if z["state"] != want.state {
				t.Errorf("%s: zone = %v", region, z)
			}
		}
	}
}

func TestListAvalancheDanger_GivenNoMatchAndAFailedSource_ThenItNamesTheSource(t *testing.T) {
	tools := newAvalancheTools(t)
	tools.app.avalancheZonesService = stubZones{zones: &avalanche.ZoneMap{
		Zones: []avalanche.ZoneOutline{{CenterID: "UAC", Center: "Utah Avalanche Center", Zone: "Logan", State: "UT"}},
		Sources: []avalanche.ZoneSource{{ID: avalanche.ZoneSourceAvalancheOrg, Name: "avalanche.org"},
			{ID: avalanche.ZoneSourceAvalancheCanada, Name: avalanche.AvalancheCanadaName, Failed: true}},
	}}
	_, failed := tools.call(t, "list_avalanche_danger", `{"region":"Parks Canada"}`)
	if !strings.Contains(failed, avalanche.AvalancheCanadaName) || !strings.Contains(failed, "can't be read right now") ||
		!strings.Contains(failed, "ask again") || strings.Contains(failed, "Utah") {
		t.Errorf("failed = %q", failed)
	}
}

// hidden is a zero-width space and a Unicode tag character, which can hide instructions from a reader.
const hidden = "\u200b\U000E0041"

func TestAvalancheTools_GivenInvisibleCharactersInOutsideText_ThenNoneReachClaude(t *testing.T) {
	forecast := toolForecast()
	dirty := func(s *string) { *s += hidden }
	for _, s := range []*string{&forecast.Zone.Name, &forecast.Center.Name, &forecast.Center.URL, &forecast.ForecastURL, &forecast.Confidence,
		&forecast.TravelAdvice[0], &forecast.Summaries[0].Title, &forecast.Problems[0].Name, &forecast.Problems[0].Location[0],
		&forecast.DangerRatings[0].DayName, &forecast.DangerRatings[0].UpperDetail.Display} {
		dirty(s)
	}
	forecast.Problems[0].Likelihood, forecast.Problems[0].LikelihoodText = 0, "Likely"+hidden
	forecast.BandNames = avalanche.BandNames{Upper: "Alpine" + hidden, Middle: "Treeline" + hidden, Lower: "Below" + hidden}
	regional := shownRegional()
	regional.discussion.Title += hidden
	zone := avalanche.ZoneOutline{CenterID: "X" + hidden, Center: "Center" + hidden, Zone: "Zone" + hidden, State: "UT" + hidden, Link: "https://center.example/" + hidden}
	report := reportOn("2026-12-24", 1, "words")
	report.URL, report.Instability, report.WeakLayers = "https://center.example/"+hidden, []string{"whumpfing" + hidden}, "facets"+hidden

	tools := newAvalancheTools(t, "friend@example.com")
	tools.app.avalancheService, tools.app.regionalDiscussionService = &stubAvalancheService{forecast: forecast}, regional
	tools.app.avalancheZonesService = stubZones{zones: &avalanche.ZoneMap{Zones: []avalanche.ZoneOutline{zone}}}
	tools.app.avalancheLog = stubAvalancheLog{found: avalanchelog.Found{Reports: []avalanchelog.Nearby{report}}}
	check := func(tool, arguments, want string) {
		t.Helper()
		if text := tools.answerText(tool, arguments); !strings.Contains(text, want) || strings.ContainsAny(text, hidden) {
			t.Errorf("%s: %s", tool, text)
		}
	}
	check("get_avalanche_forecast", `{"places":[{"latitude":37.9,"longitude":-107.7}],"fullText":true}`, "Wind Slab")
	check("list_avalanche_danger", `{"region":"center"}`, "Zone")
	check("list_avalanche_danger", `{"region":"nowhere"}`, "Center")
	check("list_nearby_avalanches", `{"latitude":51.3,"longitude":-117.5}`, "whumpfing")

	forecast.Center.Id = "CAIC"
	check("get_regional_discussion", vailPass, "Central Mountains")
	// The site's own data is left as it was.
	if !strings.HasSuffix(forecast.TravelAdvice[0], hidden) || !strings.HasSuffix(report.Instability[0], hidden) {
		t.Error("the services' data was changed")
	}
}

type stubZones struct {
	zones *avalanche.ZoneMap
	err   error
}

func (s stubZones) GetZones() (*avalanche.ZoneMap, error) { return s.zones, s.err }

// caicTools is /mcp over the made-up CAIC avalanches near Berthoud Pass.
func caicTools(t *testing.T, readers ...string) *snowTools {
	t.Helper()
	site, _ := newCAICTestApp(t, &memoryInvites{}, readers...)
	tools := newAvalancheTools(t, readers...)
	tools.wait(activityNow().Sub(meNow))
	tools.token = tools.connect(t, "friend@example.com").AccessToken
	tools.app.avalancheLog = site.avalancheLog
	return tools
}

const berthoudPass = `{"name":"Berthoud Pass","latitude":39.8,"longitude":-105.78}`

func TestListNearbyAvalanches_GivenACAICReader_ThenEachWithItsDateDistanceAndSource(t *testing.T) {
	tools := caicTools(t, "friend@example.com")
	got, failed := tools.call(t, "list_nearby_avalanches", berthoudPass)
	if failed != "" {
		t.Fatal(failed)
	}
	wantFields(t, got, map[string]any{"place": "Berthoud Pass", "maxMiles": 31.0, "from": "2026-12-19", "to": "2026-12-26", "total": 4.0})
	reports := got["reports"].([]any)
	if len(reports) != 4 || got["limited"] != nil {
		t.Fatalf("answer = %v", got)
	}
	for i, r := range reports {
		report := r.(map[string]any)
		if report["source"] != "Colorado Avalanche Information Center" || report["distanceMiles"] == nil || report["date"] == "" || report["url"] == "" || len(report["avalanches"].([]any)) != []int{1, 0, 1, 0}[i] {
			t.Errorf("report = %v", report)
		}
	}
	first := reports[0].(map[string]any)
	wantFields(t, first, map[string]any{"date": "2026-12-25", "url": "https://avalanche.state.co.us/invented/skier", "incident": true,
		"text": "Made up: one of us set off a slab.\n\nMade up: <b>12 inches</b> deep & 40 feet wide.\nNobody was hurt."})
	cracking, quiet := reports[1].(map[string]any), reports[3].(map[string]any)
	wantFields(t, cracking, map[string]any{"date": "2026-12-24", "weakLayers": "Made up: facets > 2 mm near the ground"})
	wantFields(t, quiet, map[string]any{"approximateLocation": true})
	if got := fmt.Sprint(cracking["instability"], quiet["instability"]); got != "[cracking Moderate collapsing Rumbling] [none]" {
		t.Errorf("instability = %s", got)
	}
	text := tools.answerText("list_nearby_avalanches", berthoudPass)
	for _, leak := range private {
		if strings.Contains(text, leak) {
			t.Errorf("the answer holds %q", leak)
		}
	}
	if logs := tools.log.String(); strings.Contains(logs, "Made up") {
		t.Error("the log has a report's words")
	}
}

func TestListNearbyAvalanches_GivenAnyOtherAccount_ThenNoneOfCAICsAndItSaysSomeAreLimited(t *testing.T) {
	tools := caicTools(t, "owner@example.com")
	got, _ := tools.call(t, "list_nearby_avalanches", berthoudPass)
	if limited, _ := got["limited"].(string); got["total"] != 0.0 || len(got["reports"].([]any)) != 0 || len(got["sources"].([]any)) != 1 ||
		!strings.Contains(limited, "Some records are limited") || !strings.Contains(limited, caicURL) {
		t.Errorf("answer = %v", got)
	}
	// The same answer as from a log that never heard of CAIC, so it doesn't tell whether there are records.
	with := tools.answerText("list_nearby_avalanches", berthoudPass)
	tools.app.avalancheLog = newTestAvalancheLog(noCanada{}, tools.app.logger)
	if without := tools.answerText("list_nearby_avalanches", berthoudPass); with != without {
		t.Errorf("got %s, want %s", with, without)
	}
	// Nothing is limited in Canada.
	got, _ = tools.call(t, "list_nearby_avalanches", `{"latitude":51.3,"longitude":-117.5}`)
	if got["limited"] != nil {
		t.Errorf("limited in Canada: %v", got["limited"])
	}
}

func TestListNearbyAvalanches_GivenTheChoicesCantBeRead_ThenNoneOfCAICs(t *testing.T) {
	tools := caicTools(t)
	tools.app.invitesService = invites.NewService(invites.Options{Logger: tools.app.logger,
		Store: &memoryInvites{emails: []string{"friend@example.com"}, caic: map[string]bool{"friend@example.com": true}, err: errors.New("down")}})
	if got, _ := tools.call(t, "list_nearby_avalanches", berthoudPass); got["total"] != 0.0 || got["limited"] == nil {
		t.Errorf("answer = %v", got)
	}
}

// reportOn is a made-up report at a distance and a day.
func reportOn(day string, miles float64, text string) avalanchelog.Nearby {
	return avalanchelog.Nearby{DistanceKm: miles * 1.609344, Report: avalanchelog.Report{Source: "avcan", ObservedOn: day, Text: text, Instability: []string{"whumpfing"}}}
}

func TestListNearbyAvalanches_GivenDatesAndMiles_ThenOnlyThoseReports(t *testing.T) {
	tools := newAvalancheTools(t)
	tools.app.avalancheLog = stubAvalancheLog{found: avalanchelog.Found{
		Credits: []avalanchelog.Credit{{Info: avalanchelog.Info{ID: "avcan", Name: "Invented Network"}, Status: avalanchelog.StatusOK}},
		Reports: []avalanchelog.Nearby{reportOn("2026-12-24", 1, "new"), reportOn("2026-12-10", 5, "in\u200b range"), reportOn("2026-12-10", 11, "far"), reportOn("2026-12-01", 1, "old")},
	}}
	got, _ := tools.call(t, "list_nearby_avalanches", `{"latitude":51.3,"longitude":-117.5,"maxMiles":10,"from":"2026-12-02","to":"2026-12-20"}`)
	if reports := got["reports"].([]any); got["total"] != 1.0 || len(reports) != 1 {
		t.Fatalf("answer = %v", got)
	}
	wantFields(t, got["reports"].([]any)[0].(map[string]any), map[string]any{"text": "in range", "source": "Invented Network", "distanceMiles": 5.0, "date": "2026-12-10"})

	// Today is December 25 here.
	for arguments, want := range map[string]string{
		`"from":"2026-11-24"`:                   "from 2026-11-25 to 2026-12-25",
		`"to":"2026-12-26"`:                     "from 2026-11-25 to 2026-12-25",
		`"from":"2026-12-03","to":"2026-12-02"`: "in order",
		`"from":"December 3"`:                   "from must be a day",
		`"to":"12/03/2026"`:                     "to must be a day",
		`"maxMiles":32`:                         "at most 31",
		`"maxMiles":0`:                          "over 0",
	} {
		if _, failed := tools.call(t, "list_nearby_avalanches", `{"latitude":51.3,"longitude":-117.5,`+arguments+`}`); !strings.Contains(failed, want) {
			t.Errorf("%s: %q, want %q", arguments, failed, want)
		}
	}
	for _, at := range []string{`"latitude":91,"longitude":0`, `"latitude":0,"longitude":181`} {
		if _, failed := tools.call(t, "list_nearby_avalanches", `{`+at+`}`); !strings.Contains(failed, "must be between") {
			t.Errorf("%s: %q", at, failed)
		}
	}
	tools.app.avalancheLog = stubAvalancheLog{err: errors.New("firestore answered 503")}
	if _, failed := tools.call(t, "list_nearby_avalanches", berthoudPass); !strings.Contains(failed, "can't be read right now") || strings.Contains(failed, "firestore") {
		t.Errorf("failed = %q", failed)
	}
}

// A slide within the caller's miles and days is listed, also when its field report is outside them.
func TestListNearbyAvalanches_GivenAFieldReportOutsideTheLimits_ThenItsAvalancheStays(t *testing.T) {
	tools := caicTools(t, "friend@example.com")
	record := func(id, reportID, day string, latitude float64, avalanches ...avalanchelog.Avalanche) avalanchelog.Report {
		return avalanchelog.Report{Source: avalanchelog.CAIC, SourceID: id, ReportID: reportID, ObservedOn: day, Latitude: latitude, Longitude: -105.78,
			URL: "https://example.invalid/" + id, Text: id, Avalanches: avalanches}
	}
	slide := avalanchelog.Avalanche{Trigger: avalanchelog.TriggerNatural, Aspects: []string{}, Elevations: []string{}}
	store := memorylog.New()
	if err := store.Save(t.Context(), []avalanchelog.Report{
		record("report-far", "report-far", "2026-12-24", 39.9), // about 7 miles north
		record("slide-of-far", "report-far", "2026-12-24", 39.81, slide),
		record("report-late", "report-late", "2026-12-26", 39.8),
		record("slide-of-late", "report-late", "2026-12-23", 39.8, slide),
	}); err != nil {
		t.Fatal(err)
	}
	for _, list := range []string{"caic", "caic_reports"} {
		_ = store.UpdateState(t.Context(), list, func(avalanchelog.State) (avalanchelog.State, bool) {
			return avalanchelog.State{CollectedAt: activityNow(), BackfillPage: 1, BackfilledTo: "2020-01-01"}, true
		})
	}
	tools.app.avalancheLog = newAvalancheLog(avalancheFeeds{canada: noCanada{}, colorado: caicfeedtest.New(t).Client()}, caicfeedtest.UserAgent, tools.app.logger, store, activityNow)

	got, failed := tools.call(t, "list_nearby_avalanches", `{"latitude":39.8,"longitude":-105.78,"maxMiles":5,"to":"2026-12-25"}`)
	if failed != "" {
		t.Fatal(failed)
	}
	var listed []string
	for _, r := range got["reports"].([]any) {
		report := r.(map[string]any)
		listed = append(listed, fmt.Sprintf("%s:%d", report["text"], len(report["avalanches"].([]any))))
	}
	if got["total"] != 2.0 || strings.Join(listed, " ") != "slide-of-far:1 slide-of-late:1" {
		t.Errorf("total %v, listed %v", got["total"], listed)
	}
}

func TestListNearbyAvalanches_GivenTooManyToFit_ThenAnOlderAvalancheOutlivesQuietReports(t *testing.T) {
	found := avalanchelog.Found{}
	for i := range 199 {
		found.Reports = append(found.Reports, reportOn("2026-12-24", float64(i)/10, strings.Repeat("long ", 300)))
	}
	accident := reportOn("2026-12-19", 1, "accident")
	accident.Avalanches = []avalanchelog.Avalanche{{Trigger: avalanchelog.TriggerPerson, Aspects: []string{}, Elevations: []string{}}}
	found.Reports = append(found.Reports, accident)
	tools := newAvalancheTools(t)
	tools.app.avalancheLog = stubAvalancheLog{found: found}
	got, _ := tools.call(t, "list_nearby_avalanches", `{"latitude":51.3,"longitude":-117.5}`)
	reports := got["reports"].([]any)
	if last := reports[len(reports)-1].(map[string]any); len(reports) >= 200 || last["text"] != "accident" {
		t.Errorf("%d reports, the last is from %v", len(reports), last["date"])
	}
}

func TestListNearbyAvalancheDays(t *testing.T) {
	now := time.Date(2026, 12, 25, 23, 0, 0, 0, time.UTC)
	for given, want := range map[[2]string]string{
		{"", ""}:                     "2026-12-18 2026-12-25 7",
		{"", "2026-11-28"}:           "2026-11-25 2026-11-28 30",
		{"2026-12-25", ""}:           "2026-12-25 2026-12-25 0",
		{"2026-11-25", "2026-11-25"}: "2026-11-25 2026-11-25 30",
	} {
		var r listNearbyAvalanchesResult
		days, err := r.setDays(given[0], given[1], now)
		if got := fmt.Sprint(r.From, " ", r.To, " ", days); err != nil || got != want {
			t.Errorf("%v: %s, %v; want %s", given, got, err, want)
		}
	}
}

func TestListNearbyAvalanches_GivenTooManyToFit_ThenTheOldestAreLeftOutAndCounted(t *testing.T) {
	found := avalanchelog.Found{}
	for i := range 230 {
		found.Reports = append(found.Reports, reportOn("2026-12-24", float64(i)/10, strings.Repeat("long ", 300)))
	}
	tools := newAvalancheTools(t)
	tools.app.avalancheLog = stubAvalancheLog{found: found}
	got, _ := tools.call(t, "list_nearby_avalanches", `{"latitude":51.3,"longitude":-117.5}`)
	reports := got["reports"].([]any)
	leftOut, _ := got["leftOut"].(string)
	if len(reports) < 50 || got["total"] != 230.0 || !strings.Contains(leftOut, fmt.Sprintf("%d reports were left out, the oldest without an avalanche first", 230-len(reports))) || !strings.Contains(leftOut, "were cut") {
		t.Errorf("%d reports, total %v, left out %q", len(reports), got["total"], leftOut)
	}
	if first := reports[0].(map[string]any); first["distanceMiles"] != 0.0 || !strings.HasSuffix(first["text"].(string), avalancheToolCutMark) {
		t.Errorf("first = %v", first)
	}
}

const vailPass = `{"name":"Vail Pass","latitude":39.5,"longitude":-106.2}`

func TestGetRegionalDiscussion_GivenACAICReader_ThenItsTextAndTimes(t *testing.T) {
	tools := newAvalancheTools(t, "friend@example.com")
	regional := shownRegional()
	tools.app.avalancheService, tools.app.regionalDiscussionService = &stubAvalancheService{forecast: caicForecast()}, regional
	got, _ := tools.call(t, "get_regional_discussion", vailPass)
	wantFields(t, got, map[string]any{"place": "Vail Pass", "status": "shown", "title": "Central Mountains", "text": "Invented text.",
		"issuedAt": "2026-12-25T23:30:00Z", "expiresAt": "2026-12-26T23:30:00Z"})
	if got["expiredNotice"] != nil || part(t, got, "source")["url"] != caicURL {
		t.Errorf("answer = %v", got)
	}
	if strings.Contains(tools.log.String(), "Invented text") {
		t.Error("the log has CAIC's text")
	}

	regional.discussion.Expired = true
	if text := tools.answerText("get_regional_discussion", vailPass); !strings.Contains(text, `"text":"{\"expiredNotice\":\"This Regional Discussion has expired`) {
		t.Errorf("the answer doesn't start with the notice: %.400s", text)
	}
	regional.discussion.Content = "<p>" + strings.Repeat("Words and words. ", 6_000) + "</p>"
	if got, _ := tools.call(t, "get_regional_discussion", vailPass); got["leftOut"] == nil || !strings.HasSuffix(got["text"].(string), avalancheToolCutMark) {
		t.Errorf("a long text: left out %v", got["leftOut"])
	}
}

// Also right after a reader's tool got the text through the same API.
func TestGetRegionalDiscussion_GivenAnyOtherAccount_ThenTheLinkOnlyAndNoRequestToCAIC(t *testing.T) {
	tools := newAvalancheTools(t, "owner@example.com")
	regional := shownRegional()
	tools.app.avalancheService, tools.app.regionalDiscussionService = &stubAvalancheService{forecast: caicForecast()}, regional
	friend := tools.token
	tools.token = tools.connect(t, "owner@example.com").AccessToken
	if got, _ := tools.call(t, "get_regional_discussion", vailPass); got["status"] != "shown" || regional.calls != 1 {
		t.Fatalf("the reader got %v after %d requests", got, regional.calls)
	}
	tools.token = friend
	got, _ := tools.call(t, "get_regional_discussion", vailPass)
	wantFields(t, got, map[string]any{"status": "link_only", "issuedAt": nil, "expiresAt": nil})
	if part(t, got, "source")["url"] != caicURL || regional.calls != 1 {
		t.Errorf("answer = %v after %d requests to CAIC, want the reader's 1", got, regional.calls)
	}
	if text := tools.answerText("get_regional_discussion", vailPass); strings.Contains(text, "Invented text") || strings.Contains(text, "Central Mountains") {
		t.Errorf("the answer has CAIC's text: %s", text)
	}
}

func TestGetRegionalDiscussion_GivenNoText_ThenTheStatusAndTheLink(t *testing.T) {
	other := &avalanche.AvalancheForecast{Center: avalanche.AvalancheCenter{Id: "UAC"}}
	for status, tc := range map[string]struct {
		forecasts *stubAvalancheService
		err       error
		asked     int
	}{
		"not_caic": {&stubAvalancheService{forecast: other}, nil, 0},
		"paused":   {&stubAvalancheService{forecast: caicForecast()}, avalanche.ErrDiscussionPaused, 1},
		"none":     {&stubAvalancheService{forecast: caicForecast()}, avalanche.ErrNoDiscussion, 1},
		"failed":   {&stubAvalancheService{forecast: caicForecast()}, errors.New("reset"), 1},
	} {
		tools := newAvalancheTools(t, "friend@example.com")
		regional := &stubRegionalService{err: tc.err}
		tools.app.avalancheService, tools.app.regionalDiscussionService = tc.forecasts, regional
		got, _ := tools.call(t, "get_regional_discussion", vailPass)
		if note, _ := got["note"].(string); got["status"] != status || note == "" || part(t, got, "source")["url"] != caicURL || regional.calls != tc.asked || strings.Contains(note, "reset") {
			t.Errorf("%s: %v after %d requests", status, got, regional.calls)
		}
	}
	tools := newAvalancheTools(t, "friend@example.com")
	tools.app.avalancheService = &stubAvalancheService{err: avalanche.ErrInvalidLatitude}
	if _, failed := tools.call(t, "get_regional_discussion", `{"latitude":91,"longitude":0}`); !strings.Contains(failed, "latitude must be between") {
		t.Errorf("failed = %q", failed)
	}
}

func TestAvalancheTools_DescriptionsAskForTheLinkAndNoSafetyDecision(t *testing.T) {
	tools := newAvalancheTools(t)
	list := tools.send(http.MethodPost, "/mcp", tools.token, "application/json", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`).Body.String()
	for _, name := range []string{"get_avalanche_forecast", "list_avalanche_danger", "list_nearby_avalanches", "get_regional_discussion",
		// The area tools that give a center's words or ratings.
		"compare_areas", "get_area_summary", "get_area_history"} {
		if !strings.Contains(list, `"name":"`+name+`"`) {
			t.Errorf("no tool %s", name)
		}
	}
	for _, want := range []string{"give its link", "Never present this as a safety decision"} {
		if n := strings.Count(list, want); n != 7 {
			t.Errorf("%q is in %d descriptions, want 7", want, n)
		}
	}
	if !slices.IsSortedFunc(avalancheTextLimits, func(a, b int) int { return b - a }) {
		t.Error("the text limits don't go down")
	}
}
