package weather

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"testing"
	"time"

	"medi/internal/providers/openmeteo"
	"medi/internal/types"
)

func loadEnsembleFixture(t *testing.T) *openmeteo.EnsembleAPIResponse {
	t.Helper()
	raw, err := os.ReadFile("testdata/openmeteo_ensemble_response.json")
	if err != nil {
		t.Fatal(err)
	}
	var resp openmeteo.EnsembleAPIResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	return &resp
}

// ensembleResponse builds a response from hourly times starting at local midnight on 2026-12-25 and
// columns by key.
func ensembleResponse(hours int, columns map[string][]*float64) *openmeteo.EnsembleAPIResponse {
	start := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	times := make([]string, hours)
	for i := range times {
		times[i] = start.Add(time.Duration(i) * time.Hour).Format("2006-01-02T15:04")
	}
	return &openmeteo.EnsembleAPIResponse{
		Timezone: "America/Denver",
		Hourly:   openmeteo.EnsembleHourly{Time: times, Columns: columns},
	}
}

// constant returns n hours of v.
func constant(n int, v float64) []*float64 {
	out := make([]*float64, n)
	for i := range out {
		x := v
		out[i] = &x
	}
	return out
}

func values(vs ...float64) []*float64 {
	out := make([]*float64, len(vs))
	for i := range vs {
		out[i] = &vs[i]
	}
	return out
}

func memberKey(variable string, n int, model string) string {
	if n == 0 {
		return variable + "_" + model
	}
	return fmt.Sprintf("%s_member%02d_%s", variable, n, model)
}

func modelByID(t *testing.T, p *Probabilities, id string) ModelProbabilities {
	t.Helper()
	for _, m := range p.Models {
		if m.Model == id {
			return m
		}
	}
	t.Fatalf("no model %s", id)
	return ModelProbabilities{}
}

// computeAtSevenToOne runs computeProbabilities with a ratio of 7 for every hour, which keeps Open-Meteo's
// snowfall as it is, so tests of totals and chances can use round numbers.
func computeAtSevenToOne(t *testing.T, resp *openmeteo.EnsembleAPIResponse) (*Probabilities, error) {
	t.Helper()
	location, err := time.LoadLocation(resp.Timezone)
	if err != nil {
		t.Fatal(err)
	}
	ratios := map[int64]float64{}
	for _, v := range resp.Hourly.Time {
		parsed, err := time.ParseInLocation("2006-01-02T15:04", v, location)
		if err != nil {
			t.Fatal(err)
		}
		ratios[parsed.Unix()] = OpenMeteoSnowRatio
	}
	return computeProbabilities(types.ForecastPoint{}, resp, ratios)
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestComputeProbabilities_GivenFixture_WhenComputed_ThenEveryModelHasFivePercentilesWithMemberCounts(t *testing.T) {
	p, err := computeAtSevenToOne(t, loadEnsembleFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Models) != 3 {
		t.Fatalf("models = %d, want GFS, ECMWF and GEM", len(p.Models))
	}
	wantMembers := map[string]int{EnsembleGFS: 31, EnsembleECMWF: 51, EnsembleGEM: 21}
	for id, want := range wantMembers {
		m := modelByID(t, p, id)
		if m.Members != want {
			t.Errorf("%s members = %d, want %d", id, m.Members, want)
		}
		last := len(p.Hours) - 1
		for name, s := range map[string]Spread{"snow total": m.SnowTotal[last], "precipitation total": m.PrecipitationTotal[last], "wind": m.Wind[last]} {
			if s.Members != want || len(s.Values) != 5 {
				t.Errorf("%s %s = %+v, want 5 percentiles from %d members", id, name, s, want)
			}
			for i := 1; i < len(s.Values); i++ {
				if s.Values[i] < s.Values[i-1] {
					t.Errorf("%s %s percentiles not in order: %v", id, name, s.Values)
				}
			}
		}
	}
	if p.Combined.Members != 103 {
		t.Errorf("combined members = %d, want 103", p.Combined.Members)
	}
	// GEM sends gusts as all null: its gusts are left out, never counted as 0.
	if s := modelByID(t, p, EnsembleGEM).Gust[0]; s.Members != 0 {
		t.Errorf("GEM gust = %+v, want no value", s)
	}
	if s := p.Combined.Gust[0]; s.Members != 82 {
		t.Errorf("combined gust members = %d, want 82 (GFS and ECMWF)", s.Members)
	}
}

func TestComputeProbabilities_GivenFixture_WhenComputed_ThenEachDayHasChancesAndAPartDayHasNone(t *testing.T) {
	p, err := computeAtSevenToOne(t, loadEnsembleFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Days) != 3 {
		t.Fatalf("days = %d, want 3", len(p.Days))
	}
	day := p.Combined.Days[1]
	if len(day.SnowAtLeast) != 3 || len(day.GustAtLeast) != 2 {
		t.Fatalf("day 2 has %d snow and %d gust chances, want 3 and 2", len(day.SnowAtLeast), len(day.GustAtLeast))
	}
	for _, ch := range day.SnowAtLeast {
		if ch.Members != 103 || ch.Probability < 0 || ch.Probability > 1 {
			t.Errorf("day 2 snow chance = %+v, want 0 to 1 from 103 members", ch)
		}
	}
	for _, ch := range day.GustAtLeast {
		if ch.Members != 82 {
			t.Errorf("day 2 gust chance members = %d, want 82", ch.Members)
		}
	}
	if !(day.SnowAtLeast[0].Probability >= day.SnowAtLeast[1].Probability && day.SnowAtLeast[1].Probability >= day.SnowAtLeast[2].Probability) {
		t.Errorf("snow chances should fall as the threshold rises: %+v", day.SnowAtLeast)
	}
	// The fixture has only 3 hours of the third day: no model covers it.
	for _, m := range append(p.Models, p.Combined) {
		for _, ch := range append(m.Days[2].SnowAtLeast, m.Days[2].GustAtLeast...) {
			if ch.Members != 0 {
				t.Errorf("%s part day chance = %+v, want none", m.Model, ch)
			}
		}
	}
}

func TestComputeProbabilities_WhenTotalling_ThenTotalsEachMemberBeforeTakingPercentiles(t *testing.T) {
	// Two of three members snow 2 inches, each in a different hour. Every hour's median is 0, so adding up
	// hourly medians gives 0; the median of the members' totals is 2.
	gfs := openmeteo.EnsembleKeyGFS
	resp := ensembleResponse(2, map[string][]*float64{
		memberKey("snowfall", 0, gfs): values(2, 0),
		memberKey("snowfall", 1, gfs): values(0, 2),
		memberKey("snowfall", 2, gfs): values(0, 0),
	})
	p, err := computeAtSevenToOne(t, resp)
	if err != nil {
		t.Fatal(err)
	}
	m := modelByID(t, p, EnsembleGFS)
	hourlyMedians := 0.0
	for i := range p.Hours {
		var hour []float64
		for n := 0; n < 3; n++ {
			hour = append(hour, *resp.Hourly.Columns[memberKey("snowfall", n, gfs)][i])
		}
		hourlyMedians += spread([][]float64{hour}).Values[2]
	}
	if hourlyMedians != 0 {
		t.Fatalf("sum of hourly medians = %v, want 0 so the orders differ", hourlyMedians)
	}
	if got := m.SnowTotal[1].Values[2]; !near(got, 2) {
		t.Errorf("median snow total = %v, want 2", got)
	}
}

func TestComputeProbabilities_WhenCombiningModels_ThenEachModelWeighsTheSame(t *testing.T) {
	// GEM's 1 member snows 12 inches on the day; ECMWF's 3 members snow none. Equal weight gives a 50%
	// chance of 1 inch; pooling members would give 25%.
	columns := map[string][]*float64{memberKey("snowfall", 0, openmeteo.EnsembleKeyGEM): constant(24, 0.5)}
	for n := 0; n < 3; n++ {
		columns[memberKey("snowfall", n, openmeteo.EnsembleKeyECMWF)] = constant(24, 0)
	}
	p, err := computeAtSevenToOne(t, ensembleResponse(24, columns))
	if err != nil {
		t.Fatal(err)
	}
	ch := p.Combined.Days[0].SnowAtLeast[0]
	if !near(ch.Probability, 0.5) || ch.Members != 4 {
		t.Errorf("combined chance of 1 inch = %+v, want 0.5 from 4 members", ch)
	}
	if got := modelByID(t, p, EnsembleGEM).Days[0].SnowAtLeast[2]; !near(got.Probability, 1) || got.Members != 1 {
		t.Errorf("GEM chance of 12 inches = %+v, want 1 from 1 member", got)
	}
	// Equal weight moves the combined median off ECMWF's 0.
	if got := p.Combined.SnowTotal[23].Values[2]; !(got > 0 && got < 12) {
		t.Errorf("combined median snow total = %v, want between 0 and 12", got)
	}
}

func TestComputeProbabilities_GivenOneModelWithNoData_WhenComputed_ThenReturnsTheOthers(t *testing.T) {
	columns := map[string][]*float64{
		memberKey("snowfall", 0, openmeteo.EnsembleKeyGFS):   constant(24, 0.1),
		memberKey("snowfall", 0, openmeteo.EnsembleKeyECMWF): constant(24, 0.2),
		memberKey("snowfall", 0, openmeteo.EnsembleKeyGEM):   make([]*float64, 24), // all null
	}
	p, err := computeAtSevenToOne(t, ensembleResponse(24, columns))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Models) != 2 || p.Models[0].Model != EnsembleGFS || p.Models[1].Model != EnsembleECMWF {
		t.Fatalf("models = %+v, want GFS and ECMWF", p.Models)
	}
	if p.Combined.Members != 2 {
		t.Errorf("combined members = %d, want 2", p.Combined.Members)
	}
}

func TestComputeProbabilities_GivenNoModelWithData_WhenComputed_ThenReturnsErrNoEnsembleData(t *testing.T) {
	_, err := computeAtSevenToOne(t, ensembleResponse(24, map[string][]*float64{}))
	if !errors.Is(err, ErrNoEnsembleData) {
		t.Errorf("err = %v, want ErrNoEnsembleData", err)
	}
}

func TestComputeProbabilities_GivenAMissingHour_WhenTotalling_ThenLaterTotalsAndThatDayHaveNoValue(t *testing.T) {
	snow := constant(24, 0.5)
	snow[5] = nil
	columns := map[string][]*float64{
		memberKey("snowfall", 0, openmeteo.EnsembleKeyGFS): snow,
		memberKey("snowfall", 1, openmeteo.EnsembleKeyGFS): constant(24, 0.5),
	}
	p, err := computeAtSevenToOne(t, ensembleResponse(24, columns))
	if err != nil {
		t.Fatal(err)
	}
	m := modelByID(t, p, EnsembleGFS)
	if m.SnowTotal[4].Members != 2 || m.SnowTotal[5].Members != 1 || m.SnowTotal[23].Members != 1 {
		t.Errorf("snow total members at hours 4, 5, 23 = %d, %d, %d; want 2, 1, 1",
			m.SnowTotal[4].Members, m.SnowTotal[5].Members, m.SnowTotal[23].Members)
	}
	if ch := m.Days[0].SnowAtLeast[1]; ch.Members != 1 || !near(ch.Probability, 1) {
		t.Errorf("chance of 6 inches = %+v, want 1 from the 1 member that covers the day", ch)
	}
}

func TestSpread_GivenEqualWeights_WhenTaken_ThenInterpolatesBetweenMembers(t *testing.T) {
	s := spread([][]float64{{4, 0, 2, 1, 3}})
	want := []float64{0, 0.75, 2, 3.25, 4}
	for i := range want {
		if !near(s.Values[i], want[i]) {
			t.Errorf("p%v = %v, want %v", Percentiles[i], s.Values[i], want[i])
		}
	}
	if s.Members != 5 {
		t.Errorf("members = %d, want 5", s.Members)
	}
}

func TestChance_GivenASumFloatingPointPutsJustUnderTheThreshold_WhenCounted_ThenItReachesIt(t *testing.T) {
	// Summed hours can land a hair under the threshold, as 5.999999999999999 for 6.
	if ch := chance([][]float64{{6 - 1e-12, 5.9}}, 6); !near(ch.Probability, 0.5) || ch.Members != 2 {
		t.Errorf("chance of 6 inches = %+v, want 0.5 from 2 members", ch)
	}
}

type stubEnsembleProvider struct {
	resp *openmeteo.EnsembleAPIResponse
	err  error
	days int
}

func (s *stubEnsembleProvider) GetEnsemble(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) (*openmeteo.EnsembleAPIResponse, error) {
	s.days = forecastDays
	return s.resp, s.err
}

func TestProbabilityService_GivenDailyLimit_WhenCalled_ThenTheErrorIsTheDailyLimit(t *testing.T) {
	svc := NewProbabilityServiceWithProvider(&stubEnsembleProvider{err: &openmeteo.DailyLimitError{}}, &stubForecastSource{}, slog.New(slog.DiscardHandler))
	_, err := svc.GetProbabilities(types.ForecastPoint{TimeZone: "America/Denver"})
	if !errors.Is(err, openmeteo.ErrDailyLimit) {
		t.Errorf("err = %v, want ErrDailyLimit", err)
	}
}

func TestProbabilityService_WhenCalled_ThenAsksForSevenDays(t *testing.T) {
	provider := &stubEnsembleProvider{resp: loadEnsembleFixture(t)}
	svc := NewProbabilityServiceWithProvider(provider, &stubForecastSource{}, slog.New(slog.DiscardHandler))
	if _, err := svc.GetProbabilities(types.ForecastPoint{TimeZone: "America/Denver"}); err != nil {
		t.Fatal(err)
	}
	if provider.days != 7 {
		t.Errorf("days = %d, want 7", provider.days)
	}
}

type stubForecastSource struct {
	forecast *Forecast
	err      error
	calls    int
}

func (s *stubForecastSource) GetForecast(types.ForecastPoint) (*Forecast, error) {
	s.calls++
	if s.forecast == nil && s.err == nil {
		return nil, errors.New("no forecast in this test")
	}
	return s.forecast, s.err
}

// forecastWithRatios is a forecast whose hours start at the given UTC times, each with its snow ratio.
func forecastWithRatios(ratios map[time.Time]float64) *Forecast {
	day := DailyForecast{}
	for start, r := range ratios {
		day.HourlyForecasts = append(day.HourlyForecasts, HourlyForecast{Start: start, SnowRatio: r})
	}
	return &Forecast{DailyForecasts: []DailyForecast{day}}
}

func TestProbabilityService_GivenTheForecastsRatios_ThenMembersAreConvertedByTimeBeforeTotalsAndChances(t *testing.T) {
	// One GFS member, 0.35 in an hour of Open-Meteo's 7:1 snow for the whole of 2026-12-25 in Denver
	// (8.4 in). The forecast's hours are in UTC and in another order: they match by time, not by index.
	denver := mustLoadLocation("America/Denver")
	ratios := map[time.Time]float64{}
	for i := 0; i < 24; i++ {
		ratios[time.Date(2026, 12, 25, i, 0, 0, 0, denver).UTC()] = 14
	}
	delete(ratios, time.Date(2026, 12, 25, 23, 0, 0, 0, denver).UTC()) // the last hour uses 12
	resp := ensembleResponse(24, map[string][]*float64{memberKey("snowfall", 0, openmeteo.EnsembleKeyGFS): constant(24, 0.35)})
	cached := *resp.Hourly.Columns[memberKey("snowfall", 0, openmeteo.EnsembleKeyGFS)][0]

	svc := NewProbabilityServiceWithProvider(&stubEnsembleProvider{resp: resp}, &stubForecastSource{forecast: forecastWithRatios(ratios)}, slog.New(slog.DiscardHandler))
	p, err := svc.GetProbabilities(types.ForecastPoint{TimeZone: "America/Denver"})
	if err != nil {
		t.Fatal(err)
	}
	m := modelByID(t, p, EnsembleGFS)
	if got := m.SnowTotal[0].Values[2]; !near(got, 0.7) {
		t.Errorf("hour 0 snow total = %v, want 0.7 at ratio 14", got)
	}
	want := 23*0.7 + 0.6
	if got := m.SnowTotal[23].Values[2]; !near(got, want) {
		t.Errorf("day snow total = %v, want %v", got, want)
	}
	if ch := m.Days[0].SnowAtLeast[2]; !near(ch.Probability, 1) {
		t.Errorf("chance of 12 inches = %+v, want 1: the day has %v in, not Open-Meteo's 8.4", ch, want)
	}
	if got := *resp.Hourly.Columns[memberKey("snowfall", 0, openmeteo.EnsembleKeyGFS)][0]; got != cached {
		t.Errorf("the cached ensemble answer changed: %v, was %v", got, cached)
	}
}

func TestProbabilityService_GivenTheForecastFails_ThenItStillAnswersWithRatio12(t *testing.T) {
	resp := ensembleResponse(24, map[string][]*float64{memberKey("snowfall", 0, openmeteo.EnsembleKeyGFS): constant(24, 0.35)})
	forecasts := &stubForecastSource{err: &openmeteo.DailyLimitError{}}
	svc := NewProbabilityServiceWithProvider(&stubEnsembleProvider{resp: resp}, forecasts, slog.New(slog.DiscardHandler))
	p, err := svc.GetProbabilities(types.ForecastPoint{TimeZone: "America/Denver"})
	if err != nil {
		t.Fatalf("err = %v, want an answer without the forecast", err)
	}
	if got, want := modelByID(t, p, EnsembleGFS).SnowTotal[23].Values[2], 24*0.35/7*12; !near(got, want) || forecasts.calls != 1 {
		t.Errorf("day snow total = %v, forecast calls = %d; want %v and 1", got, forecasts.calls, want)
	}
}

func TestProbabilityService_GivenTheEnsembleFails_ThenTheForecastIsNotAsked(t *testing.T) {
	forecasts := &stubForecastSource{}
	svc := NewProbabilityServiceWithProvider(&stubEnsembleProvider{err: errors.New("down")}, forecasts, slog.New(slog.DiscardHandler))
	if _, err := svc.GetProbabilities(types.ForecastPoint{TimeZone: "America/Denver"}); err == nil || forecasts.calls != 0 {
		t.Errorf("err = %v, forecast calls = %d; want an error and no forecast call", err, forecasts.calls)
	}
}
