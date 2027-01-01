package main

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"medi/internal/areas"
	"medi/internal/digest"
	"medi/internal/digest/backfill"
	"medi/internal/providers/openmeteo"
	"medi/internal/types"
)

func TestNightly_RunsTheBackfillAfterTheWaterStepWithItsOwnTimeLimit(t *testing.T) {
	var ran []string
	n := nightly{digest: stubRunner{report: digest.Report{Invited: 1, Sent: 1}, ran: &ran}, logger: slog.New(slog.DiscardHandler),
		water: func(context.Context) { ran = append(ran, "water") },
		backfill: func(ctx context.Context) {
			if _, ok := ctx.Deadline(); !ok {
				t.Error("the backfill step has no time limit")
			}
			ran = append(ran, "backfill")
		}}
	if _, err := n.Run(context.Background()); err != nil || len(ran) != 3 || ran[2] != "backfill" {
		t.Errorf("err %v, ran %v", err, ran)
	}
}

func TestNightly_SkipsTheBackfillWhenTimeIsUp(t *testing.T) {
	var ran []string
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	n := nightly{digest: stubRunner{err: context.Canceled, ran: &ran}, logger: slog.New(slog.DiscardHandler),
		backfill: func(context.Context) { ran = append(ran, "backfill") }}
	if _, err := n.Run(ctx); !errors.Is(err, context.Canceled) || len(ran) != 1 {
		t.Errorf("err %v, ran %v", err, ran)
	}
}

// backfillOpenMeteo stands in for Open-Meteo's previous runs API.
type backfillOpenMeteo struct{ calls int }

func (b *backfillOpenMeteo) GetBackfillRuns(_, _, _ float64, _, end string) (*openmeteo.PreviousRuns, error) {
	b.calls++
	// 24 hours of water on the last day asked for, so the point has a whole day to store.
	day, err := time.Parse(time.DateOnly, end)
	if err != nil {
		return nil, err
	}
	runs := &openmeteo.PreviousRuns{Values: map[string]map[int][]*float64{"gfs_seamless": {1: nil}}}
	for i := range 24 {
		runs.Times = append(runs.Times, day.Add(time.Duration(i)*time.Hour))
		v := 0.01
		runs.Values["gfs_seamless"][1] = append(runs.Values["gfs_seamless"][1], &v)
	}
	return runs, nil
}

type memoryHistories map[string]bool

func (m memoryHistories) Has(_ context.Context, key string) (bool, error) { return m[key], nil }
func (m memoryHistories) Save(_ context.Context, h backfill.History) error {
	m[h.Key] = true
	return nil
}

func TestBackfillStep_GivenTheShareRunsOut_ThenItStopsTheBackfillOnlyAndResumesTheNextDay(t *testing.T) {
	day := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
	clock := func() time.Time { return day }
	logger := slog.New(slog.DiscardHandler)
	digestBudget := openmeteo.NewDailyBudget(openmeteo.DigestDailyCap, clock, logger)
	// A share that fits two backfill requests a day.
	share := digestBudget.Share(2*openmeteo.BackfillRequestCost(backfill.SpanDays)+1, "backfill")
	upstream := &backfillOpenMeteo{}
	client := openmeteo.NewBudgetedBackfillRunsClient(upstream, share)
	locate := func(lat, lon float64) (*types.ForecastPoint, error) {
		return &types.ForecastPoint{Elevation: types.NewElevationFromMeters(3000)}, nil
	}
	histories := memoryHistories{}
	step := backfillStep{
		service:  backfill.NewService(backfillRuns{client: client}, pointMeters{locate: locate}, histories, logger),
		invites:  stubInvites{"a@example.com", "b@example.com"},
		accounts: stubAccounts{"a@example.com": {"uid-a"}, "b@example.com": {"uid-b"}},
		areas: areasList(func(_ context.Context, uid string) ([]areas.Area, error) {
			if uid == "uid-a" {
				return []areas.Area{{Latitude: 37.9, Longitude: -107.7}, {Latitude: 39.05, Longitude: -108.07}}, nil
			}
			return []areas.Area{{Latitude: 40.1, Longitude: -105.5}, {Latitude: 37.9, Longitude: -107.7}}, nil
		}),
		now: clock, logger: logger,
	}

	step.run(context.Background())
	if upstream.calls != 2 || len(histories) != 2 {
		t.Fatalf("first day: calls %d, histories %v", upstream.calls, histories)
	}
	// The forecasts still have the rest of the digest's budget.
	if err := digestBudget.Spend(openmeteo.DigestDailyCap - 2*openmeteo.BackfillRequestCost(backfill.SpanDays) - 1); err != nil {
		t.Errorf("the forecasts' calls were refused after the backfill: %v", err)
	}

	day = day.AddDate(0, 0, 1)
	step.run(context.Background())
	if upstream.calls != 3 || len(histories) != 3 {
		t.Errorf("next day: calls %d, histories %v; want only the point left", upstream.calls, histories)
	}
	step.run(context.Background())
	if upstream.calls != 3 {
		t.Errorf("a finished point was fetched again: calls %d", upstream.calls)
	}
}

type failingBackfill struct{ err error }

func (f failingBackfill) GetBackfillRuns(float64, float64, float64, string, string) (*openmeteo.PreviousRuns, error) {
	return nil, f.err
}

func TestBackfillRuns_GivenOpenMeteosDailyLimit_ThenItIsTheBudgetUsedUp(t *testing.T) {
	limit := &openmeteo.DailyLimitError{Refused: true}
	if _, err := (backfillRuns{client: failingBackfill{err: limit}}).Fetch(context.Background(), 0, 0, 0, "", ""); !errors.Is(err, backfill.ErrBudgetUsedUp) {
		t.Errorf("err = %v, want backfill.ErrBudgetUsedUp", err)
	}
	other := errors.New("502")
	if _, err := (backfillRuns{client: failingBackfill{err: other}}).Fetch(context.Background(), 0, 0, 0, "", ""); errors.Is(err, backfill.ErrBudgetUsedUp) || !errors.Is(err, other) {
		t.Errorf("err = %v, want the 502", err)
	}
}

// TestBackfill_OnlyTheDigestJobCallsIt keeps the backfill out of every page: only this command builds the
// budgeted backfill client or uses the backfill service, and the API never does.
func TestBackfill_OnlyTheDigestJobCallsIt(t *testing.T) {
	allowed := map[string]bool{
		"cmd/digest/backfill.go":                                 true,
		"internal/providers/openmeteo/previous_runs.go":          true,
		"internal/digest/firestorebackfill/firestorebackfill.go": true,
	}
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, "internal/digest/backfill/") || allowed[rel] {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, use := range []string{"GetBackfillRuns", "BudgetedBackfillRunsClient", `"medi/internal/digest/backfill"`} {
			if strings.Contains(string(body), use) {
				t.Errorf("%s uses %s; only the digest job may run the backfill", rel, use)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
