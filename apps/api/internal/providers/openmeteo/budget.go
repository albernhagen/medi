package openmeteo

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"
)

// DefaultDailyCap is the weighted calls Medi allows itself per UTC day, under the free tier's 10,000.
const DefaultDailyCap = 8000

// DigestDailyCap is the most weighted calls all digest runs may spend in a UTC day, about 15 a point when no
// saved answer is fresh (ADR-0115). The total is kept in Firestore (internal/digest/firestoreopenmeteo,
// MEDI-204), so the morning's runs share it; with the API's 8,000 a day it stays under the free tier's 10,000.
const DigestDailyCap = 1500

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

// RequestCost is the weighted call count Open-Meteo charges for one request (ADR-0115):
//
//	max(1, variables × models / 10) × max(1, days / 14)
//
// with no rounding. It matches the X-RateLimit-Cost header Open-Meteo sent on 2026-12-29: 25 variables,
// 5 models and 16 days cost 14.29; 14 days cost 12.5; 10 variables, 8 models and 14 days cost 8.0. An
// ensemble counts every member as a model: 4 variables and 103 members cost 41.2 for 7 days and for 14.
func RequestCost(variables, models, days int) float64 {
	if models < 1 {
		models = 1
	}
	variableWeight := math.Max(1, float64(variables*models)/10)
	dayWeight := math.Max(1, float64(days)/14)
	return variableWeight * dayWeight
}

// SharedTotalTimeout bounds one read and write of a SharedTotal, retries included.
const SharedTotalTimeout = 5 * time.Second

// SharedTotal keeps a budget's weighted calls for a UTC day where every process sees them, so a cap
// holds across runs and processes (MEDI-204). The digest job and the API each use one, in their own
// Firestore collections (ADR-0115).
type SharedTotal interface {
	// Spend adds cost to day's total (YYYY-MM-DD, UTC) if the total stays within limit. Past the limit
	// it returns an error wrapping ErrDailyLimit; any other error means the total could not be read
	// or written.
	Spend(ctx context.Context, day string, cost, limit float64) error
}

// DailyBudget counts weighted Open-Meteo calls per UTC day and refuses a call that would pass the cap.
// One budget is shared by every client that calls Open-Meteo (the forecast and the ensemble), because
// they all draw on the same free-tier limit. The count lives in memory and starts at zero when the
// process starts, unless WithSharedTotal keeps it in Firestore too (ADR-0048, ADR-0115).
type DailyBudget struct {
	limit  float64
	now    func() time.Time
	logger *slog.Logger
	parent *DailyBudget // set on a share: every call is spent from it too
	within *DailyBudget // set by AlsoWithin: every call is counted against its limit too
	shared SharedTotal  // set by WithSharedTotal: every call is spent from it too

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

// Share returns a budget that may spend at most limit of b's calls a day, so its callers can't use up what
// b's other callers need. Every call it allows is spent from b as well, and Open-Meteo's daily-limit 429
// stops both. name says whose share it is in the log.
func (b *DailyBudget) Share(limit float64, name string) *DailyBudget {
	return &DailyBudget{limit: limit, now: b.now, logger: b.logger.With("share", name), parent: b}
}

// AlsoWithin returns a budget that spends from b and also counts every call against other's limit, so these
// calls and other's own stay within it together. It is for two shares of one budget: other's parent is not
// charged, because b already spends from it. other's count is the one it keeps in memory.
func (b *DailyBudget) AlsoWithin(other *DailyBudget) *DailyBudget {
	return &DailyBudget{limit: b.limit, now: b.now, logger: b.logger.With("also_within_limit", other.limit), parent: b, within: other}
}

// WithSharedTotal makes b also spend every call from total, with b's limit, and refuse the call when
// total is at the limit or can't be read or written (fail closed). Call it before b is used. It
// returns b.
func (b *DailyBudget) WithSharedTotal(total SharedTotal) *DailyBudget {
	b.shared = total
	return b
}

// Limit returns the weighted calls allowed per UTC day.
func (b *DailyBudget) Limit() float64 { return b.limit }

// Spend records cost weighted calls before a call is made. It returns a *DailyLimitError, and records
// nothing, when the call would pass the cap or Open-Meteo has refused today.
//
// The cost is reserved first and given back when the shared total, the parent or the within budget refuses it, so mu is
// never held across a network call: a slow shared total delays only the call that waits for it, and calls
// made together still can't pass the cap.
func (b *DailyBudget) Spend(cost float64) error {
	day, err := b.reserve(cost)
	if err != nil {
		return err
	}
	if b.shared != nil {
		err = b.spendShared(day, cost)
	}
	if err == nil && b.parent != nil {
		err = b.spendParent(cost)
	}
	if err != nil {
		b.release(day, cost)
		return err
	}
	b.logger.Info("open-meteo weighted calls used today",
		"weighted_calls_today", b.Used(), "cost", cost, "daily_cap", b.limit)
	return nil
}

// spendParent spends cost from the parent, and counts it in the within budget when there is one. That count is
// taken first, because it can be given back and the parent's shared total can't.
func (b *DailyBudget) spendParent(cost float64) error {
	if b.within == nil {
		return b.parent.Spend(cost)
	}
	day, err := b.within.reserve(cost)
	if err != nil {
		return err
	}
	if err := b.parent.Spend(cost); err != nil {
		b.within.release(day, cost)
		return err
	}
	return nil
}

// reserve counts cost against today and returns the day it was counted on, or refuses it.
func (b *DailyBudget) reserve(cost float64) (time.Time, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rollover()
	if b.refused {
		return b.day, b.limitError(true)
	}
	if b.used+cost > b.limit {
		b.logger.Warn("open-meteo daily cap reached, call not made",
			"weighted_calls_today", b.used, "cost", cost, "daily_cap", b.limit)
		return b.day, b.limitError(false)
	}
	b.used += cost
	return b.day, nil
}

// release gives back a cost reserved on day. A new day has already started again at zero.
func (b *DailyBudget) release(day time.Time, cost float64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rollover()
	if b.day.Equal(day) {
		b.used = max(0, b.used-cost)
	}
}

// spendShared spends cost from the shared total for day. The caller must not hold mu.
func (b *DailyBudget) spendShared(day time.Time, cost float64) error {
	ctx, cancel := context.WithTimeout(context.Background(), SharedTotalTimeout)
	defer cancel()
	err := b.shared.Spend(ctx, day.Format(time.DateOnly), cost, b.limit)
	switch {
	case errors.Is(err, ErrDailyLimit):
		b.logger.Warn("open-meteo shared daily cap reached, call not made", "cost", cost, "daily_cap", b.limit)
		return &DailyLimitError{ResetAt: day.AddDate(0, 0, 1)}
	case err != nil:
		b.logger.Warn("open-meteo shared daily count could not be read or written, call not made", "error", err)
		return fmt.Errorf("open-meteo: the shared daily count could not be read or written, so no call was made: %w", err)
	}
	return nil
}

// Refused records Open-Meteo's daily-limit 429: no call is allowed until the next midnight UTC. It
// returns the error to hand to callers.
func (b *DailyBudget) Refused() error {
	if b.parent != nil {
		return b.parent.Refused()
	}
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
