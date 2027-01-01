package avalanche

import (
	"errors"
	"fmt"
	"log/slog"
	"medi/internal/providers/avcan"
	"medi/internal/providers/nac"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// zonesRefresh is how long a source's shared zone copy is served before the source is asked again.
	zonesRefresh = 30 * time.Minute
	// zonesRetry is the shortest gap between two tries of one source, so a failing source is
	// not asked once per request.
	zonesRetry = time.Minute
	// zonesMaxStale is how old a copy may be and still be served, marked stale, when its source fails.
	zonesMaxStale = 24 * time.Hour
)

// ErrZonesUnavailable means every source failed and none has a copy under zonesMaxStale old.
var ErrZonesUnavailable = errors.New("avalanche zone outlines are unavailable")

// The ids of the zone sources, as ZoneOutline.Source and ZoneSource.ID give them.
const (
	ZoneSourceAvalancheOrg    = "avalanche-org"
	ZoneSourceAvalancheCanada = "avalanche-canada"
)

// ZoneMap is every US and Canadian avalanche forecast zone's outline with its current danger, for
// the map.
type ZoneMap struct {
	Zones []ZoneOutline
	// FetchedAt is when the oldest copy among the sources that gave zones was fetched.
	FetchedAt time.Time
	// Stale is true when a source failed on the last try and its zones here are an older copy.
	Stale bool
	// Sources says, for each source, whose zones these are and whether it answered.
	Sources []ZoneSource
}

// ZoneSource is one source of zones: its credit and link, and how it answered.
type ZoneSource struct {
	ID string
	// Name and URL are the source's credit and link, shown with its zones.
	Name string
	URL  string
	// FetchedAt is when this source's copy was fetched; zero when it has none to give.
	FetchedAt time.Time
	// Stale is true when the source failed on the last try and its zones are an older copy.
	Stale bool
	// Failed is true when the source failed and has no copy under zonesMaxStale old, so the map
	// has none of its zones.
	Failed bool
}

// ZoneOutline is one forecast zone's simplified outline and its current danger.
type ZoneOutline struct {
	// ID is the source's own zone id: avalanche.org's number or Avalanche Canada's area id.
	ID string
	// Source is the id of the source the zone came from.
	Source   string
	CenterID string
	// Center is the avalanche center's name.
	Center string
	// Zone is the zone's name.
	Zone string
	// State is the two-letter US state; empty for a Canadian zone.
	State string
	// Danger is the zone's single rating: avalanche.org's map rating, or the highest of Avalanche
	// Canada's three bands. DangerNone when the center is off-season, gave no rating, or the
	// rating has expired or has no expiry time.
	Danger DangerLevel
	// LaterDate is the day Danger is for, YYYY-MM-DD, when that is after today in the zone's own time zone, as
	// with a forecast published in the afternoon. Empty when Danger is today's, or there is none.
	LaterDate string
	// Link is the center's forecast page; empty when the source gave no http(s) link.
	Link string
	// ValidUntil is when the rating expires; zero when the source gave no usable time.
	ValidUntil time.Time
	// Expired is true when the center is in season and ValidUntil has passed, so a missing Danger is an old
	// one and not a zone without a rating.
	Expired bool
	// Polygons are the outline, simplified: each polygon's first ring is its edge, the others holes.
	Polygons [][][][2]float64
}

// ZonesService gives the zone outlines with today's danger.
type ZonesService interface {
	GetZones() (*ZoneMap, error)
}

// CanadaZonesProvider fetches Avalanche Canada's forecast areas and today's forecast for each.
type CanadaZonesProvider interface {
	GetForecastAreas() (*avcan.AreasResponse, error)
	GetForecastProducts() ([]avcan.PointForecastResponse, error)
}

// zoneRecord is a zone as kept in a source's copy. Its danger is worked out on each request,
// because a rating can expire while the copy is still fresh.
type zoneRecord struct {
	outline   ZoneOutline
	level     DangerLevel
	offSeason bool
	// firstDate is the day a US zone's rating is for, YYYY-MM-DD; empty when its times don't say.
	firstDate string
	// days are a Canadian zone's rated days, oldest first; nil for a US zone, which has one rating.
	days []zoneDay
	// loc is the time zone the zone's days are read in; nil when a US zone names none.
	loc *time.Location
}

// zoneDay is one day's rating of a Canadian zone: the highest of its three bands.
type zoneDay struct {
	// date is the day on the forecast's own calendar, YYYY-MM-DD.
	date  string
	level DangerLevel
}

// zoneSource is one source's shared copy and how to refresh it.
type zoneSource struct {
	id, name, url string
	fetch         func() ([]zoneRecord, error)

	// mu is held across the call to the source, so requests that arrive together make one call.
	mu        sync.Mutex
	records   []zoneRecord
	fetchedAt time.Time
	lastTry   time.Time
}

type zonesService struct {
	sources []*zoneSource
	logger  *slog.Logger
	now     func() time.Time
}

// NewZonesService gives zone outlines from avalanche.org's map layer and Avalanche Canada's
// forecast areas, each through a client of its own.
func NewZonesService(logger *slog.Logger, userAgent string) ZonesService {
	return NewZonesServiceWithSources(logger, nac.NewClient(logger, userAgent), avcan.NewClient(logger, userAgent), time.Now)
}

// NewZonesServiceWithProvider is the US zones alone on a given source and clock. Tests pass fakes.
func NewZonesServiceWithProvider(logger *slog.Logger, provider MapLayerProvider, now func() time.Time) ZonesService {
	return NewZonesServiceWithSources(logger, provider, nil, now)
}

// NewZonesServiceWithSources is NewZonesService on given sources and clock. A nil canada leaves
// the Canadian zones out. Tests pass fakes.
func NewZonesServiceWithSources(logger *slog.Logger, us MapLayerProvider, canada CanadaZonesProvider, now func() time.Time) ZonesService {
	s := &zonesService{logger: logger.With("component", "avalanche-zones"), now: now}
	s.sources = append(s.sources, &zoneSource{
		id: ZoneSourceAvalancheOrg, name: "avalanche.org", url: AvalancheOrgURL,
		fetch: func() ([]zoneRecord, error) { return fetchUSZones(us) },
	})
	if canada != nil {
		s.sources = append(s.sources, &zoneSource{
			id: ZoneSourceAvalancheCanada, name: AvalancheCanadaName, url: AvalancheCanadaURL,
			fetch: func() ([]zoneRecord, error) { return fetchCanadaZones(canada, s.logger) },
		})
	}
	return s
}

// GetZones returns every source's zones together. Each source keeps its own copy: it is served
// while under zonesRefresh old, and otherwise the source is asked, at most once every zonesRetry.
// A source that fails gives its old copy marked stale if that is under zonesMaxStale old, and
// otherwise no zones, marked failed, while the other source's zones still come back. Only when
// no source has zones to give is the answer ErrZonesUnavailable. The sources are asked at the
// same time, so a slow one does not hold the other up.
func (s *zonesService) GetZones() (*ZoneMap, error) {
	now := s.now()
	type copyOf struct {
		records []zoneRecord
		source  ZoneSource
	}
	copies := make([]copyOf, len(s.sources))
	var wg sync.WaitGroup
	for i, src := range s.sources {
		wg.Add(1)
		go func() {
			defer wg.Done()
			records, fetchedAt, stale := src.load(now, s.logger)
			copies[i] = copyOf{records: records, source: ZoneSource{
				ID: src.id, Name: src.name, URL: src.url, FetchedAt: fetchedAt, Stale: stale, Failed: records == nil,
			}}
		}()
	}
	wg.Wait()

	m := &ZoneMap{Zones: []ZoneOutline{}}
	served := 0
	for _, c := range copies {
		m.Sources = append(m.Sources, c.source)
		if c.source.Failed {
			continue
		}
		served++
		if m.FetchedAt.IsZero() || c.source.FetchedAt.Before(m.FetchedAt) {
			m.FetchedAt = c.source.FetchedAt
		}
		m.Stale = m.Stale || c.source.Stale
		for _, r := range c.records {
			// Outlines are shared, never changed.
			zone := r.outline
			zone.Danger, zone.LaterDate = r.dangerAt(now), r.laterDate(now)
			zone.Expired = !r.offSeason && !zone.ValidUntil.IsZero() && !now.Before(zone.ValidUntil)
			m.Zones = append(m.Zones, zone)
		}
	}
	if served == 0 {
		return nil, ErrZonesUnavailable
	}
	return m, nil
}

// load returns the source's copy, when it was fetched and whether it is an older copy served
// because the source failed. records is nil when the source has no copy it may serve.
func (z *zoneSource) load(now time.Time, logger *slog.Logger) (records []zoneRecord, fetchedAt time.Time, stale bool) {
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.records != nil && now.Sub(z.fetchedAt) < zonesRefresh {
		return z.records, z.fetchedAt, false
	}
	if z.lastTry.IsZero() || now.Sub(z.lastTry) >= zonesRetry {
		z.lastTry = now
		fresh, err := z.fetch()
		if err == nil {
			z.records, z.fetchedAt = fresh, now
			return z.records, z.fetchedAt, false
		}
		logger.Error("failed to get the avalanche zone map", "source", z.id, "error", err)
	}
	if z.records != nil && now.Sub(z.fetchedAt) < zonesMaxStale {
		return z.records, z.fetchedAt, true
	}
	return nil, time.Time{}, false
}

func fetchUSZones(provider MapLayerProvider) ([]zoneRecord, error) {
	layer, err := provider.GetMapLayer()
	if err != nil {
		return nil, err
	}
	if layer == nil || len(layer.Features) == 0 {
		return nil, errors.New("empty map layer")
	}
	return buildZoneRecords(layer), nil
}

// fetchCanadaZones asks for the outlines and the forecasts. Both must answer: an outline with no
// forecast has no name or rating to show.
func fetchCanadaZones(provider CanadaZonesProvider, logger *slog.Logger) ([]zoneRecord, error) {
	areas, err := provider.GetForecastAreas()
	if err != nil {
		return nil, fmt.Errorf("forecast areas: %w", err)
	}
	if areas == nil || len(areas.Features) == 0 {
		return nil, errors.New("no forecast areas")
	}
	products, err := provider.GetForecastProducts()
	if err != nil {
		return nil, fmt.Errorf("forecast products: %w", err)
	}
	records := buildCanadaZoneRecords(areas, products)
	if len(records) == 0 {
		return nil, errors.New("no forecast area has a forecast")
	}
	if len(records) < len(areas.Features) {
		logger.Warn("some Avalanche Canada forecast areas have no forecast or outline", "areas", len(areas.Features), "zones", len(records))
	}
	return records, nil
}

// dangerAt is the zone's rating if it is current at now, else DangerNone. A Canadian zone's is
// the rating of today on the forecast's own calendar. A forecast issued in the afternoon rates
// from the next day on: until midnight it has no day for today, so the first later day stands in,
// as on Avalanche Canada's own map.
func (r zoneRecord) dangerAt(now time.Time) DangerLevel {
	if r.offSeason || r.outline.ValidUntil.IsZero() || !now.Before(r.outline.ValidUntil) {
		return DangerNone
	}
	if r.days == nil {
		return r.level
	}
	today := now.In(r.loc).Format(time.DateOnly)
	for _, d := range r.days {
		if d.date >= today {
			return d.level
		}
	}
	return DangerNone
}

// laterDate is the day dangerAt's rating is for when that is after today, else "" (ZoneOutline.LaterDate).
func (r zoneRecord) laterDate(now time.Time) string {
	if r.loc == nil || !r.dangerAt(now).Rated() {
		return ""
	}
	today, date := now.In(r.loc).Format(time.DateOnly), r.firstDate
	if i := slices.IndexFunc(r.days, func(d zoneDay) bool { return d.date >= today }); i >= 0 {
		date = r.days[i].date
	}
	if date <= today {
		return ""
	}
	return date
}

// buildCanadaZoneRecords joins each forecast to its area's outline by area id, in the areas'
// order. An area with no forecast, or with no outline left after simplifying, is skipped.
func buildCanadaZoneRecords(areas *avcan.AreasResponse, products []avcan.PointForecastResponse) []zoneRecord {
	byArea := make(map[string]*avcan.PointForecastResponse, len(products))
	for i := range products {
		id := strings.TrimSpace(products[i].Area.ID)
		if _, seen := byArea[id]; id != "" && !seen {
			byArea[id] = &products[i]
		}
	}
	records := make([]zoneRecord, 0, len(areas.Features))
	for i := range areas.Features {
		area := &areas.Features[i]
		id := strings.TrimSpace(area.ID)
		product := byArea[id]
		if product == nil {
			continue
		}
		polygons := simplifyPolygons(area.Geometry.Polygons())
		if len(polygons) == 0 {
			continue
		}
		r := product.Report
		loc := time.UTC
		if l, err := time.LoadLocation(r.Timezone); err == nil && r.Timezone != "" {
			loc = l
		}
		center, centerID := strings.TrimSpace(product.Owner.Display), strings.TrimSpace(product.Owner.Value)
		if center == "" {
			center = AvalancheCanadaName
		}
		if centerID == "" {
			centerID = ZoneSourceAvalancheCanada
		}
		link := HTTPURL(product.URL)
		if link == "" {
			link = AvalancheCanadaURL
		}
		days := make([]zoneDay, 0, len(r.DangerRatings))
		for _, d := range r.DangerRatings {
			if d.Date.Value.IsZero() {
				continue
			}
			level := DangerNone
			for _, band := range []avcan.BandRating{d.Ratings.Alp, d.Ratings.Tln, d.Ratings.Btl} {
				if l, _ := CanadaBand(band); l > level {
					level = l
				}
			}
			days = append(days, zoneDay{date: d.Date.Value.In(loc).Format(time.DateOnly), level: level})
		}
		sort.SliceStable(days, func(a, b int) bool { return days[a].date < days[b].date })
		records = append(records, zoneRecord{
			outline: ZoneOutline{
				ID:         id,
				Source:     ZoneSourceAvalancheCanada,
				CenterID:   centerID,
				Center:     center,
				Zone:       strings.TrimSpace(r.Title),
				Link:       link,
				ValidUntil: r.ValidUntil.Time,
				Polygons:   polygons,
			},
			days: days,
			loc:  loc,
		})
	}
	return records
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
		until := parseLocalTime(p.EndDate, p.Timezone)
		firstDate := ""
		var loc *time.Location
		if first, ok := undatedCurrentDay(parseLocalTime(p.StartDate, p.Timezone), until, p.Timezone); ok {
			firstDate, loc = first.Format(time.DateOnly), first.Location()
		}
		records = append(records, zoneRecord{
			outline: ZoneOutline{
				ID:         strconv.Itoa(f.Id),
				Source:     ZoneSourceAvalancheOrg,
				CenterID:   p.CenterId,
				Center:     p.Center,
				Zone:       p.Name,
				State:      p.State,
				Link:       HTTPURL(p.Link),
				ValidUntil: until,
				Polygons:   polygons,
			},
			level:     normalizeDangerLevel(p.DangerLevel),
			firstDate: firstDate,
			loc:       loc,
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
