package gemini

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
	"testing"

	"medi/internal/videoforecast"
)

const testKey = "test-gemini-key"

// The texts below are invented, never a real transcript (the repo is public).
func answerJSON(finish, text string) string {
	inner, _ := json.Marshal(text)
	return `{"candidates":[{"content":{"parts":[{"text":"thinking out loud","thought":true},{"text":` + string(inner) + `}]},"finishReason":"` + finish + `"}],
"usageMetadata":{"promptTokenCount":1000,"candidatesTokenCount":200,"thoughtsTokenCount":50}}`
}

const goodText = `{"transcript":"00:00 Invented forecast for the test range.","onScreenNumbers":[{"label":"Testville 48h","value":"6-10 in"}]}`

type capture struct {
	path   string
	key    string
	query  string
	body   map[string]any
	status int
	answer string
}

func newClient(t *testing.T, c *capture) (*Client, *bytes.Buffer) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.path, c.key, c.query = r.URL.Path, r.Header.Get("x-goog-api-key"), r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &c.body)
		if c.status != 0 {
			w.WriteHeader(c.status)
			_, _ = w.Write([]byte(`{"error":{"message":"invented provider text"}}`))
			return
		}
		_, _ = w.Write([]byte(c.answer))
	}))
	t.Cleanup(srv.Close)
	var logs bytes.Buffer
	client, err := NewClient(slog.New(slog.NewTextHandler(&logs, nil)), Options{APIKey: testKey, UserAgent: "medi-test", BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	return client, &logs
}

func TestTranscribeSendsTheVideoAndReadsTheJSON(t *testing.T) {
	c := &capture{answer: answerJSON("STOP", goodText)}
	client, logs := newClient(t, c)
	a, err := client.Transcribe(context.Background(), "https://www.youtube.com/watch?v=aaaaaaaaaa1", "the prompt")
	if err != nil {
		t.Fatal(err)
	}
	if !a.Complete || a.Text != "00:00 Invented forecast for the test range." || len(a.Numbers) != 1 || a.Numbers[0].Value != "6-10 in" {
		t.Fatalf("answer = %+v", a)
	}
	if a.InputTokens != 1000 || a.OutputTokens != 200 || a.ThinkingTokens != 50 {
		t.Errorf("tokens = %+v", a)
	}
	if c.path != "/models/gemini-3.8-flash:generateContent" || c.key != testKey || c.query != "" {
		t.Errorf("path = %s, key = %q, query = %q", c.path, c.key, c.query)
	}
	parts := c.body["contents"].([]any)[0].(map[string]any)["parts"].([]any)
	if parts[0].(map[string]any)["fileData"].(map[string]any)["fileUri"] != "https://www.youtube.com/watch?v=aaaaaaaaaa1" ||
		parts[1].(map[string]any)["text"] != "the prompt" {
		t.Errorf("parts = %v", parts)
	}
	cfg := c.body["generationConfig"].(map[string]any)
	if cfg["mediaResolution"] != "MEDIA_RESOLUTION_LOW" || cfg["thinkingConfig"].(map[string]any)["thinkingLevel"] != "low" ||
		cfg["maxOutputTokens"].(float64) != MaxOutputTokens {
		t.Errorf("generationConfig = %v", cfg)
	}
	if strings.Contains(logs.String(), testKey) || !strings.Contains(logs.String(), "input_tokens=1000") {
		t.Errorf("logs = %s", logs)
	}
}

func TestTranscribeErrorStatusIsLoggedWithoutKey(t *testing.T) {
	for _, status := range []int{http.StatusPaymentRequired, http.StatusUnauthorized, http.StatusInternalServerError} {
		c := &capture{status: status}
		client, logs := newClient(t, c)
		_, err := client.Transcribe(context.Background(), "https://www.youtube.com/watch?v=aaaaaaaaaa1", "p")
		var se *videoforecast.StatusError
		if !errors.As(err, &se) || se.Status != status {
			t.Fatalf("%d: err = %v", status, err)
		}
		out := logs.String() + err.Error()
		if strings.Contains(out, testKey) || strings.Contains(out, "invented provider text") {
			t.Errorf("%d: the log or error holds the key or the provider's text: %s", status, out)
		}
		if status == http.StatusPaymentRequired && !strings.Contains(logs.String(), "prepaid balance is empty") {
			t.Errorf("402 log = %s", logs)
		}
	}
}

func TestTranscribeCutOffOrBlockedIsNotComplete(t *testing.T) {
	for name, answer := range map[string]string{
		"max tokens": answerJSON("MAX_TOKENS", `{"transcript":"00:00 half`),
		"safety":     answerJSON("SAFETY", ""),
		"blocked":    `{"promptFeedback":{"blockReason":"OTHER"}}`,
	} {
		c := &capture{answer: answer}
		client, _ := newClient(t, c)
		a, err := client.Transcribe(context.Background(), "u", "p")
		if err != nil || a.Complete {
			t.Errorf("%s: answer = %+v, err = %v; want not complete", name, a, err)
		}
		if _, err := videoforecast.Check(videoforecast.Video{}, a); !errors.Is(err, videoforecast.ErrNoTranscript) {
			t.Errorf("%s: Check err = %v", name, err)
		}
	}
}

func TestTranscribeEmptyOrNotJSONIsNoTranscript(t *testing.T) {
	c := &capture{answer: answerJSON("STOP", "")}
	client, _ := newClient(t, c)
	a, err := client.Transcribe(context.Background(), "u", "p")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := videoforecast.Check(videoforecast.Video{}, a); !errors.Is(err, videoforecast.ErrNoTranscript) {
		t.Errorf("empty: Check err = %v", err)
	}
	c.answer = answerJSON("STOP", "plain words, not JSON")
	if _, err := client.Transcribe(context.Background(), "u", "p"); !errors.Is(err, videoforecast.ErrNoTranscript) {
		t.Errorf("not JSON: err = %v", err)
	}
}

func TestNewClientChecksKeyAndModel(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if _, err := NewClient(logger, Options{}); err == nil {
		t.Error("want an error without a key")
	}
	if _, err := NewClient(logger, Options{APIKey: "k", Model: "../x?y"}); err == nil {
		t.Error("want an error for a bad model")
	}
	c, err := NewClient(logger, Options{APIKey: "k", Model: "gemini-3.5-flash-lite"})
	if err != nil || c.Model() != "gemini-3.5-flash-lite" || c.baseURL != BaseURL {
		t.Errorf("client = %+v, %v", c, err)
	}
}
