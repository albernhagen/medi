package savedday

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"medi/internal/avalanche"
	"medi/internal/avalanchehistory"
)

// fakeStore has zone maps by day and records by zone and day.
type fakeStore struct {
	tiles   map[string]string // day to the zone that holds the point
	records map[string][]avalanchehistory.Record
	err     error
	calls   int
}

func (s *fakeStore) Tiles(_ context.Context, country string, latitude, longitude float64, from, _ string) ([]avalanchehistory.MapTile, error) {
	s.calls++
	zone, ok := s.tiles[from]
	if s.err != nil || !ok {
		return nil, s.err
	}
	square := avalanchehistory.Outline{{{{-106.9, 39.1}, {-106.1, 39.1}, {-106.1, 39.9}, {-106.9, 39.9}}}}
	return []avalanchehistory.MapTile{{Country: country, South: 39, West: -107, Day: from,
		Zones: []avalanchehistory.MapZone{{CenterID: "CAIC", ZoneID: zone, Outline: square}}}}, nil
}

// fakePublished is what the sources list, and the calls made for it.
type fakePublished struct {
	records []avalanchehistory.Record
	err     error
	calls   int
	before  time.Time
}

func (p *fakePublished) Issues(_ context.Context, _, _ string, _, before time.Time) ([]avalanchehistory.Record, error) {
	p.calls++
	p.before = before
	return p.records, p.err
}

// replaced is when Colorado published the forecast for tomorrow.
var replaced = time.Date(2026, 12, 31, 23, 30, 0, 0, time.UTC)

func (s *fakeStore) ZoneDays(_ context.Context, _, _, zoneID, from, _ string) ([]avalanchehistory.Record, error) {
	s.calls++
	return s.records[zoneID+" "+from], nil
}

var denver = func() *time.Location {
	loc, err := time.LoadLocation("America/Denver")
	if err != nil {
		panic(err)
	}
	return loc
}()

func at(day, hour, minute int) time.Time {
	return time.Date(2026, 12, day, hour, minute, 0, 0, denver)
}

// record is a forecast for a first day and the day after, with one level for each.
func record(first int, issued, until time.Time, level, next int) avalanchehistory.Record {
	day := func(n, level int) avalanchehistory.DangerDay {
		b := avalanchehistory.Band{Level: level, Given: "x"}
		return avalanchehistory.DangerDay{Date: at(n, 0, 0).Format(time.DateOnly), Upper: b, Middle: b, Lower: b}
	}
	return avalanchehistory.Record{ValidDay: at(first, 0, 0).Format(time.DateOnly), IssuedAt: issued, ValidUntil: until,
		Danger: []avalanchehistory.DangerDay{day(first, level), day(first+1, next)}}
}

func TestDangerOn_GivenSavedForecasts_ThenTheLastOneInForceThatDay(t *testing.T) {
	// Colorado's for the 31st, issued at 16:30 the day before.
	colorado := record(31, at(30, 16, 30), at(31, 16, 30), 3, 2)
	update := record(31, at(31, 9, 0), at(31, 16, 30), 4, 2)
	for _, tc := range []struct {
		name  string
		store fakeStore
		want  avalanche.DangerLevel
		until time.Time
	}{
		{"Colorado's for today", fakeStore{tiles: map[string]string{"2026-12-31": "2747"}, records: map[string][]avalanchehistory.Record{"2747 2026-12-31": {colorado}}}, 3, at(31, 16, 30)},
		{"an update that day", fakeStore{tiles: map[string]string{"2026-12-31": "2747"}, records: map[string][]avalanchehistory.Record{"2747 2026-12-31": {update, colorado}}}, 4, at(31, 16, 30)},
		// This morning the point was in zone 2750; 2747 has another area's danger.
		{"zones regrouped since", fakeStore{tiles: map[string]string{"2026-12-31": "2750", "2026-12-30": "2747"},
			records: map[string][]avalanchehistory.Record{"2747 2026-12-31": {update}, "2750 2026-12-31": {colorado}}}, 3, at(31, 16, 30)},
		{"yesterday's, in force until this morning", fakeStore{tiles: map[string]string{"2026-12-30": "2747"},
			records: map[string][]avalanchehistory.Record{"2747 2026-12-30": {record(30, at(30, 7, 0), at(31, 7, 0), 1, 2)}}}, 2, at(31, 7, 0)},
		{"yesterday's outlook, which ended yesterday", fakeStore{tiles: map[string]string{"2026-12-30": "2747"},
			records: map[string][]avalanchehistory.Record{"2747 2026-12-30": {record(30, at(29, 16, 30), at(30, 16, 30), 1, 2)}}}, 0, time.Time{}},
		{"no zone map", fakeStore{records: map[string][]avalanchehistory.Record{"2747 2026-12-31": {colorado}}}, 0, time.Time{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := New(&tc.store, &fakePublished{}, func() time.Time { return at(31, 18, 15) }).DangerOn("US", 39.5, -106.5, at(31, 0, 0), replaced)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == 0 {
				if got != nil {
					t.Fatalf("got %+v, want none", got)
				}
				return
			}
			if got == nil || got.Danger.Upper != tc.want || got.Danger.Lower != tc.want || got.Danger.Date != "2026-12-31" || !got.ExpiresAt.Equal(tc.until) {
				t.Errorf("got %+v, want %v until %v", got, tc.want, tc.until)
			}
		})
	}
}

func TestDangerOn_GivenTheSamePointAgain_ThenOneReadUntilItIsStale(t *testing.T) {
	now := at(31, 18, 15)
	store := &fakeStore{err: errors.New("firestore down")}
	r := New(store, &fakePublished{}, func() time.Time { return now })
	askTwice := func() (failed int) {
		for range 2 {
			if _, err := r.DangerOn("US", 39.5, -106.5, at(31, 0, 0), replaced); err != nil {
				failed++
			}
		}
		return failed
	}
	if failed := askTwice(); failed != 2 || store.calls != 1 {
		t.Fatalf("%d errors from %d reads of a failing store, want 2 from 1", failed, store.calls)
	}
	now, store.err = now.Add(failedTTL), nil
	store.tiles = map[string]string{"2026-12-31": "2747"}
	store.records = map[string][]avalanchehistory.Record{"2747 2026-12-31": {record(31, at(30, 16, 30), at(31, 16, 30), 3, 2)}}
	if failed := askTwice(); failed != 0 || store.calls != 3 {
		t.Errorf("%d errors, %d reads; want the map and the forecast read once more", failed, store.calls)
	}
}

func TestDangerOn_GivenTheDailyCapIsUsedUp_ThenAnErrorAndNoReadUntilTheNextDay(t *testing.T) {
	now := at(31, 16, 45)
	store := &fakeStore{}
	r := New(store, &fakePublished{}, func() time.Time { return now })
	r.countDay, r.count = now.UTC().Format(time.DateOnly), DailyCap
	if _, err := r.DangerOn("US", 39.5, -106.5, at(31, 0, 0), replaced); !errors.Is(err, errDailyCap) || store.calls != 0 {
		t.Errorf("err = %v after %d reads, want the cap and none", err, store.calls)
	}
	now = at(31, 17, 0)
	if _, err := r.DangerOn("US", 39.5, -106.5, at(31, 0, 0), replaced); err != nil || store.calls == 0 {
		t.Errorf("the next UTC day: %v after %d reads", err, store.calls)
	}
}

// The morning's runs saved Colorado's 3 for today. At 10:00 CAIC raised today to 4, which only its own list has.
func TestDangerOn_GivenAnUpdateNoRunSaved_ThenTheUpdateAndNotTheSavedRating(t *testing.T) {
	morning := record(31, at(30, 16, 30), at(31, 16, 30), 3, 2)
	update := record(31, at(31, 10, 0), at(31, 16, 30), 4, 2)
	// A listed record names its zone. The forecast that replaced today's is listed too.
	next := record(31, replaced, at(31, 16, 30).AddDate(0, 0, 1), 1, 1)
	other := record(31, at(31, 11, 0), at(31, 16, 30), 5, 5)
	morning.ZoneID, update.ZoneID, next.ZoneID, other.ZoneID = "2747", "2747", "2747", "2750"
	for _, tc := range []struct {
		name   string
		saved  []avalanchehistory.Record
		listed []avalanchehistory.Record
		want   avalanche.DangerLevel
	}{
		{"an update", []avalanchehistory.Record{morning}, []avalanchehistory.Record{morning, update, next, other}, 4},
		{"none saved", nil, []avalanchehistory.Record{update, next}, 4},
		{"no longer listed", []avalanchehistory.Record{morning}, []avalanchehistory.Record{next}, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{tiles: map[string]string{"2026-12-31": "2747"}, records: map[string][]avalanchehistory.Record{"2747 2026-12-31": tc.saved}}
			published := &fakePublished{records: tc.listed}
			r := New(store, published, func() time.Time { return at(31, 18, 15) })
			got, err := r.DangerOn("US", 39.5, -106.5, at(31, 0, 0), replaced)
			if err != nil || got == nil || got.Danger.Upper != tc.want {
				t.Fatalf("got %+v, %v; want %v", got, err, tc.want)
			}
			// Another point of the same center shares the call.
			if _, err := r.DangerOn("US", 39.6, -106.6, at(31, 0, 0), replaced); err != nil || published.calls != 1 || !published.before.Equal(replaced) {
				t.Errorf("%v after %d calls before %v, want one before %v", err, published.calls, published.before, replaced)
			}
		})
	}
}

func TestDangerOn_GivenTheSourceCannotBeAsked_ThenAnErrorAndNotTheSavedRating(t *testing.T) {
	store := &fakeStore{tiles: map[string]string{"2026-12-31": "2747"},
		records: map[string][]avalanchehistory.Record{"2747 2026-12-31": {record(31, at(30, 16, 30), at(31, 16, 30), 3, 2)}}}
	for _, tc := range []struct {
		err   error
		calls int // once failedTTL has passed, and for another publish time
	}{{errors.New("avalanche.org down"), 3}, {avalanchehistory.ErrBlocked, 1}} {
		now := at(31, 18, 15)
		published := &fakePublished{err: tc.err}
		r := New(store, published, func() time.Time { return now })
		for range 2 {
			if got, err := r.DangerOn("US", 39.5, -106.5, at(31, 0, 0), replaced); got != nil || !errors.Is(err, tc.err) {
				t.Errorf("got %+v, %v; want %v", got, err, tc.err)
			}
			now = now.Add(failedTTL)
		}
		// A block holds for another center and another publish time too, as a second point's forecast has.
		if got, err := r.DangerOn("US", 39.6, -106.6, at(31, 0, 0), replaced.Add(time.Hour)); got != nil || !errors.Is(err, tc.err) {
			t.Errorf("another publish time: got %+v, %v; want %v", got, err, tc.err)
		}
		if published.calls != tc.calls {
			t.Errorf("%v: %d calls, want %d", tc.err, published.calls, tc.calls)
		}
	}
	published := &fakePublished{}
	now := at(31, 18, 15)
	r := New(store, published, func() time.Time { return now })
	r.countDay, r.listed = now.UTC().Format(time.DateOnly), ListCap
	if _, err := r.DangerOn("US", 39.5, -106.5, at(31, 0, 0), replaced); !errors.Is(err, errListCap) || published.calls != 0 {
		t.Errorf("err = %v after %d calls, want the cap and none", err, published.calls)
	}
}

func TestDangerOn_GivenASourceThatRefusedACall_ThenOnlyItIsLeftAloneForAnHour(t *testing.T) {
	tile := map[string]string{"2026-12-31": "2747"}
	now := at(31, 16, 45)
	published := &fakePublished{err: avalanchehistory.ErrBlocked}
	r := New(&fakeStore{tiles: tile}, published, func() time.Time { return now })
	ask := func(country string, before time.Time) error {
		_, err := r.DangerOn(country, 39.5, -106.5, at(31, 0, 0), before)
		return err
	}
	if err := ask("US", replaced); !errors.Is(err, avalanchehistory.ErrBlocked) || published.calls != 1 {
		t.Fatalf("%v after %d calls, want a block after 1", err, published.calls)
	}
	published.err = nil
	now = now.Add(blockedFor - time.Second)
	if err := ask("US", replaced.Add(time.Minute)); !errors.Is(err, avalanchehistory.ErrBlocked) || published.calls != 1 {
		t.Errorf("within the hour: %v after %d calls, want a block and no call", err, published.calls)
	}
	if err := ask("CA", replaced); err != nil || published.calls != 2 {
		t.Errorf("the other source: %v after %d calls, want it asked", err, published.calls)
	}
	// The refusals given within the hour don't make it longer.
	now = now.Add(failedTTL)
	if err := ask("US", replaced.Add(time.Minute)); err != nil || published.calls != 3 {
		t.Errorf("after the hour: %v after %d calls, want it asked", err, published.calls)
	}
}

// inForce answers as Avalanche Canada does: with the forecast in force a minute before a time. A forecast is
// replaced by the next one issued.
type inForce struct {
	issued []avalanchehistory.Record // oldest first
	asked  []string
}

func (p *inForce) Issues(_ context.Context, _, _ string, _, before time.Time) ([]avalanchehistory.Record, error) {
	p.asked = append(p.asked, before.In(denver).Format("02 15:04"))
	when := before.Add(-time.Minute)
	var out []avalanchehistory.Record
	for _, r := range p.issued {
		if !r.IssuedAt.After(when) {
			out = nil
			if r.ValidUntil.After(when) {
				out = []avalanchehistory.Record{r}
			}
		}
	}
	return out, nil
}

// The morning's runs saved 3 for today; a later update raised it to 4.
func TestDangerOn_GivenCanada_ThenTheForecastThatWasInForceBeforeTheEveningOnes(t *testing.T) {
	zoned := func(r avalanchehistory.Record) avalanchehistory.Record {
		r.ZoneID = "sea-to-sky"
		return r
	}
	morning := zoned(record(31, at(30, 16, 0), at(31, 16, 0), 3, 2))
	update := zoned(record(31, at(31, 10, 0), at(31, 16, 0), 4, 2))
	evening := func(hour, minute int) avalanchehistory.Record {
		return zoned(record(32, at(31, hour, minute), at(32, 16, 0), 1, 1))
	}
	other := record(31, at(31, 11, 0), at(31, 16, 0), 5, 5)
	other.ZoneID = "another"
	saved := []avalanchehistory.Record{morning}
	for _, tc := range []struct {
		name   string
		saved  []avalanchehistory.Record
		issued []avalanchehistory.Record
		before time.Time
		want   avalanche.DangerLevel
		asked  []string
	}{
		{"replaced as it ended", saved, []avalanchehistory.Record{morning, update, evening(16, 0)}, at(31, 16, 0), 4, []string{"31 16:00"}},
		{"tomorrow's ten minutes late", saved, []avalanchehistory.Record{morning, update, evening(16, 10)}, at(31, 16, 10), 4, []string{"31 16:10", "31 16:00"}},
		{"tomorrow's reissued", saved, []avalanchehistory.Record{morning, update, evening(16, 0), evening(17, 30)}, at(31, 17, 30), 4, []string{"31 17:30", "31 16:00"}},
		{"late and reissued", saved, []avalanchehistory.Record{morning, update, evening(16, 10), evening(17, 30)}, at(31, 17, 30), 4, []string{"31 17:30", "31 16:10", "31 16:00"}},
		{"reissued again and again", saved, []avalanchehistory.Record{morning, evening(16, 0), evening(17, 0), evening(18, 0), evening(19, 0), evening(20, 0)}, at(31, 20, 0), 0,
			[]string{"31 20:00", "31 19:00", "31 18:00", "31 17:00"}},
		{"the source has none for the zone", saved, []avalanchehistory.Record{other}, at(31, 16, 10), 0, []string{"31 16:10", "31 16:00"}},
		{"none saved and a gap", nil, []avalanchehistory.Record{update}, at(31, 16, 10), 0, []string{"31 16:10"}},
		{"nothing for today since midnight", saved, []avalanchehistory.Record{zoned(record(32, at(30, 20, 0), at(32, 16, 0), 1, 1))}, at(31, 16, 10), 0, []string{"31 16:10"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{tiles: map[string]string{"2026-12-31": "sea-to-sky"}, records: map[string][]avalanchehistory.Record{"sea-to-sky 2026-12-31": tc.saved}}
			published := &inForce{issued: tc.issued}
			got, err := New(store, published, func() time.Time { return at(31, 21, 0) }).DangerOn("CA", 39.5, -106.5, at(31, 0, 0), tc.before)
			if err != nil || (got != nil) != (tc.want != 0) || got != nil && got.Danger.Upper != tc.want {
				t.Errorf("got %+v, %v; want %v", got, err, tc.want)
			}
			if !slices.Equal(published.asked, tc.asked) {
				t.Errorf("asked before %q, want %q", published.asked, tc.asked)
			}
		})
	}
}
