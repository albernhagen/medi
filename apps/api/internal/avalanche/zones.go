package avalanche

import (
	"errors"
	"log/slog"
	"medi/internal/providers/nac"
	"sync"
	"time"
)

const (
	// zonesRefresh is how long the shared zone copy is served before avalanche.org is asked again.
	zonesRefresh = 30 * time.Minute
	// zonesRetry is the shortest gap between two calls to avalanche.org, so a failing source is
	// not asked once per request.
	zonesRetry = time.Minute
	// zonesMaxStale is how old a copy may be and still be served, marked stale, when avalanche.org fails.
	zonesMaxStale = 24 * time.Hour
)

// ErrZonesUnavailable means avalanche.org failed and there is no copy under zonesMaxStale old.
var ErrZonesUnavailable = errors.New("avalanche zone outlines are unavailable")

// ZoneMap is every US avalanche forecast zone's outline with its current danger, for the map.
type ZoneMap struct {
	Zones []ZoneOutline
	// FetchedAt is when avalanche.org gave this copy.
	FetchedAt time.Time
	// Stale is true when avalanche.org failed on the last try and this is an older copy.
	Stale bool
}

// ZoneOutline is one forecast zone's simplified outline and its current danger.
type ZoneOutline struct {
	// ID is avalanche.org's zone id.
	ID       int
	CenterID string
	// Center is the avalanche center's name.
	Center string
	// Zone is the zone's name.
	Zone string
	// Danger is the zone's single rating on avalanche.org's map. DangerNone when the center is
	// off-season, gave no rating, or the rating has expired or has no expiry time.
	Danger DangerLevel
	// Link is the center's forecast page; empty when avalanche.org gave no http(s) link.
	Link string
	// ValidUntil is when the rating expires; zero when avalanche.org gave no usable time.
	ValidUntil time.Time
	// Polygons are the outline, simplified: each polygon's first ring is its edge, the others holes.
	Polygons [][][][2]float64
}

// ZonesService gives the zone outlines with today's danger.
type ZonesService interface {
	GetZones() (*ZoneMap, error)
}

// zoneRecord is a zone as kept in the shared copy. Its danger is worked out on each request,
// because a rating can expire while the copy is still fresh.
type zoneRecord struct {
	outline   ZoneOutline
	level     DangerLevel
	offSeason bool
}

type zonesService struct {
	provider MapLayerProvider
	logger   *slog.Logger
	now      func() time.Time

	// mu is held across the call to avalanche.org, so requests that arrive together make one call.
	mu        sync.Mutex
	records   []zoneRecord
	fetchedAt time.Time
	lastTry   time.Time
}

// NewZonesService gives zone outlines from avalanche.org's map layer, with its own avalanche.org client.
func NewZonesService(logger *slog.Logger, userAgent string) ZonesService {
	return NewZonesServiceWithProvider(logger, nac.NewClient(logger, userAgent), time.Now)
}

// NewZonesServiceWithProvider is NewZonesService on a given source and clock. Tests pass fakes.
func NewZonesServiceWithProvider(logger *slog.Logger, provider MapLayerProvider, now func() time.Time) ZonesService {
	return &zonesService{provider: provider, logger: logger.With("component", "avalanche-zones"), now: now}
}

// GetZones returns the shared copy while it is under zonesRefresh old. Otherwise it asks
// avalanche.org, at most once every zonesRetry. When that fails it returns the old copy marked
// stale if it is under zonesMaxStale old, else ErrZonesUnavailable.
func (s *zonesService) GetZones() (*ZoneMap, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if s.records != nil && now.Sub(s.fetchedAt) < zonesRefresh {
		return s.view(now, false), nil
	}
	if s.lastTry.IsZero() || now.Sub(s.lastTry) >= zonesRetry {
		s.lastTry = now
		records, err := s.fetch()
		if err == nil {
			s.records, s.fetchedAt = records, now
			return s.view(now, false), nil
		}
		s.logger.Error("failed to get the avalanche zone map", "error", err)
	}
	if s.records != nil && now.Sub(s.fetchedAt) < zonesMaxStale {
		return s.view(now, true), nil
	}
	return nil, ErrZonesUnavailable
}

func (s *zonesService) fetch() ([]zoneRecord, error) {
	layer, err := s.provider.GetMapLayer()
	if err != nil {
		return nil, err
	}
	if layer == nil || len(layer.Features) == 0 {
		return nil, errors.New("empty map layer")
	}
	return buildZoneRecords(layer), nil
}

// view is the copy with each zone's danger as of now. Outlines are shared, never changed.
func (s *zonesService) view(now time.Time, stale bool) *ZoneMap {
	zones := make([]ZoneOutline, len(s.records))
	for i, r := range s.records {
		zones[i] = r.outline
		zones[i].Danger = r.dangerAt(now)
	}
	return &ZoneMap{Zones: zones, FetchedAt: s.fetchedAt, Stale: stale}
}

// dangerAt is the zone's rating if it is current at now, else DangerNone.
func (r zoneRecord) dangerAt(now time.Time) DangerLevel {
	if r.offSeason || r.outline.ValidUntil.IsZero() || !now.Before(r.outline.ValidUntil) {
		return DangerNone
	}
	return r.level
}

// buildZoneRecords turns the map layer into zones with simplified outlines. A zone with no
// outline left is skipped.
func buildZoneRecords(layer *nac.MapLayerResponse) []zoneRecord {
	records := make([]zoneRecord, 0, len(layer.Features))
	for i := range layer.Features {
		f := &layer.Features[i]
		polygons := simplifyPolygons(f.Geometry.Polygons())
		if len(polygons) == 0 {
			continue
		}
		p := f.Properties
		records = append(records, zoneRecord{
			outline: ZoneOutline{
				ID:         f.Id,
				CenterID:   p.CenterId,
				Center:     p.Center,
				Zone:       p.Name,
				Link:       httpURL(p.Link),
				ValidUntil: parseLocalTime(p.EndDate, p.Timezone),
				Polygons:   polygons,
			},
			level:     normalizeDangerLevel(p.DangerLevel),
			offSeason: p.OffSeason,
		})
	}
	return records
}

// parseLocalTime reads avalanche.org's map-layer times: a local time such as "2026-02-20T14:30:00"
// in the zone's IANA time zone, or a time with its own offset. It returns zero when it can't
// tell the time, so the rating counts as expired.
func parseLocalTime(value, zone string) time.Time {
	if value == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		return t
	}
	if zone == "" {
		return time.Time{}
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return time.Time{}
	}
	t, err := time.ParseInLocation("2006-01-02T15:04:05", value, loc)
	if err != nil {
		return time.Time{}
	}
	return t
}
