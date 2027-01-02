package avalanchelog_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avalanchelogtest"
	"medi/internal/avalanchelog/memorylog"
)

// field is a field report of a source, as the source's adapter stores it.
func field(source, id, on string, lat, lon float64) avalanchelog.Report {
	r := avalanchelogtest.Report(source, id, on)
	r.Latitude, r.Longitude = lat, lon
	if source == avalanchelog.CAIC {
		r.ReportID = id
	}
	return r
}

// of is a CAIC avalanche that belongs to a field report.
func of(reportID string, slid avalanchelog.Report) avalanchelog.Report {
	slid.ReportID = reportID
	return slid
}

func including(what string) avalanchelog.MapQuery {
	q := west
	q.Include = what
	return q
}

func listedIDs(a avalanchelog.MapAnswer) string {
	var out []string
	for _, r := range a.Reports.Listed {
		out = append(out, r.ReportID)
	}
	return strings.Join(out, " ")
}

func TestMap_GivenItIncludesReports_ThenTheFieldReportsInTheBoxAndDaysNewestFirst(t *testing.T) {
	cracks := field("avcan", "cracks", "2026-12-20", 51.3, -117.5)
	cracks.Instability, cracks.Text, cracks.SawAvalanche = []string{"cracking"}, strings.Repeat("é", 300), true
	caic := field(avalanchelog.CAIC, "report-1", "2026-12-24", 39.5, -106)
	caic.Signs, caic.ApproximateLocation = []avalanchelog.Sign{{Code: avalanchelog.SignCollapsing, Strength: "Major"}}, true
	removed := field("avcan", "removed", "2026-12-20", 51.3, -117.5)
	removed.RemovedAt = avalanchelogtest.At
	s, _, _ := mapLog(t, cracks, caic, removed, field("avcan", "north", "2026-12-20", 52.01, -117.5), field("avcan", "early", "2026-09-30", 51.3, -117.5),
		field("avcan", "october", "2026-10-02", 51.3, -117.5))
	got := askMap(t, s, including(avalanchelog.IncludeReports), reader)
	if got.Reports.Grouped || got.Reports.Count != 3 || listedIDs(got) != "report-1 cracks october" || len(got.Features) != 0 || got.Summary.Avalanches != 0 {
		t.Fatalf("reports %+v, summary %+v", got.Reports, got.Summary)
	}
	want := avalanchelog.MapReport{Source: avalanchelog.CAIC, ReportID: "report-1", ObservedOn: "2026-12-24", Latitude: 39.5, Longitude: -106, Signs: caic.Signs,
		Detail: avalanchelog.Detail{URL: caic.URL, Text: caic.Text, ApproximateLocation: true}}
	if !reflect.DeepEqual(got.Reports.Listed[0], want) {
		t.Errorf("got %+v, want %+v", got.Reports.Listed[0], want)
	}
	// A Source's signs come from its codes.
	if r := got.Reports.Listed[1]; r.Text != strings.Repeat("é", 250)+"…" || !r.SawAvalanche || r.ApproximateLocation || len(r.Signs) != 1 || r.Signs[0].Code != avalanchelog.SignCracking {
		t.Errorf("got %+v", r)
	}
	// Of the filters, only the month is about a field report.
	q := including(avalanchelog.IncludeReports)
	q.Month, q.MinSize, q.Trigger = 10, 3, avalanchelog.TriggerPerson
	if got := listedIDs(askMap(t, s, q, reader)); got != "october" {
		t.Errorf("in October: %q", got)
	}
	// Without include nothing says there are any.
	if got := askMap(t, s, west, reader); got.Reports != nil {
		t.Errorf("not asked for: %+v", got.Reports)
	}
}

func TestMap_GivenAReportWithAnAvalancheOnTheMap_ThenItIsGivenOnceWithTheAvalanche(t *testing.T) {
	canada := slide("avcan", "both", "2026-12-20", 51.3, -117.5, nil)
	canada.Instability = []string{"cracking"}
	canada.Avalanches = append(canada.Avalanches, canada.Avalanches[0])
	outside := field(avalanchelog.CAIC, "report-2", "2026-12-20", 35.9, -106)
	shared := slide(avalanchelog.CAIC, "3", "2026-12-20", 39.5, -106, nil)
	shared.URL = "https://example.invalid/report-3"
	paged := slide(avalanchelog.CAIC, "4", "2026-12-20", 39.5, -106, nil)
	onPage := field(avalanchelog.CAIC, "report-4", "2026-12-20", 39.5, -106)
	paged.URL, onPage.URL = (&fakePages{}).Info().URL, (&fakePages{}).Info().URL
	s, _, _ := mapLog(t, canada,
		of("report-1", slide(avalanchelog.CAIC, "1", "2026-12-21", 39.5, -106, nil)), field(avalanchelog.CAIC, "report-1", "2026-12-21", 39.6, -106),
		of("report-2", slide(avalanchelog.CAIC, "2", "2026-12-20", 36.1, -106, nil)), outside,
		shared, field(avalanchelog.CAIC, "report-3", "2026-12-20", 39.5, -106),
		paged, onPage,
		of("report-9", slide(avalanchelog.CAIC, "5", "2026-12-20", 39.5, -106, nil)))
	got := askMap(t, s, including(avalanchelog.IncludeReports), reader)
	reportOf := map[string]string{}
	for _, f := range got.Features {
		reportOf[fmt.Sprintf("%s.%d", f.ReportID, f.Number)] = ""
		if f.Report != nil {
			reportOf[fmt.Sprintf("%s.%d", f.ReportID, f.Number)] = f.Report.ReportID
		}
	}
	if want := map[string]string{"both.1": "both", "both.2": "both", "1.1": "report-1",
		"2.1": "report-2", // its field report is south of the box
		"3.1": "report-3", // stored before it had a ReportID, known by the address
		"4.1": "",         // the two share only the source's page
		"5.1": "",         // Medi doesn't have its field report
	}; !reflect.DeepEqual(reportOf, want) {
		t.Errorf("the avalanches' reports = %v, want %v", reportOf, want)
	}
	if listedIDs(got) != "report-4" || got.Reports.Count != 1 {
		t.Errorf("listed %q, count %d", listedIDs(got), got.Reports.Count)
	}

	// An avalanche that a filter leaves out is not on the map, so its report is.
	q := including(avalanchelog.IncludeReports)
	q.MinSize = 4
	if ids := listedIDs(askMap(t, s, q, reader)); ids != "report-1 both report-3 report-4" {
		t.Errorf("with a filter: %q", ids)
	}
	// Without the avalanches, every report stands for itself.
	only := askMap(t, s, including(avalanchelog.OnlyReports), reader)
	if ids := listedIDs(only); ids != "report-1 both report-3 report-4" || len(only.Features) != 0 || only.Summary.Avalanches != 0 {
		t.Errorf("only reports: %q, %+v", ids, only.Summary)
	}
}

func TestMap_GivenMoreThan500FieldReports_ThenCellsThatCountTheSigns(t *testing.T) {
	var reports []avalanchelog.Report
	for i := range 500 {
		reports = append(reports, field("avcan", fmt.Sprintf("r%03d", i), "2026-12-20", 36.5+float64(i%10)*1.5, -119.5+float64(i%7)*3))
	}
	s, _, _ := mapLog(t, reports...)
	if got := askMap(t, s, including(avalanchelog.IncludeReports), avalanchelog.Access{}); got.Reports.Grouped || len(got.Reports.Listed) != 500 {
		t.Errorf("500: grouped %v, %d listed", got.Reports.Grouped, len(got.Reports.Listed))
	}
	cracks := field("avcan", "cracks", "2026-12-20", 51.8, -100.4)
	cracks.Instability = []string{"cracking"}
	// A report with an avalanche on the map isn't counted again, also when the field reports are grouped.
	s, store, _ := mapLog(t, append(reports, cracks, field("avcan", "edge", "2026-12-20", 52, -100), slide("avcan", "slid", "2026-12-20", 51.9, -100.2, nil))...)
	before := store.reads.Load()
	got := askMap(t, s, including(avalanchelog.IncludeReports), avalanchelog.Access{})
	total := 0
	for _, c := range got.Reports.Cells {
		total += c.Count
	}
	last := got.Reports.Cells[len(got.Reports.Cells)-1]
	if !got.Reports.Grouped || got.Reports.Count != 502 || total != 502 || len(got.Reports.Listed) != 0 || last.Count != 2 || last.Unstable != 1 || last.LargestSize != nil {
		t.Errorf("502: %+v; the last cell is %+v", got.Reports.Count, last)
	}
	if got.Grouped || len(got.Features) != 1 || got.Features[0].Report == nil {
		t.Errorf("the avalanche: %+v", got.Features)
	}
	// Two states, one season and the one avalanche's details: a group's reports are never read.
	if n := store.reads.Load() - before; n != 4 {
		t.Errorf("%d reads, want 4", n)
	}
}

func TestMap_GivenNoAccess_ThenFieldReportsAreTheSameAsWithoutCAIC(t *testing.T) {
	for name, caics := range map[string]int{"a few": 3, "enough to group": 600} {
		public := []avalanchelog.Report{field("avcan", "public", "2026-12-20", 49.5, -117), slide("avcan", "slid", "2026-12-20", 49.5, -117, nil)}
		all := slices.Clone(public)
		for i := range caics {
			r := field(avalanchelog.CAIC, fmt.Sprint("report-", i), "2026-11-20", 39.8, -105.8)
			r.Signs = []avalanchelog.Sign{{Code: avalanchelog.SignCracking}}
			all = append(all, r)
		}
		for _, what := range []string{avalanchelog.IncludeReports, avalanchelog.OnlyReports} {
			with, _, _ := mapLog(t, all...)
			without, _, _ := mapLog(t, public...)
			q := including(what)
			// The reader asks first, so that an answer kept for a reader would show.
			mine := askMap(t, with, q, reader)
			if mine.Reports.Count < caics+1 || mine.Reports.Grouped != (caics > 500) || len(mine.Credits) != 2 {
				t.Errorf("%s, %s: the reader's answer: %+v", name, what, mine.Reports)
			}
			got, want := askMap(t, with, q, avalanchelog.Access{}), askMap(t, without, q, avalanchelog.Access{})
			if !reflect.DeepEqual(got, want) || got.Reports.Grouped || len(got.Reports.Cells) != 0 || len(got.Credits) != 1 || strings.Contains(listedIDs(got), "report-") {
				t.Errorf("%s, %s: got %+v, want %+v", name, what, got, want)
			}
		}
	}
}

// An avalanche's answer without field reports must not be kept for a request with them, or the other way round.
func TestMap_KeepsAnAnswerForEachInclude(t *testing.T) {
	s, _, _ := mapLog(t, field("avcan", "a", "2026-12-20", 51.3, -117.5))
	for _, what := range []string{"", avalanchelog.IncludeReports, avalanchelog.OnlyReports, ""} {
		if got := askMap(t, s, including(what), avalanchelog.Access{}); (got.Reports != nil) != (what != "") {
			t.Errorf("include %q: %+v", what, got.Reports)
		}
	}
	_, err := s.Map(t.Context(), including("photos"), avalanchelog.Access{})
	var wrong avalanchelog.QueryError
	if !errors.As(err, &wrong) || !strings.Contains(string(wrong), "include must be reports or onlyReports") {
		t.Errorf("an unknown include: %v", err)
	}
}

// CAIC's credit is for both of its lists once field reports are shown.
func TestMap_GivenCAICsFieldReportsWereNeverRead_ThenItsCreditIsStale(t *testing.T) {
	s, store, clock := mapLog(t)
	status := func(q avalanchelog.MapQuery) string { return askMap(t, s, q, reader).Credits[1].Status }
	if got := status(west); got != avalanchelog.StatusOK {
		t.Errorf("without field reports: %s", got)
	}
	if got := status(including(avalanchelog.IncludeReports)); got != avalanchelog.StatusStale {
		t.Errorf("with field reports: %s", got)
	}
	_ = store.UpdateState(t.Context(), avalanchelog.CAIC+"_reports", func(avalanchelog.State) (avalanchelog.State, bool) {
		return avalanchelog.State{CollectedAt: clock.t, BackfillDoneAt: clock.t}, true
	})
	if got := status(including(avalanchelog.OnlyReports)); got != avalanchelog.StatusOK {
		t.Errorf("once they are read: %s", got)
	}
}

// Grouped avalanches have no cards, so their field reports can only be among the field reports.
func TestMap_GivenGroupedAvalanches_ThenTheirFieldReportsAreStillCounted(t *testing.T) {
	linked := field(avalanchelog.CAIC, "report-1", "2026-12-20", 39.5, -106)
	linked.Signs = []avalanchelog.Sign{{Code: avalanchelog.SignCollapsing}}
	own := slide("avcan", "own", "2026-12-20", 51.3, -117.5, nil)
	own.Instability = []string{"cracking"}
	reports := []avalanchelog.Report{linked, own}
	for i := range 500 {
		reports = append(reports, of("report-1", slide(avalanchelog.CAIC, fmt.Sprint(i), "2026-12-20", 39.5, -106, nil)))
	}
	s, _, _ := mapLog(t, reports...)
	got := askMap(t, s, including(avalanchelog.IncludeReports), reader)
	if !got.Grouped || len(got.Features) != 0 || got.Reports.Count != 2 || listedIDs(got) != "own report-1" {
		t.Fatalf("grouped %v, %d features, reports %+v", got.Grouped, len(got.Features), got.Reports)
	}
	if signs := got.Reports.Listed[1].Signs; len(signs) != 1 || signs[0].Code != avalanchelog.SignCollapsing {
		t.Errorf("the linked report's signs = %+v", signs)
	}
}

// oldLists returns lists as indexVersion 1 made them: without a report's ID and signs.
type oldLists struct{ *memorylog.Store }

func (o oldLists) Season(ctx context.Context, source string, season int, access avalanchelog.Access) ([]avalanchelog.SeasonEntry, bool, error) {
	entries, whole, err := o.Store.Season(ctx, source, season, access)
	for i := range entries {
		entries[i].ReportID, entries[i].Instability, entries[i].Signs = "", nil, nil
	}
	return entries, whole, err
}

// An old list would give a report that noted collapsing as one that noted nothing.
func TestMap_GivenASeasonsListIsNotMadeAnew_ThenItGivesNoFieldReports(t *testing.T) {
	collapsing := slide("avcan", "slid", "2026-12-20", 51.3, -117.5, nil)
	collapsing.Instability = []string{"whumpfing"}
	last := field("avcan", "last-season", "2026-02-01", 51.3, -117.5)
	q := including(avalanchelog.IncludeReports)
	q.From = "2025-10-01"
	for name, tc := range map[string]struct {
		state           avalanchelog.State
		listed, onSlide string
	}{
		"an older version":        {avalanchelog.State{IndexVersion: "1", IndexedTo: avalanchelog.FirstSeason}, "", ""},
		"lists in doubt":          {avalanchelog.State{IndexedTo: avalanchelog.FirstSeason}, "", ""},
		"only this season is new": {avalanchelog.State{IndexVersion: "2", IndexedTo: 2026}, "", "slid"},
		"every season is new":     {avalanchelog.State{IndexVersion: "2", IndexedTo: avalanchelog.FirstSeason}, "last-season", "slid"},
	} {
		store := memorylog.New()
		_ = store.Save(t.Context(), []avalanchelog.Report{collapsing, last})
		clock := &clock{t: avalanchelogtest.At}
		_ = store.UpdateState(t.Context(), "avcan", func(avalanchelog.State) (avalanchelog.State, bool) {
			state := tc.state
			state.CollectedAt, state.BackfilledTo, state.BackfillVersion = clock.t, avalanchelog.BackfillUntil, "2"
			return state, true
		})
		var lists avalanchelog.Store = store
		if tc.state.IndexVersion == "1" {
			lists = oldLists{store}
		}
		s := avalanchelog.NewService(lists, []avalanchelog.Source{&fakeSource{}}, avalanchelog.Options{Now: clock.now, Logger: slog.New(slog.DiscardHandler)})
		got := askMap(t, s, q, avalanchelog.Access{})
		onSlide := ""
		if len(got.Features) == 1 && got.Features[0].Report != nil {
			onSlide = got.Features[0].Report.ReportID
		}
		if len(got.Features) != 1 || onSlide != tc.onSlide || listedIDs(got) != tc.listed {
			t.Errorf("%s: %d avalanches, report %q on it, listed %q", name, len(got.Features), onSlide, listedIDs(got))
		}
		if status := got.Credits[0].Status; (status == avalanchelog.StatusOK) != (name == "every season is new") {
			t.Errorf("%s: status %s", name, status)
		}
	}
}
