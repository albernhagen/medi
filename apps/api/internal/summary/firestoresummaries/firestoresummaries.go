// Package firestoresummaries is the adapter for summary.Store (MEDI-184, ADR-0084): each share key
// is the Firestore document summaries/{shareKey}. Its fields are summary (the checked conditions as
// JSON text), inputHash, madeAt (a timestamp) and forecast (the avalanche forecast it came from, as
// JSON text). It calls Firestore's REST API through internal/firestorerest.
//
// Each share key and local date is also the document summaryDays/{shareKey}_{YYYY-MM-DD} (MEDI-676,
// ADR-0254), with summary, avoid (the avoid list as JSON text), inputHash and madeAt. It never expires.
// Written with it is summaryPoints/{point}_{YYYY-MM-DD} (MEDI-683, ADR-0290), with the shareKey of the
// point's last copy that day: a share key is a hash that covers the day's avalanche zone, so a point's days
// can't be listed by it. firestore.rules deny every collection to every client.
//
// Put and PutDated replace whole documents; the last write wins. summary.Service keeps one call per key at a
// time within an API instance, so two writes for one key are rare.
package firestoresummaries

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/summary"
)

// Collection holds one document per share key.
const Collection = "summaries"

// DatedCollection holds one document per share key and local date.
const DatedCollection = "summaryDays"

// PointsCollection holds one document per forecast point and local date with a dated copy.
const PointsCollection = "summaryPoints"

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

// ErrBadDate means the date of a dated copy is not YYYY-MM-DD.
var ErrBadDate = errors.New("firestoresummaries: date is not YYYY-MM-DD")

type value struct {
	StringValue    *string `json:"stringValue,omitempty"`
	TimestampValue *string `json:"timestampValue,omitempty"`
}

type document struct {
	Fields map[string]value `json:"fields"`
}

func stringValue(s string) value { return value{StringValue: &s} }

func timeValue(t time.Time) value {
	s := t.UTC().Format(time.RFC3339Nano)
	return value{TimestampValue: &s}
}

// datedID is the document ID of a share key or a point key on date. A date has a fixed length, so no two pairs share one.
func datedID(key, date string) (string, error) {
	if !firestorerest.ValidDocumentID(key) {
		return "", ErrBadKey
	}
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return "", ErrBadDate
	}
	id := key + "_" + date
	if !firestorerest.ValidDocumentID(id) {
		return "", ErrBadKey // too long with the date
	}
	return id, nil
}

// read gets one document; a missing one is not found.
func (s *Store) read(ctx context.Context, collection, id string) (document, bool, error) {
	status, body, err := s.client.Do(ctx, http.MethodGet, s.client.URL(collection, id), nil)
	switch {
	case err != nil:
		return document{}, false, err
	case status == http.StatusNotFound:
		return document{}, false, nil
	case status != http.StatusOK:
		return document{}, false, &firestorerest.StatusError{Status: status}
	}
	var d document
	if err := json.Unmarshal(body, &d); err != nil {
		return document{}, false, fmt.Errorf("firestore summary answer is not JSON: %w", err)
	}
	return d, true, nil
}

// write replaces one whole document.
func (s *Store) write(ctx context.Context, collection, id string, fields map[string]value) error {
	status, _, err := s.client.Do(ctx, http.MethodPatch, s.client.URL(collection, id), map[string]any{"fields": fields})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &firestorerest.StatusError{Status: status}
	}
	return nil
}

// Get reads the summary stored under key; a missing document is not found.
func (s *Store) Get(ctx context.Context, key string) (summary.Stored, bool, error) {
	if !firestorerest.ValidDocumentID(key) {
		return summary.Stored{}, false, ErrBadKey
	}
	d, found, err := s.read(ctx, Collection, key)
	if err != nil || !found {
		return summary.Stored{}, false, err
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
	return s.write(ctx, Collection, st.ShareKey, map[string]value{
		"summary":   stringValue(string(conditions)),
		"inputHash": stringValue(st.InputHash),
		"madeAt":    timeValue(st.MadeAt),
		"forecast":  stringValue(string(forecast)),
	})
}

// GetDated reads the copy kept for key on date; a missing document is not found.
func (s *Store) GetDated(ctx context.Context, key, date string) (summary.DatedCopy, bool, error) {
	id, err := datedID(key, date)
	if err != nil {
		return summary.DatedCopy{}, false, err
	}
	d, found, err := s.read(ctx, DatedCollection, id)
	if err != nil || !found {
		return summary.DatedCopy{}, false, err
	}
	out := summary.DatedCopy{ShareKey: key, Date: date}
	if out.Conditions, out.InputHash, out.MadeAt, err = commonFields(d); err != nil {
		return summary.DatedCopy{}, false, err
	}
	if err := decodeField(d, "avoid", &out.Conditions.Avoid); err != nil {
		return summary.DatedCopy{}, false, err
	}
	return out, true, nil
}

// PutDated replaces the document of c.ShareKey and c.Date and the point's document for that date, both or
// neither.
func (s *Store) PutDated(ctx context.Context, at summary.Point, c summary.DatedCopy) error {
	id, err := datedID(c.ShareKey, c.Date)
	if err != nil {
		return err
	}
	conditions, err := json.Marshal(c.Conditions)
	if err != nil {
		return fmt.Errorf("encode the summary: %w", err)
	}
	// The JSON of Conditions leaves the avoid list out.
	avoid, err := json.Marshal(c.Conditions.Avoid)
	if err != nil {
		return fmt.Errorf("encode the avoid list: %w", err)
	}
	replace := func(collection, id string, fields map[string]value) firestorerest.Write {
		return firestorerest.Write{"update": map[string]any{"name": s.client.Name(collection, id), "fields": fields}}
	}
	status, _, err := s.client.Do(ctx, http.MethodPost, s.client.ActionURL("commit"), map[string]any{"writes": []firestorerest.Write{
		replace(DatedCollection, id, map[string]value{
			"summary":   stringValue(string(conditions)),
			"avoid":     stringValue(string(avoid)),
			"inputHash": stringValue(c.InputHash),
			"madeAt":    timeValue(c.MadeAt),
		}),
		replace(PointsCollection, summary.PointKey(at)+"_"+c.Date, map[string]value{"shareKey": stringValue(c.ShareKey)}),
	}})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &firestorerest.StatusError{Status: status}
	}
	return nil
}

// daysPage is how many documents one query of DatedDays returns; it asks for no field, so each is small.
const daysPage = 300

// DatedDays returns the dates with a copy for the point.
func (s *Store) DatedDays(ctx context.Context, at summary.Point, from, to string) ([]string, error) {
	key := summary.PointKey(at)
	first, err := datedID(key, from)
	if err != nil {
		return nil, err
	}
	last, err := datedID(key, to)
	if err != nil {
		return nil, err
	}
	docs, err := s.client.Range(ctx, PointsCollection, first, last, daysPage, "__name__")
	if err != nil {
		return nil, err
	}
	var days []string
	for _, doc := range docs {
		days = append(days, strings.TrimPrefix(doc.ID, key+"_"))
	}
	return days, nil
}

// toStored reads a document; one missing a field, or with a field that does not decode, is an error.
func toStored(key string, d document) (summary.Stored, error) {
	out := summary.Stored{ShareKey: key}
	var err error
	if out.Conditions, out.InputHash, out.MadeAt, err = commonFields(d); err != nil {
		return summary.Stored{}, err
	}
	if err := decodeField(d, "forecast", &out.Forecast); err != nil {
		return summary.Stored{}, err
	}
	return out, nil
}

// commonFields reads the fields both kinds of document have.
func commonFields(d document) (c summary.Conditions, inputHash string, madeAt time.Time, err error) {
	if err := decodeField(d, "summary", &c); err != nil {
		return summary.Conditions{}, "", time.Time{}, err
	}
	hash, made := d.Fields["inputHash"].StringValue, d.Fields["madeAt"].TimestampValue
	if hash == nil || made == nil {
		return summary.Conditions{}, "", time.Time{}, errors.New("firestore summary document is missing a field")
	}
	madeAt, err = time.Parse(time.RFC3339Nano, *made)
	if err != nil {
		return summary.Conditions{}, "", time.Time{}, errors.New("firestore summary document has a bad madeAt")
	}
	return c, *hash, madeAt, nil
}

// decodeField reads a field that holds JSON text into v.
func decodeField(d document, name string, v any) error {
	text := d.Fields[name].StringValue
	if text == nil {
		return fmt.Errorf("firestore summary document has no %s", name)
	}
	if err := decodeStrict(*text, v); err != nil {
		return fmt.Errorf("firestore summary document has a bad %s", name)
	}
	return nil
}

func decodeStrict(s string, v any) error {
	dec := json.NewDecoder(bytes.NewReader([]byte(s)))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}
