// Package ttlcache is a small in-memory cache for answers from other services.
package ttlcache

import (
	"errors"
	"sync"
	"time"
)

// Cache keeps values in memory, with a fixed size cap. Each entry has its
// own expiry time. When the cache is full, expired entries are removed first,
// then the entry that expires soonest. Load also remembers failures, and makes one
// call for callers that ask for the same key together.
type Cache[V any] struct {
	mu         sync.Mutex
	maxEntries int
	entries    map[string]entry[V]
	inflight   map[string]*flight[V]
}

type entry[V any] struct {
	value     V
	err       error
	expiresAt time.Time
}

// flight is a fetch in progress. value and err are set before done is closed.
type flight[V any] struct {
	done  chan struct{}
	value V
	err   error
}

// New returns a cache that holds at most maxEntries values.
func New[V any](maxEntries int) *Cache[V] {
	if maxEntries < 1 {
		maxEntries = 1
	}
	return &Cache[V]{maxEntries: maxEntries, entries: make(map[string]entry[V]), inflight: make(map[string]*flight[V])}
}

// Load returns the stored value or failure for key. When there is none, it calls fetch
// once, however many callers are waiting, and stores the result for the time ttl gives.
func (c *Cache[V]) Load(key string, now time.Time, fetch func() (V, error), ttl func(V, error) time.Duration) (V, error) {
	c.mu.Lock()
	if e, ok := c.entries[key]; ok && now.Before(e.expiresAt) {
		c.mu.Unlock()
		return e.value, e.err
	}
	if f, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		<-f.done
		return f.value, f.err
	}
	// The error stays set if fetch panics, so waiters never get an empty value with no error.
	f := &flight[V]{done: make(chan struct{}), err: errors.New("the fetch did not finish")}
	c.inflight[key] = f
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		delete(c.inflight, key)
		c.mu.Unlock()
		close(f.done)
	}()
	f.value, f.err = fetch()
	c.put(key, entry[V]{value: f.value, err: f.err, expiresAt: now.Add(ttl(f.value, f.err))}, now)
	return f.value, f.err
}

// Get returns the stored value for key, and false when there is none or it is a failure. It never fetches.
func (c *Cache[V]) Get(key string, now time.Time) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.entries[key]; ok && e.err == nil && now.Before(e.expiresAt) {
		return e.value, true
	}
	var none V
	return none, false
}

// put stores e until it expires. An entry that has already expired is not stored.
func (c *Cache[V]) put(key string, e entry[V], now time.Time) {
	if !now.Before(e.expiresAt) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.entries[key]; !exists && len(c.entries) >= c.maxEntries {
		c.evict(now)
	}
	c.entries[key] = e
}

// evict makes room for one entry. The caller holds the lock.
func (c *Cache[V]) evict(now time.Time) {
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
