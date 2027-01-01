package weather

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"medi/internal/config"
	"medi/internal/providers/openmeteo"
)

// The glance may use a quarter of the daily Open-Meteo budget, so saved areas can't use up what the
// forecast page needs (ADR-0132). The want is a literal so that changing GlanceCapShare, or passing the
// whole budget, fails here.
func TestNewTodayService_GivenADailyBudget_WhenBuilt_ThenTheGlanceGetsAQuarterOfIt(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	now := func() time.Time { return time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC) }
	budget := openmeteo.NewDailyBudget(1000, now, logger)

	svc, err := NewTodayService(&config.Config{}, logger, budget, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	ts, ok := svc.(*todayService)
	if !ok {
		t.Fatalf("service is %T, want *todayService", svc)
	}
	client, ok := ts.fetcher.(*openmeteo.CachingClient)
	if !ok {
		t.Fatalf("fetcher is %T, want *openmeteo.CachingClient", ts.fetcher)
	}
	share := client.Budget()
	if share == budget {
		t.Fatal("the glance spends from the whole budget, want a share of it")
	}
	if got := share.Limit(); got != 250 {
		t.Errorf("glance budget limit = %v, want 250, a quarter of 1000", got)
	}
	if err := share.Spend(10); err != nil {
		t.Fatal(err)
	}
	if got := budget.Used(); got != 10 {
		t.Errorf("whole budget used = %v after the glance spent 10, want 10: the share must draw on it", got)
	}
}

// Once the glance's share is used up, a glance that would need a call is refused with the daily limit
// and makes no call, while the page's budget still has room.
func TestGetToday_GivenTheGlanceShareIsUsedUp_ThenNoCallAndTheDailyLimitWhileThePageStillHasBudget(t *testing.T) {
	body, err := json.Marshal(windowAnswer())
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	clock := func() time.Time { return todayNow }
	budget := openmeteo.NewDailyBudget(1000, clock, logger)
	share := budget.Share(250, "glance")
	// Other glances have spent the whole share today.
	if err := share.Spend(250); err != nil {
		t.Fatal(err)
	}

	host := &pageFetcher{body: body}
	glance := openmeteo.NewCachingClient(withoutConditions{host}, share, openmeteo.CacheOptions{Now: clock}, logger)
	svc := NewTodayServiceWithProviders(&fakeForecastCache{}, glance, fixedTimezone("America/Denver"), 16, logger, clock)

	if _, err := svc.GetToday(todayPoint); !errors.Is(err, openmeteo.ErrDailyLimit) {
		t.Errorf("err = %v, want the daily limit", err)
	}
	if host.calls != 0 {
		t.Errorf("glance made %d calls past its share, want 0", host.calls)
	}
	// The page's own client still spends from the rest.
	if got := budget.Used(); got != 250 {
		t.Errorf("whole budget used = %v, want 250", got)
	}
	if err := budget.Spend(9); err != nil {
		t.Errorf("the page was refused with %v of 1000 used: %v", budget.Used(), err)
	}
}

// Claude's today service spends from Claude's share and not the glance's, over the glance's own answers (ADR-0365).
func TestNewTodayServicesWithShare_GivenClaudesShare_ThenOneSetOfAnswersAndTwoBudgets(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	now := func() time.Time { return time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC) }
	budget := openmeteo.NewDailyBudget(1000, now, logger)
	claudes := budget.Share(100, "mcp")
	site, shared, err := NewTodayServicesWithShare(&config.Config{}, logger, budget, claudes, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	client := func(svc TodayService) *openmeteo.CachingClient {
		return svc.(*todayService).fetcher.(*openmeteo.CachingClient)
	}
	if client(shared).Budget() != claudes {
		t.Error("the shared service doesn't spend from the share it was given")
	}
	if got := client(site).Budget(); got == claudes || got.Limit() != 250 {
		t.Errorf("the site's service spends from a budget of %v, want its own 250", got.Limit())
	}
}
