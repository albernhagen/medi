package avalanchelog_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/memorylog"
	"medi/internal/readschedule"
)

// everyDay is the alerts job's schedule for both sources.
var everyDay = map[string]readschedule.Entry{
	avalanchelog.CAIC:            readschedule.Of(readschedule.CAICReports),
	avalanchelog.AvalancheCanada: readschedule.Of(readschedule.AvalancheCanadaReports),
}

// scheduled is fieldLog on the schedule, at 4:40 AM in Colorado on 2026-12-26.
func scheduled(n int) *pagedSetup {
	p := fieldLog(n)
	p.clock.t = time.Date(2026, 12, 26, 11, 40, 0, 0, time.UTC)
	p.opts.Schedule = everyDay
	p.restart()
	return p
}

// runs makes n runs of the job half an hour apart, each by a new process, and returns when the ones that asked CAIC
// for anything started, in UTC.
func (p *pagedSetup) runs(t *testing.T, n int) string {
	t.Helper()
	var asked []string
	for range n {
		p.restart()
		p.service.collector.Collect(t.Context())
		if got := p.feed.requests() + p.feed.field.requests(); got != "" || p.feed.allowed > 0 {
			asked = append(asked, p.clock.now().Format("02 15:04"))
		}
		p.feed.allowed = 0
		p.clock.add(30 * time.Minute)
	}
	return strings.Join(asked, ", ")
}

func TestCollect_GivenTwoDaysOfRuns_ThenOneCollectionADay(t *testing.T) {
	p := scheduled(1)
	if got := p.runs(t, 96); got != "26 12:10, 27 12:10" {
		t.Errorf("asked at %s", got)
	}
}

func TestCollect_GivenAFailure_ThenTheNextRunTriesAgainAtMostThreeTimesADay(t *testing.T) {
	for name, tc := range map[string]struct {
		breakIt func(*pagedSetup)
		want    string
	}{
		"robots.txt fails":       {func(p *pagedSetup) { p.feed.robots = errors.New("HTTP 503") }, "26 12:10, 26 12:40, 26 13:10, 27 12:10"},
		"the avalanches fail":    {func(p *pagedSetup) { p.feed.fail[1] = errors.New("HTTP 500") }, "26 12:10, 26 12:40, 26 13:10, 27 12:10"},
		"the field reports fail": {func(p *pagedSetup) { p.feed.field.fail[1] = errors.New("HTTP 500") }, "26 12:10, 26 12:40, 26 13:10, 27 12:10"},
		// The avalanches are stored by then.
		"killed at the field reports": {func(p *pagedSetup) { p.feed.field.fail[1] = errKilled }, "26 12:10, 26 12:40, 26 13:10, 27 12:10"},
		"killed at an older page":     {func(p *pagedSetup) { p.feed.field.fail[5] = errKilled }, "26 12:10, 27 12:10"},
		"every process is killed":     {func(p *pagedSetup) { p.opts.Sleep = func(context.Context, time.Duration) error { panic("gone") } }, "26 12:10, 26 12:40, 26 13:10, 27 12:10"},
		// Only the history waits for the next day: the newest reports are in.
		"an older page fails": {func(p *pagedSetup) { p.feed.field.fail[5] = errors.New("HTTP 500") }, "26 12:10, 27 12:10"},
	} {
		p := scheduled(700)
		tc.breakIt(p)
		if got := p.runs(t, 50); got != tc.want {
			t.Errorf("%s: asked at %s, want %s", name, got, tc.want)
		}
	}
	p := scheduled(1)
	p.feed.robots = errors.New("HTTP 503")
	first := p.runs(t, 2)
	p.feed.robots = nil
	if rest := p.runs(t, 46); first != "26 12:10" || rest != "26 12:40" {
		t.Errorf("one failure: asked at %s, then %s", first, rest)
	}
}

func TestCollect_GivenARefusal_ThenNothingMoreIsAskedUntilAPersonClearsIt(t *testing.T) {
	p := scheduled(1)
	p.feed.robots = fmt.Errorf("%w: HTTP 403", avalanchelog.ErrBlocked)
	if got := p.runs(t, 96); got != "26 12:10" {
		t.Errorf("asked at %s", got)
	}
	p.feed.robots = nil
	_ = p.store.UpdateState(t.Context(), avalanchelog.CAIC, func(state avalanchelog.State) (avalanchelog.State, bool) {
		state.BlockedAt = time.Time{}
		return state, true
	})
	if got := p.runs(t, 48); got != "28 12:10" {
		t.Errorf("once cleared asked at %s", got)
	}
}

// 5 and 5 pages of avalanches, and 3 and 3 of field reports.
func TestCollect_AsksCAICForAtMost16PagesAndRobotsTxt(t *testing.T) {
	p := scheduled(1_000)
	p.feed.post(5_000, "2026-12-25")
	p.clock.add(30 * time.Minute)
	for day := range 3 {
		p.restart()
		p.service.collector.Collect(t.Context())
		if n := len(strings.Fields(p.feed.requests())) + len(strings.Fields(p.feed.field.requests())); n == 0 || n > 16 || p.feed.allowed != 1 || (day == 0 && n != 16) {
			t.Errorf("day %d: %d pages and robots.txt %d times", day+1, n, p.feed.allowed)
		}
		p.feed.allowed = 0
		// More than the newest pages reach, so that there is a gap too.
		p.feed.post(700, "2026-12-26")
		p.clock.add(24 * time.Hour)
	}
}

func TestCollect_GivenOneSourceIsNotScheduled_ThenOnlyTheOtherIsAsked(t *testing.T) {
	p := scheduled(1)
	canada := &fakeSource{}
	p.opts.Sources = []avalanchelog.Source{canada}
	p.opts.Schedule = map[string]readschedule.Entry{avalanchelog.CAIC: everyDay[avalanchelog.CAIC]}
	if got := p.runs(t, 48); got != "26 12:10" || len(canada.requests()) != 0 {
		t.Errorf("asked CAIC at %s and Avalanche Canada for %v", got, canada.requests())
	}
}

func TestCollect_GivenItRunsOutOfTime_ThenItCountsAsAFailedTry(t *testing.T) {
	p := scheduled(1)
	p.clock.add(30 * time.Minute)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	p.service.collector.Collect(ctx)
	if state := p.state(); state.FailedAt.IsZero() || state.Tries != 1 || !state.LeaseUntil.IsZero() {
		t.Errorf("state = %+v", state)
	}
}

func TestCollectNow_GivenTwoProcessesAtOnce_ThenOneCollection(t *testing.T) {
	source := &fakeSource{reports: []avalanchelog.Report{report("a", "2026-12-24")}, gate: make(chan struct{})}
	first, store, c, opts := setup(source, false)
	var wg sync.WaitGroup
	wg.Go(func() { first.collector.CollectNow(t.Context()) })
	for len(source.requests()) == 0 {
		time.Sleep(time.Millisecond)
	}
	c.add(time.Minute)
	newLog(store, opts).collector.CollectNow(t.Context())
	close(source.gate)
	wg.Wait()
	if n := len(source.requests()); n != 1 {
		t.Errorf("%d requests, want 1", n)
	}
}

// A store that can't be written must not lead to a request nobody remembers.
func TestCollect_GivenTheStoreIsDown_ThenNothingIsAsked(t *testing.T) {
	source := &fakeSource{}
	_, _, c, opts := setup(source, false)
	opts.Schedule = everyDay
	c.add(24 * time.Hour)
	newLog(downStore{memorylog.New()}, opts).collector.Collect(t.Context())
	if n := len(source.requests()); n != 0 {
		t.Errorf("%d requests", n)
	}
}

type downStore struct{ *memorylog.Store }

func (downStore) UpdateState(context.Context, string, func(avalanchelog.State) (avalanchelog.State, bool)) error {
	return errors.New("firestore answered 503")
}
