package main

import (
	"context"
	"strconv"
	"strings"

	"medi/internal/areas"
	"medi/internal/digest"
)

// areaLister is what savedAreas needs from firestoreareas.Store.
type areaLister interface {
	List(ctx context.Context, userID string) ([]areas.Area, error)
}

// savedAreas adapts the saved areas store to digest.Areas.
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
		out[i] = digest.Area{Name: a.Name, PlaceName: a.PlaceName, Latitude: a.Latitude, Longitude: a.Longitude,
			PortalURL: portalURL(s.portal, a.Latitude, a.Longitude)}
		if chosen := a.DefaultElevation(); chosen > 0 {
			out[i].DefaultElevationFeet = &a.Elevations[chosen].Feet
		}
	}
	return out, nil
}

// portalURL is the portal's forecast page for a point; "" when there is no portal origin. It keeps every
// digit: the page matches a saved area to within about a metre, and shows the AI summary only on a match.
func portalURL(origin string, lat, lon float64) string {
	origin = strings.TrimRight(strings.TrimSpace(origin), "/")
	if origin == "" {
		return ""
	}
	return origin + "/forecast?latitude=" + degrees(lat) + "&longitude=" + degrees(lon)
}

func degrees(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
