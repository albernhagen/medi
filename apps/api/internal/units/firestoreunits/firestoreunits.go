// Package firestoreunits is the adapter for units.Store (MEDI-897, ADR-0385): an account's choice is the field
// units on its Firestore document users/{uid}, "imperial" or "metric". That document also holds
// areasChangedAt (internal/areas/firestoreareas) and devicesChangedAt (internal/push/firestoredevices), so
// every read and write here names only units.
package firestoreunits

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"

	"medi/internal/firestorerest"
	"medi/internal/units"
)

const (
	usersCollection = "users"
	unitsField      = "units"
)

// Store keeps the choices in Firestore.
type Store struct {
	client *firestorerest.Client
}

var _ units.Store = (*Store)(nil)

// New returns a Store over a Firestore client.
func New(client *firestorerest.Client) *Store { return &Store{client: client} }

type value struct {
	StringValue *string `json:"stringValue,omitempty"`
}

// Get reads the choice. An account with no document or no units field has none; any other value than the two
// systems is an error.
func (s *Store) Get(ctx context.Context, userID string) (units.System, error) {
	if !firestorerest.ValidDocumentID(userID) {
		return units.None, units.ErrInvalidUser
	}
	docs, err := s.client.GetDocuments(ctx, usersCollection, []string{userID}, unitsField)
	if err != nil {
		return units.None, err
	}
	raw, found := docs[userID]
	if !found {
		return units.None, nil
	}
	var fields map[string]value
	if err := json.Unmarshal(raw, &fields); err != nil {
		return units.None, errors.New("firestore user document could not be read")
	}
	stored, chosen := fields[unitsField]
	if !chosen {
		return units.None, nil
	}
	if stored.StringValue == nil {
		return units.None, errors.New("firestore user document has units that are not text")
	}
	return units.Parse(*stored.StringValue)
}

// Set writes the choice, making the account's document if it has none yet.
func (s *Store) Set(ctx context.Context, userID string, system units.System) error {
	if !firestorerest.ValidDocumentID(userID) {
		return units.ErrInvalidUser
	}
	text := string(system)
	query := url.Values{"updateMask.fieldPaths": {unitsField}}
	status, _, err := s.client.Do(ctx, http.MethodPatch, s.client.URL(usersCollection, userID)+"?"+query.Encode(),
		map[string]any{"fields": map[string]value{unitsField: {StringValue: &text}}})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &firestorerest.StatusError{Status: status}
	}
	return nil
}
