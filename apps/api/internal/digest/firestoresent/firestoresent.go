// Package firestoresent is the adapter for digest.SentLog (MEDI-172, ADR-0090): one Firestore
// document per person and digest date, digestSent/{YYYY-MM-DD}_{sha256 of the email}. It calls
// Firestore's REST API through internal/firestorerest.
//
// Claim creates the document with firestorerest's CreateOnce, the atomic claim: when two runs claim at
// once, exactly one create succeeds. Release deletes the document. The document holds the date, the claim
// time and, once the email was sent, areas: for each area ID whether the email carried that day's avalanche
// forecast and the danger it gave (MEDI-783). The ID carries a hash of the email, not the email. Old documents
// stay; each is small.
package firestoresent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"medi/internal/digest"
	"medi/internal/firestorerest"
)

// Collection holds one document per person and digest date.
const Collection = "digestSent"

// Log keeps the sent records in Firestore.
type Log struct {
	client *firestorerest.Client
	now    func() time.Time
}

var _ digest.SentLog = (*Log)(nil)

// New returns a Log over a Firestore client. now stamps each claim; nil means time.Now.
func New(client *firestorerest.Client, now func() time.Time) *Log {
	if now == nil {
		now = time.Now
	}
	return &Log{client: client, now: now}
}

// DocumentID is the record's ID for an email on a day: the day, an underscore and the hex SHA-256
// of the email.
func DocumentID(email, day string) string {
	sum := sha256.Sum256([]byte(email))
	return day + "_" + hex.EncodeToString(sum[:])
}

func checkDay(day string) error {
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		return fmt.Errorf("firestoresent: %q is not a date", day)
	}
	return nil
}

// Sent reports whether the record exists.
func (l *Log) Sent(ctx context.Context, email, day string) (bool, error) {
	if err := checkDay(day); err != nil {
		return false, err
	}
	return l.client.Exists(ctx, Collection, DocumentID(email, day))
}

// Claim creates the record. It returns false, with no error, when the record already exists.
func (l *Log) Claim(ctx context.Context, email, day string) (bool, error) {
	if err := checkDay(day); err != nil {
		return false, err
	}
	return l.client.CreateOnce(ctx, Collection, DocumentID(email, day), map[string]any{
		"day":       map[string]any{"stringValue": day},
		"claimedAt": map[string]any{"timestampValue": l.now().UTC().Format(time.RFC3339Nano)},
	})
}

// Release deletes the record. Releasing a missing one is not an error.
func (l *Log) Release(ctx context.Context, email, day string) error {
	if err := checkDay(day); err != nil {
		return err
	}
	return l.client.Delete(ctx, Collection, DocumentID(email, day))
}

// Record adds what the sent email carried to the record. A record that is gone stays gone.
func (l *Log) Record(ctx context.Context, email, day string, areas map[string]digest.SentArea) error {
	if err := checkDay(day); err != nil {
		return err
	}
	byID := make(map[string]any, len(areas))
	for id, a := range areas {
		byID[id] = map[string]any{"mapValue": map[string]any{"fields": map[string]any{
			"forecast": map[string]any{"booleanValue": a.Forecast},
			"danger":   map[string]any{"integerValue": strconv.Itoa(a.Danger)},
		}}}
	}
	target := l.client.URL(Collection, DocumentID(email, day)) + "?updateMask.fieldPaths=areas&currentDocument.exists=true"
	status, _, err := l.client.Do(ctx, http.MethodPatch, target, map[string]any{
		"fields": map[string]any{"areas": map[string]any{"mapValue": map[string]any{"fields": byID}}},
	})
	if err == nil && status != http.StatusOK {
		err = &firestorerest.StatusError{Status: status}
	}
	return err
}

// Areas returns what the day's email carried for each area, by ID: nothing while it was not sent, or when that
// was not recorded.
func (l *Log) Areas(ctx context.Context, email, day string) (map[string]digest.SentArea, error) {
	if err := checkDay(day); err != nil {
		return nil, err
	}
	status, body, err := l.client.Do(ctx, http.MethodGet, l.client.URL(Collection, DocumentID(email, day)), nil)
	switch {
	case err != nil:
		return nil, err
	case status == http.StatusNotFound:
		return nil, nil
	case status != http.StatusOK:
		return nil, &firestorerest.StatusError{Status: status}
	}
	var doc struct {
		Fields struct {
			Areas struct {
				MapValue struct {
					Fields map[string]struct {
						MapValue struct {
							Fields struct {
								Forecast struct {
									BooleanValue bool `json:"booleanValue"`
								} `json:"forecast"`
								Danger struct {
									IntegerValue int `json:"integerValue,string"`
								} `json:"danger"`
							} `json:"fields"`
						} `json:"mapValue"`
					} `json:"fields"`
				} `json:"mapValue"`
			} `json:"areas"`
		} `json:"fields"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, errors.New("firestoresent: a sent record could not be read")
	}
	out := make(map[string]digest.SentArea, len(doc.Fields.Areas.MapValue.Fields))
	for id, a := range doc.Fields.Areas.MapValue.Fields {
		out[id] = digest.SentArea{Forecast: a.MapValue.Fields.Forecast.BooleanValue, Danger: a.MapValue.Fields.Danger.IntegerValue}
	}
	return out, nil
}
