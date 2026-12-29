// Package placeregistrytest has an in-memory placeregistry.Store for tests.
package placeregistrytest

import (
	"context"
	"fmt"
	"sync"

	"medi/internal/placeregistry"
)

// Store is an in-memory placeregistry.Store keyed by place ID. Set Err to make every call fail.
// Creates counts the places created. It is safe for concurrent use.
type Store struct {
	mu      sync.Mutex
	Places  map[string]placeregistry.Place
	Err     error
	Creates int
	next    int
}

// NewStore returns an empty Store.
func NewStore() *Store { return &Store{Places: map[string]placeregistry.Place{}} }

// Add saves a place under the next ID and returns it.
func (s *Store) Add(p placeregistry.Place) placeregistry.Place {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	p.ID = fmt.Sprintf("P%0*d", placeregistry.IDLength-1, s.next)
	s.Places[p.ID] = p
	return p
}

// Get returns the place.
func (s *Store) Get(_ context.Context, id string) (placeregistry.Place, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return placeregistry.Place{}, s.Err
	}
	p, ok := s.Places[id]
	if !ok {
		return placeregistry.Place{}, placeregistry.ErrNotFound
	}
	return p, nil
}

// InLatitudeBand returns the places in the band, at most limit, in map order.
func (s *Store) InLatitudeBand(_ context.Context, minLatitude, maxLatitude float64, limit int) ([]placeregistry.Place, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return nil, s.Err
	}
	var list []placeregistry.Place
	for _, p := range s.Places {
		if p.Latitude >= minLatitude && p.Latitude <= maxLatitude && len(list) < limit {
			list = append(list, p)
		}
	}
	return list, nil
}

// Create saves the place under the next ID.
func (s *Store) Create(_ context.Context, p placeregistry.Place) (placeregistry.Place, error) {
	s.mu.Lock()
	if s.Err != nil {
		s.mu.Unlock()
		return placeregistry.Place{}, s.Err
	}
	s.Creates++
	s.mu.Unlock()
	return s.Add(p), nil
}
