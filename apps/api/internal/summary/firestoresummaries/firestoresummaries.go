// Package firestoresummaries is the adapter for summary.Store (MEDI-184, ADR-0084): each share key
// is the Firestore document summaries/{shareKey}. Its fields are summary (the checked conditions as
// JSON text), inputHash, madeAt (a timestamp) and forecast (the avalanche forecast it came from, as
// JSON text). It calls Firestore's REST API through internal/firestorerest.
//
// Put replaces the whole document with one PATCH; the last write wins. summary.Service keeps one
// call per key at a time within an API instance, so two writes for one key are rare.
package firestoresummaries

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/summary"
)

// Collection holds one document per share key.
const Collection = "summaries"

// Store keeps summaries in Firestore.
type Store struct {
	client *firestorerest.Client
}

var _ summary.Store = (*Store)(nil)

// New returns a Store over a Firestore client.
func New(client *firestorerest.Client) *Store {
	return &Store{client: client}
}

// ErrBadKey means the share key can't be a Firestore document ID.
var ErrBadKey = errors.New("firestoresummaries: share key is not a document ID")

type value struct {
	StringValue    *string `json:"stringValue,omitempty"`
	TimestampValue *string `json:"timestampValue,omitempty"`
}

type document struct {
	Fields map[string]value `json:"fields"`
}

func stringValue(s string) value { return value{StringValue: &s} }

// Get reads the summary stored under key; a missing document is not found.
func (s *Store) Get(ctx context.Context, key string) (summary.Stored, bool, error) {
	if !firestorerest.ValidDocumentID(key) {
		return summary.Stored{}, false, ErrBadKey
	}
	status, body, err := s.client.Do(ctx, http.MethodGet, s.client.URL(Collection, key), nil)
	switch {
	case err != nil:
		return summary.Stored{}, false, err
	case status == http.StatusNotFound:
		return summary.Stored{}, false, nil
	case status != http.StatusOK:
		return summary.Stored{}, false, &firestorerest.StatusError{Status: status}
	}
	var d document
	if err := json.Unmarshal(body, &d); err != nil {
		return summary.Stored{}, false, fmt.Errorf("firestore summary answer is not JSON: %w", err)
	}
	out, err := toStored(key, d)
	if err != nil {
		return summary.Stored{}, false, err
	}
	return out, true, nil
}

// Put replaces the document under st.ShareKey.
func (s *Store) Put(ctx context.Context, st summary.Stored) error {
	if !firestorerest.ValidDocumentID(st.ShareKey) {
		return ErrBadKey
	}
	conditions, err := json.Marshal(st.Conditions)
	if err != nil {
		return fmt.Errorf("encode the summary: %w", err)
	}
	forecast, err := json.Marshal(st.Forecast)
	if err != nil {
		return fmt.Errorf("encode the summary's forecast: %w", err)
	}
	madeAt := st.MadeAt.UTC().Format(time.RFC3339Nano)
	status, _, err := s.client.Do(ctx, http.MethodPatch, s.client.URL(Collection, st.ShareKey), map[string]any{
		"fields": map[string]value{
			"summary":   stringValue(string(conditions)),
			"inputHash": stringValue(st.InputHash),
			"madeAt":    {TimestampValue: &madeAt},
			"forecast":  stringValue(string(forecast)),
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

// toStored reads a document; one missing a field, or with a field that does not decode, is an error.
func toStored(key string, d document) (summary.Stored, error) {
	text, hash, made, forecast := d.Fields["summary"], d.Fields["inputHash"], d.Fields["madeAt"], d.Fields["forecast"]
	if text.StringValue == nil || hash.StringValue == nil || made.TimestampValue == nil || forecast.StringValue == nil {
		return summary.Stored{}, errors.New("firestore summary document is missing a field")
	}
	madeAt, err := time.Parse(time.RFC3339Nano, *made.TimestampValue)
	if err != nil {
		return summary.Stored{}, errors.New("firestore summary document has a bad madeAt")
	}
	out := summary.Stored{ShareKey: key, InputHash: *hash.StringValue, MadeAt: madeAt}
	if err := decodeStrict(*text.StringValue, &out.Conditions); err != nil {
		return summary.Stored{}, errors.New("firestore summary document has a bad summary")
	}
	if err := decodeStrict(*forecast.StringValue, &out.Forecast); err != nil {
		return summary.Stored{}, errors.New("firestore summary document has a bad forecast")
	}
	return out, nil
}

func decodeStrict(s string, v any) error {
	dec := json.NewDecoder(bytes.NewReader([]byte(s)))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}
