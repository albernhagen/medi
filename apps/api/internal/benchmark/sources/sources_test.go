package sources

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"medi/internal/benchmark"
	"medi/internal/providers/openmeteo"
	"medi/internal/snowpack"
	"medi/internal/weather"
)

func fixture[T any](t *testing.T, name string) *T {
	t.Helper()
	raw, err := os.ReadFile("../../weather/testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	out := new(T)
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatal(err)
	}
	return out
}

// forecastWithUpperAir is the saved forecast with 10°F and calm air at every level.
func forecastWithUpperAir(t *testing.T) *openmeteo.ForecastAPIResponse {
	t.Helper()
	resp := fixture[openmeteo.ForecastAPIResponse](t, "openmeteo_forecast_response.json")
	upper := &openmeteo.UpperAirAPIResponse{}
	h := &upper.Hourly
	h.Time = resp.Hourly.Time
	temperature, wind := make([]*float64, len(h.Time)), make([]*float64, len(h.Time))
	for i := range h.Time {
		temperature[i], wind[i] = new(float64), new(float64)
		*temperature[i] = 10
	}
	for _, column := range []*[]*float64{&h.Temperature925hPa, &h.Temperature850hPa, &h.Temperature800hPa, &h.Temperature750hPa, &h.Temperature700hPa, &h.Temperature650hPa} {
		*column = temperature
	}
	for _, column := range []*[]*float64{&h.WindSpeed925hPa, &h.WindSpeed850hPa, &h.WindSpeed800hPa, &h.WindSpeed750hPa, &h.WindSpeed700hPa, &h.WindSpeed650hPa} {
		*column = wind
	}
	resp.UpperAir = upper
	return resp
}

type fakeForecast struct {
	resp *openmeteo.ForecastAPIResponse
	err  error
	days int
}

func (f *fakeForecast) GetForecast(_, _, _ float64, days int, _ string) (*openmeteo.ForecastAPIResponse, error) {
	f.days = days
	return f.resp, f.err
}

type fakeEnsemble struct {
	resp     *openmeteo.EnsembleAPIResponse
	err      error
	requests []openmeteo.EnsembleRequest
	days     int
}

func (f *fakeEnsemble) GetEnsemble(r openmeteo.EnsembleRequest, _, _, _ float64, days int, _ string) (*openmeteo.EnsembleAPIResponse, error) {
	f.requests, f.days = append(f.requests, r), days
	return f.resp, f.err
}

func TestFetch_GivesEveryModelsDaysAndEveryEnsembles(t *testing.T) {
	fetched := time.Date(2026, 2, 19, 14, 0, 0, 0, time.UTC)
	forecast := &fakeForecast{resp: forecastWithUpperAir(t)}
	forecast.resp.FetchedAt = fetched
	ensemble := &fakeEnsemble{resp: fixture[openmeteo.EnsembleAPIResponse](t, "openmeteo_ensemble_response.json")}
	ensemble.resp.FetchedAt = fetched.Add(-time.Hour)
	for key, column := range fixture[openmeteo.EnsembleAPIResponse](t, "openmeteo_ensemble_without_gusts_response.json").Hourly.Columns {
		ensemble.resp.Hourly.Columns[key] = column
	}
	got, err := New(forecast, ensemble).Fetch(benchmark.Site{TimeZone: "America/Denver"})
	if err != nil {
		t.Fatal(err)
	}
	if forecast.days != 15 || ensemble.days != 15 || len(ensemble.requests) != 1 || len(ensemble.requests[0].Models) != 5 || ensemble.requests[0].MemberColumns != 185 {
		t.Errorf("asked %d and %d days, ensembles %+v", forecast.days, ensemble.days, ensemble.requests)
	}
	if !got.FetchedAt.Equal(fetched) || !got.EnsembleFetchedAt.Equal(fetched.Add(-time.Hour)) || got.ElevationMeters != forecast.resp.Elevation {
		t.Errorf("fetched %v, ensemble %v, elevation %v", got.FetchedAt, got.EnsembleFetchedAt, got.ElevationMeters)
	}
	ratios := 0
	for _, day := range weather.DailyWaterAndSnow(forecast.resp) {
		for model, water := range day.Water {
			d := got.Models[model][day.Date]
			if d.WaterIn == nil || *d.WaterIn != water {
				t.Errorf("%s %s water = %v, want %v", day.Date, model, d.WaterIn, water)
			}
			if d.SnowRatio == nil {
				if day.SnowWater[model] >= minRatioWaterIn {
					t.Errorf("%s %s: no snow ratio from %v of snow water", day.Date, model, day.SnowWater[model])
				}
				continue
			}
			ratios++
			if want := *d.SnowIn / day.SnowWater[model]; math.Abs(*d.SnowRatio-want) > 1e-9 {
				t.Errorf("%s %s ratio = %v, want %v", day.Date, model, *d.SnowRatio, want)
			}
		}
	}
	if ratios == 0 {
		t.Error("no model has a snow ratio on any day")
	}
	for _, id := range []string{weather.EnsembleGFS, weather.EnsembleECMWF, weather.EnsembleGEM, weather.EnsembleECMWFAI, weather.EnsembleGFSAI, weather.EnsembleAll} {
		if len(got.Ensembles[id]) == 0 {
			t.Errorf("no days for %s", id)
		}
		for date, day := range got.Ensembles[id] {
			if len(day.WaterIn) != 5 || len(day.SnowIn) != 5 || len(day.SnowChance) != 3 {
				t.Errorf("%s %s = %+v, want 5 percentiles and 3 snow chances", id, date, day)
			}
			if gusts := id != weather.EnsembleGEM && id != weather.EnsembleECMWFAI && id != weather.EnsembleGFSAI; gusts != (len(day.GustChance) == 2) {
				t.Errorf("%s %s gust chances = %v", id, date, day.GustChance)
			}
		}
	}
}

// One request asks for all five ensembles, so an answer can hold some and lack others.
func TestFetch_AnAnswerWithoutEveryEnsembleNamesTheMissingOnes(t *testing.T) {
	forecast := &fakeForecast{resp: forecastWithUpperAir(t)}
	answer := func(drop func(column string) bool) *fakeEnsemble {
		resp := fixture[openmeteo.EnsembleAPIResponse](t, "openmeteo_ensemble_response.json")
		for key, column := range fixture[openmeteo.EnsembleAPIResponse](t, "openmeteo_ensemble_without_gusts_response.json").Hourly.Columns {
			resp.Hourly.Columns[key] = column
		}
		for key, column := range resp.Hourly.Columns {
			if drop(key) {
				resp.Hourly.Columns[key] = make([]*float64, len(column))
			}
		}
		return &fakeEnsemble{resp: resp}
	}
	for name, tc := range map[string]struct {
		drop    func(column string) bool
		missing []string
	}{
		"one model null": {func(c string) bool { return strings.HasSuffix(c, openmeteo.EnsembleKeyGEM) }, []string{weather.EnsembleGEM}},
		"only GFS": {func(c string) bool { return !strings.HasSuffix(c, openmeteo.EnsembleKeyGFS) },
			[]string{weather.EnsembleECMWF, weather.EnsembleGEM, weather.EnsembleECMWFAI, weather.EnsembleGFSAI}},
		"GFS gusts only": {func(c string) bool {
			return strings.HasSuffix(c, openmeteo.EnsembleKeyGFS) && !strings.HasPrefix(c, openmeteo.EnsembleWindGusts)
		}, []string{weather.EnsembleGFS}},
	} {
		got, err := New(forecast, answer(tc.drop)).Fetch(benchmark.Site{TimeZone: "America/Denver"})
		if err == nil || errors.Is(err, benchmark.ErrDailyLimit) || !strings.HasSuffix(err.Error(), "for "+strings.Join(tc.missing, ", ")) {
			t.Errorf("%s: err = %v, want one naming %v", name, err, tc.missing)
		}
		if len(got.Models) == 0 {
			t.Errorf("%s: the forecast is gone", name)
		}
		if _, ok := got.Ensembles[weather.EnsembleAll]; ok {
			t.Errorf("%s: All is there, mixing only some ensembles", name)
		}
		for _, m := range weather.EnsembleModels {
			if !strings.Contains(strings.Join(tc.missing, " ")+" ", m.ID+" ") && len(got.Ensembles[m.ID]) == 0 {
				t.Errorf("%s: %s arrived but is not in the answer", name, m.ID)
			}
		}
	}
}

func TestFetch_Failures(t *testing.T) {
	good := &fakeForecast{resp: forecastWithUpperAir(t)}
	limit := &openmeteo.DailyLimitError{}

	ensemble := &fakeEnsemble{}
	if _, err := New(&fakeForecast{err: limit}, ensemble).Fetch(benchmark.Site{}); !errors.Is(err, benchmark.ErrDailyLimit) || len(ensemble.requests) != 0 {
		t.Errorf("forecast refused: err %v, %d ensemble calls", err, len(ensemble.requests))
	}
	got, err := New(good, &fakeEnsemble{err: limit}).Fetch(benchmark.Site{})
	if !errors.Is(err, benchmark.ErrDailyLimit) || len(got.Models) == 0 {
		t.Errorf("ensemble refused: err %v, %d models", err, len(got.Models))
	}
	got, err = New(good, &fakeEnsemble{err: errors.New("fetch returned status 502")}).Fetch(benchmark.Site{})
	if err == nil || errors.Is(err, benchmark.ErrDailyLimit) || len(got.Models) == 0 {
		t.Errorf("ensemble failed: err %v, %d models", err, len(got.Models))
	}
}

// The caching client gives a forecast without its upper air when that call fails, and no error.
func TestFetch_WithoutTheUpperAirGivesEverythingElseAndAnError(t *testing.T) {
	ensemble := fixture[openmeteo.EnsembleAPIResponse](t, "openmeteo_ensemble_response.json")
	for key, column := range fixture[openmeteo.EnsembleAPIResponse](t, "openmeteo_ensemble_without_gusts_response.json").Hourly.Columns {
		ensemble.Hourly.Columns[key] = column
	}
	for name, upper := range map[string]*openmeteo.UpperAirAPIResponse{"failed call": nil, "answer with no values": {}} {
		forecast := forecastWithUpperAir(t)
		forecast.UpperAir = upper
		got, err := New(&fakeForecast{resp: forecast}, &fakeEnsemble{resp: ensemble}).Fetch(benchmark.Site{TimeZone: "America/Denver"})
		if !errors.Is(err, errNoUpperAir) || len(got.Models) == 0 || len(got.Ensembles[weather.EnsembleAll]) == 0 {
			t.Errorf("%s: err = %v, %d models, %d ensembles", name, err, len(got.Models), len(got.Ensembles))
		}
		_, err = New(&fakeForecast{resp: forecast}, &fakeEnsemble{err: &openmeteo.DailyLimitError{}}).Fetch(benchmark.Site{TimeZone: "America/Denver"})
		if !errors.Is(err, errNoUpperAir) || !errors.Is(err, benchmark.ErrDailyLimit) {
			t.Errorf("%s, ensemble refused: err = %v, want both", name, err)
		}
	}
}

// The benchmark package may import none of Medi's, so it repeats the network names measured water uses.
func TestNetworks_AreMeasuredWaters(t *testing.T) {
	if benchmark.NetworkSNOTEL != snowpack.NetworkSNOTEL || benchmark.NetworkBC != snowpack.NetworkBC {
		t.Errorf("networks %q and %q", benchmark.NetworkSNOTEL, benchmark.NetworkBC)
	}
}
