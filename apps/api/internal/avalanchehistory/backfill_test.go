package avalanchehistory_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"medi/internal/avalanchehistory"
)

// fakePast answers by day (YYYY-MM-DD).
type fakePast struct {
	records map[string][]avalanchehistory.Record
	errs    map[string]error
	asked   []string
}

func (f *fakePast) ForecastsOn(_ context.Context, day time.Time) ([]avalanchehistory.Record, error) {
	d := day.Format(time.DateOnly)
	f.asked = append(f.asked, d)
	return f.records[d], f.errs[d]
}

type backfillMemory struct {
	*memory
	progress map[string]avalanchehistory.Progress
	saveErr  error
}

func (m *backfillMemory) Progress(_ context.Context, country string) (avalanchehistory.Progress, error) {
	return m.progress[country], m.readErr
}

func (m *backfillMemory) SaveProgress(_ context.Context, country string, p avalanchehistory.Progress) error {
	if m.saveErr != nil {
		return m.saveErr
	}
	m.progress[country] = p
	return nil
}

func newBackfillMemory() *backfillMemory {
	return &backfillMemory{memory: newMemory(), progress: map[string]avalanchehistory.Progress{}}
}

// past is a Canadian record for a zone and day, issued the evening before in British Columbia.
func past(zone, day string) avalanchehistory.Record {
	issued, err := time.Parse(time.DateOnly, day)
	if err != nil {
		panic(err)
	}
	return avalanchehistory.Record{Country: "CA", CenterID: "avalanche-canada", ZoneID: zone, ValidDay: day, IssuedAt: issued,
		Danger:   []avalanchehistory.DangerDay{{Date: day, Upper: avalanchehistory.Band{Level: 3, Given: "considerable"}}},
		Problems: []avalanchehistory.Problem{{Type: "stormslab"}}}
}

func backfill(source *fakePast, store *backfillMemory, now time.Time, calls int) (avalanchehistory.BackfillReport, error) {
	return avalanchehistory.NewBackfill("CA", source, store, slog.New(slog.DiscardHandler),
		avalanchehistory.Options{MaxCalls: calls, Pause: time.Nanosecond, Now: func() time.Time { return now }}).Run(context.Background())
}

func october(day int) time.Time { return time.Date(2026, 10, day, 12, 30, 0, 0, time.UTC) }

func TestBackfill_SavesEveryDayFromOctoberFirstOverSeveralRunsAndThenAsksForNothing(t *testing.T) {
	source := &fakePast{records: map[string][]avalanchehistory.Record{
		// 2026-10-01 and 2026-10-03 have no forecasts.
		"2026-10-02": {past("a", "2026-10-02"), past("b", "2026-10-02")},
		// Zone b's forecast is still the one of the day before.
		"2026-10-04": {past("a", "2026-10-04"), past("b", "2026-10-02")},
		"2026-10-05": {past("a", "2026-10-05")},
	}}
	store := newBackfillMemory()
	got, err := backfill(source, store, october(6), 3)
	want := avalanchehistory.BackfillReport{Stored: 2, Calls: 3, Days: 3, EmptyDays: 2,
		NextDay: "2026-10-04", LastDay: "2026-10-05"}
	if err != nil || got != want {
		t.Fatalf("first run = %+v, %v; want %+v", got, err, want)
	}
	// The next run is a day later. The last day stays: the nightly run saved 2026-10-06 itself.
	got, err = backfill(source, store, october(7), 3)
	want = avalanchehistory.BackfillReport{Stored: 2, AlreadyStored: 1, Calls: 2, Days: 2,
		NextDay: "2026-10-06", LastDay: "2026-10-05", Finished: true}
	if err != nil || got != want {
		t.Fatalf("second run = %+v, %v; want %+v", got, err, want)
	}
	if days := []string{"2026-10-01", "2026-10-02", "2026-10-03", "2026-10-04", "2026-10-05"}; !reflect.DeepEqual(source.asked, days) {
		t.Errorf("asked for %q, want %q", source.asked, days)
	}
	for _, r := range []avalanchehistory.Record{past("a", "2026-10-02"), past("b", "2026-10-02"), past("a", "2026-10-04"), past("a", "2026-10-05")} {
		if !reflect.DeepEqual(store.records[r.ID()], r) {
			t.Errorf("%s = %+v, want %+v", r.ID(), store.records[r.ID()], r)
		}
	}
	if got, err := backfill(source, store, october(8), 3); err != nil || !got.Finished || got.Calls != 0 || len(source.asked) != 5 {
		t.Errorf("a finished backfill = %+v, %v after %q", got, err, source.asked)
	}
}

func TestBackfill_StopsAtADayThatFailsAndTheNextRunStartsThere(t *testing.T) {
	broken := errors.New("status 503")
	// Each breaks the second day and returns what mends it.
	for name, fail := range map[string]func(*fakePast, *backfillMemory) (mend func()){
		"the source fails": func(p *fakePast, _ *backfillMemory) func() {
			p.errs = map[string]error{"2026-10-02": broken}
			return func() { p.errs = nil }
		},
		"the source refuses": func(p *fakePast, _ *backfillMemory) func() {
			p.errs = map[string]error{"2026-10-02": fmt.Errorf("%w: status 429", avalanchehistory.ErrBlocked)}
			return func() { p.errs = nil }
		},
		"a record is not stored": func(_ *fakePast, m *backfillMemory) func() {
			m.putErr = map[string]error{"b": broken}
			return func() { m.putErr = nil }
		},
	} {
		source := &fakePast{records: map[string][]avalanchehistory.Record{
			"2026-10-01": {past("a", "2026-10-01")},
			"2026-10-02": {past("a", "2026-10-02"), past("b", "2026-10-02")},
			"2026-10-03": {past("a", "2026-10-03")},
		}}
		store := newBackfillMemory()
		mend := fail(source, store)
		got, err := backfill(source, store, october(4), 10)
		if err == nil || got.NextDay != "2026-10-02" || got.Days != 1 || got.Finished || len(source.asked) != 2 {
			t.Errorf("%s: report = %+v, %v after %q", name, got, err, source.asked)
		}
		mend()
		source.asked = nil
		got, err = backfill(source, store, october(4), 10)
		if err != nil || !got.Finished || len(store.records) != 4 || !reflect.DeepEqual(source.asked, []string{"2026-10-02", "2026-10-03"}) {
			t.Errorf("%s: next run = %+v, %v after %q", name, got, err, source.asked)
		}
	}
}

func TestBackfill_GivenARecordOfTheNightlyRun_ThenItStaysAsItIs(t *testing.T) {
	nightly := past("a", "2026-10-01")
	nightly.BottomLine = "saved that night"
	store := newBackfillMemory()
	store.records[nightly.ID()] = nightly
	edited := past("a", "2026-10-01")
	edited.BottomLine = "edited since"
	source := &fakePast{records: map[string][]avalanchehistory.Record{"2026-10-01": {edited, past("b", "2026-10-01")}}}
	got, err := backfill(source, store, october(2), 10)
	if err != nil || got.Stored != 1 || got.AlreadyStored != 1 || !got.Finished {
		t.Errorf("report = %+v, %v", got, err)
	}
	if !reflect.DeepEqual(store.records[nightly.ID()], nightly) {
		t.Errorf("the nightly record is now %+v", store.records[nightly.ID()])
	}
}

func TestBackfill_GivenAForecastThatCanNeverBeStored_ThenTheOtherDaysGoOn(t *testing.T) {
	source := &fakePast{records: map[string][]avalanchehistory.Record{"2026-10-01": {past("a/b", "2026-10-01"), past("a", "2026-10-01")}}}
	got, err := backfill(source, newBackfillMemory(), october(3), 10)
	if err != nil || got.Stored != 1 || got.NotStored != 1 || got.Days != 2 || !got.Finished {
		t.Errorf("report = %+v, %v", got, err)
	}
}

func TestBackfill_GivenItsProgressCantBeReadOrSaved_ThenItStops(t *testing.T) {
	source, store := &fakePast{}, newBackfillMemory()
	store.saveErr = errors.New("firestore answered 503")
	if got, err := backfill(source, store, october(4), 10); err == nil || got.Days != 0 || got.NextDay != "2026-10-01" || len(source.asked) != 1 {
		t.Errorf("not saved: %+v, %v after %q", got, err, source.asked)
	}
	store.readErr = errors.New("firestore answered 503")
	if got, err := backfill(source, store, october(4), 10); err == nil || got != (avalanchehistory.BackfillReport{}) || len(source.asked) != 1 {
		t.Errorf("not read: %+v, %v after %q", got, err, source.asked)
	}
}

func TestBackfill_WaitsBetweenCallsAndStopsWhenTheTimeIsUp(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	source, store := &fakePast{}, newBackfillMemory()
	// An hour between calls: only the first one fits.
	got, err := avalanchehistory.NewBackfill("CA", source, store, slog.New(slog.DiscardHandler),
		avalanchehistory.Options{Pause: time.Hour, Now: func() time.Time { return october(20) }}).Run(ctx)
	if !errors.Is(err, context.DeadlineExceeded) || got.Days != 1 || got.NextDay != "2026-10-02" || len(source.asked) != 1 {
		t.Errorf("report = %+v, %v after %q", got, err, source.asked)
	}
}
