package avalanche

import (
	"errors"
	"sync"
	"time"
)

// ttlCache is a small in-memory cache with a fixed size cap. Each entry has its
// own expiry time. When the cache is full, expired entries are removed first,
// then the entry that expires soonest. load also remembers failures, and makes one
// call for callers that ask for the same key together.
type ttlCache[V any] struct {
	mu         sync.Mutex
	maxEntries int
	entries    map[string]cacheEntry[V]
	inflight   map[string]*flight[V]
}

type cacheEntry[V any] struct {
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

func newTTLCache[V any](maxEntries int) *ttlCache[V] {
	if maxEntries < 1 {
		maxEntries = 1
	}
	return &ttlCache[V]{maxEntries: maxEntries, entries: make(map[string]cacheEntry[V]), inflight: make(map[string]*flight[V])}
}

// load returns the stored value or failure for key. When there is none, it calls fetch
// once, however many callers are waiting, and stores the result for the time ttl gives.
func (c *ttlCache[V]) load(key string, now time.Time, fetch func() (V, error), ttl func(V, error) time.Duration) (V, error) {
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
	c.put(key, cacheEntry[V]{value: f.value, err: f.err, expiresAt: now.Add(ttl(f.value, f.err))}, now)
	return f.value, f.err
}

// put stores entry until it expires. An entry that has already expired is not stored.
func (c *ttlCache[V]) put(key string, entry cacheEntry[V], now time.Time) {
	if !now.Before(entry.expiresAt) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.entries[key]; !exists && len(c.entries) >= c.maxEntries {
		c.evict(now)
	}
	c.entries[key] = entry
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
