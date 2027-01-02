package avalanchelog_test

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avalanchelogtest"
	"medi/internal/avalanchelog/memorylog"
	"medi/internal/logtest"
)

// fakePages is one list of CAIC's, or its feed with both: its reports newest first, 100 a page.
type fakePages struct {
	// field is the list of field reports, 50 a page. Nil means there is none this season.
	field   *fakePages
	per     int
	mu      sync.Mutex
	reports []avalanchelog.Report
	// dropped are IDs the feed still gives in a form that can't be stored.
	dropped map[string]bool
	asked   []int
	robots  error
	// fail is the answer to a page instead of its reports, until it is cleared.
	fail map[int]error
	// empty are the pages answered with no reports, whatever the feed holds.
	empty         map[int]bool
	beforeHistory int
	outside       bool
	gate          chan struct{}
}

func (f *fakePages) Info() avalanchelog.Info {
	return avalanchelog.Info{ID: avalanchelog.CAIC, Name: "CAIC", URL: "https://example.invalid"}
}

func (f *fakePages) Covers(avalanchelog.Box) bool { return !f.outside }

func (f *fakePages) Allowed(context.Context) error {
	if f.gate != nil {
		<-f.gate
	}
	return f.robots
}

func (f *fakePages) FieldReports(ctx context.Context, number int) (avalanchelog.Page, error) {
	if f.field == nil {
		return avalanchelog.Page{BeforeHistory: true}, nil
	}
	return f.field.Page(ctx, number)
}

func (f *fakePages) Page(_ context.Context, number int) (avalanchelog.Page, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, number)
	if err := f.fail[number]; err != nil {
		return avalanchelog.Page{}, err
	}
	if f.empty[number] {
		return avalanchelog.Page{}, nil
	}
	page, per := avalanchelog.Page{BeforeHistory: f.beforeHistory > 0 && number >= f.beforeHistory}, cmp.Or(f.per, 100)
	for _, r := range f.reports[min(per*(number-1), len(f.reports)):min(per*number, len(f.reports))] {
		page.IDs, page.Oldest = append(page.IDs, r.SourceID), r.ObservedOn
		if !f.dropped[r.SourceID] {
			page.Reports = append(page.Reports, r)
		}
	}
	return page, nil
}

// requests are the pages asked for since the last call.
func (f *fakePages) requests() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := strings.Trim(fmt.Sprint(f.asked), "[]")
	f.asked = nil
	return out
}

// post adds n new reports on top, dated a day.
func (f *fakePages) post(n int, day string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for range n {
		f.reports = slices.Insert(f.reports, 0, avalanchelogtest.Report(avalanchelog.CAIC, fmt.Sprintf("r%05d", len(f.reports)), day))
	}
}

type pagedSetup struct {
	feed    *fakePages
	store   *memorylog.Store
	clock   *clock
	opts    avalanchelog.Options
	service *avalanchelog.Service
	pauses  []time.Duration
}

// pagedLog has a feed of n reports from 2026-11-01. Its pauses take no time and are noted.
func pagedLog(n int) *pagedSetup {
	p := &pagedSetup{feed: &fakePages{fail: map[int]error{}, dropped: map[string]bool{}}, store: memorylog.New(), clock: &clock{t: avalanchelogtest.At}}
	p.feed.post(n, "2026-11-01")
	p.opts = avalanchelog.Options{Now: p.clock.now, Logger: slog.New(slog.DiscardHandler), Paged: p.feed,
		Sleep: func(ctx context.Context, d time.Duration) error {
			p.pauses = append(p.pauses, d)
			return ctx.Err()
		}}
	p.restart()
	return p
}

func (p *pagedSetup) restart() { p.service = avalanchelog.NewService(p.store, nil, p.opts) }

var reader = avalanchelog.Access{CAIC: true}

func (p *pagedSetup) read(t *testing.T, days int, access avalanchelog.Access) avalanchelog.Found {
	t.Helper()
	found, err := p.service.Near(context.Background(), lat, lon, days, access)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// collect makes a read that finds the last collection too old, and returns the pages it asked for.
func (p *pagedSetup) collect(t *testing.T) string {
	t.Helper()
	p.clock.add(31 * time.Minute)
	p.read(t, 7, avalanchelog.Access{})
	return p.feed.requests()
}

func (p *pagedSetup) state() avalanchelog.State {
	state, _ := p.store.State(context.Background(), avalanchelog.CAIC)
	return state
}

func (p *pagedSetup) missing(t *testing.T) int {
	t.Helper()
	var ids []string
	for _, r := range p.feed.reports {
		ids = append(ids, r.SourceID)
	}
	marks, err := p.store.MarksOf(context.Background(), avalanchelog.CAIC, ids)
	if err != nil {
		t.Fatal(err)
	}
	return len(ids) - len(marks)
}

func TestPages_ReadsFiveRecentAndFiveOlderPagesTwoSecondsApartAndResumes(t *testing.T) {
	p := pagedLog(3_000)
	if got := p.collect(t); got != "1 2 3 4 5 6 7 8 9 10" {
		t.Fatalf("the first collection read %s", got)
	}
	// The two others are for the field reports.
	if len(p.pauses) != 12 || slices.Max(p.pauses) != 2*time.Second || slices.Min(p.pauses) != 2*time.Second {
		t.Errorf("pauses = %v, want 2 seconds before each page", p.pauses)
	}
	// It goes on from the page it stopped at, also after a restart.
	p.restart()
	if got := p.collect(t); got != "1 10 11 12 13 14" {
		t.Errorf("the second collection read %s", got)
	}
	if state := p.state(); state.BackfillPage != 14 || state.GapPage != 0 || p.missing(t) != 1_600 {
		t.Errorf("state = %+v, %d not stored", state, p.missing(t))
	}
}

func TestPages_GivenAFreshStore_ThenNoRequest(t *testing.T) {
	p := pagedLog(50)
	p.collect(t)
	p.clock.add(30 * time.Minute)
	p.read(t, 7, reader)
	if got := p.feed.requests(); got != "" {
		t.Errorf("read %s within 30 minutes", got)
	}
}

func TestPages_StopsAtThePageThatHoldsAStoredReport(t *testing.T) {
	p := pagedLog(100)
	p.collect(t)
	p.collect(t) // the backfill finds an empty page, and waits a day
	p.feed.post(150, "2026-12-25")
	if got := p.collect(t); got != "1 2" {
		t.Errorf("read %s, want the pages up to the first stored report", got)
	}
	if state := p.state(); state.GapPage != 0 || p.missing(t) != 0 {
		t.Errorf("state = %+v, %d not stored", state, p.missing(t))
	}
}

func TestPages_StoresEachPageAndItsPlaceBeforeTheNext(t *testing.T) {
	p := pagedLog(1_000)
	p.feed.fail[3] = errors.New("CAIC answered HTTP 500")
	if got := p.collect(t); got != "1 2 3" || p.missing(t) != 800 || p.state().BackfillPage != 2 {
		t.Fatalf("read %s, %d not stored, state %+v", got, p.missing(t), p.state())
	}
	if found := p.read(t, 7, reader); found.Credits[0].Status != avalanchelog.StatusFailed {
		t.Errorf("credits = %+v", found.Credits)
	}
	delete(p.feed.fail, 3)
	if got := p.collect(t); got != "1 2 3 4 5 6" {
		t.Errorf("then read %s", got)
	}
}

// 750 new reports are more than five pages reach.
func TestPages_GivenMoreNewReportsThanFivePages_ThenTheRestIsAGapReadFirst(t *testing.T) {
	p := pagedLog(3_000)
	p.collect(t) // the backfill is at page 10
	p.feed.post(750, "2026-12-20")
	p.feed.fail[7] = errors.New("down")
	if got := p.collect(t); got != "1 2 3 4 5 6 7" {
		t.Fatalf("read %s", got)
	}
	if state := p.state(); state.GapPage != 6 || state.GapTo != "2026-12-20" || state.BackfillPage != 10 {
		t.Errorf("state = %+v", state)
	}
	if found := p.read(t, 30, reader); found.Credits[0].Status != avalanchelog.StatusStale {
		t.Errorf("30 days with a gap in them: %+v", found.Credits)
	}
	delete(p.feed.fail, 7)
	if got := p.collect(t); got != "1 6 7 8 10 11" {
		t.Errorf("then read %s, want the gap up to a report from before it, then the backfill", got)
	}
	if state := p.state(); state.GapPage != 0 || state.GapTo != "" || !state.GapSince.IsZero() {
		t.Errorf("the gap is still open: %+v", state)
	}
}

// flakyStore fails the left-th save or change of state from now. A save that fails has stored half of its
// reports.
type flakyStore struct {
	*memorylog.Store
	left int
}

func (f *flakyStore) fails() bool { f.left--; return f.left == 0 }

func (f *flakyStore) Save(ctx context.Context, reports []avalanchelog.Report) error {
	if f.fails() {
		_ = f.Store.Save(ctx, reports[:len(reports)/2])
		return errors.New("firestore answered 503")
	}
	return f.Store.Save(ctx, reports)
}

func (f *flakyStore) UpdateState(ctx context.Context, source string, change func(avalanchelog.State) (avalanchelog.State, bool)) error {
	if f.fails() {
		return errors.New("firestore answered 503")
	}
	return f.Store.UpdateState(ctx, source, change)
}

// Whatever fails, and however many reports arrive, nothing is lost for good.
func TestPages_GivenFailuresAndNewReports_ThenEveryReportIsStoredInTheEnd(t *testing.T) {
	for broken := range 16 { // which of the store's operations fails in every third collection
		p := pagedLog(600)
		store := &flakyStore{Store: p.store}
		p.service = avalanchelog.NewService(store, nil, p.opts)
		for i := range 15 {
			store.left = 0
			if i%3 == 2 {
				store.left = broken
			}
			p.feed.post([]int{0, 130, 620, 40, 250}[i%5], "2026-12-20")
			if broken%2 == 0 {
				p.feed.fail = map[int]error{i*7%12 + 1: errors.New("down")}
				p.feed.empty = map[int]bool{i*5%12 + 1: true}
			}
			p.collect(t)
		}
		store.left, p.feed.fail, p.feed.empty = 0, nil, nil
		for range 40 {
			p.clock.add(24 * time.Hour)
			p.collect(t)
		}
		if n := p.missing(t); n != 0 || p.state().BackfillDoneAt.IsZero() || p.state().GapPage != 0 {
			t.Errorf("operation %d fails: %d of %d reports are not stored; state %+v", broken, n, len(p.feed.reports), p.state())
		}
	}
}

func TestPages_GivenAnEmptyPage_ThenItIsTheEndOnlyWhenStillEmptyADayLater(t *testing.T) {
	p := pagedLog(700)
	all := p.feed.reports
	p.feed.reports = all[:650] // the last page is answered short, and page 8 is empty
	if got := p.collect(t); got != "1 2 3 4 5 6 7 8" {
		t.Fatalf("read %s", got)
	}
	if got := p.collect(t); got != "1" || !p.state().BackfillDoneAt.IsZero() {
		t.Errorf("the same day read %s, state %+v", got, p.state())
	}
	p.feed.reports = slices.Clone(all)
	p.feed.post(150, "2026-12-26")
	p.clock.add(24 * time.Hour)
	if got := p.collect(t); got != "1 2 8 9 10" || !p.state().BackfillDoneAt.IsZero() {
		t.Errorf("a day later, with more reports, read %s, state %+v", got, p.state())
	}
	p.clock.add(24 * time.Hour)
	if got := p.collect(t); got != "1 10" || p.state().BackfillDoneAt.IsZero() {
		t.Errorf("still empty a day later: read %s, state %+v", got, p.state())
	}
	p.clock.add(48 * time.Hour)
	if got := p.collect(t); got != "1" {
		t.Errorf("after the end read %s", got)
	}
	if found := p.read(t, 30, reader); found.Credits[0].Status != avalanchelog.StatusOK {
		t.Errorf("with the whole history read: %+v", found.Credits)
	}
}

// An empty answer in the middle of the feed says nothing about what comes after it.
func TestPages_GivenAnEmptyPageWhileCatchingUp_ThenTheRestIsReadLater(t *testing.T) {
	for name, tc := range map[string]struct {
		first             bool // the first collection of all
		reports, empty    int
		asked, afterwards string
	}{
		"new reports on two pages": {false, 150, 2, "1 2", "1 2"},
		"on page 4":                {false, 450, 4, "1 2 3 4", "1 3 4 5"},
		"the first collection":     {true, 450, 3, "1 2 3", "1 2 3 4 5 6"},
	} {
		p := pagedLog(100)
		if !tc.first {
			p.collect(t)
			p.collect(t) // the backfill finds its first empty page
		}
		p.feed.post(tc.reports, "2026-12-25")
		p.feed.empty = map[int]bool{tc.empty: true}
		if got := p.collect(t); got != tc.asked || p.missing(t) == 0 {
			t.Errorf("%s: read %s, %d not stored", name, got, p.missing(t))
		}
		if found := p.read(t, 30, reader); found.Credits[0].Status != avalanchelog.StatusStale {
			t.Errorf("%s: credits = %+v, want stale", name, found.Credits)
		}
		p.feed.empty = nil
		if got := p.collect(t); got != tc.afterwards || p.missing(t) != 0 || p.state().GapPage != 0 {
			t.Errorf("%s: then read %s, %d not stored, state %+v", name, got, p.missing(t), p.state())
		}
	}
}

func TestPages_GivenAnEmptyPageInAGap_ThenTheGapClosesOnlyWhenStillEmptyADayLater(t *testing.T) {
	gap := func() *pagedSetup {
		p := pagedLog(100)
		p.collect(t)
		p.feed.post(750, "2026-12-20")
		p.feed.empty = map[int]bool{7: true}
		if got := p.collect(t); got != "1 2 3 4 5 6 7" || p.state().GapPage != 6 || p.state().GapEmptyAt.IsZero() {
			t.Fatalf("read %s, state %+v", got, p.state())
		}
		return p
	}

	p := gap()
	if got := p.collect(t); got != "1 6 7" || p.state().GapPage != 6 {
		t.Errorf("the same day read %s, state %+v", got, p.state())
	}
	p.feed.empty = nil
	if p.collect(t); p.missing(t) != 0 || p.state().GapPage != 0 || !p.state().GapEmptyAt.IsZero() {
		t.Errorf("once page 7 is back: %d not stored, state %+v", p.missing(t), p.state())
	}

	p = gap()
	p.clock.add(24 * time.Hour)
	if got := p.collect(t); got != "1 6 7" || p.state().GapPage != 0 || p.state().GapTo != "" || !p.state().GapEmptyAt.IsZero() {
		t.Errorf("still empty a day later: read %s, state %+v", got, p.state())
	}

	// The gap now starts at another page, so what was seen of the old one says nothing.
	p = gap()
	p.feed.post(600, "2026-12-26")
	p.clock.add(24 * time.Hour)
	p.feed.empty = map[int]bool{6: true}
	if got := p.collect(t); got != "1 2 3 4 5 6" || p.state().GapPage != 5 || !p.state().GapEmptyAt.Equal(p.clock.now()) {
		t.Errorf("with a new gap before the old one: read %s, state %+v", got, p.state())
	}
}

func TestPages_StopsAtTheFirstPageBeforeTheHistory(t *testing.T) {
	p := pagedLog(3_000)
	p.feed.beforeHistory = 7
	p.collect(t)
	if got := p.collect(t); got != "1" || p.state().BackfillDoneAt.IsZero() || p.state().BackfillPage != 7 {
		t.Errorf("read %s, state %+v", got, p.state())
	}
}

func TestPages_GivenARefusal_ThenNothingIsAskedUntilAPersonClearsIt(t *testing.T) {
	refusal := fmt.Errorf("%w: HTTP 403", avalanchelog.ErrBlocked)
	for name, tc := range map[string]struct {
		refuse func(*fakePages)
		asked  string
	}{
		"robots.txt":             {func(f *fakePages) { f.robots = refusal }, ""},
		"the first page":         {func(f *fakePages) { f.fail[1] = refusal }, "1"},
		"a page of the backfill": {func(f *fakePages) { f.fail[7] = refusal }, "1 2 3 4 5 6 7"},
	} {
		p := pagedLog(3_000)
		var logs bytes.Buffer
		p.opts.Logger = slog.New(logtest.Handler(&logs))
		p.restart()
		tc.refuse(p.feed)
		if got := p.collect(t); got != tc.asked || !p.state().BlockedAt.Equal(p.clock.now()) {
			t.Fatalf("%s: read %s, state %+v", name, got, p.state())
		}
		if !strings.Contains(logs.String(), "level=ERROR") || !strings.Contains(logs.String(), "403") {
			t.Errorf("%s: logs = %s", name, logs.String())
		}
		p.feed.robots, p.feed.fail = nil, nil
		p.clock.add(30 * 24 * time.Hour)
		p.restart()
		if got := p.collect(t); got != "" {
			t.Errorf("%s: a month later read %s", name, got)
		}
		_ = p.store.UpdateState(context.Background(), avalanchelog.CAIC, func(state avalanchelog.State) (avalanchelog.State, bool) {
			state.BlockedAt = time.Time{}
			return state, true
		})
		if got := p.collect(t); !strings.HasPrefix(got, "1") {
			t.Errorf("%s: once cleared read %q", name, got)
		}
	}
}

// CAIC's terms prohibit robots, so a fault there must not make Medi ask more often.
func TestPages_GivenACollectionThatFailedOrDied_ThenTheNextStartsAfterHalfAnHour(t *testing.T) {
	for name, breakIt := range map[string]func(*pagedSetup){
		"robots.txt fails":     func(p *pagedSetup) { p.feed.robots = errors.New("CAIC answered HTTP 503") },
		"the first page fails": func(p *pagedSetup) { p.feed.fail[1] = errors.New("CAIC answered HTTP 500") },
		"nothing is usable":    func(p *pagedSetup) { p.feed.dropped["r00000"] = true },
		"the process dies": func(p *pagedSetup) {
			p.opts.Sleep = func(context.Context, time.Duration) error { panic("gone") }
			p.restart()
		},
	} {
		p := pagedLog(1)
		sleep := p.opts.Sleep
		breakIt(p)
		p.collect(t)
		p.feed.robots, p.feed.fail, p.feed.dropped, p.opts.Sleep = nil, nil, nil, sleep
		p.restart()
		for range 29 {
			p.clock.add(time.Minute)
			p.read(t, 7, reader)
		}
		if got := p.feed.requests(); got != "" || !p.state().CollectedAt.IsZero() {
			t.Errorf("%s: read %s within 29 minutes", name, got)
		}
		p.clock.add(time.Minute)
		p.read(t, 7, reader)
		if got := p.feed.requests(); got != "1 2" {
			t.Errorf("%s: after 30 minutes read %q", name, got)
		}
	}
}

func TestPages_GivenItIsOff_ThenNothingIsAskedAndTheStoredReportsAreStillServed(t *testing.T) {
	p := pagedLog(1)
	p.collect(t)
	p.opts.PagedOff = true
	p.restart()
	p.clock.add(time.Hour)
	found := p.read(t, 30, reader)
	if got := p.feed.requests(); got != "" {
		t.Errorf("read %s", got)
	}
	if len(found.Credits) != 1 || found.Credits[0].Status != avalanchelog.StatusStale {
		t.Errorf("credits = %+v", found.Credits)
	}
}

func TestNear_GivenNoAccess_ThenTheAnswerIsAsIfThereWereNoSuchSource(t *testing.T) {
	p := pagedLog(0)
	p.feed.post(3, "2026-12-25")
	public := &fakeSource{reports: []avalanchelog.Report{report("a", "2026-12-24")}}
	p.service = avalanchelog.NewService(p.store, []avalanchelog.Source{public}, p.opts)
	// Whoever asks starts the collection.
	got := p.read(t, 7, avalanchelog.Access{})
	if p.feed.requests() == "" || p.missing(t) != 0 {
		t.Fatal("nothing was collected")
	}
	alone, _, _, _ := setup(public, true)
	if want := near(t, alone, 7); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if found := p.read(t, 7, reader); len(found.Reports) != 4 || len(found.Credits) != 2 || found.Credits[1].ID != avalanchelog.CAIC {
		t.Errorf("with access: %+v", found)
	}
}

func TestNear_GivenAPointTheSourceDoesNotCover_ThenNoRequestCreditOrReport(t *testing.T) {
	p := pagedLog(0)
	p.feed.post(1, "2026-12-25")
	p.collect(t)
	p.feed.outside = true
	p.clock.add(time.Hour)
	if found := p.read(t, 7, reader); len(found.Reports)+len(found.Credits) != 0 || p.feed.requests() != "" {
		t.Errorf("found %+v", found)
	}
}

func TestPages_GivenAReportNoLongerApproved_ThenItIsHiddenUntilItIsAgain(t *testing.T) {
	p := pagedLog(0)
	p.feed.post(2, "2026-12-25")
	p.collect(t)
	p.feed.dropped["r00000"] = true
	p.collect(t)
	if found := p.read(t, 7, reader); len(found.Reports) != 1 {
		t.Errorf("%d reports, want the approved one", len(found.Reports))
	}
	delete(p.feed.dropped, "r00000")
	p.feed.reports[0].Text = "Edited"
	p.collect(t)
	if found := p.read(t, 7, reader); len(found.Reports) != 2 || found.Reports[1].Text != "Edited" {
		t.Errorf("found %+v", found.Reports)
	}
}

func TestPages_GivenAFirstPageWithNothingUsable_ThenItCountsAsAFailure(t *testing.T) {
	for name, change := range map[string]func(*fakePages){
		"empty":        func(f *fakePages) { f.reports = nil },
		"all left out": func(f *fakePages) { f.dropped = map[string]bool{"r00000": true} },
	} {
		p := pagedLog(1)
		change(p.feed)
		p.collect(t)
		if state := p.state(); !state.CollectedAt.IsZero() || state.FailedAt.IsZero() {
			t.Errorf("%s: state = %+v", name, state)
		}
	}
}

func TestNear_GivenPagesNotReadYet_ThenOnlyTheLongerAnswerIsStale(t *testing.T) {
	p := pagedLog(2_000)
	for i := range p.feed.reports {
		p.feed.reports[i].ObservedOn = avalanchelogtest.At.AddDate(0, 0, -i/100).Format(time.DateOnly)
	}
	p.collect(t) // 10 pages, a day each
	week, month := p.read(t, 7, reader), p.read(t, 30, reader)
	if week.Credits[0].Status != avalanchelog.StatusOK || month.Credits[0].Status != avalanchelog.StatusStale {
		t.Errorf("7 days %+v, 30 days %+v", week.Credits, month.Credits)
	}
}

func TestNear_GivenTwoSlowSources_ThenOneWait(t *testing.T) {
	p := pagedLog(1)
	gate := make(chan struct{})
	defer close(gate)
	p.feed.gate, p.opts.Wait = gate, 500*time.Millisecond
	p.service = avalanchelog.NewService(p.store, []avalanchelog.Source{&fakeSource{gate: gate}}, p.opts)
	started := time.Now()
	p.read(t, 7, reader)
	if took := time.Since(started); took < 500*time.Millisecond || took > 950*time.Millisecond {
		t.Errorf("waited %v, want one wait of 500 ms", took)
	}
}

// brokenFor fails for one source's state.
type brokenFor struct {
	*memorylog.Store
	source string
}

func (b brokenFor) State(ctx context.Context, source string) (avalanchelog.State, error) {
	if source == b.source {
		return avalanchelog.State{}, errors.New("firestore answered 503")
	}
	return b.Store.State(ctx, source)
}

func TestNear_GivenCAICsStateCannotBeRead_ThenOnlyAReaderNotices(t *testing.T) {
	p := pagedLog(1)
	service := avalanchelog.NewService(brokenFor{p.store, avalanchelog.CAIC}, []avalanchelog.Source{&fakeSource{}}, p.opts)
	if found, err := service.Near(context.Background(), lat, lon, 7, avalanchelog.Access{}); err != nil || len(found.Credits) != 1 {
		t.Errorf("without access: %+v, %v", found, err)
	}
	if _, err := service.Near(context.Background(), lat, lon, 7, reader); err == nil {
		t.Error("with access: want an error")
	}
}

func TestReport_AFalseIncidentKeepsTheHashOfReportsStoredBefore(t *testing.T) {
	r := report("a", "2026-12-24")
	// Taken from the code before the field existed.
	const before = "c4e90ed5de49a73041f0767d1adedee475fbcae468c8f9e63c17a84325ef32c4"
	if got := r.Hash(); got != before {
		t.Errorf("hash = %s: every stored report would be written again", got)
	}
	r.Incident = true
	if r.Hash() == before {
		t.Error("an incident doesn't change the hash")
	}
}
