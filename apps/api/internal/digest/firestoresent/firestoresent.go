// Package firestoresent is the adapter for digest.SentLog (MEDI-172, ADR-0090): one Firestore
// document per person and digest date, digestSent/{YYYY-MM-DD}_{sha256 of the email}. It calls
// Firestore's REST API through internal/firestorerest.
//
// Claim creates the document with firestorerest's CreateOnce, the atomic claim: when two runs claim at
// once, exactly one create succeeds. Release deletes the document. The document holds only the date and the claim
// time; the ID carries a hash of the email, not the email. Old documents stay; each is a few bytes.
package firestoresent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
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
