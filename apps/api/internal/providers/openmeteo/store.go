package openmeteo

import (
	"context"
	"time"
)

// StoredAnswer is one Open-Meteo answer as a Store keeps it: the response body unchanged, and when
// Medi fetched it.
type StoredAnswer struct {
	Body      []byte
	FetchedAt time.Time
}

// Store keeps Open-Meteo answers where every process sees them: the API after a restart, and the digest
// job (ADR-0115). The caching clients read it after their memory and before Open-Meteo, and write every
// new answer to it. key is the whole request, from cacheKey.storeKey; an adapter must not read one
// answer under another key.
type Store interface {
	// Get returns the answer saved under key, or nil and no error when there is none.
	Get(ctx context.Context, key string) (*StoredAnswer, error)
	// Put saves answer under key, replacing any older one.
	Put(ctx context.Context, key string, answer StoredAnswer) error
}

const (
	// StoreReadTimeout bounds one Store.Get, and StoreWriteTimeout one Store.Put. Together they are the
	// most a slow or broken store adds to a forecast: 2 seconds.
	StoreReadTimeout  = time.Second
	StoreWriteTimeout = time.Second
)
