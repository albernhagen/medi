package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medi/internal/providers/snotel"
	"medi/internal/snowpack"
)

// toolNow is 2026-12-30 07:00 at stations dated in UTC-8.
var toolNow = time.Date(2026, 12, 30, 15, 0, 0, 0, time.UTC)

// passSnotel is SNOTEL with one station a degree of latitude from 37 to 46, all at longitude -107. The stations
// in broken fail; those in hang answer only when release is closed.
type passSnotel struct {
	broken, hang map[string]bool
	release      chan struct{}
}

func passTriplet(i int) string { return fmt.Sprintf("%d:CO:SNTL", 100+i) }

func (p *passSnotel) GetSnowDepthStations() ([]snotel.Station, error) {
	var out []snotel.Station
	for i := range 10 {
		out = append(out, snotel.Station{StationTriplet: passTriplet(i), StationID: fmt.Sprint(100 + i), NetworkCode: "SNTL",
			Name: fmt.Sprintf("Pass %d", i), Elevation: 10000 + float64(i), Latitude: 37 + float64(i), Longitude: -107, DataTimeZone: -8})
	}
	return out, nil
}

func (p *passSnotel) GetDailySnowDepth(string, string, string) ([]snotel.StationData, error) {
	return nil, errors.New("not used")
}

func (p *passSnotel) GetDailyData(triplet string, _ []string, _, _ string) ([]snotel.StationData, error) {
	return []snotel.StationData{{StationTriplet: triplet, Data: []snotel.ElementData{{
		StationElement: snotel.StationElement{ElementCode: snotel.SnowDepthElement},
		Values:         []snotel.Value{{Date: "2026-12-29", Value: ptr(44.0)}},
	}}}}, nil
}

func (p *passSnotel) GetDailyDataForMap([]string, []string, string, string) ([]snotel.StationData, error) {
	return nil, errors.New("not used")
}

// RecentWater is the normals source: 11.8 inches against 9.5 on December 29.
func (p *passSnotel) RecentWater(st snowpack.Station, _, _ string) (snowpack.RecentWater, error) {
	if p.hang[st.Triplet] {
		<-p.release
	}
	if p.broken[st.Triplet] {
		return snowpack.RecentWater{}, errors.New("503 from AWDB")
	}
	return snowpack.RecentWater{Days: []snowpack.NormalDay{{Date: "2026-12-29", WaterIn: ptr(11.8), NormalIn: ptr(9.5)}},
		Peak: &snowpack.UsualPeak{WaterIn: 25, Month: 4, Day: 25}}, nil
}

func (p *passSnotel) WaterRecord(snowpack.Station, string) (snowpack.WaterRecord, error) {
	return snowpack.WaterRecord{}, errors.New("not used")
}

// recordNet is a province's network: one station with 1 inch more water each year since 2010.
type recordNet struct{ station snowpack.NetworkStation }

func (n recordNet) Stations() ([]snowpack.NetworkStation, error) {
	return []snowpack.NetworkStation{n.station}, nil
}

func (n recordNet) WaterHistory(string) ([]snowpack.WaterValue, error) {
	var out []snowpack.WaterValue
	for d := time.Date(2010, 10, 1, 0, 0, 0, 0, time.UTC); d.Before(toolNow); d = d.AddDate(0, 0, 1) {
		out = append(out, snowpack.WaterValue{Date: d.Format("2006-01-02"), WaterIn: float64(d.Year() - 2009)})
	}
	return out, nil
}

// snowTools is /mcp over the given services, with a signed-in user.
type snowTools struct {
	*mcpFixture
	token string
}

func newSnowTools(t *testing.T, depths snowpack.Service, seasons snowpack.SeasonService) *snowTools {
	t.Helper()
	f := newMCPFixture(t, mcpTestIssuer)
	f.app.snowDepthService, f.app.snowSeasonService = depths, seasons
	return &snowTools{mcpFixture: f, token: f.connect(t, "friend@example.com").AccessToken}
}

func passTools(t *testing.T, p *passSnotel, bc, ab snowpack.WaterRecordNetwork) *snowTools {
	t.Helper()
	now := func() time.Time { return toolNow }
	f := newMCPFixture(t, mcpTestIssuer)
	depths := snowpack.NewServiceWithProvider(p, f.app.logger, now)
	return newSnowTools(t, depths, snowpack.NewSeasonServiceWithNetworks(depths, p, bc, ab, nil, f.app.logger, now))
}

// call calls a tool and returns its structured answer, or the text of its error.
func (s *snowTools) call(t *testing.T, tool, arguments string) (map[string]any, string) {
	t.Helper()
	w := s.send(http.MethodPost, "/mcp", s.token, "application/json",
		fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, tool, arguments))
	var answer struct {
		Result struct {
			IsError           bool
			StructuredContent map[string]any
			Content           []struct{ Text string }
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil || w.Code != http.StatusOK || len(answer.Result.Content) != 1 {
		t.Fatalf("%s: %d %s", tool, w.Code, w.Body)
	}
	if text := answer.Result.Content[0].Text; answer.Result.IsError {
		return nil, text
	} else if len(text) > snowToolMaxChars {
		t.Errorf("%s answered with %d characters, over %d", tool, len(text), snowToolMaxChars)
	}
	return answer.Result.StructuredContent, ""
}

func passArguments(n int) string {
	var places []string
	for i := range n {
		places = append(places, fmt.Sprintf(`{"name":"Place %d","latitude":%d.01,"longitude":-107}`, i, 37+i))
	}
	return `{"places":[` + strings.Join(places, ",") + `]}`
}

func wantFields(t *testing.T, got map[string]any, want map[string]any) {
	t.Helper()
	for k, v := range want {
		if g, has := got[k]; !has || g != v {
			t.Errorf("%s = %v (present %v), want %v", k, g, has, v)
		}
	}
}

func TestGetSnowpack_GivenTenPlaces_ThenOneAnswerWithEachStationAndItsReadingTime(t *testing.T) {
	got, failed := passTools(t, &passSnotel{}, nil, nil).call(t, "get_snowpack", passArguments(10))
	places, _ := got["places"].([]any)
	if failed != "" || len(places) != 10 {
		t.Fatalf("%d places, error %q", len(places), failed)
	}
	for i, p := range places {
		place := p.(map[string]any)
		wantFields(t, place, map[string]any{
			"place": fmt.Sprintf("Place %d", i), "status": "ok", "readingDate": "2026-12-29", "readingAt": "2026-12-30T08:00:00Z",
			"waterInches": 11.8, "normalInches": 9.5, "percentOfNormal": 124.0, "percentOfNormalReason": nil,
			"percentOfUsualPeak": 47.0, "percentOfUsualPeakReason": nil,
			"depthInches": 44.0, "depthReadingDate": "2026-12-29", "depthReadingAt": "2026-12-30T08:00:00Z", "depthReason": nil,
		})
		wantFields(t, part(t, place, "station"), map[string]any{
			"name": fmt.Sprintf("Pass %d", i), "network": "SNOTEL", "elevationFeet": 10000 + float64(i), "distanceMiles": 0.7})
	}
	if sources := got["sources"].([]any); len(sources) != 1 {
		t.Errorf("sources = %v, want SNOTEL once", sources)
	}
}

func TestGetSnowpack_GivenAPlaceItCantDo_ThenNullWithTheReasonAndTheOthersStillAnswer(t *testing.T) {
	tools := passTools(t, &passSnotel{broken: map[string]bool{passTriplet(1): true}}, nil, nil)
	got, failed := tools.call(t, "get_snowpack", `{"places":[
		{"latitude":37,"longitude":-107},{"latitude":38,"longitude":-107},{"latitude":44.27,"longitude":-71.3},{"latitude":91,"longitude":-107}]}`)
	if failed != "" {
		t.Fatal(failed)
	}
	for i, want := range []struct{ status, reason string }{
		{"ok", ""}, {"failed", "source failed"}, {"no_station", "No snow station within 50 miles"}, {"failed", "latitude must be between"},
	} {
		place := got["places"].([]any)[i].(map[string]any)
		reason, _ := place["percentOfNormalReason"].(string)
		if place["status"] != want.status || !strings.Contains(reason, want.reason) || strings.Contains(reason, "AWDB") {
			t.Errorf("place %d = %v, %q; want %v", i, place["status"], reason, want)
		}
		if want.status == "ok" {
			continue
		}
		wantFields(t, place, map[string]any{"station": nil, "percentOfNormal": nil, "percentOfUsualPeak": nil, "waterInches": nil, "depthInches": nil})
	}
	if name := got["places"].([]any)[0].(map[string]any)["place"]; name != "37, -107" {
		t.Errorf("a place with no name is called %v", name)
	}
}

func TestGetSnowpack_GivenTooEarlyAndNoPeakAndNoDepth_ThenEachNullHasItsReason(t *testing.T) {
	s := redMountainSeason()
	s.Summary.PercentOfNormal, s.Summary.PercentReason, s.Summary.Peak, s.Summary.PercentOfPeak = nil, snowpack.ReasonTooEarly, nil, nil
	s.Summary.Station.ElevationFt = 0
	got, _ := newSnowTools(t, &stubSnowDepthService{}, &stubSnowSeasonService{season: s}).call(t, "get_snowpack", passArguments(1))
	place := got["places"].([]any)[0].(map[string]any)
	wantFields(t, place, map[string]any{"status": "ok", "waterInches": 11.8, "percentOfNormal": nil, "usualPeak": nil, "percentOfUsualPeak": nil, "depthInches": nil})
	for k, want := range map[string]string{"percentOfNormalReason": "under 1 inch", "percentOfUsualPeakReason": "no usual peak", "depthReason": "no snow depth"} {
		if reason, _ := place[k].(string); !strings.Contains(reason, want) {
			t.Errorf("%s = %q, want %q", k, reason, want)
		}
	}
	if e := part(t, place, "station")["elevationFeet"]; e != nil {
		t.Errorf("elevationFeet = %v, want null: the source gave none", e)
	}

	got, _ = newSnowTools(t, &stubSnowDepthService{err: errors.New("503 from AWDB")}, &stubSnowSeasonService{season: redMountainSeason()}).
		call(t, "get_snowpack", passArguments(1))
	place = got["places"].([]any)[0].(map[string]any)
	wantFields(t, place, map[string]any{"status": "ok", "percentOfNormal": 124.0, "depthInches": nil,
		"depthReason": "The station's snow depth could not be read this time."})

	station := redMountainSeason().Summary.Station
	got, _ = newSnowTools(t, &stubSnowDepthService{stations: []snowpack.StationReadings{{Station: station, DepthLeftOut: true}}},
		&stubSnowSeasonService{season: redMountainSeason()}).call(t, "get_snowpack", passArguments(1))
	place = got["places"].([]any)[0].(map[string]any)
	wantFields(t, place, map[string]any{"status": "ok", "percentOfNormal": 124.0, "depthInches": nil,
		"depthReason": "The station's newest snow depth is less than the water in its snow, which can't be right, so it is left out."})
}

func TestGetSnowpack_GivenASlowPlaceAndAPanic_ThenTheOthersAnswerInTime(t *testing.T) {
	p := &passSnotel{hang: map[string]bool{passTriplet(1): true}, release: make(chan struct{})}
	defer close(p.release)
	tools := passTools(t, p, nil, nil)
	places := []snowToolPlace{{Latitude: 37, Longitude: -107}, {Latitude: 38, Longitude: -107}}
	got := tools.app.snowpackAt(context.Background(), places, 200*time.Millisecond)
	if got.Places[0].Status != "ok" || got.Places[1].Status != "failed" || !strings.Contains(*got.Places[1].PercentReason, "too long") {
		t.Errorf("places = %+v", got.Places)
	}

	// A nil season makes the stub panic, on a goroutine recoverMCP can't reach.
	broken := newSnowTools(t, &stubSnowDepthService{}, &stubSnowSeasonService{})
	answer, _ := broken.call(t, "get_snowpack", passArguments(1))
	if place := answer["places"].([]any)[0].(map[string]any); place["status"] != "failed" || !strings.Contains(broken.log.String(), "panicked") {
		t.Errorf("place = %v, log %s", place, broken.log)
	}
}

func TestGetSnowpack_GivenNoneOrElevenPlaces_ThenRefused(t *testing.T) {
	tools := passTools(t, &passSnotel{}, nil, nil)
	for _, n := range []int{0, 11} {
		if _, failed := tools.call(t, "get_snowpack", passArguments(n)); !strings.Contains(failed, "1 to 10 places") {
			t.Errorf("%d places: %q", n, failed)
		}
	}
}

func TestGetSnowpack_GivenALongName_ThenCut(t *testing.T) {
	got, _ := passTools(t, &passSnotel{}, nil, nil).call(t, "get_snowpack",
		`{"places":[{"name":"`+strings.Repeat("é", 5000)+`","latitude":37,"longitude":-107}]}`)
	if name := got["places"].([]any)[0].(map[string]any)["place"]; name != strings.Repeat("é", 100) {
		t.Errorf("name = %v", name)
	}
}

func TestSnowTools_GivenBritishColumbiaAndAlberta_ThenTheStationTheSiteUses(t *testing.T) {
	bc := recordNet{snowpack.NetworkStation{ID: "2A06P", Name: "Mount Revelstoke", Latitude: 51.03, Longitude: -118.15}}
	ab := recordNet{snowpack.NetworkStation{ID: "05BB803", Name: "Sunshine Village", Latitude: 51.08, Longitude: -115.78}}
	tools := passTools(t, &passSnotel{}, bc, ab)
	for id, point := range map[string][2]float64{"2A06P": {51.0, -118.2}, "05BB803": {51.18, -115.57}} {
		w := httptest.NewRecorder()
		tools.app.router.GET("/site/"+id, tools.app.handleGetSnowSeason)
		tools.app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/site/%s?latitude=%g&longitude=%g", id, point[0], point[1]), nil))
		var site map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &site); err != nil || w.Code != http.StatusOK {
			t.Fatalf("site: %d %s", w.Code, w.Body)
		}
		siteStation, siteSummary := part(t, site, "station"), part(t, site, "summary")
		if siteStation["id"] != id {
			t.Fatalf("the site uses %v, want %s", siteStation["id"], id)
		}
		snowpackAnswer, _ := tools.call(t, "get_snowpack", fmt.Sprintf(`{"places":[{"latitude":%g,"longitude":%g}]}`, point[0], point[1]))
		season, _ := tools.call(t, "get_snow_season", fmt.Sprintf(`{"latitude":%g,"longitude":%g}`, point[0], point[1]))
		for name, got := range map[string]map[string]any{"get_snowpack": snowpackAnswer["places"].([]any)[0].(map[string]any), "get_snow_season": season} {
			st := part(t, got, "station")
			for _, k := range []string{"id", "name", "network", "distanceMiles"} {
				if st[k] != siteStation[k] {
					t.Errorf("%s: station %s = %v, the site has %v", name, k, st[k], siteStation[k])
				}
			}
			wantFields(t, got, map[string]any{"percentOfNormal": siteSummary["percentOfNormal"], "readingDate": siteSummary["date"], "readingAt": nil})
			if got["percentOfNormal"] == nil {
				t.Errorf("%s has no percent of normal", name)
			}
		}
		if reason := snowpackAnswer["places"].([]any)[0].(map[string]any)["depthReason"]; id == "05BB803" && reason != "Medi reads no snow depth from Alberta's stations." {
			t.Errorf("depthReason = %v", reason)
		}
	}
}

// fullSeason is 2027-28, a season with a February 29, with every value as long as one can be.
func fullSeason() *snowpack.SnowSeason {
	s := redMountainSeason()
	s.Season, s.Summary.Date, s.Days, s.PastSeasons = 2028, "2028-06-01", nil, nil
	v := func() *float64 { return ptr(123.4) }
	for d := time.Date(2027, 10, 1, 0, 0, 0, 0, time.UTC); d.Year() < 2028 || d.Month() < time.October; d = d.AddDate(0, 0, 1) {
		s.Days = append(s.Days, snowpack.SeasonDay{Date: d.Format("2006-01-02"), WaterIn: v(), NormalIn: v(), P10In: v(), P90In: v(), MinIn: v(), MaxIn: v()})
	}
	for i := range 12 {
		past := snowpack.PastSeason{Season: 2027 - i, Start: fmt.Sprintf("%d-10-01", 2026-i), PeakIn: 123.4, PeakDate: "2020-04-12"}
		for range 366 {
			past.WaterIn = append(past.WaterIn, v())
		}
		s.PastSeasons = append(s.PastSeasons, past)
	}
	return s
}

func TestGetSnowSeason_GivenNoRange_ThenAWeekApartWithTheChartsValues(t *testing.T) {
	s := fullSeason()
	got, failed := newSnowTools(t, &stubSnowDepthService{}, &stubSnowSeasonService{season: s}).call(t, "get_snow_season", `{"latitude":37.9,"longitude":-107.7}`)
	if failed != "" {
		t.Fatal(failed)
	}
	wantFields(t, got, map[string]any{"step": "week", "seasonLabel": "2027-28", "percentOfNormal": 124.0})
	days := got["days"].([]any)
	// 53 weeks, and the newest reading is the season's last day here.
	if len(days) != 54 || days[1].(map[string]any)["date"] != "2027-10-08" || got["leftOut"] != nil {
		t.Errorf("%d days, the second %v, left out %v", len(days), days[1], got["leftOut"])
	}
	for _, p := range got["pastSeasons"].([]any) {
		if water := p.(map[string]any)["waterInches"].([]any); len(water) != len(days) {
			t.Errorf("a past season has %d values for %d days", len(water), len(days))
		}
	}
}

func TestGetSnowSeason_GivenARange_ThenEveryDayAsTheSiteAnswersIt(t *testing.T) {
	s := fullSeason()
	got, _ := newSnowTools(t, &stubSnowDepthService{}, &stubSnowSeasonService{season: s}).
		call(t, "get_snow_season", `{"latitude":37.9,"longitude":-107.7,"from":"2027-12-01","to":"2027-12-31"}`)
	days := got["days"].([]any)
	if got["step"] != "day" || len(days) != 31 || len(got["pastSeasons"].([]any)) != 12 {
		t.Fatalf("step %v, %d days", got["step"], len(days))
	}
	body, _ := json.Marshal(newSnowSeasonResponse(s).Days[61:92])
	answer, _ := json.Marshal(days)
	var site, tool any
	_ = json.Unmarshal(body, &site)
	_ = json.Unmarshal(answer, &tool)
	if fmt.Sprint(site) != fmt.Sprint(tool) {
		t.Errorf("days = %v, the site has %v", tool, site)
	}
}

func TestGetSnowSeason_GivenAWholeSeasonOfDays_ThenShortenedAndSaysWhatIsLeftOut(t *testing.T) {
	got, failed := newSnowTools(t, &stubSnowDepthService{}, &stubSnowSeasonService{season: fullSeason()}).
		call(t, "get_snow_season", `{"latitude":37.9,"longitude":-107.7,"from":"2027-10-01","to":"2028-09-30"}`)
	if failed != "" {
		t.Fatal(failed)
	}
	if days := got["days"].([]any); len(days) != 366 {
		t.Errorf("%d days, want all 366", len(days))
	}
	leftOut, _ := got["leftOut"].(string)
	dropped := 0
	for _, p := range got["pastSeasons"].([]any) {
		past := p.(map[string]any)
		named := strings.Contains(leftOut, past["label"].(string))
		if (past["waterInches"] == nil) != named {
			t.Errorf("%v: left out %v, but named %v in %q", past["label"], past["waterInches"] == nil, named, leftOut)
		}
		if named {
			dropped++
		}
	}
	oldest := got["pastSeasons"].([]any)[11].(map[string]any)
	if dropped == 0 || oldest["waterInches"] != nil || oldest["peakInches"] != 123.4 {
		t.Errorf("%d seasons left out, the oldest %v", dropped, oldest)
	}
}

func TestGetSnowSeason_GivenABadAsk_ThenAnErrorInWords(t *testing.T) {
	ok := &stubSnowSeasonService{season: fullSeason()}
	for name, c := range map[string]struct {
		seasons   *stubSnowSeasonService
		arguments string
		want      string
	}{
		"half a range":       {ok, `{"latitude":37.9,"longitude":-107.7,"from":"2027-12-01"}`, "both from and to"},
		"backwards":          {ok, `{"latitude":37.9,"longitude":-107.7,"from":"2027-12-02","to":"2027-12-01"}`, "2027-10-01 to 2028-09-30"},
		"another season":     {ok, `{"latitude":37.9,"longitude":-107.7,"from":"2026-12-01","to":"2026-12-02"}`, "2027-10-01 to 2028-09-30"},
		"no station":         {&stubSnowSeasonService{err: snowpack.ErrNoNormalStation}, `{"latitude":44.3,"longitude":-71.3}`, "No snow station within 50 miles"},
		"the source is down": {&stubSnowSeasonService{err: errors.New("503 from AWDB")}, `{"latitude":37.9,"longitude":-107.7}`, snowToolFailedReason},
	} {
		if _, failed := newSnowTools(t, &stubSnowDepthService{}, c.seasons).call(t, "get_snow_season", c.arguments); !strings.Contains(failed, c.want) {
			t.Errorf("%s: %q, want %q", name, failed, c.want)
		}
	}
}

func TestListSnowStations_GivenRedMountainPass_ThenTheTablesAndTheMapsReadings(t *testing.T) {
	svc, _ := recordedSnowService(t)
	tools := newSnowTools(t, svc, nil)
	got, failed := tools.call(t, "list_snow_stations", `{"name":"Red Mountain Pass","latitude":37.8989,"longitude":-107.7128}`)
	if failed != "" {
		t.Fatal(failed)
	}
	first := got["stations"].([]any)[0].(map[string]any)
	wantFields(t, first, map[string]any{"id": "713", "network": "SNOTEL", "elevationFeet": 11060.0, "distanceMiles": 0.5,
		"readingDate": "2026-12-26", "readingAt": "2026-12-27T08:00:00Z", "depthInches": 48.0, "newSnow24hInches": 4.0,
		"newSnow3dInches": 5.0, "newSnow7dInches": 5.0, "waterInches": 12.4, "airTempF": 14.0})
	wantFields(t, got, map[string]any{"place": "Red Mountain Pass", "maxMiles": 50.0})
	if got["sources"].([]any)[0].(map[string]any)["status"] != "ok" || got["leftOut"] != nil {
		t.Errorf("sources = %v, left out %v", got["sources"], got["leftOut"])
	}

	for arguments, want := range map[string]string{
		`{"latitude":37.9,"longitude":-107.7,"maxMiles":51}`: "at most 50",
		`{"latitude":37.9,"longitude":-107.7,"maxMiles":0}`:  "at most 50",
		`{"latitude":91,"longitude":-107.7}`:                 "latitude must be between",
	} {
		if _, failed := tools.call(t, "list_snow_stations", arguments); !strings.Contains(failed, want) {
			t.Errorf("%s: %q, want %q", arguments, failed, want)
		}
	}
}

func TestListSnowStations_GivenTooManyToFit_ThenTheFurthestAreLeftOutAndCounted(t *testing.T) {
	stub := &stubSnowDepthService{}
	for i := range 60 {
		stub.stations = append(stub.stations, snowpack.StationReadings{Date: "2026-12-29", Station: snowpack.Station{
			ID: fmt.Sprint(i), Network: "SNOTEL", Name: strings.Repeat("x", 2000), DistanceMiles: float64(i) / 2}})
	}
	got, _ := newSnowTools(t, stub, nil).call(t, "list_snow_stations", `{"latitude":37.9,"longitude":-107.7}`)
	stations := got["stations"].([]any)
	want := fmt.Sprintf("The %d furthest stations were left out", 60-len(stations))
	if leftOut, _ := got["leftOut"].(string); len(stations) == 0 || len(stations) == 60 || !strings.Contains(leftOut, want) || stations[0].(map[string]any)["id"] != "0" {
		t.Errorf("%d stations, left out %q", len(stations), got["leftOut"])
	}
}
