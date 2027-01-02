package firestorelog_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avalanchelogtest"
	"medi/internal/avalanchelog/avcanlog"
	"medi/internal/avalanchelog/caiclog"
	"medi/internal/avalanchelog/firestorelog"
	"medi/internal/providers/caic"
)

// slides are n reports of one avalanche each, spread over a season from October 1 and over Colorado.
func slides(source string, season, n int) []avalanchelog.Report {
	out := make([]avalanchelog.Report, n)
	for i := range out {
		sum := sha256.Sum256(fmt.Append(nil, source, season, i))
		day := time.Date(season, 10, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i*200/n)
		r := avalanchelogtest.Report(source, hex.EncodeToString(sum[:16]), day.Format(time.DateOnly))
		r.Latitude, r.Longitude = 37+float64(sum[17])/64, -109+float64(sum[18])/37
		r.Avalanches = []avalanchelog.Avalanche{{DestructiveSize: avalanchelogtest.Number(2.0), Trigger: avalanchelog.TriggerNatural,
			Aspects: []string{avalanchelog.Aspects[sum[19]%8]}, Elevations: []string{avalanchelog.NearTreeline}}}
		out[i] = r
	}
	return out
}

type noCAIC struct{}

func (noCAIC) GetRobots() (*caic.RobotsResponse, error) { return nil, http.ErrNotSupported }
func (noCAIC) GetAvalancheObservations(context.Context, int) (caic.ObservationPage, error) {
	return caic.ObservationPage{}, http.ErrNotSupported
}
func (noCAIC) GetFieldReports(context.Context, int) (caic.FieldReportPage, error) {
	return caic.FieldReportPage{}, http.ErrNotSupported
}

// The counts in ADR-0338: 45,500 avalanches of CAIC's in 16 seasons, and 1,500 of Avalanche Canada's in each
// of 11.
func TestMap_ReadsAFixedNumberOfDocumentsHoweverManyAvalanches(t *testing.T) {
	ctx, now := t.Context(), func() time.Time { return avalanchelogtest.At }
	fake, store := newFake(t)
	fake.dropReports = true // only the lists matter here, and the fake is slow with 60,000 documents
	for i := range 16 {
		if err := store.Save(ctx, slides(avalanchelog.CAIC, 2011+i, 2_844)); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 11 {
		if err := store.Save(ctx, slides("avcan", 2016+i, 1_500)); err != nil {
			t.Fatal(err)
		}
	}
	fake.dropReports = false
	// The reports of the week that is few enough to list, and some on either side.
	recent := slides(avalanchelog.CAIC, 2026, 2_844)
	if err := store.Save(ctx, append(slides("avcan", 2026, 1_500)[400:700], recent[900:1_200]...)); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{avalanchelog.CAIC, "avcan"} {
		_ = store.UpdateState(ctx, source, func(avalanchelog.State) (avalanchelog.State, bool) {
			return avalanchelog.State{CollectedAt: now(), IndexedTo: avalanchelog.FirstSeason, IndexVersion: "2"}, true
		})
	}
	service := avalanchelog.NewService(store, []avalanchelog.Source{avcanlog.New(submissions{}, now)},
		avalanchelog.Options{Now: now, Logger: slog.New(slog.DiscardHandler), Paged: caiclog.New(noCAIC{}, "medi", now), PagedOff: true})
	colorado := avalanchelog.Box{MinLatitude: 36, MaxLatitude: 42, MinLongitude: -110, MaxLongitude: -101}
	from, to := recent[1_000].ObservedOn, recent[1_099].ObservedOn
	for _, tc := range []struct {
		name, from, to string
		access         avalanchelog.Access
		grouped        bool
		reads          int
	}{
		// Two sources' states are read each time, also for an account that gets no CAIC record.
		{"every season, a reader", "2010-10-01", "2026-12-26", avalanchelog.Access{CAIC: true}, true, 2 + 2*17},
		{"every season", "2010-10-01", "2026-12-26", avalanchelog.Access{}, true, 2 + 17},
		{"one season, a reader", "2025-10-01", "2026-09-30", avalanchelog.Access{CAIC: true}, true, 2 + 2},
		{"a week, a reader", from, to, avalanchelog.Access{CAIC: true}, false, -1},
	} {
		fake.reads = 0
		start := time.Now()
		got, err := service.Map(ctx, avalanchelog.MapQuery{Box: colorado, From: tc.from, To: tc.to}, tc.access)
		if err != nil {
			t.Fatal(err)
		}
		listed := len(got.Features)
		if tc.reads < 0 {
			tc.reads = 2 + 2 + got.Summary.Avalanches // the states, the season's lists and one document a report
		}
		if got.Grouped != tc.grouped || fake.reads != tc.reads || (!tc.grouped && listed != got.Summary.Avalanches) {
			t.Errorf("%s: grouped %v, %d listed, %d reads, want %d", tc.name, got.Grouped, listed, fake.reads, tc.reads)
		}
		t.Logf("%s: %d avalanches, %d listed, %d reads, %s", tc.name, got.Summary.Avalanches, listed, fake.reads, time.Since(start))
	}
}

// The counts in ADR-0970. Every avalanche belongs to a field report of its own, which is the most reads.
func TestMap_GivenFieldReports_ThenItsReadsAreBounded(t *testing.T) {
	ctx, now := t.Context(), func() time.Time { return avalanchelogtest.At }
	fake, store := newFake(t)
	day := now().Format(time.DateOnly)
	day2 := now().AddDate(0, 0, -1).Format(time.DateOnly)
	var reports []avalanchelog.Report
	for i, slide := range slides(avalanchelog.CAIC, 2026, 500) {
		slide.ObservedOn, slide.ReportID = day, fmt.Sprint("report-", i)
		field := avalanchelogtest.Report(avalanchelog.CAIC, slide.ReportID, day)
		field.ReportID, field.Latitude, field.Longitude = slide.ReportID, slide.Latitude, slide.Longitude
		quiet := avalanchelogtest.Report("avcan", fmt.Sprint("quiet-", i), day)
		quiet.Latitude, quiet.Longitude = slide.Latitude, slide.Longitude
		// One more the day before, so that a longer range groups both.
		slideBefore, quietBefore := slide, quiet
		slideBefore.SourceID, slideBefore.ObservedOn = slide.SourceID+"-before", day2
		quietBefore.SourceID, quietBefore.ObservedOn = quiet.SourceID+"-before", day2
		reports = append(reports, slide, field, quiet, slideBefore, quietBefore)
	}
	if err := store.Save(ctx, reports); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{avalanchelog.CAIC, "avcan"} {
		_ = store.UpdateState(ctx, source, func(avalanchelog.State) (avalanchelog.State, bool) {
			return avalanchelog.State{CollectedAt: now(), IndexedTo: avalanchelog.FirstSeason, IndexVersion: "2"}, true
		})
	}
	colorado := avalanchelog.Box{MinLatitude: 36, MaxLatitude: 42, MinLongitude: -110, MaxLongitude: -101}
	// Three states and two lists each time.
	for _, tc := range []struct {
		name, from, include string
		access              avalanchelog.Access
		listed, reads       int
	}{
		{"both listed, a reader", day, avalanchelog.IncludeReports, avalanchelog.Access{CAIC: true}, 500, 5 + 1_500},
		{"both grouped, a reader", day2, avalanchelog.IncludeReports, avalanchelog.Access{CAIC: true}, 0, 5},
		// 1,000 of them, with CAIC's.
		{"only field reports, a reader", day, avalanchelog.OnlyReports, avalanchelog.Access{CAIC: true}, 0, 5},
		// The state of CAIC is read for everyone, and nothing else of it.
		{"both, any other account", day, avalanchelog.IncludeReports, avalanchelog.Access{}, 500, 3 + 500},
	} {
		service := avalanchelog.NewService(store, []avalanchelog.Source{avcanlog.New(submissions{}, now)},
			avalanchelog.Options{Now: now, Logger: slog.New(slog.DiscardHandler), Paged: caiclog.New(noCAIC{}, "medi", now), PagedOff: true})
		fake.reads = 0
		got, err := service.Map(ctx, avalanchelog.MapQuery{Box: colorado, From: tc.from, To: day, Include: tc.include}, tc.access)
		if err != nil {
			t.Fatal(err)
		}
		if fake.reads != tc.reads || len(got.Reports.Listed) != tc.listed {
			t.Errorf("%s: %d reads, %d field reports listed; want %d and %d", tc.name, fake.reads, len(got.Reports.Listed), tc.reads, tc.listed)
		}
	}
}

func TestIndexSeason_MakesTheListOfReportsStoredBeforeThereWereLists(t *testing.T) {
	ctx := t.Context()
	fake, store := newFake(t)
	// More than one page, one without an avalanche, which is a field report, and one that is hidden.
	reports := append(slides("avcan", 2026, 350), avalanchelogtest.Report("avcan", "no-avalanche", "2026-12-24"))
	if err := store.Save(ctx, append(reports, slides("avcan", 2025, 2)...)); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkRemoved(ctx, "avcan", []string{reports[0].SourceID}, avalanchelogtest.At); err != nil {
		t.Fatal(err)
	}
	for name := range fake.docs {
		if strings.Contains(name, "/"+firestorelog.SeasonCollection+"/") {
			delete(fake.docs, name)
		}
	}
	if n, err := store.IndexSeason(ctx, "avcan", 2026); err != nil || n != 351 {
		t.Errorf("read %d reports, %v; want 351", n, err)
	}
	entries, whole, err := store.Season(ctx, "avcan", 2026, avalanchelog.Access{})
	if err != nil || !whole || len(entries) != 350 {
		t.Errorf("%d entries, whole %v, %v; want 350", len(entries), whole, err)
	}
	for _, request := range fake.requests {
		if strings.HasPrefix(request, "runQuery") && strings.Contains(request, `"fieldPath":"text"`) {
			t.Error("it read the texts")
		}
	}
}

// The list is written first, so a save that fails in between is done again by the next collection.
func TestSave_GivenTheReportsCannotBeWritten_ThenDoingItAgainLeavesOneOfEach(t *testing.T) {
	ctx := t.Context()
	fake, store := newFake(t)
	reports := slides("avcan", 2026, 3)
	fake.failReports = true
	if err := store.Save(ctx, reports); err == nil {
		t.Fatal("want an error")
	}
	if marks, _ := store.MarksOf(ctx, "avcan", []string{reports[0].SourceID}); len(marks) != 0 {
		t.Fatalf("marks = %+v", marks)
	}
	fake.failReports = false
	if err := store.Save(ctx, reports); err != nil {
		t.Fatal(err)
	}
	if entries, _, err := store.Season(ctx, "avcan", 2026, avalanchelog.Access{}); err != nil || len(entries) != 3 {
		t.Errorf("%d entries, %v", len(entries), err)
	}
}

func TestDetails_GivenLongTexts_ThenItAsksForFewerAtATime(t *testing.T) {
	ctx := t.Context()
	_, store := newFake(t)
	reports := slides("avcan", 2026, 110)
	var ids []string
	for i := range reports {
		reports[i].Text = strings.Repeat("<", 20_000) // 6 bytes each in JSON
		ids = append(ids, reports[i].SourceID)
	}
	if err := store.Save(ctx, reports); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Details(ctx, "avcan", ids, avalanchelog.Access{}); err != nil || len(got) != 110 {
		t.Errorf("%d details, %v", len(got), err)
	}
}

func deleteLists(fake *fakeFirestore) {
	for name := range fake.docs {
		if strings.Contains(name, "/"+firestorelog.SeasonCollection+"/") {
			delete(fake.docs, name)
		}
	}
}

// CAIC's reports stored before there were lists must reach the map also when CAIC is never asked again.
func TestMap_GivenCAICIsNotAsked_ThenTheListsOfItsStoredReportsAreStillMade(t *testing.T) {
	now := func() time.Time { return avalanchelogtest.At }
	for name, tc := range map[string]struct {
		off   bool
		state avalanchelog.State
	}{
		"off":                             {off: true},
		"blocked":                         {state: avalanchelog.State{BlockedAt: now()}},
		"blocked just after a collection": {state: avalanchelog.State{BlockedAt: now(), CollectedAt: now()}},
	} {
		ctx := t.Context()
		fake, store := newFake(t)
		if err := store.Save(ctx, slides(avalanchelog.CAIC, 2026, 3)); err != nil {
			t.Fatal(err)
		}
		deleteLists(fake)
		_ = store.UpdateState(ctx, avalanchelog.CAIC, func(avalanchelog.State) (avalanchelog.State, bool) { return tc.state, true })
		service := avalanchelog.NewService(store, nil,
			avalanchelog.Options{Now: now, Logger: slog.New(slog.DiscardHandler), Paged: caiclog.New(noCAIC{}, "medi", now), PagedOff: tc.off})
		got, err := service.Map(ctx, avalanchelog.MapQuery{Box: avalanchelog.Box{MinLatitude: 36, MaxLatitude: 42, MinLongitude: -110, MaxLongitude: -101},
			From: "2026-10-01", To: "2027-09-30"}, avalanchelog.Access{CAIC: true})
		if err != nil || got.Summary.Avalanches != 3 {
			t.Errorf("%s: %d avalanches, %v; want 3", name, got.Summary.Avalanches, err)
		}
		state, _ := store.State(ctx, avalanchelog.CAIC)
		if state.IndexedTo != avalanchelog.FirstSeason || !state.LeaseUntil.IsZero() || !state.BlockedAt.Equal(tc.state.BlockedAt) {
			t.Errorf("%s: state %+v", name, state)
		}
		// Only the season that has reports gets a document.
		lists := 0
		for doc := range fake.docs {
			if strings.Contains(doc, "/"+firestorelog.SeasonCollection+"/") {
				lists++
			}
		}
		if lists != 1 {
			t.Errorf("%s: %d lists, want 1", name, lists)
		}
	}
}

// answers is a source that gives these reports.
type answers struct{ reports []avalanchelog.Report }

func (a *answers) Info() avalanchelog.Info { return avalanchelog.Info{ID: "avcan"} }

func (a *answers) Signs([]string) []avalanchelog.Sign { return nil }

func (a *answers) Collect(context.Context, string, string) (avalanchelog.Batch, error) {
	batch := avalanchelog.Batch{Reports: a.reports}
	for _, r := range a.reports {
		batch.IDs = append(batch.IDs, r.SourceID)
	}
	return batch, nil
}

// The list is written before the report. A report that was never stored is never marked as removed, so only
// making the list again takes it out.
func TestCollect_GivenAReportWriteFailedAndTheSourceDroppedTheReport_ThenItLeavesItsList(t *testing.T) {
	ctx := t.Context()
	at := avalanchelogtest.At
	now := func() time.Time { return at }
	fake, store := newFake(t)
	reports := slides("avcan", 2026, 2)
	for i := range reports {
		reports[i].ObservedOn = at.Format(time.DateOnly)
	}
	source := &answers{reports: reports[:1]}
	service := avalanchelog.NewService(store, []avalanchelog.Source{source}, avalanchelog.Options{Now: now, Logger: slog.New(slog.DiscardHandler)})
	read := func() []string {
		t.Helper()
		if _, err := service.Near(ctx, 39, -106, 7, avalanchelog.Access{}); err != nil {
			t.Fatal(err)
		}
		entries, _, err := store.Season(ctx, "avcan", 2026, avalanchelog.Access{})
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, e := range entries {
			ids = append(ids, e.SourceID)
		}
		return ids
	}
	fake.failReports = true
	if ids := read(); !slices.Equal(ids, []string{reports[0].SourceID}) {
		t.Fatalf("after the failed write the list holds %v", ids)
	}
	fake.failReports = false
	source.reports = reports[1:]
	at = at.Add(2 * time.Minute)
	if ids := read(); !slices.Equal(ids, []string{reports[1].SourceID}) {
		t.Errorf("the list holds %v, want only %s", ids, reports[1].SourceID)
	}
}
