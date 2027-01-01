package main

import (
	"context"

	"medi/internal/alerts"
	"medi/internal/areas"
	"medi/internal/digest"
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
