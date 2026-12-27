package anthropic

import (
	"fmt"
	"sync"
	"time"

	"medi/internal/summary"
)

// dailyBudget counts requests per UTC day and refuses one that would pass the cap. The count lives in
// memory, so it starts at zero when the process starts, and each instance has its own (R-MEDI-181).
type dailyBudget struct {
	limit int
	now   func() time.Time

	mu   sync.Mutex
	day  time.Time // midnight UTC that starts the day being counted
	used int
}

// spend records one request before it is sent. Past the cap it records nothing and returns
// summary.ErrLimitReached.
func (b *dailyBudget) spend() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if today := b.now().UTC().Truncate(24 * time.Hour); !today.Equal(b.day) {
		b.day, b.used = today, 0
	}
	if b.used >= b.limit {
		return fmt.Errorf("%w: %d requests sent today; starts again at %s",
			summary.ErrLimitReached, b.used, b.day.AddDate(0, 0, 1).Format(time.RFC3339))
	}
	b.used++
	return nil
}
