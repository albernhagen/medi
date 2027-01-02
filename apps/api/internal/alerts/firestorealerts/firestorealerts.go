// Package firestorealerts is the adapter for alertcheck.SentLog (MEDI-587, ADR-0323): one Firestore document
// for each alert a person was told by one route, alertSent/{sha256 of the claim's parts}. It calls Firestore's
// REST API through internal/firestorerest, whose CreateOnce is the atomic claim.
//
// The document holds the kind of alert, the route, when it was claimed and, for the snow alert, the snow it told
// (snowTenths, tenths of an inch; MEDI-589, ADR-0344). The person, area and event are only
// in the ID, as a hash. Old documents stay; each is a few bytes.
package firestorealerts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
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
	// FollowUpEmailsCollection counts those of them that hold only follow-ups to the daily email.
	FollowUpEmailsCollection = "alertFollowUpSends"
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

// Sent reports whether the claim's document exists, and its snowTenths, 0 when it has none.
func (l *Log) Sent(ctx context.Context, key alertcheck.Key) (int, bool, error) {
	status, body, err := l.client.Do(ctx, http.MethodGet, l.client.URL(Collection, DocumentID(key)), nil)
	switch {
	case err != nil:
		return 0, false, err
	case status == http.StatusNotFound:
		return 0, false, nil
	case status != http.StatusOK:
		return 0, false, &firestorerest.StatusError{Status: status}
	}
	var doc struct {
		Fields struct {
			SnowTenths struct {
				IntegerValue int `json:"integerValue,string"`
			} `json:"snowTenths"`
		} `json:"fields"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return 0, false, fmt.Errorf("read an alert's record: %w", err)
	}
	return doc.Fields.SnowTenths.IntegerValue, true, nil
}

// Claim creates the claim's document. It returns false, with no error, when it already exists.
func (l *Log) Claim(ctx context.Context, key alertcheck.Key, tenths int) (bool, error) {
	fields := map[string]any{
		"alert":     map[string]any{"stringValue": string(key.Alert)},
		"route":     map[string]any{"stringValue": string(key.Route)},
		"claimedAt": map[string]any{"timestampValue": l.now().UTC().Format(time.RFC3339Nano)},
	}
	if tenths > 0 {
		fields["snowTenths"] = map[string]any{"integerValue": strconv.Itoa(tenths)}
	}
	return l.client.CreateOnce(ctx, Collection, DocumentID(key), fields)
}

// Release deletes the claim's document.
func (l *Log) Release(ctx context.Context, key alertcheck.Key) error {
	return l.client.Delete(ctx, Collection, DocumentID(key))
}
