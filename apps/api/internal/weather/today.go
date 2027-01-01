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
// snow and gust, the snow ranges for the next 24 hours, 3, 7 and 14 days, and three days of weather and wind
// (MEDI-640). ErrDailyLimit (errors.Is with openmeteo.ErrDailyLimit) means the glance's calls are used up and nothing recent is saved.
// Each of elevationsFeet gets its own values in Today.AtElevations (MEDI-350, MEDI-652), worked out from the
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

// The 14-day snow period (MEDI-766) ends with the saved forecast's 14th day. Few models reach that far, so it
// needs two of them: one alone is not a range.
const (
	longRangeDays      = 14
	longRangeMinModels = 2
)

// The rules for a likely range (MEDI-636, MEDI-640) and a snow period's split flag: starting values, easy to tune.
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
// (MEDI-334).
type SnowRange struct {
	// Low and High are the lowest and highest model.
	Low  float64
	High float64
	// Average is the mean of the models.
	Average float64
	// Median is the middle model, or the mean of the two middle ones. One high model alone doesn't move it far,
	// so the snow alert goes by it (MEDI-589).
	Median float64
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
	likely := newLikelyRange(totals)
	r := &SnowRange{
		Low: minFloat(totals), High: maxFloat(totals), Models: len(totals),
		Average: likely.Average, Median: median(totals), LikelyLow: likely.LikelyLow, LikelyHigh: likely.LikelyHigh,
	}
	r.Split = r.High >= r.Low*splitMinTimes && r.High-r.Low >= splitMinInches
	return r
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
	// Next14d is the snow from the current hour to the end of the forecast's 14th day, counting the day it
	// starts on, from the models with every hour of it; nil with fewer than longRangeMinModels.
	Next14d *SnowRange
	// AtElevations are the values at the other elevations GetToday was asked for, in the order asked, worked
	// out from the same forecast (ADR-0161). An elevation out of range is left out.
	AtElevations []ElevationToday
	// FreezingToday and FreezingTomorrow are each day's lowest and highest freezing level; nil when no
	// model has it for every hour of the day.
	FreezingToday    *FreezingRange
	FreezingTomorrow *FreezingRange
	// GoodSnow is what the good-snow rule reads about the next 3 days (GoodSnowReason); nil when any of it
	// can't be worked out.
	GoodSnow *GoodSnowInputs
	// Thaw is the first day in the next 3 the freezing level is above the point; nil when it never is.
	Thaw *ThawNote
	// Days are today, tomorrow and the day after (MEDI-640).
	Days []GlanceDay
}

// ElevationToday is the glance at another elevation of the same place. Snow, the good-snow numbers, the
// thaw note and the days' temperatures and sky are for Feet; wind, gusts and freezing levels are the place's,
// since the models can't tell heights apart.
type ElevationToday struct {
	Feet float64
	Today
}

// FreezingRange is one day's lowest and highest freezing level in feet above sea level: the middle of
// the models' lows and the middle of their highs.
type FreezingRange struct {
	LowFt  float64
	HighFt float64
	Models int
}

// AtElevation is the glance at one of the other elevations GetToday was asked for, or nil when it was not
// asked for or is out of range.
func (t *Today) AtElevation(feet float64) *Today {
	for i := range t.AtElevations {
		if t.AtElevations[i].Feet == feet {
			return &t.AtElevations[i].Today
		}
	}
	return nil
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

// snowFetcher makes the two calls snow is worked out from: the forecast and the upper air.
type snowFetcher interface {
	openmeteo.ForecastFetcher
	openmeteo.UpperAirFetcher
}

// withoutConditions hides the client's conditions call: the glance never needs the point's conditions, and
// they would be one more call. It keeps the upper air, so the glance's snow matches the forecast page's.
type withoutConditions struct{ snowFetcher }

// NewTodayService builds the service over the forecast cache the weather service uses, so a forecast
// already fetched for the page costs nothing here. When the page's cache has nothing fresh, the glance asks
// for the same full forecast and upper air through its own caching client: memory, then the answers saved in
// store (shared with the page and the digest, ADR-0115), then calls spent from GlanceCapShare of budget.
func NewTodayService(cfg *config.Config, logger *slog.Logger, budget *openmeteo.DailyBudget, forecasts *openmeteo.CachingClient, store openmeteo.Store) (TodayService, error) {
	site, _, err := NewTodayServicesWithShare(cfg, logger, budget, nil, forecasts, store)
	return site, err
}

// NewTodayServicesWithShare is NewTodayService, plus a second service over the same answers that spends its calls
// from share: the tools Claude calls (MCPShare, ADR-0365). Both give the same values, and a call one of them may
// not make never stops the other.
func NewTodayServicesWithShare(cfg *config.Config, logger *slog.Logger, budget, share *openmeteo.DailyBudget, forecasts *openmeteo.CachingClient, store openmeteo.Store) (site, shared TodayService, err error) {
	tzSvc, err := timezone.NewService()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create timezone service: %w", err)
	}
	fetcher := openmeteo.NewCachingClient(
		withoutConditions{openmeteo.NewClient(logger, cfg.App.UserAgent)},
		budget.Share(budget.Limit()*GlanceCapShare, "glance"),
		openmeteo.CacheOptions{TTL: cfg.OpenMeteo.CacheTTL, StaleTTL: cfg.OpenMeteo.StaleTTL, Store: store},
		logger,
	)
	over := func(fetcher ForecastProvider) TodayService {
		return NewTodayServiceWithProviders(forecasts, fetcher, tzSvc, cfg.App.ForecastDays, logger, time.Now)
	}
	return over(fetcher), over(fetcher.SpendingFrom(share)), nil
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
//
// A forecast in the page's memory without its upper air had that call fail. The page asks again when it is next
// opened, so the glance does too, through fetcher, or the two would show different snow (ADR-0278). It takes only
// the upper air from there; without it, the page's forecast is used as it is.
func (s *todayService) GetToday(point types.ForecastPoint, elevationsFeet ...float64) (*Today, error) {
	lat, lon, elev := point.Coordinates.Latitude, point.Coordinates.Longitude, point.Elevation.Meters
	tz, err := s.timezoneService.GetTimezone(lat, lon)
	if err != nil {
		return nil, fmt.Errorf("failed to determine timezone: %w", err)
	}
	from := func(resp *openmeteo.ForecastAPIResponse) (*Today, error) {
		return todayAt(resp, s.now(), point.Elevation.Feet, elevationsFeet)
	}
	page := s.forecasts.Cached(lat, lon, elev, s.forecastDays, tz)
	if page != nil && page.UpperAir != nil {
		return from(page)
	}
	full, err := s.fetcher.GetForecast(lat, lon, elev, s.forecastDays, tz)
	if page != nil {
		if err != nil {
			s.logger.Warn("no upper air for a glance; its snow ratios come from the surface temperature alone", "error", err)
			return from(page)
		}
		// A shallow copy: the page's answer is shared and never changed.
		out := *page
		out.UpperAir = full.UpperAir
		return from(&out)
	}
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

// TodayFromAnswer is the glance from a saved Open-Meteo answer the caller holds, at the answer's own
// elevation and at each of elevationsFeet. It makes no call.
func TodayFromAnswer(resp *openmeteo.ForecastAPIResponse, now time.Time, elevationsFeet ...float64) (*Today, error) {
	return todayAt(resp, now, types.NewElevationFromMeters(resp.Elevation).Feet, elevationsFeet)
}

// todayAt is the glance at ownFeet, the answer's own elevation, plus one at each of elevationsFeet, worked
// out from the same answer with the forecast route's derived columns (derivedSnowColumns). The answer is
// never changed.
func todayAt(resp *openmeteo.ForecastAPIResponse, now time.Time, ownFeet float64, elevationsFeet []float64) (*Today, error) {
	// Snow from water at the same hourly ratios as the forecast page (ADR-0109).
	columns, _, _ := snowColumns(resp)
	today, err := todayFrom(resp, columns, now, ownFeet)
	if err != nil {
		return nil, err
	}
	for _, feet := range elevationsFeet {
		if !ValidElevation(ownFeet, feet) {
			continue
		}
		columns, _, _ := derivedSnowColumns(resp, TemperatureShiftF(ownFeet, feet))
		at, err := todayFrom(resp, columns, now, feet)
		if err != nil {
			return nil, err
		}
		// Gusts don't vary by height. Which models have a whole day can, by their snow.
		at.GustMph = today.GustMph
		today.AtElevations = append(today.AtElevations, ElevationToday{Feet: feet, Today: *at})
	}
	return today, nil
}

// todayFrom adds up the answer's hours in its time zone with the code the forecast page uses
// (mapDailyForecast), so the glance and the page agree. columns are the answer's, at the elevation feet.
// Only models in consensus count (ADR-0123). A model whose day or window is partial is left out of it.
// Open-Meteo's own daily sums are never used: for some models they don't match the hours. The freezing
// level is held against feet.
func todayFrom(resp *openmeteo.ForecastAPIResponse, columns []modelColumns, now time.Time, feet float64) (*Today, error) {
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
	next3d := windowHours(starts, hourStart, Next3Days)
	today.Next24h = snowRange(consensus, windowHours(starts, hourStart, Next24Hours))
	today.Next3d = snowRange(consensus, next3d)
	today.Next7d = snowRange(consensus, windowHours(starts, hourStart, Next7Days))
	if r := snowRange(consensus, longRangeHours(starts, hourStart)); r != nil && r.Models >= longRangeMinModels {
		today.Next14d = r
	}
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, location)
	today.FreezingToday = freezingRange(consensus, resp.Hourly.Time, hours, midnight)
	today.FreezingTomorrow = freezingRange(consensus, resp.Hourly.Time, tomorrowHours, midnight.AddDate(0, 0, 1))
	today.GoodSnow = goodSnowInputs(consensus, starts, next3d, feet)
	today.Thaw = thawNote(consensus, starts, next3d, feet)
	today.Days = glanceDays(resp, consensus, local)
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

// longRangeHours returns the indexes of the hours from from to the end of the answer's 14th day, or nil when the
// answer stops before that. The saved forecast is 14 calendar days from midnight, so a full 14 times 24 hours
// from now is never in it, and asking for a 15th day would cost more Open-Meteo calls. The days are counted from
// the answer's first, not from today, so a forecast saved before midnight still counts after it.
func longRangeHours(starts map[int]time.Time, from time.Time) []int {
	first, ok := starts[0]
	if !ok {
		return nil
	}
	end := time.Date(first.Year(), first.Month(), first.Day()+longRangeDays, 0, 0, 0, 0, first.Location())
	idx := windowHours(starts, from, int(end.Sub(from)/time.Hour))
	if len(idx) == 0 || starts[idx[len(idx)-1]].Before(end.Add(-time.Hour)) {
		return nil
	}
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

// peakGust is the middle of the models' highest gusts over idx, in mph, for the good-snow rule; nil when no
// model has a gust for every hour.
func peakGust(columns []modelColumns, idx []int) *float64 {
	var peaks []float64
	for _, c := range columns {
		if values, ok := covered(c.hourly.windGusts, idx); ok {
			peaks = append(peaks, maxFloat(values))
		}
	}
	return medianOrNil(peaks)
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
