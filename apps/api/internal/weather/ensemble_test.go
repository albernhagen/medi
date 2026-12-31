package weather

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/providers/openmeteo"
	"medi/internal/types"
)

// ensembleFixtures are the recorded answers to each ensemble request, by request name.
var ensembleFixtures = map[string]string{
	openmeteo.EnsembleWithGusts.Name:    "testdata/openmeteo_ensemble_response.json",
	openmeteo.EnsembleWithoutGusts.Name: "testdata/openmeteo_ensemble_without_gusts_response.json",
}

func loadEnsembleAnswer(t *testing.T, request openmeteo.EnsembleRequest) *openmeteo.EnsembleAPIResponse {
	t.Helper()
	raw, err := os.ReadFile(ensembleFixtures[request.Name])
	if err != nil {
		t.Fatal(err)
	}
	var resp openmeteo.EnsembleAPIResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	return &resp
}

// loadEnsembleFixture is both recorded answers merged, as the service merges them.
func loadEnsembleFixture(t *testing.T) *openmeteo.EnsembleAPIResponse {
	t.Helper()
	return mergeEnsembles([]*openmeteo.EnsembleAPIResponse{
		loadEnsembleAnswer(t, openmeteo.EnsembleWithGusts),
		loadEnsembleAnswer(t, openmeteo.EnsembleWithoutGusts),
	})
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
	return computeProbabilities(types.ForecastPoint{}, resp, singleModels{snowRatios: ratios}, nil)
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestComputeProbabilities_GivenFixture_WhenComputed_ThenEveryModelHasFivePercentilesWithMemberCounts(t *testing.T) {
	p, err := computeAtSevenToOne(t, loadEnsembleFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Models) != 5 {
		t.Fatalf("models = %d, want GFS, ECMWF, GEM, ECMWF AI and GFS AI", len(p.Models))
	}
	// The AI ensembles in the fixture are made by hand with the control run and 2 members each.
	wantMembers := map[string]int{EnsembleGFS: 31, EnsembleECMWF: 51, EnsembleGEM: 21, EnsembleECMWFAI: 3, EnsembleGFSAI: 3}
	wantKinds := []ModelKind{ModelKindConventional, ModelKindConventional, ModelKindConventional, ModelKindAI, ModelKindAI}
	for i, m := range p.Models {
		if m.Model != EnsembleModels[i].ID || m.Kind != wantKinds[i] {
			t.Errorf("model %d = %s (%s), want %s (%s)", i, m.Model, m.Kind, EnsembleModels[i].ID, wantKinds[i])
		}
	}
	if p.Combined.Kind != "" {
		t.Errorf("combined kind = %q, want none: it mixes both kinds", p.Combined.Kind)
	}
	for id, want := range wantMembers {
		m := modelByID(t, p, id)
		if m.Members != want {
			t.Errorf("%s members = %d, want %d", id, m.Members, want)
		}
		last := len(p.Hours) - 1
		for name, s := range map[string]Spread{"snow total": m.SnowTotal[last], "precipitation total": m.PrecipitationTotal[last]} {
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
	if p.Combined.Members != 109 {
		t.Errorf("combined members = %d, want 109", p.Combined.Members)
	}
	// GEM and the AI ensembles send no gusts: their gusts are left out, never counted as 0.
	for _, id := range []string{EnsembleGEM, EnsembleECMWFAI, EnsembleGFSAI} {
		m := modelByID(t, p, id)
		if s := m.Gust[0]; s.Members != 0 || s.Values != nil {
			t.Errorf("%s gust = %+v, want no value", id, s)
		}
		if ch := m.Days[0].GustAtLeast[0]; ch.Members != 0 {
			t.Errorf("%s gust chance = %+v, want none", id, ch)
		}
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
		if ch.Members != 109 || ch.Probability < 0 || ch.Probability > 1 {
			t.Errorf("day 2 snow chance = %+v, want 0 to 1 from 109 members", ch)
		}
	}
	for _, ch := range day.GustAtLeast {
		if ch.Members != 82 {
			t.Errorf("day 2 gust chance members = %d, want 82: GFS and ECMWF only", ch.Members)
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

func TestComputeProbabilities_GivenMembersDayTotals_ThenEachDayHasTheirSnowfallPercentiles(t *testing.T) {
	// Five GFS members snow 0 to 4 inches on day 1, each in its own hour, so every hour's median is 0. The
	// day's range comes from the members' day totals: p10 0, p50 2, p90 4.
	gfs := openmeteo.EnsembleKeyGFS
	columns := map[string][]*float64{}
	for n := 0; n < 5; n++ {
		snow := constant(48, 0)
		v := float64(n)
		snow[n] = &v
		columns[memberKey("snowfall", n, gfs)] = snow
	}
	// One ECMWF member snows 1 inch an hour on day 2 only.
	ecmwf := constant(48, 0)
	for i := 24; i < 48; i++ {
		v := 1.0
		ecmwf[i] = &v
	}
	columns[memberKey("snowfall", 0, openmeteo.EnsembleKeyECMWF)] = ecmwf
	p, err := computeAtSevenToOne(t, ensembleResponse(48, columns))
	if err != nil {
		t.Fatal(err)
	}
	day := modelByID(t, p, EnsembleGFS).Days[0].Snowfall
	if day.Members != 5 || len(day.Values) != 5 {
		t.Fatalf("GFS day 1 snowfall = %+v, want 5 percentiles from 5 members", day)
	}
	for i, want := range map[int]float64{0: 0, 2: 2, 4: 4} {
		if !near(day.Values[i], want) {
			t.Errorf("GFS day 1 p%v = %v, want %v", Percentiles[i], day.Values[i], want)
		}
	}
	if got := modelByID(t, p, EnsembleECMWF).Days[1].Snowfall; got.Members != 1 || !near(got.Values[2], 24) {
		t.Errorf("ECMWF day 2 snowfall = %+v, want 24 from 1 member", got)
	}
	// Combined weighs each model equally: half its weight on GFS's 0s, half on ECMWF's 24.
	combined := p.Combined.Days[1].Snowfall
	if combined.Members != 6 || !near(combined.Values[0], 0) || !near(combined.Values[4], 24) {
		t.Errorf("combined day 2 snowfall = %+v, want p10 0 and p90 24 from 6 members", combined)
	}
}

func TestComputeProbabilities_GivenAModelThatStopsAfterDay1_ThenItsDay2SnowfallHasNoMembersAndTheOthersAnswer(t *testing.T) {
	// GFS has 2 full days; ECMWF has values for day 1 only, then nulls, like a run that ends sooner.
	ecmwf := make([]*float64, 48)
	copy(ecmwf, constant(24, 0.5))
	columns := map[string][]*float64{
		memberKey("snowfall", 0, openmeteo.EnsembleKeyGFS):   constant(48, 0.25),
		memberKey("snowfall", 0, openmeteo.EnsembleKeyECMWF): ecmwf,
	}
	p, err := computeAtSevenToOne(t, ensembleResponse(48, columns))
	if err != nil {
		t.Fatal(err)
	}
	if got := modelByID(t, p, EnsembleECMWF).Days[1].Snowfall; got.Members != 0 || got.Values != nil {
		t.Errorf("ECMWF day 2 snowfall = %+v, want no value and 0 members", got)
	}
	if got := modelByID(t, p, EnsembleGFS).Days[1].Snowfall; got.Members != 1 || !near(got.Values[2], 6) {
		t.Errorf("GFS day 2 snowfall = %+v, want 6 from 1 member", got)
	}
	if got := p.Combined.Days[1].Snowfall; got.Members != 1 || !near(got.Values[2], 6) {
		t.Errorf("combined day 2 snowfall = %+v, want GFS's 6 from 1 member", got)
	}
	if got := p.Combined.Days[0].Snowfall; got.Members != 2 {
		t.Errorf("combined day 1 snowfall members = %d, want 2", got.Members)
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

// stubEnsembleProvider answers each request with answers[request.Name] or errs[request.Name], else resp
// and err. It records each request's name and days.
type stubEnsembleProvider struct {
	resp    *openmeteo.EnsembleAPIResponse
	err     error
	answers map[string]*openmeteo.EnsembleAPIResponse
	errs    map[string]error

	mu         sync.Mutex
	days       []int
	requests   []string
	elevations []float64
}

func (s *stubEnsembleProvider) GetEnsemble(request openmeteo.EnsembleRequest, latitude, longitude, elevationMeters float64, forecastDays int, timezone string) (*openmeteo.EnsembleAPIResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.days = append(s.days, forecastDays)
	s.requests = append(s.requests, request.Name)
	s.elevations = append(s.elevations, elevationMeters)
	if err, ok := s.errs[request.Name]; ok {
		return nil, err
	}
	if resp, ok := s.answers[request.Name]; ok {
		return resp, nil
	}
	return s.resp, s.err
}

func TestProbabilityService_GivenDailyLimit_WhenCalled_ThenTheErrorIsTheDailyLimit(t *testing.T) {
	svc := NewProbabilityServiceWithProvider(&stubEnsembleProvider{err: &openmeteo.DailyLimitError{}}, &stubForecastSource{}, nil, slog.New(slog.DiscardHandler))
	_, err := svc.GetProbabilities(types.ForecastPoint{TimeZone: "America/Denver"})
	if !errors.Is(err, openmeteo.ErrDailyLimit) {
		t.Errorf("err = %v, want ErrDailyLimit", err)
	}
}

func TestProbabilityService_WhenCalled_ThenMakesBothRequestsFor14Days(t *testing.T) {
	provider := &stubEnsembleProvider{answers: map[string]*openmeteo.EnsembleAPIResponse{
		openmeteo.EnsembleWithGusts.Name:    loadEnsembleAnswer(t, openmeteo.EnsembleWithGusts),
		openmeteo.EnsembleWithoutGusts.Name: loadEnsembleAnswer(t, openmeteo.EnsembleWithoutGusts),
	}}
	svc := NewProbabilityServiceWithProvider(provider, &stubForecastSource{}, nil, slog.New(slog.DiscardHandler))
	p, err := svc.GetProbabilities(types.ForecastPoint{TimeZone: "America/Denver"})
	if err != nil {
		t.Fatal(err)
	}
	if len(provider.requests) != 2 || fmt.Sprint(provider.days) != "[14 14]" {
		t.Errorf("requests = %v for days %v, want both requests for 14 days", provider.requests, provider.days)
	}
	if len(p.Models) != 5 || p.Combined.Members != 109 {
		t.Errorf("models = %d, combined members = %d; want 5 and 109", len(p.Models), p.Combined.Members)
	}
}

func TestProbabilityService_GivenOneRequestFailsOrIsRefused_ThenAnswersWithTheOthersModels(t *testing.T) {
	cases := []struct {
		name   string
		failed openmeteo.EnsembleRequest
		err    error
		want   []string
	}{
		{"without gusts refused", openmeteo.EnsembleWithoutGusts, &openmeteo.DailyLimitError{}, []string{EnsembleGFS, EnsembleECMWF}},
		{"with gusts failed", openmeteo.EnsembleWithGusts, errors.New("down"), []string{EnsembleGEM, EnsembleECMWFAI, EnsembleGFSAI}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			provider := &stubEnsembleProvider{
				answers: map[string]*openmeteo.EnsembleAPIResponse{
					openmeteo.EnsembleWithGusts.Name:    loadEnsembleAnswer(t, openmeteo.EnsembleWithGusts),
					openmeteo.EnsembleWithoutGusts.Name: loadEnsembleAnswer(t, openmeteo.EnsembleWithoutGusts),
				},
				errs: map[string]error{tc.failed.Name: tc.err},
			}
			svc := NewProbabilityServiceWithProvider(provider, &stubForecastSource{}, nil, slog.New(slog.DiscardHandler))
			p, err := svc.GetProbabilities(types.ForecastPoint{TimeZone: "America/Denver"})
			if err != nil {
				t.Fatalf("err = %v, want the other request's models", err)
			}
			var got []string
			members := 0
			for _, m := range p.Models {
				got = append(got, m.Model)
				members += m.Members
			}
			if fmt.Sprint(got) != fmt.Sprint(tc.want) || p.Combined.Members != members {
				t.Errorf("models = %v, combined members = %d; want %v and %d", got, p.Combined.Members, tc.want, members)
			}
		})
	}
}

func TestProbabilityService_GivenBothRequestsFail_ThenTheDailyLimitOnlyWhenBothWereRefused(t *testing.T) {
	limit := &openmeteo.DailyLimitError{}
	cases := []struct {
		name      string
		errs      map[string]error
		wantLimit bool
	}{
		{"both refused", map[string]error{openmeteo.EnsembleWithGusts.Name: limit, openmeteo.EnsembleWithoutGusts.Name: limit}, true},
		{"one refused, one failed", map[string]error{openmeteo.EnsembleWithGusts.Name: limit, openmeteo.EnsembleWithoutGusts.Name: errors.New("down")}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := NewProbabilityServiceWithProvider(&stubEnsembleProvider{errs: tc.errs}, &stubForecastSource{}, nil, slog.New(slog.DiscardHandler))
			_, err := svc.GetProbabilities(types.ForecastPoint{TimeZone: "America/Denver"})
			if err == nil || errors.Is(err, openmeteo.ErrDailyLimit) != tc.wantLimit {
				t.Errorf("err = %v, want an error that is the daily limit: %v", err, tc.wantLimit)
			}
		})
	}
}

func TestProbabilityService_GivenFullAnswersFor14Days_ThenEveryHourHasASpreadAndEveryDayAChance(t *testing.T) {
	// 14 local days from midnight on 2026-12-25 in Denver, which has no clock change then: 336 hours.
	const hours = 14 * 24
	withGusts := ensembleResponse(hours, map[string][]*float64{
		memberKey("snowfall", 0, openmeteo.EnsembleKeyGFS):       constant(hours, 0.1),
		memberKey("wind_gusts_10m", 0, openmeteo.EnsembleKeyGFS): constant(hours, 40),
		memberKey("snowfall", 0, openmeteo.EnsembleKeyECMWF):     constant(hours, 0.2),
	})
	withoutGusts := ensembleResponse(hours, map[string][]*float64{
		memberKey("snowfall", 0, openmeteo.EnsembleKeyGEM):     constant(hours, 0.1),
		memberKey("snowfall", 0, openmeteo.EnsembleKeyECMWFAI): constant(hours, 0.3),
		memberKey("snowfall", 0, openmeteo.EnsembleKeyGFSAI):   constant(hours, 0.4),
	})
	provider := &stubEnsembleProvider{answers: map[string]*openmeteo.EnsembleAPIResponse{
		openmeteo.EnsembleWithGusts.Name:    withGusts,
		openmeteo.EnsembleWithoutGusts.Name: withoutGusts,
	}}
	svc := NewProbabilityServiceWithProvider(provider, &stubForecastSource{}, nil, slog.New(slog.DiscardHandler))
	p, err := svc.GetProbabilities(types.ForecastPoint{TimeZone: "America/Denver"})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Hours) != hours || len(p.Days) != 14 || len(p.Models) != 5 {
		t.Fatalf("hours = %d, days = %d, models = %d; want %d, 14 and 5", len(p.Hours), len(p.Days), len(p.Models), hours)
	}
	for i := range p.Hours {
		if p.Combined.SnowTotal[i].Members != 5 {
			t.Fatalf("hour %d snow total members = %d, want 5", i, p.Combined.SnowTotal[i].Members)
		}
	}
	for d := range p.Days {
		if ch := p.Combined.Days[d].SnowAtLeast[0]; ch.Members != 5 {
			t.Errorf("day %d snow chance = %+v, want 5 members", d+1, ch)
		}
		if r := p.Combined.Days[d].Snowfall; r.Members != 5 || len(r.Values) != 5 {
			t.Errorf("day %d snowfall = %+v, want percentiles from 5 members", d+1, r)
		}
		// Only GFS sends gusts: the chance is GFS's alone, 1, not diluted by the 4 models without them.
		if ch := p.Combined.Days[d].GustAtLeast[0]; ch.Members != 1 || !near(ch.Probability, 1) {
			t.Errorf("day %d gust chance = %+v, want 1 from 1 member", d+1, ch)
		}
	}
}

func TestMergeEnsembles_GivenAnAnswerThatEndsEarlier_ThenItsColumnsLineUpByTimeOnTheLongerList(t *testing.T) {
	long := ensembleResponse(4, map[string][]*float64{"snowfall_ncep_gefs_seamless": values(1, 2, 3, 4)})
	short := ensembleResponse(4, nil)
	short.Hourly.Time = []string{long.Hourly.Time[0], long.Hourly.Time[1]}
	short.Hourly.Columns = map[string][]*float64{"snowfall_gem_global_ensemble": values(20, 30)}
	long.FetchedAt = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	short.FetchedAt = time.Date(2026, 12, 25, 11, 0, 0, 0, time.UTC)

	merged := mergeEnsembles([]*openmeteo.EnsembleAPIResponse{short, long})

	if len(merged.Hourly.Time) != 4 || !merged.FetchedAt.Equal(short.FetchedAt) {
		t.Fatalf("times = %v, fetched %v; want the 4 hours and the older answer's time", merged.Hourly.Time, merged.FetchedAt)
	}
	gem := merged.Hourly.Columns["snowfall_gem_global_ensemble"]
	if *gem[0] != 20 || *gem[1] != 30 || gem[2] != nil || gem[3] != nil {
		t.Errorf("GEM column = %v, want 20, 30, then no value", gem)
	}
	if len(short.Hourly.Columns["snowfall_gem_global_ensemble"]) != 2 {
		t.Error("the cached answer changed")
	}
}

func TestMergeEnsembles_GivenAnOlderAnswerThatStartsADayEarlier_ThenTotalsStartAtTheNewerAnswersFirstHour(t *testing.T) {
	// A stale answer from the day before starts 24 hours earlier than a fresh one of the same length.
	stale := ensembleResponse(48, map[string][]*float64{memberKey("snowfall", 0, openmeteo.EnsembleKeyGEM): constant(48, 0.7)})
	fresh := ensembleResponse(48, map[string][]*float64{memberKey("snowfall", 0, openmeteo.EnsembleKeyGFS): constant(48, 0.7)})
	fresh.Hourly.Time = append(append([]string{}, stale.Hourly.Time[24:]...), ensembleResponse(72, nil).Hourly.Time[48:]...)

	p, err := computeAtSevenToOne(t, mergeEnsembles([]*openmeteo.EnsembleAPIResponse{stale, fresh}))
	if err != nil {
		t.Fatal(err)
	}
	if p.Hours[0].Day() != 26 || len(p.Models) != 2 {
		t.Fatalf("first hour = %v, models = %d; want the 26th and both models", p.Hours[0], len(p.Models))
	}
	gem := modelByID(t, p, EnsembleGEM)
	if !near(gem.SnowTotal[23].Values[2], 24*0.7) || gem.SnowTotal[24].Members != 0 {
		t.Errorf("GEM totals = %v at hour 23, %d members at hour 24; want 16.8 from the 26th, then none past its run",
			gem.SnowTotal[23].Values, gem.SnowTotal[24].Members)
	}
	if ch := gem.Days[1].SnowAtLeast[0]; ch.Members != 0 {
		t.Errorf("GEM chance on the 27th = %+v, want none: its answer ends on the 26th", ch)
	}
}

type stubForecastSource struct {
	forecast *Forecast
	err      error
	calls    int
	// atElevation is what GetForecastAtElevation answers; gotFeet is the elevation it was asked for.
	atElevation *Forecast
	gotFeet     float64
}

func (s *stubForecastSource) GetForecastAtElevation(_ types.ForecastPoint, feet float64) (*Forecast, error) {
	s.calls++
	s.gotFeet = feet
	if s.atElevation == nil {
		return nil, errors.New("no forecast at another elevation in this test")
	}
	return s.atElevation, nil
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

	svc := NewProbabilityServiceWithProvider(&stubEnsembleProvider{resp: resp}, &stubForecastSource{forecast: forecastWithRatios(ratios)}, nil, slog.New(slog.DiscardHandler))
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
	svc := NewProbabilityServiceWithProvider(&stubEnsembleProvider{resp: resp}, forecasts, nil, slog.New(slog.DiscardHandler))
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
	svc := NewProbabilityServiceWithProvider(&stubEnsembleProvider{err: errors.New("down")}, forecasts, nil, slog.New(slog.DiscardHandler))
	if _, err := svc.GetProbabilities(types.ForecastPoint{TimeZone: "America/Denver"}); err == nil || forecasts.calls != 0 {
		t.Errorf("err = %v, forecast calls = %d; want an error and no forecast call", err, forecasts.calls)
	}
}

// forecastAt is a forecast whose hours start at the given UTC times, each with one model's temperature in
// °F and the snow ratio for it.
func forecastAt(starts []time.Time, fahrenheit float64) *Forecast {
	day := DailyForecast{}
	for _, start := range starts {
		day.HourlyForecasts = append(day.HourlyForecasts, HourlyForecast{
			Start:       start,
			SnowRatio:   temperatureSnowRatio(fahrenheit),
			Temperature: ModelValues[types.Temperature]{ModelGfsSeamless: types.NewTemperatureFromFahrenheit(fahrenheit)},
		})
	}
	return &Forecast{DailyForecasts: []DailyForecast{day}}
}

func TestProbabilityService_GivenARainMemberAtThePass_When1500FeetUp_ThenItsWaterIsSnowWithNoNewCall(t *testing.T) {
	// One GFS member, 0.1 in of water an hour as rain (no snowfall) for 24 hours at the 11,018 ft pass.
	// The forecast worked out 1,500 ft up is 27.65°F every hour: all snow there.
	denver := mustLoadLocation("America/Denver")
	var starts []time.Time
	for i := 0; i < 24; i++ {
		starts = append(starts, time.Date(2026, 12, 25, i, 0, 0, 0, denver).UTC())
	}
	up := 33 + TemperatureShiftF(11018, 12518)
	resp := ensembleResponse(24, map[string][]*float64{
		memberKey("snowfall", 0, openmeteo.EnsembleKeyGFS):      constant(24, 0),
		memberKey("precipitation", 0, openmeteo.EnsembleKeyGFS): constant(24, 0.1),
	})
	provider := &stubEnsembleProvider{resp: resp}
	forecasts := &stubForecastSource{atElevation: forecastAt(starts, up)}
	svc := NewProbabilityServiceWithProvider(provider, forecasts, nil, slog.New(slog.DiscardHandler))
	point := types.ForecastPoint{TimeZone: "America/Denver", Elevation: types.NewElevationFromFeet(11018)}

	p, err := svc.GetProbabilitiesAtElevation(point, 12518)
	if err != nil {
		t.Fatal(err)
	}
	m := modelByID(t, p, EnsembleGFS)
	want := 24 * 0.1 * temperatureSnowRatio(up)
	if got := m.SnowTotal[23].Values[2]; !near(got, want) {
		t.Errorf("day snow total = %v, want %v: the water is snow 1,500 ft up", got, want)
	}
	if got := m.PrecipitationTotal[23].Values[2]; !near(got, 2.4) {
		t.Errorf("water total = %v, want 2.4 unchanged", got)
	}
	if forecasts.gotFeet != 12518 {
		t.Errorf("forecast asked at %v ft, want 12518", forecasts.gotFeet)
	}
	if len(provider.requests) != 2 {
		t.Errorf("ensemble requests = %v, want the same two as at the pass", provider.requests)
	}
	for _, e := range provider.elevations {
		if e != point.Elevation.Meters {
			t.Errorf("ensemble asked at %v m, want only the pass's own %v m", e, point.Elevation.Meters)
		}
	}
	if p.Derived == nil || p.Derived.FromFeet != 11018 || p.ForecastPoint.Elevation.Feet != 12518 {
		t.Errorf("derived = %+v at %v ft, want from 11018 at 12518", p.Derived, p.ForecastPoint.Elevation.Feet)
	}
	if got := *resp.Hourly.Columns[memberKey("snowfall", 0, openmeteo.EnsembleKeyGFS)][0]; got != 0 {
		t.Errorf("the cached ensemble answer changed: %v", got)
	}
}

func TestProbabilityService_GivenAnElevationOutOfRange_ThenErrElevationOutOfRangeAndNoCall(t *testing.T) {
	provider := &stubEnsembleProvider{}
	svc := NewProbabilityServiceWithProvider(provider, &stubForecastSource{}, nil, slog.New(slog.DiscardHandler))
	point := types.ForecastPoint{TimeZone: "America/Denver", Elevation: types.NewElevationFromFeet(11018)}
	if _, err := svc.GetProbabilitiesAtElevation(point, 18000); !errors.Is(err, ErrElevationOutOfRange) {
		t.Errorf("err = %v, want ErrElevationOutOfRange", err)
	}
	if len(provider.requests) != 0 {
		t.Errorf("requests = %v, want none", provider.requests)
	}
}

func TestProbabilityService_GivenNoForecastAtTheOtherElevation_ThenFails(t *testing.T) {
	resp := ensembleResponse(24, map[string][]*float64{memberKey("snowfall", 0, openmeteo.EnsembleKeyGFS): constant(24, 0.35)})
	svc := NewProbabilityServiceWithProvider(&stubEnsembleProvider{resp: resp}, &stubForecastSource{}, nil, slog.New(slog.DiscardHandler))
	point := types.ForecastPoint{TimeZone: "America/Denver", Elevation: types.NewElevationFromFeet(11018)}
	if _, err := svc.GetProbabilitiesAtElevation(point, 12518); err == nil {
		t.Error("err = nil, want a failure: without the forecast up high the chances can't be moved")
	}
}

// adjustedEnsembles is one day with one member of every ensemble, each with 0.1 in an hour of Open-Meteo's
// 7:1 snowfall and the water behind it: 2.4 in of snow at ratio 7.
func adjustedEnsembles() *openmeteo.EnsembleAPIResponse {
	columns := map[string][]*float64{}
	for _, key := range ensembleKeys {
		columns[memberKey("snowfall", 0, key)] = constant(24, 0.1)
		columns[memberKey("precipitation", 0, key)] = constant(24, 0.1/OpenMeteoSnowRatio)
	}
	return ensembleResponse(24, columns)
}

func sevenToOneForecast() *Forecast {
	denver := mustLoadLocation("America/Denver")
	ratios := map[time.Time]float64{}
	for i := 0; i < 24; i++ {
		ratios[time.Date(2026, 12, 25, i, 0, 0, 0, denver)] = OpenMeteoSnowRatio
	}
	return forecastWithRatios(ratios)
}

func adjustedProbabilities(t *testing.T, resp *openmeteo.EnsembleAPIResponse, fits StationFits) *Probabilities {
	t.Helper()
	provider, forecasts := &stubEnsembleProvider{resp: resp}, &stubForecastSource{forecast: sevenToOneForecast()}
	svc := NewProbabilityServiceWithProvider(provider, forecasts, fits, slog.New(slog.DiscardHandler))
	p, err := svc.GetProbabilities(types.ForecastPoint{TimeZone: "America/Denver"})
	if err != nil {
		t.Fatal(err)
	}
	// A fit is read from storage: it adds no Open-Meteo call.
	if len(provider.requests) != 2 || forecasts.calls != 1 {
		t.Errorf("ensemble requests = %v, forecast calls = %d; want two and one", provider.requests, forecasts.calls)
	}
	return p
}

func TestProbabilityService_GivenAStationFit_ThenEachEnsemblesWaterIsScaledByItsParentModelsFactor(t *testing.T) {
	resp := adjustedEnsembles()
	water := *resp.Hourly.Columns[memberKey("precipitation", 0, openmeteo.EnsembleKeyGFS)][0]
	fits := &fakeStationFits{found: true, fit: goodFit(map[string]float64{
		ModelGfsSeamless: 2.6, ModelEcmwIfs: 5.2, ModelGemSeamless: 1.5,
		ModelEcmwfAifs025Single: 2, ModelNcepAigfs025: 3,
	})}

	p := adjustedProbabilities(t, resp, fits)

	for id, factor := range map[string]float64{EnsembleGFS: 2.6, EnsembleECMWF: 5.2, EnsembleGEM: 1.5, EnsembleECMWFAI: 2, EnsembleGFSAI: 3} {
		m := modelByID(t, p, id)
		day := m.Days[0]
		if m.Factor != factor || !near(day.AdjustedSnowfall.Values[2], 2.4*factor) || !near(day.Snowfall.Values[2], 2.4) {
			t.Errorf("%s factor %v, snowfall raw %v adjusted %v; want %v, 2.4 and %v", id, m.Factor, day.Snowfall.Values, day.AdjustedSnowfall.Values, factor, 2.4*factor)
		}
		// The adjusted running totals come from the same scaled members, so at the end of the day they agree
		// with the day's adjusted snowfall.
		if !near(m.AdjustedSnowTotal[23].Values[2], 2.4*factor) || !near(m.AdjustedPrecipitationTotal[23].Values[2], 2.4/OpenMeteoSnowRatio*factor) || m.AdjustedSnowTotal[23].Members != 1 {
			t.Errorf("%s adjusted hourly totals = %+v and %+v, want the raw ones times %v", id, m.AdjustedSnowTotal[23], m.AdjustedPrecipitationTotal[23], factor)
		}
		// The raw hourly totals stay beside them.
		if !near(m.SnowTotal[23].Values[2], 2.4) || !near(m.PrecipitationTotal[23].Values[2], 2.4/OpenMeteoSnowRatio) {
			t.Errorf("%s hourly totals = %v and %v, want the raw ones", id, m.SnowTotal[23].Values, m.PrecipitationTotal[23].Values)
		}
		// 6 in is reached by 2.6 (6.24), 5.2 (12.48) and 3 (7.2); 12 in only by 5.2.
		for k, th := range SnowThresholdsInches {
			want := 0.0
			if 2.4*factor >= th {
				want = 1
			}
			if got := day.AdjustedSnowAtLeast[k]; got.Probability != want || got.Members != 1 {
				t.Errorf("%s adjusted chance of %v in = %+v, want %v", id, th, got, want)
			}
		}
		if day.SnowAtLeast[1].Probability != 0 {
			t.Errorf("%s raw chance of 6 in = %+v, want 0", id, day.SnowAtLeast[1])
		}
	}
	combined := p.Combined.Days[0]
	if !near(combined.SnowAtLeast[1].Probability, 0) || !near(combined.AdjustedSnowAtLeast[1].Probability, 0.6) || !near(combined.AdjustedSnowAtLeast[2].Probability, 0.2) {
		t.Errorf("combined chances: raw %+v, adjusted %+v; want 0, then 0.6 of 6 in and 0.2 of 12 in", combined.SnowAtLeast, combined.AdjustedSnowAtLeast)
	}
	// Five members of equal weight at 2.4 in times 1.5, 2, 2.6, 3 and 5.2: the middle one is 2.6's.
	if got := p.Combined.AdjustedSnowTotal[23]; got.Members != 5 || !near(got.Values[0], 2.4*1.5) || !near(got.Values[2], 2.4*2.6) || !near(got.Values[4], 2.4*5.2) {
		t.Errorf("combined adjusted snow total = %+v, want 3.6, a median of 6.24 and 12.48 from 5 members", got)
	}
	a := p.Adjustment
	if a.Status != AdjustmentApplied || a.Reason != "" || a.StationName != "Red Mountain Pass" || a.From != "2026-10-31" || a.To != "2026-12-29" || len(a.ModelsWithoutFactor) != 0 {
		t.Errorf("adjustment = %+v", a)
	}
	if fits.calls != 1 {
		t.Errorf("fit reads = %d, want 1", fits.calls)
	}
	if got := *resp.Hourly.Columns[memberKey("precipitation", 0, openmeteo.EnsembleKeyGFS)][0]; got != water {
		t.Errorf("the cached ensemble answer changed: %v, was %v", got, water)
	}
}

func TestProbabilityService_GivenNoUsableFactor_ThenTheAdjustedNumbersEqualTheRawOnes(t *testing.T) {
	cases := map[string]struct {
		fits   StationFits
		status AdjustmentStatus
		reason string
	}{
		"no store":        {nil, AdjustmentNoFit, ReasonChancesNoFit},
		"no fit":          {&fakeStationFits{}, AdjustmentNoFit, ReasonChancesNoFit},
		"unusable factor": {&fakeStationFits{found: true, fit: goodFit(map[string]float64{ModelGfsSeamless: -1})}, AdjustmentNoFactor, ReasonChancesNoFactor},
		"read fails":      {&fakeStationFits{err: errors.New("down")}, AdjustmentUnavailable, ReasonChancesUnavailable},
		"invalid fit":     {&fakeStationFits{found: true, fit: StationFit{Factors: map[string]float64{ModelGfsSeamless: 2}}}, AdjustmentUnavailable, ReasonChancesUnavailable},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			p := adjustedProbabilities(t, adjustedEnsembles(), tc.fits)
			if p.Adjustment.Status != tc.status || p.Adjustment.Reason != tc.reason {
				t.Errorf("adjustment = %+v, want %s", p.Adjustment, tc.status)
			}
			for _, m := range append(p.Models, p.Combined) {
				day := m.Days[0]
				if m.Factor != 0 || !reflect.DeepEqual(day.AdjustedSnowfall, day.Snowfall) || !reflect.DeepEqual(day.AdjustedSnowAtLeast, day.SnowAtLeast) {
					t.Errorf("%s adjusted = %+v %+v, want the raw %+v %+v", m.Model, day.AdjustedSnowfall, day.AdjustedSnowAtLeast, day.Snowfall, day.SnowAtLeast)
				}
				if m.AdjustedSnowTotal != nil || m.AdjustedPrecipitationTotal != nil {
					t.Errorf("%s has adjusted running totals, want none without a factor", m.Model)
				}
			}
		})
	}
}

func TestProbabilityService_GivenAFitForSomeModels_ThenTheOtherEnsemblesCountAsTheyAre(t *testing.T) {
	p := adjustedProbabilities(t, adjustedEnsembles(), &fakeStationFits{found: true, fit: goodFit(map[string]float64{ModelGfsSeamless: 3})})

	if m := modelByID(t, p, EnsembleGEM); m.Factor != 0 || !near(m.Days[0].AdjustedSnowfall.Values[2], 2.4) {
		t.Errorf("GEM factor %v, adjusted %v; want none and the raw 2.4", m.Factor, m.Days[0].AdjustedSnowfall.Values)
	}
	if got := p.Combined.Days[0].AdjustedSnowAtLeast[1]; !near(got.Probability, 0.2) {
		t.Errorf("combined adjusted chance of 6 in = %+v, want 0.2: only GFS reaches it", got)
	}
	if m := modelByID(t, p, EnsembleGEM); m.AdjustedSnowTotal != nil || m.AdjustedPrecipitationTotal != nil {
		t.Errorf("GEM has adjusted running totals, want none: it has no factor")
	}
	// Four members stay at 2.4 in and only GFS's is 7.2.
	if got := p.Combined.AdjustedSnowTotal[23]; got.Members != 5 || !near(got.Values[2], 2.4) || !near(got.Values[4], 7.2) {
		t.Errorf("combined adjusted snow total = %+v, want a median of 2.4 and a highest of 7.2", got)
	}
	want := []string{EnsembleECMWFAI, EnsembleECMWF, EnsembleGEM, EnsembleGFSAI}
	if a := p.Adjustment; a.Status != AdjustmentApplied || a.Reason != ReasonEnsembleWithNoFactor || !reflect.DeepEqual(a.ModelsWithoutFactor, want) {
		t.Errorf("adjustment = %+v, want adjusted without %v", a, want)
	}
}

func TestProbabilityService_GivenAStationFit_WhenAtAnotherElevation_ThenTheMovedSnowIsScaledWithNoExtraCall(t *testing.T) {
	// The rain member of the pass test below: all snow 1,500 ft up.
	denver := mustLoadLocation("America/Denver")
	var starts []time.Time
	for i := 0; i < 24; i++ {
		starts = append(starts, time.Date(2026, 12, 25, i, 0, 0, 0, denver).UTC())
	}
	provider := &stubEnsembleProvider{resp: ensembleResponse(24, map[string][]*float64{
		memberKey("snowfall", 0, openmeteo.EnsembleKeyGFS):      constant(24, 0),
		memberKey("precipitation", 0, openmeteo.EnsembleKeyGFS): constant(24, 0.01),
	})}
	forecasts := &stubForecastSource{atElevation: forecastAt(starts, 33+TemperatureShiftF(11018, 12518))}
	fits := &fakeStationFits{found: true, fit: goodFit(map[string]float64{ModelGfsSeamless: 2})}
	svc := NewProbabilityServiceWithProvider(provider, forecasts, fits, slog.New(slog.DiscardHandler))

	p, err := svc.GetProbabilitiesAtElevation(types.ForecastPoint{TimeZone: "America/Denver", Elevation: types.NewElevationFromFeet(11018)}, 12518)
	if err != nil {
		t.Fatal(err)
	}
	m := modelByID(t, p, EnsembleGFS)
	day := m.Days[0]
	if raw, adjusted := day.Snowfall.Values[2], day.AdjustedSnowfall.Values[2]; raw <= 0 || !near(adjusted, 2*raw) {
		t.Errorf("day snowfall raw %v, adjusted %v; want twice the raw", raw, adjusted)
	}
	if raw, adjusted := m.SnowTotal[23].Values[2], m.AdjustedSnowTotal[23].Values[2]; raw <= 0 || !near(adjusted, 2*raw) {
		t.Errorf("snow total raw %v, adjusted %v; want twice the raw", raw, adjusted)
	}
	if len(provider.requests) != 2 || forecasts.calls != 1 {
		t.Errorf("ensemble requests = %v, forecast calls = %d; want two and one", provider.requests, forecasts.calls)
	}
}

func TestProbabilityService_GivenAStationFit_ThenGustsAndTheRawBandsAreWhatTheyAreWithoutOne(t *testing.T) {
	resp := adjustedEnsembles()
	resp.Hourly.Columns[memberKey("wind_gusts_10m", 0, openmeteo.EnsembleKeyGFS)] = constant(24, 40)
	raw := adjustedProbabilities(t, resp, nil)
	fit := adjustedProbabilities(t, resp, &fakeStationFits{found: true, fit: goodFit(map[string]float64{ModelGfsSeamless: 3})})

	for _, id := range []string{EnsembleGFS, EnsembleAll} {
		before, after := raw.Combined, fit.Combined
		if id != EnsembleAll {
			before, after = modelByID(t, raw, id), modelByID(t, fit, id)
		}
		if after.Gust[0].Members != 1 || !near(after.Gust[0].Values[2], 40) || !reflect.DeepEqual(after.Gust, before.Gust) || !reflect.DeepEqual(after.Days[0].GustAtLeast, before.Days[0].GustAtLeast) {
			t.Errorf("%s gusts with a fit = %+v, without %+v; want the same 40 mph", id, after.Gust[0], before.Gust[0])
		}
		if !reflect.DeepEqual(after.SnowTotal, before.SnowTotal) || !reflect.DeepEqual(after.PrecipitationTotal, before.PrecipitationTotal) {
			t.Errorf("%s raw bands changed with a fit", id)
		}
	}
}

// Open-Meteo's GFS ensemble sends some members' snowfall a little below 0 (MEDI-618). The file is the
// shape of such an answer, read as a saved answer is: raw.
func TestComputeProbabilities_GivenMembersWithSmallNegativeSnowfall_ThenItCountsAsZero(t *testing.T) {
	raw, err := os.ReadFile("testdata/openmeteo_ensemble_negative_snowfall_response.json")
	if err != nil {
		t.Fatal(err)
	}
	var resp openmeteo.EnsembleAPIResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}

	p, err := computeAtSevenToOne(t, &resp)
	if err != nil {
		t.Fatal(err)
	}

	for _, m := range []ModelProbabilities{modelByID(t, p, EnsembleGFS), p.Combined} {
		for i, s := range m.SnowTotal {
			if s.Values[0] < 0 {
				t.Errorf("%s hour %d snow total = %v, want none below 0", m.Model, i, s.Values)
			}
		}
		day := m.Days[0].Snowfall.Values
		if day[0] != 0 || !near(day[len(day)-1], 0.7) {
			t.Errorf("%s day snowfall = %v, want 0 to 0.7", m.Model, day)
		}
		last := m.SnowTotal[len(m.SnowTotal)-1].Values
		if !near(last[len(last)-1], 0.7) {
			t.Errorf("%s highest snow total = %v, want 0.7: a negative hour takes nothing away", m.Model, last)
		}
	}
	if got := *resp.Hourly.Columns["snowfall_ncep_gefs_seamless"][0]; got != -0.01 {
		t.Errorf("the answer's snowfall changed to %v", got)
	}
}

func TestDailyEnsembles_UsesTheForecastsSnowRatiosAndGivesTheDaysWater(t *testing.T) {
	ensemble := ensembleResponse(30, map[string][]*float64{
		memberKey(openmeteo.EnsemblePrecipitation, 0, openmeteo.EnsembleKeyGFS): constant(30, 0.1),
		memberKey(openmeteo.EnsembleSnowfall, 0, openmeteo.EnsembleKeyGFS):      constant(30, 0.7),
	})
	forecast := &openmeteo.ForecastAPIResponse{Timezone: ensemble.Timezone}
	forecast.Hourly.Time = ensemble.Hourly.Time
	forecast.Hourly.Temperature2MGfsSeamless = constant(30, 20) // 15 to 1
	p, err := DailyEnsembles(ensemble, forecast)
	if err != nil {
		t.Fatal(err)
	}
	day := modelByID(t, p, EnsembleGFS).Days[0]
	if day.Water.Members != 1 || !near(day.Water.Values[2], 2.4) || !near(day.Snowfall.Values[2], 36) {
		t.Errorf("day 0 = %+v, want 2.4 inches of water and 36 of snow", day)
	}
	// The second day has 6 of its hours.
	if partial := modelByID(t, p, EnsembleGFS).Days[1]; partial.Water.Members != 0 {
		t.Errorf("day 1 water = %+v, want none", partial.Water)
	}
}

// temperatureEnsembles is a day of snow from GFS (two members) and GEM (one), and of temperature from GFS and
// ECMWF (one member, no snow or water): GEM sends none.
func temperatureEnsembles() *openmeteo.EnsembleAPIResponse {
	return ensembleResponse(24, map[string][]*float64{
		memberKey(openmeteo.EnsembleSnowfall, 0, openmeteo.EnsembleKeyGFS):      constant(24, 0.1),
		memberKey(openmeteo.EnsembleSnowfall, 1, openmeteo.EnsembleKeyGFS):      constant(24, 0.3),
		memberKey(openmeteo.EnsembleSnowfall, 0, openmeteo.EnsembleKeyGEM):      constant(24, 0.2),
		memberKey(openmeteo.EnsembleTemperature, 0, openmeteo.EnsembleKeyGFS):   constant(24, 10),
		memberKey(openmeteo.EnsembleTemperature, 1, openmeteo.EnsembleKeyGFS):   constant(24, 20),
		memberKey(openmeteo.EnsembleTemperature, 0, openmeteo.EnsembleKeyECMWF): constant(24, 40),
	})
}

func TestComputeProbabilities_GivenMemberTemperatures_ThenEachModelAndAllHaveTheirPercentiles(t *testing.T) {
	p, err := computeAtSevenToOne(t, temperatureEnsembles())
	if err != nil {
		t.Fatal(err)
	}
	gfs := modelByID(t, p, EnsembleGFS).Temperature
	if len(gfs) != 24 || gfs[5].Members != 2 || !reflect.DeepEqual(gfs[5].Values, []float64{10, 10, 15, 20, 20}) {
		t.Errorf("GFS temperature = %+v, want 10, 10, 15, 20, 20 from 2 members", gfs)
	}
	// ECMWF's one member weighs as much as GFS's two: positions 0.125, 0.375 and 0.75 for 10, 20 and 40.
	want := []float64{10, 15, 20 + 20*(0.5-0.375)/0.375, 40, 40}
	all := p.Combined.Temperature[5]
	for i, v := range all.Values {
		if !near(v, want[i]) {
			t.Errorf("All temperature = %v, want %v", all.Values, want)
			break
		}
	}
	if all.Members != 3 {
		t.Errorf("All members = %d, want 3: GEM sends no temperature", all.Members)
	}
	if gem := modelByID(t, p, EnsembleGEM).Temperature[5]; gem.Members != 0 || gem.Values != nil {
		t.Errorf("GEM temperature = %+v, want no value, never 0", gem)
	}
}

func TestComputeProbabilities_GivenMemberTemperatures_ThenTheSnowAndChancesAreWhatTheyAreWithoutThem(t *testing.T) {
	with := temperatureEnsembles()
	without := temperatureEnsembles()
	for key := range without.Hourly.Columns {
		if strings.HasPrefix(key, openmeteo.EnsembleTemperature) {
			delete(without.Hourly.Columns, key)
		}
	}
	a, err := computeAtSevenToOne(t, with)
	if err != nil {
		t.Fatal(err)
	}
	b, err := computeAtSevenToOne(t, without)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a.Combined.SnowTotal, b.Combined.SnowTotal) || !reflect.DeepEqual(a.Combined.Days, b.Combined.Days) {
		t.Errorf("snow totals or days changed: %+v, were %+v", a.Combined.Days, b.Combined.Days)
	}
}

func TestProbabilityService_GivenMemberTemperatures_WhenAtAnotherElevation_ThenTheyMoveWithTheForecastsLapseAndNoNewCall(t *testing.T) {
	resp := temperatureEnsembles()
	provider := &stubEnsembleProvider{resp: resp}
	forecast := sevenToOneForecast()
	svc := NewProbabilityServiceWithProvider(provider, &stubForecastSource{forecast: forecast, atElevation: forecast}, nil, slog.New(slog.DiscardHandler))
	point := types.ForecastPoint{TimeZone: "America/Denver", Elevation: types.NewElevationFromFeet(11018)}
	own, err := svc.GetProbabilities(point)
	if err != nil {
		t.Fatal(err)
	}
	up, err := svc.GetProbabilitiesAtElevation(point, 12518)
	if err != nil {
		t.Fatal(err)
	}
	// 1,500 ft up at 0.65°C per 100 m.
	const colder = -5.34924
	for _, id := range []string{EnsembleGFS, EnsembleECMWF} {
		for j, v := range modelByID(t, up, id).Temperature[7].Values {
			if was := modelByID(t, own, id).Temperature[7].Values[j]; math.Abs(v-was-colder) > 1e-6 {
				t.Errorf("%s %v°F moved to %v, want %v lower", id, was, v, -colder)
			}
		}
	}
	for j, v := range up.Combined.Temperature[7].Values {
		if was := own.Combined.Temperature[7].Values[j]; math.Abs(v-was-colder) > 1e-6 {
			t.Errorf("All: %v°F moved to %v, want %v lower", was, v, -colder)
		}
	}
	if gem := modelByID(t, up, EnsembleGEM).Temperature[7]; gem.Members != 0 {
		t.Errorf("GEM temperature = %+v, want none up high either", gem)
	}
	for _, e := range provider.elevations {
		if e != point.Elevation.Meters {
			t.Errorf("ensemble asked at %v m, want only the place's own %v m", e, point.Elevation.Meters)
		}
	}
	if got := *resp.Hourly.Columns[memberKey(openmeteo.EnsembleTemperature, 0, openmeteo.EnsembleKeyGFS)][7]; got != 10 {
		t.Errorf("the cached ensemble answer changed: %v", got)
	}
}
