package avalanchelog_test

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avalanchelogtest"
)

var start = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

const lat, lon = 51.3, -117.52

type window struct{ from, to string }

// fakeSource is a Collector. The last days come from recent and older months are empty unless month is set.
type fakeSource struct {
	mu         sync.Mutex
	recent     []avalanchelog.Report
	unreadable int
	err        error
	monthErr   error
	month      func(from, to string) []avalanchelog.Report
	recents    []window
	months     []window
	gate       chan struct{}
}

func (f *fakeSource) Source() avalanchelog.Source {
	return avalanchelog.Source{ID: "avcan", Name: "Avalanche Canada", URL: "https://avalanche.ca/min"}
}

func (f *fakeSource) Collect(_ context.Context, from, to string) (avalanchelog.Collection, error) {
	if to == "" && f.gate != nil {
		<-f.gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if to != "" {
		f.months = append(f.months, window{from, to})
		if f.monthErr != nil || f.month == nil {
			return avalanchelog.Collection{}, f.monthErr
		}
		return avalanchelog.Collection{Reports: f.month(from, to)}, nil
	}
	f.recents = append(f.recents, window{from, to})
	return avalanchelog.Collection{Reports: f.recent, Unreadable: f.unreadable}, f.err
}

// world is a service whose process can restart over the same store.
type world struct {
	t      *testing.T
	now    time.Time
	store  avalanchelog.Store
	source *fakeSource
	svc    *avalanchelog.Service
}

func newWorld(t *testing.T, reports ...avalanchelog.Report) *world {
	w := &world{t: t, now: start, store: avalanchelog.NewMemoryStore(), source: &fakeSource{recent: reports}}
	w.restart()
	return w
}

func (w *world) restart() {
	w.svc = avalanchelog.NewService(slog.New(slog.DiscardHandler), w.store, func() time.Time { return w.now }, w.source)
}

// ids reads the point, waits for the older months and returns the reports' ids and the source's status.
func (w *world) ids(days int) ([]string, avalanchelog.Status) {
	w.t.Helper()
	got, err := w.svc.Near(context.Background(), lat, lon, days)
	if err != nil {
		w.t.Fatal(err)
	}
	w.svc.Wait()
	ids := []string{}
	for _, r := range got.Reports {
		ids = append(ids, r.SourceID)
	}
	return ids, got.Sources[0].Status
}

func (w *world) want(days int, status avalanchelog.Status, ids ...string) {
	w.t.Helper()
	got, gotStatus := w.ids(days)
	if !slices.Equal(got, ids) && len(got)+len(ids) > 0 || gotStatus != status {
		w.t.Errorf("got %v, %s; want %v, %s", got, gotStatus, ids, status)
	}
}

func report(id, date string) avalanchelog.Report { return avalanchelogtest.Report("avcan", id, date) }

func TestMemoryStore(t *testing.T) {
	avalanchelogtest.RunStore(t, func(*testing.T) avalanchelog.Store { return avalanchelog.NewMemoryStore() })
}

func TestNear_KeepsReportsWithin50KmAndTheDaysNewestFirst(t *testing.T) {
	far := report("far", "2026-12-25")
	far.Latitude = lat + 0.46 // about 51 km
	near := report("near", "2026-12-25")
	near.Latitude = lat + 0.44 // about 49 km
	w := newWorld(t, report("a", "2026-12-19"), far, near, report("today", "2026-12-26"))
	w.source.month = func(string, string) []avalanchelog.Report {
		return []avalanchelog.Report{report("older", "2026-12-18"), report("oldest", "2026-11-26"), report("too-old", "2026-11-25")}
	}
	w.want(7, avalanchelog.StatusOK, "today", "near", "a")
	// The older month arrived after the first answer.
	w.want(30, avalanchelog.StatusOK, "today", "near", "a", "older", "oldest")
	w.want(7, avalanchelog.StatusOK, "today", "near", "a")
	if n := len(w.source.recents); n != 1 {
		t.Errorf("collections = %d, want 1 while the store is fresh", n)
	}
}

func TestNear_GivenAStoreOlderThan30Minutes_ThenOneCollectionOfTheLast7Days(t *testing.T) {
	w := newWorld(t, report("a", "2026-12-24"))
	w.want(7, avalanchelog.StatusOK, "a")
	w.now = start.Add(30 * time.Minute)
	w.want(7, avalanchelog.StatusOK, "a")
	if n := len(w.source.recents); n != 1 {
		t.Fatalf("collections at 30 minutes = %d, want 1", n)
	}
	w.now = start.Add(31 * time.Minute)
	w.restart() // the state is in the store, not in memory
	w.source.recent = append(w.source.recent, report("b", "2026-12-26"))
	w.want(7, avalanchelog.StatusOK, "b", "a")
	w.want(7, avalanchelog.StatusOK, "b", "a")
	if want := []window{{"2026-12-19", ""}, {"2026-12-19", ""}}; !slices.Equal(w.source.recents, want) {
		t.Errorf("collections = %v, want %v", w.source.recents, want)
	}
}

func TestNear_GivenAFailedCollection_ThenStoredReportsMarkedStale(t *testing.T) {
	w := newWorld(t, report("a", "2026-12-24"))
	w.want(7, avalanchelog.StatusOK, "a")
	w.now = start.Add(time.Hour)
	w.source.err = errors.New("down")
	w.want(7, avalanchelog.StatusStale, "a")
	w.now = w.now.Add(59 * time.Second)
	w.want(7, avalanchelog.StatusStale, "a")
	if n := len(w.source.recents); n != 2 {
		t.Errorf("collections = %d, want no retry within a minute", n)
	}
	w.now = w.now.Add(time.Second)
	w.source.err = nil
	w.want(7, avalanchelog.StatusOK, "a")
}

func TestNear_GivenNothingEverCollected_ThenFailed(t *testing.T) {
	w := newWorld(t)
	w.source.err = errors.New("down")
	w.want(7, avalanchelog.StatusFailed)
	if n := len(w.source.months); n != 0 {
		t.Errorf("months = %d, want none after a failed collection", n)
	}
	// An answer in which nothing can be read is a failure too.
	w.source.err, w.source.unreadable = nil, 3
	w.now = w.now.Add(time.Minute)
	w.want(7, avalanchelog.StatusFailed)
}

func TestNear_GivenRequestsAtOnce_ThenOneCollection(t *testing.T) {
	w := newWorld(t, report("a", "2026-12-24"))
	w.source.gate = make(chan struct{})
	other := avalanchelog.NewService(slog.New(slog.DiscardHandler), w.store, func() time.Time { return w.now }, w.source)
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if got, err := w.svc.Near(context.Background(), lat, lon, 7); err != nil || len(got.Reports) != 1 {
				t.Errorf("got %+v, %v", got, err)
			}
		})
	}
	// Another instance over the same store doesn't wait, and doesn't collect.
	for {
		state, err := w.store.State(context.Background(), "avcan")
		if err != nil {
			t.Fatal(err)
		}
		if !state.LeaseUntil.IsZero() {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if got, err := other.Near(context.Background(), lat, lon, 7); err != nil || got.Sources[0].Status != avalanchelog.StatusFailed {
		t.Errorf("other instance: %+v, %v", got, err)
	}
	close(w.source.gate)
	wg.Wait()
	w.svc.Wait()
	if n := len(w.source.recents); n != 1 {
		t.Errorf("collections = %d, want 1", n)
	}
}

func TestBackfill_FetchesTwoOlderMonthsARunBackTo2016AcrossRestarts(t *testing.T) {
	w := newWorld(t)
	w.ids(7)
	if want := []window{{"2026-11-19", "2026-12-19"}, {"2026-10-20", "2026-11-19"}}; !slices.Equal(w.source.months, want) {
		t.Fatalf("months = %v, want %v", w.source.months, want)
	}
	w.ids(7)
	if n := len(w.source.months); n != 2 {
		t.Fatalf("months while fresh = %d, want 2", n)
	}
	for runs := 0; w.source.months[len(w.source.months)-1].from != "2016-01-01"; runs++ {
		if runs > 100 {
			t.Fatal("the backfill never got to 2016")
		}
		before := len(w.source.months)
		w.restart()
		w.now = w.now.Add(31 * time.Minute)
		w.ids(7)
		if n := len(w.source.months) - before; n < 1 || n > 2 {
			t.Fatalf("a run fetched %d months", n)
		}
	}
	for i, m := range w.source.months {
		from, _ := time.Parse(time.DateOnly, m.from)
		to, _ := time.Parse(time.DateOnly, m.to)
		if days := int(to.Sub(from).Hours()/24) + 1; days > 31 || days < 1 {
			t.Errorf("%v is %d days", m, days)
		}
		if i > 0 && m.to != w.source.months[i-1].from {
			t.Errorf("%v leaves a gap after %v", m, w.source.months[i-1])
		}
	}
	done := len(w.source.months)
	w.now = w.now.Add(31 * time.Minute)
	w.ids(7)
	if len(w.source.months) != done {
		t.Error("the backfill went on after 2016-01-01")
	}
}

func TestBackfill_GivenAFailedMonth_ThenTheNextRunAsksForItAgain(t *testing.T) {
	w := newWorld(t, report("a", "2026-12-24"))
	w.source.monthErr = errors.New("down")
	w.want(7, avalanchelog.StatusOK, "a")
	w.now = start.Add(31 * time.Minute)
	w.source.monthErr = nil
	w.want(7, avalanchelog.StatusOK, "a")
	if m := w.source.months; len(m) != 3 || m[0] != m[1] {
		t.Errorf("months = %v, want the failed one again, then one more", m)
	}
}

func TestCollect_GivenAReportNoLongerListed_ThenItIsHiddenUntilItIsBack(t *testing.T) {
	// edge is dated the second of the days fetched, and first the first, which is never marked.
	a, b, edge, first := report("a", "2026-12-24"), report("b", "2026-12-25"), report("edge", "2026-12-20"), report("first", "2026-12-19")
	w := newWorld(t, a, b, edge, first)
	w.source.month = func(string, string) []avalanchelog.Report { return []avalanchelog.Report{report("old", "2026-12-10")} }
	w.ids(30)
	next := func(unreadable int, reports ...avalanchelog.Report) {
		w.now = w.now.Add(31 * time.Minute)
		w.source.recent, w.source.unreadable = reports, unreadable
	}
	next(1, b)
	w.want(30, avalanchelog.StatusOK, "b", "a", "edge", "first", "old") // partly unreadable: nothing is gone
	next(0)
	w.want(30, avalanchelog.StatusOK, "b", "a", "edge", "first", "old") // empty: nothing is gone
	next(0, b)
	w.want(30, avalanchelog.StatusOK, "b", "first", "old") // old is outside the days fetched
	stored, err := w.store.Reports(context.Background(), "avcan", "2026-12-24", "2026-12-24")
	if err != nil || len(stored) != 1 || !stored[0].RemovedAt.Equal(w.now) {
		t.Errorf("stored = %+v, %v; want a kept, removed at %s", stored, err, w.now)
	}
	removedAt := w.now
	next(0, b)
	w.want(30, avalanchelog.StatusOK, "b", "first", "old")
	if stored, _ := w.store.Reports(context.Background(), "avcan", "2026-12-24", "2026-12-24"); !stored[0].RemovedAt.Equal(removedAt) {
		t.Errorf("removed at %s, want the first time kept", stored[0].RemovedAt)
	}
	next(0, a, b)
	w.want(30, avalanchelog.StatusOK, "b", "a", "first", "old")
}

func TestCollect_AfterAQuietSpell_ThenGoesBackToTheLastCollection(t *testing.T) {
	w := newWorld(t)
	w.ids(7)
	w.now = start.AddDate(0, 0, 12)
	w.ids(7)
	w.now = start.AddDate(0, 0, 100)
	w.ids(7)
	if want := []window{{"2026-12-19", ""}, {"2026-12-26", ""}, {"2027-03-06", ""}}; !slices.Equal(w.source.recents, want) {
		t.Errorf("collections = %v, want %v (at most 30 days back)", w.source.recents, want)
	}
}

func TestCollect_AfterAQuietSpellOver30Days_ThenTheDaysBetweenAreFetchedInSpans(t *testing.T) {
	w := newWorld(t)
	if err := w.store.SaveState(context.Background(), "avcan", avalanchelog.State{BackfilledTo: avalanchelog.BackfillStart}); err != nil {
		t.Fatal(err)
	}
	w.ids(7)
	// run reads after some quiet days and returns the older spans that asked for.
	run := func(quietDays int) []window {
		w.restart() // the gap is in the store, not in memory
		w.source.months = nil
		w.now = w.now.AddDate(0, 0, quietDays)
		w.ids(7)
		return w.source.months
	}
	state := func() avalanchelog.State {
		st, err := w.store.State(context.Background(), "avcan")
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	steps := []struct {
		quietDays int
		want      []window
	}{
		// Collected on 26 December, then on 5 April, which reads from 6 March.
		{100, []window{{"2027-02-04", "2027-03-06"}, {"2027-01-05", "2027-02-04"}}},
		{1, []window{{"2026-12-26", "2027-01-05"}}},
		{1, nil},
		// A second quiet spell before the first gap is done: every day of both is fetched.
		{100, []window{{"2027-05-17", "2027-06-16"}, {"2027-04-17", "2027-05-17"}}}, // 7 April to 16 July
		{40, []window{{"2027-06-26", "2027-07-26"}, {"2027-05-27", "2027-06-26"}}},  // to 25 August
		{1, []window{{"2027-04-27", "2027-05-27"}, {"2027-04-07", "2027-04-27"}}},
		{1, nil},
	}
	for i, step := range steps {
		if got := run(step.quietDays); !slices.Equal(got, step.want) {
			t.Errorf("run %d: spans = %v, want %v", i+1, got, step.want)
		}
	}
	if st := state(); st.GapFrom != "" || st.GapTo != "" || st.BackfilledTo != avalanchelog.BackfillStart {
		t.Errorf("state = %+v, want no gap left and the older months as they were", st)
	}

	// A span that fails is asked for again, and the older months wait for it.
	w.source.monthErr = errors.New("down")
	failed := run(50)
	w.source.monthErr = nil
	if again := run(1); len(failed) != 1 || len(again) != 1 || failed[0] != again[0] {
		t.Errorf("failed %v, then %v; want the same span again", failed, again)
	}
}

func TestCollect_GivenAReportInTheGap_ThenItIsStored(t *testing.T) {
	w := newWorld(t)
	w.ids(7)
	w.now = start.AddDate(0, 0, 61) // 25 February, which reads from 26 January
	w.source.month = func(from, to string) []avalanchelog.Report {
		if from <= "2027-01-10" && "2027-01-10" <= to {
			return []avalanchelog.Report{report("quiet", "2027-01-10")}
		}
		return nil
	}
	w.ids(7)
	if got, err := w.store.Reports(context.Background(), "avcan", "2027-01-01", "2027-01-31"); err != nil || len(got) != 1 {
		t.Errorf("stored = %+v, %v; want the report from the quiet spell", got, err)
	}
}

// brokenStore fails its reads or its writes, and counts the lists read.
type brokenStore struct {
	avalanchelog.Store
	stateErr, putErr error
	lists            int
}

func (b *brokenStore) Reports(ctx context.Context, source, from, to string) ([]avalanchelog.Report, error) {
	b.lists++
	return b.Store.Reports(ctx, source, from, to)
}

func TestNear_WhileNothingChanges_ThenTheReportsAreReadOnce(t *testing.T) {
	w := newWorld(t, report("a", "2026-12-24"))
	if err := w.store.SaveState(context.Background(), "avcan", avalanchelog.State{BackfilledTo: avalanchelog.BackfillStart}); err != nil {
		t.Fatal(err)
	}
	counted := &brokenStore{Store: w.store}
	w.store = counted
	w.restart()
	for _, step := range []struct{ days, want int }{
		{7, 2}, // the collection's own read, then the answer's
		{7, 2}, {30, 3}, {7, 3}, {30, 3},
	} {
		w.want(step.days, avalanchelog.StatusOK, "a")
		if counted.lists != step.want {
			t.Errorf("%d days: %d reads, want %d", step.days, counted.lists, step.want)
		}
	}
}

func (b *brokenStore) State(ctx context.Context, source string) (avalanchelog.State, error) {
	if b.stateErr != nil {
		return avalanchelog.State{}, b.stateErr
	}
	return b.Store.State(ctx, source)
}

func (b *brokenStore) Put(ctx context.Context, reports []avalanchelog.Report) error {
	if b.putErr != nil {
		return b.putErr
	}
	return b.Store.Put(ctx, reports)
}

func TestNear_GivenABrokenStore_ThenAnErrorOrStale(t *testing.T) {
	w := newWorld(t, report("a", "2026-12-24"))
	broken := &brokenStore{Store: w.store, stateErr: errors.New("firestore down")}
	w.store = broken
	w.restart()
	if _, err := w.svc.Near(context.Background(), lat, lon, 7); !errors.Is(err, broken.stateErr) {
		t.Errorf("err = %v, want the store's", err)
	}
	broken.stateErr = nil
	w.want(7, avalanchelog.StatusOK, "a")
	broken.putErr = errors.New("firestore refused")
	w.source.recent = append(w.source.recent, report("b", "2026-12-25"))
	w.now = start.Add(time.Hour)
	w.want(7, avalanchelog.StatusStale, "a")
}

func TestNear_GivenBadInput_ThenAnError(t *testing.T) {
	w := newWorld(t)
	for _, tc := range []struct {
		lat, lon float64
		days     int
		want     error
	}{{91, 0, 7, avalanchelog.ErrInvalidLatitude}, {0, 181, 7, avalanchelog.ErrInvalidLongitude}, {0, 0, 31, nil}, {0, 0, 0, nil}} {
		_, err := w.svc.Near(context.Background(), tc.lat, tc.lon, tc.days)
		if err == nil || tc.want != nil && !errors.Is(err, tc.want) {
			t.Errorf("%+v: err = %v", tc, err)
		}
	}
	if len(w.source.recents) != 0 {
		t.Error("bad input ran a collection")
	}
}

func TestSummarize_CountsAvalanchesByAspectAndBand(t *testing.T) {
	avalanche := func(size float64, trigger avalanchelog.Trigger, band avalanchelog.Band, aspects ...string) avalanchelog.Avalanche {
		return avalanchelog.Avalanche{Size: size, Trigger: trigger, Band: band, Aspects: aspects}
	}
	got := avalanchelog.Summarize([]avalanchelog.Nearby{
		{Report: avalanchelog.Report{Avalanches: []avalanchelog.Avalanche{
			avalanche(1.5, avalanchelog.TriggerPerson, avalanchelog.BandAbove, "NW", "N"),
			avalanche(2.5, avalanchelog.TriggerNatural, avalanchelog.BandBelow, "N"),
		}}},
		{Report: avalanchelog.Report{}},
		{Report: avalanchelog.Report{Avalanches: []avalanchelog.Avalanche{
			avalanche(0, avalanchelog.TriggerPerson, avalanchelog.BandAbove, "N"),
			avalanche(0, avalanchelog.TriggerUnknown, ""),
		}}},
	})
	rose := ""
	for _, p := range got.Rose {
		rose += p.Aspect + " " + string(p.Band) + " " + strconv.Itoa(p.Count) + ";"
	}
	if got.Avalanches != 4 || got.LargestSize != 2.5 || got.PersonTriggered != 2 || rose != "N above 2;N below 1;NW above 1;  1;" {
		t.Errorf("summary = %+v, rose %q", got, rose)
	}
}
