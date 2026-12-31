// Package history puts together what Medi stored about one point for each day of a date range (MEDI-683,
// ADR-0290): the avalanche forecast of the point's zone, the weather models' forecast, the snow station's
// readings and whether an AI summary was kept.
//
// It reads Firestore through its ports, and the station through snowpack's cached history. It never calls an
// avalanche center or Open-Meteo: which zone held the point each day comes from that day's stored zone map.
package history

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"slices"
	"sync"
	"time"

	"medi/internal/avalanche"
	"medi/internal/avalanchehistory"
	"medi/internal/forecastcheck"
	"medi/internal/providers/openmeteo"
	"medi/internal/snowpack"
	"medi/internal/summary"
	"medi/internal/timezone"
)

const (
	// MaxDays is the most days one answer covers: a season, October 1 to June 7.
	MaxDays = 250
	// DailyDayCap is the most days one process reads in one UTC day, for everyone together: 200 seasons. A day
	// costs at most 5 document reads, more when a center issued twice, so this is about 250,000 of them, or $0.15.
	DailyDayCap = 50_000
	// maxReads is how many Firestore reads one request makes at the same time.
	maxReads = 8
	// chunkDays is how many days one read covers, so that a season's reads run side by side. The adapters'
	// pages hold a few more documents than this, so a read is one query unless a center issued more often.
	chunkDays = 20
	// stationWait is how long an answer waits for the station's days. A read that takes longer goes on and
	// fills the station cache for the next request.
	stationWait = 12 * time.Second
)

var (
	// ErrInvalidPoint means the latitude or longitude is out of range.
	ErrInvalidPoint = errors.New("latitude must be between -90 and 90, and longitude between -180 and 180")
	// ErrInvalidRange means the dates are not YYYY-MM-DD, are out of order or cover more than MaxDays.
	ErrInvalidRange = fmt.Errorf("from and to must be two dates in order, YYYY-MM-DD, at most %d days", MaxDays)
	// ErrDailyCap means the day's DailyDayCap is used up.
	ErrDailyCap = errors.New("reached the daily cap of history reads")
)

// Avalanche reads the stored avalanche forecasts and zone maps. avalanchehistory/firestorehistory implements it.
type Avalanche interface {
	// Tiles returns the zone map tiles of one country that hold a point, for each day that has one.
	Tiles(ctx context.Context, country string, latitude, longitude float64, from, to string) ([]avalanchehistory.MapTile, error)
	// ZoneDays returns every issue of one zone's forecast with a valid day in the range.
	ZoneDays(ctx context.Context, country, centerID, zoneID, from, to string) ([]avalanchehistory.Record, error)
}

// Weather reads the daily forecast records. forecastcheck/firestorerecords implements it.
type Weather interface {
	// DaysZero returns each model's values for the issue date itself, by issue date and model ID, for a point
	// in hundredths of a degree.
	DaysZero(ctx context.Context, latE2, lonE2 int64, from, to string) (map[string]map[string]forecastcheck.DayZero, error)
}

// Summaries says which days have a dated AI summary. summary.Store implements it.
type Summaries interface {
	DatedDays(ctx context.Context, key, from, to string) ([]string, error)
}

// Stations is the measured days at the station near a point. snowpack.HistoryService implements it.
type Stations interface {
	GetStationHistory(latitude, longitude float64, from, to string) (*snowpack.StationHistory, error)
}

// Timezones names a point's IANA time zone, offline.
type Timezones interface {
	GetTimezone(latitude, longitude float64) (string, error)
}

// StationStatus says what the answer's station part holds.
type StationStatus string

const (
	StationOK StationStatus = "ok"
	// StationNone means no station is near enough.
	StationNone StationStatus = "none"
	// StationFailed means the station's network failed or was too slow, so its days are not known.
	StationFailed StationStatus = "failed"
)

// History is one point's days.
type History struct {
	TimeZone      string
	StationStatus StationStatus
	// Station is nil unless StationStatus is StationOK. Its Days are nil: each is in Days.
	Station *snowpack.StationHistory
	// Days has one entry per local date of the range, oldest first.
	Days   []Day
	Season Season
}

// Day is one local date. A part Medi has nothing stored for is nil.
type Day struct {
	Date string
	// Avalanche is the last forecast issued for the day. Nil means Medi has none, never Low.
	Avalanche *Avalanches
	Weather   *DayWeather
	Station   *snowpack.HistoryDay
	// HasSummary says whether an AI summary was kept for the day.
	HasSummary bool
}

// Avalanches is one day's stored avalanche forecast.
type Avalanches struct {
	avalanchehistory.Record
	// Today is the day's own danger, nil when the forecast rates only other days.
	Today *avalanchehistory.DangerDay
}

// Highest is the highest band's level that day, 1 to 5, or 0 with no rating.
func (a *Avalanches) Highest() int {
	if a == nil || a.Today == nil {
		return 0
	}
	return max(a.Today.Upper.Level, a.Today.Middle.Level, a.Today.Lower.Level)
}

// Service answers for a point and a range.
type Service struct {
	avalanche Avalanche
	weather   Weather
	summaries Summaries
	stations  Stations
	timezones Timezones
	logger    *slog.Logger
	// stationWait is stationWait outside tests.
	stationWait time.Duration
	now         func() time.Time

	// mu guards the count of days read in one UTC day.
	mu       sync.Mutex
	countDay string
	count    int
}

// NewService returns a Service over its ports.
func NewService(avalanche Avalanche, weather Weather, summaries Summaries, stations Stations, timezones Timezones, logger *slog.Logger, now func() time.Time) *Service {
	return &Service{avalanche: avalanche, weather: weather, summaries: summaries, stations: stations, timezones: timezones,
		logger: logger.With("component", "history-service"), stationWait: stationWait, now: now}
}

// spend counts the days one request reads, or returns ErrDailyCap when they no longer fit in today's cap.
func (s *Service) spend(days int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if today := s.now().UTC().Format(time.DateOnly); today != s.countDay {
		s.countDay, s.count = today, 0
	}
	if s.count+days > DailyDayCap {
		return ErrDailyCap
	}
	s.count += days
	return nil
}

// span is a run of days, both ends included, YYYY-MM-DD.
type span struct{ from, to string }

// chunks cuts the span into spans of at most chunkDays days.
func (s span) chunks() []span {
	first, err1 := time.Parse(time.DateOnly, s.from)
	last, err2 := time.Parse(time.DateOnly, s.to)
	if err1 != nil || err2 != nil {
		return nil
	}
	var out []span
	for d := first; !d.After(last); d = d.AddDate(0, 0, chunkDays) {
		end := d.AddDate(0, 0, chunkDays-1)
		if end.After(last) {
			end = last
		}
		out = append(out, span{d.Format(time.DateOnly), end.Format(time.DateOnly)})
	}
	return out
}

// Get returns every day from from to to, both YYYY-MM-DD on the point's own calendar and included. It returns
// ErrInvalidPoint or ErrInvalidRange for bad input, ErrDailyCap when today's reads are used up, and any other
// error when the stored days can't be read. A station that fails does not fail the answer.
func (s *Service) Get(ctx context.Context, latitude, longitude float64, from, to string) (*History, error) {
	if math.IsNaN(latitude) || latitude < -90 || latitude > 90 || math.IsNaN(longitude) || longitude < -180 || longitude > 180 {
		return nil, ErrInvalidPoint
	}
	first, err1 := time.Parse(time.DateOnly, from)
	last, err2 := time.Parse(time.DateOnly, to)
	if err1 != nil || err2 != nil || last.Before(first) || last.After(first.AddDate(0, 0, MaxDays-1)) {
		return nil, ErrInvalidRange
	}
	zone, err := s.timezones.GetTimezone(latitude, longitude)
	if err != nil {
		return nil, fmt.Errorf("look up the point's time zone: %w", err)
	}
	if err := s.spend(int(last.Sub(first)/(24*time.Hour)) + 1); err != nil {
		return nil, err
	}
	p := place{latitude: latitude, longitude: longitude, timeZone: zone, days: span{from, to}}

	type measured struct {
		history *snowpack.StationHistory
		status  StationStatus
	}
	station := make(chan measured, 1)
	go func() {
		h, status := s.station(p)
		station <- measured{h, status}
	}()

	reads := newReader(ctx)
	defer reads.stop(nil)
	var weatherDays map[string]*DayWeather
	var danger map[string]*Avalanches
	var summaryDays map[string]bool
	var parts sync.WaitGroup
	parts.Go(func() { weatherDays = s.weatherDays(reads, p) })
	parts.Go(func() {
		zones := s.zones(reads, p)
		if reads.failed() != nil {
			return
		}
		var both sync.WaitGroup
		both.Go(func() { danger = s.forecasts(reads, zones, p) })
		both.Go(func() { summaryDays = s.summaryDays(reads, zones, p) })
		both.Wait()
	})
	parts.Wait()
	if err := reads.failed(); err != nil {
		return nil, fmt.Errorf("read the stored days: %w", err)
	}

	out := &History{TimeZone: zone, StationStatus: StationFailed}
	wait := time.NewTimer(s.stationWait)
	defer wait.Stop()
	select {
	case m := <-station:
		out.Station, out.StationStatus = m.history, m.status
	case <-wait.C:
		s.logger.Warn("the station's days took too long; the answer goes without them")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	byDate := map[string]*snowpack.HistoryDay{}
	if out.Station != nil {
		for i, d := range out.Station.Days {
			if d != (snowpack.HistoryDay{Date: d.Date}) {
				byDate[d.Date] = &out.Station.Days[i]
			}
		}
		withoutDays := *out.Station
		withoutDays.Days = nil
		out.Station = &withoutDays
	}
	for d := first; !d.After(last); d = d.AddDate(0, 0, 1) {
		date := d.Format(time.DateOnly)
		out.Days = append(out.Days, Day{Date: date, Avalanche: danger[date], Weather: weatherDays[date],
			Station: byDate[date], HasSummary: summaryDays[date]})
	}
	out.Season = SeasonOf(out.Days)
	return out, nil
}

// place is the point and range one request is about.
type place struct {
	latitude, longitude float64
	timeZone            string
	days                span
}

// station reads the station's days.
func (s *Service) station(p place) (*snowpack.StationHistory, StationStatus) {
	h, err := s.stations.GetStationHistory(p.latitude, p.longitude, p.days.from, p.days.to)
	switch {
	case errors.Is(err, snowpack.ErrNoHistoryStation):
		return nil, StationNone
	case err != nil || h == nil:
		s.logger.Error("the station's days could not be read; the answer goes without them", "error", err)
		return nil, StationFailed
	}
	return h, StationOK
}

// zoneRef names one zone of the stored records.
type zoneRef struct{ country, centerID, zoneID string }

// zones returns the zone that held the point on each day that has a zone map. It looks the point up as the
// live forecast does: Avalanche Canada's zones first for a point in Canada, and only avalanche.org's elsewhere.
// A day with no zone map, or whose map has no zone there, has no key.
func (s *Service) zones(reads *reader, p place) map[string]zoneRef {
	countries := []string{"US"}
	if timezone.IsCanadian(p.timeZone) {
		countries = []string{"CA", "US"}
	}
	var mu sync.Mutex
	found := map[string]map[string]zoneRef{}
	var tasks []task
	for _, country := range countries {
		found[country] = map[string]zoneRef{}
		for _, days := range p.days.chunks() {
			tasks = append(tasks, func(ctx context.Context) error {
				tiles, err := s.avalanche.Tiles(ctx, country, p.latitude, p.longitude, days.from, days.to)
				if err != nil {
					return err
				}
				mu.Lock()
				defer mu.Unlock()
				for _, tile := range tiles {
					if zone, ok := tile.Find(p.latitude, p.longitude); ok {
						found[country][tile.Day] = zoneRef{country, zone.CenterID, zone.ZoneID}
					}
				}
				return nil
			})
		}
	}
	reads.all(tasks)
	out := map[string]zoneRef{}
	for _, country := range countries {
		for day, zone := range found[country] {
			if _, ok := out[day]; !ok {
				out[day] = zone
			}
		}
	}
	return out
}

// forecasts returns the last issue for each day, for the zone that held the point that day.
func (s *Service) forecasts(reads *reader, zones map[string]zoneRef, p place) map[string]*Avalanches {
	// The point is mostly in one zone all season, so each run of days in the same zone is read at once.
	type run struct {
		zone zoneRef
		days span
	}
	var runs []run
	for _, day := range slices.Sorted(maps.Keys(zones)) {
		if n := len(runs); n > 0 && runs[n-1].zone == zones[day] {
			runs[n-1].days.to = day
			continue
		}
		runs = append(runs, run{zones[day], span{day, day}})
	}
	var mu sync.Mutex
	out := map[string]*Avalanches{}
	var tasks []task
	for _, r := range runs {
		for _, days := range r.days.chunks() {
			tasks = append(tasks, func(ctx context.Context) error {
				records, err := s.avalanche.ZoneDays(ctx, r.zone.country, r.zone.centerID, r.zone.zoneID, days.from, days.to)
				if err != nil {
					return err
				}
				mu.Lock()
				defer mu.Unlock()
				for _, record := range records {
					// A run can reach over a day with no zone map, whose zone is not known.
					if zones[record.ValidDay] != r.zone {
						continue
					}
					if last := out[record.ValidDay]; last != nil && !record.IssuedAt.After(last.IssuedAt) {
						continue
					}
					out[record.ValidDay] = newAvalanches(record)
				}
				return nil
			})
		}
	}
	reads.all(tasks)
	return out
}

func newAvalanches(record avalanchehistory.Record) *Avalanches {
	a := &Avalanches{Record: record}
	if i := slices.IndexFunc(record.Danger, func(d avalanchehistory.DangerDay) bool { return d.Date == record.ValidDay }); i >= 0 {
		a.Today = &record.Danger[i]
	}
	return a
}

// summaryDays returns the days with a kept summary. A summary's key names the avalanche zone, or why there was
// no forecast when it was made, so every key the point could have had is asked for.
func (s *Service) summaryDays(reads *reader, zones map[string]zoneRef, p place) map[string]bool {
	rounded := openmeteo.RoundPoint(p.latitude, p.longitude)
	key := func(section summary.AvalancheSection) string {
		return summary.ShareKey(&summary.Bundle{TimeZone: p.timeZone, Avalanche: section,
			Point: summary.Point{Latitude: rounded.Latitude(), Longitude: rounded.Longitude()}})
	}
	keys := map[string]bool{}
	for _, missing := range []string{summary.MissingNoZone, summary.MissingNoForecast, summary.MissingOffSeason, summary.MissingSourceFailed} {
		keys[key(summary.AvalancheSection{Missing: missing})] = true
	}
	for _, zone := range zones {
		source := avalanche.AvalancheOrgName
		if zone.country == "CA" {
			source = avalanche.AvalancheCanadaName
		}
		keys[key(summary.AvalancheSection{Source: source, CenterID: zone.centerID, ZoneID: zone.zoneID})] = true
	}
	var mu sync.Mutex
	out := map[string]bool{}
	var tasks []task
	for k := range keys {
		tasks = append(tasks, func(ctx context.Context) error {
			days, err := s.summaries.DatedDays(ctx, k, p.days.from, p.days.to)
			mu.Lock()
			defer mu.Unlock()
			for _, day := range days {
				out[day] = true
			}
			return err
		})
	}
	reads.all(tasks)
	return out
}

// weatherDays returns the models' forecast for each day with a record.
func (s *Service) weatherDays(reads *reader, p place) map[string]*DayWeather {
	rounded := openmeteo.RoundPoint(p.latitude, p.longitude)
	var mu sync.Mutex
	out := map[string]*DayWeather{}
	var tasks []task
	for _, days := range p.days.chunks() {
		tasks = append(tasks, func(ctx context.Context) error {
			records, err := s.weather.DaysZero(ctx, rounded.LatE2, rounded.LonE2, days.from, days.to)
			mu.Lock()
			defer mu.Unlock()
			for date, models := range records {
				if w := acrossModels(models); w != nil {
					out[date] = w
				}
			}
			return err
		})
	}
	reads.all(tasks)
	return out
}
