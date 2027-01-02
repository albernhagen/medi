package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"medi/internal/adminstatus"
	"medi/internal/areas"
	"medi/internal/areas/areastest"
	"medi/internal/avalanche"
	"medi/internal/avalanchehistory"
	"medi/internal/forecastscore"
	"medi/internal/history"
	"medi/internal/officialplaces"
	"medi/internal/places"
	"medi/internal/providers/openmeteo"
	"medi/internal/summary"
	"medi/internal/summary/summarytest"
	"medi/internal/timezone"
	"medi/internal/types"
	"medi/internal/videoforecast"
	"medi/internal/videosummary"
	"medi/internal/weather"
)

// areaTools is /mcp and the site's routes over one store of saved areas, for a friend and the owner. The site's
// summary services are stubs that count every time something asks them, since they can call Claude.
type areaTools struct {
	*mcpFixture
	friend, owner *snowTools
	store         *areastest.Store
	places        *placeProvider
	summaries     *summarytest.Store
	videos        *videoStore
	siteSummaries *stubSummaryService
	siteVideos    *stubVideoSummaries
}

// videoStore is one transcript and the summaries made from it.
type videoStore struct {
	transcript *videoforecast.Transcript
	stored     map[string]videosummary.Summary
	err        error
}

func (s *videoStore) Newest(context.Context) (videoforecast.Transcript, bool, error) {
	if s.transcript == nil {
		return videoforecast.Transcript{}, false, s.err
	}
	return *s.transcript, true, s.err
}

func (s *videoStore) Recent(context.Context, int) ([]videoforecast.Video, error) {
	if s.transcript == nil {
		return nil, s.err
	}
	return []videoforecast.Video{s.transcript.Video}, s.err
}

func (s *videoStore) Get(_ context.Context, key string) (videosummary.Summary, bool, error) {
	out, ok := s.stored[key]
	return out, ok, s.err
}

var errOnlyReads = errors.New("a tool may only read summaries")

func (s *videoStore) Put(context.Context, videosummary.Summary) error { return errOnlyReads }
func (s *videoStore) OfVideo(context.Context, string) ([]videosummary.Summary, error) {
	return nil, s.err
}
func (s *videoStore) Find(context.Context, []string) (map[string]videosummary.Summary, error) {
	return nil, s.err
}
func (s *videoStore) Progress(context.Context, string) (videosummary.Progress, error) {
	return videosummary.Progress{}, errOnlyReads
}
func (s *videoStore) PutProgress(context.Context, string, videosummary.Progress) error {
	return errOnlyReads
}

func newAreaTools(t *testing.T) *areaTools {
	t.Helper()
	f := newMCPFixture(t, mcpTestIssuer)
	official, err := officialplaces.Load()
	if err != nil {
		t.Fatal(err)
	}
	at := &areaTools{mcpFixture: f, store: areastest.NewStore(), places: &placeProvider{}, summaries: &summarytest.Store{}, videos: &videoStore{},
		siteSummaries: &stubSummaryService{}, siteVideos: &stubVideoSummaries{}}
	app := f.app
	app.officialPlaces = official
	app.placesService = places.NewService(at.places, at.places, official, f.clock)
	app.areasService = areas.NewService(at.store, officialAreaPlaces{list: official}, areaLocator{locations: areasLocator{}}, f.clock)
	point := &stubLocationService{fp: testPoint()}
	app.locationService, app.claude.locations = point, point
	app.avalancheService = &stubAvalancheService{forecast: sampleAvalanche()}
	app.snowDepthService = &stubSnowDepthService{}
	app.glanceNow = f.clock
	app.summaryService, app.summaryBundles, app.videoSummaries = at.siteSummaries, &stubBundler{}, at.siteVideos
	app.claudeAreas = claudeAreas{
		areas: app.areasService, today: &stubTodayService{today: sampleToday()},
		bundles:   summary.NewBuilder(summary.Sources{Avalanche: app.avalancheService}, f.clock),
		summaries: at.summaries, transcripts: at.videos, videoSummaries: at.videos,
	}
	at.friend = &snowTools{mcpFixture: f, token: f.connect(t, "friend@example.com").AccessToken}
	at.owner = &snowTools{mcpFixture: f, token: f.connect(t, "owner@example.com").AccessToken}
	return at
}

// save saves a point for a person through the tool and returns the area's ID.
func (at *areaTools) save(t *testing.T, as *snowTools, name string, latitude float64) string {
	t.Helper()
	got, failure := as.call(t, "save_area", fmt.Sprintf(`{"name":%q,"latitude":%v,"longitude":-107}`, name, latitude))
	if failure != "" {
		t.Fatalf("save %s: %s", name, failure)
	}
	return got["saved"].(map[string]any)["id"].(string)
}

// siteAreas is what the Areas page lists for a person.
func (at *areaTools) siteAreas(t *testing.T, email string) []AreaResponse {
	t.Helper()
	var body AreasResponse
	w := at.send(http.MethodGet, "/areas", at.firebaseToken(email), "", "")
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK {
		t.Fatalf("GET /areas: %d %s", w.Code, w.Body)
	}
	return body.Areas
}

func TestSaveArea_GivenAPoint_ThenOnThatPersonsAreasPageAndNobodyElses(t *testing.T) {
	at := newAreaTools(t)
	got, failure := at.friend.call(t, "save_area", `{"name":"Camp","latitude":39.1,"longitude":-107.6,"otherElevations":[{"label":"Ridge","feet":12000}]}`)
	if failure != "" {
		t.Fatal(failure)
	}
	saved := got["saved"].(map[string]any)
	wantFields(t, saved, map[string]any{"name": "Camp", "latitude": 39.1, "longitude": -107.6, "officialPlace": false})

	mine := at.siteAreas(t, "friend@example.com")
	if len(mine) != 1 || mine[0].ID != saved["id"] || mine[0].Name != "Camp" {
		t.Fatalf("the person's Areas page = %+v", mine)
	}
	if e := mine[0].Elevations; len(e) != 2 || e[0].Feet != 10000 || e[1] != (AreaElevation{Label: "Ridge", Feet: 12000}) {
		t.Errorf("elevations = %+v, want the place's own and the ridge", e)
	}
	if theirs := at.siteAreas(t, "owner@example.com"); len(theirs) != 0 {
		t.Errorf("someone else's Areas page = %+v, want none", theirs)
	}

	list, _ := at.friend.call(t, "list_areas", `{}`)
	area := list["areas"].([]any)[0].(map[string]any)
	wantFields(t, area, map[string]any{"id": saved["id"], "name": "Camp"})
	wantFields(t, area["elevations"].([]any)[0].(map[string]any), map[string]any{"feet": 10000.0, "default": true})
	wantFields(t, area["alerts"].(map[string]any)["daily"].(map[string]any), map[string]any{"email": true, "phone": false})
	if list, _ = at.owner.call(t, "list_areas", `{}`); len(list["areas"].([]any)) != 0 {
		t.Errorf("the owner's list = %v, want none", list)
	}
}

func candidate(name, state string, latitude, longitude float64) places.Candidate {
	return places.Candidate{Name: name, OSMKey: "natural", OSMValue: "saddle", State: state, Country: "United States", CountryCode: "US", Latitude: latitude, Longitude: longitude}
}

func TestSaveArea_GivenAName_ThenTheOnePlaceOfThatNameOrAQuestion(t *testing.T) {
	wolfCreek, ski := candidate("Wolf Creek Pass", "Colorado", 37.483, -106.802), candidate("Wolf Creek Ski Area", "Colorado", 37.474, -106.793)
	for name, c := range map[string]struct {
		found []places.Candidate
		ask   string
		place string // the official place it is saved on
		says  []string
	}{
		"one of the name":      {found: []places.Candidate{wolfCreek, ski}, ask: "wolf creek pass", place: "wolf-creek-pass-co"},
		"two of the name":      {found: []places.Candidate{wolfCreek, candidate("Wolf Creek Pass", "Montana", 47, -112)}, ask: "Wolf Creek Pass", says: []string{"nothing was saved", "Colorado", "Montana", "47, -112"}},
		"none of exactly that": {found: []places.Candidate{wolfCreek, ski}, ask: "Wolf Creek", says: []string{"nothing was saved", "Wolf Creek Ski Area"}},
		"nothing found":        {ask: "Nowhere", says: []string{"nothing was saved"}},
		"no name":              {says: []string{"1 to 60 characters"}},
	} {
		t.Run(name, func(t *testing.T) {
			at := newAreaTools(t)
			at.places.candidates = c.found
			_, failure := at.friend.call(t, "save_area", fmt.Sprintf(`{"name":%q}`, c.ask))
			saved := at.siteAreas(t, "friend@example.com")
			if c.place != "" {
				if failure != "" || len(saved) != 1 || saved[0].PlaceID != c.place || saved[0].Latitude != 37.4829 {
					t.Errorf("%q, saved %+v, want on %s", failure, saved, c.place)
				}
				return
			}
			for _, word := range c.says {
				if !strings.Contains(failure, word) {
					t.Errorf("failure %q lacks %q", failure, word)
				}
			}
			if len(saved) != 0 {
				t.Errorf("saved %+v, want nothing", saved)
			}
		})
	}
}

func TestSaveArea_GivenANameAndNoMapSearch_ThenNothingIsSavedEvenWithAnOfficialPlaceOfThatName(t *testing.T) {
	at := newAreaTools(t)
	at.places.err = errors.New("photon is down")
	_, failure := at.friend.call(t, "save_area", `{"name":"Wolf Creek Pass"}`)
	if !strings.Contains(failure, searchUnavailableMessage) {
		t.Errorf("failure = %q, want %q: the map may have another of the name", failure, searchUnavailableMessage)
	}
	if saved := at.siteAreas(t, "friend@example.com"); len(saved) != 0 {
		t.Errorf("saved %+v, want nothing", saved)
	}
}

func TestSaveArea_GivenAPlaceTheyHaveOr25Areas_ThenRefusedWithTheSitesReason(t *testing.T) {
	at := newAreaTools(t)
	const wolfCreek = `{"name":"Wolf Creek Pass","latitude":37.4829,"longitude":-106.8018}`
	if _, failure := at.friend.call(t, "save_area", wolfCreek); failure != "" {
		t.Fatal(failure)
	}
	token := at.firebaseToken("friend@example.com")
	siteSays := func(body string) string {
		var e ErrorResponse
		w := at.send(http.MethodPost, "/areas", token, "application/json", body)
		if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil || w.Code != http.StatusConflict {
			t.Fatalf("POST /areas: %d %s, want 409", w.Code, w.Body)
		}
		return e.Error
	}
	_, failure := at.friend.call(t, "save_area", strings.Replace(wolfCreek, "Wolf Creek Pass", "Another name", 1))
	if want := siteSays(`{"placeId":"wolf-creek-pass-co"}`); failure != want || !strings.Contains(failure, "already saved this place as Wolf Creek Pass") {
		t.Errorf("an official place again: %q, want the site's %q", failure, want)
	}
	at.save(t, at.friend, "Camp", 41)
	if _, failure := at.friend.call(t, "save_area", `{"name":"Camp","latitude":41,"longitude":-107}`); !strings.Contains(failure, "already saved this place as Camp") {
		t.Errorf("a place of their own again: %q", failure)
	}

	for n := 2; n < areas.MaxAreas; n++ {
		at.save(t, at.friend, fmt.Sprintf("Camp %d", n), 42+float64(n)/100)
	}
	_, failure = at.friend.call(t, "save_area", `{"name":"One more","latitude":50,"longitude":-107}`)
	if want := siteSays(`{"name":"One more","latitude":50,"longitude":-107}`); failure != want || !strings.Contains(failure, "most saved areas allowed") {
		t.Errorf("a 26th: %q, want the site's %q", failure, want)
	}
	if saved := at.siteAreas(t, "friend@example.com"); len(saved) != areas.MaxAreas {
		t.Errorf("%d areas, want %d", len(saved), areas.MaxAreas)
	}
}

func TestSaveArea_GivenWrongInputOrAStoreThatFails_ThenTheReasonAndNoDetail(t *testing.T) {
	at := newAreaTools(t)
	for name, c := range map[string]struct{ arguments, want string }{
		"half a point":         {`{"name":"x","latitude":39}`, "both latitude and longitude"},
		"outside":              {`{"name":"Chamonix","latitude":45.9,"longitude":6.9}`, areas.ErrNotCovered.Error()},
		"out of range":         {`{"name":"x","latitude":91,"longitude":-107}`, areas.ErrInvalidPoint.Error()},
		"no name":              {`{"latitude":39,"longitude":-107}`, areas.ErrInvalidName.Error()},
		"too many elevations":  {`{"name":"x","latitude":39,"longitude":-107,"otherElevations":[{"feet":9000},{"feet":9100},{"feet":9200}]}`, areas.ErrTooManyElevations.Error()},
		"elevation off limits": {`{"name":"x","latitude":39,"longitude":-107,"otherElevations":[{"feet":20000}]}`, areas.ErrInvalidElevation.Error()},
	} {
		if _, failure := at.friend.call(t, "save_area", c.arguments); !strings.Contains(failure, c.want) {
			t.Errorf("%s: %q, want %q", name, failure, c.want)
		}
	}
	at.store.Err = errors.New("firestore said secret-detail")
	for tool, arguments := range map[string]string{"save_area": `{"name":"x","latitude":39,"longitude":-107}`, "list_areas": `{}`, "compare_areas": `{}`} {
		if _, failure := at.friend.call(t, tool, arguments); failure == "" || strings.Contains(failure, "secret-detail") {
			t.Errorf("%s: %q, want a reason without the store's words", tool, failure)
		}
	}
}

func TestAreaTools_GivenSomeoneElsesArea_ThenTheSameAnswerAsForNone(t *testing.T) {
	at := newAreaTools(t)
	theirs := at.save(t, at.owner, "The owner's secret spot", 40)
	for _, tool := range []struct{ name, arguments string }{
		{"get_area_summary", `{"areaId":%q}`},
		{"get_area_history", `{"areaId":%q,"from":"2026-12-01","to":"2026-12-02"}`},
		{"get_forecast_scores", `{"areaId":%q}`},
		{"compare_areas", `{"areaIds":[%q]}`},
	} {
		_, real := at.friend.call(t, tool.name, fmt.Sprintf(tool.arguments, theirs))
		_, madeUp := at.friend.call(t, tool.name, fmt.Sprintf(tool.arguments, "AAAAAAAAAAAAAAAAAAAA"))
		if real != areas.ErrNotFound.Error() || real != madeUp {
			t.Errorf("%s: %q for a real one, %q for none", tool.name, real, madeUp)
		}
	}
	if got, _ := at.friend.call(t, "compare_areas", `{}`); len(got["areas"].([]any)) != 0 {
		t.Errorf("compare_areas = %v, want no areas", got)
	}
}

// claudesTestShare is Claude's share of the day's calls, as in production. It is enough for the weather of 25 areas.
const claudesTestShare = openmeteo.DefaultDailyCap * weather.MCPCapShare

// liveCompare gives the site and Claude their own today service over one cache, with budgets of their own.
func (at *areaTools) liveCompare(t *testing.T, host *countingHost) (budget, claudes *openmeteo.DailyBudget) {
	t.Helper()
	host.t, at.now = t, weatherToolNow
	tz, err := timezone.NewService()
	if err != nil {
		t.Fatal(err)
	}
	budget = openmeteo.NewDailyBudget(openmeteo.DefaultDailyCap, at.clock, at.app.logger)
	claudes = budget.Share(claudesTestShare, "mcp")
	opts := openmeteo.CacheOptions{Now: at.clock, Store: newStore()}
	page := openmeteo.NewCachingClient(host, budget, opts, at.app.logger)
	glance := openmeteo.NewCachingClient(host, budget.Share(250, "glance"), opts, at.app.logger)
	at.app.todayService = weather.NewTodayServiceWithProviders(page, glance, tz, 16, at.app.logger, at.clock)
	at.app.claudeAreas.today = weather.NewTodayServiceWithProviders(page, glance.SpendingFrom(claudes), tz, 16, at.app.logger, at.clock)
	at.app.locationService, at.app.claude.locations = passPoints{}, passPoints{}
	return budget, claudes
}

// tableText is a number as the Areas table writes it: lengthNumber and the whole numbers of lib/units.ts.
func tableText(v float64) string {
	if v < 0.95 {
		// Number(v.toFixed(1)): the exact value rounded, without a trailing ".0".
		return strings.TrimSuffix(new(big.Rat).SetFloat64(v).FloatString(1), ".0")
	}
	return strconv.FormatFloat(math.Floor(v+0.5), 'f', -1, 64)
}

func TestCompareAreas_GivenTwoAreas_ThenTheAreasTablesNumbersFromClaudesShare(t *testing.T) {
	at := newAreaTools(t)
	first := at.save(t, at.friend, "First", 39)
	if _, failure := at.friend.call(t, "save_area", `{"name":"Second","latitude":40,"longitude":-107,"otherElevations":[{"label":"Ridge","feet":12000}]}`); failure != "" {
		t.Fatal(failure)
	}
	host := &countingHost{}
	budget, claudes := at.liveCompare(t, host)
	warned := sampleAvalanche()
	warned.Problems = []avalanche.AvalancheProblem{{Name: "Wind Slab", Rank: 1}}
	warned.Notices = []avalanche.Notice{{Kind: avalanche.NoticeWarning}}
	at.app.avalancheService = &stubAvalancheService{forecast: warned}
	at.app.snowpackSummaries = newTestKeeper(&stubSnowSeasonService{season: redMountainSeason()}, nil)

	w := at.send(http.MethodPost, "/mcp", at.friend.token, "application/json", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"compare_areas","arguments":{}}}`)
	var answer struct {
		Result struct{ StructuredContent compareAreasResult }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil || len(answer.Result.StructuredContent.Areas) != 2 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	asked := host.count()
	if spent := claudes.Used(); asked == 0 || spent == 0 || spent != budget.Used() {
		t.Errorf("%d requests, %v from Claude's share and %v in all: want all of it from the share", asked, spent, budget.Used())
	}

	got := answer.Result.StructuredContent
	for _, area := range got.Areas {
		page := at.send(http.MethodGet, "/areas/"+area.ID+"/glance", at.firebaseToken("friend@example.com"), "", "")
		var site AreaGlanceResponse
		if err := json.Unmarshal(page.Body.Bytes(), &site); err != nil || site.Weather.Status != glanceWeatherOK {
			t.Fatalf("the page: %d %s", page.Code, page.Body)
		}
		same := func(what string, value, want float64) {
			t.Helper()
			if text := strconv.FormatFloat(value, 'f', -1, 64); text != tableText(want) {
				t.Errorf("%s, %s = %s, the table shows %s", area.Name, what, text, tableText(want))
			}
		}
		snow := func(what string, value *compareToolSnow, want *AreaGlanceSnowRange) {
			t.Helper()
			if (value == nil) != (want == nil) {
				t.Fatalf("%s: %v, want %v", what, value, want)
			}
			if want != nil {
				same(what, value.Average, want.Average)
				same(what+" likely low", value.LikelyLow, want.LikelyLow)
				same(what+" likely high", value.LikelyHigh, want.LikelyHigh)
				if value.ModelsSplit != want.ModelsSplit {
					t.Errorf("%s split = %v", what, value.ModelsSplit)
				}
			}
		}
		snow("24 hours", area.Next24h, site.Weather.Next24h)
		snow("3 days", area.Next3d, site.Weather.Next3d)
		snow("7 days", area.Next7d, site.Weather.Next7d)
		snow("14 days", area.Next14d, site.Weather.Next14d)
		if area.Next14d == nil || area.Next14d.Models != site.Weather.Next14d.Models || area.Next7d.Models != 0 {
			t.Fatalf("14 days = %+v and 7 days = %+v, want the model count on 14 days only", area.Next14d, area.Next7d)
		}
		if site.Weather.Next7d == nil || len(area.Days) != 3 || len(site.Weather.Days) != 3 {
			t.Fatalf("%d days, 7-day snow %v", len(area.Days), site.Weather.Next7d)
		}
		for i, day := range site.Weather.Days {
			g := area.Days[i]
			if g.Date != day.Date || g.HighF == nil || g.LowF == nil || g.GustMph == nil || g.WindMph == nil || g.Freezing == nil {
				t.Fatalf("day %d = %+v, want every value of %+v", i, g, day)
			}
			for what, pair := range map[string][2]float64{
				"high": {g.HighF.Average, day.High.Average}, "low": {*g.LowF, day.Low.Average}, "gust": {g.GustMph.Average, day.Gust.Average}, "wind": {*g.WindMph, day.Wind.Average},
			} {
				if pair[0] != math.Floor(pair[1]+0.5) {
					t.Errorf("day %d %s = %v, want %v rounded", i, what, pair[0], pair[1])
				}
			}
			if math.Mod(g.Freezing.Average, 100) != 0 || math.Abs(g.Freezing.Average-day.Freezing.Average) > 50 {
				t.Errorf("day %d freezing level = %v, want %v to the nearest 100", i, g.Freezing.Average, day.Freezing.Average)
			}
		}
		d := area.Avalanche
		if d.Status != "rated" || d.Warning != "Avalanche warning" || d.Tomorrow == nil || d.Tomorrow.Level != 3 || d.Tomorrow.Rating != "considerable" || d.Today != nil || !slices.Equal(d.Problems, []string{"Wind Slab"}) {
			t.Errorf("avalanche = %+v", d)
		}
		if p := area.Snowpack; p == nil || *p.Percent != 124 || p.WaterInches != 11.8 || p.Station != "Red Mountain Pass" {
			t.Errorf("snowpack = %+v", p)
		}
		if others := len(area.Others); others != len(site.Elevations)-1 {
			t.Errorf("%d other elevations, the table has %d", others, len(site.Elevations)-1)
		} else if others == 1 {
			snow("the ridge's 7 days", area.Others[0].Next7d, site.Elevations[1].Next7d)
			snow("the ridge's 14 days", area.Others[0].Next14d, site.Elevations[1].Next14d)
			if area.Others[0].Next14d == nil || area.Others[0].Next14d.Models != site.Elevations[1].Next14d.Models {
				t.Errorf("the ridge's 14 days = %+v, want %+v", area.Others[0].Next14d, site.Elevations[1].Next14d)
			}
		}
	}
	if host.count() != asked {
		t.Errorf("the page made %d more requests: it must reuse Claude's answers", host.count()-asked)
	}
	if len(got.SnowpackSources) != 1 || got.WeatherSource.Name != "Open-Meteo" {
		t.Errorf("credits = %+v, %+v", got.SnowpackSources, got.WeatherSource)
	}

	some, _ := at.friend.call(t, "compare_areas", fmt.Sprintf(`{"areaIds":[%q]}`, first))
	if list := some["areas"].([]any); len(list) != 1 || list[0].(map[string]any)["name"] != "First" {
		t.Errorf("one area = %v", some)
	}
}

func TestCompareAreas_GivenClaudesShareIsUsedUp_ThenTheReasonAndTheRestOfTheRowAndTheSiteStillAsks(t *testing.T) {
	at := newAreaTools(t)
	id := at.save(t, at.friend, "First", 39)
	_, claudes := at.liveCompare(t, &countingHost{})
	if err := claudes.Spend(claudesTestShare); err != nil {
		t.Fatal(err)
	}
	got, _ := at.friend.call(t, "compare_areas", `{}`)
	area := got["areas"].([]any)[0].(map[string]any)
	wantFields(t, area, map[string]any{"weatherStatus": "daily_limit", "snowNext7Days": nil})
	if period, ok := area["snowNext14Days"]; ok {
		t.Errorf("14 days = %v, want it left out when there is none", period)
	}
	if reason := area["weatherReason"].(string); !strings.Contains(reason, "daily limit") || area["avalanche"].(map[string]any)["status"] != "rated" {
		t.Errorf("area = %v", area)
	}
	if w := at.send(http.MethodGet, "/areas/"+id+"/glance", at.firebaseToken("friend@example.com"), "", ""); !strings.Contains(w.Body.String(), `"weather":{"status":"ok"`) {
		t.Errorf("the page: %s", w.Body)
	}
}

func TestCompareAreas_GivenTheEvening_ThenTodaysDangerSaysWhereItIsFrom(t *testing.T) {
	for _, tc := range []struct {
		center string
		saved  *avalanche.SavedDay
		level  int
		note   string
	}{
		{"CAIC", savedThisMorning(), 4, endedTodayNote("2026-12-31T16:30:00-07:00")}, {"CAIC", nil, 0, noSavedTodayNote}, {"BTAC", nil, 2, ""},
	} {
		at := newAreaTools(t)
		at.save(t, at.friend, "First", 39)
		at.app.avalancheService, at.app.glanceNow = eveningAt1815(tc.center, tc.saved)
		at.app.timezones = denverTimezone{}
		got, failure := at.friend.call(t, "compare_areas", `{}`)
		if failure != "" {
			t.Fatal(failure)
		}
		danger := got["areas"].([]any)[0].(map[string]any)["avalanche"].(map[string]any)
		level := 0
		if today, ok := danger["today"].(map[string]any); ok {
			level = int(today["level"].(float64))
		}
		note, _ := danger["todayNote"].(string)
		if level != tc.level || note != tc.note || danger["tomorrow"] == nil {
			t.Errorf("%s: today %d, %q, tomorrow %v; want %d, %q", tc.center, level, note, danger["tomorrow"], tc.level, tc.note)
		}
	}
}

func TestCompareAreas_Given25AreasWithEverythingThereIs_ThenAShortAnswerThatNamesWhatIsLeftOut(t *testing.T) {
	at := newAreaTools(t)
	forecast := sampleAvalanche()
	forecast.ForecastURL = "https://avalanche.ca/map/forecasts/b2a14eb464567902bcdf5b0cf1efe870416fee4de1d80d5b1f6d9cbc1b3bd73a"
	forecast.Problems = []avalanche.AvalancheProblem{{Name: "Persistent Slab"}, {Name: "Wind Slab"}, {Name: "Storm Slab"}}
	at.app.avalancheService = &stubAvalancheService{forecast: forecast}
	at.app.snowpackSummaries = newTestKeeper(&stubSnowSeasonService{season: redMountainSeason()}, nil)
	for n := range areas.MaxAreas {
		if _, failure := at.friend.call(t, "save_area", fmt.Sprintf(`{"name":"A mountain pass with quite a long name %d","latitude":%v,"longitude":-107,"otherElevations":[{"label":%q,"feet":11000},{"feet":12000}]}`, n, 37+float64(n)/10, strings.Repeat("long ", 11))); failure != "" {
			t.Fatal(failure)
		}
	}
	at.liveCompare(t, &countingHost{})
	// call fails the test when the answer is over the limit.
	got, failure := at.friend.call(t, "compare_areas", `{}`)
	if failure != "" {
		t.Fatal(failure)
	}
	n := len(got["areas"].([]any))
	leftOut, _ := got["leftOut"].(string)
	// The other elevations' 14 days go before any area does, and the answer says so.
	first := got["areas"].([]any)[0].(map[string]any)
	other := first["otherElevations"].([]any)[0].(map[string]any)
	if _, ok := other["snowNext14Days"]; ok || first["snowNext14Days"] == nil || !strings.Contains(leftOut, "snowNext14Days at otherElevations") {
		t.Errorf("14 days = %v, at the other elevation %v, left out %q", first["snowNext14Days"], other["snowNext14Days"], leftOut)
	}
	if n < 20 || n == areas.MaxAreas || n+strings.Count(leftOut, "A mountain pass") != areas.MaxAreas {
		t.Errorf("%d areas, left out %q", n, leftOut)
	}
	// An area without weather is much shorter, and then the answer may fit with nothing left out.
	for _, a := range got["areas"].([]any) {
		if area := a.(map[string]any); area["weatherStatus"] != glanceWeatherOK {
			t.Errorf("%s: weather %v, want everything there is", area["name"], area["weatherStatus"])
		}
	}
}

func TestTableRounding_GivenNumbers_ThenAsTheAreasTableWritesThem(t *testing.T) {
	for _, c := range []struct{ got, want float64 }{
		{tableInches(0.04), 0}, {tableInches(0.94), 0.9}, {tableInches(0.96), 1}, {tableInches(6.46), 6}, {tableInches(6.5), 7},
		{tableWhole(-2.5), -2}, {tableWhole(-0.4), 0}, {tableTenths(11.84), 11.8},
		// As toFixed(1): 0.35, 0.15 and 0.85 are stored a little under the half, and 0.25 is exactly on it.
		{tableInches(0.35), 0.3}, {tableInches(0.15), 0.1}, {tableInches(0.85), 0.8}, {tableInches(0.25), 0.3}, {tableTenths(0.75), 0.8},
	} {
		if c.got != c.want || math.Signbit(c.got) != math.Signbit(c.want) {
			t.Errorf("got %v, want %v", c.got, c.want)
		}
	}
}

// putSummary stores a summary under the key the site's own sources give the area's point.
func (at *areaTools) putSummary(t *testing.T, madeAt time.Time) {
	t.Helper()
	site, err := summary.NewBuilder(summary.Sources{Avalanche: at.app.avalancheService, Forecast: &stubWeatherService{err: errors.New("down")},
		Locations: &stubLocationService{err: errors.New("down")}}, at.clock).Build(*testPoint())
	if err != nil {
		t.Fatal(err)
	}
	if err := at.summaries.Put(context.Background(), summary.Stored{ShareKey: site.ShareKey, Conditions: *sampleConditions(), InputHash: "another", MadeAt: madeAt, Forecast: summary.ForecastOf(site)}); err != nil {
		t.Fatal(err)
	}
}

func TestGetAreaSummary_GivenWhatIsStored_ThenItAndNothingIsEverAskedOfClaudeOrGemini(t *testing.T) {
	county := testPoint()
	county.Location = types.LocationInfo{County: "San Juan County", State: "Colorado", CountryCode: "us"}
	video := videoforecast.Transcript{Video: videoforecast.Video{ID: "aaaaaaaaaa1", Title: "Mountain Weather Update", PublishedAt: meNow.Add(-time.Hour)}}
	place := videosummary.Place{County: "San Juan County", State: "Colorado", Country: "US"}
	stored := map[string]videosummary.Summary{videosummary.Key(video.Video.ID, place): {VideoID: video.Video.ID, Place: place, Format: videosummary.CurrentFormat,
		Content: videosummary.Content{Takeaway: "Invented snow by Friday."}}}

	for name, c := range map[string]struct {
		prepare        func(at *areaTools)
		summary, tomer string
		note           string
	}{
		"both": {func(at *areaTools) {
			at.putSummary(t, meNow.Add(-7*time.Hour))
			at.videos.transcript, at.videos.stored = &video, stored
		}, "stored", "stored", ""},
		"nothing":              {func(*areaTools) {}, "none", "none", "no current AI summary stored"},
		"a summary of 2 days":  {func(at *areaTools) { at.putSummary(t, meNow.Add(-48*time.Hour)) }, "none", "none", "no current AI summary stored"},
		"a video, not written": {func(at *areaTools) { at.videos.transcript = &video }, "none", "none", "no current AI summary stored"},
		"a video of 10 days ago": {func(at *areaTools) {
			old := video
			old.Video.PublishedAt = meNow.AddDate(0, 0, -10)
			at.videos.transcript, at.videos.stored = &old, stored
		}, "none", "stored", "no current AI summary stored"},
		"the avalanche forecast fails": {func(at *areaTools) {
			at.app.claudeAreas.bundles = summary.NewBuilder(summary.Sources{Avalanche: &stubAvalancheService{err: errors.New("down")}}, at.clock)
		}, "failed", "none", "can't tell"},
		"the stores fail": {func(at *areaTools) {
			at.summaries.Err, at.videos.err = errors.New("secret-detail"), errors.New("secret-detail")
		}, "failed", "failed", "could not be read"},
	} {
		t.Run(name, func(t *testing.T) {
			at := newAreaTools(t)
			at.app.claude.locations = &stubLocationService{fp: county}
			id := at.save(t, at.friend, "Camp", 39)
			c.prepare(at)
			puts := at.summaries.Puts()
			got, failure := at.friend.call(t, "get_area_summary", fmt.Sprintf(`{"areaId":%q}`, id))
			if failure != "" {
				t.Fatal(failure)
			}
			body, _ := json.Marshal(got)
			sum, tomer := got["summary"].(map[string]any), got["chrisTomer"].(map[string]any)
			if sum["status"] != c.summary || tomer["status"] != c.tomer || strings.Contains(string(body), "secret-detail") {
				t.Errorf("answer = %s, want %s and %s", body, c.summary, c.tomer)
			}
			if c.summary == "stored" {
				wantFields(t, sum, map[string]any{"text": "Light snow overnight.", "createdAt": "2026-12-25T05:00:00Z"})
				wantFields(t, tomer["fromVideo"].(map[string]any), map[string]any{"summary": "Invented snow by Friday."})
				// The place to ride isn't rated by today's forecast, so the safety check takes it out.
				if sum["ride"] != nil {
					t.Errorf("ride = %v, want none without a rating for today", sum["ride"])
				}
			} else if note, _ := sum["note"].(string); !strings.Contains(note, c.note) || sum["text"] != nil {
				t.Errorf("summary = %v, want a note with %q", sum, c.note)
			}
			if fromVideo, ok := tomer["fromVideo"].(map[string]any); name == "a video, not written" &&
				(!ok || fromVideo["newestVideo"] == nil || fromVideo["summary"] != nil || !strings.Contains(fmt.Sprint(tomer["note"]), "doesn't mean he said nothing")) {
				t.Errorf("chrisTomer = %v, want the newest video and no claim about it", tomer)
			}
			if at.siteSummaries.calls != 0 || len(at.siteVideos.asked) != 0 || at.summaries.Puts() != puts {
				t.Error("a service that can ask Claude was called, or something was stored")
			}
		})
	}
}

// longHistory answers with a full day for every date, each with a long bottom line.
type longHistory struct {
	from, to string
	lat      float64
	text     string
	err      error
}

func (h *longHistory) Get(_ context.Context, latitude, _ float64, from, to string) (*history.History, error) {
	h.from, h.to, h.lat = from, to, latitude
	out := &history.History{TimeZone: "America/Denver", StationStatus: history.StationNone}
	first, _ := time.Parse(time.DateOnly, from)
	last, _ := time.Parse(time.DateOnly, to)
	for d := first; !d.After(last); d = d.AddDate(0, 0, 1) {
		date := d.Format(time.DateOnly)
		out.Days = append(out.Days, history.Day{Date: date, Avalanche: &history.Avalanches{
			Record: avalanchehistory.Record{ZoneName: "North\u200b San Juan", CenterName: "CAIC", SourceURL: "https://avalanche.state.co.us/", IssuedAt: d, BottomLine: h.text},
			Today:  &avalanchehistory.DangerDay{Date: date, Upper: avalanchehistory.Band{Level: 3}},
		}, Weather: &history.DayWeather{SnowIn: &history.Spread{Mean: 4.123, Min: 1, Max: 9, Models: 7}}})
	}
	return out, h.err
}

func TestGetAreaHistory_GivenALongRange_ThenAtMost31DaysAndHowToAskForMore(t *testing.T) {
	at := newAreaTools(t)
	id := at.save(t, at.friend, "Camp", 39)
	stored := &longHistory{text: "<p>Wind slabs.</p>"}
	at.app.historyService = stored
	ask := func(from, to string) map[string]any {
		t.Helper()
		got, failure := at.friend.call(t, "get_area_history", fmt.Sprintf(`{"areaId":%q,"from":%q,"to":%q}`, id, from, to))
		if failure != "" {
			t.Fatal(failure)
		}
		return got
	}

	got := ask("2026-11-01", "2026-12-20")
	wantFields(t, got, map[string]any{"place": "Camp", "from": "2026-11-01", "to": "2026-12-01"})
	if len(got["days"].([]any)) != 31 || stored.to != "2026-12-01" || stored.lat != 39 {
		t.Errorf("%d days, read %s to %s at %v", len(got["days"].([]any)), stored.from, stored.to, stored.lat)
	}
	if more, _ := got["more"].(string); !strings.Contains(more, "from 2026-12-02 and to 2026-12-20") {
		t.Errorf("more = %q", more)
	}
	day := got["days"].([]any)[0].(map[string]any)
	slab := day["avalanche"].(map[string]any)
	wantFields(t, slab, map[string]any{"bottomLine": "Wind slabs.", "zone": "North San Juan", "center": "CAIC"})
	wantFields(t, slab["danger"].(map[string]any)["upper"].(map[string]any), map[string]any{"level": 3.0, "rating": "considerable"})
	wantFields(t, day["forecastWeather"].(map[string]any)["snowInches"].(map[string]any), map[string]any{"mean": 4.12})
	if day["measured"] != nil {
		t.Errorf("measured = %v, want null", day["measured"])
	}

	// The rest fits, so there is nothing more to ask for.
	if got = ask("2026-12-02", "2026-12-20"); len(got["days"].([]any)) != 19 || got["more"] != nil {
		t.Errorf("%d days, more = %v", len(got["days"].([]any)), got["more"])
	}

	// Long texts are cut, and the answer stays under the limit, which call checks.
	stored.text = strings.Repeat("Wind slabs. ", 1000)
	if got = ask("2026-11-01", "2026-12-20"); got["leftOut"] == nil || len(got["days"].([]any)) < 20 {
		t.Errorf("%d days, left out %v", len(got["days"].([]any)), got["leftOut"])
	}
}

func TestGetAreaHistory_GivenAPointOrWrongInput_ThenItsDaysOrTheReason(t *testing.T) {
	at := newAreaTools(t)
	stored := &longHistory{}
	at.app.historyService = stored
	if got, failure := at.friend.call(t, "get_area_history", `{"name":"The pass","latitude":41,"longitude":-107,"from":"2026-12-01","to":"2026-12-01"}`); failure != "" || got["place"] != "The pass" || stored.lat != 41 {
		t.Errorf("a point: %v %q", got, failure)
	}
	for name, c := range map[string]struct {
		arguments, want string
		err             error
	}{
		"no place":      {`{"from":"2026-12-01","to":"2026-12-02"}`, "areaId, or a latitude", nil},
		"both":          {`{"areaId":"x","latitude":41,"longitude":-107,"from":"2026-12-01","to":"2026-12-02"}`, "not both", nil},
		"half a point":  {`{"latitude":41,"from":"2026-12-01","to":"2026-12-02"}`, "both latitude and longitude", nil},
		"wrong order":   {`{"latitude":41,"longitude":-107,"from":"2026-12-02","to":"2026-12-01"}`, "in order", nil},
		"not a date":    {`{"latitude":41,"longitude":-107,"from":"yesterday","to":"2026-12-01"}`, "YYYY-MM-DD", nil},
		"cap reached":   {`{"latitude":41,"longitude":-107,"from":"2026-12-01","to":"2026-12-01"}`, "00:00 UTC", history.ErrDailyCap},
		"store is down": {`{"latitude":41,"longitude":-107,"from":"2026-12-01","to":"2026-12-01"}`, "can't be read now", errors.New("secret-detail")},
	} {
		stored.err = c.err
		if _, failure := at.friend.call(t, "get_area_history", c.arguments); !strings.Contains(failure, c.want) || strings.Contains(failure, "secret-detail") {
			t.Errorf("%s: %q, want %q", name, failure, c.want)
		}
	}
}

func TestGetForecastScores_GivenAnAreaOrNone_ThenItsScoresOrTheBenchmarkSites(t *testing.T) {
	at := newAreaTools(t)
	id := at.save(t, at.friend, "Camp", 39)
	scored := func(name string) *stubForecastScores {
		return &stubForecastScores{result: forecastscore.Result{Status: forecastscore.StatusOK, Station: &forecastscore.Station{ID: "713", Name: name}, From: "2026-10-31", To: "2026-12-29",
			Scores: []forecastscore.ModelScore{{Model: weather.ModelGfsSeamless, DaysAhead: 1, Score: forecastscore.Score{Days: 54, MeasuredInches: 6.2, ForecastInches: 7.1, Ratio: f64(1.145)}}}}}
	}
	area, benchmark, site := scored("Mesa Lakes"), scored("Mount Abbott"), scored("the site's")
	at.app.claudeAreas.scores, at.app.claudeAreas.benchmark = area, benchmark
	at.app.forecastScoresService, at.app.benchmarkScores = site, site

	for arguments, want := range map[string][2]string{fmt.Sprintf(`{"areaId":%q}`, id): {"Camp", "Mesa Lakes"}, `{}`: {"Rogers Pass", "Mount Abbott"}} {
		got, failure := at.friend.call(t, "get_forecast_scores", arguments)
		if failure != "" {
			t.Fatal(failure)
		}
		first := got["sites"].([]any)[0].(map[string]any)
		wantFields(t, first, map[string]any{"name": want[0], "status": "ok"})
		wantFields(t, first["station"].(map[string]any), map[string]any{"name": want[1]})
		wantFields(t, first["scores"].([]any)[0].(map[string]any), map[string]any{"model": "GFS", "daysAhead": 1.0, "ratio": 1.15})
	}
	if area.lat != 39 || site.calls != 0 {
		t.Errorf("scored latitude %v, and the site's share was asked %d times", area.lat, site.calls)
	}

	area.err = fmt.Errorf("failed: %w", &openmeteo.DailyLimitError{ResetAt: meNow})
	if _, failure := at.friend.call(t, "get_forecast_scores", fmt.Sprintf(`{"areaId":%q}`, id)); !strings.Contains(failure, "daily limit") {
		t.Errorf("at the limit: %q", failure)
	}
	area.err = errors.New("secret-detail")
	if _, failure := at.friend.call(t, "get_forecast_scores", fmt.Sprintf(`{"areaId":%q}`, id)); failure == "" || strings.Contains(failure, "secret-detail") {
		t.Errorf("a failure: %q", failure)
	}
}

type stubAdminStatus struct{ calls, candidateReads int }

func (s *stubAdminStatus) ReadForPage(ctx context.Context) adminstatus.Status {
	s.candidateReads++
	return s.Read(ctx)
}

func (s *stubAdminStatus) Read(context.Context) adminstatus.Status {
	s.calls++
	return adminstatus.Status{DayEndsAt: meNow, Jobs: []adminstatus.JobStatus{{Job: "morning_email", State: "worked", FinishedAt: meNow}},
		Caps: []adminstatus.CapStatus{{Name: adminstatus.Claude, Limit: 40, Used: 7, Known: true}}}
}

func TestGetAdminStatus_GivenTheOwnerOrAnyoneElse_ThenListedAndAnsweredForTheOwnerOnly(t *testing.T) {
	at := newAreaTools(t)
	status := &stubAdminStatus{}
	at.app.adminStatus = status
	const list = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	const call = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_admin_status","arguments":{}}}`

	if w := at.send(http.MethodPost, "/mcp", at.friend.token, "application/json", list); strings.Contains(w.Body.String(), "get_admin_status") || !strings.Contains(w.Body.String(), "save_area") {
		t.Errorf("a friend's list: %s", w.Body)
	}
	refused := at.send(http.MethodPost, "/mcp", at.friend.token, "application/json", call)
	if !strings.Contains(refused.Body.String(), `"error"`) || strings.Contains(refused.Body.String(), "morning_email") || status.calls != 0 {
		t.Errorf("a friend's call: %s, with %d reads", refused.Body, status.calls)
	}

	if w := at.send(http.MethodPost, "/mcp", at.owner.token, "application/json", list); !strings.Contains(w.Body.String(), "get_admin_status") {
		t.Errorf("the owner's list: %s", w.Body)
	}
	got, failure := at.owner.call(t, "get_admin_status", `{}`)
	if failure != "" {
		t.Fatal(failure)
	}
	// Claude gets nothing from another user's areas (MEDI-848).
	if _, ok := got["candidates"]; ok || status.candidateReads != 0 {
		t.Errorf("the tool read the candidate places: %v", got)
	}
	wantFields(t, got["jobs"].([]any)[0].(map[string]any), map[string]any{"job": "morning_email", "state": "worked"})
	wantFields(t, got["caps"].([]any)[0].(map[string]any), map[string]any{"name": "claude", "limit": 40.0, "used": 7.0})
	if body, _ := json.Marshal(got); strings.Contains(string(body), "@") || strings.Contains(string(body), "invite") {
		t.Errorf("the answer names people: %s", body)
	}

	// The tool checks the account itself too, whatever server it is on.
	if _, _, err := at.app.mcpGetAdminStatus(context.Background(), nil, struct{}{}); err == nil {
		t.Error("the tool answered without an account")
	}
}

// A field left out of NewApp would only show as a panic in prod.
func TestNewApp_GivenTheRealWiring_ThenClaudesAreaToolsHaveServicesOfTheirOwn(t *testing.T) {
	app, _, err := newAppForPush(t, "")
	if err != nil {
		t.Fatal(err)
	}
	c := app.claudeAreas
	if c.bundles == nil || c.summaries == nil || c.transcripts == nil || c.videoSummaries == nil {
		t.Errorf("a store is missing: %+v", c)
	}
	// The site's own would spend the site's Open-Meteo calls.
	if c.areas == nil || c.areas == app.areasService || c.today == nil || c.today == app.todayService ||
		c.scores == nil || c.scores == app.forecastScoresService || c.benchmark == nil || c.benchmark == app.benchmarkScores {
		t.Error("a service is missing, or is the site's")
	}
}

// A station 10 miles or more away reads in whole miles on the Areas table (milesText in compare.ts).
func TestCompareAreas_GivenStationsOverAndUnderTenMiles_ThenTheDistancesTheAreasTableShows(t *testing.T) {
	for miles, want := range map[float64]float64{23.4: 23, 10.5: 11, 9.94: 9.9, 0.35: 0.3} {
		got := newCompareToolArea(areas.Area{}, AreaGlanceResponse{
			Station:  &AreaGlanceStation{DistanceMiles: miles},
			Snowpack: &AreaGlanceSnowpack{DistanceMiles: miles},
		})
		if got.Measured.DistanceMiles != want || got.Snowpack.DistanceMiles != want {
			t.Errorf("%g miles: measured %g and snowpack %g, want %g", miles, got.Measured.DistanceMiles, got.Snowpack.DistanceMiles, want)
		}
	}
}
