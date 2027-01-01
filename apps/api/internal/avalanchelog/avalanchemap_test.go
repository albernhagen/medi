package avalanchelog_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avalanchelogtest"
	"medi/internal/avalanchelog/memorylog"
)

// readsStore counts the reads of the store, and fails them while broken.
type readsStore struct {
	*memorylog.Store
	reads  atomic.Int32
	broken atomic.Bool
}

func (r *readsStore) read() error {
	r.reads.Add(1)
	if r.broken.Load() {
		return errors.New("firestore answered 503")
	}
	return nil
}

func (r *readsStore) State(ctx context.Context, source string) (avalanchelog.State, error) {
	r.reads.Add(1)
	return r.Store.State(ctx, source)
}

func (r *readsStore) Season(ctx context.Context, source string, season int, access avalanchelog.Access) ([]avalanchelog.SeasonEntry, bool, error) {
	if err := r.read(); err != nil {
		return nil, false, err
	}
	return r.Store.Season(ctx, source, season, access)
}

func (r *readsStore) Details(ctx context.Context, source string, ids []string, access avalanchelog.Access) (map[string]avalanchelog.Detail, error) {
	r.reads.Add(1)
	return r.Store.Details(ctx, source, ids, access)
}

// slide is a report with one avalanche.
func slide(source, id, on string, lat, lon float64, change func(*avalanchelog.Avalanche)) avalanchelog.Report {
	r := avalanchelogtest.Report(source, id, on)
	r.Latitude, r.Longitude = lat, lon
	a := avalanchelog.Avalanche{DestructiveSize: avalanchelogtest.Number(2.0), Trigger: avalanchelog.TriggerNatural, Type: avalanchelog.TypeSlab,
		Problem: avalanchelog.ProblemWindSlab, Aspects: []string{"N"}, Elevations: []string{avalanchelog.AboveTreeline}}
	if change != nil {
		change(&a)
	}
	r.Avalanches = []avalanchelog.Avalanche{a}
	return r
}

// west holds Colorado and southern British Columbia.
var west = avalanchelog.MapQuery{Box: avalanchelog.Box{MinLatitude: 36, MaxLatitude: 52, MinLongitude: -120, MaxLongitude: -100},
	From: "2026-10-01", To: "2026-12-26"}

// mapLog is a log whose two sources were just collected to their end, over these reports.
func mapLog(t *testing.T, reports ...avalanchelog.Report) (*avalanchelog.Service, *readsStore, *clock) {
	t.Helper()
	store, clock := &readsStore{Store: memorylog.New()}, &clock{t: avalanchelogtest.At}
	_ = store.Save(t.Context(), reports)
	for _, source := range []string{"avcan", avalanchelog.CAIC} {
		_ = store.UpdateState(t.Context(), source, func(avalanchelog.State) (avalanchelog.State, bool) {
			return avalanchelog.State{CollectedAt: clock.t, BackfilledTo: avalanchelog.BackfillUntil, BackfillVersion: "2",
				BackfillDoneAt: clock.t, IndexedTo: avalanchelog.FirstSeason, IndexVersion: "2"}, true
		})
	}
	return avalanchelog.NewService(store, []avalanchelog.Source{&fakeSource{}},
		avalanchelog.Options{Now: clock.now, Logger: slog.New(slog.DiscardHandler), Paged: &fakePages{}, PagedOff: true}), store, clock
}

func askMap(t *testing.T, s *avalanchelog.Service, q avalanchelog.MapQuery, access avalanchelog.Access) avalanchelog.MapAnswer {
	t.Helper()
	got, err := s.Map(t.Context(), q, access)
	if err != nil {
		t.Fatalf("%+v: %v", q, err)
	}
	return got
}

func featureIDs(a avalanchelog.MapAnswer) string {
	var out []string
	for _, f := range a.Features {
		out = append(out, fmt.Sprintf("%s.%d", f.ReportID, f.Number))
	}
	return strings.Join(out, " ")
}

func TestMap_GivenABoxAndDays_ThenItsAvalanchesNewestFirst(t *testing.T) {
	two := slide("avcan", "two", "2026-12-20", 51.3, -117.5, nil)
	two.Avalanches = append(two.Avalanches, avalanchelog.Avalanche{Trigger: avalanchelog.TriggerPerson, Aspects: []string{}, Elevations: []string{}})
	two.Text = strings.Repeat("é", 600)
	removed := slide("avcan", "removed", "2026-12-20", 51.3, -117.5, nil)
	removed.RemovedAt = avalanchelogtest.At
	s, _, _ := mapLog(t, two, removed, avalanchelogtest.Report("avcan", "no-avalanche", "2026-12-20"),
		slide("avcan", "corner", "2026-10-01", 36, -120, nil), slide("avcan", "last-day", "2026-12-26", 52, -100, nil),
		slide("avcan", "season-before", "2026-09-30", 51.3, -117.5, nil), slide("avcan", "too-late", "2026-12-27", 51.3, -117.5, nil),
		slide("avcan", "north", "2026-12-20", 52.01, -117.5, nil), slide("avcan", "west", "2026-12-20", 51.3, -120.01, nil))
	got := askMap(t, s, west, avalanchelog.Access{})
	if ids := featureIDs(got); got.Grouped || len(got.Cells) != 0 || ids != "last-day.1 two.1 two.2 corner.1" {
		t.Errorf("grouped %v, features %q", got.Grouped, ids)
	}
	if f := got.Features[1]; f.Source != "avcan" || f.URL != "https://example.invalid/two" || f.Text != strings.Repeat("é", 500)+"…" || f.ObservedOn != "2026-12-20" ||
		f.Latitude != 51.3 || f.Longitude != -117.5 || *f.DestructiveSize != 2 || f.Trigger != "natural" || f.Type != "slab" || f.Problem != "windSlab" {
		t.Errorf("feature = %+v", f)
	}
	if s := got.Summary; s.Avalanches != 4 || *s.LargestSize != 2 || s.PersonTriggered != 1 ||
		!reflect.DeepEqual(s.Rose, []avalanchelog.RoseCount{{Aspect: "N", Elevation: "aboveTreeline", Count: 3}, {Aspect: "unknown", Elevation: "unknown", Count: 1}}) {
		t.Errorf("summary = %+v", s)
	}
	if want := []avalanchelog.MonthCount{{Month: 10, Count: 1}, {Month: 12, Count: 3}}; !reflect.DeepEqual(got.Months, want) {
		t.Errorf("months = %+v", got.Months)
	}
	if len(got.Credits) != 1 || got.Credits[0].ID != "avcan" || got.Credits[0].Status != avalanchelog.StatusOK {
		t.Errorf("credits = %+v", got.Credits)
	}
}

func TestMap_GivenMoreThan500_ThenCellsThatCountEveryOne(t *testing.T) {
	var reports []avalanchelog.Report
	for i := range 500 {
		reports = append(reports, slide("avcan", fmt.Sprintf("r%03d", i), "2026-12-20", 36.5+float64(i%10)*1.5, -119.5+float64(i%7)*3, nil))
	}
	s, _, _ := mapLog(t, reports...)
	if got := askMap(t, s, west, avalanchelog.Access{}); got.Grouped || len(got.Features) != 500 || got.Summary.Avalanches != 500 {
		t.Errorf("500 avalanches: grouped %v, %d features", got.Grouped, len(got.Features))
	}
	// Two in the north-east corner, on the box's edge and near it.
	s, _, _ = mapLog(t, append(reports, slide("avcan", "edge", "2026-12-20", 52, -100, func(a *avalanchelog.Avalanche) { a.DestructiveSize = nil }),
		slide("avcan", "near", "2026-12-20", 51.8, -100.4, func(a *avalanchelog.Avalanche) { *a.DestructiveSize = 3.5 }))...)
	got := askMap(t, s, west, avalanchelog.Access{})
	if !got.Grouped || len(got.Features) != 0 || got.Summary.Avalanches != 502 || got.Months[0] != (avalanchelog.MonthCount{Month: 12, Count: 502}) {
		t.Fatalf("502 avalanches: grouped %v, %d features, summary %+v", got.Grouped, len(got.Features), got.Summary)
	}
	total := 0
	for _, c := range got.Cells {
		total += c.Count
	}
	if last := got.Cells[len(got.Cells)-1]; total != 502 || len(got.Cells) > 256 || last.Count != 2 || last.Latitude != 51.9 || last.Longitude != -100.2 || *last.LargestSize != 3.5 {
		t.Errorf("%d cells hold %d; the last is %+v", len(got.Cells), total, last)
	}
}

func TestMap_AppliesEachFilterToTheFeaturesTheCellsAndTheSummary(t *testing.T) {
	few := []avalanchelog.Report{
		slide("avcan", "plain", "2026-12-20", 51.3, -117.5, nil),
		slide("avcan", "big", "2026-12-20", 51.3, -117.5, func(a *avalanchelog.Avalanche) { *a.DestructiveSize = 3 }),
		slide("avcan", "skier", "2026-12-20", 51.3, -117.5, func(a *avalanchelog.Avalanche) { a.Trigger = avalanchelog.TriggerPerson }),
		slide("avcan", "east", "2026-12-20", 51.3, -117.5, func(a *avalanchelog.Avalanche) { a.Aspects = []string{"E", "SE"} }),
		slide("avcan", "low", "2026-12-20", 51.3, -117.5, func(a *avalanchelog.Avalanche) { a.Elevations = []string{avalanchelog.BelowTreeline} }),
		slide("avcan", "october", "2026-10-20", 51.3, -117.5, nil),
		slide("avcan", "bare", "2026-12-20", 51.3, -117.5, func(a *avalanchelog.Avalanche) {
			*a = avalanchelog.Avalanche{Trigger: avalanchelog.TriggerUnknown, Aspects: []string{}, Elevations: []string{}}
		}),
	}
	var many []avalanchelog.Report
	for i := range 501 {
		for _, r := range few {
			r.SourceID = fmt.Sprintf("%s-%d", r.SourceID, i)
			many = append(many, r)
		}
	}
	single, _, _ := mapLog(t, few...)
	grouped, _, _ := mapLog(t, many...)
	for want, filter := range map[string]func(*avalanchelog.MapQuery){
		"big":     func(q *avalanchelog.MapQuery) { q.MinSize = 2.5 },
		"skier":   func(q *avalanchelog.MapQuery) { q.Trigger = avalanchelog.TriggerPerson },
		"east":    func(q *avalanchelog.MapQuery) { q.Aspect = "SE" },
		"low":     func(q *avalanchelog.MapQuery) { q.Elevation = avalanchelog.BelowTreeline },
		"october": func(q *avalanchelog.MapQuery) { q.Month = 10 },
		"bare":    func(q *avalanchelog.MapQuery) { q.Aspect, q.Elevation = avalanchelog.Unknown, avalanchelog.Unknown },
	} {
		q := west
		filter(&q)
		got := askMap(t, single, q, avalanchelog.Access{})
		if featureIDs(got) != want+".1" || got.Summary.Avalanches != 1 || len(got.Months) != 1 || got.Months[0].Count != 1 {
			t.Errorf("%s: features %q, summary %+v, months %+v", want, featureIDs(got), got.Summary, got.Months)
		}
		got = askMap(t, grouped, q, avalanchelog.Access{})
		if !got.Grouped || len(got.Cells) != 1 || got.Cells[0].Count != 501 || got.Summary.Avalanches != 501 || got.Months[0].Count != 501 {
			t.Errorf("%s, grouped: cells %+v, summary %+v, months %+v", want, got.Cells, got.Summary, got.Months)
		}
	}
	q := west
	q.MinSize = 2
	if got := askMap(t, single, q, avalanchelog.Access{}); got.Summary.Avalanches != 6 {
		t.Errorf("size 2 and up: %d, want all but the one without a size", got.Summary.Avalanches)
	}
}

func TestMap_GivenNoAccess_ThenTheAnswerIsTheSameAsWithoutCAIC(t *testing.T) {
	for name, caics := range map[string]int{"a few": 3, "enough to group": 600} {
		public := []avalanchelog.Report{slide("avcan", "public", "2026-12-20", 49.5, -117, nil)}
		all := slices.Clone(public)
		for i := range caics {
			all = append(all, slide(avalanchelog.CAIC, fmt.Sprint("c", i), "2026-11-20", 39.8, -105.8, func(a *avalanchelog.Avalanche) { *a.DestructiveSize = 4 }))
		}
		with, _, _ := mapLog(t, all...)
		without, _, _ := mapLog(t, public...)
		// The reader asks first, so that an answer kept for a reader would show.
		reader := askMap(t, with, west, reader)
		if reader.Summary.Avalanches != caics+1 || *reader.Summary.LargestSize != 4 || len(reader.Credits) != 2 || reader.Grouped != (caics > 500) {
			t.Errorf("%s: the reader's answer: %+v", name, reader.Summary)
		}
		got, want := askMap(t, with, west, avalanchelog.Access{}), askMap(t, without, west, avalanchelog.Access{})
		if !reflect.DeepEqual(got, want) || len(got.Features) != 1 || len(got.Credits) != 1 {
			t.Errorf("%s: got %+v, want %+v", name, got, want)
		}
	}
}

func TestMap_GivenABoxAwayFromColorado_ThenNoCAICCreditForAReader(t *testing.T) {
	store := memorylog.New()
	s := avalanchelog.NewService(store, []avalanchelog.Source{&fakeSource{}},
		avalanchelog.Options{Now: (&clock{t: avalanchelogtest.At}).now, Logger: slog.New(slog.DiscardHandler), Paged: &fakePages{outside: true}})
	if got := askMap(t, s, west, reader); len(got.Credits) != 1 || got.Credits[0].ID != "avcan" {
		t.Errorf("credits = %+v", got.Credits)
	}
}

func TestMap_GivenTheSameRequestWithin5Minutes_ThenNoReadOfTheStore(t *testing.T) {
	s, store, clock := mapLog(t, slide("avcan", "a", "2026-12-20", 51.3, -117.5, nil))
	reads := func(q avalanchelog.MapQuery, access avalanchelog.Access) int32 {
		t.Helper()
		before := store.reads.Load()
		askMap(t, s, q, access)
		return store.reads.Load() - before
	}
	// Two states and one season, and the reports' details.
	if n := reads(west, avalanchelog.Access{}); n != 4 {
		t.Errorf("the first request read %d times, want 4", n)
	}
	clock.add(5*time.Minute - time.Second)
	if n := reads(west, avalanchelog.Access{}); n != 0 {
		t.Errorf("the same request read %d times", n)
	}
	other := west
	other.Month = 12
	if reads(west, reader) == 0 || reads(other, avalanchelog.Access{}) == 0 {
		t.Error("another reader or filter got the kept answer")
	}
	clock.add(time.Second)
	if n := reads(west, avalanchelog.Access{}); n == 0 {
		t.Error("the answer was kept for more than 5 minutes")
	}
	// A failure is not kept.
	store.broken.Store(true)
	other.Month = 11
	if _, err := s.Map(t.Context(), other, avalanchelog.Access{}); err == nil {
		t.Fatal("a broken store: want an error")
	}
	store.broken.Store(false)
	askMap(t, s, other, avalanchelog.Access{})
}

// The one who asked first may move the map on, and others wait for the same answer.
func TestMap_GivenACanceledRequest_ThenTheAnswerIsStillMade(t *testing.T) {
	s, _, _ := mapLog(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Map(ctx, west, avalanchelog.Access{}); err != nil {
		t.Error(err)
	}
}

func TestMap_ReadsNoSeasonThatCannotHoldAnything(t *testing.T) {
	s, store, _ := mapLog(t)
	q := west
	for _, tc := range []struct {
		from, to string
		seasons  int32
	}{
		{"2026-12-20", "2026-12-26", 1}, {"2026-09-20", "2026-12-26", 2}, {"0001-01-01", "9999-12-31", 17},
		{"2005-01-01", "2005-02-01", 0}, {"2030-01-01", "2030-02-01", 0},
	} {
		q.From, q.To = tc.from, tc.to
		before := store.reads.Load()
		got := askMap(t, s, q, avalanchelog.Access{})
		if n := store.reads.Load() - before - 2; n != tc.seasons || got.Credits[0].Status != avalanchelog.StatusOK {
			t.Errorf("%s to %s: %d seasons, credits %+v; want %d and ok", tc.from, tc.to, n, got.Credits, tc.seasons)
		}
	}
}

func TestMap_GivenAWrongRequest_ThenAPlainReason(t *testing.T) {
	s, store, _ := mapLog(t)
	for want, change := range map[string]func(*avalanchelog.MapQuery){
		"south must be less":         func(q *avalanchelog.MapQuery) { q.MinLatitude = q.MaxLatitude },
		"west less than east":        func(q *avalanchelog.MapQuery) { q.MinLongitude = -90 },
		"south and north must be":    func(q *avalanchelog.MapQuery) { q.MinLatitude = math.NaN() },
		"-180 to 180":                func(q *avalanchelog.MapQuery) { q.MinLongitude = math.Inf(-1) },
		"too large: at most 60":      func(q *avalanchelog.MapQuery) { q.MinLatitude = -9 },
		"120 from west to east":      func(q *avalanchelog.MapQuery) { q.MaxLongitude = 0.5 },
		"from and to must be days":   func(q *avalanchelog.MapQuery) { q.From = "2026-02-30" },
		"such as 2026-12-24":         func(q *avalanchelog.MapQuery) { q.To = "" },
		"from must not be after to":  func(q *avalanchelog.MapQuery) { q.From = "2026-12-27" },
		"size must be 1 to 5":        func(q *avalanchelog.MapQuery) { q.MinSize = 5.5 },
		"trigger must be natural":    func(q *avalanchelog.MapQuery) { q.Trigger = "skier" },
		"aspect must be N":           func(q *avalanchelog.MapQuery) { q.Aspect = "NNE" },
		"elevation must be belowTre": func(q *avalanchelog.MapQuery) { q.Elevation = "alpine" },
		"month must be 1 to 12":      func(q *avalanchelog.MapQuery) { q.Month = 13 },
	} {
		q := west
		change(&q)
		_, err := s.Map(t.Context(), q, avalanchelog.Access{})
		var wrong avalanchelog.QueryError
		if !errors.As(err, &wrong) || !strings.Contains(string(wrong), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	if n := store.reads.Load(); n != 0 {
		t.Errorf("wrong requests read the store %d times", n)
	}
	q := west
	q.Box = avalanchelog.Box{MinLatitude: 10, MaxLatitude: 70, MinLongitude: -170, MaxLongitude: -50}
	askMap(t, s, q, avalanchelog.Access{}) // the largest box
}

// indexStore notes the seasons whose lists were made, and says that each read some reports.
type indexStore struct {
	*memorylog.Store
	reports int
	failAt  int
	made    []int
}

func (i *indexStore) IndexSeason(_ context.Context, _ string, season int) (int, error) {
	if season == i.failAt {
		return 0, errors.New("firestore answered 503")
	}
	i.made = append(i.made, season)
	return i.reports, nil
}

func TestCollect_MakesTheListsOfReportsStoredBeforeASeasonsWorthAtATime(t *testing.T) {
	store, clock := &indexStore{Store: memorylog.New(), reports: 2_500, failAt: 2023}, &clock{t: avalanchelogtest.At}
	s := avalanchelog.NewService(store, []avalanchelog.Source{&fakeSource{}}, avalanchelog.Options{Now: clock.now, Logger: slog.New(slog.DiscardHandler)})
	status := func(from string) string {
		t.Helper()
		clock.add(31 * time.Minute)
		q := west
		q.From = from
		return askMap(t, s, q, avalanchelog.Access{}).Credits[0].Status
	}
	if got := status("2026-12-20"); got != avalanchelog.StatusOK || !slices.Equal(store.made, []int{2026, 2025}) {
		t.Errorf("made %v, status %s", store.made, got)
	}
	// Season 2023 fails once and is asked for again.
	if got := status("2024-12-20"); got != avalanchelog.StatusStale || !slices.Equal(store.made, []int{2026, 2025, 2024}) {
		t.Errorf("made %v, status %s", store.made, got)
	}
	store.failAt = 0
	for range 70 {
		status("2026-12-20")
	}
	if len(store.made) != 17 || !slices.Contains(store.made, 2023) || store.made[16] != avalanchelog.FirstSeason {
		t.Errorf("made %v, want each season once", store.made)
	}
	if got := status("2010-10-01"); got != avalanchelog.StatusOK {
		t.Errorf("with every list made and the backfill at its end: %s", got)
	}
}

func TestSeasonOf(t *testing.T) {
	for day, want := range map[string]int{"2026-10-01": 2026, "2027-09-30": 2026, "2026-09-30": 2025, "2027-01-01": 2026, "": 0, "2026-13-01": 0} {
		if got := avalanchelog.SeasonOf(day); got != want {
			t.Errorf("%q is in %d, want %d", day, got, want)
		}
	}
	if from, to := avalanchelog.SeasonDays(2026); from != "2026-10-01" || to != "2027-09-30" {
		t.Errorf("season 2026 is %s to %s", from, to)
	}
}

func TestMakeLists_GivenItFails_ThenTheNextRunStartsHalfAnHourLater(t *testing.T) {
	store, clock := &indexStore{Store: memorylog.New(), failAt: 2026}, &clock{t: avalanchelogtest.At}
	_ = store.UpdateState(t.Context(), avalanchelog.CAIC, func(state avalanchelog.State) (avalanchelog.State, bool) {
		state.BlockedAt = clock.t
		return state, true
	})
	s := avalanchelog.NewService(store, nil, avalanchelog.Options{Now: clock.now, Logger: slog.New(slog.DiscardHandler), Paged: &fakePages{}})
	askAt := func(after time.Duration) []int {
		clock.add(after)
		if _, err := s.Near(t.Context(), lat, lon, 7, reader); err != nil {
			t.Fatal(err)
		}
		return store.made
	}
	askAt(0)
	store.failAt = 2025
	if made := askAt(29 * time.Minute); len(made) != 0 {
		t.Errorf("within half an hour: made %v", made)
	}
	if made := askAt(time.Minute); !slices.Equal(made, []int{2026}) {
		t.Errorf("after half an hour: made %v", made)
	}
}

// stopStore ends the collection in its next write of reports, as when the process stops there.
type stopStore struct {
	*indexStore
	stops bool
}

func (s *stopStore) stop() {
	if s.stops {
		s.stops = false
		panic("the process stopped")
	}
}

func (s *stopStore) Save(ctx context.Context, reports []avalanchelog.Report) error {
	s.stop()
	return s.indexStore.Save(ctx, reports)
}

func (s *stopStore) MarkRemoved(ctx context.Context, source string, ids []string, at time.Time) error {
	s.stop()
	return s.indexStore.MarkRemoved(ctx, source, ids, at)
}

// A process that stops between a list and its reports writes nothing down after it.
func TestCollect_GivenACollectionStoppedInAWrite_ThenEveryListIsMadeAgainOnce(t *testing.T) {
	for name, second := range map[string][]avalanchelog.Report{
		"a save":    {report("a", "2026-12-24"), report("b", "2026-12-24")},
		"a removal": {report("b", "2026-12-24")},
	} {
		source := &fakeSource{reports: []avalanchelog.Report{report("a", "2026-12-24"), report("b", "2026-12-24")}}
		if name == "a save" {
			source.reports = source.reports[:1]
		}
		store, clock := &stopStore{indexStore: &indexStore{Store: memorylog.New()}}, &clock{t: avalanchelogtest.At}
		_ = store.UpdateState(t.Context(), "avcan", func(avalanchelog.State) (avalanchelog.State, bool) {
			return avalanchelog.State{BackfilledTo: avalanchelog.BackfillUntil, BackfillVersion: "2", IndexedTo: avalanchelog.FirstSeason, IndexVersion: "2"}, true
		})
		s := avalanchelog.NewService(store, []avalanchelog.Source{source}, avalanchelog.Options{Now: clock.now, Logger: slog.New(slog.DiscardHandler)})
		near(t, s, 7)
		clock.add(31 * time.Minute)
		source.reports, store.stops = second, true
		near(t, s, 7)
		if store.stops || len(store.made) != 0 {
			t.Fatalf("%s: stopped %v, made %v; want a stop and no list", name, !store.stops, store.made)
		}
		for range 2 {
			clock.add(31 * time.Minute)
			near(t, s, 7)
		}
		if len(store.made) != 17 {
			t.Errorf("%s: made %v, want each of 17 seasons once", name, store.made)
		}
	}
}

// A source that isn't asked any more has no next collection, so a run that only makes lists does it.
func TestMakeLists_GivenABlockedSourceStoppedInAWrite_ThenEveryListIsMadeAgainOnce(t *testing.T) {
	store, clock := &indexStore{Store: memorylog.New()}, &clock{t: avalanchelogtest.At}
	_ = store.UpdateState(t.Context(), avalanchelog.CAIC, func(avalanchelog.State) (avalanchelog.State, bool) {
		return avalanchelog.State{BlockedAt: clock.t, Writing: true, IndexedTo: avalanchelog.FirstSeason, IndexVersion: "2"}, true
	})
	s := avalanchelog.NewService(store, nil, avalanchelog.Options{Now: clock.now, Logger: slog.New(slog.DiscardHandler), Paged: &fakePages{}})
	for range 2 {
		near(t, s, 7)
		clock.add(31 * time.Minute)
	}
	if len(store.made) != 17 {
		t.Errorf("made %v, want each of 17 seasons once", store.made)
	}
}

// Cloud Run may stop every collection in the pause between two pages, after a page was written.
func TestCollect_GivenEveryCollectionStopsBetweenTwoPages_ThenTheOldestSeasonIsStillListed(t *testing.T) {
	store, clock := &indexStore{Store: memorylog.New(), reports: 5_000}, &clock{t: avalanchelogtest.At}
	feed, pauses := &fakePages{}, 0
	feed.post(1_000, "2026-11-01")
	s := avalanchelog.NewService(store, nil, avalanchelog.Options{Now: clock.now, Logger: slog.New(slog.DiscardHandler), Paged: feed,
		Sleep: func(context.Context, time.Duration) error {
			if pauses++; pauses%2 == 0 {
				panic("the process stopped")
			}
			return nil
		}})
	for i := range 17 {
		feed.post(1, "2026-12-24")
		if _, err := s.Near(t.Context(), lat, lon, 7, reader); err != nil {
			t.Fatal(err)
		}
		state, _ := store.State(t.Context(), avalanchelog.CAIC)
		if state.LeaseUntil.IsZero() || pauses != 2*(i+1) {
			t.Fatalf("collection %d wasn't stopped: %d pauses, state %+v", i+1, pauses, state)
		}
		clock.add(31 * time.Minute)
	}
	state, _ := store.State(t.Context(), avalanchelog.CAIC)
	if len(store.made) != 17 || state.IndexedTo != avalanchelog.FirstSeason {
		t.Errorf("made %v, state %+v; want each of 17 seasons once", store.made, state)
	}
}
