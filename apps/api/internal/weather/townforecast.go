package weather

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"sort"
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

// canadianTimeZones are the IANA zones used only in Canada. The offline time zone lookup follows the border,
// so a point in one of these is in Canada and a US point never is.
var canadianTimeZones = map[string]bool{
	"America/St_Johns": true, "America/Halifax": true, "America/Glace_Bay": true, "America/Moncton": true,
	"America/Goose_Bay": true, "America/Blanc-Sablon": true, "America/Toronto": true, "America/Montreal": true,
	"America/Nipigon": true, "America/Thunder_Bay": true, "America/Iqaluit": true, "America/Pangnirtung": true,
	"America/Atikokan": true, "America/Coral_Harbour": true, "America/Winnipeg": true, "America/Rainy_River": true,
	"America/Resolute": true, "America/Rankin_Inlet": true, "America/Regina": true, "America/Swift_Current": true,
	"America/Edmonton": true, "America/Cambridge_Bay": true, "America/Yellowknife": true, "America/Inuvik": true,
	"America/Creston": true, "America/Dawson_Creek": true, "America/Fort_Nelson": true, "America/Whitehorse": true,
	"America/Dawson": true, "America/Vancouver": true,
}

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

// WeatherAlert is an Environment Canada alert that covers the point. Name and Text are unchanged.
type WeatherAlert struct {
	// Type is warning, watch, advisory or statement.
	Type   string
	Name   string
	Text   string
	Status string
	// Areas are the names of the alert areas that hold the point.
	Areas       []string
	PublishedAt *time.Time
	ExpiresAt   *time.Time
	EventEndsAt *time.Time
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
func NewTownForecastService(cfg *config.Config, logger *slog.Logger) (TownForecastService, error) {
	tzSvc, err := timezone.NewService()
	if err != nil {
		return nil, fmt.Errorf("failed to create timezone service: %w", err)
	}
	return NewTownForecastServiceWithProvider(eccc.NewClient(logger, cfg.App.UserAgent), tzSvc, logger), nil
}

// NewTownForecastServiceWithProvider builds the service on any provider, for tests.
func NewTownForecastServiceWithProvider(provider TownForecastProvider, tz timezone.Service, logger *slog.Logger) TownForecastService {
	return &townForecastService{
		provider: provider,
		tz:       tz,
		logger:   logger.With("component", "town-forecast-service"),
		now:      time.Now,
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

func (s *townForecastService) GetTownForecast(latitude, longitude float64) (*TownForecastReport, error) {
	if err := validateCoordinates(latitude, longitude); err != nil {
		return nil, err
	}
	zone, err := s.tz.GetTimezone(latitude, longitude)
	if err != nil || !canadianTimeZones[zone] {
		return nil, ErrNotInCanada
	}

	row, col := townCell(latitude, longitude)
	key := fmt.Sprintf("%d,%d", row, col)
	now := s.now()
	report := &TownForecastReport{}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		towns, err := s.towns.Load(key, now,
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
		resp, err := s.alerts.Load(key, now,
			func() (*eccc.AlertResponse, error) { return s.fetchAlerts(row, col) },
			func(_ *eccc.AlertResponse, err error) time.Duration {
				if err != nil {
					return retryTTL
				}
				return AlertCacheTTL
			})
		if err != nil {
			report.AlertsErr = err
			return
		}
		// Mapped on every answer, so a cached alert goes as soon as it expires.
		report.Alerts = mapAlerts(latitude, longitude, resp, now)
	}()
	wg.Wait()
	return report, nil
}

// townCell returns the cell that holds the point: its centre is (row, col) * townCellDegrees.
func townCell(latitude, longitude float64) (row, col int) {
	return int(math.Round(latitude / townCellDegrees)), int(math.Round(longitude / townCellDegrees))
}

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
	return resp, nil
}

// alertTypeOrder puts warnings first.
var alertTypeOrder = map[string]int{"warning": 0, "watch": 1, "advisory": 2, "statement": 3}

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
		a := WeatherAlert{
			Type:        p.AlertType,
			Name:        p.AlertNameEn,
			Text:        p.AlertTextEn,
			Status:      p.StatusEn,
			PublishedAt: timePtr(p.PublicationDatetime),
			ExpiresAt:   timePtr(p.ExpirationDatetime),
			EventEndsAt: timePtr(p.EventEndDatetime),
		}
		if a.ExpiresAt != nil && !now.Before(*a.ExpiresAt) {
			continue
		}
		// Status is left out of the key: one alert can be "issued" in one area and "continued" in another.
		key := strings.Join([]string{p.AlertType, p.AlertNameEn, p.AlertTextEn,
			p.PublicationDatetime, p.ExpirationDatetime}, "\x00")
		if i, ok := index[key]; ok {
			alerts[i].Areas = appendArea(alerts[i].Areas, p.FeatureNameEn)
			continue
		}
		a.Areas = appendArea(nil, p.FeatureNameEn)
		index[key] = len(alerts)
		alerts = append(alerts, a)
	}
	sort.SliceStable(alerts, func(i, j int) bool {
		oi, ok := alertTypeOrder[strings.ToLower(alerts[i].Type)]
		if !ok {
			oi = len(alertTypeOrder)
		}
		oj, ok := alertTypeOrder[strings.ToLower(alerts[j].Type)]
		if !ok {
			oj = len(alertTypeOrder)
		}
		return oi < oj
	})
	return alerts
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
