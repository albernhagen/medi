// Package anthropic calls Claude's Messages API over plain REST (MEDI-181, ADR-0075). It
// implements summary.Summarizer: one request per summary, no tools, a timeout, at most one
// retry, and caps on output tokens, prompt size and requests per UTC day.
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

// DefaultMaxTokens caps each answer's output tokens, and so the cost of each summary.
const DefaultMaxTokens = 1024

// DefaultDailyRequests caps the requests sent per UTC day. At the size caps below it is about $3 a
// month on DefaultModel (ADR-0075).
const DefaultDailyRequests = 40

const (
	// effort keeps the model's thinking short: thinking is on by default and counts against
	// max_tokens, so more of it would cut summaries off.
	effort = "low"
	// maxPromptBytes caps System plus Prompt, and so the input tokens of each request.
	maxPromptBytes = 64 << 10
	// requestTimeout bounds each try.
	requestTimeout = 30 * time.Second
	// retryDelay is the wait before the one retry.
	retryDelay = 2 * time.Second
	// maxResponseBytes caps an answer; a 1,024-token summary is a few KB.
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
	// DailyRequests caps the requests sent per UTC day, retries included; 0 means
	// DefaultDailyRequests.
	DailyRequests int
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
	budget     *dailyBudget
	logger     *slog.Logger
}

var _ summary.Summarizer = (*Client)(nil)

// NewClient returns a Client. It never fails: without an API key it reports not configured.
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
	dailyRequests := opts.DailyRequests
	if dailyRequests <= 0 {
		dailyRequests = DefaultDailyRequests
	}
	c.budget = &dailyBudget{limit: dailyRequests, now: time.Now}
	return c
}

// Configured reports whether the client has an API key.
func (c *Client) Configured() bool { return c.apiKey != "" }

// Model returns the model each request names.
func (c *Client) Model() string { return c.model }

// Summarize sends one Messages API request, retrying once on a network error, a timeout, a 429
// or a 5xx. Every try counts against the daily cap; past it, or for a prompt over maxPromptBytes, it
// sends nothing and returns summary.ErrLimitReached. A refusal or a max_tokens stop returns the token counts with summary.ErrNoSummary.
func (c *Client) Summarize(ctx context.Context, req summary.Request) (summary.Result, error) {
	if !c.Configured() {
		return summary.Result{}, summary.ErrNotConfigured
	}
	if size := len(req.System) + len(req.Prompt); size > maxPromptBytes {
		c.logger.Warn("Claude request not made: prompt too large", "bytes", size, "max_bytes", maxPromptBytes)
		return summary.Result{}, fmt.Errorf("%w: prompt is %d bytes, over %d", summary.ErrLimitReached, size, maxPromptBytes)
	}
	body, err := json.Marshal(c.newRequest(req))
	if err != nil {
		return summary.Result{}, fmt.Errorf("anthropic: encode request: %w", err)
	}

	resp, retry, err := c.try(ctx, body)
	if retry {
		c.logger.Warn("Claude request failed, retrying once", "error", err)
		select {
		case <-ctx.Done():
			return summary.Result{}, fmt.Errorf("%w: %v", summary.ErrUnavailable, ctx.Err())
		case <-time.After(c.retryDelay):
		}
		resp, _, err = c.try(ctx, body)
	}
	if err != nil {
		return summary.Result{}, err
	}
	return mapResponse(resp)
}

func (c *Client) newRequest(req summary.Request) messagesRequest {
	// Tools is left out on purpose: the model gets no tools (ADR-0075, R1).
	return messagesRequest{
		Model:        c.model,
		MaxTokens:    c.maxTokens,
		System:       req.System,
		Messages:     []message{{Role: "user", Content: req.Prompt}},
		OutputConfig: outputConfig{Effort: effort},
	}
}

// try makes one request, if the daily cap allows it. retry reports whether a second try may help.
func (c *Client) try(ctx context.Context, body []byte) (resp *messagesResponse, retry bool, err error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+MessagesPath, bytes.NewReader(body))
	if err != nil {
		return nil, false, fmt.Errorf("anthropic: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", c.apiKey)
	httpReq.Header.Set("anthropic-version", APIVersion)

	if err := c.budget.spend(); err != nil {
		c.logger.Warn("Claude request not made: daily cap reached", "daily_cap", c.budget.limit)
		return nil, false, err
	}
	httpResp, err := c.httpClient.Do(httpReq)
	if err != nil {
		// The error names the URL only; the key is in a header, never in the URL.
		return nil, ctx.Err() == nil, fmt.Errorf("%w: %v", summary.ErrUnavailable, err)
	}
	defer func() { _ = httpResp.Body.Close() }()

	if httpResp.StatusCode != http.StatusOK {
		// Log the status only: the body is the provider's text, not ours.
		_, _ = io.Copy(io.Discard, io.LimitReader(httpResp.Body, maxResponseBytes))
		c.logger.Warn("Claude answered with an error", "status", httpResp.StatusCode)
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
	return &out, false, nil
}

// mapResponse turns an answer into a Result. Only end_turn and stop_sequence are a finished
// summary; refusal, max_tokens or any other stop is summary.ErrNoSummary.
func mapResponse(resp *messagesResponse) (summary.Result, error) {
	result := summary.Result{InputTokens: resp.Usage.InputTokens, OutputTokens: resp.Usage.OutputTokens}
	switch resp.StopReason {
	case "end_turn", "stop_sequence":
	default:
		return result, fmt.Errorf("%w: stop reason %q", summary.ErrNoSummary, resp.StopReason)
	}
	var text strings.Builder
	for _, block := range resp.Content {
		if block.Type == "text" {
			text.WriteString(block.Text)
		}
	}
	result.Text = strings.TrimSpace(text.String())
	if result.Text == "" {
		return result, errors.Join(summary.ErrNoSummary, errors.New("answer has no text"))
	}
	return result, nil
}
