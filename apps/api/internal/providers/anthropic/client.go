// Package anthropic calls Claude's Messages API over plain REST (MEDI-181, ADR-0075). It
// implements summary.Summarizer: one request per summary, no tools, a timeout, at most one
// retry, and caps on output tokens, prompt size and requests per UTC day. The day's requests are
// counted through a summary.CallCounter, kept in Firestore, so the cap holds across restarts and
// instances (MEDI-183, ADR-0079).
package anthropic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"medi/internal/providers/httpclient"
	"medi/internal/summary"
)

// BaseURL is Anthropic's API.
const BaseURL = "https://api.anthropic.com"

// MessagesPath is the Messages API.
const MessagesPath = "/v1/messages"

// APIVersion is the anthropic-version header every request sends.
const APIVersion = "2023-06-01"

// DefaultModel is used when MEDI_ANTHROPIC_MODEL is unset.
const DefaultModel = "claude-haiku-5-5"

// DefaultMaxTokens caps each answer's output tokens, thinking included, and so the cost of each
// summary, unless the request names its own (summary.Request.MaxTokens). An answer that names every aspect of a
// problem in two bands is about 1,000 tokens before any thinking, and one cut off at the cap gives no summary
// (ADR-0108).
const DefaultMaxTokens = 3072

// DefaultDailyCap caps the requests sent per UTC day. At the size caps below, and with the video summaries' own
// output limit for 24 of them, it is about $4.98 for a 30-day month on DefaultModel (ADR-0079, ADR-0982).
const DefaultDailyCap = 40

// MaxDailyCap is the most requests a client ever allows per UTC day, whatever Options.DailyCap says, so a
// wiring mistake can't lift the monthly spend bound. config refuses a higher MEDI_ANTHROPIC_DAILYCAP.
const MaxDailyCap = 40

// dayLayout names a UTC day for the CallCounter.
const dayLayout = "2006-01-02"

const (
	// effort keeps the model's thinking short: thinking is on by default and counts against
	// max_tokens, so more of it would cut summaries off.
	effort = "low"
	// requestTimeout bounds each try of a request for up to DefaultMaxTokens; see timeoutFor.
	requestTimeout = 30 * time.Second
	// retryDelay is the wait before the one retry.
	retryDelay = 2 * time.Second
	// maxResponseBytes caps an answer; a 5,120-token summary is a few KB.
	maxResponseBytes = 1 << 20
)

// Options sets up a Client.
type Options struct {
	// APIKey is MEDI_ANTHROPIC_APIKEY. Empty means not configured: Summarize makes no request.
	APIKey string
	// Model is MEDI_ANTHROPIC_MODEL; empty means DefaultModel.
	Model string
	// MaxTokens caps output tokens; 0 means DefaultMaxTokens.
	MaxTokens int
	// DailyCap is MEDI_ANTHROPIC_DAILYCAP: the requests allowed per UTC day, retries included; 0
	// means DefaultDailyCap, and anything above MaxDailyCap means MaxDailyCap.
	DailyCap int
	// Counter counts the day's requests in shared storage. Nil means not configured: Summarize
	// makes no request.
	Counter summary.CallCounter
	// NoRetry sends one request a summary, with no second try, for a caller that can't wait.
	NoRetry bool
	// UserAgent is MEDI_APP_USERAGENT.
	UserAgent string
	// BaseURL is the API's base URL; empty means BaseURL. Tests point it at a local server.
	BaseURL string
}

// Client is a summary.Summarizer backed by Claude.
type Client struct {
	httpClient *http.Client
	apiKey     string
	model      string
	maxTokens  int
	baseURL    string
	retryDelay time.Duration
	noRetry    bool
	dailyCap   int
	counter    summary.CallCounter
	now        func() time.Time
	logger     *slog.Logger
}

var _ summary.Summarizer = (*Client)(nil)

// NewClient returns a Client. It never fails: without an API key or a Counter it reports not
// configured.
func NewClient(logger *slog.Logger, opts Options) *Client {
	hc := httpclient.New(opts.UserAgent)
	hc.Timeout = requestTimeout
	c := &Client{
		httpClient: hc,
		apiKey:     strings.TrimSpace(opts.APIKey),
		model:      strings.TrimSpace(opts.Model),
		maxTokens:  opts.MaxTokens,
		baseURL:    strings.TrimRight(opts.BaseURL, "/"),
		retryDelay: retryDelay,
		noRetry:    opts.NoRetry,
		dailyCap:   opts.DailyCap,
		counter:    opts.Counter,
		now:        time.Now,
		logger:     logger.With("component", "anthropic-client"),
	}
	if c.model == "" {
		c.model = DefaultModel
	}
	if c.maxTokens <= 0 {
		c.maxTokens = DefaultMaxTokens
	}
	if c.baseURL == "" {
		c.baseURL = BaseURL
	}
	if c.dailyCap <= 0 {
		c.dailyCap = DefaultDailyCap
	}
	c.dailyCap = min(c.dailyCap, MaxDailyCap)
	return c
}

// Configured reports whether the client has an API key and a call counter.
func (c *Client) Configured() bool { return c.apiKey != "" && c.counter != nil }

// DailyCap returns the requests the client allows per UTC day, after the default and the MaxDailyCap limit.
func (c *Client) DailyCap() int { return c.dailyCap }

// Model returns the model each request names.
func (c *Client) Model() string { return c.model }

// Summarize sends one Messages API request, retrying once on a network error, a timeout, a 429
// or a 5xx, unless Options.NoRetry is set. Every try counts against the daily cap; past it, or for a prompt over summary.MaxPromptBytes, it
// sends nothing and returns summary.ErrLimitReached. When the count can't be read it sends nothing
// and returns summary.ErrUnavailable. A refusal or a max_tokens stop returns the token counts with
// summary.ErrNoSummary, and the second also what was written, in Partial.
func (c *Client) Summarize(ctx context.Context, req summary.Request) (summary.Result, error) {
	if !c.Configured() {
		return summary.Result{}, summary.ErrNotConfigured
	}
	if size := len(req.System) + len(req.Prompt); size > summary.MaxPromptBytes {
		c.logger.Warn("Claude request not made: prompt too large", "bytes", size, "max_bytes", summary.MaxPromptBytes)
		return summary.Result{}, fmt.Errorf("%w: prompt is %d bytes, over %d", summary.ErrLimitReached, size, summary.MaxPromptBytes)
	}
	message := c.newRequest(req)
	body, err := json.Marshal(message)
	if err != nil {
		return summary.Result{}, fmt.Errorf("anthropic: encode request: %w", err)
	}

	timeout := timeoutFor(message.MaxTokens)
	resp, retry, err := c.try(ctx, body, timeout)
	if retry && !c.noRetry {
		c.logger.Warn("Claude request failed, retrying once", "error", err)
		select {
		case <-ctx.Done():
			return summary.Result{}, fmt.Errorf("%w: %v", summary.ErrUnavailable, ctx.Err())
		case <-time.After(c.retryDelay):
		}
		resp, _, err = c.try(ctx, body, timeout)
	}
	if err != nil {
		return summary.Result{}, err
	}
	if resp.StopReason == stopCutOff {
		c.logger.Warn("Claude's answer was cut off at its output limit", "max_tokens", message.MaxTokens, "model", c.model)
	}
	return mapResponse(resp)
}

func (c *Client) newRequest(req summary.Request) messagesRequest {
	// Tools is left out on purpose: the model gets no tools (ADR-0075, R1).
	out := messagesRequest{
		Model:        c.model,
		MaxTokens:    c.maxTokens,
		System:       req.System,
		Messages:     []message{{Role: "user", Content: req.Prompt}},
		OutputConfig: outputConfig{Effort: effort},
	}
	if req.MaxTokens > 0 {
		out.MaxTokens = req.MaxTokens
	}
	if len(req.Schema) > 0 {
		out.OutputConfig.Format = &outputFormat{Type: "json_schema", Schema: req.Schema}
	}
	return out
}

// timeoutFor bounds one try: requestTimeout, or longer in proportion for an answer that may pass DefaultMaxTokens.
func timeoutFor(maxTokens int) time.Duration {
	return max(requestTimeout, requestTimeout*time.Duration(maxTokens)/DefaultMaxTokens)
}

// LongestRequest is the longest Summarize waits for Claude over an answer of up to maxTokens: a try, the wait and
// the one retry. A caller with a deadline allows more than this, or the retry is counted and then cut off.
func LongestRequest(maxTokens int) time.Duration {
	return 2*timeoutFor(maxTokens) + retryDelay
}

// try makes one request, if the daily cap allows it. retry reports whether a second try may help.
// A finished request logs the model, its tokens and the day's count.
func (c *Client) try(ctx context.Context, body []byte, timeout time.Duration) (resp *messagesResponse, retry bool, err error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+MessagesPath, bytes.NewReader(body))
	if err != nil {
		return nil, false, fmt.Errorf("anthropic: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", c.apiKey)
	httpReq.Header.Set("anthropic-version", APIVersion)

	count, err := c.take(ctx)
	if err != nil {
		return nil, false, err
	}
	httpClient := *c.httpClient
	httpClient.Timeout = timeout
	httpResp, err := httpClient.Do(httpReq)
	if err != nil {
		// The error names the URL only; the key is in a header, never in the URL.
		return nil, ctx.Err() == nil, fmt.Errorf("%w: %v", summary.ErrUnavailable, err)
	}
	defer func() { _ = httpResp.Body.Close() }()

	if httpResp.StatusCode != http.StatusOK {
		// A body that can't be read only loses the reason; the status still counts.
		answer, _ := io.ReadAll(io.LimitReader(httpResp.Body, maxResponseBytes))
		c.logger.Warn("Claude answered with an error", "status", httpResp.StatusCode, "reason", refusalReason(answer), "model", c.model, "calls_today", count)
		retry = httpResp.StatusCode == http.StatusTooManyRequests || httpResp.StatusCode >= 500
		return nil, retry, fmt.Errorf("%w: status %d", summary.ErrUnavailable, httpResp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(httpResp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, ctx.Err() == nil, fmt.Errorf("%w: read answer: %v", summary.ErrUnavailable, err)
	}
	if len(data) > maxResponseBytes {
		return nil, false, fmt.Errorf("%w: answer over %d bytes", summary.ErrUnavailable, maxResponseBytes)
	}
	var out messagesResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, false, fmt.Errorf("%w: decode answer: %v", summary.ErrUnavailable, err)
	}
	c.logger.Info("Claude call", "model", c.model, "input_tokens", out.Usage.InputTokens,
		"output_tokens", out.Usage.OutputTokens, "stop_reason", out.StopReason,
		"calls_today", count, "daily_cap", c.dailyCap)
	return &out, false, nil
}

// knownErrorTypes are the error types the Messages API documents.
var knownErrorTypes = map[string]bool{
	"invalid_request_error": true, "authentication_error": true, "billing_error": true,
	"permission_error": true, "not_found_error": true, "conflict_error": true, "request_too_large": true,
	"rate_limit_error": true, "api_error": true, "timeout_error": true, "overloaded_error": true,
}

// refusalReason says why Claude refused a request, for the log. It is built only from fixed text: the
// answer's own message is the provider's text, so it is never logged. An answer it doesn't know is
// "unknown".
func refusalReason(answer []byte) string {
	var body struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(answer, &body); err != nil || !knownErrorTypes[body.Error.Type] {
		return "unknown"
	}
	if strings.Contains(strings.ToLower(body.Error.Message), "credit balance is too low") {
		return body.Error.Type + ": the Claude account has no credit left"
	}
	return body.Error.Type
}

// take records one request against today's count (UTC) and returns the count with it. Past the
// cap it returns summary.ErrLimitReached; when the count can't be read or written,
// summary.ErrUnavailable. Either way no request may be sent.
func (c *Client) take(ctx context.Context) (int, error) {
	now := c.now().UTC()
	count, err := c.counter.Take(ctx, now.Format(dayLayout), c.dailyCap)
	switch {
	case errors.Is(err, summary.ErrLimitReached):
		c.logger.Warn("Claude request not made: daily limit reached", "calls_today", count, "daily_cap", c.dailyCap)
		next := now.Truncate(24*time.Hour).AddDate(0, 0, 1)
		return 0, fmt.Errorf("%w: daily limit reached: %d requests sent today; starts again at %s",
			summary.ErrLimitReached, count, next.Format(time.RFC3339))
	case err != nil:
		c.logger.Error("Claude request not made: the daily call count could not be read", "error", err)
		return 0, fmt.Errorf("%w: %w: %v", summary.ErrUnavailable, summary.ErrNoCallCount, err)
	}
	return count, nil
}

// stopCutOff is the stop reason of an answer that reached its output limit.
const stopCutOff = "max_tokens"

// mapResponse turns an answer into a Result. Only end_turn and stop_sequence are a finished
// summary; refusal, max_tokens or any other stop is summary.ErrNoSummary.
func mapResponse(resp *messagesResponse) (summary.Result, error) {
	result := summary.Result{InputTokens: resp.Usage.InputTokens, OutputTokens: resp.Usage.OutputTokens}
	var text strings.Builder
	for _, block := range resp.Content {
		if block.Type == "text" {
			text.WriteString(block.Text)
		}
	}
	answer := strings.TrimSpace(text.String())
	switch resp.StopReason {
	case "end_turn", "stop_sequence":
		result.Text = answer
	case stopCutOff:
		result.Partial = answer
		return result, fmt.Errorf("%w: the answer was cut off at its output limit", summary.ErrNoSummary)
	default:
		return result, fmt.Errorf("%w: stop reason %q", summary.ErrNoSummary, resp.StopReason)
	}
	if result.Text == "" {
		return result, errors.Join(summary.ErrNoSummary, errors.New("answer has no text"))
	}
	return result, nil
}
