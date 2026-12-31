package avalanche

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"medi/internal/providers/avcan"
	"medi/internal/providers/nac"
	"medi/internal/timezone"
	"medi/internal/ttlcache"
	"time"
)

// MapLayerProvider fetches the NAC map layer with all forecast zone polygons.
type MapLayerProvider interface {
	GetMapLayer() (*nac.MapLayerResponse, error)
}

// ForecastProvider fetches an avalanche forecast, and the text of a warning, for a specific center and zone.
type ForecastProvider interface {
	GetForecast(centerId string, zoneId int) (*nac.ForecastResponse, error)
	// GetWarning fetches the warning, watch or special bulletin the map layer names as product.
	GetWarning(centerId string, zoneId int, product string) (*nac.WarningResponse, error)
}

// CanadaForecastProvider fetches Avalanche Canada's forecast for a point. A blank id in the answer
// means no Canadian zone covers the point.
type CanadaForecastProvider interface {
	GetPointForecast(latitude, longitude float64) (*avcan.PointForecastResponse, error)
}

// TimezoneProvider names a point's IANA time zone. The avalanche service uses it to tell whether a
// point is in Canada.
type TimezoneProvider interface {
	GetTimezone(latitude, longitude float64) (string, error)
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
	// ErrSourceFailed means avalanche.org or Avalanche Canada could not be reached or gave an unusable answer.
	ErrSourceFailed = errors.New("the avalanche forecast source failed")
)

const (
	// mapLayerTTL is how long the zone map is cached.
	mapLayerTTL = time.Hour
	// forecastTTL is how long a forecast is cached, never past its expiry time.
	forecastTTL = 15 * time.Minute
	// retryTTL is how long a failure, or an answer with no current forecast, is kept before asking
	// avalanche.org again.
	retryTTL = time.Minute
	// maxCachedForecasts caps the forecast cache. avalanche.org has about 100 US zones.
	maxCachedForecasts = 256
	// maxCachedCanadaPoints caps the Avalanche Canada cache, which is kept per point, not per zone.
	maxCachedCanadaPoints = 1024
)

type avalancheService struct {
	mapLayerProvider MapLayerProvider
	forecastProvider ForecastProvider
	logger           *slog.Logger
	// now returns the current time. Tests replace it so expiry does not depend on the real clock.
	now           func() time.Time
	mapLayerCache *ttlcache.Cache[*nac.MapLayerResponse]
	forecastCache *ttlcache.Cache[*nac.ForecastResponse]
	warningCache  *ttlcache.Cache[*nac.WarningResponse]
	// canadaProvider is Avalanche Canada; nil means the service asks avalanche.org only.
	canadaProvider CanadaForecastProvider
	// tz tells whether a point is in Canada; nil means no point is.
	tz          TimezoneProvider
	canadaCache *ttlcache.Cache[*avcan.PointForecastResponse]
}

// NewAvalancheService creates an avalanche service with the real avalanche.org and Avalanche Canada
// clients. tz decides whether a point is in Canada.
func NewAvalancheService(logger *slog.Logger, userAgent string, tz TimezoneProvider) Service {
	client := nac.NewClient(logger, userAgent)
	return NewAvalancheServiceWithSources(logger, client, client, avcan.NewClient(logger, userAgent), tz)
}

// NewAvalancheServiceWithSources creates an avalanche service on both sources. Tests pass fakes.
func NewAvalancheServiceWithSources(
	logger *slog.Logger,
	mapLayerProvider MapLayerProvider,
	forecastProvider ForecastProvider,
	canadaProvider CanadaForecastProvider,
	tz TimezoneProvider,
) Service {
	return NewAvalancheServiceWithClock(logger, mapLayerProvider, forecastProvider, canadaProvider, tz, time.Now)
}

// NewAvalancheServiceWithClock is NewAvalancheServiceWithSources with the clock it reads, so tests in
// other packages can build the service on fixtures without the real clock.
func NewAvalancheServiceWithClock(
	logger *slog.Logger,
	mapLayerProvider MapLayerProvider,
	forecastProvider ForecastProvider,
	canadaProvider CanadaForecastProvider,
	tz TimezoneProvider,
	now func() time.Time,
) Service {
	s := newAvalancheService(logger, mapLayerProvider, forecastProvider, now)
	s.canadaProvider = canadaProvider
	s.tz = tz
	return s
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
		mapLayerCache:    ttlcache.New[*nac.MapLayerResponse](1),
		forecastCache:    ttlcache.New[*nac.ForecastResponse](maxCachedForecasts),
		warningCache:     ttlcache.New[*nac.WarningResponse](maxCachedForecasts),
		canadaCache:      ttlcache.New[*avcan.PointForecastResponse](maxCachedCanadaPoints),
	}
}

// GetForecast retrieves an avalanche forecast for the given coordinates.
// It finds the matching forecast zone, fetches the forecast from NAC, and maps
// it to domain types. Errors: ErrInvalidLatitude or ErrInvalidLongitude for bad
// input; ErrNoZone or ErrNoForecast (ErrOffSeason) when there is nothing to
// show; ErrSourceFailed when avalanche.org fails.
//
// A point in Canada is looked up on Avalanche Canada first. A point known to be elsewhere never is, so a
// failure there doesn't touch it. When the point's time zone can't be told, Avalanche Canada is asked
// unless avalanche.org has a zone, so a Canadian point is never told it has no forecast by mistake.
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

	pointZone := s.pointZone(latitude, longitude)
	askCanada := s.canadaProvider != nil && (pointZone == "" || timezone.IsCanadian(pointZone))
	mapLayer, layerErr := s.getMapLayer()
	var zone *nac.MapLayerFeature
	if layerErr != nil {
		s.logger.Error("failed to get map layer", "error", layerErr)
		if !askCanada {
			return nil, fmt.Errorf("%w: failed to get map layer: %w", ErrSourceFailed, layerErr)
		}
	} else {
		zone = nac.FindZone(latitude, longitude, mapLayer)
		askCanada = askCanada && (pointZone != "" || zone == nil)
	}

	// A Canadian point covered by both sources gets the Canadian forecast, with a link to the other.
	if askCanada {
		resp, err := s.getCanadaForecast(latitude, longitude)
		if err != nil {
			s.logger.Error("failed to get avalanche canada forecast", "error", err)
			return nil, fmt.Errorf("%w: failed to get Avalanche Canada forecast: %w", ErrSourceFailed, err)
		}
		if canadaCovers(resp) {
			forecast := mapCanadaForecast(resp, s.now(), pointZone)
			if zone != nil {
				if u := HTTPURL(zone.Properties.Link); u != "" {
					forecast.OtherForecast = &Link{Name: zone.Properties.Name, URL: u}
				}
			}
			return forecast, nil
		}
	}
	if layerErr != nil {
		return nil, fmt.Errorf("%w: failed to get map layer: %w", ErrSourceFailed, layerErr)
	}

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
	forecast.Notices = s.zoneNotices(zone)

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

// getMapLayer returns the zone map, cached for mapLayerTTL, or a failure for retryTTL.
func (s *avalancheService) getMapLayer() (*nac.MapLayerResponse, error) {
	return s.mapLayerCache.Load("map-layer", s.now(),
		func() (*nac.MapLayerResponse, error) {
			mapLayer, err := s.mapLayerProvider.GetMapLayer()
			if err == nil && mapLayer == nil {
				err = errors.New("empty map layer")
			}
			return mapLayer, err
		},
		func(_ *nac.MapLayerResponse, err error) time.Duration {
			if err != nil {
				return retryTTL
			}
			return mapLayerTTL
		})
}

// getZoneForecast returns a zone's forecast, cached for forecastTTL but never past the
// forecast's own expiry time. A failure, an empty answer, and a forecast that has expired
// or has no expiry time are kept for retryTTL.
func (s *avalancheService) getZoneForecast(centerId string, zoneId int) (*nac.ForecastResponse, error) {
	now := s.now()
	return s.forecastCache.Load(fmt.Sprintf("%s/%d", centerId, zoneId), now,
		func() (*nac.ForecastResponse, error) {
			return s.forecastProvider.GetForecast(centerId, zoneId)
		},
		func(resp *nac.ForecastResponse, err error) time.Duration {
			if err != nil || resp == nil || resp.Id == 0 || !now.Before(resp.ExpiresTime) {
				return retryTTL
			}
			return min(forecastTTL, resp.ExpiresTime.Sub(now))
		})
}

// pointZone returns the point's IANA time zone, or "" when it can't be told.
func (s *avalancheService) pointZone(latitude, longitude float64) string {
	if s.tz == nil {
		return ""
	}
	zone, err := s.tz.GetTimezone(latitude, longitude)
	if err != nil {
		s.logger.Warn("failed to look up the point's time zone; the avalanche sources decide its country", "error", err)
		return ""
	}
	return zone
}

// getCanadaForecast returns Avalanche Canada's answer for a point, cached as canadaCacheTTL says.
func (s *avalancheService) getCanadaForecast(latitude, longitude float64) (*avcan.PointForecastResponse, error) {
	now := s.now()
	return s.canadaCache.Load(pointKey(latitude, longitude), now,
		func() (*avcan.PointForecastResponse, error) {
			resp, err := s.canadaProvider.GetPointForecast(latitude, longitude)
			if err == nil && resp == nil {
				err = errors.New("empty Avalanche Canada answer")
			}
			return resp, err
		},
		func(resp *avcan.PointForecastResponse, err error) time.Duration {
			return canadaCacheTTL(resp, err, now)
		})
}
