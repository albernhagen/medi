package mcpauth

import (
	"sync"
	"time"
)

// lookupLimit counts one process's lookups by the minute: MaxLookupsPerMinute in all, of which one token may
// have MaxLookupsPerTokenPerMinute. Both counts are of the same minute, so one token can never take them all.
// A refused lookup is not counted, so it holds at most MaxLookupsPerMinute tokens.
type lookupLimit struct {
	now func() time.Time

	mu      sync.Mutex
	resetAt time.Time
	total   int
	// byToken is keyed by GrantID: a token's kind and hash, never the token.
	byToken map[string]int
}

// take counts one lookup of the grant, or returns ErrTokenBusy or ErrBusy when it may not be made.
func (l *lookupLimit) take(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now := l.now(); !now.Before(l.resetAt) {
		l.resetAt, l.total, l.byToken = now.Add(time.Minute), 0, map[string]int{}
	}
	switch {
	case l.byToken[id] >= MaxLookupsPerTokenPerMinute:
		return ErrTokenBusy
	case l.total >= MaxLookupsPerMinute:
		return ErrBusy
	}
	l.total++
	l.byToken[id]++
	return nil
}
