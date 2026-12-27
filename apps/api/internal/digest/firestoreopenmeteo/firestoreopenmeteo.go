// Package firestoreopenmeteo is the adapter for openmeteo.SharedTotal that the digest command uses
// (MEDI-204, ADR-0103): each UTC day is the Firestore document digestOpenMeteoCalls/{YYYY-MM-DD},
// whose integer field count is the weighted Open-Meteo calls every digest run spent that day. The
// morning's runs each start at zero in memory; this total makes the digest's cap a daily one. It
// reuses firestoresends' transaction, so two runs at once can't both pass the cap. firestore.rules
// deny the collection to every client.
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

// Collection holds one document per UTC day.
const Collection = "digestOpenMeteoCalls"

// Total keeps the digest's daily Open-Meteo calls in Firestore.
type Total struct {
	counter *firestoresends.Counter
}

var _ openmeteo.SharedTotal = (*Total)(nil)

// New returns a Total over a Firestore client.
func New(client *firestorerest.Client) *Total {
	return &Total{counter: firestoresends.NewIn(client, Collection)}
}

// Spend adds cost, rounded up to whole calls, to day's total if it stays within limit. Past the limit
// it returns an error wrapping openmeteo.ErrDailyLimit.
func (t *Total) Spend(ctx context.Context, day string, cost, limit float64) error {
	n := int(math.Ceil(cost))
	if n < 1 {
		n = 1
	}
	_, err := t.counter.Add(ctx, day, n, int(limit))
	if errors.Is(err, digest.ErrDailyLimit) {
		return fmt.Errorf("%w: the digest's %v weighted calls for %s are used up", openmeteo.ErrDailyLimit, limit, day)
	}
	return err
}
