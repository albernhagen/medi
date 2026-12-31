package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"medi/internal/alerts"
	"medi/internal/areas"
	"medi/internal/digest"
	"medi/internal/providers/openmeteo"
	"medi/internal/types"
)

// savedAnswers is the store of Open-Meteo answers in memory.
type savedAnswers map[string]openmeteo.StoredAnswer

func (s savedAnswers) Get(_ context.Context, key string) (*openmeteo.StoredAnswer, error) {
	if a, ok := s[key]; ok {
		return &a, nil
	}
	return nil, nil
}

func (s savedAnswers) Put(_ context.Context, key string, a openmeteo.StoredAnswer) error {
	s[key] = a
	return nil
}

func (s savedAnswers) latest(_ context.Context, p openmeteo.RoundedPoint, since time.Time) (*openmeteo.StoredAnswer, error) {
	for key, a := range s {
		if strings.HasPrefix(key, p.ForecastKeyPrefix()) && a.FetchedAt.After(since) {
			return &a, nil
		}
	}
	return nil, nil
}

// snowStep is the step over the job's own forecast cache, for one person with these areas.
type snowStep struct {
	snowForecasts
	answers savedAnswers
	source  *rainFetcher
	log     bytes.Buffer
	time    time.Time
}

func newSnowStep(t *testing.T, limit float64, list ...areas.Area) *snowStep {
	t.Helper()
	s := &snowStep{answers: savedAnswers{}, source: &rainFetcher{}, time: elevationNow}
	logger := slog.New(slog.NewTextHandler(&s.log, nil))
	now := func() time.Time { return s.time }
	cache := openmeteo.NewCachingClient(s.source, openmeteo.NewDailyBudget(limit, now, logger), openmeteo.CacheOptions{Now: now, Store: s.answers}, logger)
	f, _ := elevationForecasts(t, cache)
	s.snowForecasts = snowForecasts{invites: stubInvites{"a@example.com"}, accounts: stubAccounts{"a@example.com": {"uid-a"}},
		areas: areasList(func(context.Context, string) ([]areas.Area, error) { return list, nil }),
		saved: s.answers.latest, point: f.point, now: now, logger: logger,
		fetch: func(p types.ForecastPoint) error {
			_, err := cache.GetForecast(p.Coordinates.Latitude, p.Coordinates.Longitude, p.Elevation.Meters, 16, "America/Denver")
			return err
		}}
	return s
}

// snowArea has its daily email off, so the emails save no forecast for it.
func snowArea(latitude float64, snow alerts.Change) areas.Area {
	off := false
	return areas.Area{Latitude: latitude, Longitude: -107.7, Alerts: alerts.Changes{alerts.Daily: {Email: &off}, alerts.Snow: snow}}
}

func TestSnowForecasts_GivenTheDailyEmailOffAndTheSnowAlertOn_ThenAForecastIsSavedForTheCheck(t *testing.T) {
	on := true
	email, phone, off := snowArea(37.9, alerts.Change{Email: &on}), snowArea(39.6, alerts.Change{Phone: &on}), snowArea(40.6, alerts.Change{})
	s := newSnowStep(t, 1500, email, email, phone, off)
	saved := func(a areas.Area) bool {
		// What the check asks for: nothing over 12 hours old.
		got, _ := s.answers.latest(context.Background(), openmeteo.RoundPoint(a.Latitude, a.Longitude), s.time.Add(-12*time.Hour))
		return got != nil
	}
	s.run(context.Background())
	if !saved(email) || !saved(phone) || saved(off) || s.source.calls != 2 {
		t.Fatalf("saved by email %v, by phone %v, with the alert off %v, in %d calls; log %s", saved(email), saved(phone), saved(off), s.source.calls, s.log.String())
	}
	s.time = s.time.Add(2 * time.Hour)
	if s.run(context.Background()); s.source.calls != 2 {
		t.Errorf("%d calls after a run later that morning, want the saved forecasts reused", s.source.calls)
	}
	s.time = s.time.Add(22 * time.Hour)
	if s.run(context.Background()); s.source.calls != 4 || !saved(email) {
		t.Errorf("%d calls after the next morning's run, want 4", s.source.calls)
	}
}

func TestSnowForecasts_GivenAFailureOrACap_ThenItIsLoggedAndNoMoreIsSpent(t *testing.T) {
	on := true
	var many []areas.Area
	for i := range maxPoints + 5 {
		many = append(many, snowArea(30+float64(i)/10, alerts.Change{Email: &on}))
	}
	for name, c := range map[string]struct {
		limit  float64
		list   []areas.Area
		change func(*snowStep)
		calls  int
		log    string
	}{
		"more points than a run reads": {1e6, many, func(*snowStep) {}, maxPoints, "failed=5"},
		"the day's total is used up":   {1, many, func(*snowStep) {}, 0, "failed=1 "},
		"a point can't be looked up": {1500, many[:2], func(s *snowStep) {
			point := s.point
			s.point = func(ctx context.Context, a digest.Area) (*types.ForecastPoint, error) {
				if a.Latitude == 30 {
					return nil, errors.New("USGS answered 503")
				}
				return point(ctx, a)
			}
		}, 1, "USGS answered 503"},
		"the invite list can't be read": {1500, many[:1], func(s *snowStep) { s.invites = make(stubInvites, digest.MaxRecipients+1) }, 0, "could not read the saved areas"},
	} {
		s := newSnowStep(t, c.limit, c.list...)
		c.change(s)
		s.run(context.Background())
		if s.source.calls != c.calls || !strings.Contains(s.log.String(), c.log) {
			t.Errorf("%s: %d calls, want %d; log %s", name, s.source.calls, c.calls, s.log.String())
		}
	}
	s := newSnowStep(t, 1500, many...)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if s.run(ctx); s.source.calls != 0 || !strings.Contains(s.log.String(), "out of time") {
		t.Errorf("a stopped run: %d calls, log %s", s.source.calls, s.log.String())
	}
}

func TestNightly_SavesTheSnowForecastsAfterTheEmailsAndBeforeTheAlertCheck(t *testing.T) {
	var ran []string
	step := func(name string) func(context.Context) {
		return func(ctx context.Context) {
			if _, ok := ctx.Deadline(); !ok {
				t.Errorf("%s has no time limit", name)
			}
			ran = append(ran, name)
		}
	}
	n := nightly{digest: stubRunner{ran: &ran}, alerts: step("alerts"), snowForecasts: step("snow forecasts"), logger: slog.New(slog.DiscardHandler)}
	if _, err := n.Run(context.Background()); err != nil || !slices.Equal(ran, []string{"digest", "snow forecasts", "alerts"}) {
		t.Errorf("ran %v, err %v", ran, err)
	}
}
