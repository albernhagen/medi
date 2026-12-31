package weather

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"medi/internal/config"
	"medi/internal/providers/openmeteo"
	"medi/internal/timezone"
	"medi/internal/types"
	"sort"
	"strings"
	"time"
)

// CachedForecastProvider reads the full forecast cache without calling Open-Meteo.
// *openmeteo.CachingClient implements it; the arguments are GetForecast's.
type CachedForecastProvider interface {
	// Cached returns the point's forecast when it is under the cache time old, else nil.
	Cached(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) *openmeteo.ForecastAPIResponse
	// CachedStale returns the point's forecast when it is under the cache's stale time old, else nil.
	CachedStale(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) *openmeteo.ForecastAPIResponse
}

// TodayService gives a saved area's weather for its glance on the Areas page (MEDI-135, MEDI-293): today's
// snow and gust, and the snow ranges for the next 24 hours, 3 days and 7 days. ErrDailyLimit
// (errors.Is with openmeteo.ErrDailyLimit) means the glance's calls are used up and nothing recent is saved.
// Each of elevationsFeet gets its own snow ranges in Today.AtElevations (MEDI-350), worked out from the
// same forecast at the point's own elevation, so they cost no Open-Meteo call.
type TodayService interface {
	GetToday(point types.ForecastPoint, elevationsFeet ...float64) (*Today, error)
}

// GlanceCapShare is the part of the daily Open-Meteo cap the glance may spend on forecasts that are not
// saved yet (ADR-0132). The forecast page keeps the rest; the ensemble has its own share.
const GlanceCapShare = 0.25

// Window lengths of the glance's snow ranges, in hours.
const (
	Next24Hours = 24
	Next3Days   = 3 * 24
	Next7Days   = 7 * 24
)

// The rules for a snow period's likely range and split flag (MEDI-636): starting values, easy to tune.
const (
	// likelyMinModels is the fewest models percentiles are taken from; with fewer, the likely range is the
	// lowest and highest model.
	likelyMinModels = 4
	likelyLowShare  = 0.25
	likelyHighShare = 0.75
	// The models are split when the highest is at least splitMinTimes the lowest and splitMinInches above it.
	splitMinTimes  = 2.0
	splitMinInches = 4.0
)

// SnowRange is the models' snow totals over a period, in inches. A model with any hour missing in the
// period is left out. The main number is the average, not the median, because snowfall is skewed
// (MEDI-334); temperature, wind and gusts keep the median.
type SnowRange struct {
	// Low and High are the lowest and highest model.
	Low  float64
	High float64
	// Average is the mean of the models.
	Average float64
	// LikelyLow and LikelyHigh are the 25th and 75th percentile of the models, or the lowest and highest
	// with fewer than 4 models.
	LikelyLow  float64
	LikelyHigh float64
	// Split is true when the highest model is at least twice the lowest and 4 inches or more above it.
	Split bool
	// Models is how many models cover the whole period.
	Models int
}

// newSnowRange is the range over the models' totals, or nil for none.
func newSnowRange(totals []float64) *SnowRange {
	if len(totals) == 0 {
		return nil
	}
	r := &SnowRange{Low: minFloat(totals), High: maxFloat(totals), Average: mean(totals), Models: len(totals)}
	r.LikelyLow, r.LikelyHigh = r.Low, r.High
	if len(totals) >= likelyMinModels {
		r.LikelyLow, r.LikelyHigh = percentile(totals, likelyLowShare), percentile(totals, likelyHighShare)
	}
	r.Split = r.High >= r.Low*splitMinTimes && r.High-r.Low >= splitMinInches
	return r
}

// PeakGust is the middle of the models' highest gusts over the next 24 hours, in mph.
type PeakGust struct {
	Mph float64
	// DirectionDeg is where the wind comes from at those peaks, the mean of the models' directions, in
	// whole degrees; nil when no model has a direction there.
	DirectionDeg *int
}

// Today is the point's weather for a glance, in its time zone, across the models in consensus.
type Today struct {
	// Date is today, YYYY-MM-DD in TimeZone.
	Date     string
	TimeZone string
	// FetchedAt is when the data came from Open-Meteo.
	FetchedAt time.Time
	// Snow is today's snowfall in inches across the models that have the whole day, nil when none has.
	Snow *SnowRange
	// GustMph is the middle of those models' strongest gusts today, nil when none has gusts.
	GustMph *float64
	// Next24h, Next3d and Next7d are the snow ranges from the current hour; nil when no model covers the
	// whole window.
	Next24h *SnowRange
	Next3d  *SnowRange
	Next7d  *SnowRange
	// PeakGust is over the next 24 hours; nil when no model has gusts for every hour of it.
	PeakGust *PeakGust
	// AtElevations are the snow ranges at the other elevations GetToday was asked for, in the order asked,
	// worked out from the same forecast (ADR-0161). An elevation out of range is left out.
	AtElevations []ElevationSnow
	// FreezingToday and FreezingTomorrow are each day's lowest and highest freezing level; nil when no
	// model has it for every hour of the day.
	FreezingToday    *FreezingRange
	FreezingTomorrow *FreezingRange
	// GoodSnow is what the good-snow rule reads about the next 3 days (GoodSnowReason); nil when any of it
	// can't be worked out.
	GoodSnow *GoodSnowInputs
	// Thaw is the first day in the next 3 the freezing level is above the point; nil when it never is.
	Thaw *ThawNote
}

// ElevationSnow is the glance's snow ranges at another elevation of the same place.
type ElevationSnow struct {
	Feet    float64
	Next24h *SnowRange
	Next3d  *SnowRange
	Next7d  *SnowRange
}

// FreezingRange is one day's lowest and highest freezing level in feet above sea level: the middle of
// the models' lows and the middle of their highs.
type FreezingRange struct {
	LowFt  float64
	HighFt float64
	Models int
}

// NoSnow is the forecast page's rule: the high rounds to 0.0 inches. False when no model has the day.
func (t Today) NoSnow() bool {
	return t.Snow != nil && math.Round(t.Snow.High*10) == 0
}

// ModelsDisagree is the forecast page's rule: the high is more than twice the low and over 1 inch above it.
func (t Today) ModelsDisagree() bool {
	return t.Snow != nil && t.Snow.High-t.Snow.Low > 1 && t.Snow.High > t.Snow.Low*2
}

type todayService struct {
	forecasts       CachedForecastProvider
	fetcher         ForecastProvider
	timezoneService timezone.Service
	forecastDays    int
	logger          *slog.Logger
	now             func() time.Time
}

// forecastOnly hides the client's conditions call, so a caching client over it asks only for the forecast:
// the glance never needs the point's conditions, and they would be a second call.
type forecastOnly struct{ next openmeteo.ForecastFetcher }

func (f forecastOnly) GetForecastRaw(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) ([]byte, error) {
	return f.next.GetForecastRaw(latitude, longitude, elevationMeters, forecastDays, timezone)
}

// NewTodayService builds the service over the forecast cache the weather service uses, so a forecast
// already fetched for the page costs nothing here. When the page's cache has nothing fresh, the glance asks
// for the same full forecast through its own caching client: memory, then the answers saved in store
// (shared with the page and the digest, ADR-0115), then one call spent from GlanceCapShare of budget.
func NewTodayService(cfg *config.Config, logger *slog.Logger, budget *openmeteo.DailyBudget, forecasts *openmeteo.CachingClient, store openmeteo.Store) (TodayService, error) {
	tzSvc, err := timezone.NewService()
	if err != nil {
		return nil, fmt.Errorf("failed to create timezone service: %w", err)
	}
	fetcher := openmeteo.NewCachingClient(
		forecastOnly{next: openmeteo.NewClient(logger, cfg.App.UserAgent)},
		budget.Share(budget.Limit()*GlanceCapShare, "glance"),
		openmeteo.CacheOptions{TTL: cfg.OpenMeteo.CacheTTL, StaleTTL: cfg.OpenMeteo.StaleTTL, Store: store},
		logger,
	)
	return NewTodayServiceWithProviders(forecasts, fetcher, tzSvc, cfg.App.ForecastDays, logger, time.Now), nil
}

// NewTodayServiceWithProviders is NewTodayService with every dependency given. forecastDays must be the
// weather service's, so the cache and the saved answers are read under the same key. A nil now is time.Now.
func NewTodayServiceWithProviders(forecasts CachedForecastProvider, fetcher ForecastProvider, tz timezone.Service, forecastDays int, logger *slog.Logger, now func() time.Time) TodayService {
	if now == nil {
		now = time.Now
	}
	return &todayService{
		forecasts:       forecasts,
		fetcher:         fetcher,
		timezoneService: tz,
		forecastDays:    forecastDays,
		logger:          logger.With("component", "today-service"),
		now:             now,
	}
}

// GetToday uses the page's full forecast when it is in memory and fresh. Otherwise it asks fetcher, which
// serves a saved forecast with no call. When fetcher fails, the page's forecast up to the stale time old
// is used.
func (s *todayService) GetToday(point types.ForecastPoint, elevationsFeet ...float64) (*Today, error) {
	lat, lon, elev := point.Coordinates.Latitude, point.Coordinates.Longitude, point.Elevation.Meters
	tz, err := s.timezoneService.GetTimezone(lat, lon)
	if err != nil {
		return nil, fmt.Errorf("failed to determine timezone: %w", err)
	}
	from := func(resp *openmeteo.ForecastAPIResponse) (*Today, error) {
		return todayAt(resp, s.now(), point.Elevation.Feet, elevationsFeet)
	}
	if full := s.forecasts.Cached(lat, lon, elev, s.forecastDays, tz); full != nil {
		return from(full)
	}
	full, err := s.fetcher.GetForecast(lat, lon, elev, s.forecastDays, tz)
	if err != nil {
		if stale := s.forecasts.CachedStale(lat, lon, elev, s.forecastDays, tz); stale != nil {
			return from(stale)
		}
		if errors.Is(err, openmeteo.ErrDailyLimit) {
			s.logger.Warn("open-meteo daily limit reached", "error", err)
		} else {
			s.logger.Error("failed to get the forecast for a glance", "error", err)
		}
		return nil, fmt.Errorf("failed to get the forecast: %w", err)
	}
	return from(full)
}

// todayAt is todayFrom plus the snow ranges at each of elevationsFeet, worked out from the same answer at
// ownFeet with the forecast route's derived columns (derivedSnowColumns). The answer is never changed.
func todayAt(resp *openmeteo.ForecastAPIResponse, now time.Time, ownFeet float64, elevationsFeet []float64) (*Today, error) {
	today, err := todayFrom(resp, now, ownFeet)
	if err != nil || len(elevationsFeet) == 0 {
		return today, err
	}
	starts, hourStart, err := hourStarts(resp, now)
	if err != nil {
		return nil, err
	}
	next24 := windowHours(starts, hourStart, Next24Hours)
	next3d := windowHours(starts, hourStart, Next3Days)
	next7d := windowHours(starts, hourStart, Next7Days)
	for _, feet := range elevationsFeet {
		if !ValidElevation(ownFeet, feet) {
			continue
		}
		columns, _, _ := derivedSnowColumns(resp, TemperatureShiftF(ownFeet, feet))
		consensus := consensusColumns(columns)
		today.AtElevations = append(today.AtElevations, ElevationSnow{
			Feet:    feet,
			Next24h: snowRange(consensus, next24),
			Next3d:  snowRange(consensus, next3d),
			Next7d:  snowRange(consensus, next7d),
		})
	}
	return today, nil
}

// hourStarts parses the answer's hours in its time zone, with the start of the current hour there.
func hourStarts(resp *openmeteo.ForecastAPIResponse, now time.Time) (map[int]time.Time, time.Time, error) {
	location, err := time.LoadLocation(resp.Timezone)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("failed to load timezone location %s: %w", resp.Timezone, err)
	}
	local := now.In(location)
	hourStart := time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), 0, 0, 0, location)
	starts := make(map[int]time.Time, len(resp.Hourly.Time))
	for i, t := range resp.Hourly.Time {
		if parsed, err := time.ParseInLocation("2006-01-02T15:04", t, location); err == nil {
			starts[i] = parsed
		}
	}
	return starts, hourStart, nil
}

// todayFrom adds up the answer's hours in its time zone with the code the forecast page uses
// (mapDailyForecast), so the glance and the page agree. Only models in consensus count (ADR-0123). A model
// whose day or window is partial is left out of it. Open-Meteo's own daily sums are never used: for some
// models they don't match the hours. ownFeet is the point's elevation, which the freezing level is held against.
func todayFrom(resp *openmeteo.ForecastAPIResponse, now time.Time, ownFeet float64) (*Today, error) {
	location, err := time.LoadLocation(resp.Timezone)
	if err != nil {
		return nil, fmt.Errorf("failed to load timezone location %s: %w", resp.Timezone, err)
	}
	local := now.In(location)
	date := local.Format(time.DateOnly)
	hourStart := time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), 0, 0, 0, location)
	tomorrow := local.AddDate(0, 0, 1).Format(time.DateOnly)
	starts := make(map[int]time.Time, len(resp.Hourly.Time))
	var hours, tomorrowHours []int
	for i, t := range resp.Hourly.Time {
		parsed, err := time.ParseInLocation("2006-01-02T15:04", t, location)
		if err != nil {
			continue
		}
		starts[i] = parsed
		switch parsed.Format(time.DateOnly) {
		case date:
			hours = append(hours, i)
		case tomorrow:
			tomorrowHours = append(tomorrowHours, i)
		}
	}
	if len(hours) == 0 {
		return nil, fmt.Errorf("the answer has no hours for %s", date)
	}

	// Snow from water at the same hourly ratios as the forecast page (ADR-0109).
	columns, _, _ := snowColumns(resp)
	day := mapDailyForecast(columns, hours)
	var snow, gusts []float64
	for _, m := range AllModels {
		if !m.InConsensus || day.PartialDay[m.ID] {
			continue
		}
		if p, ok := day.TotalSnowfall[m.ID]; ok {
			snow = append(snow, p.Inches)
		}
		if g, ok := day.MaxWindGusts[m.ID]; ok && g.Mph >= 0 {
			gusts = append(gusts, g.Mph)
		}
	}

	today := &Today{Date: date, TimeZone: resp.Timezone, FetchedAt: resp.FetchedAt}
	today.Snow = newSnowRange(snow)
	today.GustMph = medianOrNil(gusts)

	consensus := consensusColumns(columns)
	next24 := windowHours(starts, hourStart, Next24Hours)
	next3d := windowHours(starts, hourStart, Next3Days)
	today.Next24h = snowRange(consensus, next24)
	today.Next3d = snowRange(consensus, next3d)
	today.Next7d = snowRange(consensus, windowHours(starts, hourStart, Next7Days))
	today.PeakGust = peakGust(consensus, next24)
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, location)
	today.FreezingToday = freezingRange(consensus, resp.Hourly.Time, hours, midnight)
	today.FreezingTomorrow = freezingRange(consensus, resp.Hourly.Time, tomorrowHours, midnight.AddDate(0, 0, 1))
	today.GoodSnow = goodSnowInputs(consensus, starts, next3d, ownFeet)
	today.Thaw = thawNote(consensus, starts, next3d, ownFeet)
	return today, nil
}

// dayHours is how many hours the day starting at midnight has in its own time zone: 24, or 23 and 25 on
// the days the clocks change.
func dayHours(midnight time.Time) int {
	return int(midnight.AddDate(0, 0, 1).Sub(midnight).Round(time.Hour) / time.Hour)
}

// wholeDay reports whether idx, the rows of times on the day starting at midnight, is all of that day.
// Open-Meteo gives a whole answer one UTC offset, so it sends 24 rows for every day, also the 25-hour and
// 23-hour days when the clocks change. The 25 or 23 rows of a local clock count too.
func wholeDay(times []string, idx []int, midnight time.Time) bool {
	return len(idx) >= min(dayHours(midnight), 24) && strings.HasSuffix(times[idx[len(idx)-1]], "T23:00")
}

// freezingRange is the middle of the models' lowest and of their highest freezing level over idx, the rows
// of the day starting at midnight, among the models with a level for every one of them. nil unless idx is
// the whole day, so a day the forecast stops partway through never reads as whole.
func freezingRange(columns []modelColumns, times []string, idx []int, midnight time.Time) *FreezingRange {
	if !wholeDay(times, idx, midnight) {
		return nil
	}
	var lows, highs []float64
	for _, c := range columns {
		if values, ok := covered(c.hourly.freezingLevelHeight, idx); ok {
			lows = append(lows, minFloat(values))
			highs = append(highs, maxFloat(values))
		}
	}
	if len(lows) == 0 {
		return nil
	}
	return &FreezingRange{LowFt: median(lows), HighFt: median(highs), Models: len(lows)}
}

// consensusColumns keeps the columns of the models in consensus.
func consensusColumns(columns []modelColumns) []modelColumns {
	out := make([]modelColumns, 0, len(columns))
	for _, c := range columns {
		if modelInfo(c.model).InConsensus {
			out = append(out, c)
		}
	}
	return out
}

// windowHours returns the indexes of the hours that start in [from, from+n hours), or nil when the answer
// doesn't reach that far. One hour short is allowed, for the night the clocks go back or forward.
func windowHours(starts map[int]time.Time, from time.Time, n int) []int {
	end := from.Add(time.Duration(n) * time.Hour)
	var idx []int
	for i, t := range starts {
		if !t.Before(from) && t.Before(end) {
			idx = append(idx, i)
		}
	}
	if len(idx) < n-1 {
		return nil
	}
	sort.Ints(idx)
	return idx
}

// covered returns the column's values at every index, or false when any is missing.
func covered[T any](column []*T, idx []int) ([]T, bool) {
	values := presentAt(column, idx)
	return values, len(idx) > 0 && len(values) == len(idx)
}

// highestAt is the first index of idx with the column's highest value. The column must have every index
// (covered).
func highestAt(column []*float64, idx []int) int {
	at := idx[0]
	for _, i := range idx {
		if *column[i] > *column[at] {
			at = i
		}
	}
	return at
}

// snowRange is the range of the snow totals over idx among the models with every hour of it.
func snowRange(columns []modelColumns, idx []int) *SnowRange {
	var totals []float64
	for _, c := range columns {
		if values, ok := covered(c.hourly.snowfall, idx); ok {
			totals = append(totals, sum(values))
		}
	}
	return newSnowRange(totals)
}

// peakGust is the middle of the models' highest gusts over idx, with the mean of their directions at
// those hours. A model needs a gust for every hour.
func peakGust(columns []modelColumns, idx []int) *PeakGust {
	var peaks []float64
	var x, y float64
	directions := 0
	for _, c := range columns {
		if _, ok := covered(c.hourly.windGusts, idx); !ok {
			continue
		}
		peakAt := highestAt(c.hourly.windGusts, idx)
		peaks = append(peaks, *c.hourly.windGusts[peakAt])
		if d, ok := valueAt(c.hourly.windDirection, peakAt); ok {
			rad := float64(d) * math.Pi / 180
			x, y = x+math.Sin(rad), y+math.Cos(rad)
			directions++
		}
	}
	if len(peaks) == 0 {
		return nil
	}
	g := &PeakGust{Mph: median(peaks)}
	if directions > 0 && math.Hypot(x, y) >= 1e-6 {
		deg := math.Atan2(x, y) * 180 / math.Pi
		if deg < 0 {
			deg += 360
		}
		d := int(math.Round(deg)) % 360
		g.DirectionDeg = &d
	}
	return g
}

// medianOrNil is the median, or nil for no values.
func medianOrNil(values []float64) *float64 {
	if len(values) == 0 {
		return nil
	}
	m := median(values)
	return &m
}

// mean is the average. values must not be empty.
func mean(values []float64) float64 {
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}

// median is the middle value, or the mean of the two middle ones. values must not be empty.
func median(values []float64) float64 {
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	mid := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[mid]
	}
	return (sorted[mid-1] + sorted[mid]) / 2
}

// percentile is the value a share (0 to 1) of the way through the sorted values, by linear interpolation
// between the two closest. values must not be empty.
func percentile(values []float64, share float64) float64 {
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	at := share * float64(len(sorted)-1)
	below := int(at)
	if below+1 >= len(sorted) {
		return sorted[len(sorted)-1]
	}
	return sorted[below] + (at-float64(below))*(sorted[below+1]-sorted[below])
}
