package weather

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"medi/internal/config"
	"medi/internal/providers/eccc"
	"medi/internal/timezone"
	"medi/internal/ttlcache"
)

const (
	// TownForecastCacheTTL is how long a point's nearest town forecast is reused.
	TownForecastCacheTTL = 15 * time.Minute
	// AlertCacheTTL is how long a point's alerts are reused. Alerts change faster than forecasts.
	AlertCacheTTL = 5 * time.Minute
	// MaxCachedTownCells bounds the town forecast and alert caches, one entry per cell.
	MaxCachedTownCells = 1000

	// townCellDegrees is the size of the cells lookups are shared in, so points close together, or one
	// point typed with more decimals, never cost a new call. The nearest town and the alerts are still
	// worked out for the exact point.
	townCellDegrees = 0.1
	// townCellRadiusKm is a little over the distance from a cell's centre to its corner at the equator.
	townCellRadiusKm = 8.0

	// MountainWeatherForecastURL is Avalanche Canada's Mountain Weather Forecast. It has no API: link only.
	MountainWeatherForecastURL = "https://www.avalanche.ca/weather/forecast"
	// ECCCCredit is the credit line Environment Canada's licence asks for.
	ECCCCredit = "Data Source: Environment and Climate Change Canada"
	// ECCCLicenceURL is Environment Canada's open data licence.
	ECCCLicenceURL = "https://eccc-msc.github.io/open-data/licence/readme_en"

	earthRadiusKm = 6371.0088
	// kmPerDegreeLat is a little under the real 111.2 km, so the "box holds the circle" test errs small.
	kmPerDegreeLat = 110.0
)

// townSearchSteps are the half-heights, in degrees of latitude, of the boxes searched for a town, smallest
// first. Towns are far apart in the north: near White Pass a 2 by 5 degree box holds only three.
var townSearchSteps = []float64{0.25, 0.75, 1.5, 3.0}

var (
	// ErrNotInCanada means the point is outside Canada, so Environment Canada does not cover it.
	ErrNotInCanada = errors.New("the point is outside Canada, the only place Environment Canada covers")
	// ErrNoTownNearby means no town forecast was found within the largest search box.
	ErrNoTownNearby = errors.New("no Environment Canada town forecast near this point")
)

// TownForecastProvider is Environment Canada's open data API.
type TownForecastProvider interface {
	GetCityPages(west, south, east, north float64) (*eccc.CityPageResponse, error)
	GetAlerts(west, south, east, north float64) (*eccc.AlertResponse, error)
}

// TownForecastService returns Environment Canada's nearest town forecast and the alerts for a Canadian point.
type TownForecastService interface {
	// GetTownForecast returns ErrNotInCanada outside Canada and ErrInvalidLatitude or ErrInvalidLongitude
	// for coordinates out of range. Otherwise it returns a report: a failed town lookup or alert lookup is
	// in the report, never an error, so one failing does not hide the other.
	GetTownForecast(latitude, longitude float64) (*TownForecastReport, error)
}

// CanadaAlertService returns Environment Canada's alerts for a Canadian point without the town forecast, which
// costs up to 4 more calls. USAlertService is its US counterpart.
type CanadaAlertService interface {
	// GetAlerts returns the alerts in force at the point, warnings first; an empty list means Environment
	// Canada answered and has none. Its errors are GetTownForecast's, and any other when they could not be read.
	GetAlerts(latitude, longitude float64) ([]WeatherAlert, error)
}

// EnvironmentCanadaService is both services over one cache of alerts.
type EnvironmentCanadaService interface {
	TownForecastService
	CanadaAlertService
}

// TownForecastReport is what Environment Canada says near a point.
type TownForecastReport struct {
	// Town is the nearest town forecast. It is nil when TownErr is set.
	Town *TownForecast
	// TownErr is ErrNoTownNearby when no town was found, or the failure.
	TownErr error
	// Alerts are the alerts whose area holds the point. It is nil when AlertsErr is set.
	Alerts []WeatherAlert
	// AlertsErr is set when the alert lookup failed. Then Alerts says nothing about whether there are any.
	AlertsErr error
}

// TownForecast is one town's text forecast, word for word, in metric units. It is a valley forecast for the
// town, never the forecast for the point.
type TownForecast struct {
	ID         string
	Name       string
	Region     string
	Latitude   float64
	Longitude  float64
	DistanceKm float64
	IssuedAt   time.Time
	URL        string
	Periods    []TownForecastPeriod
}

// TownForecastPeriod is one period's text.
type TownForecastPeriod struct {
	// Name is the period's name, such as "Today" or "Tonight".
	Name string
	// Label is the day it falls on, such as "Friday".
	Label string
	// Text is Environment Canada's text, unchanged.
	Text string
}

type townForecastService struct {
	provider TownForecastProvider
	tz       timezone.Service
	logger   *slog.Logger
	now      func() time.Time
	// towns holds, per cell, every town that is the nearest one for some point in the cell.
	towns *ttlcache.Cache[[]TownForecast]
	// alerts holds, per cell, the alerts whose area touches the cell.
	alerts *ttlcache.Cache[*eccc.AlertResponse]
}

// NewTownForecastService builds the service on the real Environment Canada client.
func NewTownForecastService(cfg *config.Config, logger *slog.Logger) (EnvironmentCanadaService, error) {
	tzSvc, err := timezone.NewService()
	if err != nil {
		return nil, fmt.Errorf("failed to create timezone service: %w", err)
	}
	return newTownForecastService(eccc.NewClient(logger, cfg.App.UserAgent), tzSvc, logger, time.Now), nil
}

// NewTownForecastServiceWithProvider builds the service on any provider, for tests.
func NewTownForecastServiceWithProvider(provider TownForecastProvider, tz timezone.Service, logger *slog.Logger) TownForecastService {
	return NewTownForecastServiceWithClock(provider, tz, logger, time.Now)
}

// NewTownForecastServiceWithClock is NewTownForecastServiceWithProvider with the clock it reads, for tests
// in other packages.
func NewTownForecastServiceWithClock(provider TownForecastProvider, tz timezone.Service, logger *slog.Logger, now func() time.Time) TownForecastService {
	return newTownForecastService(provider, tz, logger, now)
}

// NewCanadaAlertService builds the alerts-only service on any provider and clock.
func NewCanadaAlertService(provider TownForecastProvider, tz timezone.Service, logger *slog.Logger, now func() time.Time) CanadaAlertService {
	return newTownForecastService(provider, tz, logger, now)
}

func newTownForecastService(provider TownForecastProvider, tz timezone.Service, logger *slog.Logger, now func() time.Time) *townForecastService {
	return &townForecastService{
		provider: provider,
		tz:       tz,
		logger:   logger.With("component", "town-forecast-service"),
		now:      now,
		towns:    ttlcache.New[[]TownForecast](MaxCachedTownCells),
		alerts:   ttlcache.New[*eccc.AlertResponse](MaxCachedTownCells),
	}
}

func validateCoordinates(latitude, longitude float64) error {
	if math.IsNaN(latitude) || latitude < -90 || latitude > 90 {
		return fmt.Errorf("%w: got %.6f", ErrInvalidLatitude, latitude)
	}
	if math.IsNaN(longitude) || longitude < -180 || longitude > 180 {
		return fmt.Errorf("%w: got %.6f", ErrInvalidLongitude, longitude)
	}
	return nil
}

// covered returns an error for a point that Environment Canada is never asked about.
func (s *townForecastService) covered(latitude, longitude float64) error {
	if err := validateCoordinates(latitude, longitude); err != nil {
		return err
	}
	if zone, err := s.tz.GetTimezone(latitude, longitude); err != nil || !timezone.IsCanadian(zone) {
		return ErrNotInCanada
	}
	return nil
}

func (s *townForecastService) GetAlerts(latitude, longitude float64) ([]WeatherAlert, error) {
	if err := s.covered(latitude, longitude); err != nil {
		return nil, err
	}
	return s.alertsAt(latitude, longitude, s.now())
}

// alertsAt is the point's alerts from its cell's answer, cached or new.
func (s *townForecastService) alertsAt(latitude, longitude float64, now time.Time) ([]WeatherAlert, error) {
	row, col := townCell(latitude, longitude)
	resp, err := s.alerts.Load(cellKey(row, col), now,
		func() (*eccc.AlertResponse, error) { return s.fetchAlerts(row, col) },
		func(_ *eccc.AlertResponse, err error) time.Duration {
			if err != nil {
				return retryTTL
			}
			return AlertCacheTTL
		})
	if err != nil {
		return nil, err
	}
	// Mapped on every answer, so a cached alert goes as soon as it expires.
	return mapAlerts(latitude, longitude, resp, now), nil
}

func (s *townForecastService) GetTownForecast(latitude, longitude float64) (*TownForecastReport, error) {
	if err := s.covered(latitude, longitude); err != nil {
		return nil, err
	}

	row, col := townCell(latitude, longitude)
	now := s.now()
	report := &TownForecastReport{}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		towns, err := s.towns.Load(cellKey(row, col), now,
			func() ([]TownForecast, error) { return s.fetchTowns(row, col) },
			func(_ []TownForecast, err error) time.Duration {
				if err != nil && !errors.Is(err, ErrNoTownNearby) {
					return retryTTL
				}
				return TownForecastCacheTTL
			})
		if err != nil {
			report.TownErr = err
			return
		}
		report.Town = nearestTown(latitude, longitude, towns)
	}()
	go func() {
		defer wg.Done()
		report.Alerts, report.AlertsErr = s.alertsAt(latitude, longitude, now)
	}()
	wg.Wait()
	return report, nil
}

// townCell returns the cell that holds the point: its centre is (row, col) * townCellDegrees.
func townCell(latitude, longitude float64) (row, col int) {
	return int(math.Round(latitude / townCellDegrees)), int(math.Round(longitude / townCellDegrees))
}

// cellKey is the cell's key in both caches.
func cellKey(row, col int) string { return fmt.Sprintf("%d,%d", row, col) }

// fetchTowns searches growing boxes around the cell's centre and returns every town that could be the
// nearest one for a point in the cell: a town more than two cell radiuses further from the centre than the
// nearest never is. When such a town could still sit outside the box, the box grows.
func (s *townForecastService) fetchTowns(row, col int) ([]TownForecast, error) {
	latitude, longitude := float64(row)*townCellDegrees, float64(col)*townCellDegrees
	var towns []TownForecast
	for _, half := range townSearchSteps {
		west, south, east, north := searchBox(latitude, longitude, half)
		resp, err := s.provider.GetCityPages(west, south, east, north)
		if err != nil {
			s.logger.Error("failed to get environment canada town forecasts", "latitude", latitude, "longitude", longitude, "error", err)
			return nil, fmt.Errorf("failed to get Environment Canada town forecasts: %w", err)
		}
		towns = mapTowns(resp)
		nearest := nearestTown(latitude, longitude, towns)
		if nearest == nil {
			continue
		}
		reach := nearest.DistanceKm + 2*townCellRadiusKm
		if reach <= half*kmPerDegreeLat || half == townSearchSteps[len(townSearchSteps)-1] {
			var near []TownForecast
			for _, t := range towns {
				if distanceKm(latitude, longitude, t.Latitude, t.Longitude) <= reach {
					near = append(near, t)
				}
			}
			return near, nil
		}
	}
	return nil, ErrNoTownNearby
}

// searchBox returns a box around the point that holds a circle of about half*110 km. Longitude degrees are
// widened by the cosine at the box's poleward edge, where they are shortest.
func searchBox(latitude, longitude, half float64) (west, south, east, north float64) {
	c := math.Cos((math.Abs(latitude) + half) * math.Pi / 180)
	if c < 0.1 {
		c = 0.1
	}
	lonHalf := half / c
	return math.Max(longitude-lonHalf, -180), math.Max(latitude-half, -90),
		math.Min(longitude+lonHalf, 180), math.Min(latitude+half, 90)
}

// nearestTown returns a copy of the town closest to the point by great-circle distance, with DistanceKm
// set, or nil when there are none.
func nearestTown(latitude, longitude float64, towns []TownForecast) *TownForecast {
	best, bestKm := -1, 0.0
	for i, t := range towns {
		if km := distanceKm(latitude, longitude, t.Latitude, t.Longitude); best < 0 || km < bestKm {
			best, bestKm = i, km
		}
	}
	if best < 0 {
		return nil
	}
	town := towns[best]
	town.DistanceKm = math.Round(bestKm*10) / 10
	return &town
}

// mapTowns maps every usable town.
func mapTowns(resp *eccc.CityPageResponse) []TownForecast {
	if resp == nil {
		return nil
	}
	var towns []TownForecast
	for i := range resp.Features {
		if t := mapTown(&resp.Features[i]); t != nil {
			towns = append(towns, *t)
		}
	}
	return towns
}

// mapTown returns nil for a town with no position, no issue time or no forecast text.
func mapTown(f *eccc.CityPageFeature) *TownForecast {
	p := f.Properties
	if len(f.Geometry.Coordinates) < 2 {
		return nil
	}
	lon, lat := f.Geometry.Coordinates[0], f.Geometry.Coordinates[1]
	if validateCoordinates(lat, lon) != nil || strings.TrimSpace(p.Name.En) == "" {
		return nil
	}
	issued, ok := parseTime(p.ForecastGroup.Timestamp.En)
	if !ok {
		if issued, ok = parseTime(p.LastUpdated); !ok {
			return nil
		}
	}
	var periods []TownForecastPeriod
	for _, fc := range p.ForecastGroup.Forecasts {
		if fc.TextSummary.En == "" {
			continue
		}
		periods = append(periods, TownForecastPeriod{
			Name:  fc.Period.TextForecastName.En,
			Label: fc.Period.Value.En,
			Text:  fc.TextSummary.En,
		})
	}
	if len(periods) == 0 {
		return nil
	}
	id := p.Identifier
	if id == "" {
		id = f.ID
	}
	return &TownForecast{
		ID:        id,
		Name:      p.Name.En,
		Region:    p.Region.En,
		Latitude:  lat,
		Longitude: lon,
		IssuedAt:  issued,
		URL:       townURL(p.URL.En, lat, lon),
		Periods:   periods,
	}
}

// townURL keeps Environment Canada's link only when it points at weather.gc.ca over HTTPS. Otherwise it
// builds the same page's link from the town's position.
func townURL(raw string, lat, lon float64) string {
	if u, err := url.Parse(raw); err == nil && u.Scheme == "https" &&
		(u.Hostname() == "weather.gc.ca" || strings.HasSuffix(u.Hostname(), ".weather.gc.ca")) {
		return u.String()
	}
	return fmt.Sprintf("https://weather.gc.ca/en/location/index.html?coords=%.3f,%.3f", lat, lon)
}

func distanceKm(lat1, lon1, lat2, lon2 float64) float64 {
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLon := (lon2 - lon1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earthRadiusKm * math.Asin(math.Min(1, math.Sqrt(a)))
}

func parseTime(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, s)
	return t, err == nil
}

func timePtr(s string) *time.Time {
	if t, ok := parseTime(s); ok {
		return &t
	}
	return nil
}

// fetchAlerts returns the alerts whose area touches the cell.
func (s *townForecastService) fetchAlerts(row, col int) (*eccc.AlertResponse, error) {
	latitude, longitude := float64(row)*townCellDegrees, float64(col)*townCellDegrees
	half := townCellDegrees / 2
	resp, err := s.provider.GetAlerts(longitude-half, latitude-half, longitude+half, latitude+half)
	if err != nil {
		s.logger.Error("failed to get environment canada alerts", "latitude", latitude, "longitude", longitude, "error", err)
		return nil, fmt.Errorf("failed to get Environment Canada alerts: %w", err)
	}
	if resp == nil {
		return nil, errors.New("the Environment Canada alert response was empty")
	}
	if n := warningsWithoutLevel(resp); n > 0 {
		s.logger.Warn("environment canada sent warnings with no colour level, so a rise in level can't be seen; check the name of the risk_colour_en field",
			"warnings", n, "latitude", latitude, "longitude", longitude)
	}
	return resp, nil
}

// warningsWithoutLevel counts the warnings in force with no colour Medi can read, in the field or in the name.
func warningsWithoutLevel(resp *eccc.AlertResponse) int {
	n := 0
	for _, f := range resp.Features {
		p := f.Properties
		if !strings.EqualFold(p.AlertType, "warning") || strings.EqualFold(strings.TrimSpace(p.StatusEn), "ended") {
			continue
		}
		if _, colour := splitRiskColour(p.AlertNameEn, p.RiskColourEn); colour == "" {
			n++
		}
	}
	return n
}

// mapAlerts keeps alerts whose area holds the point and that have not ended or expired. The same alert
// comes once per area, so alerts with the same type, name, text and times are returned once, with every
// area's name. An alert with no readable expiry time is kept: dropping it could hide a warning.
func mapAlerts(latitude, longitude float64, resp *eccc.AlertResponse, now time.Time) []WeatherAlert {
	alerts := []WeatherAlert{}
	index := map[string]int{}
	for _, f := range resp.Features {
		p := f.Properties
		if strings.EqualFold(strings.TrimSpace(p.StatusEn), "ended") {
			continue
		}
		if !f.Geometry.Contains(latitude, longitude) {
			continue
		}
		event, colour := splitRiskColour(p.AlertNameEn, p.RiskColourEn)
		a := WeatherAlert{
			ID:          f.ID,
			Type:        p.AlertType,
			Name:        p.AlertNameEn,
			Text:        p.AlertTextEn,
			Status:      p.StatusEn,
			PublishedAt: timePtr(p.PublicationDatetime),
			ExpiresAt:   timePtr(p.ExpirationDatetime),
			EventEndsAt: timePtr(p.EventEndDatetime),
			RiskColour:  colour,
			Event:       event,
			Issuer:      ecccIssuer,
			// With no link of its own, townURL builds the point's weather.gc.ca page, which lists its alerts.
			URL: townURL("", latitude, longitude),
		}
		if a.ExpiresAt != nil && !now.Before(*a.ExpiresAt) {
			continue
		}
		// Status is left out of the key: one alert can be "issued" in one area and "continued" in another.
		key := strings.Join([]string{p.AlertType, p.AlertNameEn, p.AlertTextEn,
			p.PublicationDatetime, p.ExpirationDatetime}, "\x00")
		if i, ok := index[key]; ok {
			alerts[i].Areas = appendArea(alerts[i].Areas, p.FeatureNameEn)
			// The answer's order must not decide: an alert that is not new in one of the point's areas is not new
			// here, and the worst level counts.
			if !strings.EqualFold(a.Status, "issued") {
				alerts[i].Status = a.Status
			}
			if a.Level() > alerts[i].Level() {
				alerts[i].RiskColour = a.RiskColour
			}
			continue
		}
		a.Areas = appendArea(nil, p.FeatureNameEn)
		index[key] = len(alerts)
		alerts = append(alerts, a)
	}
	sortByAlertType(alerts)
	return alerts
}

// splitRiskColour returns an alert's name in lower case without its colour, and the colour: the one sent, or
// else the one in the name, as in "yellow warning - snowfall".
func splitRiskColour(name, sent string) (event, colour string) {
	if sent = strings.ToLower(strings.TrimSpace(sent)); slices.Contains(riskColours, sent) {
		colour = sent
	}
	var words []string
	for _, word := range strings.Fields(strings.ToLower(name)) {
		if !slices.Contains(riskColours, word) {
			words = append(words, word)
		} else if colour == "" {
			colour = word
		}
	}
	return strings.Join(words, " "), colour
}

func appendArea(areas []string, name string) []string {
	if name == "" {
		return areas
	}
	for _, a := range areas {
		if a == name {
			return areas
		}
	}
	return append(areas, name)
}
