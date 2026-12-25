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
	// MaxCachedTownPoints bounds the town forecast and alert caches (one entry per point, to 4 decimals).
	MaxCachedTownPoints = 1000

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
	GetAlerts(latitude, longitude float64) (*eccc.AlertResponse, error)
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
	towns    *ttlcache.Cache[*TownForecast]
	alerts   *ttlcache.Cache[[]WeatherAlert]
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
		towns:    ttlcache.New[*TownForecast](MaxCachedTownPoints),
		alerts:   ttlcache.New[[]WeatherAlert](MaxCachedTownPoints),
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

	key := fmt.Sprintf("%.4f,%.4f", latitude, longitude)
	now := s.now()
	report := &TownForecastReport{}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		report.Town, report.TownErr = s.towns.Load(key, now,
			func() (*TownForecast, error) { return s.fetchTown(latitude, longitude) },
			func(_ *TownForecast, err error) time.Duration {
				if err != nil && !errors.Is(err, ErrNoTownNearby) {
					return retryTTL
				}
				return TownForecastCacheTTL
			})
	}()
	go func() {
		defer wg.Done()
		report.Alerts, report.AlertsErr = s.alerts.Load(key, now,
			func() ([]WeatherAlert, error) { return s.fetchAlerts(latitude, longitude) },
			func(_ []WeatherAlert, err error) time.Duration {
				if err != nil {
					return retryTTL
				}
				return AlertCacheTTL
			})
	}()
	wg.Wait()
	if report.TownErr != nil {
		report.Town = nil
	}
	if report.AlertsErr != nil {
		report.Alerts = nil
	} else {
		// Cached alerts may have expired since they were fetched.
		report.Alerts = unexpired(report.Alerts, now)
	}
	return report, nil
}

// fetchTown searches growing boxes around the point. A town found in a box is the nearest one only if it is
// closer than the box's edge; otherwise a nearer town could sit just outside, so the box grows.
func (s *townForecastService) fetchTown(latitude, longitude float64) (*TownForecast, error) {
	var best *TownForecast
	for i, half := range townSearchSteps {
		west, south, east, north := searchBox(latitude, longitude, half)
		resp, err := s.provider.GetCityPages(west, south, east, north)
		if err != nil {
			s.logger.Error("failed to get environment canada town forecasts", "latitude", latitude, "longitude", longitude, "error", err)
			return nil, fmt.Errorf("failed to get Environment Canada town forecasts: %w", err)
		}
		best = nearestTown(latitude, longitude, resp)
		if best != nil && (best.DistanceKm <= half*kmPerDegreeLat || i == len(townSearchSteps)-1) {
			return best, nil
		}
	}
	if best != nil {
		return best, nil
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

// nearestTown picks the usable town closest to the point by great-circle distance.
func nearestTown(latitude, longitude float64, resp *eccc.CityPageResponse) *TownForecast {
	if resp == nil {
		return nil
	}
	var best *TownForecast
	for i := range resp.Features {
		t := mapTown(&resp.Features[i])
		if t == nil {
			continue
		}
		t.DistanceKm = math.Round(distanceKm(latitude, longitude, t.Latitude, t.Longitude)*10) / 10
		if best == nil || t.DistanceKm < best.DistanceKm {
			best = t
		}
	}
	return best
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

func (s *townForecastService) fetchAlerts(latitude, longitude float64) ([]WeatherAlert, error) {
	resp, err := s.provider.GetAlerts(latitude, longitude)
	if err != nil {
		s.logger.Error("failed to get environment canada alerts", "latitude", latitude, "longitude", longitude, "error", err)
		return nil, fmt.Errorf("failed to get Environment Canada alerts: %w", err)
	}
	if resp == nil {
		return nil, errors.New("the Environment Canada alert response was empty")
	}
	return mapAlerts(latitude, longitude, resp, s.now()), nil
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

// unexpired drops alerts whose expiry has passed. It returns a new slice, so the cached one is not changed.
func unexpired(alerts []WeatherAlert, now time.Time) []WeatherAlert {
	out := make([]WeatherAlert, 0, len(alerts))
	for _, a := range alerts {
		if a.ExpiresAt == nil || now.Before(*a.ExpiresAt) {
			out = append(out, a)
		}
	}
	return out
}
