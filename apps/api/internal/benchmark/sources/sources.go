// Package sources is the adapter for benchmark.Forecasts (MEDI-367, ADR-0237): one Open-Meteo forecast, with
// the air aloft its snow ratio needs (ADR-0278), and one ensemble call per site, through the caching clients,
// so a fresh saved answer is reused and every call is counted in the daily total.
package sources

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"medi/internal/benchmark"
	"medi/internal/providers/openmeteo"
	"medi/internal/weather"
)

const (
	// ForecastDays covers days ahead 0 to benchmark.MaxDaysAhead.
	ForecastDays = benchmark.MaxDaysAhead + 1
	// minRatioWaterIn is the least snow water, in inches, a day's snow ratio is worked out from. Under it the
	// ratio is mostly rounding.
	minRatioWaterIn = 0.01
)

// EnsembleRequest asks for all of Medi's ensembles in one call. The pages use two (ADR-0130), which cost
// less but would be two fetches per site. It has its own variables: the records keep no temperature, so the job
// doesn't pay for the one the pages ask for (ADR-0341).
var EnsembleRequest = openmeteo.EnsembleRequest{
	Name:          "benchmark",
	Variables:     []string{openmeteo.EnsembleSnowfall, openmeteo.EnsemblePrecipitation, openmeteo.EnsembleWindGusts},
	Models:        slices.Concat(openmeteo.EnsembleWithGusts.Models, openmeteo.EnsembleWithoutGusts.Models),
	MemberColumns: openmeteo.EnsembleWithGusts.MemberColumns + openmeteo.EnsembleWithoutGusts.MemberColumns,
}

// OpenMeteo fetches a site's forecasts. Give it caching clients only.
type OpenMeteo struct {
	forecast weather.ForecastProvider
	ensemble weather.EnsembleProvider
}

var _ benchmark.Forecasts = (*OpenMeteo)(nil)

// New returns an OpenMeteo over the two clients.
func New(forecast weather.ForecastProvider, ensemble weather.EnsembleProvider) *OpenMeteo {
	return &OpenMeteo{forecast: forecast, ensemble: ensemble}
}

// Fetch gets the forecast, then the ensemble. Without a forecast it does not ask for the ensemble: its snow
// needs the forecast's snow ratios. An answer that lacks some ensembles gives the others and an error that names
// the missing ones. A forecast without its air aloft gives everything and an error: snow worked out without it
// can't be compared with other days' records, so a later run must try again (ADR-0278).
func (o *OpenMeteo) Fetch(site benchmark.Site) (benchmark.Fetched, error) {
	forecast, err := o.forecast.GetForecast(site.Latitude, site.Longitude, site.ElevationMeters, ForecastDays, site.TimeZone)
	if err != nil {
		return benchmark.Fetched{}, wrap("forecast", err)
	}
	out := benchmark.Fetched{FetchedAt: forecast.FetchedAt, ElevationMeters: forecast.Elevation,
		Models: models(forecast), Percentiles: weather.Percentiles}
	var noUpperAir error
	if forecast.UpperAir == nil {
		noUpperAir = errors.New("upper air: none, so the snow is worked out from the surface temperature alone")
	}
	noEnsembles := o.addEnsembles(&out, site, forecast)
	return out, errors.Join(noUpperAir, noEnsembles)
}

// addEnsembles gets the ensembles and puts them in out, leaving it alone when the call fails.
func (o *OpenMeteo) addEnsembles(out *benchmark.Fetched, site benchmark.Site, forecast *openmeteo.ForecastAPIResponse) error {
	ensemble, err := o.ensemble.GetEnsemble(EnsembleRequest, site.Latitude, site.Longitude, site.ElevationMeters, ForecastDays, site.TimeZone)
	if err != nil {
		return wrap("ensemble", err)
	}
	daily, err := weather.DailyEnsembles(ensemble, forecast)
	if err != nil {
		return wrap("ensemble", err)
	}
	out.EnsembleFetchedAt, out.Ensembles = ensemble.FetchedAt, ensembles(daily)
	if missing := missingEnsembles(out.Ensembles); len(missing) > 0 {
		// All mixes only the ensembles that arrived, so it can't be compared with other days' records.
		delete(out.Ensembles, weather.EnsembleAll)
		return fmt.Errorf("ensemble: the answer has no daily water and snow for %s", strings.Join(missing, ", "))
	}
	return nil
}

// missingEnsembles lists the ensembles with no day that has both water and snow.
func missingEnsembles(got map[string]map[string]benchmark.EnsembleDay) []string {
	var missing []string
	for _, m := range weather.EnsembleModels {
		arrived := false
		for _, day := range got[m.ID] {
			arrived = arrived || len(day.WaterIn) > 0 && len(day.SnowIn) > 0
		}
		if !arrived {
			missing = append(missing, m.ID)
		}
	}
	return missing
}

// wrap names the call that failed, and tells the daily cap apart from other failures.
func wrap(what string, err error) error {
	if errors.Is(err, openmeteo.ErrDailyLimit) {
		return fmt.Errorf("%s: %w: %w", what, benchmark.ErrDailyLimit, err)
	}
	return fmt.Errorf("%s: %w", what, err)
}

func models(forecast *openmeteo.ForecastAPIResponse) map[string]map[string]benchmark.ModelDay {
	out := map[string]map[string]benchmark.ModelDay{}
	for _, day := range weather.DailyWaterAndSnow(forecast) {
		for _, model := range weather.AllModels {
			var d benchmark.ModelDay
			if water, ok := day.Water[model.ID]; ok {
				d.WaterIn = &water
			}
			if snow, ok := day.Snow[model.ID]; ok {
				d.SnowIn = &snow
				if water, ok := day.SnowWater[model.ID]; ok && water >= minRatioWaterIn {
					ratio := snow / water
					d.SnowRatio = &ratio
				}
			}
			if d.WaterIn == nil && d.SnowIn == nil {
				continue
			}
			if out[model.ID] == nil {
				out[model.ID] = map[string]benchmark.ModelDay{}
			}
			out[model.ID][day.Date] = d
		}
	}
	return out
}

// ensembles is every ensemble's days, and all of them together under weather.EnsembleAll.
func ensembles(p *weather.Probabilities) map[string]map[string]benchmark.EnsembleDay {
	out := map[string]map[string]benchmark.EnsembleDay{}
	for _, m := range slices.Concat(p.Models, []weather.ModelProbabilities{p.Combined}) {
		for i, day := range m.Days {
			d := benchmark.EnsembleDay{WaterIn: day.Water.Values, SnowIn: day.Snowfall.Values,
				SnowChance: chances(weather.SnowThresholdsInches, day.SnowAtLeast),
				GustChance: chances(weather.GustThresholdsMph, day.GustAtLeast)}
			if d.WaterIn == nil && d.SnowIn == nil && d.GustChance == nil {
				continue
			}
			if out[m.Model] == nil {
				out[m.Model] = map[string]benchmark.EnsembleDay{}
			}
			out[m.Model][p.Days[i].Format(time.DateOnly)] = d
		}
	}
	return out
}

// chances keys each chance by its threshold; one no member fully covers is left out.
func chances(thresholds []float64, all []weather.Chance) map[float64]float64 {
	var out map[float64]float64
	for i, c := range all {
		if c.Members == 0 {
			continue
		}
		if out == nil {
			out = map[float64]float64{}
		}
		out[thresholds[i]] = c.Probability
	}
	return out
}
