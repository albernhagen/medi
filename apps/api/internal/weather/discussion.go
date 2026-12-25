package weather

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"time"

	"medi/internal/providers/nws"
)

const (
	// OfficeCacheTTL is how long a point's forecast office is reused. Office areas change rarely.
	OfficeCacheTTL = 24 * time.Hour
	// DiscussionCacheTTL is how long an office's discussion text is reused. Offices write one a few times a day.
	DiscussionCacheTTL = 15 * time.Minute
	// retryTTL is how long a failure, or an office with no text, is kept before NWS is asked again.
	retryTTL = time.Minute
	// MaxCachedOffices bounds the point-to-office cache (one entry per point, to 4 decimals).
	MaxCachedOffices = 1000
	// MaxCachedDiscussions bounds the text cache. NWS has about 120 offices; a text is a few KB.
	MaxCachedDiscussions = 200
)

var (
	// ErrNotCovered means the National Weather Service does not cover the point. It is not a failure:
	// callers answer it differently from a 500.
	ErrNotCovered = errors.New("the National Weather Service does not cover this point")
	// ErrInvalidLatitude indicates latitude is out of valid range.
	ErrInvalidLatitude = errors.New("latitude must be between -90 and 90")
	// ErrInvalidLongitude indicates longitude is out of valid range.
	ErrInvalidLongitude = errors.New("longitude must be between -180 and 180")
)

// ForecastDiscussion is the Area Forecast Discussion an NWS office wrote for its region.
type ForecastDiscussion struct {
	// OfficeID is the forecast office, such as "GJT".
	OfficeID string
	// ProductName is NWS's name for the product, such as "Area Forecast Discussion".
	ProductName string
	// IssuedAt is when the office issued the text.
	IssuedAt time.Time
	// Text is the whole product exactly as NWS sent it, line breaks and spacing included.
	Text string
	// URL links to the original on forecast.weather.gov.
	URL string
}

// officeIDPattern accepts the 3 or 4 letter office ids NWS uses. Anything else is not put in a URL.
var officeIDPattern = regexp.MustCompile(`^[A-Za-z]{3,4}$`)

// discussionURL is the link to the office's discussion on the NWS site.
func discussionURL(office string) string {
	q := url.QueryEscape(office)
	return fmt.Sprintf("https://forecast.weather.gov/product.php?site=%s&issuedby=%s&product=AFD", q, q)
}

// GetForecastDiscussion returns the forecast discussion for the point's NWS office. It returns
// ErrNotCovered when NWS has no office for the point (a 404), and any other error is a failure.
func (s *weatherService) GetForecastDiscussion(latitude, longitude float64) (*ForecastDiscussion, error) {
	if math.IsNaN(latitude) || latitude < -90 || latitude > 90 {
		return nil, fmt.Errorf("%w: got %.6f", ErrInvalidLatitude, latitude)
	}
	if math.IsNaN(longitude) || longitude < -180 || longitude > 180 {
		return nil, fmt.Errorf("%w: got %.6f", ErrInvalidLongitude, longitude)
	}

	office, err := s.officeFor(latitude, longitude)
	if err != nil {
		return nil, err
	}

	return s.discussions.Load(office, s.now(),
		func() (*ForecastDiscussion, error) { return s.fetchDiscussion(office) },
		func(_ *ForecastDiscussion, err error) time.Duration {
			if err != nil {
				return retryTTL
			}
			return DiscussionCacheTTL
		})
}

func (s *weatherService) fetchDiscussion(office string) (*ForecastDiscussion, error) {
	afdResp, err := s.forecastDiscussionProvider.GetAreaForecastDiscussion(office)
	if errors.Is(err, nws.ErrNotFound) {
		return nil, ErrNotCovered
	}
	if err != nil {
		s.logger.Error("failed to get NWS area forecast discussion", "office", office, "error", err)
		return nil, fmt.Errorf("failed to get NWS area forecast discussion: %w", err)
	}
	if afdResp == nil || afdResp.ProductText == "" {
		return nil, fmt.Errorf("NWS area forecast discussion for %s was empty", office)
	}
	return &ForecastDiscussion{
		OfficeID:    office,
		ProductName: afdResp.ProductName,
		IssuedAt:    afdResp.IssuanceTime,
		Text:        afdResp.ProductText,
		URL:         discussionURL(office),
	}, nil
}

// officeFor returns the forecast office id for a point, from the cache when it has one. "Not covered" is kept
// as long as an office is.
func (s *weatherService) officeFor(latitude, longitude float64) (string, error) {
	// NWS rounds points to 4 decimals (about 11 m), so the cache key does too.
	key := fmt.Sprintf("%.4f,%.4f", latitude, longitude)
	return s.offices.Load(key, s.now(),
		func() (string, error) { return s.fetchOffice(latitude, longitude) },
		func(_ string, err error) time.Duration {
			if err != nil && !errors.Is(err, ErrNotCovered) {
				return retryTTL
			}
			return OfficeCacheTTL
		})
}

func (s *weatherService) fetchOffice(latitude, longitude float64) (string, error) {
	pointResp, err := s.forecastDiscussionProvider.GetPoint(latitude, longitude)
	if errors.Is(err, nws.ErrNotFound) {
		return "", ErrNotCovered
	}
	if err != nil {
		s.logger.Error("failed to get NWS point data", "latitude", latitude, "longitude", longitude, "error", err)
		return "", fmt.Errorf("failed to get NWS point data: %w", err)
	}
	if pointResp == nil || !officeIDPattern.MatchString(pointResp.Properties.Cwa) {
		return "", errors.New("NWS point data has no usable forecast office")
	}

	return pointResp.Properties.Cwa, nil
}
