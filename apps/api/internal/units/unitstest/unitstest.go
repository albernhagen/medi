// Package unitstest has an in-memory units.Store for tests.
package unitstest

import (
	"context"
	"sync"

	"medi/internal/units"
)

// Store is an in-memory units.Store, keyed by user ID. Set Err to make every call fail. It is safe for
// concurrent use.
type Store struct {
	mu      sync.Mutex
	Choices map[string]units.System
	Err     error
}

var _ units.Store = (*Store)(nil)

// NewStore returns an empty Store.
func NewStore() *Store { return &Store{Choices: map[string]units.System{}} }

// Get returns the user's choice, or units.None.
func (s *Store) Get(_ context.Context, userID string) (units.System, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Choices[userID], s.Err
}

// Set saves the user's choice.
func (s *Store) Set(_ context.Context, userID string, system units.System) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err == nil {
		s.Choices[userID] = system
	}
	return s.Err
}
