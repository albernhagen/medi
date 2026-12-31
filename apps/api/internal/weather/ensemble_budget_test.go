package weather

import (
	"log/slog"
	"testing"
	"time"

	"medi/internal/config"
	"medi/internal/providers/openmeteo"
)

// The ensemble may use half of the daily Open-Meteo budget, so the forecast always keeps the other half
// (ADR-0048, ADR-0052). The want is a literal so that changing EnsembleCapShare, or passing the whole budget,
// fails here.
func TestNewProbabilityService_GivenADailyBudget_WhenBuilt_ThenTheEnsembleGetsHalfOfIt(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC) }
	budget := openmeteo.NewDailyBudget(1000, now, slog.New(slog.DiscardHandler))

	svc := NewProbabilityService(&config.Config{}, slog.New(slog.DiscardHandler), budget, &stubForecastSource{}, nil, nil)

	ps, ok := svc.(*probabilityService)
	if !ok {
		t.Fatalf("service is %T, want *probabilityService", svc)
	}
	client, ok := ps.provider.(*openmeteo.EnsembleCachingClient)
	if !ok {
		t.Fatalf("provider is %T, want *openmeteo.EnsembleCachingClient", ps.provider)
	}
	share := client.Budget()
	if share == budget {
		t.Fatal("ensemble spends from the whole budget, want a share of it")
	}
	if got := share.Limit(); got != 500 {
		t.Errorf("ensemble budget limit = %v, want 500, half of 1000", got)
	}
	if err := share.Spend(10); err != nil {
		t.Fatal(err)
	}
	if got := budget.Used(); got != 10 {
		t.Errorf("forecast budget used = %v after the ensemble spent 10, want 10: the share must draw on it", got)
	}
}
