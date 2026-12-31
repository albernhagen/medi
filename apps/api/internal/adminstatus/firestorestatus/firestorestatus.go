// Package firestorestatus is the Firestore adapter for internal/adminstatus (MEDI-609, ADR-0258). Each
// job's last run is the document jobRuns/{job}, with finishedAt and worked, which every run replaces.
// The day's counts are the documents {collection}/{YYYY-MM-DD} that the caps themselves keep; this
// package only reads them, outside any transaction, so it never holds up or changes a count.
package firestorestatus

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"medi/internal/adminstatus"
	"medi/internal/firestorerest"
)

// Collection holds one document per job.
const Collection = "jobRuns"

// Runs keeps each job's last run.
type Runs struct{ client *firestorerest.Client }

var (
	_ adminstatus.RunRecorder = (*Runs)(nil)
	_ adminstatus.RunReader   = (*Runs)(nil)
)

// NewRuns returns Runs over a Firestore client.
func NewRuns(client *firestorerest.Client) *Runs { return &Runs{client: client} }

// Record replaces the job's document.
func (r *Runs) Record(ctx context.Context, job adminstatus.Job, run adminstatus.Run) error {
	status, _, err := r.client.Do(ctx, http.MethodPatch, r.client.URL(Collection, string(job)), map[string]any{
		"fields": map[string]any{
			"finishedAt": map[string]any{"timestampValue": run.FinishedAt.UTC().Format(time.RFC3339Nano)},
			"worked":     map[string]any{"booleanValue": run.Worked},
		},
	})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &firestorerest.StatusError{Status: status}
	}
	return nil
}

// Last reads the job's document; nil when there is none.
func (r *Runs) Last(ctx context.Context, job adminstatus.Job) (*adminstatus.Run, error) {
	raw, err := read(ctx, r.client, Collection, string(job))
	if raw == nil || err != nil {
		return nil, err
	}
	var fields struct {
		FinishedAt struct {
			TimestampValue time.Time `json:"timestampValue"`
		} `json:"finishedAt"`
		Worked struct {
			BooleanValue *bool `json:"booleanValue"`
		} `json:"worked"`
	}
	if err := json.Unmarshal(raw, &fields); err != nil || fields.FinishedAt.TimestampValue.IsZero() || fields.Worked.BooleanValue == nil {
		return nil, errors.New("firestore job run document can't be read")
	}
	return &adminstatus.Run{FinishedAt: fields.FinishedAt.TimestampValue, Worked: *fields.Worked.BooleanValue}, nil
}

// Counts reads the daily counts one cap keeps in its collection.
type Counts struct {
	client     *firestorerest.Client
	collection string
}

var _ adminstatus.Counter = (*Counts)(nil)

// NewCounts returns the Counts of one collection.
func NewCounts(client *firestorerest.Client, collection string) *Counts {
	return &Counts{client: client, collection: collection}
}

// Count reads the day's count; a day with no document has counted nothing yet.
func (c *Counts) Count(ctx context.Context, day string) (int, error) {
	raw, err := read(ctx, c.client, c.collection, day)
	if raw == nil || err != nil {
		return 0, err
	}
	var fields struct {
		Count struct {
			IntegerValue string `json:"integerValue"`
		} `json:"count"`
	}
	if err := json.Unmarshal(raw, &fields); err != nil {
		return 0, errors.New("firestore count document can't be read")
	}
	n, err := strconv.Atoi(fields.Count.IntegerValue)
	if err != nil || n < 0 {
		return 0, errors.New("firestore count document has no count")
	}
	return n, nil
}

// read returns one document's fields, or nil when there is no such document.
func read(ctx context.Context, client *firestorerest.Client, collection, id string) (json.RawMessage, error) {
	found, err := client.GetDocuments(ctx, collection, []string{id})
	if err != nil {
		return nil, err
	}
	return found[id], nil
}
