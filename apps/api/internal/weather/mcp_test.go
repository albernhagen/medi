package weather

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"medi/internal/providers/openmeteo"
)

type stubTotal struct{ spent, limit float64 }

func (s *stubTotal) Spend(_ context.Context, _ string, cost, limit float64) error {
	s.spent, s.limit = s.spent+cost, limit
	return nil
}

// The want is a literal so that changing MCPCapShare fails here.
func TestMCPShare_GivenTheAPIsBudget_ThenAQuarterOfItThatTheBudgetAndTheTotalBothCount(t *testing.T) {
	budget := openmeteo.NewDailyBudget(8000, func() time.Time { return todayNow }, slog.New(slog.DiscardHandler))
	total := &stubTotal{}
	share := MCPShare(budget, total)
	if share.Limit() != 2000 {
		t.Errorf("limit = %v, want 2000 of 8000", share.Limit())
	}
	if err := share.Spend(2000); err != nil {
		t.Fatal(err)
	}
	if budget.Used() != 2000 || total.spent != 2000 || total.limit != 2000 {
		t.Errorf("the API's budget counted %v and the total %+v, want 2000 each", budget.Used(), total)
	}
	if err := share.Spend(1); !errors.Is(err, openmeteo.ErrDailyLimit) {
		t.Errorf("past the share: %v, want the daily limit", err)
	}
	if err := budget.Spend(6000); err != nil {
		t.Errorf("the pages: %v, want the other 6000", err)
	}
}
