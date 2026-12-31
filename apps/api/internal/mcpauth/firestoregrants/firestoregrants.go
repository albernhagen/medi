// Package firestoregrants is the adapter for mcpauth.Store (MEDI-830, ADR-0333): each code or token is the
// Firestore document mcpGrants/{kind}-{hex SHA-256 of the token}, holding userId, email, clientId, expiresAt
// and, on a code, redirectUri and codeChallenge. The token itself is never stored. expiresAt is a timestamp, so
// a Firestore TTL policy can delete old grants.
package firestoregrants

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/mcpauth"
)

const collection = "mcpGrants"

// Store keeps grants in Firestore.
type Store struct {
	client *firestorerest.Client
}

var _ mcpauth.Store = (*Store)(nil)

// New returns a Store over a Firestore client.
func New(client *firestorerest.Client) *Store { return &Store{client: client} }

type value struct {
	StringValue    *string `json:"stringValue,omitempty"`
	TimestampValue *string `json:"timestampValue,omitempty"`
}

func fields(g mcpauth.Grant) map[string]value {
	expiresAt := g.ExpiresAt.UTC().Format(time.RFC3339Nano)
	f := map[string]value{"expiresAt": {TimestampValue: &expiresAt}}
	for name, text := range map[string]string{
		"userId": g.UserID, "email": g.Email, "clientId": g.ClientID,
		"redirectUri": g.RedirectURI, "codeChallenge": g.CodeChallenge,
	} {
		if text != "" {
			f[name] = value{StringValue: &text}
		}
	}
	return f
}

func toGrant(raw json.RawMessage) (mcpauth.Grant, error) {
	var f map[string]value
	if err := json.Unmarshal(raw, &f); err != nil {
		return mcpauth.Grant{}, errors.New("firestore grant document could not be read")
	}
	text := func(name string) string {
		if v := f[name].StringValue; v != nil {
			return *v
		}
		return ""
	}
	g := mcpauth.Grant{
		UserID: text("userId"), Email: text("email"), ClientID: text("clientId"),
		RedirectURI: text("redirectUri"), CodeChallenge: text("codeChallenge"),
	}
	if v := f["expiresAt"].TimestampValue; v != nil {
		g.ExpiresAt, _ = time.Parse(time.RFC3339Nano, *v)
	}
	if g.UserID == "" || g.Email == "" || g.ClientID == "" || g.ExpiresAt.IsZero() {
		return mcpauth.Grant{}, errors.New("firestore grant document is missing a field")
	}
	return g, nil
}

// Create stores a new grant.
func (s *Store) Create(ctx context.Context, id string, grant mcpauth.Grant) error {
	target := s.client.URL(collection, id) + "?currentDocument.exists=false"
	status, _, err := s.client.Do(ctx, http.MethodPatch, target, map[string]any{"fields": fields(grant)})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &firestorerest.StatusError{Status: status}
	}
	return nil
}

// Get returns the grant, or mcpauth.ErrNotFound.
func (s *Store) Get(ctx context.Context, id string) (mcpauth.Grant, error) {
	docs, err := s.client.GetDocuments(ctx, collection, []string{id})
	if err != nil {
		return mcpauth.Grant{}, err
	}
	raw, ok := docs[id]
	if !ok {
		return mcpauth.Grant{}, mcpauth.ErrNotFound
	}
	return toGrant(raw)
}

// Take reads and deletes the grant in one transaction, so of two calls at once only one gets it.
func (s *Store) Take(ctx context.Context, id string) (mcpauth.Grant, error) {
	name := s.client.Name(collection, id)
	var taken mcpauth.Grant
	err := s.client.RunInTransaction(ctx, func(tx firestorerest.Tx) ([]firestorerest.Write, error) {
		status, body, err := s.client.Do(ctx, http.MethodPost, s.client.ActionURL("batchGet"),
			map[string]any{"documents": []string{name}, "transaction": tx.ID})
		switch {
		case err != nil:
			return nil, err
		case firestorerest.Contention(status):
			return nil, firestorerest.ErrContention
		case status != http.StatusOK:
			return nil, &firestorerest.StatusError{Status: status}
		}
		var entries []struct {
			Found *struct {
				Fields json.RawMessage `json:"fields"`
			} `json:"found"`
			Missing string `json:"missing"`
		}
		if err := json.Unmarshal(body, &entries); err != nil {
			return nil, errors.New("firestore batchGet answer could not be read")
		}
		for _, e := range entries {
			if e.Found != nil {
				if taken, err = toGrant(e.Found.Fields); err != nil {
					return nil, err
				}
				return []firestorerest.Write{{"delete": name}}, nil
			}
			if e.Missing == name {
				return nil, mcpauth.ErrNotFound
			}
		}
		return nil, errors.New("firestore batchGet answer has no grant")
	})
	if err != nil {
		return mcpauth.Grant{}, err
	}
	return taken, nil
}
