// Package chartmodels keeps which weather models a person has switched off on the forecast charts, with their
// account (MEDI-428, ADR-0950). It holds the models that are off, not the ones that are on, so a model Medi
// adds later shows for everyone.
package chartmodels

import (
	"context"
	"errors"
	"regexp"
)

// MaxHidden is the most models one choice may name. Medi has 8.
const MaxHidden = 20

var (
	// ErrInvalidModels refuses a list that is too long or names something that can't be a model id.
	ErrInvalidModels = errors.New("send at most 20 models, each an id of 1 to 64 letters and digits")
	// ErrInvalidUser means the account's ID can't name a stored document.
	ErrInvalidUser = errors.New("this account can't save a choice of models")
)

var modelID = regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`)

// Store keeps one choice per person.
type Store interface {
	// Hidden returns the ids of the models that are off: nil when the person has never saved a choice, and an
	// empty list when they chose to show every model.
	Hidden(ctx context.Context, userID string) ([]string, error)
	// SetHidden replaces the person's choice. Of two saves, the later one stays.
	SetHidden(ctx context.Context, userID string, hidden []string) error
}

// Service checks a choice before it is stored.
type Service struct {
	store Store
}

// NewService returns a Service over a store.
func NewService(store Store) *Service { return &Service{store: store} }

// Hidden returns the person's choice, as Store.Hidden does.
func (s *Service) Hidden(ctx context.Context, userID string) ([]string, error) {
	return s.store.Hidden(ctx, userID)
}

// SetHidden saves the person's choice, or returns ErrInvalidModels and saves nothing. An id Medi doesn't know
// is kept: the forecast may not return every model for every point.
func (s *Service) SetHidden(ctx context.Context, userID string, hidden []string) error {
	if len(hidden) > MaxHidden {
		return ErrInvalidModels
	}
	for _, id := range hidden {
		if !modelID.MatchString(id) {
			return ErrInvalidModels
		}
	}
	return s.store.SetHidden(ctx, userID, hidden)
}
