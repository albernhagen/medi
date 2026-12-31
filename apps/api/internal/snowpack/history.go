package snowpack

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"sync"
	"time"

	"medi/internal/providers/snotel"
	"medi/internal/ttlcache"
)

// Station history by day (MEDI-682, ADR-0272): the snow depth, new snow, snow water and low and high
// temperature measured at the station near a point, for a range of days. It is fetched when asked for and kept
// in memory.
const (
	// MaxHistoryDays is the most days one answer covers: a season with a February 29.
	MaxHistoryDays = 366
	// HistoryOpenTTL is how long a day that can still change is reused: today, or a day history.go's settled
	// says is not final yet.
	HistoryOpenTTL = 3 * time.Hour
	// HistoryTTL is how long a station's settled days are reused.
	HistoryTTL = 30 * 24 * time.Hour
	// HistoryDailyCallCap is the most SNOTEL calls one process makes for station history in one UTC day. The
	// station list is not counted. British Columbia's and Alberta's calls count toward their adapters' own caps.
	HistoryDailyCallCap = 500
	// MaxCachedHistoryStations and maxCachedHistoryDays bound the cache: about 15 MB when full.
	MaxCachedHistoryStations = 100
	maxCachedHistoryDays     = 800

	// historySettleHours is how long after a day ends its readings can still be arriving.
	historySettleHours = 6
	// historyLateDays is how many days back a missing reading may still be filled in by the source.
	historyLateDays = 3
	// historyMinTempF and historyMaxTempF bound a plausible air temperature; anything outside is missing.
	historyMinTempF, historyMaxTempF = -76.0, 122.0
)

var (
	// ErrInvalidHistoryRange means the dates are not YYYY-MM-DD, are out of order or cover more than
	// MaxHistoryDays.
	ErrInvalidHistoryRange = errors.New("the range must be two dates in order, YYYY-MM-DD, at most 366 days")
	// ErrNoHistoryStation means no SNOTEL, British Columbia or Alberta station is within MaxDistanceMiles, and
	// no station list failed.
	ErrNoHistoryStation = errors.New("no snow station within 25 miles")
	// ErrHistoryCallCap means the day's SNOTEL calls for station history are used up.
	ErrHistoryCallCap = errors.New("reached the daily cap of SNOTEL calls for station history")
)

// historyElements are the daily elements asked for, in one call per station.
var historyElements = []string{snotel.SnowDepthElement, snotel.WaterEquivalentElement, snotel.AirTempMaxElement, snotel.AirTempMinElement}

// HistoryProvider is the part of the AWDB REST API station history needs. snotel.Client implements it.
type HistoryProvider interface {
	GetDailyData(triplet string, elements []string, begin, end string) ([]snotel.StationData, error)
}

// DailySeasonNetwork is a network with its stations' water record and this season's daily depth, water and
// temperature: British Columbia's, through bcsnow.Client. The adapter converts to inches and degrees F, drops
// values that are not plausible, and caches its own answers.
type DailySeasonNetwork interface {
	WaterRecordNetwork
	// DailySeason returns one station's days of the current season.
	DailySeason(stationID string) (DailySeason, error)
}

// DailySeason is what a network holds of one station's current season.
type DailySeason struct {
	// DepthFrom, WaterFrom and TempFrom are the first day the network holds each for, and empty when it holds
	// none for this station. A value before that day covers only part of it and must not be used.
	DepthFrom, WaterFrom, TempFrom string
	// Days are the days with a reading, by date in the network's time zone. A day without one has no entry.
	Days map[string]DayReadings
}

// DayReadings is one day's last depth and water, in inches, and its low and high temperature, in degrees F.
// Each is nil when missing, never 0.
type DayReadings struct {
	DepthIn *float64
	WaterIn *float64
	LowF    *float64
	HighF   *float64
}

// HistoryService answers with a station's measured days near a point.
type HistoryService interface {
	// GetStationHistory returns every day from from to to, both YYYY-MM-DD on the station's calendar and
	// included. It returns ErrInvalidLatitude, ErrInvalidLongitude or ErrInvalidHistoryRange for bad input,
	// ErrNoHistoryStation when no station is in range, and any other error when a source failed.
	GetStationHistory(latitude, longitude float64, from, to string) (*StationHistory, error)
}

// StationHistory is one station's measured days.
type StationHistory struct {
	// Station has the name, elevation and distance from the point.
	Station Station
	// Source credits the station's network.
	Source Credit
	// Days has one entry per day of the range, oldest first.
	Days []HistoryDay
	// Unavailable are the values the source does not publish, and for which days of the range, up to the
	// station's today. A later day has no value of any kind and is never listed. A value that is nil on any
	// other day had no reading, or is Alberta's water on a day Medi did not save.
	Unavailable []HistoryGap
}

// HistoryDay is one day at the station. Depth and water are the day's last reading. Each value is nil when
// missing, never 0.
type HistoryDay struct {
	Date    string
	DepthIn *float64
	// NewSnowIn is the rise in depth from the day before, never below 0, and nil when either depth is missing.
	NewSnowIn *float64
	WaterIn   *float64
	LowF      *float64
	HighF     *float64
}

// HistoryField names a value of a HistoryDay.
type HistoryField string

// The values of a HistoryDay a source may not publish.
const (
	HistoryDepth   HistoryField = "depth"
	HistoryNewSnow HistoryField = "newSnow"
	HistoryLow     HistoryField = "lowTemperature"
	HistoryHigh    HistoryField = "highTemperature"
)

// HistoryGap is a run of days, both ends included, for which the source does not publish Field.
type HistoryGap struct {
	Field    HistoryField
	From, To string
}

// sourceDay is one day as its source has it. noDepth and noTemps are true when the source publishes none for
// the day, which is not the same as a missing reading. waterUnread is true when the day's water was not asked
// for, so whether it has one is not known.
type sourceDay struct {
	DayReadings
	noDepth, noTemps, waterUnread bool
}

func (d sourceDay) empty() bool { return d.DayReadings == DayReadings{} }

// complete reports whether the day has every value its source publishes.
func (d sourceDay) complete() bool {
	return d.WaterIn != nil && (d.noDepth || d.DepthIn != nil) && (d.noTemps || (d.LowF != nil && d.HighF != nil))
}

// historyNetwork is one station network's list and days.
type historyNetwork struct {
	name   string
	credit Credit
	// inArea reports whether the point could have one of its stations in range; outside, it is never asked.
	inArea   func(latitude, longitude float64) bool
	stations func() ([]Station, error)
	// days returns the station's days from one date to another, both included and at most MaxHistoryDays+1. A
	// day with no entry has no reading. Water before waterFrom is not needed: a source may skip reading it, and
	// then sets the day's waterUnread.
	days func(st Station, from, to, waterFrom string) (map[string]sourceDay, error)
}

type historyService struct {
	networks []historyNetwork
	logger   *slog.Logger
	now      func() time.Time
	cache    *ttlcache.Cache[*stationDayCache]

	// mu guards the count of SNOTEL calls of one UTC day.
	mu      sync.Mutex
	callDay string
	calls   int
}

// stationDayCache keeps one station's days, so a range asks its source only for the days it lacks. mu is held
// during a fetch, so callers that ask together share it.
type stationDayCache struct {
	mu   sync.Mutex
	days map[string]cachedDay
	// err is the last failure, returned again until errUntil.
	err      error
	errUntil time.Time
}

type cachedDay struct {
	sourceDay
	until time.Time
}

// NewHistoryService builds the history service on the real SNOTEL client and the given station list, and on
// British Columbia's and Alberta's stations when bc or ab is not nil. abSaved holds Alberta's saved days.
func NewHistoryService(stations StationLister, bc DailySeasonNetwork, ab WaterRecordNetwork, abSaved StationWaterStore, logger *slog.Logger, userAgent string) HistoryService {
	return NewHistoryServiceWithProviders(stations, snotel.NewClient(logger, userAgent), bc, ab, abSaved, logger, time.Now)
}

// NewHistoryServiceWithProviders builds the history service on any station list, providers and clock.
func NewHistoryServiceWithProviders(stations StationLister, provider HistoryProvider, bc DailySeasonNetwork, ab WaterRecordNetwork, abSaved StationWaterStore, logger *slog.Logger, now func() time.Time) HistoryService {
	s := &historyService{
		logger: logger.With("component", "snowpack-history-service"),
		now:    now,
		cache:  ttlcache.New[*stationDayCache](MaxCachedHistoryStations),
	}
	s.networks = []historyNetwork{{
		name:     NetworkSNOTEL,
		credit:   Credit{Name: SourceName, URL: SourceURL},
		inArea:   func(_, _ float64) bool { return true },
		stations: stations.ListStations,
		days: func(st Station, from, to, _ string) (map[string]sourceDay, error) {
			return s.snotelDays(provider, st, from, to)
		},
	}}
	if bc != nil {
		s.networks = append(s.networks, historyNetwork{
			name:     NetworkBC,
			credit:   Credit{Name: BCSourceName, URL: BCSourceURL, Attribution: BCAttribution},
			inArea:   inBCArea,
			stations: func() ([]Station, error) { return recordStations(bc, NetworkBC, bcDayZone) },
			days: func(st Station, from, to, waterFrom string) (map[string]sourceDay, error) {
				return bcHistoryDays(bc, st, from, to, waterFrom)
			},
		})
	}
	if ab != nil {
		s.networks = append(s.networks, historyNetwork{
			name:     NetworkAB,
			credit:   Credit{Name: ABSourceName, URL: ABSourceURL, Attribution: ABAttribution},
			inArea:   inABArea,
			stations: func() ([]Station, error) { return recordStations(ab, NetworkAB, abDayZone) },
			days: func(st Station, from, to, _ string) (map[string]sourceDay, error) {
				return abHistoryDays(ab, abSaved, st, from, to)
			},
		})
	}
	return s
}

func recordStations(n WaterRecordNetwork, network string, zone *time.Location) ([]Station, error) {
	raw, err := n.Stations()
	if err != nil {
		return nil, err
	}
	return mapRecordStations(raw, network, zone), nil
}

// GetStationHistory picks the station like the measured depth chart: the nearest within MaxDistanceMiles with a
// depth or water reading in the range, among the MaxStationsTried nearest, or else the nearest with every such
// value missing. Like the season, it weighs SNOTEL's, British Columbia's and Alberta's stations together, and
// after a station fails it asks no further station of that network.
func (s *historyService) GetStationHistory(latitude, longitude float64, from, to string) (*StationHistory, error) {
	if err := checkPoint(latitude, longitude); err != nil {
		return nil, err
	}
	first, err1 := time.Parse(dateLayout, from)
	last, err2 := time.Parse(dateLayout, to)
	if err1 != nil || err2 != nil || last.Before(first) || last.After(first.AddDate(0, 0, MaxHistoryDays-1)) {
		return nil, fmt.Errorf("%w: got %q to %q", ErrInvalidHistoryRange, from, to)
	}
	now := s.now()
	byName := map[string]historyNetwork{}
	var stations []Station
	var listErr, stationErr error
	for _, n := range s.networks {
		if !n.inArea(latitude, longitude) {
			continue
		}
		list, err := n.stations()
		if err != nil {
			s.logger.Error("failed to get a station list", "network", n.name, "error", err)
			listErr = errors.Join(listErr, fmt.Errorf("failed to get the %s list: %w", n.name, err))
			continue
		}
		byName[n.name] = n
		stations = append(append([]Station{}, stations...), list...)
	}

	var nearestEmpty *StationHistory
	asked := 0
	for _, st := range nearest(latitude, longitude, stations, MaxDistanceMiles, len(stations)) {
		n, ok := byName[st.Network]
		if !ok {
			continue
		}
		if asked == MaxStationsTried {
			break
		}
		asked++
		days, err := s.stationDays(n, st, first, last, now)
		if err != nil {
			delete(byName, n.name)
			// A nearer station that answered without readings still stands.
			if nearestEmpty == nil {
				stationErr = errors.Join(stationErr, err)
			}
			continue
		}
		got, found := buildHistory(st, n.credit, days, first, last, now.In(st.TimeZone()).Format(dateLayout))
		if found {
			return got, nil
		}
		if nearestEmpty == nil {
			nearestEmpty = got
		}
	}
	switch {
	case stationErr != nil:
		return nil, stationErr
	case nearestEmpty != nil:
		return nearestEmpty, nil
	case listErr != nil:
		return nil, listErr
	}
	return nil, ErrNoHistoryStation
}

// stationDays returns the station's days from the day before first, whose depth gives first's new snow, to last,
// from the cache and, for the days it lacks, the source: one request for the span from the first such day to
// the last. Days after the station's today are never asked for and have no entry.
func (s *historyService) stationDays(n historyNetwork, st Station, first, last, now time.Time) (map[string]sourceDay, error) {
	c, err := s.cache.Load(stationKey(st), now, func() (*stationDayCache, error) {
		return &stationDayCache{days: map[string]cachedDay{}}, nil
	}, func(*stationDayCache, error) time.Duration { return HistoryTTL })
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	from, waterFrom := first.AddDate(0, 0, -1).Format(dateLayout), first.Format(dateLayout)
	to := min(last.Format(dateLayout), now.In(st.TimeZone()).Format(dateLayout))
	askFrom, askTo := "", ""
	eachDate(from, to, func(date string) {
		if day, ok := c.days[date]; ok && now.Before(day.until) && (!day.waterUnread || date < waterFrom) {
			return
		}
		if askFrom == "" {
			askFrom = date
		}
		askTo = date
	})
	if askFrom != "" {
		if now.Before(c.errUntil) {
			return nil, c.err
		}
		got, err := n.days(st, askFrom, askTo, waterFrom)
		if err != nil {
			s.logger.Error("failed to get a station's days", "station", stationKey(st), "error", err)
			c.err, c.errUntil = fmt.Errorf("failed to get the days of station %s: %w", stationKey(st), err), now.Add(retryTTL)
			return nil, c.err
		}
		c.err, c.errUntil = nil, time.Time{}
		// An answer with no value at all may be the source's fault, so it is not kept for long.
		nothing := true
		for _, d := range got {
			nothing = nothing && d.empty()
		}
		eachDate(askFrom, askTo, func(date string) {
			day := got[date]
			// A day still good keeps its reading: on October 1 British Columbia drops last season's depths. It
			// only takes the water it was kept without.
			if old, ok := c.days[date]; ok && now.Before(old.until) {
				if !old.waterUnread {
					return
				}
				water, unread := day.WaterIn, day.waterUnread
				day = old.sourceDay
				day.WaterIn, day.waterUnread = water, unread
			}
			until := now.Add(HistoryOpenTTL)
			if !nothing && settled(date, day, st.TimeZone(), now) {
				until = now.Add(HistoryTTL)
			}
			c.days[date] = cachedDay{sourceDay: day, until: until}
		})
		if len(c.days) > maxCachedHistoryDays {
			maps.DeleteFunc(c.days, func(date string, _ cachedDay) bool { return date < from || date > to })
		}
	}
	out := map[string]sourceDay{}
	eachDate(from, to, func(date string) { out[date] = c.days[date].sourceDay })
	return out, nil
}

// settled reports whether a day read now is final: it ended at least historySettleHours ago with every value
// its source publishes, or more than historyLateDays days ago with any.
func settled(date string, d sourceDay, zone *time.Location, now time.Time) bool {
	day, err := time.ParseInLocation(dateLayout, date, zone)
	if err != nil {
		return false
	}
	end := day.AddDate(0, 0, 1)
	if d.complete() {
		return !now.Before(end.Add(historySettleHours * time.Hour))
	}
	return !now.Before(end.AddDate(0, 0, historyLateDays))
}

// eachDate calls f for every date from from to to, both YYYY-MM-DD and included.
func eachDate(from, to string, f func(date string)) {
	first, err1 := time.Parse(dateLayout, from)
	last, err2 := time.Parse(dateLayout, to)
	if err1 != nil || err2 != nil {
		return
	}
	for d := first; !d.After(last); d = d.AddDate(0, 0, 1) {
		f(d.Format(dateLayout))
	}
}

// buildHistory works out the answer from the station's days, which start the day before first. today is the
// station's: no later day is listed as unavailable. found is false when no day of the range has a depth or
// water reading.
func buildHistory(st Station, credit Credit, days map[string]sourceDay, first, last time.Time, today string) (h *StationHistory, found bool) {
	h = &StationHistory{Station: st, Source: credit}
	gaps := map[HistoryField]*HistoryGap{}
	fields := []HistoryField{HistoryDepth, HistoryNewSnow, HistoryLow, HistoryHigh}
	var runs []*HistoryGap
	before := days[first.AddDate(0, 0, -1).Format(dateLayout)]
	for d := first; !d.After(last); d = d.AddDate(0, 0, 1) {
		date := d.Format(dateLayout)
		day := days[date]
		out := HistoryDay{Date: date, DepthIn: roundedOrNil(day.DepthIn), WaterIn: roundedOrNil(day.WaterIn),
			LowF: roundedOrNil(day.LowF), HighF: roundedOrNil(day.HighF)}
		if day.DepthIn != nil && before.DepthIn != nil {
			out.NewSnowIn = rounded(math.Max(0, *day.DepthIn-*before.DepthIn))
		}
		h.Days = append(h.Days, out)
		found = found || day.DepthIn != nil || day.WaterIn != nil

		missing := map[HistoryField]bool{HistoryDepth: day.noDepth, HistoryNewSnow: day.noDepth || before.noDepth,
			HistoryLow: day.noTemps, HistoryHigh: day.noTemps}
		for _, f := range fields {
			switch {
			case !missing[f] || date > today:
				delete(gaps, f)
			case gaps[f] != nil:
				gaps[f].To = date
			default:
				gaps[f] = &HistoryGap{Field: f, From: date, To: date}
				runs = append(runs, gaps[f])
			}
		}
		before = day
	}
	for _, g := range runs {
		h.Unavailable = append(h.Unavailable, *g)
	}
	return h, found
}

func roundedOrNil(v *float64) *float64 {
	if v == nil {
		return nil
	}
	return rounded(*v)
}

// snotelDays reads a SNOTEL station's days in one request. A value that is not finite, a depth or water below 0
// and a temperature outside the plausible range are missing.
func (s *historyService) snotelDays(provider HistoryProvider, st Station, from, to string) (map[string]sourceDay, error) {
	if err := s.spendCall(); err != nil {
		return nil, err
	}
	data, err := provider.GetDailyData(st.Triplet, historyElements, from, to)
	if err != nil {
		return nil, err
	}
	out := map[string]sourceDay{}
	for _, sd := range data {
		if sd.StationTriplet != st.Triplet {
			continue
		}
		for _, el := range sd.Data {
			for _, v := range el.Values {
				if v.Value == nil || math.IsNaN(*v.Value) || math.IsInf(*v.Value, 0) {
					continue
				}
				value := *v.Value
				day := out[v.Date]
				switch code := el.StationElement.ElementCode; {
				case code == snotel.SnowDepthElement && value >= 0:
					day.DepthIn = &value
				case code == snotel.WaterEquivalentElement && value >= 0:
					day.WaterIn = &value
				case code == snotel.AirTempMaxElement && value >= historyMinTempF && value <= historyMaxTempF:
					day.HighF = &value
				case code == snotel.AirTempMinElement && value >= historyMinTempF && value <= historyMaxTempF:
					day.LowF = &value
				}
				out[v.Date] = day
			}
		}
	}
	return out, nil
}

// spendCall counts one SNOTEL call of the current UTC day, or returns ErrHistoryCallCap.
func (s *historyService) spendCall() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if day := s.now().UTC().Format(dateLayout); day != s.callDay {
		s.callDay, s.calls = day, 0
	}
	if s.calls >= HistoryDailyCallCap {
		return fmt.Errorf("%w (%d calls); no more until the next UTC day", ErrHistoryCallCap, HistoryDailyCallCap)
	}
	s.calls++
	return nil
}

// bcHistoryDays reads a British Columbia station's days: this season's from the season files, and earlier ones
// from the province's daily water record, which has no depth or temperature. The record is a large file, so it is
// read only for days from waterFrom on; an earlier day it would be needed for is marked waterUnread.
func bcHistoryDays(bc DailySeasonNetwork, st Station, from, to, waterFrom string) (map[string]sourceDay, error) {
	season, err := bc.DailySeason(st.ID)
	if err != nil {
		return nil, err
	}
	since := func(first, date string) bool { return first != "" && date >= first }
	record := map[string]float64{}
	readRecord := max(from, waterFrom) <= to && !since(season.WaterFrom, max(from, waterFrom))
	if readRecord {
		values, err := bc.WaterHistory(st.ID)
		if err != nil {
			return nil, err
		}
		for _, v := range values {
			record[v.Date] = v.WaterIn
		}
	}
	out := map[string]sourceDay{}
	eachDate(from, to, func(date string) {
		got := season.Days[date]
		day := sourceDay{noDepth: !since(season.DepthFrom, date), noTemps: !since(season.TempFrom, date)}
		if !day.noDepth {
			day.DepthIn = got.DepthIn
		}
		if !day.noTemps {
			day.LowF, day.HighF = got.LowF, got.HighF
		}
		if since(season.WaterFrom, date) {
			day.WaterIn = got.WaterIn
		} else if w, ok := record[date]; ok {
			day.WaterIn = &w
		} else {
			day.waterUnread = !readRecord
		}
		out[date] = day
	})
	return out, nil
}

// abHistoryDays reads an Alberta station's days: the province's published water, and the days Medi saved
// (MEDI-496) where it has none. Medi reads no depth or temperature from Alberta.
func abHistoryDays(ab WaterRecordNetwork, saved StationWaterStore, st Station, from, to string) (map[string]sourceDay, error) {
	water := map[string]float64{}
	if saved != nil {
		ctx, cancel := context.WithTimeout(context.Background(), savedReadTimeout)
		defer cancel()
		// One query holds at most a season, and a whole season comes with the day before it. So the first day is
		// a query of its own.
		first, err := time.Parse(dateLayout, from)
		if err != nil {
			return nil, fmt.Errorf("bad first day %q: %w", from, err)
		}
		second := first.AddDate(0, 0, 1).Format(dateLayout)
		for _, span := range [][2]string{{from, from}, {second, to}} {
			if span[0] > span[1] {
				continue
			}
			days, err := saved.Range(ctx, SavedNetworkAB, st.ID, span[0], span[1])
			if err != nil {
				return nil, fmt.Errorf("read the saved days: %w", err)
			}
			for _, d := range days {
				water[d.Date] = d.WaterMM / mmPerInch
			}
		}
	}
	values, err := ab.WaterHistory(st.ID)
	if err != nil {
		return nil, err
	}
	for _, v := range values {
		water[v.Date] = v.WaterIn
	}
	out := map[string]sourceDay{}
	eachDate(from, to, func(date string) {
		day := sourceDay{noDepth: true, noTemps: true}
		if w, ok := water[date]; ok {
			day.WaterIn = &w
		}
		out[date] = day
	})
	return out, nil
}
