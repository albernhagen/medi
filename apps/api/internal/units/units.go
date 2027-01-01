// Package units holds which units each account reads Medi in (MEDI-897, ADR-0385): inches or metric. It owns
// the rule and the Store and Areas ports; internal/units/firestoreunits keeps the choice on the account's
// Firestore document.
package units

import (
	"context"
	"errors"
	"fmt"
	"time"

	"medi/internal/timezone"
)

// System is a set of units to write numbers in.
type System string

const (
	// Imperial is inches, feet, °F and mph.
	Imperial System = "imperial"
	// Metric is centimetres, metres, °C and km/h.
	Metric System = "metric"
	// None is an account that has chosen nothing.
	None System = ""
)

// MaxWait is the longest For waits for the choice and the saved areas together.
const MaxWait = 2 * time.Second

var (
	// ErrInvalid means the units are not one of the two systems.
	ErrInvalid = errors.New("units must be imperial or metric")
	// ErrInvalidUser means the signed-in user's ID can't be a Firestore document ID.
	ErrInvalidUser = errors.New("this user ID can't hold a choice of units")
)

// Parse reads exactly "imperial" or "metric"; anything else is ErrInvalid.
func Parse(s string) (System, error) {
	switch u := System(s); u {
	case Imperial, Metric:
		return u, nil
	}
	return None, ErrInvalid
}

// Store is the port for the choices. Every method is scoped to one user.
type Store interface {
	// Get returns the user's choice, or None.
	Get(ctx context.Context, userID string) (System, error)
	// Set saves the user's choice and changes nothing else the account holds.
	Set(ctx context.Context, userID string, system System) error
}

// Areas is the port for where the user's saved areas are.
type Areas interface {
	// Zones returns the IANA time zone of each of the user's saved areas.
	Zones(ctx context.Context, userID string) ([]string, error)
}

// Decide is the rule for an account's units: the choice; else metric when there are saved areas and all are
// in Canada; else inches.
func Decide(choice System, areaZones []string) System {
	if choice != None {
		return choice
	}
	for _, zone := range areaZones {
		if !timezone.IsCanadian(zone) {
			return Imperial
		}
	}
	if len(areaZones) == 0 {
		return Imperial
	}
	return Metric
}

// Service reads and saves accounts' units.
type Service struct {
	store Store
	areas Areas
}

// NewService returns a Service.
func NewService(store Store, areas Areas) *Service {
	return &Service{store: store, areas: areas}
}

// For is the user's units. It always returns a system to use: with an error, or after MaxWait, that is
// Imperial.
func (s *Service) For(ctx context.Context, userID string) (System, error) {
	ctx, cancel := context.WithTimeout(ctx, MaxWait)
	defer cancel()
	type answer struct {
		system System
		err    error
	}
	// Read on the side, so a read that is slow to notice the deadline can't hold the caller past it.
	done := make(chan answer, 1)
	go func() {
		system, err := s.read(ctx, userID)
		done <- answer{system, err}
	}()
	select {
	case a := <-done:
		return a.system, a.err
	case <-ctx.Done():
		return Imperial, fmt.Errorf("work out the units: %w", ctx.Err())
	}
}

// read asks for the saved areas only when there is no choice.
func (s *Service) read(ctx context.Context, userID string) (System, error) {
	choice, err := s.store.Get(ctx, userID)
	if err != nil {
		return Imperial, fmt.Errorf("read the choice of units: %w", err)
	}
	if choice != None {
		return Decide(choice, nil), nil
	}
	zones, err := s.areas.Zones(ctx, userID)
	if err != nil {
		return Imperial, fmt.Errorf("read the saved areas for the units: %w", err)
	}
	return Decide(None, zones), nil
}

// Set checks and saves the user's choice. ErrInvalid changes nothing.
func (s *Service) Set(ctx context.Context, userID, units string) (System, error) {
	system, err := Parse(units)
	if err != nil {
		return None, err
	}
	if err := s.store.Set(ctx, userID, system); err != nil {
		return None, err
	}
	return system, nil
}
