package main

import (
	"context"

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
}

func (s savedAreas) List(ctx context.Context, userID string) ([]digest.Area, error) {
	list, err := s.store.List(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]digest.Area, len(list))
	for i, a := range list {
		out[i] = digest.Area{Name: a.Name, PlaceName: a.PlaceName, Latitude: a.Latitude, Longitude: a.Longitude}
	}
	return out, nil
}
