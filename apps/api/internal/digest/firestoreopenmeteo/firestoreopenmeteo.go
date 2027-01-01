// Package firestoreopenmeteo is the adapter for openmeteo.SharedTotal (MEDI-204, ADR-0103,
// ADR-0115): each UTC day is one Firestore document {collection}/{YYYY-MM-DD}, whose integer field
// count is the weighted Open-Meteo calls spent that day. The digest command counts in
// digestOpenMeteoCalls (New), the API in apiOpenMeteoCalls (NewAPI), and the digest's backfill share
// in backfillOpenMeteoCalls as well (NewBackfill, MEDI-356), Claude's share of the API's in
// mcpOpenMeteoCalls as well (NewMCP, MEDI-832), and the benchmark command in
// benchmarkOpenMeteoCalls (NewBenchmark, MEDI-367). Each process starts at zero in
// memory; this total makes the cap a daily one across digest runs and API restarts. It reuses
// firestoresends' transaction, so two processes at once can't both pass the cap. firestore.rules
// deny these collections to every client.
package firestoreopenmeteo

import (
	"context"
	"errors"
	"fmt"
	"math"

	"medi/internal/digest"
	"medi/internal/digest/firestoresends"
	"medi/internal/firestorerest"
	"medi/internal/providers/openmeteo"
)

const (
	// Collection holds the digest's documents, one per UTC day.
	Collection = "digestOpenMeteoCalls"
	// APICollection holds the API's documents, one per UTC day.
	APICollection = "apiOpenMeteoCalls"
	// BackfillCollection holds the digest's backfill share's documents, one per UTC day (MEDI-356). They
	// count the same calls as Collection, so the share holds across the morning's runs.
	BackfillCollection = "backfillOpenMeteoCalls"
	// MCPCollection holds the documents of Claude's share, one per UTC day (MEDI-832). They count the same calls
	// as APICollection, so the share holds across API restarts and instances.
	MCPCollection = "mcpOpenMeteoCalls"
	// BenchmarkCollection holds the benchmark command's documents, one per UTC day (MEDI-367).
	BenchmarkCollection = "benchmarkOpenMeteoCalls"
)

// Total keeps one process kind's daily Open-Meteo calls in Firestore.
type Total struct {
	counter *firestoresends.Counter
	name    string // whose calls, for errors
	// closes makes the first refused call end the day: it fills the total to the limit, so a smaller call
	// later that day is refused too.
	closes bool
}

var _ openmeteo.SharedTotal = (*Total)(nil)

// New returns the digest's Total over a Firestore client.
func New(client *firestorerest.Client) *Total {
	return &Total{counter: firestoresends.NewIn(client, Collection), name: "digest"}
}

// NewAPI returns the API's Total over a Firestore client.
func NewAPI(client *firestorerest.Client) *Total {
	return &Total{counter: firestoresends.NewIn(client, APICollection), name: "API"}
}

// NewBackfill returns the Total of the digest's backfill share over a Firestore client.
func NewBackfill(client *firestorerest.Client) *Total {
	return &Total{counter: firestoresends.NewIn(client, BackfillCollection), name: "backfill"}
}

// NewMCP returns the Total of Claude's share of the API's calls over a Firestore client.
func NewMCP(client *firestorerest.Client) *Total {
	return &Total{counter: firestoresends.NewIn(client, MCPCollection), name: "Claude share"}
}

// NewBenchmark returns the benchmark command's Total over a Firestore client. Its first refused call ends
// the day for every later run (MEDI-367).
func NewBenchmark(client *firestorerest.Client) *Total {
	return &Total{counter: firestoresends.NewIn(client, BenchmarkCollection), name: "benchmark", closes: true}
}

// Spend adds cost, rounded up to whole calls, to day's total if it stays within limit. Past the limit
// it returns an error wrapping openmeteo.ErrDailyLimit.
func (t *Total) Spend(ctx context.Context, day string, cost, limit float64) error {
	n := int(math.Ceil(cost))
	if n < 1 {
		n = 1
	}
	count, err := t.counter.Add(ctx, day, n, int(limit))
	if errors.Is(err, digest.ErrDailyLimit) {
		if left := int(limit) - count; t.closes && left > 0 {
			if _, closeErr := t.counter.Add(ctx, day, left, int(limit)); closeErr != nil {
				return fmt.Errorf("%w; the %s's day could not be closed: %w", openmeteo.ErrDailyLimit, t.name, closeErr)
			}
		}
		return fmt.Errorf("%w: the %s's %v weighted calls for %s are used up", openmeteo.ErrDailyLimit, t.name, limit, day)
	}
	return err
}
