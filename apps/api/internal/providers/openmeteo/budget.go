package openmeteo

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"
)

// DefaultDailyCap is the weighted calls Medi allows itself per UTC day, under the free tier's 10,000.
const DefaultDailyCap = 8000

// ErrDailyLimit matches every DailyLimitError: errors.Is(err, openmeteo.ErrDailyLimit) tells a capped
// call apart from a failed one.
var ErrDailyLimit = errors.New("open-meteo daily limit reached")

// DailyLimitError means Medi made no Open-Meteo call because the day's weighted calls are used up.
type DailyLimitError struct {
	// ResetAt is the next midnight UTC, when calls start again.
	ResetAt time.Time
	// Refused is true when Open-Meteo itself answered with its daily-limit 429, false when Medi's own
	// cap stopped the call.
	Refused bool
}

func (e *DailyLimitError) Error() string {
	reason := "Medi's daily cap is used up"
	if e.Refused {
		reason = "Open-Meteo refused with its daily limit"
	}
	return fmt.Sprintf("%s: %s; calls start again at %s", ErrDailyLimit, reason, e.ResetAt.Format(time.RFC3339))
}

// Is lets errors.Is(err, ErrDailyLimit) match.
func (e *DailyLimitError) Is(target error) bool { return target == ErrDailyLimit }

// RequestCost is the weighted call count Open-Meteo charges for one request, rounded up where its
// pricing page is unclear (ADR-0048):
//
//	ceil( max(1, variables × models / 10) × ceil(days / 14) )
//
// The page says more than 10 variables or more than 2 weeks count as several calls. It does not say how
// models count, so each model's variables are counted as separate variables, and every started 2-week
// block counts in full.
func RequestCost(variables, models, days int) float64 {
	if models < 1 {
		models = 1
	}
	variableWeight := math.Max(1, float64(variables*models)/10)
	dayWeight := math.Max(1, math.Ceil(float64(days)/14))
	return math.Ceil(variableWeight * dayWeight)
}

// DailyBudget counts weighted Open-Meteo calls per UTC day and refuses a call that would pass the cap.
// One budget is shared by every client that calls Open-Meteo (forecast now, ensembles later), because
// they all draw on the same free-tier limit. The count lives in memory and starts at zero when the
// process starts (ADR-0048).
type DailyBudget struct {
	limit  float64
	now    func() time.Time
	logger *slog.Logger

	mu      sync.Mutex
	day     time.Time // midnight UTC that starts the day being counted
	used    float64
	refused bool // Open-Meteo answered with its daily-limit 429 today
}

// NewDailyBudget returns a budget of limit weighted calls per UTC day. now is the clock; nil means time.Now.
func NewDailyBudget(limit float64, now func() time.Time, logger *slog.Logger) *DailyBudget {
	if now == nil {
		now = time.Now
	}
	return &DailyBudget{limit: limit, now: now, logger: logger.With("component", "openmeteo-budget")}
}

// Spend records cost weighted calls before a call is made. It returns a *DailyLimitError, and records
// nothing, when the call would pass the cap or Open-Meteo has refused today.
func (b *DailyBudget) Spend(cost float64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rollover()
	if b.refused {
		return b.limitError(true)
	}
	if b.used+cost > b.limit {
		b.logger.Warn("open-meteo daily cap reached, call not made",
			"weighted_calls_today", b.used, "cost", cost, "daily_cap", b.limit)
		return b.limitError(false)
	}
	b.used += cost
	b.logger.Info("open-meteo weighted calls used today",
		"weighted_calls_today", b.used, "cost", cost, "daily_cap", b.limit)
	return nil
}

// Refused records Open-Meteo's daily-limit 429: no call is allowed until the next midnight UTC. It
// returns the error to hand to callers.
func (b *DailyBudget) Refused() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rollover()
	b.refused = true
	b.logger.Warn("open-meteo refused with its daily limit; no calls until midnight UTC",
		"weighted_calls_today", b.used, "daily_cap", b.limit)
	return b.limitError(true)
}

// Used returns the weighted calls counted so far today.
func (b *DailyBudget) Used() float64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rollover()
	return b.used
}

// rollover starts the count again when the UTC day has changed. The caller holds mu.
func (b *DailyBudget) rollover() {
	now := b.now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if !today.Equal(b.day) {
		b.day = today
		b.used = 0
		b.refused = false
	}
}

func (b *DailyBudget) limitError(refused bool) *DailyLimitError {
	return &DailyLimitError{ResetAt: b.day.AddDate(0, 0, 1), Refused: refused}
}
