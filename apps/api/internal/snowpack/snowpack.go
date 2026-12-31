// Package snowpack answers with the snow depth measured at the nearest SNOTEL station, the USDA's
// automatic snow stations in the mountains of the western US and Alaska (MEDI-191, ADR-0077).
package snowpack

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"sort"
	"sync"
	"time"

	"medi/internal/providers/snotel"
	"medi/internal/ttlcache"
)

const (
	// Days is how many days of depth an answer has, today included.
	Days = 30
	// MaxDistanceMiles is the furthest a station may be from the point, in a straight line.
	MaxDistanceMiles = 25.0
	// MaxStationsTried is how many stations, nearest first, are asked before giving up on readings.
	MaxStationsTried = 3

	// StationListTTL is how long the station list is reused.
	StationListTTL = 24 * time.Hour
	// StaleStationListRetry is how long an old station list is served after a refresh failed, before the
	// next try.
	StaleStationListRetry = 10 * time.Minute
	// DepthTTL is how long one station's days are reused.
	DepthTTL = time.Hour
	// retryTTL is how long a failure is remembered, so a provider that is down is not asked on every request.
	retryTTL = time.Minute
	// MaxCachedStations bounds the depth cache, one entry per station and day. There are about 900 stations.
	MaxCachedStations = 1000

	// NetworkSNOTEL is the Network of every station from the station list.
	NetworkSNOTEL = "SNOTEL"
	// SourceName and SourceURL credit the data.
	SourceName = "USDA NRCS SNOTEL"
	SourceURL  = "https://wcc.sc.egov.usda.gov/"

	stationPageURL = "https://wcc.sc.egov.usda.gov/nwcc/site"
	earthRadiusMi  = 3958.7613
	dateLayout     = "2006-01-02"
	stationListKey = "stations"
)

var (
	// ErrInvalidLatitude and ErrInvalidLongitude mean a coordinate is out of range.
	ErrInvalidLatitude  = errors.New("latitude must be between -90 and 90")
	ErrInvalidLongitude = errors.New("longitude must be between -180 and 180")
	// ErrNoStation means no SNOTEL station that reports snow depth is within MaxDistanceMiles. That is normal
	// outside the western US and Alaska.
	ErrNoStation = errors.New("no SNOTEL station within 25 miles")
)

// Provider is the AWDB REST API. snotel.Client implements it.
type Provider interface {
	GetSnowDepthStations() ([]snotel.Station, error)
	GetDailySnowDepth(triplet, begin, end string) ([]snotel.StationData, error)
	// GetDailyData returns one station's daily values of several elements in one call.
	GetDailyData(triplet string, elements []string, begin, end string) ([]snotel.StationData, error)
	// GetDailyDataForMap returns up to snotel.MaxMapTriplets stations' daily values in one call.
	GetDailyDataForMap(triplets []string, elements []string, begin, end string) ([]snotel.StationData, error)
}

// Service answers with measured snow depth near a point.
type Service interface {
	// GetSnowDepth returns ErrInvalidLatitude or ErrInvalidLongitude for coordinates out of range,
	// ErrNoStation when no station is in range, and any other error when the provider failed.
	GetSnowDepth(latitude, longitude float64) (*SnowDepth, error)
	// GetNearbyStations returns up to MaxNearbyStations stations within NearbyMaxDistanceMiles, nearest
	// first, SNOTEL and, near British Columbia, the province's, each with its latest readings. No station in
	// range is an empty list, not an error. It returns ErrInvalidLatitude or ErrInvalidLongitude for
	// coordinates out of range, and any other error when no station came back and either a source failed or
	// every station in range failed. A station whose call failed while another answered is named in
	// Unavailable, and a source that failed is marked in Sources. The stations are asked at the same time.
	GetNearbyStations(latitude, longitude float64) (NearbyStations, error)
	// GetNearbySNOTELStations is GetNearbyStations with SNOTEL stations only: British Columbia's are never
	// asked, so they can't take a SNOTEL station's place in the nearest MaxNearbyStations. The Areas page
	// glance uses it, since it labels its station SNOTEL.
	GetNearbySNOTELStations(latitude, longitude float64) (NearbyStations, error)
	// GetMapStations returns up to MaxMapStations stations within MapMaxDistanceMiles, nearest first,
	// SNOTEL and, near British Columbia, the province's (MEDI-810). All SNOTEL readings come from one call.
	// No station in range is an empty list. A source that failed is marked in Sources while the other's
	// stations still come back. It returns ErrInvalidLatitude or ErrInvalidLongitude for coordinates out of
	// range, and any other error when no station came back and SNOTEL's station list or the readings of every
	// station in range failed.
	GetMapStations(latitude, longitude float64) (MapStations, error)
	// GetStationReadings returns the latest readings of one station another answer named, by the station
	// table's rules and from its cache (MEDI-833). It returns nil, with no error, when the station has no
	// recent reading, and for an Alberta station, whose depth Medi doesn't read.
	GetStationReadings(station Station) (*StationReadings, error)
	// ListStations returns the cached station list, so the season service reuses it (MEDI-473).
	ListStations() ([]Station, error)
}

// SnowDepth is one station's measured snow depth for the last Days days.
type SnowDepth struct {
	Station Station
	// Days has exactly Days entries, oldest first, ending on the station's today.
	Days []Day
	// Latest is the newest day with a reading, or nil when there is none.
	Latest *Day
	// FetchedAt is when the days came from the provider.
	FetchedAt time.Time
}

// Station is a SNOTEL station.
type Station struct {
	// ID is the station number, such as 713. Triplet is its full id, such as 713:CO:SNTL.
	ID      string
	Triplet string
	// Network names the station's network: NetworkSNOTEL for every station from the station list.
	Network       string
	Name          string
	ElevationFt   float64
	Latitude      float64
	Longitude     float64
	DistanceMiles float64
	// URL is the station's page on the NRCS site.
	URL string
	// timeZone is the fixed offset the station's days are dated in.
	timeZone *time.Location
}

// TimeZone is the fixed offset the station's days are dated in. A Station not built from the station list
// has none: UTC.
func (st Station) TimeZone() *time.Location {
	if st.timeZone == nil {
		return time.UTC
	}
	return st.timeZone
}

// Day is one day's snow depth in inches. DepthIn is nil when there is no reading: never 0.
type Day struct {
	Date    string
	DepthIn *float64
}

type service struct {
	provider Provider
	// bc is British Columbia's stations for GET /snow/stations, or nil (MEDI-354).
	bc       HourlyNetwork
	logger   *slog.Logger
	now      func() time.Time
	stations *ttlcache.Cache[stationList]
	depths   *ttlcache.Cache[stationDays]
	readings *ttlcache.Cache[stationReadings]
	// mapAnswers holds the map's batched SNOTEL answers, and mapCalls counts the calls behind them.
	mapAnswers *ttlcache.Cache[map[string]StationReadings]
	mapCalls   *dayCount

	// lastGood is the last station list that came back, served when a refresh fails.
	mu       sync.Mutex
	lastGood []Station
}

type stationList struct {
	stations []Station
	stale    bool
}

type stationDays struct {
	days      []Day
	fetchedAt time.Time
}

// NewService builds the service on the real AWDB client. bc adds British Columbia's stations to
// GetNearbyStations; nil leaves them out.
func NewService(logger *slog.Logger, userAgent string, bc HourlyNetwork) Service {
	return NewServiceWithProviders(snotel.NewClient(logger, userAgent), bc, logger, time.Now)
}

// NewServiceWithProvider builds the service on any provider and clock, with no British Columbia stations, for
// tests.
func NewServiceWithProvider(provider Provider, logger *slog.Logger, now func() time.Time) Service {
	return NewServiceWithProviders(provider, nil, logger, now)
}

// NewServiceWithProviders builds the service on any SNOTEL provider, British Columbia network (nil for none)
// and clock.
func NewServiceWithProviders(provider Provider, bc HourlyNetwork, logger *slog.Logger, now func() time.Time) Service {
	return &service{
		provider: provider,
		bc:       bc,
		logger:   logger.With("component", "snowpack-service"),
		now:      now,
		stations: ttlcache.New[stationList](1),
		depths:   ttlcache.New[stationDays](MaxCachedStations),
		readings: ttlcache.New[stationReadings](MaxCachedStations),

		mapAnswers: ttlcache.New[map[string]StationReadings](maxCachedMapAnswers),
		mapCalls:   &dayCount{limit: MaxMapCallsPerDay},
	}
}

// checkPoint returns ErrInvalidLatitude or ErrInvalidLongitude for a coordinate out of range or NaN.
func checkPoint(latitude, longitude float64) error {
	if math.IsNaN(latitude) || latitude < -90 || latitude > 90 {
		return fmt.Errorf("%w: got %.6f", ErrInvalidLatitude, latitude)
	}
	if math.IsNaN(longitude) || longitude < -180 || longitude > 180 {
		return fmt.Errorf("%w: got %.6f", ErrInvalidLongitude, longitude)
	}
	return nil
}

// stationList returns the station list from the cache, or the provider once a day.
func (s *service) stationList(now time.Time) ([]Station, error) {
	list, err := s.stations.Load(stationListKey, now, s.fetchStations, func(l stationList, err error) time.Duration {
		switch {
		case err != nil:
			return retryTTL
		case l.stale:
			return StaleStationListRetry
		}
		return StationListTTL
	})
	return list.stations, err
}

func (s *service) ListStations() ([]Station, error) {
	return s.stationList(s.now())
}

func (s *service) GetSnowDepth(latitude, longitude float64) (*SnowDepth, error) {
	if err := checkPoint(latitude, longitude); err != nil {
		return nil, err
	}
	now := s.now()
	stations, err := s.stationList(now)
	if err != nil {
		return nil, err
	}
	near := nearest(latitude, longitude, stations, MaxDistanceMiles, MaxStationsTried)
	if len(near) == 0 {
		return nil, ErrNoStation
	}

	var first *SnowDepth
	for _, st := range near {
		got, err := s.depthAt(st, now)
		if err != nil {
			if first == nil {
				return nil, err
			}
			// The nearest station answered, only without readings: a failed fallback must not hide that.
			// depthAt has logged the failure.
			continue
		}
		if got.Latest != nil {
			return got, nil
		}
		if first == nil {
			first = got
		}
	}
	// No station in range had a reading: answer with the nearest, every day missing.
	return first, nil
}

// fetchStations gets the station list. When it fails and an older list came back before, it serves that one.
func (s *service) fetchStations() (stationList, error) {
	raw, err := s.provider.GetSnowDepthStations()
	if err == nil {
		stations := mapStations(raw)
		if len(stations) > 0 {
			s.mu.Lock()
			s.lastGood = stations
			s.mu.Unlock()
			return stationList{stations: stations}, nil
		}
		err = errors.New("the SNOTEL station list was empty")
	}
	s.mu.Lock()
	old := s.lastGood
	s.mu.Unlock()
	if old != nil {
		s.logger.Warn("failed to refresh the SNOTEL station list: serving the old one", "error", err)
		return stationList{stations: old, stale: true}, nil
	}
	s.logger.Error("failed to get the SNOTEL station list", "error", err)
	return stationList{}, fmt.Errorf("failed to get the SNOTEL station list: %w", err)
}

// depthAt returns the station's last Days days, ending on its today, from the cache or the provider.
func (s *service) depthAt(st Station, now time.Time) (*SnowDepth, error) {
	end := now.In(st.timeZone)
	endDate := end.Format(dateLayout)
	beginDate := end.AddDate(0, 0, -(Days - 1)).Format(dateLayout)
	key := st.Triplet + "|" + endDate
	got, err := s.depths.Load(key, now, func() (stationDays, error) {
		data, err := s.provider.GetDailySnowDepth(st.Triplet, beginDate, endDate)
		if err != nil {
			s.logger.Error("failed to get SNOTEL snow depth", "station", st.Triplet, "error", err)
			return stationDays{}, fmt.Errorf("failed to get snow depth for station %s: %w", st.Triplet, err)
		}
		return stationDays{days: mapDays(st.Triplet, data, end), fetchedAt: now}, nil
	}, func(_ stationDays, err error) time.Duration {
		if err != nil {
			return retryTTL
		}
		return DepthTTL
	})
	if err != nil {
		return nil, err
	}
	out := &SnowDepth{Station: st, Days: got.days, FetchedAt: got.fetchedAt}
	for i := len(got.days) - 1; i >= 0; i-- {
		if got.days[i].DepthIn != nil {
			latest := got.days[i]
			out.Latest = &latest
			break
		}
	}
	return out, nil
}

// mapStations keeps SNOTEL stations with an id and a position in range.
func mapStations(raw []snotel.Station) []Station {
	stations := make([]Station, 0, len(raw))
	for _, r := range raw {
		if r.StationTriplet == "" || r.StationID == "" || r.NetworkCode != "SNTL" ||
			math.IsNaN(r.Latitude) || r.Latitude < -90 || r.Latitude > 90 ||
			math.IsNaN(r.Longitude) || r.Longitude < -180 || r.Longitude > 180 ||
			(r.Latitude == 0 && r.Longitude == 0) {
			continue
		}
		offset := r.DataTimeZone
		if math.IsNaN(offset) || offset < -14 || offset > 14 {
			offset = 0
		}
		stations = append(stations, Station{
			ID:          r.StationID,
			Triplet:     r.StationTriplet,
			Network:     NetworkSNOTEL,
			Name:        r.Name,
			ElevationFt: r.Elevation,
			Latitude:    r.Latitude,
			Longitude:   r.Longitude,
			URL:         stationPageURL + "?sitenum=" + url.QueryEscape(r.StationID),
			timeZone:    time.FixedZone(fmt.Sprintf("UTC%+.1f", offset), int(offset*3600)),
		})
	}
	return stations
}

// nearest returns at most limit stations within maxMiles of the point, nearest first, with DistanceMiles set.
func nearest(latitude, longitude float64, stations []Station, maxMiles float64, limit int) []Station {
	var near []Station
	for _, st := range stations {
		d := distanceMiles(latitude, longitude, st.Latitude, st.Longitude)
		if d > maxMiles {
			continue
		}
		st.DistanceMiles = d
		near = append(near, st)
	}
	sort.SliceStable(near, func(i, j int) bool { return near[i].DistanceMiles < near[j].DistanceMiles })
	if len(near) > limit {
		near = near[:limit]
	}
	for i := range near {
		near[i].DistanceMiles = math.Round(near[i].DistanceMiles*10) / 10
	}
	return near
}

// mapDays returns exactly Days days ending on end's date, oldest first. A day the provider skips, sends no
// value for, or sends a value below 0 for is missing (nil). Values are passed on unchanged otherwise.
func mapDays(triplet string, data []snotel.StationData, end time.Time) []Day {
	byDate := map[string]float64{}
	for _, sd := range data {
		if sd.StationTriplet != triplet {
			continue
		}
		for _, el := range sd.Data {
			if el.StationElement.ElementCode != snotel.SnowDepthElement {
				continue
			}
			for _, v := range el.Values {
				if v.Value == nil || math.IsNaN(*v.Value) || math.IsInf(*v.Value, 0) || *v.Value < 0 {
					continue
				}
				byDate[v.Date] = *v.Value
			}
		}
	}
	days := make([]Day, Days)
	for i := range days {
		date := end.AddDate(0, 0, i-(Days-1)).Format(dateLayout)
		days[i] = Day{Date: date}
		if v, ok := byDate[date]; ok {
			depth := v
			days[i].DepthIn = &depth
		}
	}
	return days
}

func distanceMiles(lat1, lon1, lat2, lon2 float64) float64 {
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLon := (lon2 - lon1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earthRadiusMi * math.Asin(math.Min(1, math.Sqrt(a)))
}
