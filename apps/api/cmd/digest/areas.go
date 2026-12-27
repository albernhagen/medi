package main

import (
	"context"
	"fmt"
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
		out[i] = digest.Area{Name: a.Name, PlaceName: a.PlaceName, Latitude: a.Latitude, Longitude: a.Longitude,
			PortalURL: portalURL(s.portal, a.Latitude, a.Longitude)}
	}
	return out, nil
}

// portalURL is the portal's forecast page for a point; "" when there is no portal origin.
func portalURL(origin string, lat, lon float64) string {
	origin = strings.TrimRight(strings.TrimSpace(origin), "/")
	if origin == "" {
		return ""
	}
	return fmt.Sprintf("%s/forecast?latitude=%.4f&longitude=%.4f", origin, lat, lon)
}
