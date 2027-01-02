package caiclog_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/caiclog"
	"medi/internal/avalanchelog/caiclog/caicfeedtest"
	"medi/internal/avalanchelog/memorylog"
)

func readReports(t *testing.T, body string) avalanchelog.Page {
	t.Helper()
	source, feed := newSource(t)
	feed.AnswerReports(http.StatusOK, body)
	page, err := source.FieldReports(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func TestFieldReports_MapsTheUsableReportsAndDropsTheOthers(t *testing.T) {
	source, feed := newSource(t)
	page, err := source.FieldReports(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := feed.Requests(); !reflect.DeepEqual(got, []string{"/api/v2/observation_reports?page=1&per=50"}) {
		t.Errorf("asked %q", got)
	}
	if got := strings.Join(page.IDs, " "); got != "report-invented-report-ahead report-invented-report-skier report-invented-report-unapproved report-invented-report-nowhere report-invented-report-cracking report-9100001" {
		t.Errorf("ids = %s", got)
	}
	if page.Oldest != "2026-12-22" || page.Unreadable != 0 || page.BeforeHistory {
		t.Errorf("page = %+v", page)
	}
	blank := avalanchelog.Report{Source: "caic", Region: "Front Range", Title: "Invented Basin", Activities: []string{}, Instability: []string{}, Avalanches: []avalanchelog.Avalanche{}}
	skier, cracking, quiet := blank, blank, blank
	skier.SourceID, skier.URL, skier.ObservedOn = "report-invented-report-skier", "https://avalanche.state.co.us/invented/skier", "2026-12-25"
	skier.Latitude, skier.Longitude, skier.SawAvalanche, skier.Text = 39.8, -105.78, true, "Made up: one of us set off a slab."
	cracking.SourceID, cracking.URL, cracking.ObservedOn = "report-invented-report-cracking", "https://avalanche.state.co.us/invented/cracking", "2026-12-24"
	cracking.Latitude, cracking.Longitude, cracking.WeakLayers = 39.81, -105.77, "Made up: facets > 2 mm near the ground"
	cracking.Text = "Made up: cracks shot out & the snow settled.\n\nWe turned round at treeline.\n\nMade up: 30 inches deep."
	cracking.Signs = []avalanchelog.Sign{{Code: "cracking", Strength: "Moderate"}, {Code: "collapsing", Strength: "Rumbling"}}
	quiet.SourceID, quiet.URL, quiet.ObservedOn = "report-9100001", "https://avalanche.state.co.us/invented/quiet", "2026-12-22"
	quiet.Latitude, quiet.Longitude, quiet.ApproximateLocation, quiet.Title = 39.7, -105.8, true, ""
	quiet.Text, quiet.Signs = "Made up: a quiet day, mostly <TL.", []avalanchelog.Sign{{Code: "none"}}
	want := []avalanchelog.Report{skier, cracking, quiet}
	for i := range want {
		want[i].ReportID = want[i].SourceID
	}
	if !reflect.DeepEqual(page.Reports, want) {
		t.Errorf("got  %+v\nwant %+v", page.Reports, want)
	}
	for _, leak := range []string{"Observer", "Invented Guides", "Invented Route", "staff comment", "photo"} {
		if strings.Contains(fmt.Sprintf("%+v", page), leak) {
			t.Errorf("the page holds %q", leak)
		}
	}
}

// field is a usable report whose %s is replaced by more fields.
const field = `{"id":"a","observed_at":"2026-12-25T19:00:00.000Z","status":"approved","latitude":39.5,"longitude":-106%s}`

func TestFieldReports_GivenSnowpackWords_ThenMedisSignsWithCAICsWord(t *testing.T) {
	sign := func(code, strength string) avalanchelog.Sign {
		return avalanchelog.Sign{Code: code, Strength: strength}
	}
	for given, want := range map[string][]avalanchelog.Sign{
		``:                                  nil,
		`{"cracking":null,"collapsing":""}`: nil,
		`{"cracking":"Unknown","collapsing":"Not observed"}`:                              nil,
		`{"cracking":"None","collapsing":"None"}`:                                         {sign("none", "")},
		`{"cracking":"None"}`:                                                             nil, // nobody looked for collapsing
		`{"cracking":"None"},{"collapsing":"None"}`:                                       {sign("none", "")},
		`{"cracking":"None","collapsing":"Rumbling"}`:                                     {sign("collapsing", "Rumbling")},
		`{"cracking":"Severe"},{"cracking":"Minor"},{"cracking":"Severe"}`:                {sign("cracking", "Severe"), sign("cracking", "Minor")},
		`{"cracking":"Shooting &gt; 10 m","collapsing":"None"},{"cracking":["a","list"]}`: {sign("cracking", "Shooting > 10 m")},
	} {
		r := readReports(t, "["+fmt.Sprintf(field, `,"snowpack_observations":[`+given+`]`)+"]").Reports[0]
		if !reflect.DeepEqual(r.Signs, want) {
			t.Errorf("%s: %+v, want %+v", given, r.Signs, want)
		}
	}
}

func TestFieldReports_GivenHTMLOrPlainText_ThenPlainText(t *testing.T) {
	for given, want := range map[string]string{
		`<p>One &amp; two</p>\r\n<p>Three<br/>four</p>`:             "One & two\n\nThree\nfour",
		`<div onclick=\"x()\">Words</div><script>alert(1)</script>`: "Words",
		`<P>Word <o:p></o:p>paste</P>`:                              "Word paste",
		`Cracks <TL and >TL, slopes <35 degrees`:                    "Cracks <TL and >TL, slopes <35 degrees",
		`Line one\nline two &#62;TL`:                                "Line one\nline two >TL",
	} {
		r := readReports(t, "["+fmt.Sprintf(field, `,"description":"`+given+`"`)+"]").Reports[0]
		if r.Text != want {
			t.Errorf("%s: %q, want %q", given, r.Text, want)
		}
	}
	long := strings.Repeat("a", 30_000)
	r := readReports(t, "["+fmt.Sprintf(field, `,"description":"`+long+`","area":"`+long+`","snowpack_observations":[{"weak_layers":["Facets","Hoar"]},{"weak_layers":"`+long+`"}]`)+"]").Reports[0]
	if len(r.Text) != 20_000 || len(r.Region) != 1_000 || len(r.WeakLayers) != 2_000 || !strings.HasPrefix(r.WeakLayers, "Facets, Hoar\na") {
		t.Errorf("text %d, region %d, weak layers %d bytes", len(r.Text), len(r.Region), len(r.WeakLayers))
	}
}

func TestFieldReports_GivenAnyWordOfAnAvalanche_ThenTheObserverSawOne(t *testing.T) {
	for given, want := range map[string]struct{ saw, incident bool }{
		``: {false, false},
		`,"saw_avalanche":null,"avalanche_observations_count":0`: {false, false},
		`,"saw_avalanche":true`:                                  {true, false},
		`,"triggered_avalanche":true`:                            {true, false},
		`,"caught_in_avalanche":true`:                            {true, true},
		`,"avalanche_observations_count":2`:                      {true, false},
	} {
		r := readReports(t, "["+fmt.Sprintf(field, given)+"]").Reports[0]
		if r.SawAvalanche != want.saw || r.Incident != want.incident {
			t.Errorf("%s: saw %v, incident %v", given, r.SawAvalanche, r.Incident)
		}
	}
}

func TestFieldReports_GivenOddValues_ThenOnlyTheyAreLost(t *testing.T) {
	good := fmt.Sprintf(field, "")
	for name, tc := range map[string]struct {
		old, new                 string
		ids, reports, unreadable int
	}{
		"an ID with a slash":      {`"id":"a"`, `"id":"a/b"`, 0, 0, 1},
		"no ID":                   {`"id":"a"`, `"id":null`, 0, 0, 1},
		"a zone that is a word":   {`"id":"a"`, `"id":"a","backcountry_zone":"x"`, 0, 0, 1},
		"no zone and no snowpack": {`"id":"a"`, `"id":"a","backcountry_zone":null,"snowpack_observations":null`, 1, 1, 0},
		"no day":                  {`2026-12-25T19:00:00.000Z`, `soon`, 1, 0, 0},
		"more than a day ahead":   {`2026-12-25T19`, `2026-12-27T19`, 1, 0, 0},
		"not approved":            {`approved`, `pending`, 1, 0, 0},
		"no coordinates":          {`39.5`, `null`, 1, 0, 0},
	} {
		page := readReports(t, "["+strings.Replace(good, tc.old, tc.new, 1)+"]")
		if len(page.IDs) != tc.ids || len(page.Reports) != tc.reports || page.Unreadable != tc.unreadable || page.BeforeHistory {
			t.Errorf("%s: %+v", name, page)
		}
	}
}

func TestFieldReports_GoesBackToTheFirstOfOctoberOnly(t *testing.T) {
	on := func(at string) string {
		return strings.Replace(fmt.Sprintf(field, ""), "2026-12-25T19:00:00.000Z", at, 1)
	}
	// 06:00 UTC is midnight in Colorado.
	first, last := on("2026-10-01T06:00:00.000Z"), on("2026-10-01T05:59:59.000Z")
	if page := readReports(t, "["+first+"]"); page.BeforeHistory || len(page.Reports) != 1 || page.Oldest != "2026-10-01" {
		t.Errorf("on 1 October: %+v", page)
	}
	if page := readReports(t, "["+last+"]"); !page.BeforeHistory || len(page.Reports)+len(page.IDs) != 0 || page.Oldest != "" {
		t.Errorf("on 30 September: %+v", page)
	}
	if page := readReports(t, "["+last+","+first+"]"); page.BeforeHistory || len(page.Reports) != 1 {
		t.Errorf("on both: %+v", page)
	}
	if page := readReports(t, "[]"); page.BeforeHistory {
		t.Error("an empty page is not the end")
	}
}

// On 1 October the newest page still holds last season's reports. They are not withdrawn.
func TestFieldReports_GivenANewSeason_ThenLastSeasonsReportsStay(t *testing.T) {
	feed, now := caicfeedtest.New(t), time.Date(2026, 9, 29, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	report := fmt.Sprintf(field, "")
	feed.AnswerReports(http.StatusOK, "["+strings.Replace(report, "2026-12-25", "2026-09-28", 1)+"]")
	store, logger := memorylog.New(), slog.New(slog.DiscardHandler)
	service := avalanchelog.NewService(store, []avalanchelog.Publisher{caiclog.Publisher()}, avalanchelog.Options{Now: clock, Logger: logger})
	collector := avalanchelog.NewCollector(store, avalanchelog.CollectorOptions{Now: clock, Logger: logger,
		Paged: caiclog.New(feed.Client(), caicfeedtest.UserAgent, clock), Sleep: func(context.Context, time.Duration) error { return nil }})
	for _, day := range []int{0, 3} {
		now = now.AddDate(0, 0, day)
		collector.CollectNow(t.Context())
		found, err := service.Near(t.Context(), 39.5, -106, 7, avalanchelog.Access{CAIC: true})
		if err != nil || len(found.Reports) != 1 {
			t.Errorf("on %s: %d reports, %v", now.Format(time.DateOnly), len(found.Reports), err)
		}
	}
}

func TestFieldReports_GivenARefusal_ThenItIsABlockAndAnyOtherStatusAFailure(t *testing.T) {
	source, feed := newSource(t)
	for status, blocked := range map[int]bool{401: true, 403: true, 429: true, 404: false, 500: false} {
		feed.AnswerReports(status, "")
		if _, err := source.FieldReports(context.Background(), 1); err == nil || errors.Is(err, avalanchelog.ErrBlocked) != blocked {
			t.Errorf("%d: err = %v", status, err)
		}
	}
}
