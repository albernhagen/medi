package avalanchelog_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avalanchelogtest"
)

const secondFeed = "caicReports"

// twoFeeds has a first feed of n avalanches and a second one of m field reports.
func twoFeeds(n, m int) (*pagedSetup, *fakePages) {
	p := pagedLog(n)
	second := &fakePages{fail: map[int]error{}, dropped: map[string]bool{}}
	second.post(m, "2026-12-25")
	for i := range second.reports {
		second.reports[i].SourceID = "report_" + second.reports[i].SourceID
	}
	p.feed.others = []avalanchelog.Feed{{ID: secondFeed, RecentPages: 3, OlderPages: 3, Page: second.Page}}
	return p, second
}

func (p *pagedSetup) stateOf(feed string) avalanchelog.State {
	state, _ := p.store.State(context.Background(), feed)
	return state
}

func TestFeeds_EachKeepsToItsOwnPagesAndPlaceAtOnePace(t *testing.T) {
	p, second := twoFeeds(3_000, 3_000)
	if first, other := p.collect(t), second.requests(); first != "1 2 3 4 5 6 7 8 9 10" || other != "1 2 3 4 5 6" {
		t.Errorf("read %s and %s", first, other)
	}
	if len(p.pauses) != 16 || p.pauses[15] != 2*time.Second {
		t.Errorf("pauses = %v, want 2 seconds before each of the 16 pages", p.pauses)
	}
	p.restart()
	if first, other := p.collect(t), second.requests(); first != "1 10 11 12 13 14" || other != "1 6 7 8" {
		t.Errorf("then read %s and %s", first, other)
	}
	if p.state().BackfillPage != 14 || p.stateOf(secondFeed).BackfillPage != 8 {
		t.Errorf("states %+v and %+v", p.state(), p.stateOf(secondFeed))
	}
	// More new reports than three pages reach: pages 4 and 5 are a gap, and then the backfill goes on.
	second.post(450, "2026-12-26")
	p.collect(t)
	if got := second.requests(); got != "1 2 3 4 5 8" || p.stateOf(secondFeed).GapPage != 0 {
		t.Errorf("after 450 new reports read %s, state %+v", got, p.stateOf(secondFeed))
	}
}

func TestFeeds_GivenARefusalOfEither_ThenNeitherIsAskedAgain(t *testing.T) {
	refusal := fmt.Errorf("%w: HTTP 429", avalanchelog.ErrBlocked)
	for name, refuse := range map[string]func(first, second *fakePages){
		"robots.txt":              func(first, _ *fakePages) { first.robots = refusal },
		"the first feed":          func(first, _ *fakePages) { first.fail[1] = refusal },
		"the second feed":         func(_, second *fakePages) { second.fail[1] = refusal },
		"the second feed's older": func(_, second *fakePages) { second.fail[5] = refusal },
	} {
		p, second := twoFeeds(3_000, 3_000)
		refuse(p.feed, second)
		p.collect(t)
		if second.requests(); !p.state().BlockedAt.Equal(p.clock.now()) {
			t.Errorf("%s: state %+v", name, p.state())
		}
		p.feed.robots, p.feed.fail, second.fail = nil, nil, nil
		p.clock.add(30 * 24 * time.Hour)
		if first, other := p.collect(t), second.requests(); first+other != "" {
			t.Errorf("%s: a month later read %q and %q", name, first, other)
		}
	}
}

func TestFeeds_GivenOneFails_ThenTheOtherIsReadAndTheCreditIsStale(t *testing.T) {
	for name, tc := range map[string]struct {
		first, second error
		status        string
	}{
		"neither":    {nil, nil, avalanchelog.StatusOK},
		"the first":  {errors.New("down"), nil, avalanchelog.StatusStale},
		"the second": {nil, errors.New("down"), avalanchelog.StatusStale},
		"both":       {errors.New("down"), errors.New("down"), avalanchelog.StatusFailed},
	} {
		p, second := twoFeeds(0, 0)
		for i, feed := range []*fakePages{p.feed, second} {
			for page := range 3 { // back to before the days asked for
				feed.post(1, "2026-12-01")
				feed.reports[0].SourceID = fmt.Sprint("f", i, "-", page)
			}
		}
		p.feed.fail[1], second.fail[1] = tc.first, tc.second
		found := p.read(t, 7, reader)
		if len(found.Credits) != 1 || found.Credits[0].Status != tc.status || found.Credits[0].CollectedAt.IsZero() != (tc.status == avalanchelog.StatusFailed) {
			t.Errorf("%s: credits = %+v", name, found.Credits)
		}
		if second.requests() == "" || p.state().CollectedAt.IsZero() != (tc.first != nil) || p.stateOf(secondFeed).CollectedAt.IsZero() != (tc.second != nil) {
			t.Errorf("%s: states %+v and %+v", name, p.state(), p.stateOf(secondFeed))
		}
	}
}

// At the start of a season the feed still holds only reports of the one before.
func TestFeeds_GivenOnlyReportsFromBeforeTheHistory_ThenItCountsAsRead(t *testing.T) {
	p, _ := twoFeeds(1, 0)
	p.feed.others[0].Page = func(context.Context, int) (avalanchelog.Page, error) {
		return avalanchelog.Page{BeforeHistory: true, Batch: avalanchelog.Batch{Unreadable: 1}}, nil
	}
	p.collect(t)
	if state := p.stateOf(secondFeed); state.CollectedAt.IsZero() || state.BackfillDoneAt.IsZero() {
		t.Errorf("state = %+v", state)
	}
}

// The avalanches stored before MEDI-763 don't name their field report, so all are read once more.
func TestFeeds_GivenAHistoryReadByAnOlderVersion_ThenItIsReadAgainOnce(t *testing.T) {
	p := pagedLog(3_000)
	_ = p.store.UpdateState(context.Background(), avalanchelog.CAIC, func(avalanchelog.State) (avalanchelog.State, bool) {
		return avalanchelog.State{CollectedAt: avalanchelogtest.At.Add(-time.Hour), BackfilledTo: "2020-01-01", BackfillPage: 40,
			BackfillDoneAt: avalanchelogtest.At, GapPage: 7, GapSince: avalanchelogtest.At, GapTo: "2026-12-20"}, true
	})
	_ = p.store.Save(context.Background(), p.feed.reports[:1])
	if got := p.collect(t); got != "1 2 3 4 5 6" {
		t.Errorf("read %s", got)
	}
	if got := p.collect(t); got != "1 6 7 8 9 10" {
		t.Errorf("then read %s", got)
	}
}

// The lists are made from the stored reports, so reading the history again must not start them over.
func TestFeeds_GivenAHistoryReadByAnOlderVersion_ThenTheSeasonsListsAreKept(t *testing.T) {
	p := pagedLog(1)
	store := &indexStore{Store: p.store}
	_ = store.UpdateState(t.Context(), avalanchelog.CAIC, func(avalanchelog.State) (avalanchelog.State, bool) {
		return avalanchelog.State{BackfillPage: 40, IndexedTo: avalanchelog.FirstSeason, IndexVersion: "1"}, true
	})
	p.service = avalanchelog.NewService(store, nil, p.opts)
	for range 2 {
		p.collect(t)
	}
	if state := p.state(); len(store.made) != 0 || state.IndexedTo != avalanchelog.FirstSeason || state.IndexVersion != "1" || state.BackfillVersion == "" {
		t.Errorf("made %v, state %+v", store.made, state)
	}
}

// The map lists avalanches only, so its status and time are those of the avalanches.
func TestMap_GivenTheFieldReportsFail_ThenItsCreditIsStillOK(t *testing.T) {
	p, second := twoFeeds(0, 0)
	for i, feed := range []*fakePages{p.feed, second} {
		for page := range 3 { // back to before the days asked for
			feed.post(1, "2026-12-01")
			feed.reports[0].SourceID = fmt.Sprint("f", i, "-", page)
		}
	}
	p.collect(t)
	bothRead := p.clock.now()
	p.clock.add(31 * time.Minute)
	second.fail[1] = errors.New("down")
	box := avalanchelog.Box{MinLatitude: lat - 1, MaxLatitude: lat + 1, MinLongitude: lon - 1, MaxLongitude: lon + 1}
	answer, err := p.service.Map(t.Context(), avalanchelog.MapQuery{Box: box, From: "2026-12-20", To: "2026-12-26"}, reader)
	if err != nil || len(answer.Credits) != 1 || answer.Credits[0].Status != avalanchelog.StatusOK || !answer.Credits[0].CollectedAt.Equal(p.clock.now()) {
		t.Errorf("credits = %+v, %v", answer.Credits, err)
	}
	if found := p.read(t, 7, reader); found.Credits[0].Status != avalanchelog.StatusStale || !found.Credits[0].CollectedAt.Equal(bothRead) {
		t.Errorf("near a point, credits = %+v", found.Credits)
	}
}

func TestNear_GivenAnAvalancheAndItsFieldReport_ThenOneEvent(t *testing.T) {
	avalanche := func(id, fieldReport, text string) avalanchelog.Report {
		r := avalanchelogtest.Report(avalanchelog.CAIC, id, "2026-12-24")
		r.FieldReport, r.Text, r.SawAvalanche = fieldReport, text, true
		r.Avalanches = []avalanchelog.Avalanche{{Trigger: avalanchelog.TriggerPerson}}
		return r
	}
	whole := avalanchelogtest.Report(avalanchelog.CAIC, "report_1", "2026-12-25")
	whole.Text = "The day."
	hidden := avalanchelogtest.Report(avalanchelog.CAIC, "report_2", "2026-12-25")
	hidden.RemovedAt = avalanchelogtest.At
	caught := avalanche("b", "report_1", "The day.")
	caught.Incident = true
	p := pagedLog(1)
	p.opts.PagedOff = true
	p.restart()
	_ = p.store.Save(context.Background(), []avalanchelog.Report{whole, hidden, avalanche("a", "report_1", "First slab."), caught,
		avalanche("c", "report_2", "Its report is hidden."), avalanche("d", "report_3", "Its report is not stored."), avalanche("e", "", "Alone.")})

	for range 2 { // what is stored doesn't change
		found := p.read(t, 7, reader)
		var ids []string
		for _, r := range found.Reports {
			ids = append(ids, fmt.Sprint(r.SourceID, ":", len(r.Avalanches)))
		}
		if got := strings.Join(ids, " "); got != "report_1:2 c:1 d:1 e:1" {
			t.Fatalf("got %s", got)
		}
		if r := found.Reports[0]; r.Text != "The day.\n\nFirst slab." || !r.SawAvalanche || !r.Incident || r.ObservedOn != "2026-12-25" {
			t.Errorf("report = %+v", r)
		}
		if s := avalanchelog.Summarise(found.Reports); s.Reports != 4 || s.Avalanches != 5 {
			t.Errorf("summary = %+v", s)
		}
	}
}

func TestSummarise_CountsReportsWithEachSign(t *testing.T) {
	signs := func(codes ...string) avalanchelog.Nearby {
		var r avalanchelog.Nearby
		for _, code := range codes {
			r.Signs = append(r.Signs, avalanchelog.Sign{Code: code})
		}
		return r
	}
	got := avalanchelog.Summarise([]avalanchelog.Nearby{signs("cracking", "collapsing"), signs("cracking"), signs("none"), signs()})
	if want := (avalanchelog.Summary{Reports: 4, Cracking: 2, Collapsing: 1, Rose: []avalanchelog.RoseCount{}}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
