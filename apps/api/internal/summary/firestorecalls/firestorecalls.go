// Package firestorecalls is the adapter for summary.CallCounter (MEDI-183, ADR-0079): each UTC day
// is the Firestore document claudeCalls/{YYYY-MM-DD}, whose integer field count is the summarizer
// calls made that day. It calls Firestore's REST API through internal/firestorerest.
//
// Take reads the day's document and writes the new count in one transaction, so two calls at
// once both read it and Firestore refuses one commit (409 ABORTED); its retry sees the other's
// count. A new day is a new document, which starts at zero. Old documents stay; each is a few
// bytes.
package firestorecalls

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/summary"
)

// Collection holds one document per UTC day.
const Collection = "claudeCalls"

// dayLayout is a document ID: the UTC date.
const dayLayout = "2006-01-02"

// Counter keeps the daily call count in Firestore.
type Counter struct {
	client     *firestorerest.Client
	collection string
}

var _ summary.CallCounter = (*Counter)(nil)

// New returns a Counter over a Firestore client.
func New(client *firestorerest.Client) *Counter { return NewIn(client, Collection) }

// NewIn returns a Counter that keeps its days in another collection, for a feature with a daily cap of
// its own inside the shared one (MEDI-408).
func NewIn(client *firestorerest.Client, collection string) *Counter {
	return &Counter{client: client, collection: collection}
}

type document struct {
	Fields map[string]struct {
		IntegerValue *string `json:"integerValue"`
	} `json:"fields"`
}

// Take records one call on day if fewer than limit are recorded, in one Firestore transaction.
func (c *Counter) Take(ctx context.Context, day string, limit int) (int, error) {
	if _, err := time.Parse(dayLayout, day); err != nil {
		return 0, fmt.Errorf("firestorecalls: %q is not a UTC date", day)
	}
	var count int
	err := c.client.RunInTransaction(ctx, func(tx firestorerest.Tx) ([]firestorerest.Write, error) {
		n, err := c.read(ctx, day, tx.ID)
		if err != nil {
			return nil, err
		}
		count = n
		if n >= limit {
			return nil, fmt.Errorf("%w: %d calls made on %s, the cap is %d", summary.ErrLimitReached, n, day, limit)
		}
		count = n + 1
		return []firestorerest.Write{{
			"update": map[string]any{
				"name":   c.client.Name(c.collection, day),
				"fields": map[string]any{"count": map[string]any{"integerValue": strconv.Itoa(count)}},
			},
			"updateMask": map[string]any{"fieldPaths": []string{"count"}},
		}}, nil
	})
	if err != nil && !errors.Is(err, summary.ErrLimitReached) {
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
			return 0, errors.New("firestore call count document has no count")
		}
		n, err := strconv.Atoi(*v)
		if err != nil || n < 0 {
			return 0, errors.New("firestore call count is not a count")
		}
		return n, nil
	}
	return 0, errors.New("firestore batchGet answer has no document")
}
