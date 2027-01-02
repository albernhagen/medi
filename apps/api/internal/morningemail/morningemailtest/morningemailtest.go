// Package morningemailtest has an in-memory morningemail.Store for tests.
package morningemailtest

import (
	"context"
	"sync"

	"medi/internal/morningemail"
)

// Store is an in-memory morningemail.Store, keyed by user ID. Set Err to make every call fail, or Errs for one
// user's. It is safe for concurrent use.
type Store struct {
	mu    sync.Mutex
	Saved map[string]morningemail.Settings
	Err   error
	Errs  map[string]error
}

var _ morningemail.Store = (*Store)(nil)

// NewStore returns an empty Store.
func NewStore() *Store { return &Store{Saved: map[string]morningemail.Settings{}} }

func (s *Store) fails(userID string) error {
	if s.Err != nil {
		return s.Err
	}
	return s.Errs[userID]
}

// Get returns what the user saved.
func (s *Store) Get(_ context.Context, userID string) (morningemail.Settings, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.fails(userID); err != nil {
		return morningemail.Settings{}, false, err
	}
	settings, saved := s.Saved[userID]
	return settings, saved, nil
}

// Set saves the user's settings.
func (s *Store) Set(_ context.Context, userID string, settings morningemail.Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.fails(userID); err != nil {
		return err
	}
	s.Saved[userID] = settings
	return nil
}
