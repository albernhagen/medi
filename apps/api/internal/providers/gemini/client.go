// Package gemini asks Google's Gemini API for a video's transcript (MEDI-420, ADR-0146). It
// implements videoforecast.Transcriber: one generateContent request per call, with the video's public
// YouTube address as fileData, which Gemini reads itself, low media resolution, low thinking, an
// output token cap, a 5-minute timeout and no retry. The caller counts every request against the
// day's cap before it calls.
//
// The key goes in the x-goog-api-key header, never in a URL; errors and logs carry the HTTP status
// only, never the key or the provider's error text.
package gemini

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"medi/internal/providers/httpclient"
	"medi/internal/videoforecast"
)

// BaseURL is the Gemini API.
const BaseURL = "https://generativelanguage.googleapis.com/v1beta"

// DefaultModel is used when MEDI_GEMINI_MODEL is unset. It read the on-screen snowfall map in a test;
// gemini-3.5-flash-lite did not.
const DefaultModel = "gemini-3.8-flash"

// MaxOutputTokens caps each answer's tokens, thinking included. A 27-minute video took about 8,200
// out plus 8,000 thinking; an answer cut off at the cap is not stored.
const MaxOutputTokens = 32768

const (
	// requestTimeout bounds the request: the 27-minute test video took 105 seconds.
	requestTimeout = 5 * time.Minute
	// maxResponseBytes caps the answer; MaxOutputTokens of text is well under it.
	maxResponseBytes = 2 << 20
	mediaResolution  = "MEDIA_RESOLUTION_LOW"
	thinkingLevel    = "low"
	service          = "Gemini API"
)

// modelName is the form of a Gemini model ID. Checking it keeps the request path fixed.
var modelName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{0,63}$`)

// ValidModel reports whether name has the form of a Gemini model ID, such as gemini-3.8-flash.
func ValidModel(name string) bool { return modelName.MatchString(name) }

// Options sets up a Client.
type Options struct {
	// APIKey is MEDI_GEMINI_APIKEY, a secret. Never log it.
	APIKey string
	// Model is MEDI_GEMINI_MODEL; empty means DefaultModel.
	Model string
	// UserAgent is MEDI_APP_USERAGENT.
	UserAgent string
	// BaseURL replaces BaseURL, for tests.
	BaseURL string
}

// Client is a videoforecast.Transcriber backed by Gemini.
type Client struct {
	http    *http.Client
	apiKey  string
	model   string
	baseURL string
	logger  *slog.Logger
}

var _ videoforecast.Transcriber = (*Client)(nil)

// NewClient returns a Client, or an error for a missing key or a model name that isn't a model ID.
func NewClient(logger *slog.Logger, opts Options) (*Client, error) {
	key := strings.TrimSpace(opts.APIKey)
	if key == "" {
		return nil, errors.New("gemini: no API key")
	}
	model := strings.TrimSpace(opts.Model)
	if model == "" {
		model = DefaultModel
	}
	if !ValidModel(model) {
		return nil, errors.New("gemini: the model is not a Gemini model ID")
	}
	base := strings.TrimRight(opts.BaseURL, "/")
	if base == "" {
		base = BaseURL
	}
	hc := httpclient.New(opts.UserAgent)
	hc.Timeout = requestTimeout
	return &Client{http: hc, apiKey: key, model: model, baseURL: base, logger: logger.With("component", "gemini-client")}, nil
}

// Model returns the model each request names.
func (c *Client) Model() string { return c.model }

// Transcribe sends one request for the video at videoURL. An answer other than 200 is a
// *videoforecast.StatusError; 402 means the prepaid balance is empty. A finished answer whose text is
// not the asked-for JSON is videoforecast.ErrNoTranscript.
func (c *Client) Transcribe(ctx context.Context, videoURL, prompt string) (videoforecast.Answer, error) {
	body, err := json.Marshal(generateRequest{
		Contents: []content{{Role: "user", Parts: []part{
			{FileData: &fileData{FileURI: videoURL}},
			{Text: prompt},
		}}},
		GenerationConfig: generationConfig{
			MediaResolution:  mediaResolution,
			MaxOutputTokens:  MaxOutputTokens,
			ThinkingConfig:   thinkingConfig{ThinkingLevel: thinkingLevel},
			ResponseMimeType: "application/json",
			ResponseSchema:   responseSchema,
		},
	})
	if err != nil {
		return videoforecast.Answer{}, fmt.Errorf("gemini: encode the request: %w", err)
	}
	target := c.baseURL + "/models/" + c.model + ":generateContent"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return videoforecast.Answer{}, errors.New("gemini: the request could not be built")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", c.apiKey)

	started := time.Now()
	resp, err := c.http.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		c.logger.Warn("Gemini request failed", "model", c.model, "error", err)
		return videoforecast.Answer{}, fmt.Errorf("gemini: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponseBytes))
		c.logger.Warn("Gemini answered with an error", "status", resp.StatusCode, "reason", statusReason(resp.StatusCode), "model", c.model)
		return videoforecast.Answer{}, &videoforecast.StatusError{Service: service, Status: resp.StatusCode}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return videoforecast.Answer{}, fmt.Errorf("gemini: read the answer: %w", err)
	}
	if len(data) > maxResponseBytes {
		return videoforecast.Answer{}, fmt.Errorf("%w: the answer is over %d bytes", videoforecast.ErrNoTranscript, maxResponseBytes)
	}
	var out generateResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return videoforecast.Answer{}, errors.New("gemini: the answer is not JSON")
	}
	answer, err := mapResponse(out)
	c.logger.Info("Gemini call", "model", c.model, "seconds", int(time.Since(started).Seconds()),
		"input_tokens", answer.InputTokens, "output_tokens", answer.OutputTokens,
		"thinking_tokens", answer.ThinkingTokens, "finish_reason", answer.FinishReason)
	return answer, err
}

// statusReason explains a status in the log, from fixed text only.
func statusReason(status int) string {
	switch {
	case status == http.StatusPaymentRequired:
		return "the prepaid balance is empty"
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return "the API key was refused"
	case status == http.StatusTooManyRequests:
		return "rate limited"
	case status >= 500:
		return "Gemini error"
	}
	return "request refused"
}

// mapResponse reads the first candidate. Only finish reason STOP is complete; its text must be the
// asked-for JSON.
func mapResponse(r generateResponse) (videoforecast.Answer, error) {
	a := videoforecast.Answer{
		InputTokens:    r.UsageMetadata.PromptTokenCount,
		OutputTokens:   r.UsageMetadata.CandidatesTokenCount,
		ThinkingTokens: r.UsageMetadata.ThoughtsTokenCount,
	}
	if len(r.Candidates) == 0 {
		a.FinishReason = "no answer"
		if r.PromptFeedback.BlockReason != "" {
			a.FinishReason = "blocked: " + r.PromptFeedback.BlockReason
		}
		return a, nil
	}
	cand := r.Candidates[0]
	a.FinishReason = cand.FinishReason
	if cand.FinishReason != "STOP" {
		return a, nil
	}
	var text strings.Builder
	for _, p := range cand.Content.Parts {
		if !p.Thought {
			text.WriteString(p.Text)
		}
	}
	if strings.TrimSpace(text.String()) == "" {
		a.Complete = true // finished, but empty: the domain check refuses it
		return a, nil
	}
	var parsed transcriptJSON
	if err := json.Unmarshal([]byte(text.String()), &parsed); err != nil {
		return a, fmt.Errorf("%w: the answer is not the asked-for JSON", videoforecast.ErrNoTranscript)
	}
	a.Complete = true
	a.Text = parsed.Transcript
	for _, n := range parsed.OnScreenNumbers {
		a.Numbers = append(a.Numbers, videoforecast.Number{Label: n.Label, Value: n.Value})
	}
	return a, nil
}
