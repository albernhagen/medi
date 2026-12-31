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

// ensembleParents maps each ensemble to the forecast model it is a run of many times over: the model its
// members' water is anchored to (ADR-0330), and whose station fit factor multiplies it after that (MEDI-339).
var ensembleParents = map[string]string{
	EnsembleGFS:     ModelGfsSeamless,
	EnsembleECMWF:   ModelEcmwIfs,
	EnsembleGEM:     ModelGemSeamless,
	EnsembleECMWFAI: ModelEcmwfAifs025Single,
	EnsembleGFSAI:   ModelNcepAigfs025,
}

// Limits of an ensemble's anchor factor (anchorFactor, ADR-0330).
const (
	MinAnchorFactor = 0.5
	MaxAnchorFactor = 2.5
	// minAnchorWaterInches is the least water a day must have, from the parent and from the ensemble's mean, to
	// be anchored: under it the factor would be one small number over another.
	minAnchorWaterInches = 0.05
)

// Reasons the adjusted chances give with each status but a full AdjustmentApplied (MEDI-339).
const (
	ReasonChancesNoFit         = "No station fit is stored for this point yet, so the adjusted chances are the same as the unadjusted ones."
	ReasonChancesNoFactor      = "The station fit for this point has no factor for any of these ensembles, so the adjusted chances are the same as the unadjusted ones."
	ReasonChancesUnavailable   = "The station fit for this point could not be read, so the adjusted chances are the same as the unadjusted ones."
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
	// Factor is what each member's anchored water was multiplied by for the adjusted numbers: the parent
	// model's station fit factor. 0 when the ensemble has none, and for EnsembleAll, which mixes them.
	Factor float64
	// SnowTotal and PrecipitationTotal are running totals from the first hour, in inches, worked out inside
	// each member before percentiles are taken. Each member's water is anchored to its parent model first
	// (DayChances.AnchorFactor).
	SnowTotal          []Spread
	PrecipitationTotal []Spread
	// RawSnowTotal and RawPrecipitationTotal are the same running totals from the raw members: neither
	// anchored nor adjusted.
	RawSnowTotal          []Spread
	RawPrecipitationTotal []Spread
	// AdjustedSnowTotal and AdjustedPrecipitationTotal are the anchored running totals with each member's water
	// multiplied by its parent model's factor too, from the members behind the days' adjusted chances
	// (MEDI-633). Nil when no ensemble behind them has a factor.
	AdjustedSnowTotal          []Spread
	AdjustedPrecipitationTotal []Spread
	// Gust is the hour's highest gust in mph, from the models that send gusts only.
	Gust []Spread
	// Temperature is the hour's temperature in °F at the answer's elevation, from the models that send it only.
	// It is the members' own: no anchor or station fit changes it.
	Temperature []Spread
	Days        []DayChances
}

// Spread is the percentiles across members for one hour. Members is how many members had a value; when it
// is 0 there is no value and Values is nil.
type Spread struct {
	Values  []float64 // one per Percentiles entry
	Members int
}

// DayChances gives the chance of each threshold on one local day, and the range of the day's snowfall.
type DayChances struct {
	// AnchorFactor is what every member's water was multiplied by that day, in the hours the parent model has
	// water values for, so that the ensemble's mean water there is the parent's. It is from MinAnchorFactor to
	// MaxAnchorFactor; 1 when either had too little to compare. 0 when the parent has no water value for the
	// day, so the members are the raw ones, and for EnsembleAll.
	AnchorFactor float64
	// Water is the Percentiles of the members' day water totals, in inches, with no station fit applied. The
	// forecast records keep it (MEDI-367), from raw members (DailyEnsembles); no page shows it. Members is 0
	// when no member fully covers the day.
	Water Spread
	// Snowfall is the Percentiles of the members' day snow totals, in inches. Members is 0, and Values nil,
	// when no member fully covers the day.
	Snowfall    Spread
	SnowAtLeast []Chance // one per SnowThresholdsInches entry, from each member's day total
	GustAtLeast []Chance // one per GustThresholdsMph entry, from each member's highest gust; models without gusts are left out
	// RawSnowfall and RawSnowAtLeast are Snowfall and SnowAtLeast from the raw members.
	RawSnowfall    Spread
	RawSnowAtLeast []Chance
	// AdjustedSnowfall and AdjustedSnowAtLeast are Snowfall and SnowAtLeast with each member's anchored water
	// multiplied by its parent model's factor (MEDI-339). A member with no factor counts as it is.
	AdjustedSnowfall    Spread
	AdjustedSnowAtLeast []Chance
}

// Chance is the share of members, 0 to 1, that reach a threshold. Members is how many members fully cover
// the day; when it is 0 there is no chance.
type Chance struct {
	Probability float64
	Members     int
}

// ForecastSource gives the point's full forecast, whose hours carry the snow ratios (ADR-0109), the
// temperatures and the parent models' water the ensembles use (ADR-0330). The weather Service implements it,
// over the shared forecast cache.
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
// EnsembleCapShare of it (ADR-0048, ADR-0052). forecasts gives what the single models say of each hour; pass
// the weather service built on the shared forecast cache, so the page's own forecast is normally reused. store saves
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
	p, err := computeProbabilities(point, merged, s.singleModels(point), fit)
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
// and the forecast worked out at elevationFeet. Each hour's rain or snow split and snow ratio come from that
// forecast, as GetProbabilities' come from the forecast at the point's own. The members' temperatures move by the
// forecast's own lapse (TemperatureShiftF). Without that forecast the chances can't be moved, so the call fails.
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
	derivedPoint := point
	derivedPoint.Elevation = types.NewElevationFromFeet(elevationFeet)
	fit, readFailed := s.stationFit(point)
	p, err := computeProbabilities(derivedPoint, merged, newSingleModels(forecast), fit)
	if err != nil {
		return nil, err
	}
	if readFailed {
		p.Adjustment = unavailableChances()
	}
	p.Derived = newDerivedElevation(own, elevationFeet, false)
	p.moveTemperature(TemperatureShiftF(own, elevationFeet))
	p.Derived.Notes = append(p.Derived.Notes, "Each hour's rain or snow split comes from the models' median temperature at this elevation, not from each ensemble member's own.")
	return p, nil
}

// moveTemperature moves every temperature spread by shift, in °F. Every member moves by the same amount, so the
// percentiles do too.
func (p *Probabilities) moveTemperature(shift float64) {
	move := func(spreads []Spread) {
		for _, s := range spreads {
			for i := range s.Values {
				s.Values[i] += shift
			}
		}
	}
	for _, m := range p.Models {
		move(m.Temperature)
	}
	move(p.Combined.Temperature)
}

// singleModels is what the single models' forecast says of each hour, keyed by the hour's start in Unix
// seconds. The zero value knows nothing: members keep Open-Meteo's own rain or snow split, every hour uses
// DefaultSnowRatio and nothing is anchored.
type singleModels struct {
	snowRatios map[int64]float64
	// temperatures are the median temperature in °F of the models in consensus.
	temperatures map[int64]float64
	// water is each model's hourly water in inches, by model ID. An hour a model has no value for has no key.
	water map[string]map[int64]float64
}

func newSingleModels(f *Forecast) singleModels {
	return singleModels{snowRatios: forecastSnowRatios(f), temperatures: medianTemperatures(f), water: hourlyWater(f)}
}

// hourlyWater is the hourly water of every model that is an ensemble's parent.
func hourlyWater(f *Forecast) map[string]map[int64]float64 {
	out := map[string]map[int64]float64{}
	for _, parent := range ensembleParents {
		out[parent] = map[int64]float64{}
	}
	for _, day := range f.DailyForecasts {
		for _, h := range day.HourlyForecasts {
			for parent, hours := range out {
				if water, ok := h.Precipitation[parent]; ok {
					hours[h.Start.Unix()] = water.Inches
				}
			}
		}
	}
	return out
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

// singleModels reads the point's full forecast. When it fails it logs a warning and knows nothing: the
// chances still answer, from the raw members with DefaultSnowRatio for every hour.
func (s *probabilityService) singleModels(point types.ForecastPoint) singleModels {
	forecast, err := s.forecasts.GetForecast(point)
	if err != nil {
		s.logger.Warn("no forecast for the ensembles; using raw members and the default snow ratio", "ratio", DefaultSnowRatio, "error", err)
		return singleModels{}
	}
	return newSingleModels(forecast)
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
// has, with no provider call and no station fit. Snow uses the forecast answer's hourly temperatures and snow
// ratios, as the forecast page's chances do. The members are the raw ones, not anchored to their parent model
// (ADR-0330): the records kept from this score each ensemble's own forecast.
func DailyEnsembles(ensemble *openmeteo.EnsembleAPIResponse, forecast *openmeteo.ForecastAPIResponse) (*Probabilities, error) {
	// The time only picks the forecast's current conditions, which nothing here reads.
	mapped, err := mapForecastAPIResponseToForecast(types.ForecastPoint{}, ModelGfsSeamless, forecast, time.Time{})
	if err != nil {
		return nil, err
	}
	single := newSingleModels(mapped)
	single.water = nil
	return computeProbabilities(types.ForecastPoint{}, ensemble, single, nil)
}

// memberSeries is one member's values worked out before any percentile is taken. A nil element is no value.
type memberSeries struct {
	snowTotal, precipTotal, gust, temperature []*float64
	dayPrecip, daySnow, dayGust               []*float64
}

// computeProbabilities works out each member's running totals, day totals and day highest gusts, then
// takes percentiles and chances across members. Percentiles of hourly values are never added up.
//
// Each member's water is split into rain and snow and turned into snow as the single models' is (ADR-0109,
// ADR-0330): by single's temperature and snow ratio for the hour. Then the water, and so its snow, is
// multiplied by the day's anchor factor, which gives the ensemble its parent model's level; an hour the parent
// has no water value for stays as it is. The numbers from the raw members are kept beside those.
//
// When fit is set, each day's adjusted snowfall and chances, and the adjusted running totals, are worked out
// from the anchored members' water times their parent model's station factor (MEDI-339, MEDI-633). Without one
// the days' equal the unadjusted ones and there are no adjusted totals.
func computeProbabilities(point types.ForecastPoint, resp *openmeteo.EnsembleAPIResponse, single singleModels, fit *StationFit) (*Probabilities, error) {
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
	// hourTemps is the single models' median temperature for each hour; NaN where it is unknown.
	hourTemps := make([]float64, n)
	for i, h := range hours {
		hourRatios[i], hourTemps[i] = DefaultSnowRatio, math.NaN()
		if r, ok := single.snowRatios[h.Unix()]; ok {
			hourRatios[i] = r
		}
		if t, ok := single.temperatures[h.Unix()]; ok {
			hourTemps[i] = t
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
	var perModel, rawPerModel, adjustedPerModel [][]memberSeries
	adjusted := 0
	for _, m := range EnsembleModels {
		raw := modelMembers(resp, ensembleKeys[m.ID], n, hourRatios, hourTemps)
		if len(raw) == 0 {
			continue // a model with no values is left out, never counted as 0
		}
		parent := make([]*float64, n)
		for i, h := range hours {
			if water, ok := single.water[ensembleParents[m.ID]][h.Unix()]; ok {
				parent[i] = &water
			}
		}
		anchors := anchorFactors(raw, parent, dayHours)
		// anchorAt is 1 for an hour the parent has no water for: the factor was not worked out from it.
		anchorAt := func(day, hour int) float64 {
			if anchors[day] == 0 || parent[hour] == nil {
				return 1
			}
			return anchors[day]
		}
		build := func(factor func(day, hour int) float64) []memberSeries {
			return membersSeries(raw, factor, dayHours, covered)
		}
		members := build(anchorAt)
		rawMembers := build(func(int, int) float64 { return 1 })
		adjustedMembers, factor := members, 0.0
		var adjustedGroups [][]memberSeries // nil without a factor
		if fit != nil {
			if f, ok := fit.Factors[ensembleParents[m.ID]]; ok && usableFactor(f) {
				adjustedMembers, factor = build(func(d, i int) float64 { return anchorAt(d, i) * f }), f
				adjustedGroups = [][]memberSeries{adjustedMembers}
				adjusted++
			} else {
				result.Adjustment.ModelsWithoutFactor = append(result.Adjustment.ModelsWithoutFactor, m.ID)
			}
		}
		perModel = append(perModel, members)
		rawPerModel = append(rawPerModel, rawMembers)
		adjustedPerModel = append(adjustedPerModel, adjustedMembers)
		mp := summarize(m.ID, [][]memberSeries{members}, [][]memberSeries{rawMembers}, adjustedGroups, n, len(days))
		mp.Kind = m.Kind
		mp.Factor = factor
		for d := range mp.Days {
			mp.Days[d].AnchorFactor = anchors[d]
		}
		result.Models = append(result.Models, mp)
	}
	if len(perModel) == 0 {
		return nil, ErrNoEnsembleData
	}
	if adjusted == 0 {
		adjustedPerModel = nil
	}
	result.Combined = summarize(EnsembleAll, perModel, rawPerModel, adjustedPerModel, n, len(days))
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

// memberHours is one member's hourly values, each padded to the answer's hours. A nil element is no value.
type memberHours struct {
	water, snow, gust, temperature []*float64
}

// modelMembers reads the hours of each member of one model that has any total, gust or temperature, in member
// order, in new columns: the cached answer is never changed. Snowfall below 0 counts as 0. The member's water is
// split into rain and snow at hourTemps, not at its own temperature, and turned into snow at hourRatios, as the
// single models' is.
func modelMembers(resp *openmeteo.EnsembleAPIResponse, key string, n int, hourRatios, hourTemps []float64) []memberHours {
	precip := resp.Members(openmeteo.EnsemblePrecipitation, key)
	snowfall := resp.Members(openmeteo.EnsembleSnowfall, key)
	gust := resp.Members(openmeteo.EnsembleWindGusts, key)
	temperature := resp.Members(openmeteo.EnsembleTemperature, key)
	numbers := map[int]bool{}
	for _, columns := range []map[int][]*float64{snowfall, precip, gust, temperature} {
		for k := range columns {
			numbers[k] = true
		}
	}
	ordered := make([]int, 0, len(numbers))
	for k := range numbers {
		ordered = append(ordered, k)
	}
	sort.Ints(ordered)

	var members []memberHours
	for _, k := range ordered {
		snow := convertSnowfall(splitSnowfall(notBelowZero(snowfall[k]), precip[k], hourTemps), hourRatios)
		m := memberHours{water: padded(precip[k], n), snow: padded(snow, n), gust: padded(gust[k], n), temperature: padded(temperature[k], n)}
		if !anyValue(runningTotal(m.water, n)) && !anyValue(runningTotal(m.snow, n)) && !anyValue(m.gust) && !anyValue(m.temperature) {
			continue
		}
		members = append(members, m)
	}
	return members
}

// anchorFactors is one anchorFactor per day, from the parent's water and the members' mean water over the
// hours of the day both have. It is 0 for a day with no such hour. Each day is anchored on its own, so the
// ensemble's mean running total meets the parent's at every midnight unless a limit was reached.
func anchorFactors(members []memberHours, parent []*float64, dayHours [][]int) []float64 {
	out := make([]float64, len(dayHours))
	for d, idx := range dayHours {
		parentWater, meanWater, compared := 0.0, 0.0, false
		for _, i := range idx {
			if parent[i] == nil {
				continue
			}
			total, count := 0.0, 0
			for _, m := range members {
				if v := m.water[i]; v != nil {
					total += *v
					count++
				}
			}
			if count == 0 {
				continue
			}
			parentWater += *parent[i]
			meanWater += total / float64(count)
			compared = true
		}
		if compared {
			out[d] = anchorFactor(parentWater, meanWater)
		}
	}
	return out
}

// anchorFactor is what turns an ensemble's mean water, in inches, into its parent model's: 1 when either is
// under minAnchorWaterInches, else limited to MinAnchorFactor and MaxAnchorFactor.
func anchorFactor(parent, mean float64) float64 {
	if parent < minAnchorWaterInches || mean < minAnchorWaterInches {
		return 1
	}
	return max(MinAnchorFactor, min(MaxAnchorFactor, parent/mean))
}

// membersSeries works out each member's totals with its water, and so its snow, multiplied by the factor for
// the day and hour; gusts and temperatures stay as they are.
func membersSeries(members []memberHours, factor func(day, hour int) float64, dayHours [][]int, covered []bool) []memberSeries {
	out := make([]memberSeries, len(members))
	add := func(a, b float64) float64 { return a + b }
	for k, m := range members {
		n := len(m.water)
		water, snow := make([]*float64, n), make([]*float64, n)
		for d, idx := range dayHours {
			for _, i := range idx {
				f := factor(d, i)
				water[i], snow[i] = times(m.water[i], f), times(m.snow[i], f)
			}
		}
		s := memberSeries{
			snowTotal:   runningTotal(snow, n),
			precipTotal: runningTotal(water, n),
			gust:        m.gust,
			temperature: m.temperature,
			dayPrecip:   make([]*float64, len(dayHours)),
			daySnow:     make([]*float64, len(dayHours)),
			dayGust:     make([]*float64, len(dayHours)),
		}
		for d, idx := range dayHours {
			if !covered[d] {
				continue
			}
			s.dayPrecip[d] = aggregateDay(water, idx, add)
			s.daySnow[d] = aggregateDay(snow, idx, add)
			s.dayGust[d] = aggregateDay(m.gust, idx, math.Max)
		}
		out[k] = s
	}
	return out
}

// times is v times factor; a missing value stays missing.
func times(v *float64, factor float64) *float64 {
	if v == nil {
		return nil
	}
	x := *v * factor
	return &x
}

// summarize takes percentiles and chances across groups of members. Each group is one model; every group
// gets the same total weight, so a model with more members does not count for more. raw holds the same members
// as the ensembles sent them, before the anchor. adjusted holds the anchored members with their water adjusted, for the adjusted running totals, day snowfall and chances. It is nil when
// no factor changes any of them: the day's adjusted numbers are then the unadjusted ones, and there are no adjusted
// totals.
func summarize(model string, groups, raw, adjusted [][]memberSeries, n, days int) ModelProbabilities {
	mp := ModelProbabilities{
		Model:              model,
		SnowTotal:          make([]Spread, n),
		PrecipitationTotal: make([]Spread, n),
		Gust:               make([]Spread, n),
		Temperature:        make([]Spread, n),
		Days:               make([]DayChances, days),

		RawSnowTotal:          make([]Spread, n),
		RawPrecipitationTotal: make([]Spread, n),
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
		mp.RawSnowTotal[i] = spread(pickFrom(raw, i, snowTotal))
		mp.RawPrecipitationTotal[i] = spread(pickFrom(raw, i, precipTotal))
		mp.Gust[i] = spread(pick(i, func(m memberSeries) []*float64 { return m.gust }))
		mp.Temperature[i] = spread(pick(i, func(m memberSeries) []*float64 { return m.temperature }))
	}
	for d := 0; d < days; d++ {
		daySnow := func(m memberSeries) []*float64 { return m.daySnow }
		snow := pick(d, daySnow)
		rawSnow := pickFrom(raw, d, daySnow)
		adjustedSnow := pickFrom(adjusted, d, daySnow)
		gust := pick(d, func(m memberSeries) []*float64 { return m.dayGust })
		water := pick(d, func(m memberSeries) []*float64 { return m.dayPrecip })
		dc := DayChances{Water: spread(water), Snowfall: spread(snow), RawSnowfall: spread(rawSnow), AdjustedSnowfall: spread(adjustedSnow)}
		for _, th := range SnowThresholdsInches {
			dc.SnowAtLeast = append(dc.SnowAtLeast, chance(snow, th))
			dc.RawSnowAtLeast = append(dc.RawSnowAtLeast, chance(rawSnow, th))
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
