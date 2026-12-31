package avalanchelog_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avalanchelogtest"
	"medi/internal/avalanchelog/memorylog"
)

const (
	redLat = 37.8986
	redLon = -107.7123
)

var reader = avalanchelog.Access{CAIC: true}

// fakePages is a publisher with its reports newest first, two a page.
type fakePages struct {
	reports []avalanchelog.Report
	// dropped are the IDs of reports it lists but that can't be stored.
	dropped map[string]bool
	// asked is each request: "robots", or the page's number.
	asked    []string
	robots   error
	pageErrs map[int]error
	odd      int
	// empty are the pages it wrongly answers with nothing.
	empty map[int]bool
}

const perPage = 2

func (f *fakePages) Info() avalanchelog.Info {
	return avalanchelog.Info{ID: avalanchelog.Colorado, Name: "CAIC", URL: "https://example.invalid"}
}

func (f *fakePages) Allowed(context.Context) error {
	f.asked = append(f.asked, "robots")
	return f.robots
}

func (f *fakePages) Page(_ context.Context, number int) (avalanchelog.Page, error) {
	f.asked = append(f.asked, fmt.Sprint(number))
	if err := f.pageErrs[number]; err != nil {
		return avalanchelog.Page{}, err
	}
	page := avalanchelog.Page{Unreadable: f.odd}
	if f.empty[number] {
		return page, nil
	}
	from := min((number-1)*perPage, len(f.reports))
	for _, r := range f.reports[from:min(from+perPage, len(f.reports))] {
		page.IDs, page.Oldest = append(page.IDs, r.SourceID), r.ObservedOn
		page.Newest = max(page.Newest, r.ObservedOn)
		if !f.dropped[r.SourceID] {
			page.Reports = append(page.Reports, r)
		}
	}
	return page, nil
}

// takeAsked returns the requests since the last call.
func (f *fakePages) takeAsked() string {
	out := strings.Join(f.asked, " ")
	f.asked = nil
	return out
}

// daily is n reports, one a day, newest first, ending on a day; their IDs are the days.
func daily(n int, newest string) []avalanchelog.Report {
	last, _ := time.Parse(time.DateOnly, newest)
	var out []avalanchelog.Report
	for i := range n {
		on := last.AddDate(0, 0, -i).Format(time.DateOnly)
		r := avalanchelogtest.Report(avalanchelog.Colorado, on, on)
		r.Latitude, r.Longitude = redLat, redLon
		r.Avalanches = []avalanchelog.Avalanche{{Trigger: avalanchelog.TriggerPerson}}
		out = append(out, r)
	}
	return out
}

type pagesSetup struct {
	*avalanchelog.Service
	source *fakePages
	store  *memorylog.Store
	clock  *clock
	opts   avalanchelog.Options
	pauses *[]time.Duration
}

func setupPages(reports []avalanchelog.Report) pagesSetup {
	c := &clock{t: avalanchelogtest.At}
	source, store, pauses := &fakePages{reports: reports}, memorylog.New(), &[]time.Duration{}
	opts := avalanchelog.Options{Now: c.now, Logger: slog.New(slog.DiscardHandler), CAIC: source, CollectCAIC: true,
		Pause: func(_ context.Context, d time.Duration) error {
			// Each request but the first, for robots.txt, follows a pause.
			source.asked = append(source.asked, "-")
			*pauses = append(*pauses, d)
			return nil
		}}
	return pagesSetup{avalanchelog.NewService(store, nil, opts), source, store, c, opts, pauses}
}

func (p pagesSetup) near(t *testing.T, access avalanchelog.Access) avalanchelog.Found {
	t.Helper()
	found, err := p.Near(context.Background(), redLat, redLon, 30, access)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// collect lets 31 minutes pass and has an account that may not see the reports ask.
func (p pagesSetup) collect(t *testing.T) string {
	t.Helper()
	p.clock.add(31 * time.Minute)
	p.near(t, avalanchelog.Access{})
	return p.source.takeAsked()
}

// readAll collects a history of at most 5 pages, and again a day later, when the empty page after it counts as
// its end.
func (p pagesSetup) readAll(t *testing.T) {
	t.Helper()
	p.near(t, avalanchelog.Access{})
	p.clock.add(24 * time.Hour)
	p.near(t, avalanchelog.Access{})
	if state := p.state(t); state.BackfilledTo != avalanchelog.PagesUntil {
		t.Fatalf("the backfill is not done: %+v", state)
	}
	p.source.takeAsked()
}

func (p pagesSetup) state(t *testing.T) avalanchelog.State {
	t.Helper()
	state, err := p.store.State(context.Background(), avalanchelog.Colorado)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func (p pagesSetup) stored(t *testing.T) int {
	t.Helper()
	marks, err := p.store.Marks(context.Background(), avalanchelog.Colorado, "2000-01-01", "2030-01-01")
	if err != nil {
		t.Fatal(err)
	}
	return len(marks)
}

func TestNear_GivenCAICsReports_ThenOnlyAReaderGetsThemTheirCountAndCredit(t *testing.T) {
	p := setupPages(daily(3, "2026-12-25"))
	if found := p.near(t, avalanchelog.Access{}); len(found.Reports) != 0 || len(found.Credits) != 0 || avalanchelog.Summarise(found.Reports).Avalanches != 0 {
		t.Errorf("any other account got %+v", found)
	}
	if p.stored(t) != 3 {
		t.Error("nothing was collected for an account that may not see it: collecting must not depend on who asks")
	}
	// The page after the last is empty, and still is a day later: only then is the whole history read.
	p.clock.add(24 * time.Hour)
	found := p.near(t, reader)
	if len(found.Reports) != 3 || len(found.Credits) != 1 || found.Credits[0].ID != "caic" || found.Credits[0].Status != avalanchelog.StatusOK {
		t.Errorf("a reader got %+v", found)
	}
}

func TestNear_GivenAPointFarFromColorado_ThenCAICIsNeitherAskedNorCredited(t *testing.T) {
	p := setupPages(daily(3, "2026-12-25"))
	found, err := p.Near(context.Background(), lat, lon, 30, reader)
	if err != nil || len(found.Credits) != 0 || p.source.takeAsked() != "" {
		t.Errorf("%+v, %v", found, err)
	}
}

func TestNear_GivenCollectingIsOff_ThenNoRequestAndTheStoredReportsStay(t *testing.T) {
	p := setupPages(daily(3, "2026-12-25"))
	p.near(t, reader)
	p.source.takeAsked()
	p.opts.CollectCAIC = false
	off := avalanchelog.NewService(p.store, nil, p.opts)
	p.clock.add(time.Hour)
	found, err := off.Near(context.Background(), redLat, redLon, 30, reader)
	if err != nil || len(found.Reports) != 3 || found.Credits[0].Status != avalanchelog.StatusStale {
		t.Errorf("%+v, %v", found, err)
	}
	if asked := p.source.takeAsked(); asked != "" {
		t.Errorf("asked CAIC for %q with collecting off", asked)
	}
}

func TestCollectPages_ReadsTheNewestPageThenFiveOlderAndGoesOnFromThere(t *testing.T) {
	p := setupPages(daily(30, "2026-12-26"))
	p.near(t, avalanchelog.Access{})
	if got := p.source.takeAsked(); got != "robots - 1 - 2 - 3 - 4 - 5 - 6" {
		t.Fatalf("the first collection asked %q", got)
	}
	if state := p.state(t); state.BackfillPage != 6 || state.BackfilledTo != "2026-12-16" || p.stored(t) != 12 {
		t.Errorf("state = %+v, %d stored", state, p.stored(t))
	}
	// Each day has one report, so the oldest day of page 6 may go on on page 7: it doesn't count as read.
	if found := p.near(t, reader); found.Credits[0].Status != avalanchelog.StatusStale {
		t.Errorf("status = %s with days still to read", found.Credits[0].Status)
	}
	// The page it stopped at comes again, because reports move between pages.
	if got := p.collect(t); got != "robots - 1 - 6 - 7 - 8 - 9 - 10" {
		t.Errorf("the second asked %q", got)
	}
	if got := p.collect(t); got != "robots - 1 - 10 - 11 - 12 - 13 - 14" {
		t.Errorf("the third asked %q", got)
	}
	if got := p.collect(t); got != "robots - 1 - 14 - 15 - 16" || p.stored(t) != 30 {
		t.Errorf("the fourth asked %q; %d stored", got, p.stored(t))
	}
	// An empty page is the end only when it is still empty a day later.
	if got := p.collect(t); got != "robots - 1 - 15 - 16" || p.state(t).BackfilledTo == avalanchelog.PagesUntil {
		t.Errorf("after one empty page: %q, state %+v", got, p.state(t))
	}
	p.clock.add(24 * time.Hour)
	if got := p.collect(t); got != "robots - 1 - 15 - 16" || p.state(t).BackfilledTo != avalanchelog.PagesUntil {
		t.Errorf("a day later: %q, state %+v", got, p.state(t))
	}
	if got := p.collect(t); got != "robots - 1" {
		t.Errorf("with the backfill done: %q", got)
	}
	for _, d := range *p.pauses {
		if d < 2*time.Second {
			t.Fatalf("a pause of %s, want at least 2 seconds", d)
		}
	}
}

func TestCollectPages_GivenAPageWronglyEmpty_ThenTheBackfillGoesOnFromThere(t *testing.T) {
	p := setupPages(daily(30, "2026-12-26"))
	p.source.empty = map[int]bool{4: true}
	p.near(t, avalanchelog.Access{})
	if got, state := p.source.takeAsked(), p.state(t); got != "robots - 1 - 2 - 3 - 4" || state.BackfillPage != 3 ||
		state.BackfilledTo != "2026-12-22" || state.EmptySince.IsZero() {
		t.Fatalf("asked %q, state %+v", got, state)
	}
	if status := p.near(t, reader).Credits[0].Status; status != avalanchelog.StatusStale {
		t.Errorf("status = %s with days still to read", status)
	}
	p.source.empty = nil
	p.clock.add(24 * time.Hour)
	if got := p.collect(t); got != "robots - 1 - 3 - 4 - 5 - 6 - 7" || !p.state(t).EmptySince.IsZero() {
		t.Errorf("then %q, state %+v", got, p.state(t))
	}
	// Another one later has a day of its own.
	p.source.empty = map[int]bool{8: true}
	p.collect(t)
	p.source.empty = nil
	for range 3 {
		p.collect(t)
	}
	if p.stored(t) != 30 {
		t.Errorf("%d stored, want all 30", p.stored(t))
	}
}

func TestCollectPages_GivenAPageOfAGapWronglyEmpty_ThenTheGapStaysOpen(t *testing.T) {
	p := setupPages(daily(4, "2026-12-10"))
	p.near(t, avalanchelog.Access{})
	// The backfill found its own empty page more than a day ago. That says nothing about the gap's.
	p.clock.add(24 * time.Hour)
	p.source.takeAsked()
	p.source.reports, p.source.empty = daily(20, "2026-12-26"), map[int]bool{3: true}
	if got, state := p.collect(t), p.state(t); got != "robots - 1 - 2 - 3" || state.GapSince.IsZero() || state.GapPage != 2 {
		t.Fatalf("asked %q, state %+v", got, state)
	}
	p.source.empty = nil
	for range 3 {
		p.collect(t)
	}
	if state := p.state(t); p.stored(t) != 20 || !state.GapSince.IsZero() {
		t.Errorf("%d stored, state %+v", p.stored(t), state)
	}

	// A gap whose pages hold nothing stored before closes at the end of the feed.
	p = setupPages(daily(2, "2026-10-10"))
	p.near(t, avalanchelog.Access{})
	p.source.reports = daily(6, "2026-12-26")
	p.collect(t)
	if p.state(t).GapSince.IsZero() {
		t.Error("the gap closed at the first empty page")
	}
	p.clock.add(24 * time.Hour)
	p.collect(t)
	if state := p.state(t); !state.GapSince.IsZero() || p.stored(t) != 8 {
		t.Errorf("a day later: %d stored, state %+v", p.stored(t), state)
	}
}

func TestCollectPages_GivenEachCollectionIsCutShortAfterItsThirdPage_ThenTheBackfillStillAdvances(t *testing.T) {
	p := setupPages(daily(30, "2026-12-26"))
	pauses := 0
	p.opts.Pause = func(context.Context, time.Duration) error {
		if pauses++; pauses > 3 {
			return context.DeadlineExceeded
		}
		return nil
	}
	p.Service = avalanchelog.NewService(p.store, nil, p.opts)
	for _, want := range []int{3, 4, 5, 6} {
		pauses = 0
		p.collect(t)
		if got := p.state(t).BackfillPage; got != want {
			t.Fatalf("the backfill is at page %d, want %d", got, want)
		}
	}
}

func TestCollectPages_StopsAtWaterYear2011(t *testing.T) {
	p := setupPages(daily(10, "2010-10-03"))
	p.near(t, avalanchelog.Access{})
	// Page 2 holds October 1 and September 30.
	if got := p.source.takeAsked(); got != "robots - 1 - 2" || p.state(t).BackfilledTo != avalanchelog.PagesUntil {
		t.Errorf("asked %q, state %+v", got, p.state(t))
	}
}

func TestCollectPages_GivenNothingStoredOnTheNewestPage_ThenItReadsOnUntilAStoredReport(t *testing.T) {
	p := setupPages(daily(4, "2026-12-26"))
	p.readAll(t)
	p.clock.add(6 * 24 * time.Hour)
	p.source.reports = daily(10, "2027-01-01")
	if got := p.collect(t); got != "robots - 1 - 2 - 3 - 4" || p.stored(t) != 10 {
		t.Errorf("asked %q, %d stored", got, p.stored(t))
	}
	if state := p.state(t); !state.GapSince.IsZero() || state.GapPage != 0 {
		t.Errorf("the gap is still open: %+v", state)
	}
	if got := p.collect(t); got != "robots - 1" {
		t.Errorf("then %q", got)
	}
}

func TestCollectPages_GivenMoreThanFiveNewPages_ThenTheNextCollectionClosesTheGap(t *testing.T) {
	p := setupPages(daily(4, "2026-11-20"))
	p.readAll(t)
	p.source.reports = daily(40, "2026-12-26") // 32 of them new
	if got := p.collect(t); got != "robots - 1 - 2 - 3 - 4 - 5" {
		t.Fatalf("asked %q, want at most 5 recent pages", got)
	}
	if status := p.near(t, reader).Credits[0].Status; status != avalanchelog.StatusStale {
		t.Errorf("status = %s with a gap", status)
	}
	for range 5 {
		if asked := strings.Count(p.collect(t), "-"); asked > 5 {
			t.Fatalf("%d pages in one collection", asked)
		}
	}
	if state := p.state(t); !state.GapSince.IsZero() || p.stored(t) != 40 {
		t.Errorf("%d stored, state %+v", p.stored(t), state)
	}
}

func TestCollectPages_GivenARefusal_ThenNothingAsksAgainUntilSomeoneClearsIt(t *testing.T) {
	refused := fmt.Errorf("%w: HTTP 429", avalanchelog.ErrBlocked)
	for name, tc := range map[string]struct {
		set  func(*fakePages)
		want string
	}{
		"robots.txt":     {func(f *fakePages) { f.robots = refused }, "robots"},
		"the first page": {func(f *fakePages) { f.pageErrs = map[int]error{1: refused} }, "robots - 1"},
		"an older page":  {func(f *fakePages) { f.pageErrs = map[int]error{3: refused} }, "robots - 1 - 2 - 3"},
	} {
		p := setupPages(daily(30, "2026-12-26"))
		tc.set(p.source)
		p.near(t, avalanchelog.Access{})
		if got := p.source.takeAsked(); got != tc.want || p.state(t).BlockedAt.IsZero() {
			t.Errorf("%s: asked %q, state %+v", name, got, p.state(t))
		}
		p.source.robots, p.source.pageErrs = nil, nil
		p.clock.add(60 * 24 * time.Hour)
		restarted := avalanchelog.NewService(p.store, nil, p.opts) // another process
		if _, err := restarted.Near(context.Background(), redLat, redLon, 30, reader); err != nil || p.source.takeAsked() != "" {
			t.Errorf("%s: CAIC was asked again while blocked (%v)", name, err)
		}
		_ = p.store.UpdateState(context.Background(), avalanchelog.Colorado, func(state avalanchelog.State) (avalanchelog.State, bool) {
			state.BlockedAt = time.Time{}
			return state, true
		})
		if got := p.collect(t); !strings.HasPrefix(got, "robots - 1") {
			t.Errorf("%s: after it was cleared: %q", name, got)
		}
	}
}

func TestCollectPages_GivenAFailure_ThenItWaits30MinutesAndLosesNothing(t *testing.T) {
	p := setupPages(daily(20, "2026-12-26"))
	p.source.pageErrs = map[int]error{1: errors.New("timeout")}
	if status := p.near(t, reader).Credits[0].Status; status != avalanchelog.StatusFailed {
		t.Errorf("status = %s", status)
	}
	p.source.takeAsked()
	p.clock.add(29 * time.Minute)
	p.near(t, reader)
	if got := p.source.takeAsked(); got != "" {
		t.Errorf("asked %q within 30 minutes of a failure", got)
	}
	// A failing older page keeps the place; the newest page still counts as collected.
	p.source.pageErrs = map[int]error{4: errors.New("timeout")}
	if got := p.collect(t); got != "robots - 1 - 2 - 3 - 4" || p.state(t).BackfillPage != 3 || p.state(t).CollectedAt.IsZero() {
		t.Errorf("asked %q, state %+v", got, p.state(t))
	}
	p.source.pageErrs = nil
	if got := p.collect(t); got != "robots - 1 - 3 - 4 - 5 - 6 - 7" {
		t.Errorf("then %q", got)
	}
}

func TestCollectPages_GivenAReportGoneOrNoLongerApproved_ThenItIsHidden(t *testing.T) {
	p := setupPages(daily(4, "2026-12-26"))
	p.near(t, reader)
	shownDays := func() string {
		var ids []string
		for _, r := range p.near(t, reader).Reports {
			ids = append(ids, r.SourceID[8:])
		}
		return strings.Join(ids, " ")
	}
	if got := shownDays(); got != "26 25 24 23" {
		t.Fatalf("at first %q", got)
	}
	p.source.dropped = map[string]bool{"2026-12-26": true}
	p.collect(t)
	if got := shownDays(); got != "25 24 23" {
		t.Errorf("with one no longer approved: %q", got)
	}
	p.source.dropped = nil
	p.source.reports = slices.Delete(p.source.reports, 1, 2) // the 25th is gone; the 26th is back
	p.collect(t)
	if got := shownDays(); got != "26 24 23" {
		t.Errorf("with one gone: %q", got)
	}
	// An unreadable item could be the missing report.
	p.source.odd, p.source.reports = 1, p.source.reports[1:]
	p.collect(t)
	if got := shownDays(); got != "26 24 23" {
		t.Errorf("with a page partly unreadable: %q", got)
	}
}

func TestCollectPages_GivenTheNewestReportOfAnOlderPageIsNoLongerApproved_ThenItIsHidden(t *testing.T) {
	p := setupPages(daily(30, "2026-12-26"))
	p.near(t, reader)
	// The next collection starts with page 6 again: the 16th and the 15th.
	p.source.dropped = map[string]bool{"2026-12-16": true}
	p.collect(t)
	for _, r := range p.near(t, reader).Reports {
		if r.SourceID == "2026-12-16" {
			t.Error("a report that is no longer approved is still shown")
		}
	}
}

// saveFails is a store that can't save while fail is true.
type saveFails struct {
	*memorylog.Store
	fail bool
}

func (s *saveFails) Save(ctx context.Context, reports []avalanchelog.Report) error {
	if s.fail {
		return errors.New("firestore answered 503")
	}
	return s.Store.Save(ctx, reports)
}

func TestCollectPages_GivenTheNewestPageCanNotBeSaved_ThenTheNextCollectionLosesNothing(t *testing.T) {
	p := setupPages(daily(6, "2026-12-26"))
	store := &saveFails{p.store, true}
	p.Service = avalanchelog.NewService(store, nil, p.opts)
	p.near(t, reader)
	if state := p.state(t); !state.CollectedAt.IsZero() || state.FailedAt.IsZero() {
		t.Fatalf("state = %+v, want a failure", state)
	}
	p.source.takeAsked()
	store.fail = false
	if got := p.collect(t); got != "robots - 1 - 2 - 3 - 4" || p.stored(t) != 6 || !p.state(t).GapSince.IsZero() {
		t.Errorf("the first save failed: then asked %q, %d stored, state %+v", got, p.stored(t), p.state(t))
	}

	// The same when the page that could not be saved showed a gap.
	p.clock.add(20 * 24 * time.Hour)
	p.source.reports = daily(20, "2027-01-10")
	store.fail = true
	p.collect(t)
	store.fail = false
	for range 3 {
		p.collect(t)
	}
	if state := p.state(t); p.stored(t) != 21 || !state.GapSince.IsZero() {
		t.Errorf("a gap: %d stored, state %+v", p.stored(t), state)
	}
}
