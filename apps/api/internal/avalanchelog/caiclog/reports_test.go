package caiclog_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avalanchelogtest"
	"medi/internal/avalanchelog/caiclog"
	"medi/internal/avalanchelog/caiclog/caicfeedtest"
	"medi/internal/avalanchelog/memorylog"
)

func readReports(t *testing.T, now time.Time, body string) avalanchelog.Page {
	t.Helper()
	feed := caicfeedtest.New(t)
	if body != "" {
		feed.AnswerReports(body)
	}
	page, err := caiclog.New(feed.Client(), caicfeedtest.UserAgent, func() time.Time { return now }).ReportPage(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := feed.Requests(); !reflect.DeepEqual(got, []string{"/api/v2/observation_reports?page=1&per=50"}) {
		t.Errorf("asked %q", got)
	}
	return page
}

func TestReportPage_MapsTheUsableReportsAndDropsTheOthers(t *testing.T) {
	page := readReports(t, avalanchelogtest.At, "")
	if got := strings.Join(page.IDs, " "); got != "report_invented-report-ahead report_9100001 report_invented-report-skier report_invented-report-unapproved report_invented-report-nowhere report_invented-report-quiet" {
		t.Errorf("ids = %s", got)
	}
	if page.Oldest != "2026-12-24" || page.Unreadable != 0 || page.BeforeHistory {
		t.Errorf("page = %+v", page)
	}
	base := avalanchelog.Report{Source: "caic", Title: "Invented Basin", Region: "Front Range",
		Activities: []string{}, Instability: []string{}, Avalanches: []avalanchelog.Avalanche{}}
	cracks, skier, quiet := base, base, base
	cracks.SourceID, cracks.URL, cracks.ObservedOn = "report_9100001", "https://avalanche.state.co.us/invented/report-9100001", "2026-12-26"
	cracks.Latitude, cracks.Longitude = 39.81, -105.77
	cracks.Text = "Made up: cracks shot out > 10 feet & stopped at a tree.\n\nWe turned around.\n\nMade up: a hand pit on the way down."
	cracks.Signs = []avalanchelog.Sign{{Code: "cracking", Strength: "Moderate, Severe"}, {Code: "collapsing", Strength: "Rumbling"}}
	cracks.WeakLayers = "Facets near the ground\nBuried surface hoar"
	// 02:30 UTC on the 26th is the evening of the 25th in Colorado.
	skier.SourceID, skier.URL, skier.ObservedOn = "report_invented-report-skier", "https://avalanche.state.co.us/invented/report-skier", "2026-12-25"
	skier.Latitude, skier.Longitude, skier.SawAvalanche = 39.8, -105.78, true
	skier.Text, skier.Signs = "Made up: we set off a slab on the ridge.", []avalanchelog.Sign{{Code: "cracking", Strength: "Moderate"}}
	quiet.SourceID, quiet.URL, quiet.ObservedOn = "report_invented-report-quiet", "https://avalanche.state.co.us/invented/report-quiet", "2026-12-24"
	quiet.Latitude, quiet.Longitude, quiet.Approximate, quiet.Region = 39.75, -105.8, true, "Invented Basin"
	quiet.Text, quiet.Signs = "Made up: a quiet day in the trees.", []avalanchelog.Sign{{Code: "none"}}
	if want := []avalanchelog.Report{cracks, skier, quiet}; !reflect.DeepEqual(page.Reports, want) {
		t.Errorf("got  %+v\nwant %+v", page.Reports, want)
	}
	encoded, _ := json.Marshal(page)
	for _, leak := range []string{"Observer", "Guides", "Route", "staff", "photo", "caption"} {
		if strings.Contains(string(encoded), leak) {
			t.Errorf("a report holds %q", leak)
		}
	}
}

const fieldReport = `{"id":"a","observed_at":"2026-12-25T19:00:00.000Z","status":"approved","latitude":39.5,"longitude":-106}`

// with is fieldReport with one more value.
func with(value string) string { return strings.Replace(fieldReport, `"id":"a"`, `"id":"a",`+value, 1) }

func TestReportPage_KeepsToTheCurrentSeason(t *testing.T) {
	at := func(id, observed string) string {
		return strings.NewReplacer(`"a"`, `"`+id+`"`, "2026-12-25T19:00:00.000Z", observed).Replace(fieldReport)
	}
	october, september := at("new", "2026-10-01T06:00:00Z"), at("old", "2026-10-01T05:59:59Z") // midnight in Colorado
	for name, tc := range map[string]struct {
		now    time.Time
		body   string
		ids    string
		before bool
	}{
		"both seasons":                     {avalanchelogtest.At, october + "," + september, "report_new", false},
		"only the one before":              {avalanchelogtest.At, september, "", true},
		"only the one before and nonsense": {avalanchelogtest.At, september + `,"x"`, "", true},
		"no usable day":                    {avalanchelogtest.At, september + "," + at("odd", "soon"), "report_odd", false},
		"in summer, the winter just over":  {time.Date(2027, 9, 30, 12, 0, 0, 0, time.UTC), october + "," + september, "report_new", false},
		"on 1 October":                     {time.Date(2027, 10, 1, 12, 0, 0, 0, time.UTC), october, "", true},
		"nothing":                          {avalanchelogtest.At, "", "", false},
	} {
		page := readReports(t, tc.now, "["+tc.body+"]")
		if got := strings.Join(page.IDs, " "); got != tc.ids || page.BeforeHistory != tc.before {
			t.Errorf("%s: ids %q, before the history %v", name, got, page.BeforeHistory)
		}
	}
}

// On 1 October the first page is last season's reports, perhaps with one above them that can't be used.
func TestCollect_AtTheStartOfASeason_ThenAnUnusableReportDoesNotFailTheFeed(t *testing.T) {
	report := func(id, observed, status string) string {
		return strings.NewReplacer(`"a"`, `"`+id+`"`, "2026-12-25T19:00:00.000Z", observed, "approved", status).Replace(fieldReport)
	}
	lastSeason := report("old", "2027-09-20T19:00:00Z", "approved")
	now := time.Date(2027, 10, 1, 20, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		body   string
		failed bool
	}{
		"one dated years ahead": {report("ahead", "2031-10-01T19:00:00Z", "approved") + "," + lastSeason, false},
		"one not yet approved":  {report("new", "2027-10-01T18:00:00Z", "pending") + "," + lastSeason, false},
		// Nor can last season's be used: most likely CAIC changed its answer.
		"none can be used": {report("new", "2027-10-01T18:00:00Z", "other") + "," + report("old", "2027-09-20T19:00:00Z", "other"), true},
	} {
		feed, store := caicfeedtest.New(t), memorylog.New()
		feed.AnswerReports("[" + tc.body + "]")
		feed.AnswerOlderReports("[" + lastSeason + "]")
		clock := func() time.Time { return now }
		service := avalanchelog.NewService(store, nil, avalanchelog.Options{Now: clock, Logger: slog.New(slog.DiscardHandler),
			Paged: caiclog.New(feed.Client(), caicfeedtest.UserAgent, clock),
			Sleep: func(context.Context, time.Duration) error { return nil }})
		if _, err := service.Near(context.Background(), 39.8, -105.78, 7, avalanchelog.Access{CAIC: true}); err != nil {
			t.Fatal(err)
		}
		state, err := store.State(context.Background(), caiclog.ReportsFeed)
		if err != nil {
			t.Fatal(err)
		}
		if !state.FailedAt.IsZero() != tc.failed || state.CollectedAt.IsZero() != tc.failed || state.BackfillDoneAt.IsZero() != tc.failed {
			t.Errorf("%s: state %+v after %q", name, state, feed.Requests())
		}
	}
}

func TestReportPage_MapsTheSignsAndWhetherAnAvalancheWasSeen(t *testing.T) {
	read := func(value string) avalanchelog.Report {
		t.Helper()
		page := readReports(t, avalanchelogtest.At, "["+with(value)+"]")
		if len(page.Reports) != 1 {
			t.Fatalf("%s: %+v", value, page)
		}
		return page.Reports[0]
	}
	sign := func(code, strength string) avalanchelog.Sign {
		return avalanchelog.Sign{Code: code, Strength: strength}
	}
	for snow, want := range map[string][]avalanchelog.Sign{
		`null`: nil,
		`[{}]`: nil,
		`[{"cracking":"None","collapsing":"none"}]`:                                                 {sign("none", "")},
		`[{"cracking":"None","collapsing":null}]`:                                                   nil, // nobody said there was no collapsing
		`[{"cracking":"Unknown","collapsing":"Unknown"}]`:                                           nil,
		`[{"cracking":"Moderate","collapsing":"None"}]`:                                             {sign("cracking", "Moderate")},
		`[{"cracking":"None","collapsing":"None"},{"collapsing":"Rumbling"}]`:                       {sign("collapsing", "Rumbling")},
		`[{"cracking":"Moderate","collapsing":["x"]},{"cracking":"Moderate"},{"cracking":"Major"}]`: {sign("cracking", "Moderate, Major")},
	} {
		if got := read(`"snowpack_observations":` + snow).Signs; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: signs %+v, want %+v", snow, got, want)
		}
	}
	for value, want := range map[string]bool{
		`"saw_avalanche":null`: false, `"saw_avalanche":false,"avalanche_observations_count":0`: false, `"saw_avalanche":true`: true,
		`"triggered_avalanche":true`: true, `"caught_in_avalanche":true`: true, `"saw_avalanche":null,"avalanche_observations_count":2`: true,
	} {
		if got := read(value).SawAvalanche; got != want {
			t.Errorf("%s: saw an avalanche %v", value, got)
		}
	}
}

func TestReportPage_GivenOddValues_ThenOnlyTheyAreLost(t *testing.T) {
	long := strings.Repeat("&#60;", 30_000)
	r := readReports(t, avalanchelogtest.At, "["+with(`"description":"`+long+`","related_report_links":{"external_canonical_report":"javascript:alert(1)"},
		"snowpack_observations":[{"weak_layers":"`+long+`","cracking":"`+long+`","comments":"More"}]`)+"]").Reports[0]
	if r.Text != strings.Repeat("<", 20_000) || len(r.WeakLayers) != 1_000 || len(r.Signs[0].Strength) != 100 || r.URL != caiclog.PageURL {
		t.Errorf("text %d, weak layers %d bytes, signs %+v, link %s", len(r.Text), len(r.WeakLayers), r.Signs, r.URL)
	}
	page := readReports(t, avalanchelogtest.At, "["+strings.Replace(fieldReport, `"a"`, `"a/b"`, 1)+","+with(`"snowpack_observations":"x"`)+","+
		fieldReport+","+fieldReport+","+strings.NewReplacer(`"a"`, `"b"`, "-106", `""`).Replace(fieldReport)+"]")
	if page.Unreadable != 2 || len(page.IDs) != 2 || len(page.Reports) != 1 {
		t.Errorf("page = %+v", page)
	}
}

func TestReportPage_GivenARefusal_ThenItIsABlockAndAnyOtherStatusAFailure(t *testing.T) {
	source, feed := newSource(t)
	for status, blocked := range map[int]bool{403: true, 429: true, 500: false} {
		feed.Answer(status, "")
		if _, err := source.ReportPage(context.Background(), 1); err == nil || errors.Is(err, avalanchelog.ErrBlocked) != blocked {
			t.Errorf("%d: err = %v", status, err)
		}
	}
	feed.Answer(http.StatusOK, "")
	feed.AnswerReports("null")
	if _, err := source.ReportPage(context.Background(), 1); err == nil {
		t.Error("no list: want an error")
	}
}
