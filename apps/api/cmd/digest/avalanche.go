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
// expected, and no product means the center has none. An expired forecast goes through with its
// times, which the digest judges. The service takes no context, so a stopped run only skips the
// lookups it hasn't started.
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
		return digest.AvalancheForecast{}, digest.ErrAvalancheNone
	case err != nil:
		return digest.AvalancheForecast{}, err
	case f == nil:
		return digest.AvalancheForecast{}, errors.New("the avalanche service gave no answer")
	}
	return digest.AvalancheForecast{Published: f.PublishedTime, Expires: f.ExpiresTime}, nil
}
