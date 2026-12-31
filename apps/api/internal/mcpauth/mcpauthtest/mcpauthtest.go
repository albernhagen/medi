// Package mcpauthtest has the fakes of mcpauth's ports and the contract every mcpauth.Store must keep.
package mcpauthtest

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"medi/internal/mcpauth"
)

// Store is an in-memory mcpauth.Store. Set Err to make every call fail.
type Store struct {
	Err error

	mu     sync.Mutex
	grants map[string]mcpauth.Grant
	reads  int
}

var _ mcpauth.Store = (*Store)(nil)

// NewStore returns an empty Store.
func NewStore() *Store { return &Store{grants: map[string]mcpauth.Grant{}} }

// Create stores the grant.
func (s *Store) Create(_ context.Context, id string, grant mcpauth.Grant) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return s.Err
	}
	if _, exists := s.grants[id]; exists {
		return errors.New("grant exists")
	}
	s.grants[id] = grant
	return nil
}

// Get returns the grant.
func (s *Store) Get(_ context.Context, id string) (mcpauth.Grant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read(id)
}

// Take returns the grant and deletes it.
func (s *Store) Take(_ context.Context, id string) (mcpauth.Grant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	grant, err := s.read(id)
	if err == nil {
		delete(s.grants, id)
	}
	return grant, err
}

// read is Get for a caller that holds the lock.
func (s *Store) read(id string) (mcpauth.Grant, error) {
	s.reads++
	if s.Err != nil {
		return mcpauth.Grant{}, s.Err
	}
	grant, ok := s.grants[id]
	if !ok {
		return mcpauth.Grant{}, mcpauth.ErrNotFound
	}
	return grant, nil
}

// Grants returns a copy of what is stored, by ID.
func (s *Store) Grants() map[string]mcpauth.Grant {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.grants)
}

// Reads counts Get and Take calls.
func (s *Store) Reads() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reads
}

// ClientID is the client Document describes.
const ClientID = "https://claude.ai/oauth/mcp-oauth-client-metadata"

// RedirectURI is one of Document's redirect URIs.
const RedirectURI = "https://claude.ai/api/mcp/auth_callback"

// Document returns a client metadata document for clientID, shaped like Claude's.
func Document(clientID string) []byte {
	raw, err := json.Marshal(map[string]any{
		"client_id":                  clientID,
		"client_name":                "Claude",
		"redirect_uris":              []string{RedirectURI, "http://localhost/callback", "http://127.0.0.1/callback"},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	})
	if err != nil {
		panic(err)
	}
	return raw
}

// RunStoreContract checks what every mcpauth.Store must do. newToken gives a token no other test uses.
func RunStoreContract(t *testing.T, store mcpauth.Store, newToken func() string) {
	ctx := context.Background()
	grant := mcpauth.Grant{
		UserID: "uid-1", Email: "friend@example.com", ClientID: ClientID,
		RedirectURI: RedirectURI, CodeChallenge: "challenge", ExpiresAt: time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC),
	}
	create := func(t *testing.T, id string, g mcpauth.Grant) {
		t.Helper()
		if err := store.Create(ctx, id, g); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("a grant reads back until it is taken, expired or not", func(t *testing.T) {
		id := mcpauth.GrantID(mcpauth.KindCode, newToken())
		create(t, id, grant)
		if got, err := store.Get(ctx, id); err != nil || got != grant {
			t.Errorf("Get = %+v, %v", got, err)
		}
		if got, err := store.Take(ctx, id); err != nil || got != grant {
			t.Errorf("Take = %+v, %v", got, err)
		}
		if _, err := store.Take(ctx, id); !errors.Is(err, mcpauth.ErrNotFound) {
			t.Errorf("second Take: %v, want ErrNotFound", err)
		}
		if _, err := store.Get(ctx, id); !errors.Is(err, mcpauth.ErrNotFound) {
			t.Errorf("Get after Take: %v, want ErrNotFound", err)
		}
	})

	t.Run("a token's grant has no code fields", func(t *testing.T) {
		id := mcpauth.GrantID(mcpauth.KindAccess, newToken())
		plain := grant
		plain.RedirectURI, plain.CodeChallenge = "", ""
		create(t, id, plain)
		if got, err := store.Get(ctx, id); err != nil || got != plain {
			t.Errorf("Get = %+v, %v", got, err)
		}
	})

	t.Run("an ID is created once", func(t *testing.T) {
		id := mcpauth.GrantID(mcpauth.KindAccess, newToken())
		create(t, id, grant)
		if err := store.Create(ctx, id, grant); err == nil {
			t.Error("the second Create gave no error")
		}
	})

	t.Run("of many takes at once, one gets the grant", func(t *testing.T) {
		id := mcpauth.GrantID(mcpauth.KindCode, newToken())
		create(t, id, grant)
		var got atomic.Int32
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				if _, err := store.Take(ctx, id); err == nil {
					got.Add(1)
				}
			})
		}
		wg.Wait()
		if got.Load() != 1 {
			t.Errorf("%d takes got the grant, want 1", got.Load())
		}
	})
}
