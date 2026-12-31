package avcanlog

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/providers/avcan"
)

var now = func() time.Time { return time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC) }

// answer is a Provider with one fixed answer.
type answer struct {
	body string
	err  error
}

func (a answer) GetSubmissions(string, string) (avcan.Submissions, error) {
	if a.err != nil {
		return avcan.Submissions{}, a.err
	}
	return avcan.DecodeSubmissions([]byte(a.body))
}

func collect(t *testing.T, body string) avalanchelog.Collection {
	t.Helper()
	got, err := NewWithProvider(answer{body: body}, now).Collect(context.Background(), "2026-12-19", "")
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestCollect_MapsTheCurrentShape(t *testing.T) {
	body, err := os.ReadFile("testdata/current.json")
	if err != nil {
		t.Fatal(err)
	}
	got := collect(t, string(body))
	if len(got.Reports) != 5 || got.Unreadable != 0 {
		t.Fatalf("got %d reports, %d unreadable", len(got.Reports), got.Unreadable)
	}
	r := got.Reports[0]
	if r.Source != "avcan" || r.SourceID != "5a3b0001-0000-4000-8000-000000000001" || r.URL != "https://avalanche.ca/min" ||
		r.Date != "2026-12-24" || r.Latitude != 51.3 || r.Longitude != -117.52 || r.Region != "Glacier" || !r.SawAvalanche ||
		!strings.Contains(r.Text, "\nTwo older") || r.Caught == nil || *r.Caught != 1 || r.Killed != nil || r.SubmittedAt.IsZero() {
		t.Errorf("report = %+v", r)
	}
	a := r.Avalanches[0]
	if a.Size != 2 || a.Trigger != avalanchelog.TriggerPerson || a.Type != "slab" || a.Problem != "storm_slab" ||
		a.Band != avalanchelog.BandAbove || !slices.Equal(a.Aspects, []string{"N", "NE"}) ||
		a.Given != (avalanchelog.Given{Size: "2", Aspect: "N, NE", Band: "alpine", Trigger: "skier", Problem: "stormSlab"}) {
		t.Errorf("avalanche = %+v", a)
	}
	if quiet := got.Reports[1]; quiet.SawAvalanche || quiet.Avalanches == nil || len(quiet.Avalanches) != 0 || quiet.Caught != nil {
		t.Errorf("a report with no avalanche = %+v", quiet)
	}
	if unsure := got.Reports[3].Avalanches[0]; unsure.Trigger != avalanchelog.TriggerUnknown || unsure.Given.Trigger != "unsure" {
		t.Errorf("an unsure trigger = %+v", unsure)
	}
	noPeople(t, got)
}

func TestCollect_MapsTheOlderShape(t *testing.T) {
	body, err := os.ReadFile("testdata/older.json")
	if err != nil {
		t.Fatal(err)
	}
	got := collect(t, string(body))
	if len(got.Reports) != 2 || got.Unreadable != 0 {
		t.Fatalf("got %d reports, %d unreadable", len(got.Reports), got.Unreadable)
	}
	quick, avalanche := got.Reports[0], got.Reports[1]
	if quick.Date != "2024-01-09" || quick.Text != "Boot top powder, no avalanches seen." || quick.SawAvalanche || len(quick.Avalanches) != 0 {
		t.Errorf("quick report = %+v", quick)
	}
	if avalanche.Date != "2016-02-14" || !avalanche.SawAvalanche || len(avalanche.Avalanches) != 1 {
		t.Fatalf("avalanche report = %+v", avalanche)
	}
	if a := avalanche.Avalanches[0]; a.Size != 2 || a.Trigger != avalanchelog.TriggerPerson || a.Band != avalanchelog.BandAbove ||
		a.Problem != "storm_slab" || !slices.Equal(a.Aspects, []string{"NE"}) {
		t.Errorf("avalanche = %+v", a)
	}
	noPeople(t, got)
}

// noPeople fails if a record holds anything about who posted it.
func noPeople(t *testing.T, got avalanchelog.Collection) {
	t.Helper()
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"sample_username", "sample-user-id", "username", "userID", "photo.jpg"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("the records hold %q", leak)
		}
	}
}

func TestCollect_CountsWhatItCannotUse(t *testing.T) {
	const place = `"location":{"latitude":51.3,"longitude":-117.5}`
	got := collect(t, `{"items":[
		{"submissionID":"good","date":"2026-12-24",`+place+`},
		{"submissionID":"no-place","date":"2026-12-24"},
		{"submissionID":"off-the-map","date":"2026-12-24","location":{"latitude":"NaN","longitude":-117.5}},
		{"submissionID":"no-date",`+place+`},
		{"submissionID":"a/b","date":"2026-12-24",`+place+`},
		{"date":"2026-12-24",`+place+`},
		{"submissionID":"undecodable","date":{}}]}`)
	if len(got.Reports) != 1 || got.Reports[0].SourceID != "good" || got.Unreadable != 6 {
		t.Errorf("got %+v, want the good one and 6 unreadable", got)
	}
}

func TestReportDate_PrefersTheObservationAndNeverTheFuture(t *testing.T) {
	for _, tc := range []struct{ date, datetime, posted, want string }{
		{"2026-12-24", "", "2026-12-25T20:00:00Z", "2026-12-24"},
		{"2026-12-26", "", "", "2026-12-26"},
		{"2099-01-01", "", "2026-12-24T20:00:00.000Z", "2026-12-24"},
		{"2099-01-01", "", "", ""},
		{"2099-01-01", "", "2099-01-01T20:00:00Z", ""},
		{"", "2024-01-09T07:00:00.000Z", "2024-01-12T00:00:00Z", "2024-01-09"},
		{"", "2024-01-10T03:00:00.000Z", "", "2024-01-09"}, // the evening before in the mountains
		{"yesterday", "", "2026-12-25T03:00:00Z", "2026-12-25"},
	} {
		sub := avcan.Submission{Date: tc.date, Datetime: avcan.LooseText(tc.datetime)}
		if got := reportDate(sub, parseTime(tc.posted), "2026-12-26"); got != tc.want {
			t.Errorf("%+v: got %q", tc, got)
		}
	}
}

func TestToAvalanche_MapsCodes(t *testing.T) {
	for _, tc := range []struct {
		trigger []string
		want    avalanchelog.Trigger
	}{
		{[]string{"natural"}, avalanchelog.TriggerNatural},
		{[]string{"natural", "Snowmobiler"}, avalanchelog.TriggerPerson},
		{[]string{"explosives"}, avalanchelog.TriggerExplosive},
		{[]string{"corniceFall"}, avalanchelog.TriggerOther},
		{[]string{"unsure"}, avalanchelog.TriggerUnknown},
		{[]string{"newCode"}, avalanchelog.TriggerUnknown},
		{nil, avalanchelog.TriggerUnknown},
	} {
		if got := toAvalanche(avcan.SubmissionAvalanche{StartedBy: tc.trigger}).Trigger; got != tc.want {
			t.Errorf("%v: got %s, want %s", tc.trigger, got, tc.want)
		}
	}
	got := toAvalanche(avcan.SubmissionAvalanche{Size: "unsure", Aspect: []string{"nw", "NW", "north", "unsure"}, Elevation: "treeline, alpine", Problem: "newProblem"})
	if got.Size != 0 || !slices.Equal(got.Aspects, []string{"NW", "N"}) || got.Band != "" || got.Problem != "" || got.Given.Size != "unsure" {
		t.Errorf("odd codes = %+v", got)
	}
	for size, want := range map[string]float64{"0.5": 0, "1": 1, "5": 5, "6": 0, "NaN": 0, "2.5": 2.5} {
		if got := toAvalanche(avcan.SubmissionAvalanche{Size: avcan.Text(size)}).Size; got != want {
			t.Errorf("size %s = %v, want %v", size, got, want)
		}
	}
	long := cut(strings.Repeat("é", 30_000), maxTextRunes)
	if n := len([]rune(long)); n != maxTextRunes {
		t.Errorf("a long text keeps %d characters", n)
	}
}

func TestCollect_GivenTheProviderFails_ThenItsError(t *testing.T) {
	down := errors.New("down")
	if _, err := NewWithProvider(answer{err: down}, now).Collect(context.Background(), "2026-12-19", ""); !errors.Is(err, down) {
		t.Errorf("err = %v", err)
	}
}

// The local stack: a service on the samples answers near Rogers Pass on any day, with no live site.
func TestSamples_FillTheStoreUpToToday(t *testing.T) {
	today := time.Date(2027, 2, 3, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return today }
	logger := slog.New(slog.DiscardHandler)
	store := avalanchelog.NewMemoryStore()
	svc := avalanchelog.NewService(logger, store, clock, New(logger, "medi-test", true, clock))
	if _, err := svc.Near(context.Background(), 51.3, -117.52, 7); err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	for days, want := range map[int]int{7: 3, 30: 4} {
		got, err := svc.Near(context.Background(), 51.3, -117.52, days)
		if err != nil || len(got.Reports) != want || got.Reports[0].Date != "2027-02-03" || got.Sources[0].Status != avalanchelog.StatusOK {
			t.Errorf("%d days: got %+v, %v; want %d reports, the newest today", days, got, err, want)
		}
	}
	old, err := New(logger, "medi-test", true, clock).Collect(context.Background(), "2024-02-01", "2024-02-29")
	if err != nil || len(old.Reports) != 1 {
		t.Errorf("older sample = %+v, %v; want one report 41 days after its recorded day", old, err)
	}
}
