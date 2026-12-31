package weather

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"medi/internal/config"
	"medi/internal/providers/openmeteo"
	"medi/internal/types"
	"sort"
	"sync"
	"time"
)

// Ensemble model IDs. EnsembleAll is every model's members together, each model weighted equally.
const (
	EnsembleGFS     = "GfsEnsemble"
	EnsembleECMWF   = "EcmwfEnsemble"
	EnsembleGEM     = "GemEnsemble"
	EnsembleECMWFAI = "EcmwfAiEnsemble"
	EnsembleGFSAI   = "GfsAiEnsemble"
	EnsembleAll     = "All"
)

// EnsembleModels lists the ensembles Medi asks Open-Meteo for, in the order they are returned:
// conventional first, then AI (ADR-0130).
var EnsembleModels = []ModelInfo{
	{ID: EnsembleGFS, Name: "GFS ensemble", Kind: ModelKindConventional},
	{ID: EnsembleECMWF, Name: "ECMWF ensemble", Kind: ModelKindConventional},
	{ID: EnsembleGEM, Name: "GEM ensemble", Kind: ModelKindConventional},
	{ID: EnsembleECMWFAI, Name: "ECMWF AI ensemble", Kind: ModelKindAI},
	{ID: EnsembleGFSAI, Name: "GFS AI ensemble", Kind: ModelKindAI},
}

// ensembleKeys maps each model ID to its key in Open-Meteo's response.
var ensembleKeys = map[string]string{
	EnsembleGFS:     openmeteo.EnsembleKeyGFS,
	EnsembleECMWF:   openmeteo.EnsembleKeyECMWF,
	EnsembleGEM:     openmeteo.EnsembleKeyGEM,
	EnsembleECMWFAI: openmeteo.EnsembleKeyECMWFAI,
	EnsembleGFSAI:   openmeteo.EnsembleKeyGFSAI,
}

// ensembleParents maps each ensemble to the forecast model it is a run of many times over: the model whose
// station fit factor its members' water is multiplied by (MEDI-339).
var ensembleParents = map[string]string{
	EnsembleGFS:     ModelGfsSeamless,
	EnsembleECMWF:   ModelEcmwIfs,
	EnsembleGEM:     ModelGemSeamless,
	EnsembleECMWFAI: ModelEcmwfAifs025Single,
	EnsembleGFSAI:   ModelNcepAigfs025,
}

// Reasons the adjusted chances give with each status but a full AdjustmentApplied (MEDI-339).
const (
	ReasonChancesNoFit         = "No station fit is stored for this point yet, so the adjusted chances are the raw ones."
	ReasonChancesNoFactor      = "The station fit for this point has no factor for any of these ensembles, so the adjusted chances are the raw ones."
	ReasonChancesUnavailable   = "The station fit for this point could not be read, so the adjusted chances are the raw ones."
	ReasonEnsembleWithNoFactor = "The station fit has no factor for the ensembles listed, so their members count as they are."
)

// Percentiles are the percentiles returned for each hour, in order (ADR-0052).
var Percentiles = []float64{10, 25, 50, 75, 90}

// SnowThresholdsInches and GustThresholdsMph are the day totals and day maximum gusts each day gives a
// chance for (ADR-0052).
var (
	SnowThresholdsInches = []float64{1, 6, 12}
	GustThresholdsMph    = []float64{30, 50}
)

// ErrNoEnsembleData means Open-Meteo answered but no ensemble model had a value.
var ErrNoEnsembleData = errors.New("no ensemble model has data for this point")

// EnsembleProvider fetches one ensemble request for a point.
type EnsembleProvider interface {
	GetEnsemble(request openmeteo.EnsembleRequest, latitude, longitude, elevationMeters float64, forecastDays int, timezone string) (*openmeteo.EnsembleAPIResponse, error)
}

// ProbabilityService turns ensemble members into percentiles and chances.
type ProbabilityService interface {
	GetProbabilities(point types.ForecastPoint) (*Probabilities, error)
	// GetProbabilitiesAtElevation is GetProbabilities at another elevation of the point, worked out from
	// the stored ensembles at the point's own elevation with no new call (MEDI-348).
	// ErrElevationOutOfRange means the elevation is outside the allowed range.
	GetProbabilitiesAtElevation(point types.ForecastPoint, elevationFeet float64) (*Probabilities, error)
}

// Probabilities is the ensemble outlook for a point: per model and for all models together.
type Probabilities struct {
	ForecastPoint types.ForecastPoint
	Timezone      string
	// FetchedAt is when the oldest answer behind these numbers came from Open-Meteo.
	FetchedAt time.Time
	// Hours are the start of each hour, local to the point. Every Spread slice has one entry per hour.
	Hours []time.Time
	// Days are local midnights. Every DayChances slice has one entry per day.
	Days []time.Time
	// Models has each model with any value, in EnsembleModels order. A model whose request failed is left
	// out; the others stay.
	Models []ModelProbabilities
	// Combined is every model's members together, each model weighted equally.
	Combined ModelProbabilities
	// Derived is set when the chances were worked out at another elevation (MEDI-348); ForecastPoint then
	// carries that elevation.
	Derived *DerivedElevation
	// Adjustment is the station fit behind every day's adjusted snowfall and chances.
	Adjustment ChanceAdjustment
}

// ChanceAdjustment says whether the adjusted chances differ from the raw ones, and with which station fit
// (MEDI-339).
type ChanceAdjustment struct {
	Status AdjustmentStatus
	// Reason says, in a sentence, why some or all ensembles are not adjusted; empty when every one is.
	Reason string
	// StationName, From and To describe the fit used; empty unless Status is AdjustmentApplied or
	// AdjustmentNoFactor.
	StationName string
	From        string
	To          string
	// ModelsWithoutFactor are the ensembles with data but no usable factor, sorted.
	ModelsWithoutFactor []string
}

// ModelProbabilities is one model's percentiles and chances, or all models' for EnsembleAll.
type ModelProbabilities struct {
	Model string
	// Kind is the model's kind; empty for EnsembleAll, which mixes them.
	Kind ModelKind
	// Members is how many members (control run included) had any value.
	Members int
	// Factor is what each member's water was multiplied by for the adjusted numbers: the parent model's
	// station fit factor. 0 when the ensemble has none, and for EnsembleAll, which mixes them.
	Factor float64
	// SnowTotal and PrecipitationTotal are running totals from the first hour, in inches, worked out inside
	// each member before percentiles are taken.
	SnowTotal          []Spread
	PrecipitationTotal []Spread
	// AdjustedSnowTotal and AdjustedPrecipitationTotal are the same running totals with each member's water
	// multiplied by its parent model's factor first, from the members behind the days' adjusted chances
	// (MEDI-633). Nil when no ensemble behind them has a factor.
	AdjustedSnowTotal          []Spread
	AdjustedPrecipitationTotal []Spread
	// Gust is the hour's highest gust in mph, from the models that send gusts only.
	Gust []Spread
	Days []DayChances
}

// Spread is the percentiles across members for one hour. Members is how many members had a value; when it
// is 0 there is no value and Values is nil.
type Spread struct {
	Values  []float64 // one per Percentiles entry
	Members int
}

// DayChances gives the chance of each threshold on one local day, and the range of the day's snowfall.
type DayChances struct {
	// Water is the Percentiles of the members' day water totals, in inches, with no station fit applied. The
	// forecast records keep it (MEDI-367); no page shows it. Members is 0 when no member fully covers the day.
	Water Spread
	// Snowfall is the Percentiles of the members' day snow totals, in inches. Members is 0, and Values nil,
	// when no member fully covers the day.
	Snowfall    Spread
	SnowAtLeast []Chance // one per SnowThresholdsInches entry, from each member's day total
	GustAtLeast []Chance // one per GustThresholdsMph entry, from each member's highest gust; models without gusts are left out
	// AdjustedSnowfall and AdjustedSnowAtLeast are Snowfall and SnowAtLeast with each member's water
	// multiplied by its parent model's factor first (MEDI-339). A member with no factor counts as it is.
	AdjustedSnowfall    Spread
	AdjustedSnowAtLeast []Chance
}

// Chance is the share of members, 0 to 1, that reach a threshold. Members is how many members fully cover
// the day; when it is 0 there is no chance.
type Chance struct {
	Probability float64
	Members     int
}

// ForecastSource gives the point's full forecast, whose hours carry the snow ratios the ensembles use
// (ADR-0109). The weather Service implements it, over the shared forecast cache.
type ForecastSource interface {
	GetForecast(point types.ForecastPoint) (*Forecast, error)
	GetForecastAtElevation(point types.ForecastPoint, elevationFeet float64) (*Forecast, error)
}

type probabilityService struct {
	provider  EnsembleProvider
	forecasts ForecastSource
	fits      StationFits
	logger    *slog.Logger
}

// EnsembleCapShare is the part of the daily cap ensemble calls may use. The forecast always keeps the rest.
const EnsembleCapShare = 0.5

// NewProbabilityService builds the service on the ensemble caching client. budget must be the one the
// forecast spends from: ensemble calls count toward the same daily cap, and may use at most
// EnsembleCapShare of it (ADR-0048, ADR-0052). forecasts gives the hourly snow ratios; pass the weather
// service built on the shared forecast cache, so the page's own forecast is normally reused. store saves
// ensemble answers for later API instances (nil keeps them in memory only). fits gives the stored station
// fit behind the adjusted chances; nil means no fit anywhere.
func NewProbabilityService(cfg *config.Config, logger *slog.Logger, budget *openmeteo.DailyBudget, forecasts ForecastSource, store openmeteo.Store, fits StationFits) ProbabilityService {
	provider := openmeteo.NewEnsembleCachingClient(
		openmeteo.NewClient(logger, cfg.App.UserAgent),
		budget.Share(budget.Limit()*EnsembleCapShare, "ensemble"),
		openmeteo.CacheOptions{TTL: cfg.OpenMeteo.EnsembleCacheTTL, StaleTTL: cfg.OpenMeteo.StaleTTL, Store: store},
		logger,
	)
	return NewProbabilityServiceWithProvider(provider, forecasts, fits, logger)
}

// NewProbabilityServiceWithProvider builds the service on any EnsembleProvider, ForecastSource and
// StationFits; a nil StationFits means no fit anywhere.
func NewProbabilityServiceWithProvider(provider EnsembleProvider, forecasts ForecastSource, fits StationFits, logger *slog.Logger) ProbabilityService {
	return &probabilityService{provider: provider, forecasts: forecasts, fits: fits, logger: logger.With("component", "probability-service")}
}

// GetProbabilities makes both ensemble requests at once (ADR-0130). When one fails or is refused, it
// answers with the other's models. It fails only when both do, with the daily limit only when both were
// refused.
func (s *probabilityService) GetProbabilities(point types.ForecastPoint) (*Probabilities, error) {
	merged, err := s.ensembles(point)
	if err != nil {
		return nil, err
	}
	fit, readFailed := s.stationFit(point)
	p, err := computeProbabilities(point, merged, s.snowRatios(point), fit)
	if err != nil {
		return nil, err
	}
	if readFailed {
		p.Adjustment = unavailableChances()
	}
	return p, nil
}

// stationFit reads the point's stored station fit: nil when none is stored, and readFailed when it could not
// be read or is not valid, which is logged and never fails the chances. It reads storage only, so it costs
// no Open-Meteo call.
func (s *probabilityService) stationFit(point types.ForecastPoint) (fit *StationFit, readFailed bool) {
	if s.fits == nil {
		return nil, false
	}
	c := point.Coordinates
	stored, found, err := s.fits.StationFit(c.Latitude, c.Longitude)
	if err == nil && found {
		err = checkFit(stored)
	}
	if err != nil {
		s.logger.Warn("station fit not used for adjusted chances",
			"latitude", c.Latitude, "longitude", c.Longitude, "error", err)
		return nil, true
	}
	if !found {
		return nil, false
	}
	return &stored, false
}

func unavailableChances() ChanceAdjustment {
	return ChanceAdjustment{Status: AdjustmentUnavailable, Reason: ReasonChancesUnavailable}
}

// GetProbabilitiesAtElevation reads the same ensembles as GetProbabilities, at the point's own elevation,
// and the forecast worked out at elevationFeet. Ensemble members send no temperature, so each hour's
// snow share moves with that forecast's median temperature (movedSnowShare) and its snow ratio is that
// forecast's. Without that forecast the chances can't be moved, so the call fails.
func (s *probabilityService) GetProbabilitiesAtElevation(point types.ForecastPoint, elevationFeet float64) (*Probabilities, error) {
	own := point.Elevation.Feet
	if !ValidElevation(own, elevationFeet) {
		return nil, ErrElevationOutOfRange
	}
	if elevationFeet == own {
		return s.GetProbabilities(point)
	}
	merged, err := s.ensembles(point)
	if err != nil {
		return nil, err
	}
	forecast, err := s.forecasts.GetForecastAtElevation(point, elevationFeet)
	if err != nil {
		return nil, fmt.Errorf("failed to get the forecast at the other elevation: %w", err)
	}
	split := &derivedSplit{shift: TemperatureShiftF(own, elevationFeet), temperatures: medianTemperatures(forecast)}
	derivedPoint := point
	derivedPoint.Elevation = types.NewElevationFromFeet(elevationFeet)
	fit, readFailed := s.stationFit(point)
	p, err := computeProbabilitiesWith(derivedPoint, merged, forecastSnowRatios(forecast), split, fit)
	if err != nil {
		return nil, err
	}
	if readFailed {
		p.Adjustment = unavailableChances()
	}
	p.Derived = newDerivedElevation(own, elevationFeet, false)
	p.Derived.Notes = append(p.Derived.Notes, "Ensemble members send no temperature, so each hour's rain or snow split moves with the models' median temperature at this elevation.")
	return p, nil
}

// derivedSplit moves each member's rain or snow split to another elevation: shift is the temperature
// change in °F, and temperatures the models' median temperature there, keyed by the hour's start in Unix
// seconds.
type derivedSplit struct {
	shift        float64
	temperatures map[int64]float64
}

// medianTemperatures is the median temperature of the forecast's models in consensus for each hour, keyed
// by the hour's start in Unix seconds. An hour with no temperature is left out.
func medianTemperatures(f *Forecast) map[int64]float64 {
	out := map[int64]float64{}
	for _, day := range f.DailyForecasts {
		for _, h := range day.HourlyForecasts {
			var values []float64
			for model, t := range h.Temperature {
				if modelInfo(model).InConsensus {
					values = append(values, t.Fahrenheit)
				}
			}
			if len(values) > 0 {
				out[h.Start.Unix()] = median(values)
			}
		}
	}
	return out
}

// ensembles makes both ensemble requests at once and merges the answers.
func (s *probabilityService) ensembles(point types.ForecastPoint) (*openmeteo.EnsembleAPIResponse, error) {
	requests := openmeteo.EnsembleRequests
	answers := make([]*openmeteo.EnsembleAPIResponse, len(requests))
	errs := make([]error, len(requests))
	var wg sync.WaitGroup
	for i, request := range requests {
		wg.Add(1)
		go func() {
			defer wg.Done()
			answers[i], errs[i] = s.provider.GetEnsemble(
				request,
				point.Coordinates.Latitude,
				point.Coordinates.Longitude,
				point.Elevation.Meters,
				openmeteo.EnsembleForecastDays,
				point.TimeZone,
			)
		}()
	}
	wg.Wait()

	var got []*openmeteo.EnsembleAPIResponse
	var limited, failed error
	for i, err := range errs {
		switch {
		case errors.Is(err, openmeteo.ErrDailyLimit):
			s.logger.Warn("open-meteo daily limit reached", "request", requests[i].Name, "error", err)
			limited = err
		case err != nil:
			s.logger.Error("failed to get ensemble from provider", "request", requests[i].Name, "error", err)
			failed = err
		case answers[i] != nil:
			got = append(got, answers[i])
		}
	}
	if len(got) == 0 {
		if failed != nil {
			// The daily limit is named only when every request was refused, so this is not a 503.
			return nil, fmt.Errorf("failed to get ensemble: %w", failed)
		}
		if limited != nil {
			return nil, fmt.Errorf("failed to get ensemble: %w", limited)
		}
		return nil, ErrNoEnsembleData
	}
	return mergeEnsembles(got), nil
}

// mergeEnsembles puts the answers' columns on one hourly time list. That is the list of the answer that
// starts latest, so running totals start at an hour every answer has (an older answer, served stale, may
// start a day earlier); of answers that start together, the longest, so a model that runs further keeps its
// hours. Another answer's columns are lined up by time; an hour it lacks is no value. The cached answers are
// never changed. FetchedAt is the oldest answer's.
func mergeEnsembles(answers []*openmeteo.EnsembleAPIResponse) *openmeteo.EnsembleAPIResponse {
	first := func(a *openmeteo.EnsembleAPIResponse) string {
		if len(a.Hourly.Time) == 0 {
			return ""
		}
		return a.Hourly.Time[0]
	}
	base := answers[0]
	for _, a := range answers[1:] {
		// Times are local "2006-01-02T15:04" in the one time zone both requests ask for, so they sort as text.
		later := first(a) > first(base)
		if later || (first(a) == first(base) && len(a.Hourly.Time) > len(base.Hourly.Time)) {
			base = a
		}
	}
	if len(answers) == 1 {
		return base
	}
	merged := *base
	merged.Hourly = openmeteo.EnsembleHourly{Time: base.Hourly.Time, Columns: map[string][]*float64{}}
	index := make(map[string]int, len(base.Hourly.Time))
	for i, t := range base.Hourly.Time {
		index[t] = i
	}
	for _, a := range answers {
		if !a.FetchedAt.IsZero() && (merged.FetchedAt.IsZero() || a.FetchedAt.Before(merged.FetchedAt)) {
			merged.FetchedAt = a.FetchedAt
		}
		same := sameTimes(a.Hourly.Time, base.Hourly.Time)
		for key, column := range a.Hourly.Columns {
			if same {
				merged.Hourly.Columns[key] = column
				continue
			}
			lined := make([]*float64, len(base.Hourly.Time))
			for i, t := range a.Hourly.Time {
				if j, ok := index[t]; ok && i < len(column) {
					lined[j] = column[i]
				}
			}
			merged.Hourly.Columns[key] = lined
		}
	}
	return &merged
}

func sameTimes(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// snowRatios returns the full forecast's snow ratio for each hour, keyed by the hour's start in Unix
// seconds. When the forecast fails it logs a warning and returns nil: the chances still answer, with
// DefaultSnowRatio for every hour.
func (s *probabilityService) snowRatios(point types.ForecastPoint) map[int64]float64 {
	forecast, err := s.forecasts.GetForecast(point)
	if err != nil {
		s.logger.Warn("no forecast for snow ratios; using the default ratio", "ratio", DefaultSnowRatio, "error", err)
		return nil
	}
	return forecastSnowRatios(forecast)
}

// forecastSnowRatios is the forecast's snow ratio for each hour, keyed by the hour's start in Unix seconds.
func forecastSnowRatios(forecast *Forecast) map[int64]float64 {
	ratios := map[int64]float64{}
	for _, day := range forecast.DailyForecasts {
		for _, h := range day.HourlyForecasts {
			ratios[h.Start.Unix()] = h.SnowRatio
		}
	}
	return ratios
}

// DailyEnsembles works out every ensemble's daily percentiles and chances from answers the caller already
// has, with no provider call and no station fit. Snow uses the forecast answer's hourly snow ratios, as the
// forecast page's chances do (ADR-0109).
func DailyEnsembles(ensemble *openmeteo.EnsembleAPIResponse, forecast *openmeteo.ForecastAPIResponse) (*Probabilities, error) {
	zone, err := time.LoadLocation(forecast.Timezone)
	if err != nil {
		return nil, fmt.Errorf("failed to load timezone location %s: %w", forecast.Timezone, err)
	}
	_, hourly, _ := snowColumns(forecast)
	ratios := make(map[int64]float64, len(hourly))
	for i, t := range forecast.Hourly.Time {
		if hour, err := time.ParseInLocation("2006-01-02T15:04", t, zone); err == nil {
			ratios[hour.Unix()] = hourly[i]
		}
	}
	return computeProbabilities(types.ForecastPoint{}, ensemble, ratios, nil)
}

// memberSeries is one member's values worked out before any percentile is taken. A nil element is no value.
type memberSeries struct {
	snowTotal, precipTotal, gust []*float64
	dayPrecip, daySnow, dayGust  []*float64
}

// computeProbabilities works out each member's running totals, day totals and day highest gusts, then
// takes percentiles and chances across members. Percentiles of hourly values are never added up.
// snowRatios maps an hour's start in Unix seconds to its snow ratio; an hour it lacks uses DefaultSnowRatio.
// Each member's Open-Meteo 7:1 snowfall is turned into snow at those ratios first (ADR-0109).
// When fit is set, each day's adjusted snowfall and chances, and the adjusted running totals, are worked out
// from members whose water was first multiplied by their parent model's factor (MEDI-339, MEDI-633). Without
// one the days' equal the raw ones and there are no adjusted totals.
func computeProbabilities(point types.ForecastPoint, resp *openmeteo.EnsembleAPIResponse, snowRatios map[int64]float64, fit *StationFit) (*Probabilities, error) {
	return computeProbabilitiesWith(point, resp, snowRatios, nil, fit)
}

// computeProbabilitiesWith is computeProbabilities with each member's rain or snow split moved by split,
// when it is set, before the snow is worked out.
func computeProbabilitiesWith(point types.ForecastPoint, resp *openmeteo.EnsembleAPIResponse, snowRatios map[int64]float64, split *derivedSplit, fit *StationFit) (*Probabilities, error) {
	location, err := time.LoadLocation(resp.Timezone)
	if err != nil {
		return nil, fmt.Errorf("failed to load timezone location %s: %w", resp.Timezone, err)
	}

	n := len(resp.Hourly.Time)
	hours := make([]time.Time, n)
	var days []time.Time
	var dayHours [][]int
	for i, t := range resp.Hourly.Time {
		parsed, err := time.ParseInLocation("2006-01-02T15:04", t, location)
		if err != nil {
			return nil, fmt.Errorf("failed to parse ensemble time %q: %w", t, err)
		}
		hours[i] = parsed
		midnight := time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, location)
		if len(days) == 0 || !days[len(days)-1].Equal(midnight) {
			days = append(days, midnight)
			dayHours = append(dayHours, nil)
		}
		dayHours[len(dayHours)-1] = append(dayHours[len(dayHours)-1], i)
	}
	hourRatios := make([]float64, n)
	for i, h := range hours {
		hourRatios[i] = DefaultSnowRatio
		if r, ok := snowRatios[h.Unix()]; ok {
			hourRatios[i] = r
		}
	}
	// hourTemps is the median temperature at the other elevation for each hour; NaN where it is unknown.
	var hourTemps []float64
	if split != nil {
		hourTemps = make([]float64, n)
		for i, h := range hours {
			hourTemps[i] = math.NaN()
			if t, ok := split.temperatures[h.Unix()]; ok {
				hourTemps[i] = t
			}
		}
	}
	// A day is covered only when the time list has all of it.
	covered := make([]bool, len(days))
	for d, midnight := range days {
		covered[d] = wholeDay(resp.Hourly.Time, dayHours[d], midnight)
	}

	result := &Probabilities{
		ForecastPoint: point,
		Timezone:      resp.Timezone,
		FetchedAt:     resp.FetchedAt,
		Hours:         hours,
		Days:          days,
	}

	result.Adjustment = ChanceAdjustment{Status: AdjustmentNoFit, Reason: ReasonChancesNoFit}
	var perModel, adjustedPerModel [][]memberSeries
	adjusted := 0
	for _, m := range EnsembleModels {
		build := func(factor float64) []memberSeries {
			return modelMembers(resp, ensembleKeys[m.ID], n, dayHours, covered, hourRatios, split, hourTemps, factor)
		}
		members := build(1)
		if len(members) == 0 {
			continue // a model with no values is left out, never counted as 0
		}
		adjustedMembers, factor := members, 0.0
		var adjustedGroups [][]memberSeries // nil without a factor
		if fit != nil {
			if f, ok := fit.Factors[ensembleParents[m.ID]]; ok && usableFactor(f) {
				adjustedMembers, factor = build(f), f
				adjustedGroups = [][]memberSeries{adjustedMembers}
				adjusted++
			} else {
				result.Adjustment.ModelsWithoutFactor = append(result.Adjustment.ModelsWithoutFactor, m.ID)
			}
		}
		perModel = append(perModel, members)
		adjustedPerModel = append(adjustedPerModel, adjustedMembers)
		mp := summarize(m.ID, [][]memberSeries{members}, adjustedGroups, n, len(days))
		mp.Kind = m.Kind
		mp.Factor = factor
		result.Models = append(result.Models, mp)
	}
	if len(perModel) == 0 {
		return nil, ErrNoEnsembleData
	}
	if adjusted == 0 {
		adjustedPerModel = nil
	}
	result.Combined = summarize(EnsembleAll, perModel, adjustedPerModel, n, len(days))
	if fit != nil {
		a := &result.Adjustment
		a.StationName, a.From, a.To = fit.StationName, fit.From, fit.To
		sort.Strings(a.ModelsWithoutFactor)
		switch {
		case adjusted == 0:
			a.Status, a.Reason = AdjustmentNoFactor, ReasonChancesNoFactor
		case len(a.ModelsWithoutFactor) > 0:
			a.Status, a.Reason = AdjustmentApplied, ReasonEnsembleWithNoFactor
		default:
			a.Status, a.Reason = AdjustmentApplied, ""
		}
	}
	return result, nil
}

// modelMembers builds the series of each member of one model that has any value. Snowfall below 0 counts as
// 0 and is turned into snow at hourRatios in new columns; the cached answer is never changed. factor
// multiplies each member's water, and so its snowfall, before the snow is worked out; gusts stay as they are.
func modelMembers(resp *openmeteo.EnsembleAPIResponse, key string, n int, dayHours [][]int, covered []bool, hourRatios []float64, split *derivedSplit, hourTemps []float64, factor float64) []memberSeries {
	precip := resp.Members(openmeteo.EnsemblePrecipitation, key)
	for k, column := range precip {
		precip[k] = scaled(column, factor)
	}
	snow := map[int][]*float64{}
	for k, column := range resp.Members(openmeteo.EnsembleSnowfall, key) {
		column = scaled(notBelowZero(column), factor)
		if split != nil {
			column = movedMemberSnowfall(column, precip[k], split.shift, hourTemps)
		}
		snow[k] = convertSnowfall(column, hourRatios)
	}
	gust := resp.Members(openmeteo.EnsembleWindGusts, key)
	numbers := map[int]bool{}
	for _, columns := range []map[int][]*float64{snow, precip, gust} {
		for k := range columns {
			numbers[k] = true
		}
	}
	ordered := make([]int, 0, len(numbers))
	for k := range numbers {
		ordered = append(ordered, k)
	}
	sort.Ints(ordered)

	var members []memberSeries
	for _, k := range ordered {
		s := memberSeries{
			snowTotal:   runningTotal(snow[k], n),
			precipTotal: runningTotal(precip[k], n),
			gust:        padded(gust[k], n),
		}
		if !anyValue(s.snowTotal) && !anyValue(s.precipTotal) && !anyValue(s.gust) {
			continue
		}
		precipHourly := padded(precip[k], n)
		snowHourly := padded(snow[k], n)
		s.dayPrecip = make([]*float64, len(dayHours))
		s.daySnow = make([]*float64, len(dayHours))
		s.dayGust = make([]*float64, len(dayHours))
		for d, idx := range dayHours {
			if !covered[d] {
				continue
			}
			add := func(a, b float64) float64 { return a + b }
			s.dayPrecip[d] = aggregateDay(precipHourly, idx, add)
			s.daySnow[d] = aggregateDay(snowHourly, idx, add)
			s.dayGust[d] = aggregateDay(s.gust, idx, math.Max)
		}
		members = append(members, s)
	}
	return members
}

// scaled is column times factor in a new slice, or column itself when factor is 1. nil stays nil.
func scaled(column []*float64, factor float64) []*float64 {
	if factor == 1 {
		return column
	}
	out := make([]*float64, len(column))
	for i, v := range column {
		if v != nil {
			x := *v * factor
			out[i] = &x
		}
	}
	return out
}

// movedMemberSnowfall is one member's Open-Meteo 7:1 snowfall with each hour's snow share moved by shift
// °F, in a new slice, so convertSnowfall can turn it into snow as before. The share at the member's own
// elevation is its snow water (snowfall over 7) over its water; the temperature there is the hour's
// median at the other elevation less shift. An hour with no water or no temperature keeps its snowfall.
func movedMemberSnowfall(snowfall, water []*float64, shift float64, hourTemps []float64) []*float64 {
	out := make([]*float64, len(snowfall))
	for i, v := range snowfall {
		if v == nil {
			continue
		}
		moved := *v
		w, ok := valueAt(water, i)
		if ok && w > 0 && i < len(hourTemps) && !math.IsNaN(hourTemps[i]) {
			share := min(1, *v/OpenMeteoSnowRatio/w)
			to := hourTemps[i]
			moved = movedSnowShare(share, to-shift, to) * w * OpenMeteoSnowRatio
		}
		out[i] = &moved
	}
	return out
}

// summarize takes percentiles and chances across groups of members. Each group is one model; every group
// gets the same total weight, so a model with more members does not count for more. adjusted holds the same
// members with their water adjusted, for the adjusted running totals, day snowfall and chances. It is nil when
// no factor changes any of them: the day's adjusted numbers are then the raw ones, and there are no adjusted
// totals.
func summarize(model string, groups, adjusted [][]memberSeries, n, days int) ModelProbabilities {
	mp := ModelProbabilities{
		Model:              model,
		SnowTotal:          make([]Spread, n),
		PrecipitationTotal: make([]Spread, n),
		Gust:               make([]Spread, n),
		Days:               make([]DayChances, days),
	}
	for _, g := range groups {
		mp.Members += len(g)
	}
	pickFrom := func(groups [][]memberSeries, i int, get func(memberSeries) []*float64) [][]float64 {
		out := make([][]float64, 0, len(groups))
		for _, g := range groups {
			var values []float64
			for _, m := range g {
				if v := get(m)[i]; v != nil {
					values = append(values, *v)
				}
			}
			out = append(out, values)
		}
		return out
	}
	snowTotal := func(m memberSeries) []*float64 { return m.snowTotal }
	precipTotal := func(m memberSeries) []*float64 { return m.precipTotal }
	if adjusted == nil {
		adjusted = groups
	} else {
		mp.AdjustedSnowTotal = make([]Spread, n)
		mp.AdjustedPrecipitationTotal = make([]Spread, n)
		for i := 0; i < n; i++ {
			mp.AdjustedSnowTotal[i] = spread(pickFrom(adjusted, i, snowTotal))
			mp.AdjustedPrecipitationTotal[i] = spread(pickFrom(adjusted, i, precipTotal))
		}
	}
	pick := func(i int, get func(memberSeries) []*float64) [][]float64 { return pickFrom(groups, i, get) }
	for i := 0; i < n; i++ {
		mp.SnowTotal[i] = spread(pick(i, snowTotal))
		mp.PrecipitationTotal[i] = spread(pick(i, precipTotal))
		mp.Gust[i] = spread(pick(i, func(m memberSeries) []*float64 { return m.gust }))
	}
	for d := 0; d < days; d++ {
		daySnow := func(m memberSeries) []*float64 { return m.daySnow }
		snow := pick(d, daySnow)
		adjustedSnow := pickFrom(adjusted, d, daySnow)
		gust := pick(d, func(m memberSeries) []*float64 { return m.dayGust })
		water := pick(d, func(m memberSeries) []*float64 { return m.dayPrecip })
		dc := DayChances{Water: spread(water), Snowfall: spread(snow), AdjustedSnowfall: spread(adjustedSnow)}
		for _, th := range SnowThresholdsInches {
			dc.SnowAtLeast = append(dc.SnowAtLeast, chance(snow, th))
			dc.AdjustedSnowAtLeast = append(dc.AdjustedSnowAtLeast, chance(adjustedSnow, th))
		}
		for _, th := range GustThresholdsMph {
			dc.GustAtLeast = append(dc.GustAtLeast, chance(gust, th))
		}
		mp.Days[d] = dc
	}
	return mp
}

// spread returns the Percentiles across groups, each group weighted equally and each value within a group
// weighted equally. Empty groups are left out.
func spread(groups [][]float64) Spread {
	type weighted struct{ v, w float64 }
	var all []weighted
	members := 0
	for _, g := range groups {
		for _, v := range g {
			all = append(all, weighted{v: v, w: 1 / float64(len(g))})
		}
		members += len(g)
	}
	if members == 0 {
		return Spread{}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].v < all[j].v })
	// Each value sits at the middle of its weight on a 0 to 1 scale; percentiles between two values are
	// interpolated. With equal weights this is the usual (k - 0.5) / n plotting position.
	total := 0.0
	for _, a := range all {
		total += a.w
	}
	pos := make([]float64, len(all))
	acc := 0.0
	for i, a := range all {
		pos[i] = (acc + a.w/2) / total
		acc += a.w
	}
	values := make([]float64, len(Percentiles))
	for j, p := range Percentiles {
		q := p / 100
		switch {
		case q <= pos[0]:
			values[j] = all[0].v
		case q >= pos[len(pos)-1]:
			values[j] = all[len(all)-1].v
		default:
			k := sort.SearchFloat64s(pos, q) // first position >= q
			if pos[k] == q {
				values[j] = all[k].v
				break
			}
			lo, hi := pos[k-1], pos[k]
			values[j] = all[k-1].v + (q-lo)/(hi-lo)*(all[k].v-all[k-1].v)
		}
	}
	return Spread{Values: values, Members: members}
}

// thresholdTolerance absorbs floating-point error in summed totals.
const thresholdTolerance = 1e-9

// chance is the mean, over groups with any value, of the share of each group's values at or above th.
func chance(groups [][]float64, th float64) Chance {
	sumShare, models, members := 0.0, 0, 0
	for _, g := range groups {
		if len(g) == 0 {
			continue
		}
		hits := 0
		for _, v := range g {
			// The tolerance keeps a sum such as ten 0.6-inch hours, which floating point makes 5.999…, at 6.
			if v >= th-thresholdTolerance {
				hits++
			}
		}
		sumShare += float64(hits) / float64(len(g))
		models++
		members += len(g)
	}
	if models == 0 {
		return Chance{}
	}
	return Chance{Probability: sumShare / float64(models), Members: members}
}

// runningTotal adds the column up from the first hour. After the first missing hour the total is unknown,
// so every later hour is nil.
func runningTotal(column []*float64, n int) []*float64 {
	out := make([]*float64, n)
	total := 0.0
	for i := 0; i < n; i++ {
		if i >= len(column) || column[i] == nil {
			break
		}
		total += *column[i]
		v := total
		out[i] = &v
	}
	return out
}

// aggregateDay folds the day's hours with f, or returns nil when any hour has no value.
func aggregateDay(column []*float64, hours []int, f func(a, b float64) float64) *float64 {
	if len(hours) == 0 {
		return nil
	}
	var acc *float64
	for _, i := range hours {
		if column[i] == nil {
			return nil
		}
		if acc == nil {
			v := *column[i]
			acc = &v
			continue
		}
		v := f(*acc, *column[i])
		acc = &v
	}
	return acc
}

// padded returns column cut or extended with nils to n entries.
func padded(column []*float64, n int) []*float64 {
	out := make([]*float64, n)
	copy(out, column)
	return out
}

func anyValue(column []*float64) bool {
	for _, v := range column {
		if v != nil {
			return true
		}
	}
	return false
}
