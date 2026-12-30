package main

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"medi/internal/areas"
	"medi/internal/digest"
	"medi/internal/measuredwater"
	"medi/internal/providers/snotel"
	"medi/internal/types"
)

type stubRunner struct {
	report digest.Report
	err    error
	ran    *[]string
}

func (s stubRunner) Run(context.Context) (digest.Report, error) {
	*s.ran = append(*s.ran, "digest")
	return s.report, s.err
}

func TestNightly_RunsTheWaterStepAfterTheDigestAndKeepsItsReport(t *testing.T) {
	var ran []string
	want := digest.Report{Invited: 2, Sent: 2}
	n := nightly{digest: stubRunner{report: want, ran: &ran}, logger: slog.New(slog.DiscardHandler),
		water: func(ctx context.Context) {
			if _, ok := ctx.Deadline(); !ok {
				t.Error("the water step has no time limit")
			}
			ran = append(ran, "water")
		}}
	got, err := n.Run(context.Background())
	if err != nil || got != want || len(ran) != 2 || ran[1] != "water" {
		t.Errorf("report %+v, err %v, ran %v", got, err, ran)
	}
}

func TestNightly_SkipsTheWaterStepWhenTimeIsUp(t *testing.T) {
	var ran []string
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	n := nightly{digest: stubRunner{err: context.Canceled, ran: &ran}, logger: slog.New(slog.DiscardHandler),
		water: func(context.Context) { ran = append(ran, "water") }}
	if _, err := n.Run(ctx); !errors.Is(err, context.Canceled) || len(ran) != 1 {
		t.Errorf("err %v, ran %v", err, ran)
	}
}

type stubInvites []string

func (s stubInvites) List(context.Context) ([]string, error) { return s, nil }

type stubAccounts map[string][]string

func (s stubAccounts) UserIDs(_ context.Context, email string) ([]string, error) {
	if email == "broken@example.com" {
		return nil, errors.New("auth answered 503")
	}
	return s[email], nil
}

type waterProvider struct{ calls int }

func (p *waterProvider) GetWaterStations() ([]snotel.Station, error) {
	p.calls++
	return []snotel.Station{{StationTriplet: "713:CO:SNTL", NetworkCode: "SNTL", Latitude: 37.89, Longitude: -107.71, Elevation: 11000}}, nil
}

func (p *waterProvider) GetDailyDataBatch(triplets, _ []string, _, _ string) ([]snotel.StationData, error) {
	p.calls++
	return nil, errors.New("/data answered more than 2097152 bytes")
}

type memoryWater struct {
	days []measuredwater.Day
	done map[string]bool
}

func (m *memoryWater) Put(_ context.Context, days []measuredwater.Day) error {
	m.days = append(m.days, days...)
	return nil
}
func (m *memoryWater) Done(_ context.Context, day string) (bool, error) { return m.done[day], nil }
func (m *memoryWater) MarkDone(_ context.Context, day string) error {
	m.done[day] = true
	return nil
}

func TestWaterStep_ReadsEveryInvitedPersonsAreasAndSurvivesAFailedCall(t *testing.T) {
	store := &memoryWater{done: map[string]bool{}}
	provider := &waterProvider{}
	locate := func(lat, lon float64) (*types.ForecastPoint, error) {
		return &types.ForecastPoint{Elevation: types.NewElevationFromFeet(10800)}, nil
	}
	logger := slog.New(slog.DiscardHandler)
	now := func() time.Time { return time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC) }
	var listed []string
	w := waterStep{
		service:  measuredwater.NewService(provider, pointElevations{locate: locate}, store, logger, measuredwater.Options{Now: now}),
		runs:     store,
		invites:  stubInvites{"a@example.com", "broken@example.com", "b@example.com"},
		accounts: stubAccounts{"a@example.com": {"uid-a"}, "b@example.com": {"uid-b"}},
		areas: areasList(func(_ context.Context, uid string) ([]areas.Area, error) {
			listed = append(listed, uid)
			return []areas.Area{{Latitude: 37.9, Longitude: -107.7}}, nil
		}),
		now: now, logger: logger,
	}
	w.run(context.Background())
	if len(listed) != 2 || provider.calls != 2 {
		t.Errorf("listed %v, AWDB calls %d", listed, provider.calls)
	}
	// The data call failed: nothing is stored and the day is not marked done, so the next run tries again.
	if len(store.days) != 0 || store.done["2026-12-30"] {
		t.Errorf("days %v, done %v", store.days, store.done)
	}
}

func TestRun_RefusesABadAWDBCap(t *testing.T) {
	for _, v := range []string{"0", "51"} {
		code := run([]string{"-project", "demo-medi", "-awdb-cap", v}, localEnv, discard{}, discard{}, func(settings) (runner, error) {
			t.Fatal("built a service with a bad -awdb-cap")
			return nil, nil
		})
		if code != 2 {
			t.Errorf("-awdb-cap %s: code %d, want 2", v, code)
		}
	}
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }
