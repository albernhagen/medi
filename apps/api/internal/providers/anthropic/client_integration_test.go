//go:build integration

package anthropic

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"medi/internal/summary"
	"medi/internal/summary/summarytest"
)

// TestSummarize_Integration makes one real Claude request, which costs a fraction of a cent. It
// skips without MEDI_ANTHROPIC_APIKEY.
func TestSummarize_Integration(t *testing.T) {
	key := os.Getenv("MEDI_ANTHROPIC_APIKEY")
	if key == "" {
		t.Skip("MEDI_ANTHROPIC_APIKEY is not set")
	}
	c := NewClient(testLogger(), Options{
		APIKey:    key,
		Model:     os.Getenv("MEDI_ANTHROPIC_MODEL"),
		MaxTokens: 100,
		Counter:   &summarytest.Counter{},
		UserAgent: "medi-integration-test (https://example.org/contact)",
	})
	got, err := c.Summarize(context.Background(), summary.Request{
		System: "Summarise the forecast in one short sentence.",
		Prompt: "Snow showers today, 10 to 15 cm above 2,500 m. Wind from the west, gusting 60 km/h.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Text == "" || got.InputTokens == 0 || got.OutputTokens == 0 {
		t.Errorf("Result = %+v", got)
	}
	t.Logf("model %s: %q (%d in, %d out)", c.Model(), got.Text, got.InputTokens, got.OutputTokens)
}

// TestSummarizeWithASchema_Integration makes one real Claude request, to see that the model takes a JSON schema.
func TestSummarizeWithASchema_Integration(t *testing.T) {
	key := os.Getenv("MEDI_ANTHROPIC_APIKEY")
	if key == "" {
		t.Skip("MEDI_ANTHROPIC_APIKEY is not set")
	}
	c := NewClient(testLogger(), Options{
		APIKey:    key,
		Model:     os.Getenv("MEDI_ANTHROPIC_MODEL"),
		Counter:   &summarytest.Counter{},
		UserAgent: "medi-integration-test (https://example.org/contact)",
	})
	got, err := c.Summarize(context.Background(), summary.Request{
		System: "Repeat what the speaker says, in double quotation marks.",
		Prompt: "Speaker: don't bank on it, folks.",
		Schema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["line"],"properties":{"line":{"type":"string"}}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	var answer struct{ Line string }
	if err := json.Unmarshal([]byte(got.Text), &answer); err != nil || answer.Line == "" {
		t.Errorf("answer = %q, %v", got.Text, err)
	}
}
