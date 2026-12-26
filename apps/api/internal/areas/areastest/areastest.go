// Package areastest has an in-memory areas.Store for tests.
package areastest

import (
	"context"
	"fmt"
	"sync"

	"medi/internal/areas"
)

// Store is an in-memory areas.Store, keyed by user ID then area ID. Set Err to make every call
// fail. It is safe for concurrent use.
type Store struct {
	mu    sync.Mutex
	Users map[string]map[string]areas.Area
	Err   error
	next  int
}

// NewStore returns an empty Store.
func NewStore() *Store { return &Store{Users: map[string]map[string]areas.Area{}} }

// List returns the user's areas, in map order.
func (s *Store) List(_ context.Context, userID string) ([]areas.Area, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return nil, s.Err
	}
	var list []areas.Area
	for _, a := range s.Users[userID] {
		list = append(list, a)
	}
	return list, nil
}

// Get returns the user's area.
func (s *Store) Get(_ context.Context, userID, areaID string) (areas.Area, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return areas.Area{}, s.Err
	}
	a, ok := s.Users[userID][areaID]
	if !ok {
		return areas.Area{}, areas.ErrNotFound
	}
	return a, nil
}

// Create saves the area under the next ID, unless the user has max areas.
func (s *Store) Create(_ context.Context, userID string, a areas.Area, max int) (areas.Area, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return areas.Area{}, s.Err
	}
	if len(s.Users[userID]) >= max {
		return areas.Area{}, areas.ErrLimitReached
	}
	s.next++
	a.ID = fmt.Sprintf("%0*d", areas.AreaIDLength, s.next)
	if s.Users[userID] == nil {
		s.Users[userID] = map[string]areas.Area{}
	}
	s.Users[userID][a.ID] = a
	return a, nil
}

// Rename changes the name of the user's area.
func (s *Store) Rename(_ context.Context, userID, areaID, name string) (areas.Area, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return areas.Area{}, s.Err
	}
	a, ok := s.Users[userID][areaID]
	if !ok {
		return areas.Area{}, areas.ErrNotFound
	}
	a.Name = name
	s.Users[userID][areaID] = a
	return a, nil
}

// Delete removes the user's area.
func (s *Store) Delete(_ context.Context, userID, areaID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return s.Err
	}
	if _, ok := s.Users[userID][areaID]; !ok {
		return areas.ErrNotFound
	}
	delete(s.Users[userID], areaID)
	return nil
}
