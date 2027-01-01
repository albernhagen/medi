package main

import (
	"context"
	"fmt"

	"medi/internal/alerts"
	"medi/internal/areas"
	"medi/internal/digest"
	"medi/internal/units"
)

// areaLister is what savedAreas needs from firestoreareas.Store.
type areaLister interface {
	List(ctx context.Context, userID string) ([]areas.Area, error)
}

// savedAreas adapts the saved areas store to digest.Areas. Each area's daily email choice (MEDI-582) comes
// with the area, so it costs no read of its own.
type savedAreas struct {
	store areaLister
	// portal is the portal's origin, such as https://medi.example, with no trailing slash.
	portal string
}

func (s savedAreas) List(ctx context.Context, userID string) ([]digest.Area, error) {
	list, err := s.store.List(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]digest.Area, len(list))
	for i, a := range list {
		a = areas.WithOwnElevation(a)
		out[i] = digest.Area{ID: a.ID, Name: a.Name, PlaceName: a.PlaceName, Latitude: a.Latitude, Longitude: a.Longitude,
			PortalURL: digest.AreaURL(s.portal, a.Latitude, a.Longitude),
			EmailOff:  !a.Alerts.Choices()[alerts.Daily].Email, ChoiceUnread: a.DailyEmailUnread}
		if chosen := a.DefaultElevation(); chosen > 0 {
			out[i].DefaultElevationFeet = &a.Elevations[chosen].Feet
		}
	}
	return out, nil
}

// recipientUnits answers digest.Units with the rule GET /me follows (units.Decide). It reads the choices
// alone: the areas are the email's own, which the run already has.
type recipientUnits struct {
	store units.Store
	zones zoneFinder
}

// zoneFinder is what recipientUnits needs from timezone.Service.
type zoneFinder interface {
	GetTimezone(latitude, longitude float64) (string, error)
}

// Metric follows the first account with a saved choice, and asks for no other after it; with none, the rule
// for the areas in the email. A choice or a time zone that can't be read is an error.
func (r recipientUnits) Metric(ctx context.Context, userIDs []string, list []digest.Area) (bool, error) {
	for _, id := range userIDs {
		choice, err := r.store.Get(ctx, id)
		if err != nil {
			return false, fmt.Errorf("read the choice of units: %w", err)
		}
		if choice != units.None {
			return units.Decide(choice, nil) == units.Metric, nil
		}
	}
	zones := make([]string, len(list))
	for i, a := range list {
		zone, err := r.zones.GetTimezone(a.Latitude, a.Longitude)
		if err != nil {
			// Not wrapped: its text holds the saved point.
			return false, fmt.Errorf("no time zone for one of %d saved areas", len(list))
		}
		zones[i] = zone
	}
	return units.Decide(units.None, zones) == units.Metric, nil
}
