package snowpack

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"

	"medi/internal/providers/snotel"
	"medi/internal/ttlcache"
)

// Snowpack against normal (MEDI-473): this winter's snow water equivalent (the water held in the snow, never
// depth) next to the station's normal for the day, its usual peak, and the season's history.
const (
	// NormalsMaxDistanceMiles is the furthest a station may be from the point. Percent of normal is a regional
	// figure, so the reach is wider than the depth's 25 miles.
	NormalsMaxDistanceMiles = 50.0
	// MaxNormalStationsTried is how many stations, nearest first, are asked before giving up.
	MaxNormalStationsTried = 5
	// MinNormalForPercentIn is the smallest normal, in inches, a percent is given for. Under it the percent is
	// null with ReasonTooEarly: a small normal gives silly percentages in October and in summer.
	MinNormalForPercentIn = 1.0
	// ReasonTooEarly is why a percent of normal is null when the normal is under MinNormalForPercentIn.
	ReasonTooEarly = "too_early"

	// NormalKind, NormalPeriod say what the normal is: the median of the daily values of the seasons ending in
	// 1991 through 2020.
	NormalKind        = "median"
	NormalPeriod      = "1991-2020"
	normalFirstSeason = 1991
	normalLastSeason  = 2020

	// MinBandSeasons is how many past seasons must have a value on a day for its normal, percentiles and
	// lowest and highest to be given.
	MinBandSeasons = 10
	// MinSeasonValues is how many daily values a past season needs to be listed or ranked.
	MinSeasonValues = 200
	// RecentSeasons is how many complete past seasons, newest first, are listed.
	RecentSeasons = 10

	// SummaryTTL is how long one station's recent water and normal are reused.
	SummaryTTL = time.Hour
	// RecordTTL is how long one station's computed season history is reused.
	RecordTTL = 6 * time.Hour
	// MaxCachedRecords bounds the season history cache. Each entry is the computed answer, not the raw body.
	MaxCachedRecords = 100
)

// ErrNoNormalStation means no station within NormalsMaxDistanceMiles, SNOTEL's, British Columbia's or
// Alberta's, has a water reading from the last MaxReadingAgeDays days with a normal for that day, among the
// MaxNormalStationsTried nearest SNOTEL and Alberta stations and every British Columbia station in range, and
// no source failed.
var ErrNoNormalStation = errors.New("no snow station within 50 miles has a recent snow water reading and a normal")

// NormalsSource is where daily snow water and its normals come from. NewSNOTELNormals implements it on SNOTEL,
// NewRecordNormals on British Columbia's (MEDI-474) and Alberta's (MEDI-495) stations.
type NormalsSource interface {
	// RecentWater returns the station's daily water from begin to end, both YYYY-MM-DD and included, with each
	// day's normal, and the station's usual peak. One small request.
	RecentWater(st Station, begin, end string) (RecentWater, error)
	// WaterRecord returns every daily water value the station has up to end. One large request.
	WaterRecord(st Station, end string) (WaterRecord, error)
}

// StationLister gives the stations a point's nearest are chosen from. Service implements it, so the season
// reuses the station list cache.
type StationLister interface {
	ListStations() ([]Station, error)
}

// RecentWater is a station's recent daily water and its usual peak.
type RecentWater struct {
	Days []NormalDay
	// Peak is the station's median peak; nil when the source has none.
	Peak *UsualPeak
	// SavedErr is why the past seasons Medi saved are left out; nil when none are.
	SavedErr error
}

// WaterRecord is a station's daily water, in any order.
type WaterRecord struct {
	Values []WaterValue
	// SavedErr is why the days Medi saved are left out; nil when none are.
	SavedErr error
}

// NormalDay is one day's water and the normal for that date, in inches. Each is nil when missing, never 0.
// NormalYears is how many years the normal covers, nil when the source does not say.
type NormalDay struct {
	Date        string
	WaterIn     *float64
	NormalIn    *float64
	NormalYears *int
}

// NormalInfo says what a normal is: its kind (NormalKind), the period it covers, and how many years it
// covers, nil when the source does not say.
type NormalInfo struct {
	Kind   string
	Period string
	Years  *int
}

// Credit names a data source as its terms ask. Attribution is the licence's statement, empty when none.
type Credit struct {
	Name        string
	URL         string
	Attribution string
}

// UsualPeak is the station's median peak water and its usual date.
type UsualPeak struct {
	WaterIn float64
	Month   int
	Day     int
}

// WaterValue is one day's measured water, in inches.
type WaterValue struct {
	Date    string
	WaterIn float64
}

// SeasonService answers with snowpack against normal near a point.
type SeasonService interface {
	// GetSnowpackSummary returns the water now against normal at the chosen station, without the season's
	// history: it never asks for the station's full record. It returns ErrInvalidLatitude or
	// ErrInvalidLongitude for coordinates out of range, ErrNoNormalStation when no station qualifies, and any
	// other error when the source failed.
	GetSnowpackSummary(latitude, longitude float64) (*SnowpackSummary, error)
	// GetSnowSeason returns the summary and the season's history at the same station, with the same errors.
	GetSnowSeason(latitude, longitude float64) (*SnowSeason, error)
}

// SnowpackSummary is the water now at one station against its normal.
type SnowpackSummary struct {
	Station Station
	// Date is the station's newest day, within MaxReadingAgeDays of its today, with both water and a normal.
	Date     string
	WaterIn  float64
	NormalIn float64
	// PercentOfNormal is WaterIn over NormalIn, as a whole percent. Nil, with PercentReason ReasonTooEarly,
	// when NormalIn is under MinNormalForPercentIn.
	PercentOfNormal *int
	PercentReason   string
	// Peak is the station's usual peak; nil when the source has none. PercentOfPeak is WaterIn over it, as a
	// whole percent, nil without a peak.
	Peak          *UsualPeak
	PercentOfPeak *int
	// Normal says what the normal is, and Source credits the station's network.
	Normal NormalInfo
	Source Credit
	// FetchedAt is when the readings came from the source.
	FetchedAt time.Time
}

// ReadingAt is when the water on Date was read, as in StationReadings. It is zero when the source gives only the
// day, as British Columbia's daily file does, and Alberta's days as Medi reads them.
func (s SnowpackSummary) ReadingAt() time.Time {
	day, err := time.Parse(dateLayout, s.Date)
	if err != nil || s.Station.Network != NetworkSNOTEL {
		return time.Time{}
	}
	return snotelReadingAt(day, s.FetchedAt.In(s.Station.TimeZone()))
}

// SnowSeason is the summary and the season's history at the same station.
type SnowSeason struct {
	Summary SnowpackSummary
	// Season is the year this season ends in: it runs October 1 to September 30.
	Season int
	// Days has one entry per calendar day of the season, October 1 first.
	Days []SeasonDay
	// PastSeasons are the RecentSeasons newest complete past seasons and the highest and lowest peaks on
	// record, newest first, each once. A season with under MinSeasonValues values is left out.
	PastSeasons []PastSeason
	// FetchedAt is when the record came from the source.
	FetchedAt time.Time
}

// SeasonDay is one day of the season, in inches. Each value is nil when missing, never 0. WaterIn is this
// season's; the rest come from past seasons, this one left out.
type SeasonDay struct {
	Date     string
	WaterIn  *float64
	NormalIn *float64
	P10In    *float64
	P90In    *float64
	MinIn    *float64
	MaxIn    *float64
}

// PastSeason is one past season's daily water.
type PastSeason struct {
	// Season is the year it ends in.
	Season int
	// Start is its October 1. WaterIn has one entry per day from Start to September 30, nil when missing.
	Start   string
	WaterIn []*float64
	// PeakIn is its highest water, on PeakDate.
	PeakIn   float64
	PeakDate string
	// Recent, HighestPeak and LowestPeak say why it is listed: one of the last RecentSeasons, or the highest or
	// lowest peak on record. More than one can be true.
	Recent      bool
	HighestPeak bool
	LowestPeak  bool
}

type seasonService struct {
	stations StationLister
	snotel   normalsNetwork
	// records are the networks that publish each station's whole record: British Columbia's (MEDI-474) and
	// Alberta's (MEDI-495), each only when given.
	records   []recordNetwork
	logger    *slog.Logger
	now       func() time.Time
	recent    *ttlcache.Cache[recentAnswer]
	histories *ttlcache.Cache[seasonHistory]
}

// recordNetwork is one WaterRecordNetwork with its normals, its station list and the area it can answer for.
type recordNetwork struct {
	net normalsNetwork
	// stations lists the network's stations, mapped with the network's name and time zone.
	stations func() ([]Station, error)
	// inArea reports whether the point could have one of its stations in range; outside, it is never asked.
	inArea func(latitude, longitude float64) bool
}

// normalsNetwork is one station network's normals source, what its normal is and its credit.
type normalsNetwork struct {
	name   string
	source NormalsSource
	normal NormalInfo
	// allYears is true when the history's normal is the median of every past season, not of the seasons
	// ending 1991 through 2020.
	allYears bool
	credit   Credit
	// stationLimit is how many of the network's stations are asked for one answer, nearest first; 0 is no
	// limit, for a network whose stations cost no call of their own.
	stationLimit int
}

// recentAnswer is one station's cached summary, without the station. found is false when the station has no
// recent water with a normal.
type recentAnswer struct {
	summary SnowpackSummary
	found   bool
	// partial is true when the saved past seasons could not be read, so the answer is kept only briefly.
	partial bool
}

// seasonHistory is one station's cached, computed season history.
type seasonHistory struct {
	season    int
	days      []SeasonDay
	past      []PastSeason
	fetchedAt time.Time
	// partial is true when the saved days could not be read, so the answer is kept only briefly.
	partial bool
}

// NewSeasonService builds the season service on the real SNOTEL client and the given station list, and on
// British Columbia's and Alberta's stations when bc or ab is not nil. abSaved holds Alberta's saved days.
func NewSeasonService(stations StationLister, bc, ab WaterRecordNetwork, abSaved StationWaterStore, logger *slog.Logger, userAgent string) SeasonService {
	return NewSeasonServiceWithNetworks(stations, NewSNOTELNormals(snotel.NewClient(logger, userAgent)), bc, ab, abSaved, logger, time.Now)
}

// NewSeasonServiceWithSource builds the season service on SNOTEL only, with any station list, source and
// clock, for tests.
func NewSeasonServiceWithSource(stations StationLister, source NormalsSource, logger *slog.Logger, now func() time.Time) SeasonService {
	return NewSeasonServiceWithNetworks(stations, source, nil, nil, nil, logger, now)
}

// NewSeasonServiceWithNetworks builds the season service on any SNOTEL station list and source, British
// Columbia and Alberta networks (nil for none), Alberta's saved days (nil for none) and clock.
func NewSeasonServiceWithNetworks(stations StationLister, source NormalsSource, bc, ab WaterRecordNetwork, abSaved StationWaterStore, logger *slog.Logger, now func() time.Time) SeasonService {
	s := &seasonService{
		stations: stations,
		snotel: normalsNetwork{
			name: NetworkSNOTEL, source: source,
			normal:       NormalInfo{Kind: NormalKind, Period: NormalPeriod},
			credit:       Credit{Name: SourceName, URL: SourceURL},
			stationLimit: MaxNormalStationsTried,
		},
		logger:    logger.With("component", "snowpack-season-service"),
		now:       now,
		recent:    ttlcache.New[recentAnswer](MaxCachedStations),
		histories: ttlcache.New[seasonHistory](MaxCachedRecords),
	}
	if bc != nil {
		// One cached file pair serves every British Columbia station, so they cost no call of their own.
		s.records = append(s.records, newRecordNetwork(bc, NewRecordNormals(bc, nil, ""), NetworkBC, BCNormalPeriod, bcDayZone,
			Credit{Name: BCSourceName, URL: BCSourceURL, Attribution: BCAttribution}, inBCArea, 0))
	}
	if ab != nil {
		// Each Alberta station is its own call, so they are limited like SNOTEL's.
		s.records = append(s.records, newRecordNetwork(ab, NewRecordNormals(ab, abSaved, SavedNetworkAB), NetworkAB, ABNormalPeriod, abDayZone,
			Credit{Name: ABSourceName, URL: ABSourceURL, Attribution: ABAttribution}, inABArea, MaxNormalStationsTried))
	}
	return s
}

// newRecordNetwork wraps a WaterRecordNetwork and its normals: the normal is the median of every past season.
func newRecordNetwork(n WaterRecordNetwork, source NormalsSource, name, period string, zone *time.Location, credit Credit,
	inArea func(latitude, longitude float64) bool, stationLimit int) recordNetwork {
	return recordNetwork{
		net: normalsNetwork{
			name: name, source: source,
			normal:       NormalInfo{Kind: NormalKind, Period: period},
			allYears:     true,
			credit:       credit,
			stationLimit: stationLimit,
		},
		stations: func() ([]Station, error) {
			raw, err := n.Stations()
			if err != nil {
				return nil, err
			}
			return mapRecordStations(raw, name, zone), nil
		},
		inArea: inArea,
	}
}

// networkOf is the station's network.
func (s *seasonService) networkOf(st Station) *normalsNetwork {
	for i := range s.records {
		if s.records[i].net.name == st.Network {
			return &s.records[i].net
		}
	}
	return &s.snotel
}

// stationKey names a station across networks: British Columbia's and Alberta's stations have no triplet.
func stationKey(st Station) string {
	if st.Triplet != "" {
		return st.Triplet
	}
	return st.Network + ":" + st.ID
}

func (s *seasonService) GetSnowpackSummary(latitude, longitude float64) (*SnowpackSummary, error) {
	sum, err := s.summary(latitude, longitude, s.now())
	if err != nil {
		return nil, err
	}
	return &sum, nil
}

func (s *seasonService) GetSnowSeason(latitude, longitude float64) (*SnowSeason, error) {
	now := s.now()
	sum, err := s.summary(latitude, longitude, now)
	if err != nil {
		return nil, err
	}
	h, err := s.history(sum.Station, s.networkOf(sum.Station), now)
	if err != nil {
		return nil, err
	}
	return &SnowSeason{Summary: sum, Season: h.season, Days: h.days, PastSeasons: h.past, FetchedAt: h.fetchedAt}, nil
}

// summary is the one rule for which station: the nearest within NormalsMaxDistanceMiles, SNOTEL's, British
// Columbia's and Alberta's together, with a water reading from the last MaxReadingAgeDays days and a normal
// for that day. At most MaxNormalStationsTried SNOTEL stations and as many Alberta stations are asked, nearest
// first; British Columbia's cost no call of their own, since one cached file pair serves them all. When a
// source fails (its station list, a station or its files), no further station of that source is asked, so a
// passing failure never swaps in a further station of the same network, but the other networks' stations
// still are. With no station found, a failure is returned before ErrNoNormalStation.
func (s *seasonService) summary(latitude, longitude float64, now time.Time) (SnowpackSummary, error) {
	if err := checkPoint(latitude, longitude); err != nil {
		return SnowpackSummary{}, err
	}
	failed := map[string]error{}
	var failures []error
	fail := func(network string, err error) {
		failed[network] = err
		failures = append(failures, err)
	}
	stations, err := s.stations.ListStations()
	if err != nil {
		fail(NetworkSNOTEL, err)
		stations = nil
	}
	for _, r := range s.records {
		if !r.inArea(latitude, longitude) {
			continue
		}
		more, err := r.stations()
		if err != nil {
			s.logger.Error("failed to get a station list", "network", r.net.name, "error", err)
			fail(r.net.name, fmt.Errorf("failed to get the %s list: %w", r.net.name, err))
			continue
		}
		stations = append(append([]Station{}, stations...), more...)
	}
	asked := map[string]int{}
	for _, st := range nearest(latitude, longitude, stations, NormalsMaxDistanceMiles, len(stations)) {
		net := s.networkOf(st)
		if failed[net.name] != nil {
			continue
		}
		if net.stationLimit > 0 {
			if asked[net.name] >= net.stationLimit {
				continue
			}
			asked[net.name]++
		}
		got, err := s.recentAt(st, net, now)
		if err != nil {
			fail(net.name, err)
			continue
		}
		if got.found {
			sum := got.summary
			sum.Station = st
			sum.Normal.Kind, sum.Normal.Period = net.normal.Kind, net.normal.Period
			sum.Source = net.credit
			return sum, nil
		}
	}
	if len(failures) > 0 {
		return SnowpackSummary{}, failures[0]
	}
	return SnowpackSummary{}, ErrNoNormalStation
}

// recentAt returns the station's summary from the cache or the source.
func (s *seasonService) recentAt(st Station, net *normalsNetwork, now time.Time) (recentAnswer, error) {
	end := now.In(st.TimeZone())
	endDate := end.Format(dateLayout)
	oldest := end.AddDate(0, 0, -MaxReadingAgeDays).Format(dateLayout)
	return s.recent.Load(stationKey(st)+"|"+endDate, now, func() (recentAnswer, error) {
		rw, err := net.source.RecentWater(st, oldest, endDate)
		if err != nil {
			s.logger.Error("failed to get recent snow water and normals", "station", stationKey(st), "error", err)
			return recentAnswer{}, fmt.Errorf("failed to get snow water for station %s: %w", stationKey(st), err)
		}
		s.warnSaved(st, rw.SavedErr)
		sum, found := summarize(rw, oldest, endDate)
		sum.FetchedAt = now
		return recentAnswer{summary: sum, found: found, partial: rw.SavedErr != nil}, nil
	}, func(a recentAnswer, err error) time.Duration {
		if err != nil || a.partial {
			return retryTTL
		}
		return SummaryTTL
	})
}

// summarize picks the newest day from oldest to end with both water and a normal, and works out the percents.
// found is false when there is no such day.
func summarize(rw RecentWater, oldest, end string) (SnowpackSummary, bool) {
	var pick *NormalDay
	for i := range rw.Days {
		d := rw.Days[i]
		if d.WaterIn == nil || d.NormalIn == nil || d.Date < oldest || d.Date > end {
			continue
		}
		if pick == nil || d.Date > pick.Date {
			pick = &rw.Days[i]
		}
	}
	if pick == nil {
		return SnowpackSummary{}, false
	}
	// The percents use the source's own precision; the inches shown are rounded to a tenth.
	water, normal := *pick.WaterIn, *pick.NormalIn
	sum := SnowpackSummary{Date: pick.Date, WaterIn: *rounded(water), NormalIn: *rounded(normal)}
	if pick.NormalYears != nil {
		years := *pick.NormalYears
		sum.Normal.Years = &years
	}
	if normal < MinNormalForPercentIn {
		sum.PercentReason = ReasonTooEarly
	} else {
		sum.PercentOfNormal = percent(water, normal)
	}
	if rw.Peak != nil {
		peak := *rw.Peak
		if peak.WaterIn > 0 {
			sum.PercentOfPeak = percent(water, peak.WaterIn)
		}
		peak.WaterIn = *rounded(peak.WaterIn)
		sum.Peak = &peak
	}
	return sum, true
}

// percent is part over whole as a whole percent, rounded half away from zero.
func percent(part, whole float64) *int {
	p := int(math.Round(part / whole * 100))
	return &p
}

// history returns the station's computed season history from the cache or the source.
func (s *seasonService) history(st Station, net *normalsNetwork, now time.Time) (seasonHistory, error) {
	today := now.In(st.TimeZone())
	endDate := today.Format(dateLayout)
	return s.histories.Load(stationKey(st)+"|"+endDate, now, func() (seasonHistory, error) {
		record, err := net.source.WaterRecord(st, endDate)
		if err != nil {
			s.logger.Error("failed to get the snow water record", "station", stationKey(st), "error", err)
			return seasonHistory{}, fmt.Errorf("failed to get the snow water record for station %s: %w", stationKey(st), err)
		}
		s.warnSaved(st, record.SavedErr)
		h := buildSeason(record.Values, today, net.allYears)
		h.fetchedAt, h.partial = now, record.SavedErr != nil
		return h, nil
	}, func(h seasonHistory, err error) time.Duration {
		if err != nil || h.partial {
			return retryTTL
		}
		return RecordTTL
	})
}

// warnSaved logs that an answer goes without the saved days. It does nothing when err is nil.
func (s *seasonService) warnSaved(st Station, err error) {
	if err != nil {
		s.logger.Warn("answering without the saved snow water", "station", stationKey(st), "error", err)
	}
}
