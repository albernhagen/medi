package snowmap

import (
	"bytes"
	"container/list"
	"sync"
)

// tileKey is a tile of one analysis. validAt is in Unix seconds.
type tileKey struct {
	tile    Tile
	validAt int64
}

// tileCache keeps pictures up to a total size, and drops the ones not asked for the longest. A new analysis
// needs no clearing: nobody asks for the old one's pictures again, so they go first.
type tileCache struct {
	mu       sync.Mutex
	maxBytes int
	bytes    int
	// order has the pictures as *keptTile, the last asked for in front.
	order *list.List
	byKey map[tileKey]*list.Element
}

type keptTile struct {
	key     tileKey
	picture []byte
}

func newTileCache(maxBytes int) *tileCache {
	return &tileCache{maxBytes: maxBytes, order: list.New(), byKey: map[tileKey]*list.Element{}}
}

func (c *tileCache) get(key tileKey) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.byKey[key]
	if !ok {
		return nil, false
	}
	c.order.MoveToFront(e)
	return e.Value.(*keptTile).picture, true
}

func (c *tileCache) put(key tileKey, picture []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.byKey[key]; ok || len(picture) > c.maxBytes {
		return
	}
	picture = bytes.Clone(picture) // without the spare room it was read into
	c.byKey[key] = c.order.PushFront(&keptTile{key, picture})
	c.bytes += len(picture)
	for c.bytes > c.maxBytes {
		oldest := c.order.Back()
		kept := c.order.Remove(oldest).(*keptTile)
		delete(c.byKey, kept.key)
		c.bytes -= len(kept.picture)
	}
}
