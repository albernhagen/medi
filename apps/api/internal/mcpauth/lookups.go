package mcpauth

import (
	"crypto/sha256"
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
	// byToken is keyed by a token's hash, never the token. Not by GrantID: its kind would give one string a share
	// as an access token, another as a refresh token and a third as a code.
	byToken map[[sha256.Size]byte]int
}

// take counts one lookup of the token with this hash, or returns ErrTokenBusy or ErrBusy when it may not be made.
func (l *lookupLimit) take(hash [sha256.Size]byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now := l.now(); !now.Before(l.resetAt) {
		l.resetAt, l.total, l.byToken = now.Add(time.Minute), 0, map[[sha256.Size]byte]int{}
	}
	switch {
	case l.byToken[hash] >= MaxLookupsPerTokenPerMinute:
		return ErrTokenBusy
	case l.total >= MaxLookupsPerMinute:
		return ErrBusy
	}
	l.total++
	l.byToken[hash]++
	return nil
}
