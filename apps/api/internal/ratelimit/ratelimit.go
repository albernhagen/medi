// Package ratelimit counts requests per key in fixed windows, in memory. Each API instance counts on
// its own and allows its share of the limit (PerInstance), so the limit holds across instances with no
// shared storage (MEDI-278, ADR-0140).
package ratelimit

import (
	"sync"
	"time"
)

// Window is how long one count lasts, unless NewWindow sets another.
const Window = time.Minute

type entry struct {
	count   int
	resetAt time.Time
}

// PerInstance returns how many requests one instance allows per window so that maxInstances
// instances together allow at most limit: limit divided by maxInstances, rounded down, and never
// below 1. A maxInstances below 1 counts as 1.
func PerInstance(limit, maxInstances int) int {
	if maxInstances < 1 {
		maxInstances = 1
	}
	return max(1, limit/maxInstances)
}

// Limiter allows at most limit requests per key in each window.
type Limiter struct {
	limit  int
	window time.Duration
	now    func() time.Time

	mu        sync.Mutex
	entries   map[string]*entry
	lastSweep time.Time
}

// New returns a Limiter. now is the clock; nil means time.Now.
func New(limit int, now func() time.Time) *Limiter { return NewWindow(limit, Window, now) }

// NewWindow is New with counts that last window instead of Window.
func NewWindow(limit int, window time.Duration, now func() time.Time) *Limiter {
	if now == nil {
		now = time.Now
	}
	return &Limiter{limit: limit, window: window, now: now, entries: map[string]*entry{}, lastSweep: now()}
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
		e = &entry{resetAt: now.Add(l.window)}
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
	if now.Sub(l.lastSweep) < l.window {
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
