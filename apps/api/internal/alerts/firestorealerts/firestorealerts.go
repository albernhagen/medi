// Package firestorealerts is the adapter for alertcheck.SentLog (MEDI-587, ADR-0323): one Firestore document
// for each alert a person was told by one route, alertSent/{sha256 of the claim's parts}. It calls Firestore's
// REST API through internal/firestorerest, whose CreateOnce is the atomic claim.
//
// The document holds the kind of alert, the route, when it was claimed and, for snow, the inches it told of. The
// person, area and event are only in the ID, as a hash. Old documents stay; each is a few bytes.
package firestorealerts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"medi/internal/alerts/alertcheck"
	"medi/internal/firestorerest"
)

const (
	// Collection holds one document for each alert told.
	Collection = "alertSent"
	// EmailsCollection counts the alert emails, one document per UTC day (firestoresends).
	EmailsCollection = "alertSends"
)

// Log keeps the claims in Firestore.
type Log struct {
	client *firestorerest.Client
	now    func() time.Time
}

var _ alertcheck.SentLog = (*Log)(nil)

// New returns a Log over a Firestore client. now stamps each claim.
func New(client *firestorerest.Client, now func() time.Time) *Log {
	return &Log{client: client, now: now}
}

// DocumentID is the claim's ID: the hex SHA-256 of its parts, one a line. No part holds a line break.
func DocumentID(k alertcheck.Key) string {
	parts := []string{k.Person, k.UserID, k.Area, string(k.Alert), string(k.Route), k.Event}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:])
}

// Sent reports whether the claim's document exists.
func (l *Log) Sent(ctx context.Context, key alertcheck.Key) (bool, error) {
	return l.client.Exists(ctx, Collection, DocumentID(key))
}

// Inches is the snow the claim's document holds, and whether the document exists. One without it is an error, so
// that it can't pass for 0 inches, which any snow outgrows.
func (l *Log) Inches(ctx context.Context, key alertcheck.Key) (float64, bool, error) {
	id := DocumentID(key)
	docs, err := l.client.GetDocuments(ctx, Collection, []string{id}, "inches")
	if err != nil {
		return 0, false, err
	}
	raw, ok := docs[id]
	if !ok {
		return 0, false, nil
	}
	var fields struct {
		Inches struct {
			Value *float64 `json:"doubleValue"`
		} `json:"inches"`
	}
	if err := json.Unmarshal(raw, &fields); err != nil || fields.Inches.Value == nil {
		return 0, true, errors.New("an alert's record has no readable inches")
	}
	return *fields.Inches.Value, true, nil
}

// Claim creates the claim's document. It returns false, with no error, when it already exists.
func (l *Log) Claim(ctx context.Context, key alertcheck.Key, inches float64) (bool, error) {
	fields := map[string]any{
		"alert":     map[string]any{"stringValue": string(key.Alert)},
		"route":     map[string]any{"stringValue": string(key.Route)},
		"claimedAt": map[string]any{"timestampValue": l.now().UTC().Format(time.RFC3339Nano)},
	}
	if inches > 0 {
		fields["inches"] = map[string]any{"doubleValue": inches}
	}
	return l.client.CreateOnce(ctx, Collection, DocumentID(key), fields)
}

// Release deletes the claim's document.
func (l *Log) Release(ctx context.Context, key alertcheck.Key) error {
	return l.client.Delete(ctx, Collection, DocumentID(key))
}
