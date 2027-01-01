package avalanchelog_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avalanchelogtest"
	"medi/internal/avalanchelog/memorylog"
)

const (
	lat = 51.3
	lon = -117.52
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// fakeSource answers with its reports dated in the asked days, and notes each request.
type fakeSource struct {
	mu         sync.Mutex
	reports    []avalanchelog.Report
	extraIDs   []string
	unreadable int
	err        error
	asked      []string
	// gate, when set, holds each request until it is closed.
	gate chan struct{}
	// backfillErr fails only the requests with an end date.
	backfillErr error
	// skipsFirstDay leaves out the reports dated on the first asked day.
	skipsFirstDay bool
	panics        bool
}

func (f *fakeSource) Info() avalanchelog.Info {
	return avalanchelog.Info{ID: "avcan", Name: "Avalanche Canada", URL: "https://example.invalid"}
}

func (f *fakeSource) Signs(instability []string) []avalanchelog.Sign {
	if len(instability) == 0 {
		return nil
	}
	return []avalanchelog.Sign{{Code: instability[0]}}
}

func (f *fakeSource) Collect(_ context.Context, from, to string) (avalanchelog.Batch, error) {
	f.mu.Lock()
	f.asked = append(f.asked, from+".."+to)
	gate := f.gate
	f.mu.Unlock()
	if gate != nil {
		<-gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.panics {
		panic("odd answer")
	}
	if f.err != nil {
		return avalanchelog.Batch{}, f.err
	}
	if to != "" && f.backfillErr != nil {
		return avalanchelog.Batch{}, f.backfillErr
	}
	batch := avalanchelog.Batch{Unreadable: f.unreadable, IDs: append([]string{}, f.extraIDs...)}
	for _, r := range f.reports {
		if r.ObservedOn >= from && !(f.skipsFirstDay && r.ObservedOn == from) && (to == "" || r.ObservedOn <= to) {
			batch.Reports, batch.IDs = append(batch.Reports, r), append(batch.IDs, r.SourceID)
		}
	}
	return batch, nil
}

func (f *fakeSource) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.asked...)
}

func (f *fakeSource) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

// setup has a store whose backfill is over unless backfill is true, so a test counts only what it is about.
func setup(source *fakeSource, backfill bool) (*avalanchelog.Service, *memorylog.Store, *clock, avalanchelog.Options) {
	c := &clock{t: avalanchelogtest.At}
	store := memorylog.New()
	opts := avalanchelog.Options{Now: c.now, Logger: slog.New(slog.DiscardHandler), RecentOnly: !backfill}
	return avalanchelog.NewService(store, []avalanchelog.Source{source}, opts), store, c, opts
}

func near(t *testing.T, s *avalanchelog.Service, days int) avalanchelog.Found {
	t.Helper()
	found, err := s.Near(context.Background(), lat, lon, days, avalanchelog.Access{})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func shown(found avalanchelog.Found) string {
	var ids []string
	for _, r := range found.Reports {
		ids = append(ids, r.SourceID)
	}
	return strings.Join(ids, " ") + " " + found.Credits[0].Status
}

func report(id, on string) avalanchelog.Report { return avalanchelogtest.Report("avcan", id, on) }

func TestNear_GivenReports_ThenThoseWithin50KmAndTheDaysNewestFirst(t *testing.T) {
	far, edge, posted := report("far", "2026-12-25"), report("edge", "2026-12-22"), report("later-post", "2026-12-24")
	far.Latitude = lat + 0.46  // 51 km
	edge.Latitude = lat + 0.44 // 49 km
	posted.PostedAt = avalanchelogtest.At
	source := &fakeSource{reports: []avalanchelog.Report{edge, far, report("older", "2026-12-24"), posted, report("month", "2026-12-01")}}
	service, _, _, _ := setup(source, true)
	if got := shown(near(t, service, 7)); got != "later-post older edge ok" {
		t.Errorf("7 days: %q", got)
	}
	found := near(t, service, 30)
	if got := shown(found); got != "later-post older edge month ok" {
		t.Errorf("30 days: %q", got)
	}
	if km := found.Reports[2].DistanceKm; km < 48 || km > 50 {
		t.Errorf("distance = %v", km)
	}
}

func TestNear_GivenAFreshStore_ThenNoOutsideRequest(t *testing.T) {
	source := &fakeSource{reports: []avalanchelog.Report{report("a", "2026-12-24")}}
	service, _, c, _ := setup(source, false)
	near(t, service, 7)
	c.add(30 * time.Minute)
	near(t, service, 30)
	if got := source.requests(); !reflect.DeepEqual(got, []string{"2026-12-19.."}) {
		t.Fatalf("requests in 30 minutes = %v, want the last 7 days once", got)
	}
	c.add(time.Minute)
	near(t, service, 7)
	if n := len(source.requests()); n != 2 {
		t.Errorf("%d requests after 31 minutes, want 2", n)
	}
}

func TestNear_GivenARestart_ThenTheStoreIsStillFresh(t *testing.T) {
	source := &fakeSource{reports: []avalanchelog.Report{report("a", "2026-12-24")}}
	service, store, _, opts := setup(source, false)
	near(t, service, 7)
	restarted := avalanchelog.NewService(store, []avalanchelog.Source{source}, opts)
	if got := shown(near(t, restarted, 7)); got != "a ok" || len(source.requests()) != 1 {
		t.Errorf("got %q after %v", got, source.requests())
	}
}

func TestNear_GivenTheSourceFails_ThenStoredReportsAreServedStale(t *testing.T) {
	source := &fakeSource{reports: []avalanchelog.Report{report("a", "2026-12-24")}}
	service, _, c, _ := setup(source, true)
	near(t, service, 7)
	before := len(source.requests())
	source.set(func() { source.err = errors.New("down") })
	c.add(31 * time.Minute)
	found := near(t, service, 7)
	if got := shown(found); got != "a stale" || !found.Credits[0].CollectedAt.Equal(avalanchelogtest.At) {
		t.Errorf("got %q collected at %v", got, found.Credits[0].CollectedAt)
	}
	// A failed collection tries no older month, and nothing is asked again for a minute.
	near(t, service, 7)
	if n := len(source.requests()) - before; n != 1 {
		t.Errorf("%d requests while the source is down, want 1", n)
	}
	source.set(func() { source.err = nil })
	c.add(time.Minute)
	if got := shown(near(t, service, 7)); got != "a ok" {
		t.Errorf("a minute later: %q", got)
	}
}

func TestNear_GivenTheSourceNeverAnswered_ThenItIsFailedAndThereIsNothing(t *testing.T) {
	service, _, _, _ := setup(&fakeSource{err: errors.New("down")}, false)
	if got := shown(near(t, service, 7)); got != " failed" {
		t.Errorf("got %q", got)
	}
}

func TestNear_GivenReadsAtOnce_ThenOneCollection(t *testing.T) {
	source := &fakeSource{reports: []avalanchelog.Report{report("a", "2026-12-24")}, gate: make(chan struct{})}
	service, store, _, opts := setup(source, false)
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if got := shown(near(t, service, 7)); got != "a ok" {
				t.Errorf("got %q", got)
			}
		})
	}
	for len(source.requests()) == 0 {
		time.Sleep(time.Millisecond)
	}
	// Another process finds the collection running: it answers with what is stored and asks nothing.
	other := avalanchelog.NewService(store, []avalanchelog.Source{source}, opts)
	if got := shown(near(t, other, 7)); got != " failed" {
		t.Errorf("another process got %q", got)
	}
	close(source.gate)
	wg.Wait()
	if n := len(source.requests()); n != 1 {
		t.Errorf("%d requests, want 1", n)
	}
}

func TestNear_GivenACollectionThatDied_ThenAnotherStartsAfterTwoMinutes(t *testing.T) {
	source := &fakeSource{reports: []avalanchelog.Report{report("a", "2026-12-24")}, panics: true}
	service, _, c, _ := setup(source, false)
	near(t, service, 7)
	source.set(func() { source.panics = false })
	c.add(time.Minute)
	near(t, service, 7)
	if n := len(source.requests()); n != 1 {
		t.Fatalf("%d requests while the lease runs, want 1", n)
	}
	c.add(time.Minute)
	if got := shown(near(t, service, 7)); got != "a ok" {
		t.Errorf("after the lease: %q", got)
	}
}

func TestNear_GivenASlowSource_ThenTheReadAnswersWithWhatIsStored(t *testing.T) {
	source := &fakeSource{reports: []avalanchelog.Report{report("a", "2026-12-24")}}
	_, store, c, opts := setup(source, false)
	opts.Wait = 20 * time.Millisecond
	service := avalanchelog.NewService(store, []avalanchelog.Source{source}, opts)
	near(t, service, 7)
	source.set(func() { source.gate = make(chan struct{}) })
	defer close(source.gate)
	c.add(31 * time.Minute)
	if got := shown(near(t, service, 7)); got != "a stale" {
		t.Errorf("got %q", got)
	}
}

func TestCollect_GivenAReportGoneFromTheSource_ThenItIsHiddenUntilItComesBack(t *testing.T) {
	a, b := report("a", "2026-12-24"), report("b", "2026-12-23")
	b.Avalanches = []avalanchelog.Avalanche{{Trigger: avalanchelog.TriggerPerson}}
	source := &fakeSource{reports: []avalanchelog.Report{a, b}}
	service, store, c, _ := setup(source, false)
	near(t, service, 7)

	source.set(func() { source.reports = []avalanchelog.Report{a} })
	c.add(31 * time.Minute)
	for _, days := range []int{7, 30} {
		found := near(t, service, days)
		if got := shown(found); got != "a ok" || avalanchelog.Summarise(found.Reports).Avalanches != 0 {
			t.Errorf("%d days: %q, %+v", days, got, avalanchelog.Summarise(found.Reports))
		}
	}
	// Hidden, not erased: the record is kept with the time it was found gone.
	stored, _ := store.Near(context.Background(), avalanchelogtest.Box, "2026-12-23", "2026-12-23", avalanchelog.Access{})
	if len(stored) != 1 || !stored[0].RemovedAt.Equal(c.now()) || len(stored[0].Avalanches) != 1 {
		t.Errorf("stored = %+v", stored)
	}

	source.set(func() { source.reports = []avalanchelog.Report{a, b} })
	c.add(31 * time.Minute)
	if got := shown(near(t, service, 7)); got != "a b ok" {
		t.Errorf("after it came back: %q", got)
	}
}

func TestCollect_GivenAnAnswerThatProvesNothing_ThenNothingIsHidden(t *testing.T) {
	a, b := report("a", "2026-12-24"), report("b", "2026-12-23")
	for name, change := range map[string]func(*fakeSource){
		"empty":             func(f *fakeSource) { f.reports = nil },
		"partly unreadable": func(f *fakeSource) { f.reports, f.unreadable = f.reports[:1], 1 },
		"failed":            func(f *fakeSource) { f.err = errors.New("down") },
		// b is still there, but has lost its position, so it can't be stored again.
		"b not usable": func(f *fakeSource) { f.reports, f.extraIDs = f.reports[:1], []string{"b"} },
	} {
		source := &fakeSource{reports: []avalanchelog.Report{a, b}}
		service, _, c, _ := setup(source, false)
		near(t, service, 7)
		source.set(func() { change(source) })
		c.add(31 * time.Minute)
		if got := shown(near(t, service, 7)); !strings.HasPrefix(got, "a b ") {
			t.Errorf("%s: %q, want both kept", name, got)
		}
	}
}

func TestCollect_GivenAnAnswerWithNothingReadable_ThenItCountsAsAFailure(t *testing.T) {
	source := &fakeSource{reports: []avalanchelog.Report{report("a", "2026-12-24")}}
	service, _, c, _ := setup(source, false)
	near(t, service, 7)
	source.set(func() { source.reports, source.unreadable = nil, 170 })
	c.add(31 * time.Minute)
	if got := shown(near(t, service, 7)); got != "a stale" {
		t.Errorf("got %q", got)
	}
}

func TestCollect_GivenAReportOlderThanTheDaysRead_ThenItIsNotHidden(t *testing.T) {
	source := &fakeSource{reports: []avalanchelog.Report{report("a", "2026-12-26"), report("b", "2026-12-19")}}
	service, _, c, _ := setup(source, false)
	near(t, service, 7)
	c.add(24 * time.Hour)
	if got := shown(near(t, service, 30)); got != "a b ok" {
		t.Errorf("got %q", got)
	}
}

func TestCollect_GivenASourceThatLeavesItsFirstDayOut_ThenThatDaysReportIsNotHidden(t *testing.T) {
	source := &fakeSource{reports: []avalanchelog.Report{report("a", "2026-12-25"), report("first", "2026-12-20")}, skipsFirstDay: true}
	service, _, c, _ := setup(source, false)
	near(t, service, 7)
	c.add(24 * time.Hour)
	if got := shown(near(t, service, 30)); got != "a first ok" {
		t.Errorf("got %q", got)
	}
}

// savesStore counts the reports written.
type savesStore struct {
	*memorylog.Store
	saved int
}

func (s *savesStore) Save(ctx context.Context, reports []avalanchelog.Report) error {
	s.saved += len(reports)
	return s.Store.Save(ctx, reports)
}

func TestCollect_WritesOnlyWhatChanged(t *testing.T) {
	source := &fakeSource{reports: []avalanchelog.Report{report("a", "2026-12-24"), report("b", "2026-12-24")}}
	_, memory, c, opts := setup(source, false)
	store := &savesStore{Store: memory}
	service := avalanchelog.NewService(store, []avalanchelog.Source{source}, opts)
	near(t, service, 7)
	source.set(func() { source.reports[1].Title = "Edited" })
	c.add(31 * time.Minute)
	found := near(t, service, 7)
	if store.saved != 3 || found.Reports[1].Title != "Edited" {
		t.Errorf("%d reports written, title %q; want 2 and then the edited one", store.saved, found.Reports[1].Title)
	}
}

func TestBackfill_ReadsTwoOlderMonthsACollectionAndKeepsItsPlace(t *testing.T) {
	source := &fakeSource{}
	service, store, c, opts := setup(source, true)
	near(t, service, 7)
	if got, want := source.requests(), []string{"2026-12-19..", "2026-11-26..2026-12-26", "2026-10-27..2026-11-26"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("first collection asked %v, want %v", got, want)
	}
	c.add(31 * time.Minute)
	restarted := avalanchelog.NewService(store, []avalanchelog.Source{source}, opts)
	near(t, restarted, 7)
	if got, want := source.requests()[3:], []string{"2026-12-19..", "2026-09-27..2026-10-27", "2026-08-28..2026-09-27"}; !reflect.DeepEqual(got, want) {
		t.Errorf("after a restart asked %v, want %v", got, want)
	}
}

func TestBackfill_EndsAtTheFirstDayOf2016AndNeverAsksForMoreThan31Days(t *testing.T) {
	source := &fakeSource{}
	service, store, c, _ := setup(source, true)
	for range 80 {
		near(t, service, 7)
		c.add(31 * time.Minute)
	}
	state, _ := store.State(context.Background(), "avcan")
	if state.BackfilledTo != avalanchelog.BackfillUntil {
		t.Fatalf("backfilled to %q", state.BackfilledTo)
	}
	oldest := "9"
	for _, asked := range source.requests() {
		from, to, _ := strings.Cut(asked, "..")
		if to == "" {
			continue
		}
		oldest = min(oldest, from)
		first, _ := time.Parse(time.DateOnly, from)
		last, _ := time.Parse(time.DateOnly, to)
		if days := int(last.Sub(first).Hours()/24) + 1; days < 1 || days > 31 {
			t.Errorf("%s is %d days", asked, days)
		}
	}
	if oldest != avalanchelog.BackfillUntil {
		t.Errorf("the oldest day asked is %s", oldest)
	}
	near(t, service, 7)
	if got := source.requests(); !strings.HasSuffix(got[len(got)-1], "..") {
		t.Errorf("still asking for older months: %s", got[len(got)-1])
	}
}

func TestBackfill_GivenAFailure_ThenTheNextCollectionAsksForTheSameMonth(t *testing.T) {
	source := &fakeSource{reports: []avalanchelog.Report{report("a", "2026-12-24")}, backfillErr: errors.New("400")}
	service, _, c, _ := setup(source, true)
	if got := shown(near(t, service, 7)); got != "a ok" {
		t.Errorf("a failed older month changed the answer: %q", got)
	}
	source.set(func() { source.backfillErr = nil })
	c.add(31 * time.Minute)
	near(t, service, 7)
	got := source.requests()
	if len(got) != 5 || got[1] != "2026-11-26..2026-12-26" || got[3] != got[1] {
		t.Errorf("asked %v", got)
	}
}

func TestGap_GivenNoReadFor20Days_ThenTheMissedDaysAreReadWithTheLastSeven(t *testing.T) {
	source := &fakeSource{reports: []avalanchelog.Report{report("a", "2026-12-24")}}
	service, store, c, _ := setup(source, true)
	near(t, service, 7)
	source.set(func() { source.reports, source.asked = append(source.reports, report("missed", "2027-01-02")), nil })
	c.add(20 * 24 * time.Hour) // 2027-01-15
	if got := shown(near(t, service, 30)); got != "missed a ok" {
		t.Errorf("got %q", got)
	}
	// The gap takes the place of one older month.
	want := []string{"2027-01-08..", "2026-12-19..2027-01-08", "2026-09-27..2026-10-27"}
	if got := source.requests(); !reflect.DeepEqual(got, want) {
		t.Errorf("asked %v, want %v", got, want)
	}
	if state, _ := store.State(context.Background(), "avcan"); state.GapFrom+state.GapTo != "" {
		t.Errorf("the gap is still open: %+v", state)
	}
}

func TestGap_GivenALongOne_ThenTwoMonthsACollectionAcrossRestarts(t *testing.T) {
	source := &fakeSource{}
	service, store, c, opts := setup(source, true)
	near(t, service, 7)
	c.add(100 * 24 * time.Hour) // 2027-04-05
	source.set(func() { source.asked = nil })
	near(t, service, 7)
	c.add(31 * time.Minute)
	near(t, avalanchelog.NewService(store, []avalanchelog.Source{source}, opts), 7)
	want := []string{"2027-03-29..", "2027-02-27..2027-03-29", "2027-01-28..2027-02-27",
		"2027-03-29..", "2026-12-29..2027-01-28", "2026-12-19..2026-12-29"}
	if got := source.requests(); !reflect.DeepEqual(got, want) {
		t.Errorf("asked %v, want %v", got, want)
	}
}

func TestGap_GivenItCannotBeRead_ThenTheAnswerIsStaleAndASecondGapIsJoinedToIt(t *testing.T) {
	source := &fakeSource{}
	service, _, c, _ := setup(source, true)
	near(t, service, 7)
	source.set(func() {
		source.reports, source.backfillErr = []avalanchelog.Report{report("missed", "2027-01-02")}, errors.New("400")
	})
	c.add(20 * 24 * time.Hour) // 2027-01-15
	if got := shown(near(t, service, 30)); got != " stale" {
		t.Errorf("30 days with a gap in them: %q", got)
	}
	if got := shown(near(t, service, 7)); got != " ok" {
		t.Errorf("7 days, all read: %q", got)
	}
	source.set(func() { source.backfillErr, source.asked = nil, nil })
	c.add(10 * 24 * time.Hour) // 2027-01-25
	if got := shown(near(t, service, 30)); got != "missed ok" {
		t.Errorf("after the gap was read: %q", got)
	}
	want := []string{"2027-01-18..", "2026-12-19..2027-01-18", "2026-09-27..2026-10-27"}
	if got := source.requests(); !reflect.DeepEqual(got, want) {
		t.Errorf("asked %v, want %v", got, want)
	}
}

func TestBackfill_GivenAMonthWithNoUsableReport_ThenItStaysThere(t *testing.T) {
	for name, change := range map[string]func(*fakeSource, bool){
		"nothing decodes": func(f *fakeSource, bad bool) { f.unreadable = map[bool]int{true: 40}[bad] },
		"no day or place": func(f *fakeSource, bad bool) { f.extraIDs = map[bool][]string{true: {"x", "y"}}[bad] },
	} {
		source := &fakeSource{}
		service, store, c, _ := setup(source, true)
		near(t, service, 7) // back to 2026-10-27
		// A report in the last days keeps those readable.
		source.set(func() { source.reports = []avalanchelog.Report{report("a", "2026-12-26")}; change(source, true) })
		c.add(31 * time.Minute)
		if got := shown(near(t, service, 7)); got != "a ok" {
			t.Errorf("%s: %q", name, got)
		}
		if state, _ := store.State(context.Background(), "avcan"); state.BackfilledTo != "2026-10-27" {
			t.Errorf("%s: backfilled to %s, past a month nothing was stored from", name, state.BackfilledTo)
		}
		source.set(func() { change(source, false) })
		c.add(31 * time.Minute)
		near(t, service, 7)
		if state, _ := store.State(context.Background(), "avcan"); state.BackfilledTo != "2026-08-28" {
			t.Errorf("%s: backfilled to %s once the source could be read", name, state.BackfilledTo)
		}
	}
}

// Version 1 read the short elevation band codes of older reports as no band (MEDI-822), so a finished
// version 1 backfill is read again, once.
func TestBackfill_GivenAVersion1Backfill_ThenItStartsAgainFromTodayOnce(t *testing.T) {
	source := &fakeSource{}
	service, store, c, _ := setup(source, true)
	_ = store.UpdateState(context.Background(), "avcan", func(state avalanchelog.State) (avalanchelog.State, bool) {
		state.CollectedAt, state.BackfilledTo, state.BackfillVersion = avalanchelogtest.At.Add(-time.Hour), avalanchelog.BackfillUntil, "1"
		return state, true
	})
	near(t, service, 7)
	c.add(31 * time.Minute)
	near(t, service, 7)
	want := []string{
		"2026-12-19..", "2026-11-26..2026-12-26", "2026-10-27..2026-11-26",
		"2026-12-19..", "2026-09-27..2026-10-27", "2026-08-28..2026-09-27",
	}
	if got := source.requests(); !reflect.DeepEqual(got, want) {
		t.Errorf("asked %v, want %v", got, want)
	}
}

func TestNear_GivenOlderDaysNotReadYet_ThenOnlyTheLongerAnswerIsStale(t *testing.T) {
	service, _, _, _ := setup(&fakeSource{backfillErr: errors.New("400")}, true)
	if week, month := shown(near(t, service, 7)), shown(near(t, service, 30)); week != " ok" || month != " stale" {
		t.Errorf("7 days %q, 30 days %q", week, month)
	}
}

func TestNear_GivenAPoleOrABrokenStore(t *testing.T) {
	service, _, _, opts := setup(&fakeSource{}, false)
	if found, err := service.Near(context.Background(), 90, 0, 7, avalanchelog.Access{}); err != nil || len(found.Reports) != 0 {
		t.Errorf("the pole: %+v, %v", found, err)
	}
	broken := avalanchelog.NewService(brokenStore{memorylog.New()}, []avalanchelog.Source{&fakeSource{}}, opts)
	if _, err := broken.Near(context.Background(), lat, lon, 7, avalanchelog.Access{}); err == nil {
		t.Error("a store that can't be read: want an error")
	}
}

type brokenStore struct{ *memorylog.Store }

func (brokenStore) State(context.Context, string) (avalanchelog.State, error) {
	return avalanchelog.State{}, errors.New("firestore answered 503")
}

func TestCollect_NeverLogsAReportsText(t *testing.T) {
	var logs bytes.Buffer
	r := report("a", "2026-12-24")
	r.Title, r.Text = "secret title", "secret text"
	source := &fakeSource{reports: []avalanchelog.Report{r}, extraIDs: []string{"x"}}
	_, store, c, opts := setup(source, true)
	opts.Logger, opts.RecentOnly = slog.New(slog.NewTextHandler(&logs, nil)), false
	service := avalanchelog.NewService(store, []avalanchelog.Source{source}, opts)
	near(t, service, 7)
	source.set(func() { source.reports = nil })
	c.add(31 * time.Minute)
	near(t, service, 7)
	if !strings.Contains(logs.String(), "count=1") || strings.Contains(logs.String(), "secret") {
		t.Errorf("logs = %s", logs.String())
	}
}

func TestSummarise_CountsAvalanchesSizesPeopleAndTheRose(t *testing.T) {
	r := avalanchelog.Nearby{Report: report("a", "2026-12-24")}
	r.Avalanches = []avalanchelog.Avalanche{
		{DestructiveSize: avalanchelogtest.Number(1.5), Trigger: avalanchelog.TriggerPerson, Aspects: []string{"N", "NE"}, Elevations: []string{avalanchelog.AboveTreeline}},
		{DestructiveSize: avalanchelogtest.Number(3.0), Trigger: avalanchelog.TriggerNatural, Aspects: []string{"N"}, Elevations: []string{avalanchelog.AboveTreeline}},
		{Trigger: avalanchelog.TriggerUnknown},
	}
	got := avalanchelog.Summarise([]avalanchelog.Nearby{r, {Report: report("b", "2026-12-24")}})
	want := avalanchelog.Summary{Avalanches: 3, LargestSize: avalanchelogtest.Number(3.0), PersonTriggered: 1, Rose: []avalanchelog.RoseCount{
		{Aspect: "N", Elevation: "aboveTreeline", Count: 2}, {Aspect: "NE", Elevation: "aboveTreeline", Count: 1},
		{Aspect: "unknown", Elevation: "unknown", Count: 1}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if empty := avalanchelog.Summarise(nil); empty.LargestSize != nil || empty.Rose == nil {
		t.Errorf("nothing = %+v", empty)
	}
}
