package anthropic

import (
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

	"medi/internal/summary"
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
