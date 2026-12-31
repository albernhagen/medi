package avcanlog_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avalanchelogtest"
	"medi/internal/avalanchelog/avcanlog"
	"medi/internal/avalanchelog/avcanlog/avcanlogtest"
	"medi/internal/avalanchelog/memorylog"
	"medi/internal/providers/avcan"
)

func now() time.Time { return avalanchelogtest.At }

type answer string

func (a answer) GetSubmissions(string, string) (avcan.SubmissionList, error) {
	return avcan.DecodeSubmissions([]byte(a))
}

func collect(t *testing.T, items string) avalanchelog.Batch {
	t.Helper()
	batch, err := avcanlog.New(answer(`{"items":[`+items+`]}`), now).Collect(context.Background(), "2026-12-19", "")
	if err != nil {
		t.Fatal(err)
	}
	return batch
}

func TestCollect_GivenBothShapes_ThenMedisCodes(t *testing.T) {
	batch, err := avcanlog.New(avcanlogtest.Samples{Now: now}, now).Collect(context.Background(), "2026-11-26", "2026-12-26")
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Reports) != 5 || len(batch.IDs) != 5 || batch.Unreadable != 0 {
		t.Fatalf("%d reports, %d ids, %d unreadable", len(batch.Reports), len(batch.IDs), batch.Unreadable)
	}
	slab, words, older := batch.Reports[0], batch.Reports[3], batch.Reports[4]
	want := []avalanchelog.Avalanche{
		{DestructiveSize: avalanchelogtest.Number(2.5), Trigger: "person", Type: "slab", Problem: "stormSlab",
			Aspects: []string{"N", "NE"}, Elevations: []string{"aboveTreeline"},
			Given: avalanchelog.Given{Size: "2.5", Aspect: "N, NE", Elevation: "alpine", Trigger: "skier", Problem: "stormSlab"}},
		{DestructiveSize: avalanchelogtest.Number(1.5), Trigger: "natural", Type: "slab", Problem: "windSlab",
			Aspects: []string{"E"}, Elevations: []string{"nearTreeline"},
			Given: avalanchelog.Given{Size: "1.5", Aspect: "E", Elevation: "treeline", Trigger: "natural", Problem: "windSlab"}},
	}
	if !reflect.DeepEqual(slab.Avalanches, want) {
		t.Errorf("avalanches = %+v", slab.Avalanches)
	}
	if slab.Source != "avcan" || slab.ObservedOn != "2026-12-25" || slab.URL != avcanlog.PageURL || !slab.SawAvalanche || *slab.Caught != 1 || slab.Killed != nil {
		t.Errorf("report = %+v", slab)
	}
	if words.ObservedOn != "2026-12-14" || !strings.HasPrefix(words.Text, "Sample report") || words.SawAvalanche || len(words.Avalanches) != 0 || words.Latitude != 51.28 {
		t.Errorf("older report with words only = %+v", words)
	}
	a := older.Avalanches[0]
	if !older.SawAvalanche || *a.DestructiveSize != 3 || a.Trigger != "person" || a.Problem != "persistentSlab" ||
		!reflect.DeepEqual(a.Elevations, []string{"belowTreeline", "nearTreeline"}) || !strings.HasSuffix(older.Text, "\n\nRan to the valley floor.") {
		t.Errorf("older report with an avalanche = %+v", older)
	}
}

func TestCollect_NeverCarriesAUsernameUserIDOrPhoto(t *testing.T) {
	batch, err := avcanlog.New(avcanlogtest.Samples{Now: now}, now).Collect(context.Background(), "2026-11-26", "")
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(batch)
	for _, leak := range []string{"sample_username", "sample-user-id", "username", "userID", "sample.jpg"} {
		if strings.Contains(string(encoded), leak) {
			t.Errorf("a report holds %q", leak)
		}
	}
}

func TestCollect_GivenBadItems_ThenEachCostsOnlyItself(t *testing.T) {
	const at = `"date":"2026-12-24","location":{"latitude":51.3,"longitude":-117.5}`
	batch := collect(t, `{"submissionID":"ok",`+at+`},{"submissionID":"ok",`+at+`},
		{"submissionID":"bad-type","date":7},"not an object",{"submissionID":"a/b",`+at+`},{`+at+`},
		{"submissionID":"no-place","date":"2026-12-24"},{"submissionID":"off-the-map","date":"2026-12-24","location":{"latitude":151,"longitude":0}},
		{"submissionID":"no-day","location":{"latitude":51.3,"longitude":-117.5}}`)
	if len(batch.Reports) != 1 || batch.Unreadable != 4 {
		t.Errorf("%d reports, %d unreadable; want 1 and 4", len(batch.Reports), batch.Unreadable)
	}
	// A report that can't be placed is still there at the source.
	if got := strings.Join(batch.IDs, " "); got != "ok no-place off-the-map no-day" {
		t.Errorf("ids = %q", got)
	}
}

// An invented older report with the short band codes Avalanche Canada's real older answers use (MEDI-822).
func TestCollect_GivenAnOlderReportsShortBandCodes_ThenItsBands(t *testing.T) {
	for _, tc := range []struct {
		codes string
		want  []string
	}{
		{`["btl"]`, []string{"belowTreeline"}},
		{`["tln"]`, []string{"nearTreeline"}},
		{`["alp"]`, []string{"aboveTreeline"}},
		{`["btl","tln"]`, []string{"belowTreeline", "nearTreeline"}},
		{`["alp","tln"]`, []string{"nearTreeline", "aboveTreeline"}},
	} {
		batch := collect(t, `{"submissionID":"a","datetime":"2024-01-03T08:00:00.000Z","location":{"latitude":51.3,"longitude":-117.5},
			"observations":{"avalanche":{"startZoneElevationBand":`+tc.codes+`}}}`)
		if len(batch.Reports) != 1 || len(batch.Reports[0].Avalanches) != 1 {
			t.Fatalf("%s: %+v", tc.codes, batch)
		}
		if got := batch.Reports[0].Avalanches[0].Elevations; !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: bands %q, want %q", tc.codes, got, tc.want)
		}
	}
}

// The values seen in real older answers for 2024-01-01 to 2024-01-08 (MEDI-822), in an invented report.
func TestCollect_GivenTheOlderValuesSeenInRealAnswers_ThenAllAreMapped(t *testing.T) {
	for _, tc := range []struct{ size, character, trigger, problem, mapped string }{
		{"1", "looseDry", "skier", avalanchelog.ProblemLooseDry, avalanchelog.TriggerPerson},
		{"1.5", "stormSlab", "natural", avalanchelog.ProblemStormSlab, avalanchelog.TriggerNatural},
		{"2", "stormSlab", "skier", avalanchelog.ProblemStormSlab, avalanchelog.TriggerPerson},
		{"3", "looseDry", "natural", avalanchelog.ProblemLooseDry, avalanchelog.TriggerNatural},
	} {
		batch := collect(t, `{"submissionID":"a","datetime":"2024-01-03T08:00:00.000Z","location":{"latitude":51.3,"longitude":-117.5},
			"observations":{"avalanche":{"avalancheSize":"`+tc.size+`","avalancheCharacter":["`+tc.character+`"],
			"triggerType":"`+tc.trigger+`","startZoneAspect":["S","SE","SW","W"]}}}`)
		if len(batch.Reports) != 1 || len(batch.Reports[0].Avalanches) != 1 {
			t.Fatalf("size %s: %+v", tc.size, batch)
		}
		a := batch.Reports[0].Avalanches[0]
		if a.DestructiveSize == nil || strconv.FormatFloat(*a.DestructiveSize, 'f', -1, 64) != tc.size ||
			a.Problem != tc.problem || a.Trigger != tc.mapped || !reflect.DeepEqual(a.Aspects, []string{"SE", "S", "SW", "W"}) {
			t.Errorf("size %s: %+v", tc.size, a)
		}
	}
}

func TestCollect_MapsTheInstabilityCodesToSigns(t *testing.T) {
	cracking, collapsing, none := avalanchelog.Sign{Code: "cracking"}, avalanchelog.Sign{Code: "collapsing"}, avalanchelog.Sign{Code: "none"}
	for codes, want := range map[string][]avalanchelog.Sign{
		`["whumpfing","shootingCracks"]`: {cracking, collapsing},
		`["shootingCracks","newSnow"]`:   {cracking},
		`["none"]`:                       {none},
		`["windLoading"]`:                nil,
		`["none","windLoading"]`:         nil,
		`null`:                           nil,
	} {
		r := collect(t, `{"submissionID":"a","date":"2026-12-24","location":{"latitude":51.3,"longitude":-117.5},"instability":`+codes+`}`).Reports[0]
		if !reflect.DeepEqual(r.Signs, want) {
			t.Errorf("%s: %+v, want %+v", codes, r.Signs, want)
		}
	}
}

func TestCollect_PicksTheDay(t *testing.T) {
	for _, tc := range []struct{ name, fields, want string }{
		{"the typed day", `"date":"2026-12-24","submissionDatetime":"2026-12-25T03:00:00Z"`, "2026-12-24"},
		{"no day: the day it was posted", `"submissionDatetime":"2026-12-25T03:00:00Z"`, "2026-12-25"},
		{"a day after today: the day it was posted", `"date":"2099-01-01","submissionDatetime":"2026-12-24T20:00:00.000Z"`, "2026-12-24"},
		{"both after today: left out", `"date":"2099-01-01","submissionDatetime":"2099-01-01T20:00:00Z"`, ""},
		{"older shape, midnight in Alberta", `"datetime":"2024-01-09T07:00:00.000Z"`, "2024-01-09"},
		{"older shape, midnight in British Columbia", `"datetime":"2024-01-09T08:00:00.000Z"`, "2024-01-09"},
		{"older shape, evening", `"datetime":"2024-01-10T02:00:00.000Z"`, "2024-01-09"},
	} {
		batch := collect(t, `{"submissionID":"a","location":{"latitude":51.3,"longitude":-117.5},`+tc.fields+`}`)
		got := ""
		if len(batch.Reports) == 1 {
			got = batch.Reports[0].ObservedOn
		}
		if got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestCollect_GivenCodesItDoesNotKnow_ThenUnknownAndTheOriginalKept(t *testing.T) {
	batch := collect(t, `{"submissionID":"a","date":"2026-12-24","location":{"latitude":51.3,"longitude":-117.5},"avalanches":[
		{"startedBy":["unsure"],"aspect":["up"],"elevation":"unsure","size":"unsure","problem":"unsure"},
		{"startedBy":["natural","skier"],"aspect":["NW","N"],"size":"9"},
		{"startedBy":["explosives"]},{"startedBy":["helicopter"]}]}`)
	a := batch.Reports[0].Avalanches
	if a[0].Trigger != "unknown" || a[0].DestructiveSize != nil || a[0].Problem != "" || len(a[0].Aspects)+len(a[0].Elevations) != 0 ||
		a[0].Given != (avalanchelog.Given{Size: "unsure", Aspect: "up", Elevation: "unsure", Trigger: "unsure", Problem: "unsure"}) {
		t.Errorf("unknown codes = %+v", a[0])
	}
	if a[1].Trigger != "person" || a[1].DestructiveSize != nil || !reflect.DeepEqual(a[1].Aspects, []string{"N", "NW"}) {
		t.Errorf("two triggers = %+v", a[1])
	}
	if a[2].Trigger != "explosive" || a[3].Trigger != "other" {
		t.Errorf("triggers = %q, %q", a[2].Trigger, a[3].Trigger)
	}
}

func TestCollect_CutsALongTextAtAWholeCharacter(t *testing.T) {
	batch := collect(t, `{"submissionID":"a","date":"2026-12-24","location":{"latitude":51.3,"longitude":-117.5},"comments":"x`+strings.Repeat("é", 15_000)+`"}`)
	if got := batch.Reports[0].Text; len(got) != 19_999 || !strings.HasSuffix(got, "é") {
		t.Errorf("%d bytes", len(got))
	}
}

func TestCollect_GivenAFailureOrNoTime_ThenAnError(t *testing.T) {
	if _, err := avcanlog.New(answer(`{}`), now).Collect(context.Background(), "2026-12-19", ""); err == nil {
		t.Error("an odd answer: want an error")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := avcanlog.New(answer(`{"items":[]}`), now).Collect(ctx, "2026-12-19", ""); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want no request after the time ran out", err)
	}
}

// The samples must show up near the points the local stack is tried at, whatever the day is.
func TestSamples_OnAnyDay_ThenBothRangesHaveAvalanches(t *testing.T) {
	later := func() time.Time { return time.Date(2027, 3, 3, 23, 30, 0, 0, time.UTC) }
	service := avalanchelog.NewService(memorylog.New(), []avalanchelog.Source{avcanlog.New(avcanlogtest.Samples{Now: later}, later)},
		avalanchelog.Options{Now: later, Logger: slog.New(slog.DiscardHandler)})
	for days, want := range map[int][2]int{7: {2, 2}, 30: {4, 3}} {
		found, err := service.Near(context.Background(), 51.3014, -117.52, days, avalanchelog.Access{})
		if err != nil {
			t.Fatal(err)
		}
		if got := [2]int{len(found.Reports), avalanchelog.Summarise(found.Reports).Avalanches}; got != want || found.Credits[0].Status != "ok" {
			t.Errorf("%d days: %v reports and avalanches, want %v; credit %+v", days, got, want, found.Credits[0])
		}
	}
}
