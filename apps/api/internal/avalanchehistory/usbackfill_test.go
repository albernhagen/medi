package avalanchehistory_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanchehistory"
	"medi/internal/avalanchehistory/sources"
)

func (m *backfillMemory) ZoneDays(_ context.Context, country, centerID, zoneID, from, to string) ([]avalanchehistory.Record, error) {
	var out []avalanchehistory.Record
	for _, r := range m.records {
		if r.Country == country && r.CenterID == centerID && r.ZoneID == zoneID && r.ValidDay >= from && r.ValidDay <= to {
			out = append(out, r)
		}
	}
	return out, m.readErr
}

// feed answers a list with the forecasts issued in the range asked for, as avalanche.org does.
type feed struct{ fakeUS }

func (f *feed) Forecasts(ctx context.Context, c avalanchehistory.Center, from, to string) ([]avalanchehistory.Record, error) {
	all, err := f.fakeUS.Forecasts(ctx, c, from, to)
	return slices.DeleteFunc(all, func(r avalanchehistory.Record) bool {
		day := r.IssuedAt.Format(time.DateOnly)
		return day < from || day > to
	}), err
}

// forecast is a zone's record for a day, issued that morning. Its product ID is the zone and the day.
func forecast(center, zone, day string) avalanchehistory.Record {
	issued, err := time.Parse(time.DateOnly, day)
	if err != nil {
		panic(err)
	}
	r := record(center, zone, zone+" "+day, day, issued.Add(14*time.Hour))
	r.Danger = []avalanchehistory.DangerDay{{Date: day, Upper: avalanchehistory.Band{Level: 3, Given: "3"}}}
	r.BottomLine = "<p>x</p>"
	return r
}

// seasonOf is a forecast of each zone for each day from October 1 to October days.
func seasonOf(center string, days int, zones ...string) []avalanchehistory.Record {
	var out []avalanchehistory.Record
	for day := 1; day <= days; day++ {
		for _, zone := range zones {
			out = append(out, forecast(center, zone, october(day).Format(time.DateOnly)))
		}
	}
	return out
}

// seenCenter has a zone per ID, side by side: zone i is around latitude 40 and longitude -110+i.
func seenCenter(id string, zones ...string) avalanchehistory.SeenCenter {
	c := avalanchehistory.SeenCenter{Center: avalanchehistory.Center{ID: id}}
	for i, zone := range zones {
		west := -110.4 + float64(i)
		c.Zones = append(c.Zones, avalanchehistory.Zone{ID: zone, Outline: square(39.5, west, 40.5, west+0.8)})
	}
	return c
}

var inFirstZone = avalanchehistory.Point{Latitude: 40, Longitude: -110}

func usBackfill(us avalanchehistory.US, store *backfillMemory, now time.Time, calls int, seen []avalanchehistory.SeenCenter, points ...avalanchehistory.Point) (avalanchehistory.USBackfillReport, error) {
	return avalanchehistory.NewUSBackfill(us, store, slog.New(slog.DiscardHandler),
		avalanchehistory.Options{MaxCalls: calls, Pause: time.Nanosecond, Now: func() time.Time { return now }}).
		Run(context.Background(), seen, func(context.Context) ([]avalanchehistory.Point, error) { return points, nil })
}

func TestUSBackfill_SavesEveryZoneAndDayAndTheProblemsOfZonesWithASavedArea(t *testing.T) {
	// Forecasts of October 14 and 15 are the nightly run's.
	us := &feed{fakeUS{records: map[string][]avalanchehistory.Record{"A": seasonOf("A", 15, "1", "2"), "B": seasonOf("B", 15, "9")}}}
	// Issued the evening before the season's first day.
	us.records["B"][0].IssuedAt = time.Date(2026, 9, 30, 23, 0, 0, 0, time.UTC)
	store := newBackfillMemory()
	seen := []avalanchehistory.SeenCenter{seenCenter("A", "1", "2"), seenCenter("B", "9")}
	seen[1].Zones[0].Outline = square(10, 10, 11, 11)
	got, err := usBackfill(us, store, october(14), 100, seen, inFirstZone)
	want := avalanchehistory.USBackfillReport{Centers: 2, Finished: 2, Weeks: 6, Stored: 39, WithoutProblems: 26, Calls: 19}
	if err != nil || got != want {
		t.Fatalf("report = %+v, %v; want %+v", got, err, want)
	}
	for _, want := range append(seasonOf("A", 13, "1", "2"), seasonOf("B", 13, "9")[1:]...) {
		if want.ZoneID == "1" {
			want.Problems = []avalanchehistory.Problem{{Name: "Problem of " + want.ProductID}}
		} else {
			want.ProblemsSkipped = true
		}
		if !reflect.DeepEqual(store.records[want.ID()], want) {
			t.Errorf("%s = %+v, want %+v", want.ID(), store.records[want.ID()], want)
		}
	}
	if _, ok := store.records["US_B_9_2026-10-01_20260930T230000Z"]; !ok {
		t.Error("the forecast issued on September 30 for October 1 is not stored")
	}
	// Each list covers 7 days, also the last one, which would else reach past today.
	var lists []string
	for _, call := range us.calls {
		if strings.HasPrefix(call, "B ") {
			lists = append(lists, call)
		}
	}
	if want := []string{"B 2026-09-30 2026-10-07", "B 2026-10-06 2026-10-13", "B 2026-10-07 2026-10-14"}; !reflect.DeepEqual(lists, want) {
		t.Errorf("lists = %q, want %q", lists, want)
	}

	// Finished: the next night costs no call and doesn't read the saved areas.
	us.calls = nil
	got, err = avalanchehistory.NewUSBackfill(us, store, slog.New(slog.DiscardHandler), avalanchehistory.Options{Now: func() time.Time { return october(20) }}).
		Run(context.Background(), seen, nil)
	if want := (avalanchehistory.USBackfillReport{Centers: 2, Finished: 2}); err != nil || got != want || len(us.calls) != 0 {
		t.Errorf("a finished backfill = %+v, %v after %q", got, err, us.calls)
	}
}

func TestUSBackfill_StopsAtItsCapAndTheNextRunAsksForNoFinishedWeekAndNoForecastTwice(t *testing.T) {
	us := &feed{fakeUS{records: map[string][]avalanchehistory.Record{"A": seasonOf("A", 13, "1")}}}
	store, seen := newBackfillMemory(), []avalanchehistory.SeenCenter{seenCenter("A", "1")}
	// 3 lists and 13 forecasts. A run of 5 calls stops inside a week.
	var all []string
	runs := 0
	for ; runs < 10; runs++ {
		us.calls = nil
		got, err := usBackfill(us, store, october(14+runs), 5, seen, inFirstZone)
		if err != nil || got.Calls != len(us.calls) || got.Calls > 5 {
			t.Fatalf("report = %+v, %v after %q", got, err, us.calls)
		}
		all = append(all, us.calls...)
		if got.Finished == 1 {
			break
		}
		if !got.CapReached {
			t.Fatalf("report = %+v, want the cap reached", got)
		}
	}
	times := map[string]int{}
	for _, call := range all {
		times[call]++
	}
	for _, r := range seasonOf("A", 13, "1") {
		if times[r.ProductID] != 1 || store.records[r.ID()].Problems == nil {
			t.Errorf("%s was read %d times and is stored as %+v", r.ProductID, times[r.ProductID], store.records[r.ID()])
		}
	}
	// The first run stops in week 1 (list, 4 forecasts), the second ends it and starts week 2 (list, 2, list, 1),
	// and so on: a week is listed again only until it is finished.
	want := []string{
		"A 2026-09-30 2026-10-07", "1 2026-10-01", "1 2026-10-02", "1 2026-10-03", "1 2026-10-04",
		"A 2026-09-30 2026-10-07", "1 2026-10-05", "1 2026-10-06", "A 2026-10-06 2026-10-13", "1 2026-10-07",
		"A 2026-10-06 2026-10-13", "1 2026-10-08", "1 2026-10-09", "1 2026-10-10", "1 2026-10-11",
		"A 2026-10-06 2026-10-13", "1 2026-10-12", "A 2026-10-10 2026-10-17", "1 2026-10-13",
	}
	if !reflect.DeepEqual(all, want) {
		t.Errorf("calls = %q\nwant    %q", all, want)
	}
}

func TestUSBackfill_GivenARecordOfTheNightlyRun_ThenItStaysTheOnlyOneOfItsDay(t *testing.T) {
	nightly := forecast("A", "1", "2026-10-02")
	nightly.Problems = []avalanchehistory.Problem{{Name: "saved that night"}}
	store := newBackfillMemory()
	store.records[nightly.ID()] = nightly
	// The center reissued since, with another product.
	reissued := forecast("A", "1", "2026-10-02")
	reissued.IssuedAt, reissued.ProductID = nightly.IssuedAt.Add(5*time.Hour), "reissued"
	us := &feed{fakeUS{records: map[string][]avalanchehistory.Record{"A": {forecast("A", "1", "2026-10-01"), nightly, reissued}}}}
	got, err := usBackfill(us, store, october(3), 100, []avalanchehistory.SeenCenter{seenCenter("A", "1")}, inFirstZone)
	if want := (avalanchehistory.USBackfillReport{Centers: 1, Finished: 1, Weeks: 1, Stored: 1, AlreadyStored: 1, Calls: 2}); err != nil || got != want {
		t.Errorf("report = %+v, %v; want %+v", got, err, want)
	}
	if !reflect.DeepEqual(store.records[nightly.ID()], nightly) || len(store.records) != 2 {
		t.Errorf("records = %+v", store.records)
	}
}

// Colorado's map merges small areas under the ID of one of them.
func TestUSBackfill_GivenAnAreaInAMergedZone_ThenEveryZoneOfItsNewestForecastGetsProblems(t *testing.T) {
	seen := seenCenter("CAIC", "2747", "2660")
	older := record("CAIC", "2747", "50", "2026-10-02", october(2))
	left := record("CAIC", "2999", "50", "2026-10-02", october(2))
	seen.Records = []avalanchehistory.Record{older, left}
	for _, zone := range []string{"2747", "2720"} {
		seen.Records = append(seen.Records, record("CAIC", zone, "51", "2026-10-03", october(3)))
	}
	us := &feed{fakeUS{records: map[string][]avalanchehistory.Record{"CAIC": seasonOf("CAIC", 1, "2747", "2720", "2999", "2660")}}}
	store := newBackfillMemory()
	if got, err := usBackfill(us, store, october(3), 100, []avalanchehistory.SeenCenter{seen}, inFirstZone); err != nil || got.Stored != 4 || got.WithoutProblems != 2 {
		t.Errorf("report = %+v, %v", got, err)
	}
	for zone, skipped := range map[string]bool{"2747": false, "2720": false, "2999": true, "2660": true} {
		if r := store.records[forecast("CAIC", zone, "2026-10-01").ID()]; r.ProblemsSkipped != skipped || (len(r.Problems) == 0) != skipped {
			t.Errorf("zone %s = %+v, want its problems skipped: %v", zone, r, skipped)
		}
	}
}

func TestUSBackfill_GivenACenterFails_ThenTheOthersGoOnAndItStartsThereTheNextTime(t *testing.T) {
	broken := errors.New("status 503")
	seen := []avalanchehistory.SeenCenter{seenCenter("A", "1"), seenCenter("B", "9")}
	for name, fail := range map[string]func(*feed, *backfillMemory){
		"its list":              func(f *feed, _ *backfillMemory) { f.errs = map[string]error{"A": broken} },
		"a forecast's problems": func(f *feed, _ *backfillMemory) { f.errs = map[string]error{"1 2026-10-01": broken} },
		"the store":             func(_ *feed, m *backfillMemory) { m.putErr = map[string]error{"1": broken} },
	} {
		us := &feed{fakeUS{records: map[string][]avalanchehistory.Record{"A": seasonOf("A", 1, "1"), "B": seasonOf("B", 1, "9")}}}
		store := newBackfillMemory()
		fail(us, store)
		got, err := usBackfill(us, store, october(2), 100, seen, inFirstZone)
		if err != nil || got.CentersFailed != 1 || got.Finished != 1 || got.Stored != 1 {
			t.Errorf("%s: report = %+v, %v", name, got, err)
		}
		us.errs, store.putErr, us.calls = nil, nil, nil
		got, err = usBackfill(us, store, october(2), 100, seen, inFirstZone)
		if err != nil || got.Finished != 2 || got.Stored != 1 || !reflect.DeepEqual(us.calls, []string{"A 2026-09-25 2026-10-02", "1 2026-10-01"}) {
			t.Errorf("%s: next run = %+v, %v after %q", name, got, err, us.calls)
		}
	}
}

func TestUSBackfill_GivenProblemsThatNeverRead_ThenTheForecastIsStoredWithoutThemAfterTwoWeeks(t *testing.T) {
	us := &feed{fakeUS{records: map[string][]avalanchehistory.Record{"A": seasonOf("A", 7, "1")}, errs: map[string]error{"1 2026-10-02": errors.New("status 500")}}}
	store, seen := newBackfillMemory(), []avalanchehistory.SeenCenter{seenCenter("A", "1")}
	bad := forecast("A", "1", "2026-10-02").ID()
	// The first run was on October 8. The rest of the week is stored on the first day.
	for _, day := range []int{8, 9, 21} {
		got, err := usBackfill(us, store, october(day), 100, seen, inFirstZone)
		if _, ok := store.records[bad]; err != nil || ok || got.Finished != 0 || got.ProductsFailed != 1 || len(store.records) != 5 {
			t.Fatalf("October %d: report = %+v, %v with %d records", day, got, err, len(store.records))
		}
	}
	got, err := usBackfill(us, store, october(22), 100, seen, inFirstZone)
	if err != nil || got.Finished != 1 || got.WithoutProblems != 1 || !store.records[bad].ProblemsSkipped || len(store.records) != 7 {
		t.Errorf("report = %+v, %v with %+v", got, err, store.records[bad])
	}
}

// The wait counts from the first failure in a week, not from the center's first run.
func TestUSBackfill_GivenOneFailedReadLongAfterTheFirstRun_ThenItIsTriedAgain(t *testing.T) {
	us := &feed{fakeUS{records: map[string][]avalanchehistory.Record{"A": seasonOf("A", 13, "1")}, errs: map[string]error{"1 2026-10-02": errors.New("status 500")}}}
	store, seen := newBackfillMemory(), []avalanchehistory.SeenCenter{seenCenter("A", "1")}
	if _, err := usBackfill(us, store, october(14), 100, seen, inFirstZone); err != nil {
		t.Fatal(err)
	}
	if got := store.progress["US_A"].UnreadSince; !got.Equal(time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("the first failure is saved as %s, want October 14", got)
	}
	// On October 28 the first week is given up on, and a forecast of the second week fails for the first time.
	us.errs["1 2026-10-08"] = errors.New("status 502")
	late := forecast("A", "1", "2026-10-08").ID()
	got, err := usBackfill(us, store, october(28), 100, seen, inFirstZone)
	if _, ok := store.records[late]; err != nil || ok || got.Weeks != 1 || got.WithoutProblems != 1 || got.ProductsFailed != 2 {
		t.Fatalf("report = %+v, %v with %+v; want October 8 left for the next run", got, err, store.records[late])
	}
	us.errs = nil
	got, err = usBackfill(us, store, october(28), 100, seen, inFirstZone)
	if err != nil || got.Finished != 1 || got.WithoutProblems != 0 || store.records[late].Problems == nil || store.records[late].ProblemsSkipped {
		t.Errorf("report = %+v, %v with %+v", got, err, store.records[late])
	}
}

func TestUSBackfill_GivenAForecastStoredForSomeOfItsZones_ThenTheNextRunStoresTheOthersWithProblems(t *testing.T) {
	// Zone 1 has a saved area and zone 2 has none. They share a forecast.
	shared := []avalanchehistory.Record{forecast("A", "1", "2026-10-01"), forecast("A", "2", "2026-10-01")}
	shared[1].ProductID = shared[0].ProductID
	us := &feed{fakeUS{records: map[string][]avalanchehistory.Record{"A": shared}}}
	store, seen := newBackfillMemory(), []avalanchehistory.SeenCenter{seenCenter("A", "1", "2")}
	store.putErr = map[string]error{"2": errors.New("status 503")}
	if got, err := usBackfill(us, store, october(2), 100, seen, inFirstZone); err != nil || got.Stored != 1 || got.NotStored != 1 || got.Finished != 0 {
		t.Fatalf("first run = %+v, %v", got, err)
	}
	store.putErr = nil
	got, err := usBackfill(us, store, october(2), 100, seen, inFirstZone)
	r := store.records[shared[1].ID()]
	if err != nil || got.Stored != 1 || got.WithoutProblems != 0 || got.Finished != 1 || r.ProblemsSkipped || len(r.Problems) != 1 {
		t.Errorf("next run = %+v, %v with %+v", got, err, r)
	}
}

func TestUSBackfill_GivenABlockOrUnreadableAreas_ThenItStops(t *testing.T) {
	seen := []avalanchehistory.SeenCenter{seenCenter("A", "1"), seenCenter("B", "9")}
	block := fmt.Errorf("%w: status 429", avalanchehistory.ErrBlocked)
	for at, calls := range map[string]int{"A": 1, "1 2026-10-01": 2} {
		us := &feed{fakeUS{records: map[string][]avalanchehistory.Record{"A": seasonOf("A", 1, "1")}, errs: map[string]error{at: block}}}
		store := newBackfillMemory()
		got, err := usBackfill(us, store, october(2), 100, seen, inFirstZone)
		if !errors.Is(err, avalanchehistory.ErrBlocked) || got.Calls != calls || len(us.calls) != calls || len(store.records) != 0 {
			t.Errorf("blocked at %s: report = %+v, %v after %q", at, got, err, us.calls)
		}
	}
	us, store := &feed{}, newBackfillMemory()
	_, err := avalanchehistory.NewUSBackfill(us, store, slog.New(slog.DiscardHandler), avalanchehistory.Options{Now: func() time.Time { return october(2) }}).
		Run(context.Background(), seen, func(context.Context) ([]avalanchehistory.Point, error) { return nil, errors.New("status 503") })
	if err == nil || len(us.calls) != 0 {
		t.Errorf("unreadable areas: %v after %q", err, us.calls)
	}
}

func TestUSBackfill_GivenTheTimeIsUp_ThenItStopsWithoutWaiting(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	us, store := &feed{}, newBackfillMemory()
	// An hour between calls: only the first one fits.
	got, err := avalanchehistory.NewUSBackfill(us, store, slog.New(slog.DiscardHandler), avalanchehistory.Options{Pause: time.Hour, Now: func() time.Time { return october(20) }}).
		Run(ctx, []avalanchehistory.SeenCenter{seenCenter("A", "1")}, func(context.Context) ([]avalanchehistory.Point, error) { return nil, nil })
	if !errors.Is(err, context.DeadlineExceeded) || got.Weeks != 1 || got.CentersFailed != 0 || len(us.calls) != 1 {
		t.Errorf("report = %+v, %v after %q", got, err, us.calls)
	}
}

// The recorded answers go through the nightly run and then the backfill, on a later day.
func TestUSBackfill_GivenTheRecordedSamples_ThenColoradosForecastIsStoredWithItsProblems(t *testing.T) {
	store := newBackfillMemory()
	us := sources.NewUS(sources.Recorded{})
	opts := avalanchehistory.Options{Pause: time.Nanosecond, Now: func() time.Time { return time.Date(2026, 12, 20, 12, 30, 0, 0, time.UTC) }}
	nightly := avalanchehistory.NewService(&fakeCanada{}, us, store, slog.New(slog.DiscardHandler), opts)
	if _, err := nightly.Run(context.Background()); err != nil || len(store.records) != 0 {
		t.Fatalf("the nightly run stored %v, %v", store.records, err)
	}
	seen := nightly.SeenUS()
	if len(seen) != 2 || seen[1].ID != "CAIC" || len(seen[1].Records) != 1 {
		t.Fatalf("seen = %+v", seen)
	}
	// The recorded map has no zone 2720, and its outlines are cut to slivers, so a saved area is given one.
	seen[1].Zones = append(seen[1].Zones, avalanchehistory.Zone{ID: "2720", Outline: square(39, -108.5, 39.5, -107.5)})
	got, err := usBackfill(us, store, opts.Now(), 100, seen, avalanchehistory.Point{Latitude: 39.2, Longitude: -108})
	r := store.records["US_CAIC_2720_2026-12-07_20261206T233000Z"]
	if err != nil || got.Finished != 2 || got.Stored != 1 || r.ProblemsSkipped || len(r.Problems) != 1 || r.Danger[0].Upper != (avalanchehistory.Band{Level: 2, Given: "2"}) {
		t.Errorf("report = %+v, %v with %+v", got, err, r)
	}
}

func TestSeenUS_LeavesOutACenterThatFailedAndIsEmptyAfterABlock(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want int
	}{
		"all listed":  {nil, 2},
		"one fails":   {errors.New("status 503"), 1},
		"one refuses": {fmt.Errorf("%w: status 403", avalanchehistory.ErrBlocked), 0},
	} {
		us := &fakeUS{centers: []string{"A", "B"}, errs: map[string]error{"B": tc.err}}
		service := avalanchehistory.NewService(&fakeCanada{}, us, newMemory(), slog.New(slog.DiscardHandler),
			avalanchehistory.Options{Pause: time.Nanosecond, Now: func() time.Time { return now }})
		if _, err := service.Run(context.Background()); err != nil {
			t.Fatal(err)
		}
		if got := service.SeenUS(); len(got) != tc.want {
			t.Errorf("%s: %+v, want %d centers", name, got, tc.want)
		}
	}
}
