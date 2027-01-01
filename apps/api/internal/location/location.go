package location

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"medi/internal/providers/openmeteo"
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
	// FallbackTTL is how long an elevation from the fallback (Open-Meteo) is kept, so the better USGS
	// value replaces it soon after USGS is back.
	FallbackTTL = time.Hour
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
	// GetLocationInfo retrieves only the place a coordinate is in: it asks for no elevation and no time
	// zone, so it works when those can't be had.
	GetLocationInfo(latitude, longitude float64) (types.LocationInfo, error)
}

// ElevationProvider defines the interface for elevation data providers
type ElevationProvider interface {
	GetElevationPoint(latitude, longitude float64) (*usgs.ElevationPointAPIResponse, error)
}

// FallbackElevationProvider gives an approximate elevation, in metres, when the ElevationProvider fails.
// Open-Meteo's elevation model (a 90 m grid) satisfies it, through a client that spends the shared daily
// budget.
type FallbackElevationProvider interface {
	GetElevation(latitude, longitude float64) (meters float64, err error)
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
	fallbackElevation FallbackElevationProvider // nil: no fallback
	locationProvider  ReverseGeocodeProvider
	timeZoneProvider  TimeZoneProvider
	logger            *slog.Logger
	now               func() time.Time
	// Separate caches, so one provider failing doesn't throw away the other's answer.
	elevations *ttlcache.Cache[*elevationAnswer]
	places     *ttlcache.Cache[*openstreetmap.LookupAPIResponse]
	// siteElevations is set on a service from NewLocationServicesWithShare that spends from the share: the other
	// service's elevations, read before its own. It never adds to them, so a fallback its share refused can't
	// fail a page.
	siteElevations *ttlcache.Cache[*elevationAnswer]
}

// elevationAnswer is a point's elevation and where it came from.
type elevationAnswer struct {
	elevation types.Elevation
	source    types.ElevationSource
}

// NewLocationService creates a new location service with real provider clients. budget is the daily
// Open-Meteo budget every Open-Meteo caller shares; the elevation fallback spends from it.
func NewLocationService(logger *slog.Logger, userAgent string, timeZoneProvider TimeZoneProvider, budget *openmeteo.DailyBudget) Service {
	return NewLocationServiceWithProviders(
		logger,
		usgs.NewClient(logger, userAgent),
		openmeteo.NewBudgetedElevationClient(openmeteo.NewClient(logger, userAgent), budget),
		openstreetmap.NewClient(logger, userAgent),
		timeZoneProvider,
	)
}

// NewLocationServicesWithShare is NewLocationService and a second service whose elevation fallback spends from
// share, a share of budget, in place of budget. The second reuses every answer the first has.
func NewLocationServicesWithShare(logger *slog.Logger, userAgent string, timeZoneProvider TimeZoneProvider, budget, share *openmeteo.DailyBudget) (site, shared Service) {
	s := NewLocationService(logger, userAgent, timeZoneProvider, budget).(*locationService)
	return s, s.withFallback(openmeteo.NewBudgetedElevationClient(openmeteo.NewClient(logger, userAgent), share))
}

// withFallback is s with another fallback, sharing s's places and reading its elevations.
func (s *locationService) withFallback(fallback FallbackElevationProvider) *locationService {
	out := *s
	out.fallbackElevation = fallback
	out.siteElevations = s.elevations
	out.elevations = ttlcache.New[*elevationAnswer](MaxCachedPoints)
	return &out
}

// NewLocationServiceWithProviders creates a new location service with custom providers
// This is useful for testing with mock providers. fallbackElevation may be nil: an elevation failure is
// then a failure.
func NewLocationServiceWithProviders(
	logger *slog.Logger,
	elevationProvider ElevationProvider,
	fallbackElevation FallbackElevationProvider,
	locationProvider ReverseGeocodeProvider,
	timeZoneProvider TimeZoneProvider,
) Service {
	return &locationService{
		now:               time.Now,
		elevations:        ttlcache.New[*elevationAnswer](MaxCachedPoints),
		places:            ttlcache.New[*openstreetmap.LookupAPIResponse](MaxCachedPoints),
		logger:            logger.With("component", "location-service"),
		elevationProvider: elevationProvider,
		fallbackElevation: fallbackElevation,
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
		elevationResp *elevationAnswer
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
		locationResp, locationErr = s.loadPlace(key, now, roundedLat, roundedLon)
	}()

	// Get elevation data
	go func() {
		defer close(elevationDone)
		if s.siteElevations != nil {
			if known, ok := s.siteElevations.Get(key, now); ok {
				elevationResp = known
				return
			}
		}
		elevationResp, elevationErr = s.elevations.Load(key, now,
			func() (*elevationAnswer, error) {
				return s.fetchElevation(roundedLat, roundedLon, func() (*openstreetmap.LookupAPIResponse, error) {
					<-locationDone
					return locationResp, locationErr
				})
			},
			elevationTTL)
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
		Coordinates:     types.NewCoords(latitude, longitude),
		Elevation:       elevationResp.elevation,
		ElevationSource: elevationResp.source,
		Location:        locationInfo,
		TimeZone:        timeZone,
	}

	s.logger.Debug("successfully retrieved forecast point",
		"latitude", latitude,
		"longitude", longitude,
		"location_name", locationInfo.Name,
	)

	return forecastPoint, nil
}

// GetLocationInfo looks up the place alone, sharing GetForecastPoint's cache of places.
func (s *locationService) GetLocationInfo(latitude, longitude float64) (types.LocationInfo, error) {
	if err := validateCoordinates(latitude, longitude); err != nil {
		return types.LocationInfo{}, err
	}
	roundedLat, roundedLon := roundCoordinate(latitude), roundCoordinate(longitude)
	resp, err := s.loadPlace(fmt.Sprintf("%.5f,%.5f", roundedLat, roundedLon), s.now(), roundedLat, roundedLon)
	if err != nil {
		s.logger.Error("location provider error",
			"latitude", latitude,
			"longitude", longitude,
			"error", err,
		)
		return types.LocationInfo{}, err
	}
	if resp != nil && !isCovered(resp.Address.CountryCode) {
		return types.LocationInfo{}, ErrNotCovered
	}
	return s.translateLocationInfo(resp)
}

// loadPlace returns the place at the rounded point, from the cache or the provider.
func (s *locationService) loadPlace(key string, now time.Time, lat, lon float64) (*openstreetmap.LookupAPIResponse, error) {
	resp, err := s.places.Load(key, now,
		func() (*openstreetmap.LookupAPIResponse, error) {
			return s.locationProvider.Lookup(lat, lon)
		},
		placeTTL)
	if err != nil {
		err = fmt.Errorf("failed to get location: %w", err)
	}
	return resp, err
}

// fetchElevation asks USGS for the point's elevation. When USGS fails, it waits for the place: outside the
// US and Canada the answer is ErrNotCovered. For a covered point it then asks the fallback, and when that
// fails too it returns both errors. A place that failed or names no country isn't proof of coverage, so
// the fallback is not asked for it.
func (s *locationService) fetchElevation(lat, lon float64, place func() (*openstreetmap.LookupAPIResponse, error)) (*elevationAnswer, error) {
	resp, err := s.elevationProvider.GetElevationPoint(lat, lon)
	if err == nil && resp == nil {
		err = errors.New("elevation response is nil")
	}
	if err == nil {
		// USGS answers in feet: the client asks for units=Feet.
		return &elevationAnswer{elevation: types.NewElevationFromFeet(resp.Value), source: types.ElevationSourceUSGS}, nil
	}

	// USGS fails outside North America. If the place says the point is not covered, remember that, so a
	// repeat asks nobody.
	placeResp, placeErr := place()
	if placeErr != nil || !hasCountry(placeResp) {
		return nil, err
	}
	if !isCovered(placeResp.Address.CountryCode) {
		return nil, ErrNotCovered
	}
	if s.fallbackElevation == nil {
		return nil, err
	}
	meters, fallbackErr := s.fallbackElevation.GetElevation(lat, lon)
	if fallbackErr != nil {
		s.logger.Warn("fallback elevation failed too",
			"latitude", lat,
			"longitude", lon,
			"usgs_error", err,
			"fallback_error", fallbackErr,
		)
		// Both errors, so a caller can tell the daily limit (openmeteo.ErrDailyLimit) from another failure.
		return nil, errors.Join(err, fallbackErr)
	}
	s.logger.Warn("usgs elevation failed; using open-meteo's elevation model",
		"latitude", lat,
		"longitude", lon,
		"usgs_error", err,
		"elevation_meters", meters,
	)
	return &elevationAnswer{elevation: types.NewElevationFromMeters(meters), source: types.ElevationSourceOpenMeteo}, nil
}

// elevationTTL keeps a USGS answer and a "not covered" for 30 days, a fallback answer for an hour and a
// failure for a minute.
func elevationTTL(v *elevationAnswer, err error) time.Duration {
	switch {
	case errors.Is(err, ErrNotCovered):
		return AnswerTTL
	case err == nil && v.source == types.ElevationSourceOpenMeteo:
		return FallbackTTL
	}
	return answerTTL(v, err)
}

// translateLocationInfo converts an OpenStreetMap reverse lookup response to domain LocationInfo type
func (s *locationService) translateLocationInfo(resp *openstreetmap.LookupAPIResponse) (types.LocationInfo, error) {
	if resp == nil {
		return types.LocationInfo{}, fmt.Errorf("lookup response is nil")
	}

	return InfoFrom(resp), nil
}

// InfoFrom maps a reverse lookup answer to the domain's place, for a caller that needs no elevation.
func InfoFrom(resp *openstreetmap.LookupAPIResponse) types.LocationInfo {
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
	}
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
