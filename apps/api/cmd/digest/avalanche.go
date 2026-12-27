package main

import (
	"context"
	"errors"

	"medi/internal/avalanche"
	"medi/internal/digest"
)

// avalancheLookup adapts avalanche.Service to digest.Avalanche (MEDI-173).
type avalancheLookup struct {
	service avalanche.Service
}

// Forecast maps the service's answers to the digest's: no zone or off-season means no forecast is
// expected; no current product, or an expired one, means it is not out yet. The service takes no
// context, so a stopped run only skips the lookups it hasn't started.
func (a avalancheLookup) Forecast(ctx context.Context, latitude, longitude float64) (digest.AvalancheForecast, error) {
	if err := ctx.Err(); err != nil {
		return digest.AvalancheForecast{}, err
	}
	f, err := a.service.GetForecast(latitude, longitude)
	switch {
	// ErrOffSeason wraps ErrNoForecast, so it goes first.
	case errors.Is(err, avalanche.ErrOffSeason), errors.Is(err, avalanche.ErrNoZone):
		return digest.AvalancheForecast{}, digest.ErrNoAvalanche
	case errors.Is(err, avalanche.ErrNoForecast):
		return digest.AvalancheForecast{}, digest.ErrAvalancheNotOut
	case err != nil:
		return digest.AvalancheForecast{}, err
	case f == nil || f.Expired:
		return digest.AvalancheForecast{}, digest.ErrAvalancheNotOut
	}
	return digest.AvalancheForecast{Published: f.PublishedTime, Expires: f.ExpiresTime}, nil
}
