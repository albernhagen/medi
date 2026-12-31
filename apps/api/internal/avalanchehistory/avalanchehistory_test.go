package avalanchehistory_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strconv"
	"testing"
	"time"

	"medi/internal/avalanchehistory"
)

var now = time.Date(2026, 12, 7, 12, 30, 0, 0, time.UTC)

func at(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 30, 0, 0, time.UTC) }

func record(center, zone, product, day string, issued time.Time) avalanchehistory.Record {
	return avalanchehistory.Record{Country: "US", CenterID: center, ZoneID: zone, ProductID: product, ValidDay: day, IssuedAt: issued}
}

type fakeCanada struct {
	records  []avalanchehistory.Record
	outlines map[string]avalanchehistory.Outline
	err      error
	mapErr   error
	calls    int
}

func (f *fakeCanada) Outlines(context.Context) (map[string]avalanchehistory.Outline, error) {
	f.calls++
	return f.outlines, f.mapErr
}

func (f *fakeCanada) Forecasts(context.Context) ([]avalanchehistory.Record, error) {
	f.calls++
	return f.records, f.err
}

type fakeUS struct {
	centers []string
	// zones is each center's part of the map layer.
	zones   map[string][]avalanchehistory.Zone
	records map[string][]avalanchehistory.Record
	// errs is keyed by "centers", a center ID or a product ID.
	errs  map[string]error
	calls []string
}

func (f *fakeUS) Centers(context.Context) ([]avalanchehistory.Center, error) {
	f.calls = append(f.calls, "centers")
	var out []avalanchehistory.Center
	for _, id := range f.centers {
		out = append(out, avalanchehistory.Center{ID: id, Zones: f.zones[id]})
	}
	return out, f.errs["centers"]
}

func (f *fakeUS) Forecasts(_ context.Context, c avalanchehistory.Center, from, to string) ([]avalanchehistory.Record, error) {
	f.calls = append(f.calls, c.ID+" "+from+" "+to)
	return append([]avalanchehistory.Record(nil), f.records[c.ID]...), f.errs[c.ID]
}

func (f *fakeUS) Problems(_ context.Context, product string) ([]avalanchehistory.Problem, error) {
	f.calls = append(f.calls, product)
	return []avalanchehistory.Problem{{Name: "Problem of " + product}}, f.errs[product]
}

type memory struct {
	records map[string]avalanchehistory.Record
	tiles   map[string]avalanchehistory.MapTile
	readErr error
	putErr  map[string]error // by zone
	tileErr error
}

func (m *memory) StoredTiles(_ context.Context, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, id := range ids {
		if _, ok := m.tiles[id]; ok {
			out[id] = true
		}
	}
	return out, m.readErr
}

func (m *memory) CreateTiles(_ context.Context, tiles []avalanchehistory.MapTile) error {
	if m.tileErr != nil {
		return m.tileErr
	}
	for _, tile := range tiles {
		if _, ok := m.tiles[tile.ID()]; ok {
			return errors.New("the tile exists")
		}
		m.tiles[tile.ID()] = tile
	}
	return nil
}

func (m *memory) Stored(_ context.Context, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, id := range ids {
		if _, ok := m.records[id]; ok {
			out[id] = true
		}
	}
	return out, m.readErr
}

func (m *memory) Create(_ context.Context, r avalanchehistory.Record) (bool, error) {
	if err := m.putErr[r.ZoneID]; err != nil {
		return false, err
	}
	if _, ok := m.records[r.ID()]; ok {
		return false, nil
	}
	m.records[r.ID()] = r
	return true, nil
}

func newMemory() *memory {
	return &memory{records: map[string]avalanchehistory.Record{}, tiles: map[string]avalanchehistory.MapTile{}}
}

func run(t *testing.T, canada *fakeCanada, us *fakeUS, store *memory) avalanchehistory.Report {
	t.Helper()
	report, err := avalanchehistory.NewService(canada, us, store, slog.New(slog.DiscardHandler),
		avalanchehistory.Options{Pause: time.Nanosecond, Now: func() time.Time { return now }}).Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func canadian() *fakeCanada {
	return &fakeCanada{records: []avalanchehistory.Record{{Country: "CA", CenterID: "parks-glacier", ZoneID: "b2a1", ProductID: "p", ValidDay: "2026-12-07", IssuedAt: at(6, 23)}}}
}

func TestRun_StoresARecordForEachZoneAndDayAndReadsAForecastOnce(t *testing.T) {
	us := &fakeUS{centers: []string{"CAIC", "BAC"}, records: map[string][]avalanchehistory.Record{
		"CAIC": {
			record("CAIC", "2720", "1", "2026-12-07", at(6, 23)),
			record("CAIC", "2719", "1", "2026-12-07", at(6, 23)),
			// Superseded before Medi saw it, and too old: neither is stored or read.
			record("CAIC", "2720", "0", "2026-12-07", at(6, 22)),
			record("CAIC", "2720", "9", "2026-12-05", at(4, 23)),
		},
		// Issued yesterday morning, after yesterday's last run.
		"BAC": {record("BAC", "3004", "2", "2026-12-06", at(6, 15))},
	}}
	canada, store := canadian(), newMemory()
	want := avalanchehistory.Report{Stored: 4, Calls: 7}
	if got := run(t, canada, us, store); got != want {
		t.Errorf("report = %+v, want %+v", got, want)
	}
	if calls := []string{"centers", "CAIC 2026-11-30 2026-12-07", "1", "BAC 2026-11-30 2026-12-07", "2"}; !reflect.DeepEqual(us.calls, calls) {
		t.Errorf("calls = %q, want %q", us.calls, calls)
	}
	for _, id := range []string{"US_CAIC_2720_2026-12-07_20261206T233000Z", "US_CAIC_2719_2026-12-07_20261206T233000Z"} {
		if p := store.records[id].Problems; len(p) != 1 || p[0].Name != "Problem of 1" {
			t.Errorf("%s: problems = %+v", id, p)
		}
	}
	if _, ok := store.records["CA_parks-glacier_b2a1_2026-12-07_20261206T233000Z"]; !ok {
		t.Errorf("no Canadian record in %v", store.records)
	}

	// The next run that morning lists the centers again but reads no forecast it has.
	us.calls = nil
	if got, want := run(t, canada, us, store), (avalanchehistory.Report{AlreadyStored: 4, Calls: 5}); got != want {
		t.Errorf("second run = %+v, want %+v", got, want)
	}
}

func TestRun_GivenALaterIssueForTheSameDay_ThenItIsStoredBesideTheEarlierOne(t *testing.T) {
	first := record("CAIC", "2720", "1", "2026-12-07", at(6, 23))
	first.BottomLine = "first"
	us := &fakeUS{centers: []string{"CAIC"}, records: map[string][]avalanchehistory.Record{"CAIC": {first}}}
	store := newMemory()
	run(t, &fakeCanada{}, us, store)
	before := store.records[first.ID()]

	// The center reissues under the same product ID, as an edit might.
	later := first
	later.IssuedAt, later.BottomLine = at(7, 12), "later"
	us.records["CAIC"] = []avalanchehistory.Record{first, later}
	if got := run(t, &fakeCanada{}, us, store); got.Stored != 1 {
		t.Errorf("report = %+v, want 1 stored", got)
	}
	if len(store.records) != 2 || !reflect.DeepEqual(store.records[first.ID()], before) || store.records[later.ID()].BottomLine != "later" {
		t.Errorf("records = %+v", store.records)
	}
}

func TestRun_GivenFailures_ThenTheRestIsStoredAndCounted(t *testing.T) {
	broken := errors.New("status 503")
	us := &fakeUS{centers: []string{"A", "B", "C"}, errs: map[string]error{"A": broken, "1": broken},
		records: map[string][]avalanchehistory.Record{
			"B": {record("B", "10", "1", "2026-12-07", at(7, 1)), record("B", "11", "2", "2026-12-07", at(7, 1)), record("B", "12", "2", "2026-12-07", at(7, 1))},
			// A zone ID that can't be a document ID, and a forecast with no issue time.
			"C": {record("C", "a/b", "3", "2026-12-07", at(7, 1)), record("C", "13", "4", "2026-12-07", time.Time{})},
		}}
	store := newMemory()
	store.putErr = map[string]error{"12": errors.New("firestore answered 503")}
	want := avalanchehistory.Report{Stored: 1, NotStored: 3, CentersFailed: 1, ProductsFailed: 1, SourcesFailed: 1, CanadaFailed: true, Calls: 7}
	if got := run(t, &fakeCanada{err: broken}, us, store); got != want {
		t.Errorf("report = %+v, want %+v", got, want)
	}
	if _, ok := store.records["US_B_11_2026-12-07_20261207T013000Z"]; !ok {
		t.Errorf("records = %v", store.records)
	}

	// The forecast whose problems could not be read has no record, so the next run reads it again.
	us.errs = nil
	if got := run(t, &fakeCanada{}, us, store); got.Stored != 1 || got.ProductsFailed != 0 {
		t.Errorf("next run = %+v", got)
	}
}

func TestRun_GivenABlock_ThenNoMoreCallsToThatSourceAndTheOtherIsStored(t *testing.T) {
	block := fmt.Errorf("%w: status 403", avalanchehistory.ErrBlocked)
	two := map[string][]avalanchehistory.Record{
		"A": {record("A", "1", "10", "2026-12-07", at(7, 1)), record("A", "2", "11", "2026-12-07", at(7, 1))},
		"B": {record("B", "3", "12", "2026-12-07", at(7, 1))},
	}
	for at, tc := range map[string]struct {
		calls int
		want  avalanchehistory.Report
	}{
		"centers": {1, avalanchehistory.Report{Stored: 1, SourcesFailed: 1, Blocked: 1, Calls: 3}},
		"A":       {2, avalanchehistory.Report{Stored: 1, CentersFailed: 1, Blocked: 1, Calls: 4}},
		"10":      {3, avalanchehistory.Report{Stored: 1, ProductsFailed: 1, Blocked: 1, Calls: 5}},
	} {
		us := &fakeUS{centers: []string{"A", "B"}, records: two, errs: map[string]error{at: block}}
		if got := run(t, canadian(), us, newMemory()); got != tc.want || len(us.calls) != tc.calls {
			t.Errorf("blocked at %s: report = %+v after calls %q, want %+v", at, got, us.calls, tc.want)
		}
	}
	us := &fakeUS{centers: []string{"A", "B"}, records: two}
	if got, want := run(t, &fakeCanada{err: block}, us, newMemory()), (avalanchehistory.Report{Stored: 3, SourcesFailed: 1, Blocked: 1, CanadaFailed: true, Calls: 7}); got != want {
		t.Errorf("Canada blocked: report = %+v, want %+v", got, want)
	}
}

func TestRun_StopsAtTheCallCapAndTheNextRunGoesOn(t *testing.T) {
	us := &fakeUS{centers: []string{"A", "B"}, records: map[string][]avalanchehistory.Record{}}
	for i := range 200 {
		n := strconv.Itoa(i)
		us.records["A"] = append(us.records["A"], record("A", n, n, "2026-12-07", at(7, 1)))
	}
	canada, store := canadian(), newMemory()
	// Canada's two, the centers and center A's list leave 146 calls for the forecasts.
	want := avalanchehistory.Report{Stored: 147, Calls: 150, CapReached: true}
	if got := run(t, canada, us, store); got != want || len(us.calls)+canada.calls != avalanchehistory.MaxCalls {
		t.Errorf("report = %+v after %d calls, want %+v", got, len(us.calls)+canada.calls, want)
	}
	if got, want := run(t, canada, us, store), (avalanchehistory.Report{Stored: 54, AlreadyStored: 147, Calls: 59}); got != want {
		t.Errorf("next run = %+v, want %+v", got, want)
	}
}

func TestRun_GivenTheStoreCantBeRead_ThenNoForecastIsRead(t *testing.T) {
	us := &fakeUS{centers: []string{"A"}, records: map[string][]avalanchehistory.Record{"A": {record("A", "1", "10", "2026-12-07", at(7, 1))}}}
	store := newMemory()
	store.readErr = errors.New("firestore answered 503")
	if got, want := run(t, canadian(), us, store), (avalanchehistory.Report{NotStored: 2, Calls: 4}); got != want {
		t.Errorf("report = %+v, want %+v", got, want)
	}
}

func TestRun_GivenTheTimeIsUp_ThenItStopsWithoutWaiting(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	us := &fakeUS{centers: []string{"A"}}
	// An hour between calls: only the first one fits.
	got, err := avalanchehistory.NewService(canadian(), us, newMemory(), slog.New(slog.DiscardHandler),
		avalanchehistory.Options{Pause: time.Hour, Now: func() time.Time { return now }}).Run(ctx)
	if !errors.Is(err, context.DeadlineExceeded) || got != (avalanchehistory.Report{Stored: 1, Calls: 1}) || len(us.calls) != 0 {
		t.Errorf("report = %+v, err = %v, calls %q", got, err, us.calls)
	}
}

// square is a zone outline between two latitudes and two longitudes.
func square(south, west, north, east float64) avalanchehistory.Outline {
	return avalanchehistory.Outline{{{{west, south}, {east, south}, {east, north}, {west, north}, {west, south}}}}
}

func TestRun_StoresTheDaysZoneMapOnce(t *testing.T) {
	canada, store := canadian(), newMemory()
	canada.outlines = map[string]avalanchehistory.Outline{"b2a1": square(51.2, -117.8, 51.4, -117.5), "no forecast": square(51.2, -117.8, 51.4, -117.5)}
	us := &fakeUS{centers: []string{"CAIC"}, zones: map[string][]avalanchehistory.Zone{"CAIC": {
		{ID: "2720", Outline: square(37.5, -108.5, 38.5, -107.5)}, {ID: "a/b", Outline: square(37.5, -108.5, 38.5, -107.5)}, {ID: "9"}}}}
	if got := run(t, canada, us, store); got.TilesStored != 5 || got.MapsFailed != 0 {
		t.Errorf("report = %+v, want 5 tiles", got)
	}
	for id, want := range map[string]string{"US_37_-108_2026-12-07": "CAIC 2720", "US_38_-109_2026-12-07": "CAIC 2720", "CA_51_-118_2026-12-07": "parks-glacier b2a1"} {
		tile := store.tiles[id]
		if len(tile.Zones) != 1 || tile.Zones[0].CenterID+" "+tile.Zones[0].ZoneID != want {
			t.Errorf("%s = %+v, want the zone %s alone", id, tile, want)
		}
	}

	// The next run that morning stores only a tile that is missing.
	delete(store.tiles, "US_37_-108_2026-12-07")
	if got := run(t, canada, us, store); got.TilesStored != 1 {
		t.Errorf("next run = %+v, want 1 tile", got)
	}
}

func TestRun_GivenAZoneMapFails_ThenTheForecastsAreStillStored(t *testing.T) {
	zones := map[string][]avalanchehistory.Zone{"A": {{ID: "1", Outline: square(37, -108, 38, -107)}}}
	records := map[string][]avalanchehistory.Record{"A": {record("A", "1", "10", "2026-12-07", at(7, 1))}}
	canada, store := canadian(), newMemory()
	canada.mapErr, store.tileErr = fmt.Errorf("%w: status 403", avalanchehistory.ErrBlocked), errors.New("firestore answered 503")
	want := avalanchehistory.Report{Stored: 2, MapsFailed: 2, Blocked: 1, CanadaFailed: true, Calls: 5}
	if got := run(t, canada, &fakeUS{centers: []string{"A"}, zones: zones, records: records}, store); got != want {
		t.Errorf("report = %+v, want %+v", got, want)
	}
}
