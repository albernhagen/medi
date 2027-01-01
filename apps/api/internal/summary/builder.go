package summary

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"medi/internal/avalanche"
	"medi/internal/region"
	"medi/internal/timezone"
	"medi/internal/types"
	"medi/internal/weather"
)

// ForecastSource is the model forecast for a point. weather.Service satisfies it.
type ForecastSource interface {
	GetForecast(point types.ForecastPoint) (*weather.Forecast, error)
}

// DiscussionSource is the NWS forecast discussion for a point. weather.Service satisfies it.
type DiscussionSource interface {
	GetForecastDiscussion(latitude, longitude float64) (*weather.ForecastDiscussion, error)
}

// AvalancheSource is the avalanche forecast for a point, from avalanche.org or Avalanche Canada.
// avalanche.Service satisfies it.
type AvalancheSource interface {
	GetForecast(latitude, longitude float64) (*avalanche.AvalancheForecast, error)
}

// TownForecastSource is Environment Canada's town forecast and alerts. weather.TownForecastService
// satisfies it.
type TownForecastSource interface {
	GetTownForecast(latitude, longitude float64) (*weather.TownForecastReport, error)
}

// AlertSource is the National Weather Service's warnings and watches for a US point. weather.USAlertService
// satisfies it.
type AlertSource interface {
	GetAlerts(latitude, longitude float64) ([]weather.WeatherAlert, error)
}

// ObservationSource is the public reports near a point. avalanche.ReportsService satisfies it.
type ObservationSource interface {
	GetPublicReports(latitude, longitude float64) (*avalanche.PublicReports, error)
}

// LocationSource says which county and state a point is in, without asking for its elevation.
// location.Service satisfies it, with its cache.
type LocationSource interface {
	GetLocationInfo(latitude, longitude float64) (types.LocationInfo, error)
}

// Sources are the ports the builder reads. A nil source is treated as missing.
type Sources struct {
	Forecast     ForecastSource
	Discussion   DiscussionSource
	Avalanche    AvalancheSource
	TownForecast TownForecastSource
	USAlerts     AlertSource
	Observations ObservationSource
	History      HistorySource
	Locations    LocationSource
}

// Builder gathers one area's bundle.
type Builder struct {
	sources Sources
	now     func() time.Time
}

// NewBuilder returns a builder over the sources. now is the clock that decides which day is today.
func NewBuilder(sources Sources, now func() time.Time) *Builder {
	return &Builder{sources: sources, now: now}
}

// Build gathers the bundle for a point. It fails only for coordinates out of range: a source that fails
// or has nothing is marked missing in its section.
func (b *Builder) Build(point types.ForecastPoint) (*Bundle, error) {
	lat, lon := point.Coordinates.Latitude, point.Coordinates.Longitude
	if math.IsNaN(lat) || lat < -90 || lat > 90 {
		return nil, avalanche.ErrInvalidLatitude
	}
	if math.IsNaN(lon) || lon < -180 || lon > 180 {
		return nil, avalanche.ErrInvalidLongitude
	}

	bundle := &Bundle{
		Version: BundleVersion,
		Point:   roundedPoint(point),
	}

	// The avalanche zone comes from the exact point, and so does the history, which has past days' danger:
	// rounding could move an area by a zone border into the wrong zone. The zone is part of the share key.
	// Every other source is asked about the rounded point, so areas that share a key also share the content.
	var avTZ string
	bundle.Avalanche, avTZ = b.avalanche(lat, lon)
	exact := point.Coordinates
	lat, lon = bundle.Point.Latitude, bundle.Point.Longitude
	point.Coordinates = types.Coords{Latitude: lat, Longitude: lon}

	var forecast *weather.Forecast
	var forecastErr error
	if b.sources.Forecast == nil {
		forecastErr = errNoSource
	} else {
		forecast, forecastErr = b.sources.Forecast.GetForecast(point)
		if forecastErr == nil && forecast == nil {
			forecastErr = errEmpty
		}
	}

	tz := point.TimeZone
	if tz == "" && forecast != nil {
		tz = forecast.Timezone
	}
	if tz == "" {
		tz = avTZ
	}
	location, err := time.LoadLocation(tz)
	if err != nil || tz == "" {
		tz, location = "UTC", time.UTC
	}
	bundle.TimeZone = tz
	bundle.Days = dayList(b.now().In(location))

	if forecastErr != nil {
		bundle.Weather = WeatherSection{Missing: missingReason(forecastErr), Days: []WeatherDay{}}
	} else {
		bundle.Weather = MapWeather(forecast, bundle.Days)
	}

	bundle.Region = RegionUS
	if timezone.IsCanadian(tz) {
		bundle.Region = RegionCanada
	}

	if bundle.Region == RegionCanada {
		bundle.Discussion = DiscussionSection{Missing: MissingNotCovered}
		bundle.TownForecast, bundle.Alerts = b.town(lat, lon)
		bundle.Observations = b.observations(lat, lon)
	} else {
		bundle.Discussion = b.discussion(lat, lon)
		bundle.TownForecast = TownForecastSection{Missing: MissingNotCovered, Periods: []TownPeriod{}}
		bundle.Alerts = b.usAlerts(lat, lon, bundle.Avalanche.Notices)
		// avalanche.org has no observations Medi reads yet.
		bundle.Observations = ObservationsSection{Missing: MissingNoSource, Reports: []Observation{}}
	}

	bundle.History = b.history(exact.Latitude, exact.Longitude, bundle)
	bundle.MountainRegion = b.mountainRegion(lat, lon)

	bundle.ShareKey = ShareKey(bundle)
	hash, err := ContentHash(bundle)
	if err != nil {
		return nil, err
	}
	bundle.Hash = hash
	return bundle, nil
}

// avalanche returns the avalanche section and the forecast's own time zone, empty when it has none.
func (b *Builder) avalanche(lat, lon float64) (AvalancheSection, string) {
	empty := func(reason string) AvalancheSection {
		return AvalancheSection{
			Missing: reason, DangerRatings: []DangerDay{}, Problems: []Problem{},
			Summaries: []TitledText{}, Notices: []NoticeText{}, TravelAdvice: []*Text{},
		}
	}
	if b.sources.Avalanche == nil {
		return empty(MissingNoSource), ""
	}
	f, err := b.sources.Avalanche.GetForecast(lat, lon)
	if err == nil && f == nil {
		err = errEmpty
	}
	if err != nil {
		return empty(missingReason(err)), ""
	}
	return mapAvalanche(f), f.TimeZone
}

// mountainRegion is the region of the county the point is in, or nil when the lookup fails or the county
// isn't in the table. It is given the rounded point, not the county of the point the caller looked up, so
// areas that share a summary get the same region even across a county line.
func (b *Builder) mountainRegion(lat, lon float64) *region.Region {
	if b.sources.Locations == nil {
		return nil
	}
	at, err := b.sources.Locations.GetLocationInfo(lat, lon)
	if err != nil {
		return nil
	}
	in, _, ok := region.Of(at.County, at.State, at.CountryCode)
	if !ok {
		return nil
	}
	return &in
}

func (b *Builder) discussion(lat, lon float64) DiscussionSection {
	if b.sources.Discussion == nil {
		return DiscussionSection{Missing: MissingNoSource}
	}
	d, err := b.sources.Discussion.GetForecastDiscussion(lat, lon)
	if err == nil && d == nil {
		err = errEmpty
	}
	if err != nil {
		return DiscussionSection{Missing: missingReason(err)}
	}
	s := DiscussionSection{
		OfficeID:   label(d.OfficeID),
		OfficeName: label(d.OfficeName),
		IssuedAt:   timeOrNil(d.IssuedAt),
		Text:       plainText(d.Text, MaxDiscussionTextRunes),
	}
	if s.Text == nil {
		s.Missing = MissingNoData
	}
	return s
}

func (b *Builder) town(lat, lon float64) (TownForecastSection, AlertsSection) {
	town := TownForecastSection{Periods: []TownPeriod{}}
	alerts := AlertsSection{Alerts: []Alert{}}
	if b.sources.TownForecast == nil {
		town.Missing, alerts.Missing = MissingNoSource, MissingNoSource
		return town, alerts
	}
	r, err := b.sources.TownForecast.GetTownForecast(lat, lon)
	if err == nil && r == nil {
		err = errEmpty
	}
	if err != nil {
		reason := missingReason(err)
		town.Missing, alerts.Missing = reason, reason
		return town, alerts
	}

	switch {
	case r.TownErr != nil:
		town.Missing = missingReason(r.TownErr)
	case r.Town == nil:
		town.Missing = MissingNoTown
	default:
		town.Town = label(r.Town.Name)
		town.DistanceKm = int(math.Round(r.Town.DistanceKm))
		town.IssuedAt = timeOrNil(r.Town.IssuedAt)
		for _, p := range r.Town.Periods {
			if len(town.Periods) == MaxTownPeriods {
				break
			}
			town.Periods = append(town.Periods, TownPeriod{
				Name:  label(p.Name),
				Label: label(p.Label),
				Text:  plainText(p.Text, MaxTownPeriodRunes),
			})
		}
	}

	if r.AlertsErr != nil {
		alerts.Missing = missingReason(r.AlertsErr)
	} else {
		for _, a := range r.Alerts {
			alerts.Alerts = addAlert(alerts.Alerts, a, a.ExpiresAt)
		}
	}
	return town, alerts
}

// usAlerts returns the NWS warnings and watches. An avalanche one is left out when the avalanche forecast's
// own notices already have it; when they don't, such as after a failed avalanche read, it stays.
func (b *Builder) usAlerts(lat, lon float64, notices []NoticeText) AlertsSection {
	s := AlertsSection{Alerts: []Alert{}}
	if b.sources.USAlerts == nil {
		s.Missing = MissingNoSource
		return s
	}
	list, err := b.sources.USAlerts.GetAlerts(lat, lon)
	if err != nil {
		s.Missing = missingReason(err)
		return s
	}
	for _, a := range list {
		if a.Avalanche && slices.ContainsFunc(notices, func(n NoticeText) bool { return n.Kind == a.Type }) {
			continue
		}
		// An NWS message often expires hours before the event ends, when the next one is due.
		until := a.EventEndsAt
		if until == nil {
			until = a.ExpiresAt
		}
		s.Alerts = addAlert(s.Alerts, a, until)
	}
	return s
}

// addAlert adds an alert that lasts until the given time, unless the list is full.
func addAlert(list []Alert, a weather.WeatherAlert, until *time.Time) []Alert {
	if len(list) == MaxAlerts {
		return list
	}
	return append(list, Alert{
		Type:        label(a.Type),
		Name:        plainText(a.Name, MaxShortTextRunes),
		Text:        plainText(a.Text, MaxAlertTextRunes),
		PublishedAt: timePtrUTC(a.PublishedAt),
		ExpiresAt:   timePtrUTC(until),
	})
}

func (b *Builder) observations(lat, lon float64) ObservationsSection {
	s := ObservationsSection{Reports: []Observation{}}
	if b.sources.Observations == nil {
		s.Missing = MissingNoSource
		return s
	}
	r, err := b.sources.Observations.GetPublicReports(lat, lon)
	if err == nil && r == nil {
		err = errEmpty
	}
	if err != nil {
		s.Missing = missingReason(err)
		return s
	}
	s.Source = "Avalanche Canada Mountain Information Network"
	s.Total = r.Total
	for _, p := range r.Reports {
		if len(s.Reports) == MaxObservations {
			break
		}
		s.Reports = append(s.Reports, Observation{
			Date:          label(p.Date),
			DistanceMiles: p.DistanceMiles,
			SawAvalanche:  p.SawAvalanche,
			Avalanches:    len(p.Avalanches),
			Instability:   labels(p.Instability, maxLocations),
			Title:         plainText(p.Title, MaxShortTextRunes),
			Comments:      plainText(p.Comments, MaxReportTextRunes),
		})
	}
	return s
}

var (
	errNoSource = errors.New("no source")
	errEmpty    = errors.New("empty answer")
)

// missingReason turns a source's error into a fixed reason. The error's own text is never kept: it may
// hold URLs or details that would change the hash.
func missingReason(err error) string {
	switch {
	case errors.Is(err, errNoSource):
		return MissingNoSource
	case errors.Is(err, errEmpty):
		return MissingNoData
	case errors.Is(err, weather.ErrNotCovered), errors.Is(err, weather.ErrNotInCanada):
		return MissingNotCovered
	case errors.Is(err, weather.ErrNoTownNearby):
		return MissingNoTown
	case errors.Is(err, avalanche.ErrNoZone):
		return MissingNoZone
	case errors.Is(err, avalanche.ErrOffSeason):
		return MissingOffSeason
	case errors.Is(err, avalanche.ErrNoForecast):
		return MissingNoForecast
	default:
		return MissingSourceFailed
	}
}

// dayList is today and the next Days-1 days, in today's location.
func dayList(today time.Time) []string {
	y, m, d := today.Date()
	days := make([]string, 0, Days)
	for i := range Days {
		days = append(days, time.Date(y, m, d+i, 12, 0, 0, 0, today.Location()).Format(time.DateOnly))
	}
	return days
}

// roundedPoint rounds the point the way the Open-Meteo cache sends it: degrees to 0.01 (about 1.1 km)
// and elevation to the meter.
func roundedPoint(p types.ForecastPoint) Point {
	return Point{
		Latitude:   math.Round(p.Coordinates.Latitude*100) / 100,
		Longitude:  math.Round(p.Coordinates.Longitude*100) / 100,
		ElevationM: int64(math.Round(p.Elevation.Meters)),
	}
}

// PointKey names a forecast point in hundredths of a degree, such as 3790_-10771. Unlike ShareKey it has no
// avalanche zone, which can change from day to day and can't be read back from the share key's hash.
func PointKey(p Point) string {
	return fmt.Sprintf("%d_%d", int64(math.Round(p.Latitude*100)), int64(math.Round(p.Longitude*100)))
}

// ShareKey names the forecast point, its time zone and its avalanche zone, so every area with all three
// the same shares one summary. The elevation is left out: it comes from USGS or, when USGS is slow, from
// Open-Meteo, and the two differ by a few meters, which would give one place two summaries. A zone that could not be had is part of the key as its reason.
func ShareKey(b *Bundle) string {
	p, av := b.Point, b.Avalanche
	zone := "missing:" + av.Missing
	if av.Missing == "" {
		zone = av.Source + "/" + av.CenterID + "/" + av.ZoneID
	}
	key := fmt.Sprintf("v%d|%.2f,%.2f|%s|%s", shareKeyVersion, p.Latitude, p.Longitude, b.TimeZone, zone)
	sum := sha256.Sum256([]byte(key))
	return "sk2-" + hex.EncodeToString(sum[:16])
}

// ContentHash is the SHA-256 of the bundle's JSON with ShareKey and Hash left out.
func ContentHash(b *Bundle) (string, error) {
	c := *b
	c.ShareKey, c.Hash = "", ""
	data, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("failed to encode the summary bundle: %w", err)
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func timePtrUTC(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	return timeOrNil(*t)
}
