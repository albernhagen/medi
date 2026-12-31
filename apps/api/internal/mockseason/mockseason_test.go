package mockseason

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/avalanchehistory"
	"medi/internal/forecastcheck"
	"medi/internal/history"
	"medi/internal/summary/summarytest"
)

// memory keeps what Seed stores, by ID.
type memory struct {
	mu      sync.Mutex
	records map[string]avalanchehistory.Record
	tiles   map[string]avalanchehistory.MapTile
	err     error
}

func (m *memory) Stored(context.Context, []string) (map[string]bool, error) { return nil, m.err }

func (m *memory) Create(_ context.Context, r avalanchehistory.Record) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, there := m.records[r.ID()]
	if !there {
		m.records[r.ID()] = r
	}
	return !there, m.err
}

func (m *memory) StoredTiles(_ context.Context, ids []string) (map[string]bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]bool{}
	for _, id := range ids {
		if _, there := m.tiles[id]; there {
			out[id] = true
		}
	}
	return out, m.err
}

func (m *memory) CreateTiles(_ context.Context, tiles []avalanchehistory.MapTile) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, tile := range tiles {
		if _, there := m.tiles[tile.ID()]; there {
			return errors.New("a commit that names a stored tile stores nothing")
		}
		m.tiles[tile.ID()] = tile
	}
	return m.err
}

type forecasts struct {
	mu      sync.Mutex
	records map[string]forecastcheck.Record
}

func (*forecasts) Put(context.Context, forecastcheck.Record) error {
	return errors.New("Put replaces what is there")
}

func (f *forecasts) Create(_ context.Context, r forecastcheck.Record) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := r.TimeZone + r.IssueDate
	_, there := f.records[id]
	if !there {
		f.records[id] = r
	}
	return !there, nil
}

type stored struct {
	avalanches *memory
	forecasts  *forecasts
	summaries  *summarytest.Store
}

func empty() stored {
	return stored{&memory{records: map[string]avalanchehistory.Record{}, tiles: map[string]avalanchehistory.MapTile{}},
		&forecasts{records: map[string]forecastcheck.Record{}}, &summarytest.Store{}}
}

func (s stored) stores() Stores { return Stores{s.avalanches, s.forecasts, s.summaries} }

// noon is a time at which both areas are on this date.
func noon(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 20, 0, 0, 0, time.UTC)
}

func TestTwoStartsStoreTheSameHistory(t *testing.T) {
	first, second := empty(), empty()
	// Hours apart on one day.
	for s, now := range map[*stored]time.Time{&first: noon(2026, 12, 31), &second: noon(2026, 12, 31).Add(5 * time.Hour)} {
		if err := Seed(t.Context(), s.stores(), now); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(first.avalanches.records, second.avalanches.records) || !reflect.DeepEqual(first.avalanches.tiles, second.avalanches.tiles) ||
		!reflect.DeepEqual(first.forecasts.records, second.forecasts.records) || !reflect.DeepEqual(first.summaries, second.summaries) {
		t.Error("the second start stored something else")
	}
	// October 1 to December 31, and 3 of those days with no avalanche record.
	if got := []int{len(first.avalanches.tiles), len(first.forecasts.records), len(first.avalanches.records)}; !reflect.DeepEqual(got, []int{2 * 92, 2 * 92, 2 * 89}) {
		t.Errorf("tiles, forecasts and avalanche records: %v", got)
	}
}

func TestASecondRunAddsTheNewDaysAndChangesNothing(t *testing.T) {
	s := empty()
	if err := Seed(t.Context(), s.stores(), noon(2026, 12, 30)); err != nil {
		t.Fatal(err)
	}
	// The page made a summary of its own since.
	rogers := Areas[1]
	own := rogers.summary(noon(2026, 12, 30).Truncate(24 * time.Hour))
	own.Conditions.Summary = "The page's own."
	if err := s.summaries.PutDated(t.Context(), rogers.point(), own); err != nil {
		t.Fatal(err)
	}
	before, tiles := maps.Clone(s.avalanches.records), len(s.avalanches.tiles)
	if err := Seed(t.Context(), s.stores(), noon(2026, 12, 31)); err != nil {
		t.Fatal(err)
	}
	for id, r := range before {
		if !reflect.DeepEqual(s.avalanches.records[id], r) {
			t.Errorf("%s changed", id)
		}
	}
	if len(s.avalanches.records) != len(before)+2 || len(s.avalanches.tiles) != tiles+2 {
		t.Errorf("%d records after %d, %d tiles after %d", len(s.avalanches.records), len(before), len(s.avalanches.tiles), tiles)
	}
	if got, found, err := s.summaries.GetDated(t.Context(), own.ShareKey, own.Date); err != nil || !found || got.Conditions.Summary != "The page's own." {
		t.Errorf("the page's summary is now %+v, %v, %v", got, found, err)
	}
}

func TestGivenAStoreThatFails_ThenTheErrorSaysWhatAndWhere(t *testing.T) {
	s := empty()
	s.avalanches.err = errors.New("firestore answered 503")
	err := Seed(t.Context(), s.stores(), noon(2026, 12, 31))
	if err == nil || !strings.Contains(err.Error(), "avalanche forecasts of Rogers Pass: firestore answered 503") {
		t.Errorf("err = %v", err)
	}
}

func TestTheDaysEndWithTheLastForecastThatIsOut(t *testing.T) {
	for name, tc := range map[string]struct {
		now         time.Time
		first, last string
	}{
		"before 04:00 in Denver":      {time.Date(2026, 12, 31, 10, 59, 0, 0, time.UTC), "2026-10-01", "2026-12-30"},
		"at 04:00 in Denver":          {time.Date(2026, 12, 31, 11, 0, 0, 0, time.UTC), "2026-10-01", "2026-12-31"},
		"the next autumn":             {noon(2027, 10, 5), "2026-10-01", "2027-10-05"},
		"the longest":                 {noon(2027, 12, 23), "2026-10-01", "2027-12-23"},
		"once the new story is whole": {noon(2027, 12, 24), "2027-10-01", "2027-12-24"},
	} {
		days, err := Areas[0].days(tc.now)
		if err != nil {
			t.Fatal(err)
		}
		if first, last := days[0].Format(time.DateOnly), days[len(days)-1].Format(time.DateOnly); first != tc.first || last != tc.last || len(days) > 450 {
			t.Errorf("%s: %s to %s, %d days; want %s to %s", name, first, last, len(days), tc.first, tc.last)
		}
	}
}

// On any day of a year, the stored season holds everything the view must be tested with.
func TestTheSeasonHoldsItsWholeStoryOnAnyDay(t *testing.T) {
	for now := noon(2026, 12, 31); now.Before(noon(2028, 1, 10)); now = now.AddDate(0, 0, 1) {
		for _, a := range Areas {
			days, err := a.days(now)
			if err != nil {
				t.Fatal(err)
			}
			var high, gone, early, dry, longestDry, slab, slabGone int
			for _, day := range days {
				if dry++; Water(a.Latitude, a.Longitude, day) > 0 {
					dry = 0
				}
				longestDry = max(longestDry, dry)
				if missing(day) {
					gone++
					continue
				}
				r := a.avalanche(day)
				d := history.Day{Date: r.ValidDay, Avalanche: &history.Avalanches{Record: r, Today: &r.Danger[0]}}
				if d.Avalanche.Highest() == 4 {
					high++
				}
				if r.Danger[0].Upper.Given == "earlyseason" {
					early++
				}
				listed := false
				for _, p := range r.Problems {
					listed = listed || p.Name == "Persistent Slab"
				}
				if listed {
					slab++
				} else if slab > 0 && seasonDay(day) >= stormFrom {
					slabGone++
				}
			}
			if high < 3 || gone < 3 || longestDry < 24 || slab < 14 || slabGone != 0 || (early >= 43) != (a.country == "CA") {
				t.Fatalf("%s on %s: %d days at High, %d missing, %d early-season, %d dry, persistent slab on %d and gone on %d",
					a.Name, now.Format(time.DateOnly), high, gone, early, longestDry, slab, slabGone)
			}
		}
	}
}

func TestEveryRecordIsOneTheJobsCouldHaveStored(t *testing.T) {
	for _, a := range Areas {
		days, err := a.days(noon(2026, 12, 31))
		if err != nil {
			t.Fatal(err)
		}
		for _, day := range days {
			tile := a.tile(day)
			if tile.ID() != avalanchehistory.TileID(a.country, a.Latitude, a.Longitude, day.Format(time.DateOnly)) {
				t.Fatalf("%s: tile %s", a.Name, tile.ID())
			}
			for _, p := range tile.Zones[0].Outline[0][0] {
				if p[0] < float64(tile.West) || p[0] > float64(tile.West+1) || p[1] < float64(tile.South) || p[1] > float64(tile.South+1) {
					t.Fatalf("%s: the zone reaches out of its tile at %v", a.Name, p)
				}
			}
			// The words shown to people say they are made up.
			r, c := a.avalanche(day), a.summary(day).Conditions
			if !strings.Contains(r.BottomLine, "Made-up") || !strings.Contains(c.Summary, "Made-up") || !strings.Contains(r.ZoneName, "made up") {
				t.Fatalf("%q, %q, %q", r.BottomLine, c.Summary, r.ZoneName)
			}
			f := a.forecast(day)
			if len(f.Models) != 8 {
				t.Fatalf("%d models", len(f.Models))
			}
			for id, m := range f.Models {
				if today := m.Today; today.WindMph == nil || today.WindFromDeg == nil || today.LowF == nil || *today.HighF <= *today.LowF || m.Snow[0] > 0 && *today.RainIn > 0 {
					t.Fatalf("%s %s: %+v", f.IssueDate, id, today)
				}
			}
		}
	}
}
