package weather

import (
	"container/list"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sync"
	"time"

	"medi/internal/providers/nws"
)

const (
	// OfficeCacheTTL is how long a point's forecast office is reused. Office areas change rarely.
	OfficeCacheTTL = 24 * time.Hour
	// DiscussionCacheTTL is how long an office's discussion text is reused. Offices write one a few times a day.
	DiscussionCacheTTL = 15 * time.Minute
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
	if latitude < -90 || latitude > 90 {
		return nil, fmt.Errorf("%w: got %.6f", ErrInvalidLatitude, latitude)
	}
	if longitude < -180 || longitude > 180 {
		return nil, fmt.Errorf("%w: got %.6f", ErrInvalidLongitude, longitude)
	}

	office, err := s.officeFor(latitude, longitude)
	if err != nil {
		return nil, err
	}

	if cached, ok := s.discussions.get(office); ok {
		return cached, nil
	}

	afdResp, err := s.forecastDiscussionProvider.GetAreaForecastDiscussion(office)
	if errors.Is(err, nws.ErrNotFound) {
		return nil, ErrNotCovered
	}
	if err != nil {
		s.logger.Error("failed to get NWS area forecast discussion", "office", office, "error", err)
		return nil, fmt.Errorf("failed to get NWS area forecast discussion: %w", err)
	}
	if afdResp == nil {
		return nil, fmt.Errorf("NWS area forecast discussion for %s was empty", office)
	}

	discussion := &ForecastDiscussion{
		OfficeID:    office,
		ProductName: afdResp.ProductName,
		IssuedAt:    afdResp.IssuanceTime,
		Text:        afdResp.ProductText,
		URL:         discussionURL(office),
	}
	s.discussions.put(office, discussion)
	return discussion, nil
}

// officeFor returns the forecast office id for a point, from the cache when it has one.
func (s *weatherService) officeFor(latitude, longitude float64) (string, error) {
	// NWS rounds points to 4 decimals (about 11 m), so the cache key does too.
	key := fmt.Sprintf("%.4f,%.4f", latitude, longitude)
	if office, ok := s.offices.get(key); ok {
		return office, nil
	}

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

	office := pointResp.Properties.Cwa
	s.offices.put(key, office)
	return office, nil
}

// ttlCache holds values for a fixed time and drops the least recently used past maxEntries.
type ttlCache[V any] struct {
	ttl        time.Duration
	maxEntries int
	now        func() time.Time

	mu      sync.Mutex
	entries map[string]*list.Element // values are *ttlEntry[V]
	order   *list.List               // most recently used at the front
}

type ttlEntry[V any] struct {
	key     string
	value   V
	expires time.Time
}

func newTTLCache[V any](ttl time.Duration, maxEntries int, now func() time.Time) *ttlCache[V] {
	return &ttlCache[V]{ttl: ttl, maxEntries: maxEntries, now: now, entries: map[string]*list.Element{}, order: list.New()}
}

func (c *ttlCache[V]) get(key string) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var zero V
	el, ok := c.entries[key]
	if !ok {
		return zero, false
	}
	e := el.Value.(*ttlEntry[V])
	if !c.now().Before(e.expires) {
		c.order.Remove(el)
		delete(c.entries, key)
		return zero, false
	}
	c.order.MoveToFront(el)
	return e.value, true
}

func (c *ttlCache[V]) put(key string, value V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	expires := c.now().Add(c.ttl)
	if el, ok := c.entries[key]; ok {
		e := el.Value.(*ttlEntry[V])
		e.value, e.expires = value, expires
		c.order.MoveToFront(el)
		return
	}
	c.entries[key] = c.order.PushFront(&ttlEntry[V]{key: key, value: value, expires: expires})
	for c.order.Len() > c.maxEntries {
		oldest := c.order.Back()
		c.order.Remove(oldest)
		delete(c.entries, oldest.Value.(*ttlEntry[V]).key)
	}
}
