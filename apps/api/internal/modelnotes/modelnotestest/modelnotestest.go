// Package modelnotestest has an in-memory modelnotes.Store for tests.
package modelnotestest

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"medi/internal/modelnotes"
)

// Store is an in-memory modelnotes.Store, keyed by user ID and area ID. It knows no areas: an area with no entry
// has no notes. Set Err to make every call fail. It is safe for concurrent use.
type Store struct {
	mu    sync.Mutex
	Notes map[[2]string][]modelnotes.Note
	Err   error
	next  int
}

var _ modelnotes.Store = (*Store)(nil)

// NewStore returns an empty Store.
func NewStore() *Store { return &Store{Notes: map[[2]string][]modelnotes.Note{}} }

// List returns the area's notes in the order they were added.
func (s *Store) List(_ context.Context, userID, areaID string) ([]modelnotes.Note, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.Notes[[2]string{userID, areaID}]), s.Err
}

// Add saves the note under the next ID, unless the area has max notes.
func (s *Store) Add(_ context.Context, userID, areaID string, note modelnotes.Note, max int) (modelnotes.Note, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := [2]string{userID, areaID}
	switch {
	case s.Err != nil:
		return modelnotes.Note{}, s.Err
	case len(s.Notes[key]) >= max:
		return modelnotes.Note{}, modelnotes.ErrLimitReached
	}
	s.next++
	note.ID = fmt.Sprintf("note%d", s.next)
	s.Notes[key] = append(s.Notes[key], note)
	return note, nil
}

// Delete removes the note.
func (s *Store) Delete(_ context.Context, userID, areaID, noteID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return s.Err
	}
	key := [2]string{userID, areaID}
	at := slices.IndexFunc(s.Notes[key], func(n modelnotes.Note) bool { return n.ID == noteID })
	if at < 0 {
		return modelnotes.ErrNoteNotFound
	}
	s.Notes[key] = slices.Delete(s.Notes[key], at, at+1)
	return nil
}
