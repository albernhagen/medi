package openmeteo

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"sync"
	"time"
)

// API Docs: https://open-meteo.com/en/docs/elevation-api
// Sample request: https://api.open-meteo.com/v1/elevation?latitude=39.11539&longitude=-107.6584
// It answers {"elevation":[3145.0]}, in metres, from a 90 m grid.
const baseElevationURL = "https://api.open-meteo.com/v1/elevation"

// ElevationTimeout bounds one elevation request. The call comes after USGS has already used up to 8 seconds,
// and the forecast still has to be fetched inside the web page's 20.
const ElevationTimeout = 4 * time.Second

// ElevationRequestCost is the weighted call count of one GetElevation request: one value, one day.
var ElevationRequestCost = RequestCost(1, 1, 1)

// elevationAPIResponse is the body of an elevation answer. A failed request has Error and Reason instead.
type elevationAPIResponse struct {
	Elevation []float64 `json:"elevation"`
	Error     bool      `json:"error"`
	Reason    string    `json:"reason"`
}

// GetElevation returns the point's elevation in metres from Open-Meteo's 90 m elevation model. A
// daily-limit 429 wraps ErrUpstreamDailyLimit. It spends nothing: wrap it in a BudgetedElevationClient.
func (c *Client) GetElevation(latitude, longitude float64) (float64, error) {
	u, err := url.Parse(c.elevationURL)
	if err != nil {
		return 0, fmt.Errorf("failed to parse elevation URL: %w", err)
	}
	q := u.Query()
	q.Set("latitude", fmt.Sprintf("%f", latitude))
	q.Set("longitude", fmt.Sprintf("%f", longitude))
	u.RawQuery = q.Encode()

	c.logger.Debug("fetching elevation", "url", u.String())
	body, _, err := fetchWith(c.elevationHTTPClient, u.String())
	if err != nil {
		return 0, err
	}
	var resp elevationAPIResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, fmt.Errorf("failed to decode elevation response: %w", err)
	}
	if resp.Error {
		return 0, fmt.Errorf("open-meteo elevation error: %s", resp.Reason)
	}
	if len(resp.Elevation) != 1 || math.IsNaN(resp.Elevation[0]) || math.IsInf(resp.Elevation[0], 0) {
		return 0, fmt.Errorf("open-meteo returned %d elevation values, want 1", len(resp.Elevation))
	}
	return resp.Elevation[0], nil
}

// ElevationFetcher is the elevation call BudgetedElevationClient wraps. *Client implements it.
type ElevationFetcher interface {
	GetElevation(latitude, longitude float64) (float64, error)
}

// BudgetedElevationClient spends ElevationRequestCost from the shared DailyBudget before every elevation
// call, so elevation lookups and forecasts draw on the same daily limit (ADR-0048). When the budget is used
// up it makes no call and returns a *DailyLimitError. Open-Meteo's daily-limit 429 stops every caller of
// the budget until midnight UTC. Its minute or hour 429 stops elevation calls for as long as it stops the
// forecast's (rateLimitPause), so calls that can't succeed don't spend the budget.
type BudgetedElevationClient struct {
	next   ElevationFetcher
	budget *DailyBudget
	now    func() time.Time

	mu     sync.Mutex
	paused pause
}

// NewBudgetedElevationClient wraps next. budget is the one shared with every other Open-Meteo caller.
func NewBudgetedElevationClient(next ElevationFetcher, budget *DailyBudget) *BudgetedElevationClient {
	return &BudgetedElevationClient{next: next, budget: budget, now: time.Now}
}

// GetElevation returns the point's elevation in metres, or an error without a call when the budget is used up.
func (c *BudgetedElevationClient) GetElevation(latitude, longitude float64) (float64, error) {
	if err := c.pausedErr(); err != nil {
		return 0, err
	}
	if err := c.budget.Spend(ElevationRequestCost); err != nil {
		return 0, err
	}
	meters, err := c.next.GetElevation(latitude, longitude)
	if errors.Is(err, ErrUpstreamDailyLimit) {
		return 0, c.budget.Refused()
	}
	if p, ok := rateLimitPause(c.now(), err); ok {
		c.mu.Lock()
		c.paused = p
		c.mu.Unlock()
	}
	return meters, err
}

// pausedErr returns the last minute or hour 429 while it still stops calls, else nil.
func (c *BudgetedElevationClient) pausedErr() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.now().Before(c.paused.until) {
		return c.paused.err
	}
	return nil
}
