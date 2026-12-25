package avalanche

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"medi/internal/providers/nac"
	"time"
)

// MapLayerProvider fetches the NAC map layer with all forecast zone polygons.
type MapLayerProvider interface {
	GetMapLayer() (*nac.MapLayerResponse, error)
}

// ForecastProvider fetches an avalanche forecast for a specific center and zone.
type ForecastProvider interface {
	GetForecast(centerId string, zoneId int) (*nac.ForecastResponse, error)
}

// Service provides avalanche forecast data.
type Service interface {
	GetForecast(latitude, longitude float64) (*AvalancheForecast, error)
}

var (
	// ErrInvalidLatitude indicates latitude is out of valid range.
	ErrInvalidLatitude = errors.New("latitude must be between -90 and 90")
	// ErrInvalidLongitude indicates longitude is out of valid range.
	ErrInvalidLongitude = errors.New("longitude must be between -180 and 180")
	// ErrNoZone means no avalanche forecast zone covers the point. It is an answer, not a failure.
	ErrNoZone = errors.New("no avalanche forecast zone covers this point")
	// ErrNoForecast means a zone covers the point but has no forecast now. It is an answer, not a failure.
	ErrNoForecast = errors.New("no avalanche forecast is published for this zone")
	// ErrOffSeason is the ErrNoForecast case where the center says it is off-season.
	ErrOffSeason = fmt.Errorf("the avalanche center is off-season: %w", ErrNoForecast)
	// ErrSourceFailed means avalanche.org could not be reached or gave an unusable answer.
	ErrSourceFailed = errors.New("the avalanche forecast source failed")
)

const (
	// mapLayerTTL is how long the zone map is cached.
	mapLayerTTL = time.Hour
	// forecastTTL is how long a forecast is cached, never past its expiry time.
	forecastTTL = 15 * time.Minute
	// maxCachedForecasts caps the forecast cache. avalanche.org has about 100 US zones.
	maxCachedForecasts = 256
)

type avalancheService struct {
	mapLayerProvider MapLayerProvider
	forecastProvider ForecastProvider
	logger           *slog.Logger
	// now returns the current time. Tests replace it so expiry does not depend on the real clock.
	now           func() time.Time
	mapLayerCache *ttlCache[*nac.MapLayerResponse]
	forecastCache *ttlCache[*nac.ForecastResponse]
}

// NewAvalancheService creates a new avalanche service with a real NAC client.
func NewAvalancheService(logger *slog.Logger, userAgent string) Service {
	client := nac.NewClient(logger, userAgent)
	return NewAvalancheServiceWithProviders(logger, client, client)
}

// NewAvalancheServiceWithProviders creates a new avalanche service with custom providers.
// This is useful for testing with mock providers.
func NewAvalancheServiceWithProviders(
	logger *slog.Logger,
	mapLayerProvider MapLayerProvider,
	forecastProvider ForecastProvider,
) Service {
	return newAvalancheService(logger, mapLayerProvider, forecastProvider, time.Now)
}

func newAvalancheService(
	logger *slog.Logger,
	mapLayerProvider MapLayerProvider,
	forecastProvider ForecastProvider,
	now func() time.Time,
) *avalancheService {
	return &avalancheService{
		mapLayerProvider: mapLayerProvider,
		forecastProvider: forecastProvider,
		logger:           logger.With("component", "avalanche-service"),
		now:              now,
		mapLayerCache:    newTTLCache[*nac.MapLayerResponse](1),
		forecastCache:    newTTLCache[*nac.ForecastResponse](maxCachedForecasts),
	}
}

// GetForecast retrieves an avalanche forecast for the given coordinates.
// It finds the matching forecast zone, fetches the forecast from NAC, and maps
// it to domain types. Errors: ErrInvalidLatitude or ErrInvalidLongitude for bad
// input; ErrNoZone or ErrNoForecast (ErrOffSeason) when there is nothing to
// show; ErrSourceFailed when avalanche.org fails.
func (s *avalancheService) GetForecast(latitude, longitude float64) (*AvalancheForecast, error) {
	if math.IsNaN(latitude) || latitude < -90 || latitude > 90 {
		return nil, ErrInvalidLatitude
	}
	if math.IsNaN(longitude) || longitude < -180 || longitude > 180 {
		return nil, ErrInvalidLongitude
	}

	s.logger.Debug("getting avalanche forecast",
		"latitude", latitude,
		"longitude", longitude,
	)

	mapLayer, err := s.getMapLayer()
	if err != nil {
		s.logger.Error("failed to get map layer", "error", err)
		return nil, fmt.Errorf("%w: failed to get map layer: %w", ErrSourceFailed, err)
	}

	zone := nac.FindZone(latitude, longitude, mapLayer)
	if zone == nil {
		s.logger.Debug("no avalanche forecast zone found for coordinates",
			"latitude", latitude,
			"longitude", longitude,
		)
		return nil, ErrNoZone
	}

	s.logger.Debug("found forecast zone",
		"zone_id", zone.Id,
		"zone_name", zone.Properties.Name,
		"center_id", zone.Properties.CenterId,
	)

	forecastResp, err := s.getZoneForecast(zone.Properties.CenterId, zone.Id)
	if err != nil {
		s.logger.Error("failed to get forecast",
			"center_id", zone.Properties.CenterId,
			"zone_id", zone.Id,
			"error", err,
		)
		return nil, fmt.Errorf("%w: failed to get forecast: %w", ErrSourceFailed, err)
	}

	noForecast := ErrNoForecast
	if zone.Properties.OffSeason {
		noForecast = ErrOffSeason
	}
	kind, ok := productKind(forecastResp)
	if !ok {
		return nil, noForecast
	}

	forecast := mapForecastResponse(zone, forecastResp, s.now())
	forecast.Kind = kind
	// Some centers publish while their zone is still marked off-season, so the mark only wins once
	// the last product has expired.
	if zone.Properties.OffSeason && forecast.Expired {
		return nil, ErrOffSeason
	}

	s.logger.Debug("successfully mapped avalanche forecast",
		"zone_name", forecast.Zone.Name,
		"center_id", forecast.Center.Id,
		"expired", forecast.Expired,
		"danger_ratings", len(forecast.DangerRatings),
		"problems", len(forecast.Problems),
	)

	return forecast, nil
}

// productKind returns what a center published, and false when that is nothing Medi can show.
func productKind(resp *nac.ForecastResponse) (ProductKind, bool) {
	if resp == nil || resp.Id == 0 {
		return "", false
	}
	switch resp.ProductType {
	case "", string(KindForecast):
		return KindForecast, true
	case string(KindSummary):
		return KindSummary, true
	default:
		return "", false
	}
}

// getMapLayer returns the zone map, cached for mapLayerTTL.
func (s *avalancheService) getMapLayer() (*nac.MapLayerResponse, error) {
	const key = "map-layer"
	now := s.now()
	if cached, ok := s.mapLayerCache.get(key, now); ok {
		return cached, nil
	}
	mapLayer, err := s.mapLayerProvider.GetMapLayer()
	if err != nil {
		return nil, err
	}
	if mapLayer == nil {
		return nil, errors.New("empty map layer")
	}
	s.mapLayerCache.set(key, mapLayer, now.Add(mapLayerTTL), now)
	return mapLayer, nil
}

// getZoneForecast returns a zone's forecast, cached for forecastTTL but never
// past the forecast's own expiry time. Empty answers are not cached.
func (s *avalancheService) getZoneForecast(centerId string, zoneId int) (*nac.ForecastResponse, error) {
	key := fmt.Sprintf("%s/%d", centerId, zoneId)
	now := s.now()
	if cached, ok := s.forecastCache.get(key, now); ok {
		return cached, nil
	}
	resp, err := s.forecastProvider.GetForecast(centerId, zoneId)
	if err != nil {
		return nil, err
	}
	if resp != nil && resp.Id != 0 && !resp.ExpiresTime.IsZero() {
		until := now.Add(forecastTTL)
		if resp.ExpiresTime.Before(until) {
			until = resp.ExpiresTime
		}
		s.forecastCache.set(key, resp, until, now)
	}
	return resp, nil
}
