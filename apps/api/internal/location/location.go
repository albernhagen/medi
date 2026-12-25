package location

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"medi/internal/providers/openstreetmap"
	"medi/internal/providers/usgs"
	"medi/internal/ttlcache"
	"medi/internal/types"
	"strings"
	"time"
)

const (
	// AnswerTTL is how long an elevation or place answer is kept. Neither changes.
	AnswerTTL = 30 * 24 * time.Hour
	// FailureTTL is how long a failed lookup is kept before the provider is asked again.
	FailureTTL = time.Minute
	// MaxCachedPoints caps each cache (elevations, places).
	MaxCachedPoints = 5000
	// coordinateScale rounds coordinates to 5 decimals, about 1 m.
	coordinateScale = 1e5
)

var (
	// ErrInvalidLatitude indicates latitude is out of valid range
	ErrInvalidLatitude = errors.New("latitude must be between -90 and 90")
	// ErrInvalidLongitude indicates longitude is out of valid range
	ErrInvalidLongitude = errors.New("longitude must be between -180 and 180")
	// ErrNotCovered indicates the point is outside the countries Medi covers (the US and Canada).
	// It is not a provider failure: callers answer it differently from a 500.
	ErrNotCovered = errors.New("point is outside the US and Canada, the only places Medi covers")
)

// Service provides location and elevation data for weather forecasting
type Service interface {
	// GetForecastPoint retrieves comprehensive location data for a given coordinate
	GetForecastPoint(latitude, longitude float64) (*types.ForecastPoint, error)
}

// ElevationProvider defines the interface for elevation data providers
type ElevationProvider interface {
	GetElevationPoint(latitude, longitude float64) (*usgs.ElevationPointAPIResponse, error)
}

// ReverseGeocodeProvider defines the interface for location data providers
type ReverseGeocodeProvider interface {
	Lookup(latitude, longitude float64) (*openstreetmap.LookupAPIResponse, error)
}

// TimeZoneProvider defines the interface for offline time zone lookup.
// timezone.Service satisfies it.
type TimeZoneProvider interface {
	GetTimezone(latitude, longitude float64) (string, error)
}

// locationService implements the Service interface
type locationService struct {
	elevationProvider ElevationProvider
	locationProvider  ReverseGeocodeProvider
	timeZoneProvider  TimeZoneProvider
	logger            *slog.Logger
	now               func() time.Time
	// Separate caches, so one provider failing doesn't throw away the other's answer.
	elevations *ttlcache.Cache[*usgs.ElevationPointAPIResponse]
	places     *ttlcache.Cache[*openstreetmap.LookupAPIResponse]
}

// NewLocationService creates a new location service with real provider clients
func NewLocationService(logger *slog.Logger, userAgent string, timeZoneProvider TimeZoneProvider) Service {
	return NewLocationServiceWithProviders(
		logger,
		usgs.NewClient(logger, userAgent),
		openstreetmap.NewClient(logger, userAgent),
		timeZoneProvider,
	)
}

// NewLocationServiceWithProviders creates a new location service with custom providers
// This is useful for testing with mock providers
func NewLocationServiceWithProviders(
	logger *slog.Logger,
	elevationProvider ElevationProvider,
	locationProvider ReverseGeocodeProvider,
	timeZoneProvider TimeZoneProvider,
) Service {
	return &locationService{
		now:               time.Now,
		elevations:        ttlcache.New[*usgs.ElevationPointAPIResponse](MaxCachedPoints),
		places:            ttlcache.New[*openstreetmap.LookupAPIResponse](MaxCachedPoints),
		logger:            logger.With("component", "location-service"),
		elevationProvider: elevationProvider,
		locationProvider:  locationProvider,
		timeZoneProvider:  timeZoneProvider,
	}
}

// GetForecastPoint retrieves comprehensive location data by calling providers in parallel
func (s *locationService) GetForecastPoint(latitude, longitude float64) (*types.ForecastPoint, error) {
	// Validate coordinates
	if err := validateCoordinates(latitude, longitude); err != nil {
		s.logger.Warn("invalid coordinates",
			"latitude", latitude,
			"longitude", longitude,
			"error", err,
		)
		return nil, err
	}

	s.logger.Debug("getting forecast point",
		"latitude", latitude,
		"longitude", longitude,
	)

	// Providers get the rounded point, so the answer always fits the cache key.
	roundedLat, roundedLon := roundCoordinate(latitude), roundCoordinate(longitude)
	key := fmt.Sprintf("%.5f,%.5f", roundedLat, roundedLon)
	now := s.now()

	var (
		elevationResp *usgs.ElevationPointAPIResponse
		locationResp  *openstreetmap.LookupAPIResponse
		elevationErr  error
		locationErr   error
	)
	locationDone := make(chan struct{})
	elevationDone := make(chan struct{})

	// Get place data. Load runs the fetch to the end in this goroutine, so it is stored
	// even if the caller has given up.
	go func() {
		defer close(locationDone)
		locationResp, locationErr = s.places.Load(key, now,
			func() (*openstreetmap.LookupAPIResponse, error) {
				return s.locationProvider.Lookup(roundedLat, roundedLon)
			},
			placeTTL)
		if locationErr != nil {
			locationErr = fmt.Errorf("failed to get location: %w", locationErr)
		}
	}()

	// Get elevation data
	go func() {
		defer close(elevationDone)
		elevationResp, elevationErr = s.elevations.Load(key, now,
			func() (*usgs.ElevationPointAPIResponse, error) {
				resp, err := s.elevationProvider.GetElevationPoint(roundedLat, roundedLon)
				if err != nil {
					// USGS fails outside North America. If the place says the point is not
					// covered, remember that, so a repeat asks nobody. A place without a country
					// (open sea, or an incomplete answer) isn't proof, so it is only a failure here.
					<-locationDone
					if locationErr == nil && hasCountry(locationResp) && !isCovered(locationResp.Address.CountryCode) {
						return nil, ErrNotCovered
					}
				}
				return resp, err
			},
			func(v *usgs.ElevationPointAPIResponse, err error) time.Duration {
				if errors.Is(err, ErrNotCovered) {
					return AnswerTTL
				}
				return answerTTL(v, err)
			})
		if elevationErr != nil && !errors.Is(elevationErr, ErrNotCovered) {
			elevationErr = fmt.Errorf("failed to get elevation: %w", elevationErr)
		}
	}()

	<-locationDone
	<-elevationDone

	// Coverage comes first. USGS fails without a clean "no data" answer outside North America, so
	// an elevation error alone can't mean "not covered"; the country code from OpenStreetMap does.
	if locationErr == nil && locationResp != nil && !isCovered(locationResp.Address.CountryCode) {
		s.logger.Info("point not covered",
			"latitude", latitude,
			"longitude", longitude,
			"country_code", locationResp.Address.CountryCode,
		)
		return nil, ErrNotCovered
	}

	// A remembered "not covered" from the elevation cache counts even if the place failed this time.
	if errors.Is(elevationErr, ErrNotCovered) {
		return nil, ErrNotCovered
	}

	// Check for errors
	if elevationErr != nil && locationErr != nil {
		s.logger.Error("multiple provider errors",
			"latitude", latitude,
			"longitude", longitude,
			"elevation_error", elevationErr,
			"location_error", locationErr,
		)
		return nil, fmt.Errorf("multiple errors: elevation: %v; location: %v", elevationErr, locationErr)
	}

	if elevationErr != nil {
		s.logger.Error("elevation provider error",
			"latitude", latitude,
			"longitude", longitude,
			"error", elevationErr,
		)
		return nil, elevationErr
	}
	if locationErr != nil {
		s.logger.Error("location provider error",
			"latitude", latitude,
			"longitude", longitude,
			"error", locationErr,
		)
		return nil, locationErr
	}

	// Translate provider responses to domain types
	elevation, err := s.translateElevation(elevationResp)
	if err != nil {
		return nil, err
	}

	locationInfo, err := s.translateLocationInfo(locationResp)
	if err != nil {
		return nil, err
	}

	timeZone, err := s.timeZoneProvider.GetTimezone(latitude, longitude)
	if err != nil {
		s.logger.Error("time zone lookup error",
			"latitude", latitude,
			"longitude", longitude,
			"error", err,
		)
		return nil, fmt.Errorf("failed to get time zone: %w", err)
	}

	forecastPoint := &types.ForecastPoint{
		Coordinates: types.NewCoords(latitude, longitude),
		Elevation:   elevation,
		Location:    locationInfo,
		TimeZone:    timeZone,
	}

	s.logger.Debug("successfully retrieved forecast point",
		"latitude", latitude,
		"longitude", longitude,
		"location_name", locationInfo.Name,
	)

	return forecastPoint, nil
}

// translateElevation converts an OpenMeteo elevation response to domain Elevation type
func (s *locationService) translateElevation(resp *usgs.ElevationPointAPIResponse) (types.Elevation, error) {
	if resp == nil {
		return types.Elevation{}, fmt.Errorf("elevation response is nil")
	}

	// OpenMeteo returns elevation in meters
	return types.NewElevationFromFeet(resp.Value), nil
}

// translateLocationInfo converts an OpenStreetMap reverse lookup response to domain LocationInfo type
func (s *locationService) translateLocationInfo(resp *openstreetmap.LookupAPIResponse) (types.LocationInfo, error) {
	if resp == nil {
		return types.LocationInfo{}, fmt.Errorf("lookup response is nil")
	}

	// Extract the display name or name as the location name
	name := resp.DisplayName
	if resp.Name != "" {
		name = resp.Name
	}

	return types.LocationInfo{
		Name:        name,
		County:      resp.Address.County,
		State:       resp.Address.State,
		Country:     resp.Address.Country,
		CountryCode: resp.Address.CountryCode,
	}, nil
}

// answerTTL keeps an answer for 30 days and a failure for a minute.
func answerTTL[V any](_ V, err error) time.Duration {
	if err != nil {
		return FailureTTL
	}
	return AnswerTTL
}

// placeTTL is answerTTL, except that a place without a country code is asked for again after a
// minute: it can be an incomplete answer, and keeping it would hide a covered point for 30 days.
func placeTTL(v *openstreetmap.LookupAPIResponse, err error) time.Duration {
	if err == nil && !hasCountry(v) {
		return FailureTTL
	}
	return answerTTL(v, err)
}

// hasCountry reports whether a place answer names a country.
func hasCountry(v *openstreetmap.LookupAPIResponse) bool {
	return v != nil && v.Address.CountryCode != ""
}

// roundCoordinate rounds to 5 decimals. Adding 0 turns -0 into 0, so keys match.
func roundCoordinate(v float64) float64 {
	return math.Round(v*coordinateScale)/coordinateScale + 0
}

// validateCoordinates checks if latitude and longitude are within valid ranges
func validateCoordinates(latitude, longitude float64) error {
	if math.IsNaN(latitude) || latitude < -90 || latitude > 90 {
		return fmt.Errorf("%w: got %.6f", ErrInvalidLatitude, latitude)
	}

	if math.IsNaN(longitude) || longitude < -180 || longitude > 180 {
		return fmt.Errorf("%w: got %.6f", ErrInvalidLongitude, longitude)
	}

	return nil
}

// isCovered reports whether an ISO 3166-1 country code is one Medi covers.
func isCovered(countryCode string) bool {
	return strings.EqualFold(countryCode, "us") || strings.EqualFold(countryCode, "ca")
}
