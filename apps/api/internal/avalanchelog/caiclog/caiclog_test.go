package caiclog_test

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avalanchelogtest"
	"medi/internal/avalanchelog/caiclog"
	"medi/internal/avalanchelog/caiclog/caicfeedtest"
)

func newSource(t *testing.T) (*caiclog.Source, *caicfeedtest.Feed) {
	feed := caicfeedtest.New(t)
	return caiclog.New(feed.Client(), caicfeedtest.UserAgent, func() time.Time { return avalanchelogtest.At }), feed
}

func readPage(t *testing.T, body string) avalanchelog.Page {
	t.Helper()
	source, feed := newSource(t)
	feed.Answer(http.StatusOK, body)
	page, err := source.Page(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func TestPage_MapsTheUsableRecordsAndDropsTheOthers(t *testing.T) {
	source, feed := newSource(t)
	page, err := source.Page(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := feed.Requests(); !reflect.DeepEqual(got, []string{"/api/v2/avalanche_observations?page=1&per=100"}) {
		t.Errorf("asked %q", got)
	}
	if got := strings.Join(page.IDs, " "); got != "invented-ahead invented-skier invented-unapproved invented-nowhere 9000001" {
		t.Errorf("ids = %s", got)
	}
	// The one dated ahead has no say in how far back the page goes.
	if page.Oldest != "2026-12-23" || page.Unreadable != 0 || page.BeforeHistory {
		t.Errorf("page = %+v", page)
	}
	want := []avalanchelog.Report{
		{
			// 02:30 UTC on the 26th is the evening of the 25th in Colorado.
			Source: "caic", SourceID: "invented-skier", URL: "https://avalanche.state.co.us/invented/skier", ObservedOn: "2026-12-25",
			Latitude: 39.8, Longitude: -105.78, Region: "Invented Basin",
			Text:       "Made up: <b>12 inches</b> deep & 40 feet wide.\nNobody was hurt.",
			Activities: []string{}, Instability: []string{}, SawAvalanche: true, Incident: true,
			Avalanches: []avalanchelog.Avalanche{{
				DestructiveSize: avalanchelogtest.Number(2.0), RelativeSize: avalanchelogtest.Number(3.0),
				Trigger: "person", Type: "slab", Problem: "stormSlab", Aspects: []string{"N"}, Elevations: []string{"aboveTreeline"},
				Given: avalanchelog.Given{Size: "D2 R3", Aspect: "N", Elevation: ">TL", Trigger: "AS", Problem: "storm"}}},
			FieldReport: "report_invented-report-skier",
		},
		{
			Source: "caic", SourceID: "9000001", URL: caiclog.PageURL, ObservedOn: "2026-12-23",
			Latitude: 39.79, Longitude: -105.79, Region: "Invented Basin",
			Activities: []string{}, Instability: []string{}, SawAvalanche: true,
			Avalanches: []avalanchelog.Avalanche{{
				DestructiveSize: avalanchelogtest.Number(1.5), Trigger: "natural", Type: "loose", Aspects: []string{}, Elevations: []string{"belowTreeline"},
				Given: avalanchelog.Given{Size: "D1.5", Aspect: "All", Elevation: "<TL", Trigger: "N", Problem: "moon_slab"}}},
			FieldReport: "report_invented-report-natural",
		},
	}
	if !reflect.DeepEqual(page.Reports, want) {
		t.Errorf("got  %+v\nwant %+v", page.Reports, want)
	}
}

const record = `{"id":"a","observed_at":"2026-12-25T19:00:00Z","water_year":2027,"latitude":39.5,"longitude":-106,"observation_report":{"status":"approved"}}`

func TestPage_DropsARecordMoreThanADayAhead(t *testing.T) {
	for at, want := range map[string]int{
		"2026-12-27T12:00:00Z": 1, // a day ahead of 2026-12-26 12:00
		"2026-12-27T12:00:01Z": 0,
		"":                     0,
		"soon":                 0,
	} {
		if page := readPage(t, "["+strings.Replace(record, "2026-12-25T19:00:00Z", at, 1)+"]"); len(page.Reports) != want || len(page.IDs) != 1 {
			t.Errorf("%q: %d reports of %d", at, len(page.Reports), len(page.IDs))
		}
	}
}

func TestPage_GivenOddValues_ThenOnlyTheyAreLost(t *testing.T) {
	for name, tc := range map[string]struct {
		old, new                 string
		ids, reports, unreadable int
	}{
		"a list for a size":        {`"id":"a"`, `"id":"a","destructive_size":["D2"]`, 1, 1, 0},
		"a report that is a word":  {`{"status":"approved"}`, `"x"`, 0, 0, 1},
		"no report":                {`{"status":"approved"}`, `null`, 1, 0, 0},
		"an ID with a slash":       {`"id":"a"`, `"id":"a/b"`, 0, 0, 1},
		"a latitude off the globe": {`39.5`, `139.5`, 1, 0, 0},
		"an empty longitude":       {`-106`, `""`, 1, 0, 0},
	} {
		page := readPage(t, "["+strings.Replace(record, tc.old, tc.new, 1)+"]")
		if len(page.IDs) != tc.ids || len(page.Reports) != tc.reports || page.Unreadable != tc.unreadable {
			t.Errorf("%s: %+v", name, page)
		}
	}
	if page := readPage(t, "["+record+","+record+"]"); len(page.IDs) != 1 || len(page.Reports) != 1 {
		t.Errorf("a record given twice: %+v", page)
	}
	source, feed := newSource(t)
	for _, body := range []string{"null", "{}", "<html>"} {
		feed.Answer(http.StatusOK, body)
		if _, err := source.Page(context.Background(), 1); err == nil || errors.Is(err, avalanchelog.ErrBlocked) {
			t.Errorf("%s: err = %v, want a failure", body, err)
		}
	}
}

func TestPage_CutsLongTexts(t *testing.T) {
	long := strings.Repeat("&#60;", 30_000)
	r := readPage(t, "["+strings.Replace(record, `"id":"a"`, `"id":"a","comments":"`+long+`","area":"`+long+`","problem_type":"`+long+`"`, 1)+"]").Reports[0]
	if r.Text != strings.Repeat("<", 20_000) || len(r.Region) != 1_000 || len(r.Avalanches[0].Given.Problem) != 100 {
		t.Errorf("text %d, region %d, problem %d bytes", len(r.Text), len(r.Region), len(r.Avalanches[0].Given.Problem))
	}
}

func TestPage_LinksOnlyToAnHTTPSAddress(t *testing.T) {
	for address, want := range map[string]string{
		"https://avalanche.state.co.us/invented/1": "https://avalanche.state.co.us/invented/1",
		"javascript:alert(1)":                      caiclog.PageURL,
		"http://avalanche.state.co.us/invented/1":  caiclog.PageURL,
		"https://user:word@example.com/":           caiclog.PageURL,
		"/invented/1":                              caiclog.PageURL,
	} {
		body := strings.Replace(record, `"status"`, `"external_canonical_report":"`+address+`","status"`, 1)
		if got := readPage(t, "["+body+"]").Reports[0].URL; got != want {
			t.Errorf("%s: linked to %s", address, got)
		}
	}
}

func TestPage_MapsTheTriggerTypeAndProblemCodes(t *testing.T) {
	read := func(field, code string) avalanchelog.Avalanche {
		return readPage(t, "["+strings.Replace(record, `"id":"a"`, `"id":"a","`+field+`":"`+code+`"`, 1)+"]").Reports[0].Avalanches[0]
	}
	for code, want := range map[string]string{
		"N": "natural", "NC": "natural", "AS": "person", "AR": "person", "AM": "person", "AF": "person", "ASu": "person", "AS-r": "person",
		"AE": "explosive", "AX": "explosive", "AK": "other", "A": "other", "AU": "unknown", "U": "unknown", "": "unknown", "N/A": "unknown", "ZZ": "unknown",
	} {
		if got := read("primary_trigger", code); got.Trigger != want || got.Given.Trigger != code {
			t.Errorf("trigger %q = %q, kept as %q; want %q", code, got.Trigger, got.Given.Trigger, want)
		}
	}
	for code, want := range map[string]string{"SS": "slab", "HS": "slab", "WS": "slab", "L": "loose", "WL": "loose", "C": "cornice", "G": "glide", "U": "", "I": ""} {
		if got := read("type_code", code).Type; got != want {
			t.Errorf("type %q = %q, want %q", code, got, want)
		}
	}
	for code, want := range map[string]string{"storm": "stormSlab", "Wind Slab": "windSlab", "deep_persistent": "deepPersistentSlab", "wet_loose": "looseWet", "odd": "", "": ""} {
		if got := read("problem_type", code); got.Problem != want || got.Given.Problem != code {
			t.Errorf("problem %q = %q, kept as %q; want %q", code, got.Problem, got.Given.Problem, want)
		}
	}
	for code, want := range map[string]*float64{"D2": avalanchelogtest.Number(2.0), "D0.5": nil, "D6": nil, "2": nil, "U": nil} {
		if got := read("destructive_size", code).DestructiveSize; !reflect.DeepEqual(got, want) {
			t.Errorf("size %q = %v", code, got)
		}
	}
}

func TestPage_IsBeforeTheHistoryOnlyWhenEveryRecordIs(t *testing.T) {
	old, unknown := strings.Replace(record, "2027", "2010", 1), strings.Replace(record, `"water_year":2027,`, "", 1)
	for body, want := range map[string]bool{
		"[" + old + "]": true, "[" + old + "," + record + "]": false, "[" + old + "," + unknown + "]": false, "[]": false,
		"[" + strings.Replace(record, "2027", "2011", 1) + "]": false,
	} {
		if got := readPage(t, body).BeforeHistory; got != want {
			t.Errorf("%s: %v", body, got)
		}
	}
}

func TestAllowed_FollowsRobots(t *testing.T) {
	source, feed := newSource(t)
	for name, tc := range map[string]struct {
		status  int
		body    string
		blocked bool
		failed  bool
	}{
		"no rules":                 {200, "", false, false},
		"no file":                  {404, "", false, false},
		"another path":             {200, "User-agent: *\nDisallow: /admin", false, false},
		"disallowed":               {200, "User-agent: *\nDisallow: /api/", true, false},
		"disallowed field reports": {200, "User-agent: *\nDisallow: /api/v2/observation_reports", true, false},
		"disallowed for us":        {200, "User-agent: medi-test\nDisallow: /", true, false},
		"401":                      {401, "", true, false},
		"403":                      {403, "", true, false},
		"429":                      {429, "", true, false},
		"503":                      {503, "", false, true},
	} {
		feed.Robots(tc.status, tc.body)
		err := source.Allowed(context.Background())
		if errors.Is(err, avalanchelog.ErrBlocked) != tc.blocked || (err != nil) != (tc.blocked || tc.failed) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestPage_GivenARefusal_ThenItIsABlockAndAnyOtherStatusAFailure(t *testing.T) {
	source, feed := newSource(t)
	for status, blocked := range map[int]bool{401: true, 403: true, 429: true, 404: false, 500: false} {
		feed.Answer(status, "")
		if _, err := source.Page(context.Background(), 1); err == nil || errors.Is(err, avalanchelog.ErrBlocked) != blocked {
			t.Errorf("%d: err = %v", status, err)
		}
	}
}

// Any point that has a place in Colorado within avalanchelog.RadiusKm must be covered.
func TestCovers_ColoradoAnd50KmAround(t *testing.T) {
	source, _ := newSource(t)
	for _, corner := range [][2]float64{{37, -109.05}, {37, -102.04}, {41, -109.05}, {41, -102.04}} {
		for lat := corner[0] - 1; lat <= corner[0]+1; lat += 0.02 {
			for lon := corner[1] - 1; lon <= corner[1]+1; lon += 0.02 {
				if avalanchelog.DistanceKm(corner[0], corner[1], lat, lon) <= avalanchelog.RadiusKm && !source.Covers(point(lat, lon)) {
					t.Fatalf("%v, %v is within 50 km of the corner %v and not covered", lat, lon, corner)
				}
			}
		}
	}
	for name, at := range map[string][2]float64{"Alta": {40.59, -111.64}, "Rogers Pass": {51.3, -117.52}, "Jackson": {43.5, -110.8}} {
		if source.Covers(point(at[0], at[1])) {
			t.Errorf("%s is covered", name)
		}
	}
	// A box is covered when it holds Colorado, or only touches it.
	for name, tc := range map[string]struct {
		box  avalanchelog.Box
		want bool
	}{
		"the western states": {avalanchelog.Box{MinLatitude: 30, MaxLatitude: 50, MinLongitude: -125, MaxLongitude: -100}, true},
		"a corner":           {avalanchelog.Box{MinLatitude: 41, MaxLatitude: 45, MinLongitude: -112, MaxLongitude: -109}, true},
		"north of it":        {avalanchelog.Box{MinLatitude: 42, MaxLatitude: 60, MinLongitude: -125, MaxLongitude: -100}, false},
		"west of it":         {avalanchelog.Box{MinLatitude: 30, MaxLatitude: 50, MinLongitude: -125, MaxLongitude: -110}, false},
	} {
		if source.Covers(tc.box) != tc.want {
			t.Errorf("%s: covered = %v", name, !tc.want)
		}
	}
}

func point(lat, lon float64) avalanchelog.Box {
	return avalanchelog.Box{MinLatitude: lat, MaxLatitude: lat, MinLongitude: lon, MaxLongitude: lon}
}
