package caiclog_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avalanchelogtest"
	"medi/internal/avalanchelog/caiclog"
	"medi/internal/avalanchelog/caiclog/caiclogtest"
	"medi/internal/providers/caic"
)

func now() time.Time { return caiclogtest.SampleDay.Add(12 * time.Hour) }

// fakeClient answers with one robots.txt and one page.
type fakeClient struct {
	robots caic.RobotsResponse
	items  []caic.Observation
	err    error
}

func (f fakeClient) GetRobots() (*caic.RobotsResponse, error) { return &f.robots, f.err }

func (f fakeClient) GetObservations(context.Context, int) (caic.ObservationPage, error) {
	return caic.ObservationPage{Items: f.items}, f.err
}

func newSource(t *testing.T, client caiclog.Client) *caiclog.Source {
	t.Helper()
	s, err := caiclog.New(client, "medi (+https://example.org/contact)", now, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func samples(t *testing.T) []caic.Observation {
	t.Helper()
	body, err := caiclogtest.Answer(now(), 1, 100)
	if err != nil {
		t.Fatal(err)
	}
	var items []caic.Observation
	if err := json.Unmarshal(body, &items); err != nil {
		t.Fatal(err)
	}
	return items
}

func page(t *testing.T, items ...caic.Observation) avalanchelog.Page {
	t.Helper()
	got, err := newSource(t, fakeClient{items: items}).Page(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestPage_GivenTheSamples_ThenTheUsableOnesInMedisCodes(t *testing.T) {
	got := page(t, samples(t)...)
	if len(got.IDs) != 6 || len(got.Reports) != 3 || got.Unreadable != 0 || got.Oldest != "2026-12-10" {
		t.Fatalf("page = %+v; want 3 of 6: one is years ahead, one has no position, one is not approved", got)
	}
	want := avalanchelog.Report{
		Source: "caic", SourceID: "00000000-0000-4000-8000-000000000002", URL: "https://avalanche.state.co.us/invented/2",
		ObservedOn: "2026-12-25", Latitude: 37.8986, Longitude: -107.7123, Region: "Invented Pass & Basin",
		Text:       "Invented: a slab ran <b>overnight</b>.\nSeen from the road.",
		Activities: []string{}, Instability: []string{}, SawAvalanche: true,
		Avalanches: []avalanchelog.Avalanche{{
			DestructiveSize: avalanchelogtest.Number(2.0), RelativeSize: avalanchelogtest.Number(3.0), Trigger: "natural", Type: "slab",
			Problem: "stormSlab", Aspects: []string{"N"}, Elevations: []string{"aboveTreeline"},
			Given: avalanchelog.Given{Size: "D2", Aspect: "N", Elevation: ">TL", Trigger: "N", Problem: "storm"},
		}},
	}
	if !reflect.DeepEqual(got.Reports[0], want) {
		t.Errorf("got  %+v\nwant %+v", got.Reports[0], want)
	}
	// 02:00 UTC is still the evening before in Colorado. A link to another host is CAIC's site instead.
	if r := got.Reports[1]; r.ObservedOn != "2026-12-23" || r.URL != caiclog.PageURL || !r.Incident || r.Avalanches[0].Trigger != "person" ||
		r.Avalanches[0].Elevations[0] != "nearTreeline" || *r.Avalanches[0].DestructiveSize != 1.5 {
		t.Errorf("report = %+v", r)
	}
	if a := got.Reports[2].Avalanches[0]; a.Trigger != "explosive" || a.Type != "loose" || a.Problem != "" || a.RelativeSize != nil ||
		len(a.Aspects) != 0 || a.Elevations[0] != "belowTreeline" {
		t.Errorf("avalanche = %+v", a)
	}
	if strings.Contains(fmt.Sprintf("%+v", got), "Invented Observer") {
		t.Error("the observer's name was kept")
	}
}

func TestPage_DropsAndKeepsAtTheLimits(t *testing.T) {
	good := samples(t)[1]
	for name, tc := range map[string]struct {
		change func(*caic.Observation)
		kept   bool
	}{
		"as it is":            {func(*caic.Observation) {}, true},
		"exactly 1 day ahead": {func(o *caic.Observation) { o.ObservedAt = caic.Text(now().Add(24 * time.Hour).Format(time.RFC3339)) }, true},
		"a second more": {func(o *caic.Observation) {
			o.ObservedAt = caic.Text(now().Add(24*time.Hour + time.Second).Format(time.RFC3339))
		}, false},
		"no latitude":               {func(o *caic.Observation) { o.Latitude = "" }, false},
		"zero coordinates":          {func(o *caic.Observation) { o.Latitude, o.Longitude = "0", "0.0" }, false},
		"a rejected report":         {func(o *caic.Observation) { o.Report = &caic.ObservationReport{Status: "rejected"} }, false},
		"no field report":           {func(o *caic.Observation) { o.Report = nil }, false},
		"before water year 2011":    {func(o *caic.Observation) { o.ObservedAt = "2010-09-30T19:00:00Z" }, false},
		"first day of its 15 years": {func(o *caic.Observation) { o.ObservedAt = "2010-10-01T19:00:00Z" }, true},
	} {
		o := good
		tc.change(&o)
		if got := page(t, o); len(got.IDs) != 1 || (len(got.Reports) == 1) != tc.kept {
			t.Errorf("%s: %+v, want kept %v", name, got, tc.kept)
		}
	}
	// A page's days count the dropped records too: Medi may have stored one before.
	rejected := good
	rejected.ID, rejected.ObservedAt, rejected.Report = "newer", "2026-12-26T01:00:00Z", &caic.ObservationReport{Status: "rejected"}
	older := good
	older.ID, older.ObservedAt = "older", "2026-12-20T19:00:00Z"
	if got := page(t, rejected, older); got.Newest != "2026-12-25" || got.Oldest != "2026-12-20" || len(got.Reports) != 1 {
		t.Errorf("page = %+v, want it to go from the 20th to the dropped record of the 25th", got)
	}
	for name, change := range map[string]func(*caic.Observation){
		"an ID with a slash": func(o *caic.Observation) { o.ID = "a/b" }, "no date": func(o *caic.Observation) { o.ObservedAt = "" },
	} {
		o := good
		change(&o)
		if got := page(t, o); got.Unreadable != 1 || len(got.IDs) != 0 {
			t.Errorf("%s: %+v, want it unreadable", name, got)
		}
	}
	long := good
	long.Comments = caic.Text(strings.Repeat("x", 30_000))
	if got := page(t, long, long); len(got.Reports) != 1 || len(got.Reports[0].Text) != avalanchelog.MaxTextBytes {
		t.Errorf("%d reports; want one, cut", len(got.Reports))
	}
}

func TestPage_MapsTriggersAndLinks(t *testing.T) {
	o := samples(t)[1]
	for code, want := range map[string]string{"N": "natural", "NC": "natural", "AS": "person", "AR": "person", "as-r": "person", "AM": "person",
		"AE": "explosive", "AX": "explosive", "AV": "other", "AU": "unknown", "U": "unknown", "": "unknown", "É": "unknown"} {
		o.PrimaryTrigger = caic.Text(code)
		if got := page(t, o).Reports[0].Avalanches[0].Trigger; got != want {
			t.Errorf("trigger %q = %q, want %q", code, got, want)
		}
	}
	for address, own := range map[string]bool{
		"https://avalanche.state.co.us/x?id=1": true, "https://classic.avalanche.state.co.us/x": true, "": false,
		"javascript:alert(1)": false, "https://notavalanche.state.co.us/x": false, "https://avalanche.state.co.us@example.com/": false,
	} {
		o.Report = &caic.ObservationReport{Status: "approved", Link: caic.Text(address)}
		want := caiclog.PageURL
		if own {
			want = address
		}
		if got := page(t, o).Reports[0].URL; got != want {
			t.Errorf("link %q = %q, want %q", address, got, want)
		}
	}
}

func TestAllowed_AndPage_GivenARefusal_ThenBlocked(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		robots  caic.RobotsResponse
		err     error
		ok      bool
		blocked bool
	}{
		"no rules":         {robots: caic.RobotsResponse{StatusCode: 200}, ok: true},
		"no file":          {robots: caic.RobotsResponse{StatusCode: 404}, ok: true},
		"another path":     {robots: caic.RobotsResponse{StatusCode: 200, Body: "User-agent: *\nDisallow: /admin\n"}, ok: true},
		"the path":         {robots: caic.RobotsResponse{StatusCode: 200, Body: "User-agent: *\nDisallow: /api/\n"}, blocked: true},
		"Medi by name":     {robots: caic.RobotsResponse{StatusCode: 200, Body: "User-agent: medi\nDisallow: /\n"}, blocked: true},
		"403":              {robots: caic.RobotsResponse{StatusCode: 403}, blocked: true},
		"429":              {robots: caic.RobotsResponse{StatusCode: 429}, blocked: true},
		"a broken server":  {robots: caic.RobotsResponse{StatusCode: 503}},
		"no answer at all": {err: errors.New("timeout")},
	} {
		err := newSource(t, fakeClient{robots: tc.robots, err: tc.err}).Allowed(ctx)
		if (err == nil) != tc.ok || errors.Is(err, avalanchelog.ErrBlocked) != tc.blocked {
			t.Errorf("%s: %v", name, err)
		}
	}
	for status, blocked := range map[int]bool{401: true, 403: true, 429: true, 404: false, 500: false} {
		_, err := newSource(t, fakeClient{err: &caic.StatusError{StatusCode: status}}).Page(ctx, 1)
		if err == nil || errors.Is(err, avalanchelog.ErrBlocked) != blocked {
			t.Errorf("page answered %d: %v", status, err)
		}
	}
}
