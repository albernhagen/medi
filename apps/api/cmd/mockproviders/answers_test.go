package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"medi/internal/digest"
	"medi/internal/providers/openmeteo"
	"medi/internal/summary"
	"medi/internal/videosummary"
)

func answersAt(t *testing.T, now time.Time) *answers {
	t.Helper()
	a, err := newAnswers("../../internal", func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// ask sends one request to a stand-in and reads its JSON.
func ask(t *testing.T, s standIn, address string, out any) {
	t.Helper()
	w := httptest.NewRecorder()
	if !s(w, httptest.NewRequest(http.MethodGet, address, nil)) {
		t.Fatalf("%s has no stand-in", address)
	}
	if w.Code != http.StatusOK {
		t.Fatalf("%s answered %d: %s", address, w.Code, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
		t.Fatalf("%s: %v", address, err)
	}
}

func TestIssued_GivenAnyHour_ThenTodaysForecastIsOutAndInForceForTheDigest(t *testing.T) {
	denver, err := time.LoadLocation(digest.Zone)
	if err != nil {
		t.Fatal(err)
	}
	pacific, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	// Both clock changes and New Year's Eve, every 20 minutes.
	for _, day := range []time.Time{time.Date(2026, 11, 1, 0, 0, 0, 0, denver), time.Date(2027, 3, 14, 0, 0, 0, 0, denver), time.Date(2026, 12, 31, 0, 0, 0, 0, denver)} {
		noon := time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, denver)
		for now := day; now.Before(day.AddDate(0, 0, 1)); now = now.Add(20 * time.Minute) {
			a := &answers{now: func() time.Time { return now }}
			for _, loc := range []*time.Location{denver, pacific} {
				issued, expires := a.issued(loc), a.expires(loc)
				if issued.After(now) || issued.After(noon) || !expires.After(noon) || !expires.After(now) {
					t.Errorf("at %v: issued %v, expires %v", now, issued.In(loc), expires.In(loc))
				}
				if issued.In(loc).Format(time.DateOnly) != now.In(loc).Format(time.DateOnly) {
					t.Errorf("at %v in %v: issued on another day, %v", now, loc, issued.In(loc))
				}
			}
		}
	}
}

func TestOpenMeteo_GivenTheForecastRequest_ThenAStormOnDaysTwoToFourAndShorterModelsEndInNulls(t *testing.T) {
	a := answersAt(t, time.Date(2026, 12, 30, 19, 0, 0, 0, time.UTC))
	var got struct {
		Hourly map[string][]any `json:"hourly"`
	}
	ask(t, a.openMeteo, "https://api.open-meteo.com/v1/forecast?latitude=37.8986&longitude=-107.7123&elevation=3358&hourly=precipitation,snowfall,wind_gusts_10m"+
		"&models=gfs_seamless,ncep_rrfs_conus,ecmwf_aifs025_single&timezone=America/Denver&forecast_days=14&temperature_unit=fahrenheit", &got)
	if first := got.Hourly["time"][0]; first != "2026-12-30T00:00" || len(got.Hourly["time"]) != 14*24 {
		t.Fatalf("%d hours from %v", len(got.Hourly["time"]), first)
	}
	daily := func(column string, day int) (total float64) {
		for _, v := range got.Hourly[column][day*24 : (day+1)*24] {
			total += v.(float64)
		}
		return total
	}
	gfs := []float64{daily("snowfall_gfs_seamless", 0), daily("snowfall_gfs_seamless", 1), daily("snowfall_gfs_seamless", 2), daily("snowfall_gfs_seamless", 3), daily("snowfall_gfs_seamless", 4)}
	if gfs[0] != 0 || gfs[1] < 1 || gfs[2] < gfs[1] || gfs[3] < 1 || gfs[4] != 0 {
		t.Errorf("snow by day %v, want a storm on days 2 to 4 only", gfs)
	}
	if rrfs := daily("precipitation_ncep_rrfs_conus", 2); math.Abs(rrfs-daily("precipitation_gfs_seamless", 2)) < 0.05 {
		t.Error("the models agree; they should differ")
	}
	if rrfs := got.Hourly["precipitation_ncep_rrfs_conus"]; rrfs[83] == nil || rrfs[84] != nil || rrfs[len(rrfs)-1] != nil {
		t.Error("RRFS should have 84 hours of values, then nulls")
	}
	if slices.ContainsFunc(got.Hourly["wind_gusts_10m_ecmwf_aifs025_single"], func(v any) bool { return v != nil }) {
		t.Error("ECMWF's AI model sends no gusts")
	}
}

func TestOpenMeteo_GivenEachEnsembleRequest_ThenEveryMemberUnderTheAnswersOwnKeys(t *testing.T) {
	a := answersAt(t, time.Now())
	keys := map[string]int{openmeteo.EnsembleKeyGFS: 31, openmeteo.EnsembleKeyECMWF: 51, openmeteo.EnsembleKeyGEM: 21, openmeteo.EnsembleKeyECMWFAI: 51, openmeteo.EnsembleKeyGFSAI: 31}
	seen := 0
	for _, request := range openmeteo.EnsembleRequests {
		var got openmeteo.EnsembleAPIResponse
		ask(t, a.openMeteo, fmt.Sprintf("https://ensemble-api.open-meteo.com/v1/ensemble?latitude=51.3&longitude=-117.5&hourly=%s&models=%s&timezone=America/Vancouver&forecast_days=14",
			strings.Join(request.Variables, ","), strings.Join(request.Models, ",")), &got)
		for key, members := range keys {
			if n := len(got.Members(openmeteo.EnsembleSnowfall, key)); n != 0 {
				seen++
				if n != members {
					t.Errorf("%s has %d members, want %d", key, n, members)
				}
			}
		}
	}
	if seen != len(keys) {
		t.Errorf("%d of %d ensembles answered", seen, len(keys))
	}
}

func TestOpenMeteo_GivenAVariableOrModelItDoesNotMake_ThenNoStandIn(t *testing.T) {
	a := answersAt(t, time.Now())
	for _, query := range []string{"hourly=soil_moisture&models=gfs_seamless", "hourly=rain&models=new_model", "hourly=rain&daily=moonrise"} {
		r := httptest.NewRequest(http.MethodGet, "https://api.open-meteo.com/v1/forecast?latitude=40&longitude=-106&timezone=GMT&forecast_days=1&"+query, nil)
		if a.openMeteo(httptest.NewRecorder(), r) {
			t.Errorf("%s was answered; it should be listed as unmocked", query)
		}
	}
}

func TestSnow_GivenAnyRange_ThenTheWaterAddsUpAndNoFutureDay(t *testing.T) {
	a := answersAt(t, time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC))
	var got []struct {
		Data []struct {
			Values []struct {
				Date                   string
				Value, Median, Average float64
			}
		}
	}
	ask(t, a.snotel, "https://wcc.sc.egov.usda.gov/awdbRestApi/services/v1/data?stationTriplets=713:CO:SNTL&elements=PREC,PRCP,WTEQ&beginDate=2026-12-01&endDate=2027-01-15&centralTendencyType=ALL", &got)
	builds, daily, snow := got[0].Data[0].Values, got[0].Data[1].Values, got[0].Data[2].Values
	if last := builds[len(builds)-1].Date; last != "2026-12-31" {
		t.Errorf("the last day is %s, want today", last)
	}
	total := 0.0
	for _, d := range daily[1:] {
		total += d.Value
	}
	if rise := builds[len(builds)-1].Value - builds[0].Value; math.Abs(rise-total) > 1.5 {
		t.Errorf("the gauge rose %.1f in while the days add up to %.1f", rise, total)
	}
	if v := snow[len(snow)-1]; v.Value <= 0 || v.Median <= 0 {
		t.Errorf("no snow water or normal on December 31: %+v", v)
	}
	for year := 1980; year < 2030; year++ {
		if left := waterOn(time.Date(year, time.August, 1, 0, 0, 0, 0, time.UTC)); left != 0 {
			t.Errorf("%.1f in of snow water left in August %d", left, year)
		}
	}
}

// madeUpAnswer asks the Claude stand-in with a system prompt and returns its text.
func madeUpAnswer(t *testing.T, a *answers, system, prompt string) string {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"system": system, "messages": []any{map[string]string{"role": "user", "content": prompt}}})
	w := httptest.NewRecorder()
	if !a.claude(w, httptest.NewRequest(http.MethodPost, "https://api.anthropic.com/v1/messages", strings.NewReader(string(body)))) {
		t.Fatal("no stand-in for a prompt the app sends")
	}
	var got struct{ Content []struct{ Text string } }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got.Content) != 1 {
		t.Fatalf("%v: %s", err, w.Body)
	}
	return got.Content[0].Text
}

func TestClaude_GivenTheConditionsPrompt_ThenTheAppAcceptsTheAnswer(t *testing.T) {
	text := madeUpAnswer(t, answersAt(t, time.Now()), summary.SystemPrompt, "data")
	if _, err := summary.ParseConditions(text); err != nil {
		t.Errorf("%v: %s", err, text)
	}
}

func TestVideo_GivenEachState_ThenItsSummaryAndNothingForAnother(t *testing.T) {
	a := answersAt(t, time.Now())
	for _, p := range append([]place{{state: "Utah"}}, places...) {
		area, _ := json.Marshal(videosummary.Place{State: p.state, Country: "US"})
		text := madeUpAnswer(t, a, videosummary.SystemPrompt, "Area: "+string(area)+"\nmore")
		if covered := strings.Contains(text, `"covered":true`); covered != (p.state != "Utah") {
			t.Errorf("%s: %s", p.state, text)
		}
	}
	if !strings.Contains(transcript, "made-up transcript") {
		t.Error("the transcript must say it is made up")
	}
}

func TestVideo_GivenEachSetting_ThenANewUploadWithAValidID(t *testing.T) {
	now := time.Date(2026, 12, 31, 18, 0, 0, 0, time.UTC)
	a := answersAt(t, now)
	a.now = func() time.Time { return now }
	_, first := a.upload()
	for _, scenario := range []string{videoBad, videoNew} {
		now = now.Add(time.Millisecond)
		if err := a.set("video", scenario); err != nil {
			t.Fatal(err)
		}
		_, v := a.upload()
		if v.ID == first.ID || len(v.ID) != 11 || !v.PublishedAt.After(first.PublishedAt) {
			t.Errorf("%s: %+v after %+v", scenario, v, first)
		}
		first = v
	}
	_ = a.set("video", videoOld)
	if _, v := a.upload(); now.Sub(v.PublishedAt) <= videosummary.MaxAge {
		t.Errorf("the old video is from %v", v.PublishedAt)
	}
}
