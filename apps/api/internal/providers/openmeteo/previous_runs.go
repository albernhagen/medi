package openmeteo

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Open-Meteo's Previous Runs API keeps what each model forecast for an hour 1, 2, 3 or more days before it
// (MEDI-345, ADR-0160). Docs: https://open-meteo.com/en/docs/previous-runs-api
// Sample request: https://previous-runs-api.open-meteo.com/v1/forecast?latitude=39.05&longitude=-108.07&elevation=3048&hourly=precipitation_previous_day1,precipitation_previous_day2,precipitation_previous_day3&models=gfs_seamless,ecmwf_ifs&start_date=2026-10-29&end_date=2026-12-30&timezone=GMT&precipitation_unit=inch
const basePreviousRunsURL = "https://previous-runs-api.open-meteo.com/v1/forecast"

// PreviousRunsDaysAhead are the days-ahead values asked for: precipitation_previous_day1 to _day3.
var PreviousRunsDaysAhead = []int{1, 2, 3}

// BackfillDaysAhead are the days-ahead values the one-off history backfill asks for (MEDI-356, ADR-0182):
// precipitation_previous_day1 to _day6, the short-lead days a water factor is learned from.
var BackfillDaysAhead = []int{1, 2, 3, 4, 5, 6}

// maxPreviousRunsDays bounds one request's span, so a caller can't ask for a costly range.
const maxPreviousRunsDays = 70

// PreviousRunsModels returns the models asked for: the forecast's models, in the page's order.
func PreviousRunsModels() []string {
	return append([]string(nil), modelVars...)
}

// PreviousRunsRequestCost is the weighted call count of one previous runs request spanning days days:
// 3 variables × 8 models, so 2.4 × days / 14; 10.6 for 62 days.
func PreviousRunsRequestCost(days int) float64 {
	return RequestCost(len(PreviousRunsDaysAhead), len(modelVars), days)
}

// BackfillRequestCost is the weighted call count of one backfill request spanning days days: 6 variables
// × 8 models, so 4.8 × days / 14; 21.3 for 62 days.
func BackfillRequestCost(days int) float64 {
	return RequestCost(len(BackfillDaysAhead), len(modelVars), days)
}

// PreviousRuns is one previous runs answer: hourly precipitation, in inches, by model and days ahead. A nil
// value is an hour Open-Meteo has no value for.
type PreviousRuns struct {
	// Times are the hours, in UTC.
	Times []time.Time
	// Values[model][daysAhead] has one entry per time, or none when the model sent no column.
	Values map[string]map[int][]*float64
}

// GetPreviousRuns fetches hourly precipitation from the previous runs of every model in PreviousRunsModels,
// for UTC days startDate to endDate (YYYY-MM-DD, both included), at the point and elevation, for
// PreviousRunsDaysAhead. It spends nothing: wrap it in a BudgetedPreviousRunsClient.
func (c *Client) GetPreviousRuns(latitude, longitude, elevationMeters float64, startDate, endDate string) (*PreviousRuns, error) {
	return c.getPreviousRuns(latitude, longitude, elevationMeters, startDate, endDate, PreviousRunsDaysAhead)
}

// GetBackfillRuns is GetPreviousRuns for BackfillDaysAhead, the one-off history backfill's request
// (MEDI-356, ADR-0182). It spends nothing: wrap it in a BudgetedBackfillRunsClient.
func (c *Client) GetBackfillRuns(latitude, longitude, elevationMeters float64, startDate, endDate string) (*PreviousRuns, error) {
	return c.getPreviousRuns(latitude, longitude, elevationMeters, startDate, endDate, BackfillDaysAhead)
}

func (c *Client) getPreviousRuns(latitude, longitude, elevationMeters float64, startDate, endDate string, daysAhead []int) (*PreviousRuns, error) {
	days, err := spanDays(startDate, endDate)
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(c.previousRunsURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse previous runs URL: %w", err)
	}
	q := u.Query()
	q.Set("latitude", fmt.Sprintf("%f", latitude))
	q.Set("longitude", fmt.Sprintf("%f", longitude))
	q.Set("elevation", fmt.Sprintf("%f", elevationMeters))
	q.Set("hourly", strings.Join(previousRunsVars(daysAhead), ","))
	q.Set("models", strings.Join(modelVars, ","))
	q.Set("start_date", startDate)
	q.Set("end_date", endDate)
	q.Set("timezone", "GMT")
	q.Set("timeformat", "iso8601")
	q.Set("precipitation_unit", "inch")
	u.RawQuery = q.Encode()
	c.logger.Debug("fetching previous runs", "url", u.String())
	body, err := c.fetch(u.String(), RequestCost(len(daysAhead), len(modelVars), days))
	if err != nil {
		return nil, err
	}
	return decodePreviousRuns(body, daysAhead)
}

// spanDays returns how many days startDate to endDate covers, both included, or an error for a bad range.
func spanDays(startDate, endDate string) (int, error) {
	start, err := time.Parse(time.DateOnly, startDate)
	if err != nil {
		return 0, fmt.Errorf("bad start date %q: %w", startDate, err)
	}
	end, err := time.Parse(time.DateOnly, endDate)
	if err != nil {
		return 0, fmt.Errorf("bad end date %q: %w", endDate, err)
	}
	days := int(end.Sub(start).Hours()/24) + 1
	if days < 1 || days > maxPreviousRunsDays {
		return 0, fmt.Errorf("previous runs span must be 1 to %d days, got %d", maxPreviousRunsDays, days)
	}
	return days, nil
}

func previousRunsVars(daysAhead []int) []string {
	vars := make([]string, len(daysAhead))
	for i, d := range daysAhead {
		vars[i] = "precipitation_previous_day" + strconv.Itoa(d)
	}
	return vars
}

// decodePreviousRuns reads the hourly columns, named like precipitation_previous_day1_gfs_seamless. A
// column whose length is not the time column's is dropped, as if the model sent none.
func decodePreviousRuns(body []byte, daysAhead []int) (*PreviousRuns, error) {
	var raw struct {
		Hourly map[string]json.RawMessage `json:"hourly"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("failed to decode previous runs: %w", err)
	}
	var times []string
	if t, ok := raw.Hourly["time"]; ok {
		if err := json.Unmarshal(t, &times); err != nil {
			return nil, fmt.Errorf("failed to decode previous runs times: %w", err)
		}
	}
	out := &PreviousRuns{Times: make([]time.Time, len(times)), Values: map[string]map[int][]*float64{}}
	for i, s := range times {
		ts, err := time.Parse("2006-01-02T15:04", s)
		if err != nil {
			return nil, fmt.Errorf("bad previous runs time %q: %w", s, err)
		}
		out.Times[i] = ts
	}
	for _, model := range modelVars {
		for _, d := range daysAhead {
			col, ok := raw.Hourly["precipitation_previous_day"+strconv.Itoa(d)+"_"+model]
			if !ok {
				continue
			}
			var values []*float64
			if err := json.Unmarshal(col, &values); err != nil || len(values) != len(times) {
				continue
			}
			if out.Values[model] == nil {
				out.Values[model] = map[int][]*float64{}
			}
			out.Values[model][d] = values
		}
	}
	return out, nil
}

// PreviousRunsFetcher is the call BudgetedPreviousRunsClient wraps. *Client implements it.
type PreviousRunsFetcher interface {
	GetPreviousRuns(latitude, longitude, elevationMeters float64, startDate, endDate string) (*PreviousRuns, error)
}

// BudgetedPreviousRunsClient spends PreviousRunsRequestCost from a DailyBudget before every call, like
// BudgetedElevationClient: no call when the budget is used up, Open-Meteo's daily-limit 429 stops every
// caller of the budget until midnight UTC, and its minute or hour 429 stops these calls for as long.
type BudgetedPreviousRunsClient struct {
	next PreviousRunsFetcher
	gate *previousRunsGate
}

// NewBudgetedPreviousRunsClient wraps next. budget should be a Share of the one shared budget.
func NewBudgetedPreviousRunsClient(next PreviousRunsFetcher, budget *DailyBudget) *BudgetedPreviousRunsClient {
	return &BudgetedPreviousRunsClient{next: next, gate: &previousRunsGate{budget: budget, now: time.Now}}
}

// GetPreviousRuns returns next's answer, or an error without a call when the budget is used up.
func (c *BudgetedPreviousRunsClient) GetPreviousRuns(latitude, longitude, elevationMeters float64, startDate, endDate string) (*PreviousRuns, error) {
	return c.gate.call(startDate, endDate, PreviousRunsRequestCost, func() (*PreviousRuns, error) {
		return c.next.GetPreviousRuns(latitude, longitude, elevationMeters, startDate, endDate)
	})
}

// BackfillRunsFetcher is the call BudgetedBackfillRunsClient wraps. *Client implements it.
type BackfillRunsFetcher interface {
	GetBackfillRuns(latitude, longitude, elevationMeters float64, startDate, endDate string) (*PreviousRuns, error)
}

// BudgetedBackfillRunsClient spends BackfillRequestCost from a DailyBudget before every backfill call, by
// the same rules as BudgetedPreviousRunsClient (MEDI-356).
type BudgetedBackfillRunsClient struct {
	next BackfillRunsFetcher
	gate *previousRunsGate
}

// NewBudgetedBackfillRunsClient wraps next. budget should be a Share of the one shared budget, so the
// backfill can never use up what the forecasts need.
func NewBudgetedBackfillRunsClient(next BackfillRunsFetcher, budget *DailyBudget) *BudgetedBackfillRunsClient {
	return &BudgetedBackfillRunsClient{next: next, gate: &previousRunsGate{budget: budget, now: time.Now}}
}

// GetBackfillRuns returns next's answer, or an error without a call when the budget is used up.
func (c *BudgetedBackfillRunsClient) GetBackfillRuns(latitude, longitude, elevationMeters float64, startDate, endDate string) (*PreviousRuns, error) {
	return c.gate.call(startDate, endDate, BackfillRequestCost, func() (*PreviousRuns, error) {
		return c.next.GetBackfillRuns(latitude, longitude, elevationMeters, startDate, endDate)
	})
}

// previousRunsGate spends a request's cost before the call and keeps Open-Meteo's minute or hour pause.
type previousRunsGate struct {
	budget *DailyBudget
	now    func() time.Time

	mu     sync.Mutex
	paused pause
}

func (g *previousRunsGate) call(startDate, endDate string, cost func(days int) float64, next func() (*PreviousRuns, error)) (*PreviousRuns, error) {
	days, err := spanDays(startDate, endDate)
	if err != nil {
		return nil, err
	}
	g.mu.Lock()
	paused := g.paused
	g.mu.Unlock()
	if g.now().Before(paused.until) {
		return nil, paused.err
	}
	if err := g.budget.Spend(cost(days)); err != nil {
		return nil, err
	}
	got, err := next()
	if errors.Is(err, ErrUpstreamDailyLimit) {
		return nil, g.budget.Refused()
	}
	if p, ok := rateLimitPause(g.now(), err); ok {
		g.mu.Lock()
		g.paused = p
		g.mu.Unlock()
	}
	return got, err
}
