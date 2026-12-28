// Package firestoresends is the adapter for digest.SendCounter (MEDI-203, ADR-0088): each UTC day
// is the Firestore document digestSends/{YYYY-MM-DD}, whose integer field count is the emails sent
// that day. It follows internal/summary/firestorecalls (ADR-0079): Take reads the day's document
// and writes the new count in one transaction, so two processes at once can't both pass the cap.
// A new day is a new document, which starts at zero.
//
// NewIn keeps the same kind of count in another collection, and Add records more than one at a time:
// internal/digest/firestoreopenmeteo uses them for the digest's daily Open-Meteo calls (MEDI-204).
package firestoresends

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"medi/internal/digest"
	"medi/internal/firestorerest"
)

// Collection holds one document per UTC day.
const Collection = "digestSends"

const dayLayout = "2006-01-02"

// Counter keeps a daily count in Firestore.
type Counter struct {
	client     *firestorerest.Client
	collection string
}

var _ digest.SendCounter = (*Counter)(nil)

// New returns a Counter of sends in Collection over a Firestore client.
func New(client *firestorerest.Client) *Counter {
	return NewIn(client, Collection)
}

// NewIn returns a Counter whose documents are in collection, one per UTC day.
func NewIn(client *firestorerest.Client, collection string) *Counter {
	return &Counter{client: client, collection: collection}
}

type document struct {
	Fields map[string]struct {
		IntegerValue *string `json:"integerValue"`
	} `json:"fields"`
}

// Take records one send on day if fewer than limit are recorded, in one Firestore transaction.
func (c *Counter) Take(ctx context.Context, day string, limit int) (int, error) {
	return c.Add(ctx, day, 1, limit)
}

// Add records n on day if the count stays within limit, in one Firestore transaction, and returns
// the new count. Past the limit it records nothing and returns an error wrapping
// digest.ErrDailyLimit.
func (c *Counter) Add(ctx context.Context, day string, n, limit int) (int, error) {
	if _, err := time.Parse(dayLayout, day); err != nil {
		return 0, fmt.Errorf("firestoresends: %q is not a UTC date", day)
	}
	if n < 1 {
		return 0, fmt.Errorf("firestoresends: can't add %d", n)
	}
	var count int
	err := c.client.RunInTransaction(ctx, func(tx firestorerest.Tx) ([]firestorerest.Write, error) {
		have, err := c.read(ctx, day, tx.ID)
		if err != nil {
			return nil, err
		}
		count = have
		if have+n > limit {
			return nil, fmt.Errorf("%w: %d counted on %s, the cap is %d", digest.ErrDailyLimit, have, day, limit)
		}
		count = have + n
		return []firestorerest.Write{{
			"update": map[string]any{
				"name":   c.client.Name(c.collection, day),
				"fields": map[string]any{"count": map[string]any{"integerValue": strconv.Itoa(count)}},
			},
			"updateMask": map[string]any{"fieldPaths": []string{"count"}},
		}}, nil
	})
	if err != nil && !errors.Is(err, digest.ErrDailyLimit) {
		return 0, err
	}
	return count, err
}

// read returns the day's count in the transaction; a missing document is 0. It reads with POST
// (batchGet): the emulator never answers a GET with the transaction in its URL (ADR-0069).
func (c *Counter) read(ctx context.Context, day, transaction string) (int, error) {
	status, body, err := c.client.Do(ctx, http.MethodPost, c.client.ActionURL("batchGet"), map[string]any{
		"documents":   []string{c.client.Name(c.collection, day)},
		"transaction": transaction,
	})
	switch {
	case err != nil:
		return 0, err
	case firestorerest.Contention(status):
		return 0, firestorerest.ErrContention
	case status != http.StatusOK:
		return 0, &firestorerest.StatusError{Status: status}
	}
	var entries []struct {
		Found   *document `json:"found"`
		Missing string    `json:"missing"`
	}
	if err := json.Unmarshal(body, &entries); err != nil {
		return 0, fmt.Errorf("firestore batchGet answer is not JSON: %w", err)
	}
	for _, e := range entries {
		if e.Missing != "" {
			return 0, nil
		}
		if e.Found == nil {
			continue
		}
		v := e.Found.Fields["count"].IntegerValue
		if v == nil {
			return 0, errors.New("firestore send count document has no count")
		}
		n, err := strconv.Atoi(*v)
		if err != nil || n < 0 {
			return 0, errors.New("firestore send count is not a count")
		}
		return n, nil
	}
	return 0, errors.New("firestore batchGet answer has no document")
}
