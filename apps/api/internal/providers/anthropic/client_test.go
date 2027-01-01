package anthropic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"medi/internal/summary"
	"medi/internal/summary/summarytest"
)

const okAnswer = `{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"text","text":" Fresh snow above 3,000 m. "}],"stop_reason":"end_turn","usage":{"input_tokens":120,"output_tokens":14}}`

func testLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func newTestClient(t *testing.T, opts Options, h http.HandlerFunc) (*Client, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	opts.BaseURL = srv.URL
	if opts.Counter == nil {
		opts.Counter = &summarytest.Counter{}
	}
	if opts.UserAgent == "" {
		opts.UserAgent = "medi-test (https://example.org/contact)"
	}
	c := NewClient(testLogger(), opts)
	c.retryDelay = 0
	return c, &calls
}

func TestSummarizeSendsOneRequestWithNoTools(t *testing.T) {
	var got map[string]any
	var header http.Header
	var path string
	c, calls := newTestClient(t, Options{APIKey: "test-key"}, func(w http.ResponseWriter, r *http.Request) {
		path, header = r.URL.Path, r.Header.Clone()
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		_, _ = io.WriteString(w, okAnswer)
	})

	if _, err := c.Summarize(context.Background(), summary.Request{System: "Summarise.", Prompt: "Forecast text"}); err != nil {
		t.Fatal(err)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("requests = %d, want 1", n)
	}
	if path != MessagesPath {
		t.Errorf("path = %q", path)
	}
	if header.Get("x-api-key") != "test-key" || header.Get("anthropic-version") != APIVersion {
		t.Errorf("headers = %v", header)
	}
	if got["model"] != DefaultModel {
		t.Errorf("model = %v, want %s", got["model"], DefaultModel)
	}
	if got["max_tokens"] != float64(DefaultMaxTokens) {
		t.Errorf("max_tokens = %v, want %d", got["max_tokens"], DefaultMaxTokens)
	}
	if _, ok := got["tools"]; ok {
		t.Error("request has a tools field")
	}
	if _, ok := got["tool_choice"]; ok {
		t.Error("request has a tool_choice field")
	}
	if cfg, _ := got["output_config"].(map[string]any); cfg["effort"] != "low" {
		t.Errorf("output_config = %v, want effort low", got["output_config"])
	}
	if got["system"] != "Summarise." {
		t.Errorf("system = %v", got["system"])
	}
	msgs, _ := got["messages"].([]any)
	if len(msgs) != 1 {
		t.Fatalf("messages = %v", got["messages"])
	}
	m, _ := msgs[0].(map[string]any)
	if m["role"] != "user" || m["content"] != "Forecast text" {
		t.Errorf("message = %v", m)
	}
}

func TestSummarizeUsesTheConfiguredModelAndMaxTokens(t *testing.T) {
	var got messagesRequest
	c, _ := newTestClient(t, Options{APIKey: "k", Model: "claude-sonnet-5-5", MaxTokens: 300}, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = io.WriteString(w, okAnswer)
	})
	if _, err := c.Summarize(context.Background(), summary.Request{Prompt: "p"}); err != nil {
		t.Fatal(err)
	}
	if got.Model != "claude-sonnet-5-5" || got.MaxTokens != 300 {
		t.Errorf("model, max_tokens = %q, %d", got.Model, got.MaxTokens)
	}
}

func TestSummarizeReturnsTextAndTokenCounts(t *testing.T) {
	c, _ := newTestClient(t, Options{APIKey: "k"}, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, okAnswer)
	})
	got, err := c.Summarize(context.Background(), summary.Request{Prompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	want := summary.Result{Text: "Fresh snow above 3,000 m.", InputTokens: 120, OutputTokens: 14}
	if got != want {
		t.Errorf("Result = %+v, want %+v", got, want)
	}
}

func TestSummarizeGivesNoSummaryForRefusalOrCutOff(t *testing.T) {
	for _, stop := range []string{"refusal", "max_tokens", "tool_use", "pause_turn", ""} {
		t.Run(stop, func(t *testing.T) {
			answer := strings.Replace(okAnswer, `"end_turn"`, `"`+stop+`"`, 1)
			c, _ := newTestClient(t, Options{APIKey: "k"}, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, answer)
			})
			got, err := c.Summarize(context.Background(), summary.Request{Prompt: "p"})
			if !errors.Is(err, summary.ErrNoSummary) {
				t.Fatalf("err = %v, want ErrNoSummary", err)
			}
			if got.Text != "" {
				t.Errorf("Text = %q, want none", got.Text)
			}
			if got.InputTokens != 120 || got.OutputTokens != 14 {
				t.Errorf("tokens = %d, %d; spent tokens must still be reported", got.InputTokens, got.OutputTokens)
			}
		})
	}
}

func TestSummarizeGivesNoSummaryForAnEmptyAnswer(t *testing.T) {
	c, _ := newTestClient(t, Options{APIKey: "k"}, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"content":[],"stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":0}}`)
	})
	if _, err := c.Summarize(context.Background(), summary.Request{Prompt: "p"}); !errors.Is(err, summary.ErrNoSummary) {
		t.Errorf("err = %v, want ErrNoSummary", err)
	}
}

func TestSummarizeWithoutAKeyMakesNoRequest(t *testing.T) {
	for _, key := range []string{"", "   "} {
		c, calls := newTestClient(t, Options{APIKey: key}, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, okAnswer)
		})
		if c.Configured() {
			t.Error("Configured() = true without a key")
		}
		if _, err := c.Summarize(context.Background(), summary.Request{Prompt: "p"}); !errors.Is(err, summary.ErrNotConfigured) {
			t.Errorf("err = %v, want ErrNotConfigured", err)
		}
		if n := calls.Load(); n != 0 {
			t.Errorf("requests = %d, want 0", n)
		}
	}
}

func TestSummarizeRetriesOnceOnAServerError(t *testing.T) {
	c, calls := newTestClient(t, Options{APIKey: "k"}, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(529) // overloaded
	})
	_, err := c.Summarize(context.Background(), summary.Request{Prompt: "p"})
	if !errors.Is(err, summary.ErrUnavailable) {
		t.Errorf("err = %v, want ErrUnavailable", err)
	}
	if n := calls.Load(); n != 2 {
		t.Errorf("requests = %d, want 2 (one retry)", n)
	}
}

func TestSummarizeGivenNoRetryThenAServerErrorIsOneRequest(t *testing.T) {
	counter := &summarytest.Counter{}
	c, calls := newTestClient(t, Options{APIKey: "k", NoRetry: true, Counter: counter}, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	c.now = func() time.Time { return time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC) }
	if _, err := c.Summarize(context.Background(), summary.Request{Prompt: "p"}); !errors.Is(err, summary.ErrUnavailable) {
		t.Errorf("err = %v, want ErrUnavailable", err)
	}
	if calls.Load() != 1 || counter.Count("2026-12-27") != 1 {
		t.Errorf("%d requests, %d counted; want one of each", calls.Load(), counter.Count("2026-12-27"))
	}
}

func TestSummarizeSucceedsOnTheRetry(t *testing.T) {
	var n atomic.Int32
	c, calls := newTestClient(t, Options{APIKey: "k"}, func(w http.ResponseWriter, _ *http.Request) {
		if n.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = io.WriteString(w, okAnswer)
	})
	got, err := c.Summarize(context.Background(), summary.Request{Prompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Text == "" || calls.Load() != 2 {
		t.Errorf("Result = %+v after %d requests", got, calls.Load())
	}
}

func TestSummarizeDoesNotRetryAClientError(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden} {
		c, calls := newTestClient(t, Options{APIKey: "k"}, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
		})
		if _, err := c.Summarize(context.Background(), summary.Request{Prompt: "p"}); !errors.Is(err, summary.ErrUnavailable) {
			t.Errorf("status %d: err = %v, want ErrUnavailable", status, err)
		}
		if n := calls.Load(); n != 1 {
			t.Errorf("status %d: requests = %d, want 1", status, n)
		}
	}
}

func TestSummarizeRejectsAnOversizedAnswer(t *testing.T) {
	c, _ := newTestClient(t, Options{APIKey: "k"}, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"`+strings.Repeat("a", maxResponseBytes)+`"}]}`)
	})
	if _, err := c.Summarize(context.Background(), summary.Request{Prompt: "p"}); !errors.Is(err, summary.ErrUnavailable) {
		t.Errorf("err = %v, want ErrUnavailable", err)
	}
}

func TestSummarizeDoesNotRetryACancelledRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	c, calls := newTestClient(t, Options{APIKey: "k"}, func(w http.ResponseWriter, _ *http.Request) {
		cancel()
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	if _, err := c.Summarize(ctx, summary.Request{Prompt: "p"}); err == nil {
		t.Fatal("err = nil")
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("requests = %d, want 1", n)
	}
}

func TestNewClientHasATimeout(t *testing.T) {
	if got := NewClient(testLogger(), Options{}).httpClient.Timeout; got != requestTimeout {
		t.Errorf("Timeout = %v, want %v", got, requestTimeout)
	}
}

func TestSummarizeSkipsThinkingBlocks(t *testing.T) {
	answer := strings.Replace(okAnswer, `"content":[`, `"content":[{"type":"thinking","thinking":"hm","signature":"s"},`, 1)
	c, _ := newTestClient(t, Options{APIKey: "k"}, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, answer)
	})
	got, err := c.Summarize(context.Background(), summary.Request{Prompt: "p"})
	if err != nil || got.Text != "Fresh snow above 3,000 m." {
		t.Errorf("Text = %q, err = %v", got.Text, err)
	}
}

func TestSummarizeStopsAtTheDailyCapUntilTheNextUTCDay(t *testing.T) {
	counter := &summarytest.Counter{}
	c, calls := newTestClient(t, Options{APIKey: "k", DailyCap: 2, Counter: counter}, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, okAnswer)
	})
	// 23:59:59 UTC, given in Denver time, whose own midnight is 7 hours later.
	now := time.Date(2026, 12, 27, 16, 59, 59, 0, time.FixedZone("MST", -7*60*60))
	c.now = func() time.Time { return now }
	summarize := func() error {
		_, err := c.Summarize(context.Background(), summary.Request{Prompt: "p"})
		return err
	}

	for range 2 {
		if err := summarize(); err != nil {
			t.Fatal(err)
		}
	}
	err := summarize()
	if !errors.Is(err, summary.ErrLimitReached) {
		t.Errorf("err = %v, want ErrLimitReached", err)
	}
	if err != nil && !strings.Contains(err.Error(), "daily limit reached") {
		t.Errorf("err = %q, want it to say daily limit reached", err)
	}
	if n := calls.Load(); n != 2 {
		t.Errorf("requests = %d, want 2", n)
	}
	if n := counter.Count("2026-12-27"); n != 2 {
		t.Errorf("count on 2026-12-27 = %d, want 2", n)
	}
	now = now.Add(time.Second)
	if err := summarize(); err != nil {
		t.Errorf("after midnight UTC: %v", err)
	}
	if n := counter.Count("2026-12-28"); n != 1 {
		t.Errorf("count on 2026-12-28 = %d, want 1", n)
	}
}

func TestSummarizeCountsTheRetryAgainstTheDailyCap(t *testing.T) {
	c, calls := newTestClient(t, Options{APIKey: "k", DailyCap: 1}, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	if _, err := c.Summarize(context.Background(), summary.Request{Prompt: "p"}); !errors.Is(err, summary.ErrLimitReached) {
		t.Errorf("err = %v, want ErrLimitReached", err)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("requests = %d, want 1: the retry is over the cap", n)
	}
}

func TestSummarizeUsesTheDefaultDailyCap(t *testing.T) {
	counter := &summarytest.Counter{}
	c, calls := newTestClient(t, Options{APIKey: "k", Counter: counter}, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, okAnswer)
	})
	c.now = func() time.Time { return time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC) }
	for range DefaultDailyCap + 1 {
		_, _ = c.Summarize(context.Background(), summary.Request{Prompt: "p"})
	}
	if n := calls.Load(); n != DefaultDailyCap {
		t.Errorf("requests = %d, want %d", n, DefaultDailyCap)
	}
}

func TestNewClientNeverAllowsMoreThanMaxDailyCap(t *testing.T) {
	for given, want := range map[int]int{0: DefaultDailyCap, 12: 12, MaxDailyCap: MaxDailyCap, 5000: MaxDailyCap} {
		c := NewClient(slog.New(slog.DiscardHandler), Options{DailyCap: given})
		if c.dailyCap != want {
			t.Errorf("DailyCap %d: cap = %d, want %d", given, c.dailyCap, want)
		}
	}
}

func TestSummarizeMakesNoRequestWhenTheCountCannotBeRead(t *testing.T) {
	counter := &summarytest.Counter{Err: errors.New("firestore answered 503")}
	c, calls := newTestClient(t, Options{APIKey: "k", Counter: counter}, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, okAnswer)
	})
	_, err := c.Summarize(context.Background(), summary.Request{Prompt: "p"})
	if !errors.Is(err, summary.ErrUnavailable) || errors.Is(err, summary.ErrLimitReached) {
		t.Errorf("err = %v, want ErrUnavailable", err)
	}
	if n := calls.Load(); n != 0 {
		t.Errorf("requests = %d, want 0", n)
	}
}

func TestSummarizeWithoutACounterMakesNoRequest(t *testing.T) {
	srvCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		srvCalls++
		_, _ = io.WriteString(w, okAnswer)
	}))
	t.Cleanup(srv.Close)
	c := NewClient(testLogger(), Options{APIKey: "k", BaseURL: srv.URL})
	if c.Configured() {
		t.Error("Configured() = true without a counter")
	}
	if _, err := c.Summarize(context.Background(), summary.Request{Prompt: "p"}); !errors.Is(err, summary.ErrNotConfigured) {
		t.Errorf("err = %v, want ErrNotConfigured", err)
	}
	if srvCalls != 0 {
		t.Errorf("requests = %d, want 0", srvCalls)
	}
}

func TestSummarizeLogsTheModelTokensAndTheDaysCount(t *testing.T) {
	var logs bytes.Buffer
	c, _ := newTestClient(t, Options{APIKey: "k"}, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, okAnswer)
	})
	c.logger = slog.New(slog.NewJSONHandler(&logs, nil))
	for range 2 {
		if _, err := c.Summarize(context.Background(), summary.Request{Prompt: "p"}); err != nil {
			t.Fatal(err)
		}
	}
	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("log lines = %d, want 2:\n%s", len(lines), logs.String())
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"msg": "Claude call", "model": DefaultModel, "input_tokens": float64(120),
		"output_tokens": float64(14), "calls_today": float64(2), "daily_cap": float64(DefaultDailyCap),
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("log %s = %v, want %v", k, got[k], v)
		}
	}
	if strings.Contains(logs.String(), "Fresh snow") || strings.Contains(logs.String(), `"k"`) {
		t.Error("log holds the answer text or the key")
	}
}

func TestSummarizeSendsNoOversizedPrompt(t *testing.T) {
	c, calls := newTestClient(t, Options{APIKey: "k"}, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, okAnswer)
	})
	req := summary.Request{System: "s", Prompt: strings.Repeat("a", summary.MaxPromptBytes-1)}
	if _, err := c.Summarize(context.Background(), req); err != nil {
		t.Errorf("at the cap: %v", err)
	}
	req.Prompt += "a"
	if _, err := c.Summarize(context.Background(), req); !errors.Is(err, summary.ErrLimitReached) {
		t.Errorf("over the cap: err = %v, want ErrLimitReached", err)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("requests = %d, want 1", n)
	}
}

func TestSummarizeLogsWhyClaudeRefusedInFixedWords(t *testing.T) {
	for name, tc := range map[string]struct {
		status       int
		answer, want string
	}{
		"no credit": {400, `{"type":"error","error":{"type":"invalid_request_error","message":"Your credit balance is too low to access the Anthropic API."}}`,
			"invalid_request_error: the Claude account has no credit left"},
		"bad key":      {401, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key SECRET-TEXT"}}`, "authentication_error"},
		"unknown type": {400, `{"type":"error","error":{"type":"SECRET-TEXT","message":"SECRET-TEXT"}}`, "unknown"},
		"not JSON":     {403, `<html>SECRET-TEXT</html>`, "unknown"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := refusalReason([]byte(tc.answer)); got != tc.want {
				t.Errorf("reason = %q, want %q", got, tc.want)
			}
			var logs bytes.Buffer
			c, _ := newTestClient(t, Options{APIKey: "k"}, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.answer))
			})
			c.logger = slog.New(slog.NewTextHandler(&logs, nil))
			_, _ = c.Summarize(context.Background(), summary.Request{System: "s", Prompt: "p"})
			if !strings.Contains(logs.String(), "reason=") || strings.Contains(logs.String(), "SECRET-TEXT") {
				t.Errorf("log = %q", logs.String())
			}
		})
	}
}

func TestSummarizeSendsTheRequestsSchemaAndOutputLimit(t *testing.T) {
	var got messagesRequest
	c, _ := newTestClient(t, Options{APIKey: "k", MaxTokens: 300}, func(w http.ResponseWriter, r *http.Request) {
		got = messagesRequest{}
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = io.WriteString(w, okAnswer)
	})
	const schema = `{"type":"object"}`
	if _, err := c.Summarize(context.Background(), summary.Request{Prompt: "p", Schema: json.RawMessage(schema), MaxTokens: 5000}); err != nil {
		t.Fatal(err)
	}
	format := got.OutputConfig.Format
	if got.MaxTokens != 5000 || got.OutputConfig.Effort != "low" || format == nil || format.Type != "json_schema" || string(format.Schema) != schema {
		t.Errorf("request = %+v, format = %+v", got, format)
	}
	// A request without them is as it was.
	if _, err := c.Summarize(context.Background(), summary.Request{Prompt: "p"}); err != nil {
		t.Fatal(err)
	}
	if got.MaxTokens != 300 || got.OutputConfig.Format != nil {
		t.Errorf("a plain request = %+v", got)
	}
}

func TestSummarizeReturnsACutOffAnswerOnlyAsPartial(t *testing.T) {
	for stop, want := range map[string]string{"max_tokens": "Fresh snow above 3,000 m.", "refusal": "", "end_turn": ""} {
		c, _ := newTestClient(t, Options{APIKey: "k"}, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, strings.Replace(okAnswer, `"end_turn"`, `"`+stop+`"`, 1))
		})
		got, err := c.Summarize(context.Background(), summary.Request{Prompt: "p"})
		if got.Partial != want || (got.Text != "") != (stop == "end_turn") || errors.Is(err, summary.ErrNoSummary) != (stop != "end_turn") {
			t.Errorf("%s: %+v, %v", stop, got, err)
		}
	}
}

func TestTimeoutForGrowsWithTheOutputLimit(t *testing.T) {
	for limit, want := range map[int]time.Duration{100: requestTimeout, DefaultMaxTokens: requestTimeout, 2 * DefaultMaxTokens: 2 * requestTimeout} {
		if got := timeoutFor(limit); got != want {
			t.Errorf("timeoutFor(%d) = %v, want %v", limit, got, want)
		}
	}
	if got, want := LongestRequest(2*DefaultMaxTokens), 4*requestTimeout+retryDelay; got != want {
		t.Errorf("LongestRequest = %v, want %v for two tries and the wait between", got, want)
	}
}
