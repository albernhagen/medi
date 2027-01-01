// Package modelnotes holds a person's dated notes on how each weather model has done at one of their saved areas
// (MEDI-429, ADR-0960). It owns the rules and the Store and Areas ports; internal/modelnotes/firestoremodelnotes
// keeps the notes in Firestore. Nothing in Medi changes a forecast or its weighting because of a note.
//
// A note's text is private: no error here holds it, so no log can.
package modelnotes

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// MaxNotes is the most notes one area can have.
	MaxNotes = 100
	// MaxTextLength is the longest a note's text can be, in characters, once trimmed.
	MaxTextLength = 500
)

var (
	// ErrInvalidText means the text is empty or too long once trimmed.
	ErrInvalidText = fmt.Errorf("a note must be 1 to %d characters", MaxTextLength)
	// ErrInvalidModel means the model is not one of the forecast's.
	ErrInvalidModel = errors.New("the model must be one of the forecast's models")
	// ErrInvalidDate means the date is not a calendar day.
	ErrInvalidDate = errors.New("the date must be a day written as YYYY-MM-DD")
	// ErrFutureDate means the date is after today where the area is.
	ErrFutureDate = errors.New("the date can't be after today at the area")
	// ErrLimitReached means the area has MaxNotes notes.
	ErrLimitReached = fmt.Errorf("this area already has %d notes", MaxNotes)
	// ErrAreaNotFound means the user has no such area; another user's looks the same.
	ErrAreaNotFound = errors.New("no such area")
	// ErrNoteNotFound means the area has no such note, or the user has no such area.
	ErrNoteNotFound = errors.New("no such note")
	// ErrInvalidUser means the signed-in user's ID can't be a Firestore document ID.
	ErrInvalidUser = errors.New("this user ID can't hold notes")
)

// Note is one dated note on one model.
type Note struct {
	ID string
	// Model is the model's ID, such as "EcmwIfs".
	Model string
	// Date is the day the note is about, where the area is, as YYYY-MM-DD.
	Date      string
	Text      string
	CreatedAt time.Time
}

// Store is the port for the notes. Every method is scoped to one user's area.
type Store interface {
	// List returns the area's notes in any order.
	List(ctx context.Context, userID, areaID string) ([]Note, error)
	// Add saves the note under a new ID. In one step with the save it checks that the area exists, else
	// ErrAreaNotFound, and that it has fewer than max notes, else ErrLimitReached.
	Add(ctx context.Context, userID, areaID string, note Note, max int) (Note, error)
	// Delete removes one note; a missing one, or one of an area the user doesn't have, is ErrNoteNotFound.
	Delete(ctx context.Context, userID, areaID, noteID string) error
}

// Areas is the port for the user's saved areas.
type Areas interface {
	// Zone returns the area's IANA time zone, or ErrAreaNotFound when the user has no such area.
	Zone(ctx context.Context, userID, areaID string) (string, error)
}

// Service reads and changes notes.
type Service struct {
	store  Store
	areas  Areas
	models []string
	now    func() time.Time
}

// NewService returns a Service. models are the IDs of the forecast's models.
func NewService(store Store, areas Areas, models []string, now func() time.Time) *Service {
	return &Service{store: store, areas: areas, models: models, now: now}
}

// List returns the area's notes, newest date first and, within a date, the newest written first, with the area's
// time zone.
func (s *Service) List(ctx context.Context, userID, areaID string) ([]Note, string, error) {
	zone, err := s.areas.Zone(ctx, userID, areaID)
	if err != nil {
		return nil, "", err
	}
	notes, err := s.store.List(ctx, userID, areaID)
	if err != nil {
		return nil, "", err
	}
	slices.SortFunc(notes, func(a, b Note) int {
		if byDate := strings.Compare(b.Date, a.Date); byDate != 0 {
			return byDate
		}
		if byTime := b.CreatedAt.Compare(a.CreatedAt); byTime != 0 {
			return byTime
		}
		return strings.Compare(a.ID, b.ID)
	})
	return notes, zone, nil
}

// Add checks and saves a note. An error means nothing was saved.
func (s *Service) Add(ctx context.Context, userID, areaID string, note Note) (Note, error) {
	zone, err := s.areas.Zone(ctx, userID, areaID)
	if err != nil {
		return Note{}, err
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		return Note{}, fmt.Errorf("the area's time zone: %w", err)
	}
	now := s.now()
	note.Text = strings.TrimSpace(note.Text)
	if length := utf8.RuneCountInString(note.Text); length == 0 || length > MaxTextLength {
		return Note{}, ErrInvalidText
	}
	if !slices.Contains(s.models, note.Model) {
		return Note{}, ErrInvalidModel
	}
	if _, err := time.Parse(time.DateOnly, note.Date); err != nil {
		return Note{}, ErrInvalidDate
	}
	if note.Date > now.In(location).Format(time.DateOnly) {
		return Note{}, ErrFutureDate
	}
	note.CreatedAt = now.UTC()
	return s.store.Add(ctx, userID, areaID, note, MaxNotes)
}

// Delete removes one of the user's notes.
func (s *Service) Delete(ctx context.Context, userID, areaID, noteID string) error {
	return s.store.Delete(ctx, userID, areaID, noteID)
}
