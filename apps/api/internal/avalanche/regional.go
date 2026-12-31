package avalanche

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"medi/internal/providers/caic"
	"medi/internal/ttlcache"
)

// RegionalDiscussionProvider reads CAIC's Regional Discussion (MEDI-84, ADR-0068).
// internal/providers/caic implements it. GetRegionalDiscussions and GetRegionalAreas return a
// *caic.StatusError for a non-200 answer.
type RegionalDiscussionProvider interface {
	GetRobots() (*caic.RobotsResponse, error)
	GetRegionalDiscussions() ([]caic.Product, error)
	GetRegionalAreas() (*caic.AreaCollection, error)
}

// RegionalDiscussion is CAIC's Regional Discussion for the region that holds a point.
type RegionalDiscussion struct {
	Title     string
	IssuedAt  time.Time
	ExpiresAt time.Time
	// Expired is true once ExpiresAt has passed, or when there is no expiry time.
	Expired bool
	// Content is HTML cut down by SanitizeHTML.
	Content string
}

// RegionalDiscussionService gives the Regional Discussion for a point. Callers decide who may see
// it; the service only fetches, caches, keeps a dated copy and keeps to CAIC's rules.
type RegionalDiscussionService interface {
	GetRegionalDiscussion(latitude, longitude float64) (*RegionalDiscussion, error)
}

var (
	// ErrDiscussionPaused means CAIC's robots.txt disallows the pages, or CAIC refused a request
	// (401, 403 or 429): Medi asks nothing of CAIC for a day. It is an answer, not a failure.
	ErrDiscussionPaused = errors.New("CAIC asked not to be fetched: paused for a day")
	// ErrNoDiscussion means no Regional Discussion region holds the point.
	ErrNoDiscussion = errors.New("no CAIC regional discussion covers this point")
)

const (
	// regionalPause is how long Medi stops asking CAIC after a refusal or a robots.txt rule.
	regionalPause = 24 * time.Hour
	// regionalRetry is the shortest gap between two tries of the same request, failures included.
	regionalRetry = time.Hour
	// regionalAreasTTL is how long the region outlines are kept.
	regionalAreasTTL = 24 * time.Hour
	// regionalRobotsTTL is how long the robots.txt answer is kept.
	regionalRobotsTTL = 24 * time.Hour
	// regionalTextMaxTTL caps how long the text is kept when CAIC gives a far expiry time.
	regionalTextMaxTTL = 24 * time.Hour
	// regionalTitle is used when CAIC gives no title.
	regionalTitle = "Regional Discussion"
)

// The requests robots.txt is checked against, as the client sends them.
var regionalPaths = []string{
	caic.ProductsPath + "?includeExpired=true&productType=regionaldiscussion",
	caic.AreasPath + "?includeExpired=true&productType=regionaldiscussion",
}

type regionalService struct {
	provider  RegionalDiscussionProvider
	history   DiscussionStore
	userAgent string
	logger    *slog.Logger
	now       func() time.Time

	// One entry each: the two answers cover all of Colorado, so they are kept once, not per point.
	robots   *ttlcache.Cache[bool]
	areas    *ttlcache.Cache[*caic.AreaCollection]
	products *ttlcache.Cache[[]caic.Product]

	mu          sync.Mutex
	pausedUntil time.Time
}

// NewRegionalDiscussionService reads CAIC's site with the API's normal User-Agent and keeps a copy of
// each answer in history.
func NewRegionalDiscussionService(logger *slog.Logger, userAgent string, history DiscussionStore) RegionalDiscussionService {
	return NewRegionalDiscussionServiceWithProvider(logger, caic.NewClient(logger, userAgent), history, userAgent, time.Now)
}

// NewRegionalDiscussionServiceWithProvider takes the provider, store and clock. userAgent picks the
// robots.txt group that applies. Tests pass fakes.
func NewRegionalDiscussionServiceWithProvider(logger *slog.Logger, provider RegionalDiscussionProvider, history DiscussionStore, userAgent string, now func() time.Time) RegionalDiscussionService {
	return &regionalService{
		provider:  provider,
		history:   history,
		userAgent: userAgent,
		logger:    logger.With("component", "caic-regional-discussion"),
		now:       now,
		robots:    ttlcache.New[bool](1),
		areas:     ttlcache.New[*caic.AreaCollection](1),
		products:  ttlcache.New[[]caic.Product](1),
	}
}

// GetRegionalDiscussion returns the discussion for the region that holds the point. It reads
// robots.txt first. Errors: ErrInvalidLatitude or ErrInvalidLongitude; ErrDiscussionPaused while
// CAIC has asked not to be fetched; ErrNoDiscussion; ErrSourceFailed when CAIC failed.
func (s *regionalService) GetRegionalDiscussion(latitude, longitude float64) (*RegionalDiscussion, error) {
	if math.IsNaN(latitude) || latitude < -90 || latitude > 90 {
		return nil, ErrInvalidLatitude
	}
	if math.IsNaN(longitude) || longitude < -180 || longitude > 180 {
		return nil, ErrInvalidLongitude
	}
	now := s.now()
	if s.paused(now) {
		return nil, ErrDiscussionPaused
	}

	allowed, err := s.robots.Load("robots", now, s.fetchRobots, func(_ bool, err error) time.Duration {
		if err != nil {
			return retryOrPause(err)
		}
		return regionalRobotsTTL
	})
	if err != nil {
		return nil, s.failed(now, "robots.txt", err)
	}
	if !allowed {
		s.pause(now, "robots.txt disallows the regional discussion pages")
		return nil, ErrDiscussionPaused
	}

	areas, err := s.areas.Load("areas", now, s.provider.GetRegionalAreas, func(a *caic.AreaCollection, err error) time.Duration {
		if err != nil {
			return retryOrPause(err)
		}
		return regionalAreasTTL
	})
	if err == nil && areas == nil {
		err = errors.New("empty areas answer")
	}
	if err != nil {
		return nil, s.failed(now, "areas", err)
	}
	areaID := ""
	for _, f := range areas.Features {
		if f.Properties.ID != "" && f.Geometry.Contains(latitude, longitude) {
			areaID = f.Properties.ID
			break
		}
	}
	if areaID == "" {
		return nil, ErrNoDiscussion
	}

	fetched := false // true only for the caller that asked CAIC, so each answer is saved once
	products, err := s.products.Load("products", now, func() ([]caic.Product, error) {
		fetched = true
		return s.provider.GetRegionalDiscussions()
	}, func(p []caic.Product, err error) time.Duration {
		if err != nil {
			return retryOrPause(err)
		}
		return textTTL(p, now)
	})
	if err != nil {
		return nil, s.failed(now, "regional discussions", err)
	}
	if fetched {
		// After Load, so callers waiting for the same text don't wait for the save.
		s.saveDiscussions(products)
	}
	var found *caic.Product
	for i := range products {
		p := &products[i]
		if p.AreaID == areaID && (found == nil || p.IssueDateTime.After(found.IssueDateTime)) {
			found = p
		}
	}
	if found == nil {
		return nil, ErrNoDiscussion
	}
	return mapRegionalDiscussion(found, now), nil
}

// fetchRobots reads robots.txt: true when it lets Medi read both pages. A 401, 403 or 429 is a
// refusal; any other 4xx means there is no rule; a 5xx or no answer is a failure.
func (s *regionalService) fetchRobots() (bool, error) {
	resp, err := s.provider.GetRobots()
	if err != nil {
		return false, err
	}
	if resp == nil {
		return false, errors.New("empty robots.txt answer")
	}
	switch {
	case refused(resp.StatusCode):
		return false, &caic.StatusError{StatusCode: resp.StatusCode}
	case resp.StatusCode == http.StatusOK:
		for _, path := range regionalPaths {
			if !RobotsAllows(resp.Body, s.userAgent, path) {
				return false, nil
			}
		}
		return true, nil
	case resp.StatusCode >= 400 && resp.StatusCode < 500:
		return true, nil
	default:
		return false, fmt.Errorf("robots.txt answered HTTP %d", resp.StatusCode)
	}
}

// failed turns a fetch error into ErrDiscussionPaused for a refusal, or ErrSourceFailed.
func (s *regionalService) failed(now time.Time, what string, err error) error {
	if isRefusal(err) {
		s.pause(now, "CAIC refused the "+what+" request")
		return ErrDiscussionPaused
	}
	s.logger.Warn("failed to read the CAIC regional discussion", "request", what, "error", err)
	return fmt.Errorf("%w: CAIC %s: %w", ErrSourceFailed, what, err)
}

func (s *regionalService) paused(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return now.Before(s.pausedUntil)
}

func (s *regionalService) pause(now time.Time, why string) {
	s.mu.Lock()
	until := now.Add(regionalPause)
	newPause := !now.Before(s.pausedUntil)
	if until.After(s.pausedUntil) {
		s.pausedUntil = until
	}
	s.mu.Unlock()
	if newPause {
		s.logger.Warn("stopped reading CAIC's site for a day", "reason", why)
	}
}

func refused(status int) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusTooManyRequests
}

func isRefusal(err error) bool {
	var se *caic.StatusError
	return errors.As(err, &se) && refused(se.StatusCode)
}

// retryOrPause is how long a failed request is kept: a day for a refusal, else an hour.
func retryOrPause(err error) time.Duration {
	if isRefusal(err) {
		return regionalPause
	}
	return regionalRetry
}

// textTTL keeps the text until the earliest expiry in it, but at least an hour and at most a day.
func textTTL(products []caic.Product, now time.Time) time.Duration {
	var earliest time.Time
	for _, p := range products {
		if p.ExpiryDateTime.IsZero() {
			continue
		}
		if earliest.IsZero() || p.ExpiryDateTime.Before(earliest) {
			earliest = p.ExpiryDateTime
		}
	}
	if earliest.IsZero() {
		return regionalRetry
	}
	return min(max(earliest.Sub(now), regionalRetry), regionalTextMaxTTL)
}

func mapRegionalDiscussion(p *caic.Product, now time.Time) *RegionalDiscussion {
	title := regionalTitle
	for _, t := range []string{p.PublicTitle, p.Title, p.Headline} {
		// CAIC sends "Central Mountains Regional Discussion"; the page's heading says the rest.
		if t = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(t), regionalTitle)); t != "" {
			title = t
			break
		}
	}
	return &RegionalDiscussion{
		Title:     title,
		IssuedAt:  p.IssueDateTime,
		ExpiresAt: p.ExpiryDateTime,
		Expired:   p.ExpiryDateTime.IsZero() || !now.Before(p.ExpiryDateTime),
		Content:   SanitizeHTML(p.Message),
	}
}
