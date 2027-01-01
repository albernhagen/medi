// Package avalanchelogtest holds the tests every avalanchelog.Store must pass: the one in memory, the one
// in Firestore against a fake, and the same against the emulator.
package avalanchelogtest

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"medi/internal/avalanchelog"
)

// At is a time with no more precision than Firestore keeps.
var At = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

// Report is a report with no avalanche at Rogers Pass.
func Report(source, id, observedOn string) avalanchelog.Report {
	return avalanchelog.Report{
		Source: source, SourceID: id, URL: "https://example.invalid/" + id, ObservedOn: observedOn,
		Latitude: 51.3, Longitude: -117.52, Title: "Report " + id, Region: "Selkirks", Text: "Line one\nLine two",
		Activities: []string{}, Instability: []string{}, Avalanches: []avalanchelog.Avalanche{}, CollectedAt: At,
	}
}

// Number returns a pointer to n.
func Number[T int | float64](n T) *T { return &n }

// Box is 50 km or so around Rogers Pass, over four degree cells.
var Box = avalanchelog.Box{MinLatitude: 50.8, MaxLatitude: 51.8, MinLongitude: -118.3, MaxLongitude: -116.8}

// RunStoreContract checks a store. newStore returns an empty one.
func RunStoreContract(t *testing.T, newStore func(t *testing.T) avalanchelog.Store) {
	ctx := context.Background()
	save := func(t *testing.T, s avalanchelog.Store, reports ...avalanchelog.Report) {
		t.Helper()
		if err := s.Save(ctx, reports); err != nil {
			t.Fatal(err)
		}
	}
	near := func(t *testing.T, s avalanchelog.Store, from, to string) []avalanchelog.Report {
		t.Helper()
		got, err := s.Near(ctx, Box, from, to, avalanchelog.Access{CAIC: true})
		if err != nil {
			t.Fatal(err)
		}
		slices.SortFunc(got, func(a, b avalanchelog.Report) int { return strings.Compare(a.Source+a.SourceID, b.Source+b.SourceID) })
		return got
	}
	ids := func(reports []avalanchelog.Report) string {
		var out []string
		for _, r := range reports {
			out = append(out, r.SourceID)
		}
		return strings.Join(out, " ")
	}

	t.Run("a report comes back as it was saved", func(t *testing.T) {
		s := newStore(t)
		full := Report("avcan", "full", "2026-12-24")
		full.PostedAt, full.SawAvalanche = At.Add(-time.Hour), true
		full.Activities, full.Instability = []string{"skiing"}, []string{"whumpfing", "shootingCracks"}
		full.Caught, full.Killed = Number(1), Number(0)
		full.Incident = true
		full.ReportID, full.WeakLayers, full.ApproximateLocation = "full", "Facets\nSurface hoar", true
		full.Signs = []avalanchelog.Sign{{Code: avalanchelog.SignCracking, Strength: "Moderate"}, {Code: avalanchelog.SignCollapsing}}
		full.Avalanches = []avalanchelog.Avalanche{
			{DestructiveSize: Number(2.5), RelativeSize: Number(3.0), Trigger: avalanchelog.TriggerPerson, Type: avalanchelog.TypeSlab,
				Problem: avalanchelog.ProblemStormSlab, Aspects: []string{"N", "NE"}, Elevations: []string{avalanchelog.AboveTreeline},
				Given: avalanchelog.Given{Size: "2.5", Aspect: "N, NE", Elevation: "alpine", Trigger: "skier", Problem: "stormSlab"}},
			{Trigger: avalanchelog.TriggerUnknown, Aspects: []string{}, Elevations: []string{}},
		}
		bare := Report("other", "bare", "2026-12-24")
		save(t, s, full, bare)
		if got := near(t, s, "2026-12-24", "2026-12-24"); !reflect.DeepEqual(got, []avalanchelog.Report{full, bare}) {
			t.Errorf("got  %+v\nwant %+v", got, []avalanchelog.Report{full, bare})
		}
	})

	t.Run("near keeps to the box and the days, both ends included", func(t *testing.T) {
		s := newStore(t)
		west, far := Report("avcan", "west", "2026-12-20"), Report("avcan", "far", "2026-12-20")
		west.Latitude, west.Longitude = 50.9, -118.2
		far.Latitude, far.Longitude = 49.1, -123.1
		save(t, s, Report("avcan", "a-early", "2026-12-18"), Report("avcan", "b-first", "2026-12-19"), west, far,
			Report("avcan", "c-last", "2026-12-26"), Report("avcan", "d-late", "2026-12-27"))
		if got := ids(near(t, s, "2026-12-19", "2026-12-26")); got != "b-first c-last west" {
			t.Errorf("got %q", got)
		}
	})

	t.Run("more reports than one page all come back once", func(t *testing.T) {
		s := newStore(t)
		var many []avalanchelog.Report
		var want []string
		for i := range 330 {
			id := fmt.Sprintf("r%03d", i)
			many, want = append(many, Report("avcan", id, fmt.Sprintf("2026-12-%02d", 20+i%3))), append(want, id)
		}
		save(t, s, many...)
		if got := ids(near(t, s, "2026-12-20", "2026-12-22")); got != strings.Join(want, " ") {
			t.Errorf("near returned %d ids: %s", len(strings.Fields(got)), got)
		}
		if marks, err := s.Marks(ctx, "avcan", "2026-12-20", "2026-12-22"); err != nil || len(marks) != len(want) {
			t.Errorf("%d marks, %v; want %d", len(marks), err, len(want))
		}
	})

	t.Run("marks are one source's, and a removed report stays until it is saved again", func(t *testing.T) {
		s := newStore(t)
		kept, gone := Report("avcan", "kept", "2026-12-24"), Report("avcan", "gone", "2026-12-24")
		save(t, s, kept, gone, Report("other", "gone", "2026-12-24"), Report("avcan", "old", "2026-12-01"))
		if err := s.MarkRemoved(ctx, "avcan", []string{"gone"}, At); err != nil {
			t.Fatal(err)
		}
		marks, err := s.Marks(ctx, "avcan", "2026-12-20", "2026-12-26")
		want := map[string]avalanchelog.Mark{
			"kept": {ObservedOn: "2026-12-24", Hash: kept.Hash(), CollectedAt: At}, "gone": {ObservedOn: "2026-12-24", Hash: gone.Hash(), Removed: true, CollectedAt: At}}
		if err != nil || !reflect.DeepEqual(marks, want) {
			t.Errorf("marks = %+v, %v; want %+v", marks, err, want)
		}
		// By ID, whatever the day. An ID asked twice or not stored is no error.
		want["old"] = avalanchelog.Mark{ObservedOn: "2026-12-01", Hash: Report("avcan", "old", "2026-12-01").Hash(), CollectedAt: At}
		marks, err = s.MarksOf(ctx, "avcan", []string{"old", "gone", "none", "kept", "gone"})
		if err != nil || !reflect.DeepEqual(marks, want) {
			t.Errorf("marks by ID = %+v, %v; want %+v", marks, err, want)
		}
		if marks, err = s.MarksOf(ctx, "avcan", nil); err != nil || len(marks) != 0 {
			t.Errorf("marks of no ID = %+v, %v", marks, err)
		}
		removed := gone
		removed.RemovedAt = At
		if got := near(t, s, "2026-12-24", "2026-12-24"); len(got) != 3 || !reflect.DeepEqual(got[0], removed) || !got[2].RemovedAt.IsZero() {
			t.Errorf("after marking: %+v", got)
		}
		gone.Title = "Changed"
		save(t, s, gone)
		if got := near(t, s, "2026-12-24", "2026-12-24"); !got[0].RemovedAt.IsZero() || got[0].Title != "Changed" {
			t.Errorf("after saving again: %+v", got[0])
		}
	})

	t.Run("CAIC's reports come back only with access", func(t *testing.T) {
		s := newStore(t)
		save(t, s, Report("avcan", "public", "2026-12-24"), Report(avalanchelog.CAIC, "restricted", "2026-12-24"))
		if got := ids(near(t, s, "2026-12-19", "2026-12-26")); got != "public restricted" {
			t.Errorf("with access: %q", got)
		}
		got, err := s.Near(ctx, Box, "2026-12-19", "2026-12-26", avalanchelog.Access{})
		if err != nil || ids(got) != "public" {
			t.Errorf("without access: %q, %v", ids(got), err)
		}
	})

	reader := avalanchelog.Access{CAIC: true}
	slid := func(source, id, observedOn string) avalanchelog.Report {
		r := Report(source, id, observedOn)
		r.Avalanches = []avalanchelog.Avalanche{
			{DestructiveSize: Number(2.5), RelativeSize: Number(3.0), Trigger: avalanchelog.TriggerPerson, Type: avalanchelog.TypeSlab,
				Problem: avalanchelog.ProblemStormSlab, Aspects: []string{"N", "NE"}, Elevations: []string{avalanchelog.AboveTreeline},
				Given: avalanchelog.Given{Size: "2.5"}},
			{Trigger: avalanchelog.TriggerUnknown, Aspects: []string{}, Elevations: []string{}},
		}
		return r
	}
	season := func(t *testing.T, s avalanchelog.Store, source string, year int, access avalanchelog.Access) string {
		t.Helper()
		entries, whole, err := s.Season(ctx, source, year, access)
		if err != nil || !whole {
			t.Fatalf("season %d: whole %v, %v", year, whole, err)
		}
		var out []string
		for _, e := range entries {
			out = append(out, e.SourceID)
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}

	t.Run("a season's list holds its avalanches and field reports, as the map needs them", func(t *testing.T) {
		s := newStore(t)
		full := slid("avcan", "full", "2026-12-24")
		full.ReportID, full.Instability = "full", []string{"whumpfing"}
		full.Signs = []avalanchelog.Sign{{Code: avalanchelog.SignCracking, Strength: "Moderate"}, {Code: avalanchelog.SignCollapsing}}
		save(t, s, full, Report("avcan", "no-avalanche", "2026-12-24"), slid("avcan", "first", "2026-10-01"), slid("avcan", "last", "2027-09-30"),
			slid("avcan", "before", "2026-09-30"), slid("avcan", "after", "2027-10-01"), slid("other", "other", "2026-12-24"))
		for year, want := range map[int]string{2024: "", 2025: "before", 2026: "first full last no-avalanche", 2027: "after"} {
			if got := season(t, s, "avcan", year, avalanchelog.Access{}); got != want {
				t.Errorf("season %d = %q, want %q", year, got, want)
			}
		}
		entries, _, _ := s.Season(ctx, "avcan", 2026, avalanchelog.Access{})
		want := avalanchelog.SeasonEntry{SourceID: "full", ObservedOn: "2026-12-24", Latitude: full.Latitude, Longitude: full.Longitude,
			ReportID: full.ReportID, Instability: full.Instability, Signs: full.Signs, Avalanches: slices.Clone(full.Avalanches)}
		want.Avalanches[0].Given, want.Avalanches[0].RelativeSize = avalanchelog.Given{}, nil
		if i := slices.IndexFunc(entries, func(e avalanchelog.SeasonEntry) bool { return e.SourceID == "full" }); !reflect.DeepEqual(entries[i], want) {
			t.Errorf("entry = %+v, want %+v", entries[i], want)
		}
	})

	t.Run("a season's list follows changed, moved, removed and returning reports", func(t *testing.T) {
		s := newStore(t)
		a, b := slid("avcan", "a", "2026-12-24"), slid("avcan", "b", "2026-12-24")
		save(t, s, a, b, slid("avcan", "c", "2026-12-24"))
		a.ObservedOn = "2025-12-24" // a corrected year
		save(t, s, a)
		b.Avalanches = []avalanchelog.Avalanche{}
		save(t, s, b)
		if got := season(t, s, "avcan", 2026, reader); got != "b c" {
			t.Errorf("after the changes: %q", got)
		}
		if got := season(t, s, "avcan", 2025, reader); got != "a" {
			t.Errorf("the other season: %q", got)
		}
		if err := s.MarkRemoved(ctx, "avcan", []string{"a", "b", "c"}, At); err != nil {
			t.Fatal(err)
		}
		if got := season(t, s, "avcan", 2026, reader) + season(t, s, "avcan", 2025, reader); got != "" {
			t.Errorf("after the removal: %q", got)
		}
		save(t, s, slid("avcan", "c", "2026-12-24"))
		if got := season(t, s, "avcan", 2026, reader); got != "c" {
			t.Errorf("when it is back: %q", got)
		}
		// Made again from the reports, the lists are the same.
		for _, year := range []int{2025, 2026} {
			if _, err := s.IndexSeason(ctx, "avcan", year); err != nil {
				t.Fatal(err)
			}
		}
		if got := season(t, s, "avcan", 2025, reader) + "," + season(t, s, "avcan", 2026, reader); got != ",c" {
			t.Errorf("made again: %q", got)
		}
	})

	t.Run("a season's list leaves out a CAIC record that is no field report and has no avalanche", func(t *testing.T) {
		s := newStore(t)
		field, record := Report(avalanchelog.CAIC, "report-1", "2026-12-24"), Report(avalanchelog.CAIC, "1", "2026-12-24")
		field.ReportID, record.ReportID = "report-1", "report-1"
		save(t, s, field, record)
		if got := season(t, s, avalanchelog.CAIC, 2026, reader); got != "report-1" {
			t.Errorf("the list holds %q", got)
		}
	})

	t.Run("details are the shown reports' links, texts and facts", func(t *testing.T) {
		s := newStore(t)
		a := Report("avcan", "a", "2026-12-24")
		a.ApproximateLocation, a.SawAvalanche = true, true
		save(t, s, a, Report("avcan", "gone", "2026-12-24"))
		if err := s.MarkRemoved(ctx, "avcan", []string{"gone"}, At); err != nil {
			t.Fatal(err)
		}
		got, err := s.Details(ctx, "avcan", []string{"a", "gone", "none", "a"}, avalanchelog.Access{})
		if want := (map[string]avalanchelog.Detail{"a": {URL: "https://example.invalid/a", Text: "Line one\nLine two", ApproximateLocation: true, SawAvalanche: true}}); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("details = %+v, %v", got, err)
		}
	})

	t.Run("CAIC's seasons and details need access", func(t *testing.T) {
		s := newStore(t)
		save(t, s, slid(avalanchelog.CAIC, "restricted", "2026-12-24"))
		if with, without := season(t, s, avalanchelog.CAIC, 2026, reader), season(t, s, avalanchelog.CAIC, 2026, avalanchelog.Access{}); with != "restricted" || without != "" {
			t.Errorf("with access %q, without %q", with, without)
		}
		for access, want := range map[avalanchelog.Access]int{reader: 1, {}: 0} {
			if got, err := s.Details(ctx, avalanchelog.CAIC, []string{"restricted"}, access); err != nil || len(got) != want {
				t.Errorf("%+v: details = %+v, %v", access, got, err)
			}
		}
	})

	t.Run("nothing to save or mark is no error", func(t *testing.T) {
		s := newStore(t)
		save(t, s)
		if err := s.MarkRemoved(ctx, "avcan", nil, At); err != nil {
			t.Error(err)
		}
	})

	t.Run("state starts empty and changes only when asked", func(t *testing.T) {
		s := newStore(t)
		if got, err := s.State(ctx, "avcan"); err != nil || got != (avalanchelog.State{}) {
			t.Fatalf("state = %+v, %v; want none", got, err)
		}
		want := avalanchelog.State{CollectedAt: At, FailedAt: At.Add(time.Minute), BackfilledTo: "2026-11-26",
			BackfillVersion: "1", GapFrom: "2026-12-01", GapTo: "2026-12-13",
			GapPage: 7, GapSince: At.Add(time.Hour), GapEmptyAt: At.Add(5 * time.Hour), BackfillPage: 40, BackfillEmptyAt: At.Add(2 * time.Hour),
			BackfillDoneAt: At.Add(3 * time.Hour), BlockedAt: At.Add(4 * time.Hour), IndexedTo: 2019, IndexVersion: "1", Writing: true, Lease: "x", LeaseUntil: At.Add(2 * time.Minute)}
		for _, change := range []bool{true, false} {
			err := s.UpdateState(ctx, "avcan", func(avalanchelog.State) (avalanchelog.State, bool) {
				if change {
					return want, true
				}
				return avalanchelog.State{}, false
			})
			if err != nil {
				t.Fatal(err)
			}
			if got, err := s.State(ctx, "avcan"); err != nil || got != want {
				t.Errorf("state = %+v, %v; want %+v", got, err, want)
			}
		}
		if got, err := s.State(ctx, "other"); err != nil || got != (avalanchelog.State{}) {
			t.Errorf("another source's state = %+v, %v; want none", got, err)
		}
	})

	t.Run("one of two at once gets the lease", func(t *testing.T) {
		s := newStore(t)
		var claims atomic.Int32
		var wg sync.WaitGroup
		for i := range 2 {
			wg.Go(func() {
				mine := false
				err := s.UpdateState(ctx, "avcan", func(state avalanchelog.State) (avalanchelog.State, bool) {
					if mine = state.Lease == ""; mine {
						state.Lease = fmt.Sprint("lease", i)
					}
					return state, mine
				})
				if err != nil {
					t.Error(err)
				} else if mine {
					claims.Add(1)
				}
			})
		}
		wg.Wait()
		if n := claims.Load(); n != 1 {
			t.Errorf("%d claims, want 1", n)
		}
	})
}
