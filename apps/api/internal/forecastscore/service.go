package forecastscore

import (
	"errors"
	"fmt"
	"time"

	"medi/internal/ttlcache"
)

const (
	// ScoresTTL is how long one station's scores are reused. They change once a day, when a new day ends.
	ScoresTTL = 6 * time.Hour
	// retryTTL is how long a failure is remembered, so a source that is down is not asked on every request.
	retryTTL = time.Minute
	// MaxCachedStations bounds the cache, one entry per station and day.
	MaxCachedStations = 200

	// StatusOK means the answer has scores for the nearest station.
	StatusOK = "ok"
	// StatusNoStation means no measuring station is in range of the area: no scores, and not an error.
	StatusNoStation = "no_station"

	dateLayout = "2006-01-02"
)

// ErrNoStation is what a StationFinder returns when no station is in range of the point.
var ErrNoStation = errors.New("no measuring station in range")

// Station is the measuring station the scores compare against.
type Station struct {
	// ID is the station number, such as 713; Triplet is its full id, such as 713:CO:SNTL.
	ID      string
	Triplet string
	// Network names the station's network: "SNOTEL", or "BC snow station" for British Columbia's
	// Automated Snow Weather Stations (MEDI-373). Triplet is unique across both.
	Network       string
	Name          string
	ElevationFt   float64
	Latitude      float64
	Longitude     float64
	DistanceMiles float64
	// URL is the station's page on the provider's site.
	URL string
	// TimeZone is the zone the station's days are dated in. Nil means UTC.
	TimeZone *time.Location
}

// ModelForecast is one model's past forecast water for one days-ahead value: Daily maps a station day,
// YYYY-MM-DD, to inches. A day with no value has no key.
type ModelForecast struct {
	Model     string
	DaysAhead int
	Daily     map[string]float64
}

// StationFinder finds the nearest measuring station to a point. It returns ErrNoStation when none is in
// range.
type StationFinder interface {
	NearestStation(latitude, longitude float64) (Station, error)
}

// MeasuredWater returns the station's measured daily water, in inches, from begin to end (YYYY-MM-DD,
// both included, on the station's calendar). A day with no reading has no key.
type MeasuredWater interface {
	DailyWater(st Station, begin, end string) (map[string]float64, error)
}

// ForecastWater returns each model's past forecast water at the station, for each days-ahead value, from
// begin to end on the station's calendar. The order of the answer is the order of the scores.
type ForecastWater interface {
	PastForecasts(st Station, begin, end string) ([]ModelForecast, error)
}

// ModelScore is one model's score for one days-ahead value.
type ModelScore struct {
	Model     string
	DaysAhead int
	Score
}

// Result is the answer for one area.
type Result struct {
	// Status is StatusOK or StatusNoStation. Only StatusOK has a station, a period and scores.
	Status  string
	Station *Station
	// From and To are the period's first and last day on the station's calendar, YYYY-MM-DD.
	From   string
	To     string
	Scores []ModelScore
}

// Service scores the models for an area's point.
type Service struct {
	stations StationFinder
	measured MeasuredWater
	forecast ForecastWater
	now      func() time.Time
	cache    *ttlcache.Cache[Result]
	// first, when set, is another service's cache, read before this one's own.
	first *ttlcache.Cache[Result]
}

// NewService builds the service on its three sources and a clock. now nil means time.Now.
func NewService(stations StationFinder, measured MeasuredWater, forecast ForecastWater, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{stations: stations, measured: measured, forecast: forecast, now: now, cache: ttlcache.New[Result](MaxCachedStations)}
}

// WithForecasts returns a service on the same stations and measured water that asks forecast for past forecasts.
// It reuses the scores s has, and keeps its own answers and failures to itself, so a call its forecast source
// refuses never stops s.
func (s *Service) WithForecasts(forecast ForecastWater) *Service {
	out := NewService(s.stations, s.measured, forecast, s.now)
	out.first = s.cache
	return out
}

// Scores returns the scores for the point. No station in range is a Result with StatusNoStation, not an
// error. Any error means a source failed; it wraps the source's error, so a caller can check for a daily
// call limit.
func (s *Service) Scores(latitude, longitude float64) (Result, error) {
	st, err := s.stations.NearestStation(latitude, longitude)
	if errors.Is(err, ErrNoStation) {
		return Result{Status: StatusNoStation, Scores: []ModelScore{}}, nil
	}
	if err != nil {
		return Result{}, fmt.Errorf("failed to find the nearest station: %w", err)
	}
	now := s.now()
	dates := Window(now, st.TimeZone)
	from, to := dates[0], dates[len(dates)-1]
	// Scores belong to the station and day, so areas near the same station share them.
	key := st.Triplet + "|" + to
	got, found := Result{}, false
	if s.first != nil {
		got, found = s.first.Get(key, now)
	}
	if !found {
		got, err = s.cache.Load(key, now, func() (Result, error) {
			return s.score(st, dates)
		}, func(_ Result, err error) time.Duration {
			if err != nil {
				return retryTTL
			}
			return ScoresTTL
		})
		if err != nil {
			return Result{}, err
		}
	}
	// The distance is the caller's point's, not the one that filled the cache.
	station := *got.Station
	station.DistanceMiles = st.DistanceMiles
	got.Station = &station
	got.From, got.To = from, to
	return got, nil
}

func (s *Service) score(st Station, dates []string) (Result, error) {
	from, to := dates[0], dates[len(dates)-1]
	measured, err := s.measured.DailyWater(st, from, to)
	if err != nil {
		return Result{}, fmt.Errorf("failed to get the measured water: %w", err)
	}
	forecasts, err := s.forecast.PastForecasts(st, from, to)
	if err != nil {
		return Result{}, fmt.Errorf("failed to get the past forecasts: %w", err)
	}
	return Result{Status: StatusOK, Station: &st, Scores: ScoreAll(dates, measured, forecasts)}, nil
}

// ScoreAll scores every model forecast against measured over dates, in the forecasts' order.
func ScoreAll(dates []string, measured map[string]float64, forecasts []ModelForecast) []ModelScore {
	out := make([]ModelScore, 0, len(forecasts))
	for _, f := range forecasts {
		out = append(out, ModelScore{Model: f.Model, DaysAhead: f.DaysAhead, Score: ScoreDays(dates, measured, f.Daily)})
	}
	return out
}

// Window returns the WindowDays days, oldest first, that end on yesterday in loc (nil means UTC). Today is
// left out: its water is not all measured yet.
func Window(now time.Time, loc *time.Location) []string {
	if loc == nil {
		loc = time.UTC
	}
	local := now.In(loc)
	yesterday := time.Date(local.Year(), local.Month(), local.Day(), 12, 0, 0, 0, loc).AddDate(0, 0, -1)
	dates := make([]string, WindowDays)
	for i := range dates {
		dates[i] = yesterday.AddDate(0, 0, i-(WindowDays-1)).Format(dateLayout)
	}
	return dates
}
