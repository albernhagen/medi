package main

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"

	"medi/internal/areas"
	"medi/internal/auth"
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

// denverAt is a clock at hh:mm in Denver on a winter day.
func denverAt(hour, minute int) func() time.Time {
	return func() time.Time { return time.Date(2026, 12, 30, hour+7, minute, 0, 0, time.UTC) }
}

// Every send time can be after the schedule's last run, and the history must still be collected each day.
func TestNightly_GivenEverySendTimeIsAfterTheLastRun_ThenTheDaysRunsStillCollect(t *testing.T) {
	var collected []string
	for at := 5*60 + 30; at <= 7*60+30; at += 15 {
		var ran []string
		now := denverAt(at/60, at%60)
		n := nightly{digest: stubRunner{report: digest.Report{Invited: 2, NotDue: 2}, ran: &ran}, logger: slog.New(slog.DiscardHandler),
			now: now, avalanche: func(context.Context) { collected = append(collected, now().Format("15:04")) }}
		_, _ = n.Run(context.Background())
	}
	if want := []string{"14:00", "14:15", "14:30"}; !slices.Equal(collected, want) {
		t.Errorf("collected at %v UTC, want %v", collected, want)
	}
}

func TestNightly_WhenNobodyIsDue_ThenOnlyTheRunIsRecorded(t *testing.T) {
	for name, tc := range map[string]struct {
		report digest.Report
		err    error
		steps  bool
	}{
		"everyone's time is later":                 {digest.Report{Invited: 2, NotDue: 2}, nil, false},
		"the rest have no account":                 {digest.Report{Invited: 2, NotDue: 1, NoAreas: 1}, nil, false},
		"one has today's email":                    {digest.Report{Invited: 2, NotDue: 1, AlreadySent: 1}, nil, true},
		"one waits for a forecast":                 {digest.Report{Invited: 2, NotDue: 1, Waiting: 1}, nil, true},
		"the invite list can't be read":            {digest.Report{}, errors.New("firestore answered 500"), true},
		"one person's account could not be looked": {digest.Report{Invited: 2, NotDue: 1, Failed: 1}, nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			var ran []string
			step := func(name string) func(context.Context) {
				return func(context.Context) { ran = append(ran, name) }
			}
			n := nightly{digest: stubRunner{report: tc.report, err: tc.err, ran: &ran}, logger: slog.New(slog.DiscardHandler),
				alerts: step("alerts"), water: step("water"), snowWater: step("snow water"), backfill: step("backfill"), avalanche: step("avalanche"),
				now: denverAt(5, 30), record: func(context.Context, bool) { ran = append(ran, "record") }}
			_, _ = n.Run(context.Background())
			want := []string{"digest", "record"}
			if tc.steps {
				want = []string{"digest", "alerts", "water", "snow water", "backfill", "avalanche", "record"}
			}
			if !slices.Equal(ran, want) {
				t.Errorf("ran %v, want %v", ran, want)
			}
		})
	}
}

func TestNightly_RecordsHowTheDigestEndedLastAndKeepsItsReport(t *testing.T) {
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	for name, tc := range map[string]struct {
		ctx    context.Context
		report digest.Report
		err    error
		worked bool
	}{
		"all sent":               {context.Background(), digest.Report{Invited: 2, Sent: 2}, nil, true},
		"waiting for a forecast": {context.Background(), digest.Report{Invited: 2, Waiting: 2}, nil, true},
		"one failed":             {context.Background(), digest.Report{Invited: 2, Failed: 1}, nil, false},
		"the send cap":           {context.Background(), digest.Report{Invited: 2, CapReached: true}, nil, false},
		"stopped in the middle":  {stopped, digest.Report{Invited: 2}, context.Canceled, false},
	} {
		t.Run(name, func(t *testing.T) {
			var ran []string
			n := nightly{digest: stubRunner{report: tc.report, err: tc.err, ran: &ran}, logger: slog.New(slog.DiscardHandler),
				backfill: func(context.Context) { ran = append(ran, "backfill") },
				record: func(_ context.Context, worked bool) {
					ran = append(ran, "record")
					if worked != tc.worked {
						t.Errorf("recorded worked = %v, want %v", worked, tc.worked)
					}
				}}
			got, err := n.Run(tc.ctx)
			if got != tc.report || !errors.Is(err, tc.err) || ran[len(ran)-1] != "record" {
				t.Errorf("report %+v, err %v, ran %v", got, err, ran)
			}
		})
	}
}

type stubInvites []string

func (s stubInvites) List(context.Context) ([]string, error) { return s, nil }

func (s stubInvites) Find(_ context.Context, email string) (auth.Invite, bool, error) {
	return auth.Invite{}, slices.Contains(s, email), nil
}

type stubAccounts map[string][]string

func (s stubAccounts) UserIDs(_ context.Context, email string) ([]string, error) {
	if email == "broken@example.com" {
		return nil, errors.New("auth answered 503")
	}
	return s[email], nil
}

type waterProvider struct {
	calls int
	// answers makes the data call answer with a reading for each of the last days; otherwise it fails.
	answers bool
}

func (p *waterProvider) GetWaterStations() ([]snotel.Station, error) {
	p.calls++
	return []snotel.Station{{StationTriplet: "713:CO:SNTL", NetworkCode: "SNTL", Latitude: 37.89, Longitude: -107.71, Elevation: 11000}}, nil
}

func (p *waterProvider) GetDailyDataBatch(triplets, _ []string, _, _ string) ([]snotel.StationData, error) {
	p.calls++
	if !p.answers {
		return nil, errors.New("/data answered more than 2097152 bytes")
	}
	var values []snotel.Value
	for day := 22; day <= 29; day++ {
		v := float64(day) / 2
		values = append(values, snotel.Value{Date: time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC).Format(time.DateOnly), Value: &v})
	}
	out := make([]snotel.StationData, len(triplets))
	for i, t := range triplets {
		out[i] = snotel.StationData{StationTriplet: t, Data: []snotel.ElementData{
			{StationElement: snotel.StationElement{ElementCode: snotel.PrecipitationElement}, Values: values},
		}}
	}
	return out, nil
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

func TestWaterStep_WhenOnePersonsAccountCantBeRead_ThenTheDayIsNotMarkedDone(t *testing.T) {
	store := &memoryWater{done: map[string]bool{}}
	provider := &waterProvider{answers: true}
	locate := func(lat, lon float64) (*types.ForecastPoint, error) {
		return &types.ForecastPoint{Elevation: types.NewElevationFromFeet(10800)}, nil
	}
	logger := slog.New(slog.DiscardHandler)
	now := func() time.Time { return time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC) }
	step := func(invites stubInvites, list areasList) waterStep {
		return waterStep{
			service:  measuredwater.NewService(provider, pointElevations{locate: locate}, store, logger, measuredwater.Options{Now: now}),
			runs:     store,
			invites:  invites,
			accounts: stubAccounts{"a@example.com": {"uid-a"}, "b@example.com": {"uid-b"}},
			areas:    list,
			now:      now, logger: logger,
		}
	}
	one := areasList(func(context.Context, string) ([]areas.Area, error) {
		return []areas.Area{{Latitude: 37.9, Longitude: -107.7}}, nil
	})

	// Everything else works, so only the person left out keeps the day open.
	step(stubInvites{"a@example.com", "broken@example.com"}, one).run(context.Background())
	if len(store.days) == 0 {
		t.Fatal("the areas that could be read were not recorded")
	}
	if store.done["2026-12-30"] {
		t.Fatal("the day was marked done with one person's areas left out, so they'd get no data today")
	}

	// The same when the account is found but its areas can't be listed.
	failing := areasList(func(_ context.Context, uid string) ([]areas.Area, error) {
		if uid == "uid-b" {
			return nil, errors.New("firestore answered 503")
		}
		return one(context.Background(), uid)
	})
	step(stubInvites{"a@example.com", "b@example.com"}, failing).run(context.Background())
	if store.done["2026-12-30"] {
		t.Fatal("the day was marked done with one person's areas unread")
	}

	// Once everyone can be read, the day is marked.
	step(stubInvites{"a@example.com", "b@example.com"}, one).run(context.Background())
	if !store.done["2026-12-30"] {
		t.Error("a complete run did not mark the day done")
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
