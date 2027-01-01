package avalanchelog_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avalanchelogtest"
)

// fieldLog is pagedLog with one avalanche and n field reports of 2026-12-20, 50 a page.
func fieldLog(n int) *pagedSetup {
	p := pagedLog(1)
	p.feed.field = &fakePages{per: 50, fail: map[int]error{}, dropped: map[string]bool{}}
	p.postField(n)
	return p
}

func (p *pagedSetup) postField(n int) {
	for range n {
		id := fmt.Sprintf("report-%05d", len(p.feed.field.reports))
		r := avalanchelogtest.Report(avalanchelog.CAIC, id, "2026-12-20")
		r.ReportID = id
		p.feed.field.reports = slices.Insert(p.feed.field.reports, 0, r)
	}
}

// collectBoth is collect, with the pages of the avalanches and of the field reports.
func (p *pagedSetup) collectBoth(t *testing.T) string {
	t.Helper()
	avalanches := p.collect(t)
	return avalanches + " / " + p.feed.field.requests()
}

func TestFieldReports_ReadsThreeRecentAndThreeOlderPagesTwoSecondsApartAndResumes(t *testing.T) {
	p := fieldLog(700)
	if got := p.collectBoth(t); got != "1 2 / 1 2 3 4 5 6" {
		t.Fatalf("the first collection read %s", got)
	}
	if len(p.pauses) != 8 || slices.Min(p.pauses) != 2*time.Second {
		t.Errorf("pauses = %v, want 2 seconds before each request", p.pauses)
	}
	p.restart()
	if got := p.collectBoth(t); got != "1 2 / 1 6 7 8" {
		t.Errorf("the second collection read %s", got)
	}
	// The newest pages only until one holds a stored report.
	p.postField(60)
	if got := p.collectBoth(t); got != "1 / 1 2 8 9 10" {
		t.Errorf("with 60 new reports read %s", got)
	}
	p.feed.field.beforeHistory = 12
	p.collectBoth(t)
	if got := p.collectBoth(t); got != "1 / 1" {
		t.Errorf("after the first page before the season read %s", got)
	}
}

func TestFieldReports_ARefusalOfEitherListStopsBoth(t *testing.T) {
	refusal := fmt.Errorf("%w: HTTP 429", avalanchelog.ErrBlocked)
	for name, tc := range map[string]struct {
		refuse func(*fakePages)
		asked  string
	}{
		"robots.txt":               {func(f *fakePages) { f.robots = refusal }, " / "},
		"the avalanches":           {func(f *fakePages) { f.fail[1] = refusal }, "1 / "},
		"the field reports":        {func(f *fakePages) { f.field.fail[1] = refusal }, "1 2 / 1"},
		"an older page of reports": {func(f *fakePages) { f.field.fail[5] = refusal }, "1 2 / 1 2 3 4 5"},
	} {
		p := fieldLog(700)
		tc.refuse(p.feed)
		if got := p.collectBoth(t); got != tc.asked || p.state().BlockedAt.IsZero() {
			t.Errorf("%s: read %s, state %+v", name, got, p.state())
		}
		p.feed.robots, p.feed.fail, p.feed.field.fail = nil, nil, nil
		p.clock.add(30 * 24 * time.Hour)
		p.restart()
		if got := p.collectBoth(t); got != " / " {
			t.Errorf("%s: a month later read %s", name, got)
		}
	}
}

func TestFieldReports_GivenItIsOff_ThenNothingIsAsked(t *testing.T) {
	p := fieldLog(1)
	p.opts.PagedOff = true
	p.restart()
	if got := p.collectBoth(t); got != " / " {
		t.Errorf("read %s", got)
	}
}

func TestFieldReports_AFailureOfOneListLeavesTheOther(t *testing.T) {
	p := fieldLog(1)
	p.feed.field.beforeHistory = 2
	p.feed.field.fail[1] = errors.New("CAIC answered HTTP 500")
	if got := p.collectBoth(t); got != "1 2 / 1" {
		t.Errorf("read %s", got)
	}
	if found := p.read(t, 7, reader); found.Credits[0].Status != avalanchelog.StatusStale {
		t.Errorf("without the field reports: %+v", found.Credits)
	}
	read := p.clock.now()
	delete(p.feed.field.fail, 1)
	p.feed.fail[1] = errors.New("CAIC answered HTTP 500")
	p.collectBoth(t)
	// The avalanches are the older half of the answer.
	if found := p.read(t, 7, reader); len(found.Reports) != 1 || found.Credits[0].Status != avalanchelog.StatusStale || !found.Credits[0].CollectedAt.Equal(read) {
		t.Errorf("without the avalanches: %+v", found)
	}
	delete(p.feed.fail, 1)
	p.collectBoth(t)
	if found := p.read(t, 7, reader); found.Credits[0].Status != avalanchelog.StatusOK {
		t.Errorf("with both: %+v", found.Credits)
	}
}

func TestNear_GivenNoAccess_ThenNoFieldReport(t *testing.T) {
	p := fieldLog(3)
	p.collectBoth(t)
	if found := p.read(t, 7, avalanchelog.Access{}); len(found.Reports)+len(found.Credits) != 0 {
		t.Errorf("found %+v", found)
	}
	if found := p.read(t, 7, reader); len(found.Reports) != 3 {
		t.Errorf("a reader found %d", len(found.Reports))
	}
}

func TestNear_PutsAvalanchesIntoTheirFieldReport(t *testing.T) {
	slide := func(id, reportID, url, text string) avalanchelog.Report {
		r := avalanchelogtest.Report(avalanchelog.CAIC, id, "2026-12-21")
		r.ReportID, r.URL, r.Text, r.Incident = reportID, url, text, true
		r.Avalanches = []avalanchelog.Avalanche{{Trigger: avalanchelog.TriggerPerson, Aspects: []string{}, Elevations: []string{}}}
		return r
	}
	const original, page = "https://example.invalid/report-00000", "https://example.invalid"
	for name, tc := range map[string]struct {
		slides []avalanchelog.Report
		want   string // each report's ID and its number of avalanches, newest first
		text   string // the last report's
	}{
		"two of one report":                    {[]avalanchelog.Report{slide("a", "report-00000", original, "Ran far."), slide("b", "report-00000", original, "Ran far.")}, "report-00000:2", "Line one\nLine two\n\nRan far."},
		"stored before it had the report's ID": {[]avalanchelog.Report{slide("a", "", original, "")}, "report-00000:1", "Line one\nLine two"},
		"of a report Medi doesn't have":        {[]avalanchelog.Report{slide("a", "report-9", "https://example.invalid/9", "")}, "a:1 report-00000:0", "Line one\nLine two"},
		"old, with no address of its own":      {[]avalanchelog.Report{slide("a", "", page, "")}, "a:1 report-00000:0", "Line one\nLine two"},
	} {
		p := fieldLog(1)
		if name == "old, with no address of its own" {
			p.feed.field.reports[0].URL = page
		}
		p.feed.reports = tc.slides
		p.collectBoth(t)
		found := p.read(t, 7, reader)
		var got []string
		for _, r := range found.Reports {
			got = append(got, fmt.Sprintf("%s:%d", r.SourceID, len(r.Avalanches)))
		}
		last := found.Reports[len(found.Reports)-1]
		if strings.Join(got, " ") != tc.want || last.Text != tc.text || avalanchelog.Summarise(found.Reports).Avalanches != len(tc.slides) {
			t.Errorf("%s: %v, want %s; text %q", name, got, tc.want, last.Text)
		}
		if merged := len(last.Avalanches) > 0; last.SawAvalanche != merged || last.Incident != merged {
			t.Errorf("%s: saw %v, incident %v", name, last.SawAvalanche, last.Incident)
		}
	}
}

// Avalanches stored before they had a ReportID, with an address their field report doesn't share, link once
// the pages are read again, as docs/runbooks/caic-readers.md says to do.
func TestFieldReports_ReadingThePagesAgainLinksAvalanchesStoredWithoutAReportID(t *testing.T) {
	p := fieldLog(1)
	p.feed.post(700, "2026-12-21")
	old := &p.feed.reports[149] // on the second page, which a later collection doesn't ask for
	old.ReportID, old.Avalanches = "report-00000", []avalanchelog.Avalanche{{Trigger: avalanchelog.TriggerNatural}}
	p.collectBoth(t)
	stored := *old
	stored.ReportID, stored.URL = "", "https://example.invalid/another-address"
	if err := p.store.Save(context.Background(), []avalanchelog.Report{stored}); err != nil {
		t.Fatal(err)
	}
	linked := func() int {
		for _, r := range p.read(t, 7, reader).Reports {
			if r.SourceID == "report-00000" {
				return len(r.Avalanches)
			}
		}
		t.Fatal("the field report is gone")
		return 0
	}
	p.collectBoth(t)
	if n := linked(); n != 0 {
		t.Fatalf("before reading again, %d avalanches linked", n)
	}
	if err := p.store.UpdateState(context.Background(), avalanchelog.CAIC, func(s avalanchelog.State) (avalanchelog.State, bool) {
		s.BackfillPage, s.BackfillEmptyAt, s.BackfillDoneAt = 0, time.Time{}, time.Time{}
		return s, true
	}); err != nil {
		t.Fatal(err)
	}
	p.collectBoth(t)
	if n := linked(); n != 1 {
		t.Errorf("after reading again, %d avalanches linked", n)
	}
}

func TestOnlyFieldReports_LeavesOutAnAvalancheWithoutOne(t *testing.T) {
	// A CAIC avalanche record with no words and no signs, changed as each case says.
	for name, tc := range map[string]struct {
		change func(*avalanchelog.Report)
		want   bool
	}{
		"its field report isn't stored":        {func(*avalanchelog.Report) {}, false},
		"stored before it had a report's ID":   {func(r *avalanchelog.Report) { r.ReportID = "" }, false},
		"a field report with no words":         {func(r *avalanchelog.Report) { r.ReportID = r.SourceID }, true},
		"it has text":                          {func(r *avalanchelog.Report) { r.Text = "Ran far." }, true},
		"it has a sign":                        {func(r *avalanchelog.Report) { r.Signs = []avalanchelog.Sign{{Code: avalanchelog.SignNone}} }, true},
		"an Avalanche Canada report, no words": {func(r *avalanchelog.Report) { r.Source, r.ReportID = avalanchelog.AvalancheCanada, "" }, true},
	} {
		r := avalanchelog.Nearby{Report: avalanchelog.Report{Source: avalanchelog.CAIC, SourceID: "9000001", ReportID: "report-9",
			Avalanches: []avalanchelog.Avalanche{{}}}}
		tc.change(&r.Report)
		if got := len(avalanchelog.OnlyFieldReports([]avalanchelog.Nearby{r})) == 1; got != tc.want {
			t.Errorf("%s: a field report %v, want %v", name, got, tc.want)
		}
	}
}

func TestNear_GivesASourcesStoredReportsMedisSigns(t *testing.T) {
	r := report("a", "2026-12-24")
	r.Instability = []string{"cracking"}
	service, _, _, _ := setup(&fakeSource{reports: []avalanchelog.Report{r, report("b", "2026-12-24")}}, false)
	found := near(t, service, 7)
	if avalanchelog.WithSign(found.Reports, "cracking") != 1 || avalanchelog.WithSign(found.Reports, "collapsing") != 0 {
		t.Errorf("found %+v", found.Reports)
	}
}

func TestNewest_LeavesOutTheOldestWithoutAnAvalancheFirst(t *testing.T) {
	var reports []avalanchelog.Nearby
	for _, id := range []string{"quiet1", "slid1", "quiet2", "quiet3", "slid2"} {
		r := avalanchelog.Nearby{Report: avalanchelog.Report{SourceID: id}}
		if strings.HasPrefix(id, "slid") {
			r.Avalanches = []avalanchelog.Avalanche{{}}
		}
		reports = append(reports, r)
	}
	for limit, want := range map[int]string{5: "quiet1 slid1 quiet2 quiet3 slid2", 3: "quiet1 slid1 slid2", 2: "slid1 slid2", 1: "slid1"} {
		var got []string
		for _, r := range avalanchelog.Newest(reports, limit) {
			got = append(got, r.SourceID)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%d: %v, want %s", limit, got, want)
		}
	}
}
