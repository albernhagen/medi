// Package ratelimit counts requests per key in fixed windows, in memory. It is correct only for
// one API instance, which is how Cloud Run is set (max instances 1, MEDI-199).
package ratelimit

import (
	"sync"
	"time"
)

// Window is how long one count lasts.
const Window = time.Minute

type entry struct {
	count   int
	resetAt time.Time
}

// Limiter allows at most limit requests per key in each window.
type Limiter struct {
	limit int
	now   func() time.Time

	mu        sync.Mutex
	entries   map[string]*entry
	lastSweep time.Time
}

// New returns a Limiter. now is the clock; nil means time.Now.
func New(limit int, now func() time.Time) *Limiter {
	if now == nil {
		now = time.Now
	}
	return &Limiter{limit: limit, now: now, entries: map[string]*entry{}, lastSweep: now()}
}

// Allow counts one request for key. When the key is over its limit it returns false and how long
// until its window resets.
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweep(now)

	e, ok := l.entries[key]
	if !ok || !now.Before(e.resetAt) {
		e = &entry{resetAt: now.Add(Window)}
		l.entries[key] = e
	}
	if e.count >= l.limit {
		return false, e.resetAt.Sub(now)
	}
	e.count++
	return true, 0
}

// sweep drops every entry whose window has ended, at most once a window, so memory holds only
// users seen in the last two windows. The caller holds l.mu.
func (l *Limiter) sweep(now time.Time) {
	if now.Sub(l.lastSweep) < Window {
		return
	}
	for k, e := range l.entries {
		if !now.Before(e.resetAt) {
			delete(l.entries, k)
		}
	}
	l.lastSweep = now
}

// Len returns how many keys are held, for tests.
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.entries)
}
