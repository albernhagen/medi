// Package avalanchelogtest is the contract every avalanchelog.Store keeps. Each store's own tests run it.
package avalanchelogtest

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"medi/internal/avalanchelog"
)

// Report is a full record with every field set, dated date.
func Report(source, id, date string) avalanchelog.Report {
	caught, killed := 2, 0
	return avalanchelog.Report{
		Source: source, SourceID: id, URL: "https://example.invalid/" + id, Date: date,
		SubmittedAt: time.Date(2026, 12, 24, 23, 10, 0, 123000000, time.UTC),
		Latitude:    51.3, Longitude: -117.52,
		Title: "Tree skiing", Region: "Selkirks", Text: "Line one\nLine \"two\" <b>",
		Activities: []string{"skiing"}, Instability: []string{}, SawAvalanche: true,
		Caught: &caught, Killed: &killed,
		Avalanches: []avalanchelog.Avalanche{
			{Size: 2.5, RelativeSize: "R2", Trigger: avalanchelog.TriggerPerson, Type: "slab", Aspects: []string{"W", "NW"},
				Band: avalanchelog.BandAbove, Problem: "storm_slab",
				Given: avalanchelog.Given{Size: "2.5", Aspect: "W, NW", Band: "alpine", Trigger: "skier", Problem: "stormSlab"}},
			{Trigger: avalanchelog.TriggerUnknown, Aspects: []string{}},
		},
	}
}

// RunStore checks one store. newStore returns an empty one.
func RunStore(t *testing.T, newStore func(t *testing.T) avalanchelog.Store) {
	ctx := context.Background()
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

	t.Run("state is zero, then what was saved", func(t *testing.T) {
		store := newStore(t)
		if got, err := store.State(ctx, "avcan"); err != nil || got != (avalanchelog.State{}) {
			t.Fatalf("new store's state = %+v, %v", got, err)
		}
		want := avalanchelog.State{CollectedAt: now, TriedAt: now.Add(time.Second), LeaseUntil: now.Add(time.Minute), BackfilledTo: "2024-01-01",
			GapFrom: "2026-05-01", GapTo: "2026-06-01", Revision: 7}
		if err := store.SaveState(ctx, "avcan", want); err != nil {
			t.Fatal(err)
		}
		if got, err := store.State(ctx, "avcan"); err != nil || got != want {
			t.Errorf("state = %+v, %v; want %+v", got, err, want)
		}
		if got, err := store.State(ctx, "other"); err != nil || got != (avalanchelog.State{}) {
			t.Errorf("another source's state = %+v, %v", got, err)
		}
	})

	t.Run("one caller gets the turn", func(t *testing.T) {
		store := newStore(t)
		if err := store.SaveState(ctx, "avcan", avalanchelog.State{BackfilledTo: "2024-01-01"}); err != nil {
			t.Fatal(err)
		}
		free := func(s avalanchelog.State) bool { return !now.Before(s.LeaseUntil) }
		until := now.Add(time.Minute)
		want := avalanchelog.State{TriedAt: now, LeaseUntil: until, BackfilledTo: "2024-01-01"}
		for i, wantMine := range []bool{true, false} {
			got, mine, err := store.Claim(ctx, "avcan", now, until, free)
			if err != nil || mine != wantMine || got != want {
				t.Errorf("claim %d = %+v, %v, %v; want %+v, %v", i+1, got, mine, err, want, wantMine)
			}
		}
	})

	t.Run("reports come back whole, by source and day, newest first", func(t *testing.T) {
		store := newStore(t)
		removed := Report("avcan", "removed", "2026-12-20")
		removed.RemovedAt = now
		if err := store.Put(ctx, []avalanchelog.Report{
			Report("avcan", "before", "2026-12-18"), Report("avcan", "first", "2026-12-19"), removed,
			Report("avcan", "last", "2026-12-26"), Report("avcan", "after", "2026-12-27"), Report("other", "x", "2026-12-20"),
		}); err != nil {
			t.Fatal(err)
		}
		got, err := store.Reports(ctx, "avcan", "2026-12-19", "2026-12-26")
		if err != nil {
			t.Fatal(err)
		}
		same(t, got, []avalanchelog.Report{Report("avcan", "last", "2026-12-26"), removed, Report("avcan", "first", "2026-12-19")})
	})

	t.Run("put replaces the whole record", func(t *testing.T) {
		store := newStore(t)
		old := Report("avcan", "a", "2026-12-20")
		old.RemovedAt = now
		moved := Report("avcan", "a", "2026-12-21")
		moved.Caught, moved.Avalanches = nil, []avalanchelog.Avalanche{}
		for _, r := range []avalanchelog.Report{old, moved} {
			if err := store.Put(ctx, []avalanchelog.Report{r}); err != nil {
				t.Fatal(err)
			}
		}
		got, err := store.Reports(ctx, "avcan", "2026-12-01", "2026-12-31")
		if err != nil {
			t.Fatal(err)
		}
		same(t, got, []avalanchelog.Report{moved})
	})

	t.Run("many reports", func(t *testing.T) {
		store := newStore(t)
		var all []avalanchelog.Report
		for i := range 320 {
			all = append(all, Report("avcan", fmt.Sprintf("id-%03d", i), fmt.Sprintf("2026-12-%02d", 1+i%5)))
		}
		if err := store.Put(ctx, all); err != nil {
			t.Fatal(err)
		}
		got, err := store.Reports(ctx, "avcan", "2026-12-01", "2026-12-31")
		if err != nil {
			t.Fatal(err)
		}
		ids := map[string]bool{}
		for i, r := range got {
			ids[r.SourceID] = true
			if i > 0 && r.Date > got[i-1].Date {
				t.Fatalf("report %d is newer than the one before it", i)
			}
		}
		if len(got) != len(all) || len(ids) != len(all) {
			t.Errorf("got %d reports with %d ids, want %d", len(got), len(ids), len(all))
		}
	})
}

func same(t *testing.T, got, want []avalanchelog.Report) {
	t.Helper()
	g, _ := json.MarshalIndent(got, "", " ")
	w, _ := json.MarshalIndent(want, "", " ")
	if string(g) != string(w) {
		t.Errorf("reports = %s\nwant %s", g, w)
	}
}
