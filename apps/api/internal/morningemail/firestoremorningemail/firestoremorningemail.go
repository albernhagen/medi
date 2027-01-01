// Package firestoremorningemail is the adapter for morningemail.Store (MEDI-780, ADR-0965): an account's
// settings are the map morningEmail (sendAt, timeZone, waitUntil, all text) on its Firestore document
// users/{uid}. That document also holds units, areasChangedAt and devicesChangedAt, so every read and write
// here names only morningEmail.
package firestoremorningemail

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"medi/internal/firestorerest"
	"medi/internal/morningemail"
)

const (
	usersCollection = "users"
	field           = "morningEmail"
	sendAt          = "sendAt"
	timeZone        = "timeZone"
	waitUntil       = "waitUntil"
)

// Store keeps the settings in Firestore.
type Store struct {
	client *firestorerest.Client
}

var _ morningemail.Store = (*Store)(nil)

// New returns a Store over a Firestore client.
func New(client *firestorerest.Client) *Store { return &Store{client: client} }

type text struct {
	StringValue string `json:"stringValue"`
}

type settingsMap struct {
	MapValue struct {
		Fields map[string]text `json:"fields"`
	} `json:"mapValue"`
}

// Get reads the settings. An account with no document or no morningEmail field saved none.
func (s *Store) Get(ctx context.Context, userID string) (morningemail.Settings, bool, error) {
	none := morningemail.Settings{}
	if !firestorerest.ValidDocumentID(userID) {
		return none, false, morningemail.ErrInvalidUser
	}
	docs, err := s.client.GetDocuments(ctx, usersCollection, []string{userID}, field)
	if err != nil {
		return none, false, err
	}
	raw, found := docs[userID]
	if !found {
		return none, false, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return none, false, morningemail.ErrStored
	}
	stored, found := fields[field]
	if !found {
		return none, false, nil
	}
	var m settingsMap
	if err := json.Unmarshal(stored, &m); err != nil {
		return none, false, morningemail.ErrStored
	}
	got := m.MapValue.Fields
	settings, err := morningemail.Parse(got[sendAt].StringValue, got[timeZone].StringValue, got[waitUntil].StringValue)
	if err != nil {
		return none, false, fmt.Errorf("%w: %w", morningemail.ErrStored, err)
	}
	return settings, true, nil
}

// Set writes the settings, making the account's document if it has none yet.
func (s *Store) Set(ctx context.Context, userID string, settings morningemail.Settings) error {
	if !firestorerest.ValidDocumentID(userID) {
		return morningemail.ErrInvalidUser
	}
	var m settingsMap
	m.MapValue.Fields = map[string]text{
		sendAt:    {settings.SendAt.String()},
		timeZone:  {settings.Zone.String()},
		waitUntil: {settings.WaitUntil.String()},
	}
	query := url.Values{"updateMask.fieldPaths": {field}}
	status, _, err := s.client.Do(ctx, http.MethodPatch, s.client.URL(usersCollection, userID)+"?"+query.Encode(),
		map[string]any{"fields": map[string]settingsMap{field: m}})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &firestorerest.StatusError{Status: status}
	}
	return nil
}
