// Package firestorechartmodels is the adapter for chartmodels.Store (MEDI-428, ADR-0950): the choice is the
// field hiddenModels, an array of model ids, on the person's own Firestore document users/{uid}. Saved areas
// and devices keep fields there too, so every write names this one field and leaves the others alone.
package firestorechartmodels

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"medi/internal/chartmodels"
	"medi/internal/firestorerest"
)

const (
	usersCollection = "users"
	hiddenField     = "hiddenModels"
)

// Store keeps the choices in Firestore.
type Store struct {
	client *firestorerest.Client
}

var _ chartmodels.Store = (*Store)(nil)

// New returns a Store over a Firestore client.
func New(client *firestorerest.Client) *Store { return &Store{client: client} }

type arrayValue struct {
	// Values is left out of an empty array, by Firestore too.
	Values []value `json:"values,omitempty"`
}

type value struct {
	StringValue *string     `json:"stringValue,omitempty"`
	ArrayValue  *arrayValue `json:"arrayValue,omitempty"`
}

type document struct {
	Fields map[string]value `json:"fields"`
}

var errUnreadable = errors.New("the stored choice of models could not be read")

// Hidden reads the one field. A person with no document, or none of this field, has no choice: nil.
func (s *Store) Hidden(ctx context.Context, userID string) ([]string, error) {
	if !firestorerest.ValidDocumentID(userID) {
		return nil, chartmodels.ErrInvalidUser
	}
	status, body, err := s.client.Do(ctx, http.MethodGet, s.client.URL(usersCollection, userID)+"?mask.fieldPaths="+hiddenField, nil)
	switch {
	case err != nil:
		return nil, err
	case status == http.StatusNotFound:
		return nil, nil
	case status != http.StatusOK:
		return nil, &firestorerest.StatusError{Status: status}
	}
	var doc document
	if json.Unmarshal(body, &doc) != nil {
		return nil, errUnreadable
	}
	stored, ok := doc.Fields[hiddenField]
	if !ok {
		return nil, nil
	}
	if stored.ArrayValue == nil {
		return nil, errUnreadable
	}
	hidden := make([]string, 0, len(stored.ArrayValue.Values))
	for _, v := range stored.ArrayValue.Values {
		if v.StringValue == nil {
			return nil, errUnreadable
		}
		hidden = append(hidden, *v.StringValue)
	}
	return hidden, nil
}

// SetHidden replaces the one field and makes the document when the person has none. It reads nothing first, so
// the last of two writes stays.
func (s *Store) SetHidden(ctx context.Context, userID string, hidden []string) error {
	if !firestorerest.ValidDocumentID(userID) {
		return chartmodels.ErrInvalidUser
	}
	array := &arrayValue{}
	for _, id := range hidden {
		array.Values = append(array.Values, value{StringValue: &id})
	}
	status, _, err := s.client.Do(ctx, http.MethodPatch, s.client.URL(usersCollection, userID)+"?updateMask.fieldPaths="+hiddenField,
		document{Fields: map[string]value{hiddenField: {ArrayValue: array}}})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &firestorerest.StatusError{Status: status}
	}
	return nil
}
