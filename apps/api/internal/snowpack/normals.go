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

// ErrNoNormalStation means no station within NormalsMaxDistanceMiles has a water reading from the last
// MaxReadingAgeDays days with a normal for that day, among the MaxNormalStationsTried nearest.
var ErrNoNormalStation = errors.New("no SNOTEL station within 50 miles has a recent snow water reading and a normal")

// NormalsSource is where daily snow water and its normals come from. The SNOTEL adapter (NewSNOTELNormals)
// implements it; another network, such as British Columbia's, can come behind the same port.
type NormalsSource interface {
	// RecentWater returns the station's daily water from begin to end, both YYYY-MM-DD and included, with each
	// day's normal, and the station's usual peak. One small request.
	RecentWater(st Station, begin, end string) (RecentWater, error)
	// WaterRecord returns every daily water value the station has up to end, in any order. One large request.
	WaterRecord(st Station, end string) ([]WaterValue, error)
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
}

// NormalDay is one day's water and the normal for that date, in inches. Each is nil when missing, never 0.
type NormalDay struct {
	Date     string
	WaterIn  *float64
	NormalIn *float64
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
	// FetchedAt is when the readings came from the source.
	FetchedAt time.Time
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
	source   NormalsSource
	logger   *slog.Logger
	now      func() time.Time
	recent   *ttlcache.Cache[recentAnswer]
	records  *ttlcache.Cache[seasonHistory]
}

// recentAnswer is one station's cached summary, without the station. found is false when the station has no
// recent water with a normal.
type recentAnswer struct {
	summary SnowpackSummary
	found   bool
}

// seasonHistory is one station's cached, computed season history.
type seasonHistory struct {
	season    int
	days      []SeasonDay
	past      []PastSeason
	fetchedAt time.Time
}

// NewSeasonService builds the season service on the real SNOTEL client and the given station list.
func NewSeasonService(stations StationLister, logger *slog.Logger, userAgent string) SeasonService {
	return NewSeasonServiceWithSource(stations, NewSNOTELNormals(snotel.NewClient(logger, userAgent)), logger, time.Now)
}

// NewSeasonServiceWithSource builds the season service on any station list, source and clock, for tests.
func NewSeasonServiceWithSource(stations StationLister, source NormalsSource, logger *slog.Logger, now func() time.Time) SeasonService {
	return &seasonService{
		stations: stations,
		source:   source,
		logger:   logger.With("component", "snowpack-season-service"),
		now:      now,
		recent:   ttlcache.New[recentAnswer](MaxCachedStations),
		records:  ttlcache.New[seasonHistory](MaxCachedRecords),
	}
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
	h, err := s.history(sum.Station, now)
	if err != nil {
		return nil, err
	}
	return &SnowSeason{Summary: sum, Season: h.season, Days: h.days, PastSeasons: h.past, FetchedAt: h.fetchedAt}, nil
}

// summary is the one rule for which station: the nearest within NormalsMaxDistanceMiles with a water reading
// from the last MaxReadingAgeDays days and a normal for that day, asking at most MaxNormalStationsTried,
// nearest first. A failed station stops the search with its error, so a passing failure never swaps in a
// further station and the page and the table always agree.
func (s *seasonService) summary(latitude, longitude float64, now time.Time) (SnowpackSummary, error) {
	if err := checkPoint(latitude, longitude); err != nil {
		return SnowpackSummary{}, err
	}
	stations, err := s.stations.ListStations()
	if err != nil {
		return SnowpackSummary{}, err
	}
	for _, st := range nearest(latitude, longitude, stations, NormalsMaxDistanceMiles, MaxNormalStationsTried) {
		got, err := s.recentAt(st, now)
		if err != nil {
			return SnowpackSummary{}, err
		}
		if got.found {
			sum := got.summary
			sum.Station = st
			return sum, nil
		}
	}
	return SnowpackSummary{}, ErrNoNormalStation
}

// recentAt returns the station's summary from the cache or the source.
func (s *seasonService) recentAt(st Station, now time.Time) (recentAnswer, error) {
	end := now.In(st.TimeZone())
	endDate := end.Format(dateLayout)
	oldest := end.AddDate(0, 0, -MaxReadingAgeDays).Format(dateLayout)
	return s.recent.Load(st.Triplet+"|"+endDate, now, func() (recentAnswer, error) {
		rw, err := s.source.RecentWater(st, oldest, endDate)
		if err != nil {
			s.logger.Error("failed to get recent snow water and normals", "station", st.Triplet, "error", err)
			return recentAnswer{}, fmt.Errorf("failed to get snow water for station %s: %w", st.Triplet, err)
		}
		sum, found := summarize(rw, oldest, endDate)
		sum.FetchedAt = now
		return recentAnswer{summary: sum, found: found}, nil
	}, func(_ recentAnswer, err error) time.Duration {
		if err != nil {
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
	sum := SnowpackSummary{Date: pick.Date, WaterIn: *pick.WaterIn, NormalIn: *pick.NormalIn}
	if sum.NormalIn < MinNormalForPercentIn {
		sum.PercentReason = ReasonTooEarly
	} else {
		sum.PercentOfNormal = percent(sum.WaterIn, sum.NormalIn)
	}
	if rw.Peak != nil {
		peak := *rw.Peak
		sum.Peak = &peak
		if peak.WaterIn > 0 {
			sum.PercentOfPeak = percent(sum.WaterIn, peak.WaterIn)
		}
	}
	return sum, true
}

// percent is part over whole as a whole percent, rounded half away from zero.
func percent(part, whole float64) *int {
	p := int(math.Round(part / whole * 100))
	return &p
}

// history returns the station's computed season history from the cache or the source.
func (s *seasonService) history(st Station, now time.Time) (seasonHistory, error) {
	today := now.In(st.TimeZone())
	endDate := today.Format(dateLayout)
	return s.records.Load(st.Triplet+"|"+endDate, now, func() (seasonHistory, error) {
		values, err := s.source.WaterRecord(st, endDate)
		if err != nil {
			s.logger.Error("failed to get the snow water record", "station", st.Triplet, "error", err)
			return seasonHistory{}, fmt.Errorf("failed to get the snow water record for station %s: %w", st.Triplet, err)
		}
		h := buildSeason(values, today)
		h.fetchedAt = now
		return h, nil
	}, func(_ seasonHistory, err error) time.Duration {
		if err != nil {
			return retryTTL
		}
		return RecordTTL
	})
}
