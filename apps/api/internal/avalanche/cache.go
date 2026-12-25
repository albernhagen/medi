package avalanche

import (
	"sync"
	"time"
)

// ttlCache is a small in-memory cache with a fixed size cap. Each entry has its
// own expiry time. When the cache is full, expired entries are removed first,
// then the entry that expires soonest.
type ttlCache[V any] struct {
	mu         sync.Mutex
	maxEntries int
	entries    map[string]cacheEntry[V]
}

type cacheEntry[V any] struct {
	value     V
	expiresAt time.Time
}

func newTTLCache[V any](maxEntries int) *ttlCache[V] {
	if maxEntries < 1 {
		maxEntries = 1
	}
	return &ttlCache[V]{maxEntries: maxEntries, entries: make(map[string]cacheEntry[V])}
}

// get returns the value for key if it has not expired at now.
func (c *ttlCache[V]) get(key string, now time.Time) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok || !now.Before(e.expiresAt) {
		var zero V
		return zero, false
	}
	return e.value, true
}

// set stores value until expiresAt. A value that has already expired is not stored.
func (c *ttlCache[V]) set(key string, value V, expiresAt, now time.Time) {
	if !now.Before(expiresAt) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.entries[key]; !exists && len(c.entries) >= c.maxEntries {
		c.evict(now)
	}
	c.entries[key] = cacheEntry[V]{value: value, expiresAt: expiresAt}
}

// evict makes room for one entry. The caller holds the lock.
func (c *ttlCache[V]) evict(now time.Time) {
	for k, e := range c.entries {
		if !now.Before(e.expiresAt) {
			delete(c.entries, k)
		}
	}
	if len(c.entries) < c.maxEntries {
		return
	}
	var soonestKey string
	var soonest time.Time
	for k, e := range c.entries {
		if soonestKey == "" || e.expiresAt.Before(soonest) {
			soonestKey, soonest = k, e.expiresAt
		}
	}
	delete(c.entries, soonestKey)
}
