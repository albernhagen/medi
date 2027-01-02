package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"medi/internal/providers/anthropic"
	"medi/internal/summary"
	"medi/internal/summary/summarytest"
	"medi/internal/videoforecast"
	"medi/internal/videosummary"
)

// MEDI-980: on 2027-01-01 four of eight counties had no summary of the newest video. The most likely cause is an
// answer Medi couldn't read: cut off at the output limit, or with a quotation mark that wasn't escaped. These tests
// run the real Claude client and the real checks against a local server. Every word of the talk is invented.
const inventedTalk = "00:00 The San Juans could see 8 to 14 inches Friday if the low forms, and I doubt it.\n" +
	"02:10 Don't bank on it, folks: it's a coin flip. Slower than yesterday's video."

// askClaude has Medi write one summary from a local server that gives each answer in turn, and the last one from
// then on, with the stop reason. It returns the requests it got and the log.
func askClaude(t *testing.T, stopReason string, answers ...string) (got videosummary.Content, requests []map[string]any, logs string, err error) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		answer := answers[min(len(requests), len(answers)-1)]
		requests = append(requests, body)
		content := []map[string]string{{"type": "thinking", "thinking": ""}}
		if answer != "" {
			content = append(content, map[string]string{"type": "text", "text": answer})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"content": content, "stop_reason": stopReason, "usage": map[string]int{"input_tokens": 9000, "output_tokens": 700}})
	}))
	defer srv.Close()
	var log bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&log, nil))
	claude := anthropic.NewClient(logger, anthropic.Options{APIKey: "k", UserAgent: "medi-test", BaseURL: srv.URL, Counter: &summarytest.Counter{}})
	talk := videoforecast.Transcript{Text: inventedTalk,
		Video: videoforecast.Video{ID: "aaaaaaaaaa1", PublishedAt: time.Date(2026, 12, 31, 17, 6, 0, 0, time.UTC)}}
	got, _, err = videosummary.NewWriter(func(int) summary.Summarizer { return claude }, logger).
		Write(context.Background(), talk, videosummary.Place{County: "Ouray County", State: "Colorado", Country: "US"}, videosummary.MaxDailyCalls)
	return got, requests, log.String(), err
}

func TestClaudeIsAskedForJSONThatFitsAndQuotedSpeechIsRead(t *testing.T) {
	got, requests, _, err := askClaude(t, "end_turn", `{"covered": true, "takeaway": "Snow for the San Juans on Jan 1, but \"don't bank on it\".", "storms": [{"when": "Jan 1", "what": "He calls it \"a coin flip\"."}],
		"amounts": "San Juans: 8 to 14 inches on Jan 1.", "dependsOn": "The low has to form, \"and I doubt it\".", "changed": "", "windAndTemperature": "", "restOfState": ""}`)
	want := videosummary.Content{Takeaway: `Snow for the San Juans on Jan 1, but "don't bank on it".`, Storms: []videosummary.Storm{{When: "Jan 1", What: `He calls it "a coin flip".`}},
		Amounts: "San Juans: 8 to 14 inches on Jan 1.", DependsOn: `The low has to form, "and I doubt it".`}
	if err != nil || !reflect.DeepEqual(got, want) || len(requests) != 1 {
		t.Fatalf("Write = %+v, %v, %d requests; want %+v", got, err, len(requests), want)
	}
	config, _ := requests[0]["output_config"].(map[string]any)
	format, _ := config["format"].(map[string]any)
	schema, _ := format["schema"].(map[string]any)
	if format["type"] != "json_schema" || schema["type"] != "object" || config["effort"] != "low" {
		t.Errorf("output_config = %v, want a JSON schema and low effort", config)
	}
	if limit, _ := requests[0]["max_tokens"].(float64); limit <= anthropic.DefaultMaxTokens {
		t.Errorf("max_tokens = %v, want more than the %d of other summaries", limit, anthropic.DefaultMaxTokens)
	}
}

func TestACutOffAnswerKeepsItsCompleteFields(t *testing.T) {
	const (
		start = `{"covered": true, "takeaway": "Snow for the San Juans on Jan 1.", "storms": [{"when": "Jan 1", "what": "The one to watch."}], `
		storm = `{"covered": true, "takeaway": "Snow for the San Juans on Jan 1.", "storms": [{"when": "Jan 1", "what": "The one to watch."}, {"when": "Jan`
	)
	takeaway, storms := "Snow for the San Juans on Jan 1.", []videosummary.Storm{{When: "Jan 1", What: "The one to watch."}}
	for name, tc := range map[string]struct {
		answers  []string
		want     videosummary.Content
		requests int
	}{
		"in a later field": {[]string{start + `"amounts": "San Juans: 8 to 14 inches on Jan 1.", "dependsOn": "The low has to`},
			videosummary.Content{Takeaway: takeaway, Storms: storms, Amounts: "San Juans: 8 to 14 inches on Jan 1."}, 1},
		"right after a field":               {[]string{start + `"amounts": "San Juans: 8 to 14 inches on Jan 1."`}, videosummary.Content{Takeaway: takeaway, Storms: storms, Amounts: "San Juans: 8 to 14 inches on Jan 1."}, 1},
		"inside a quotation":                {[]string{start + `"amounts": "", "dependsOn": "He says \"it's a coin`}, videosummary.Content{Takeaway: takeaway, Storms: storms}, 1},
		"in a field's name":                 {[]string{start + `"amou`}, videosummary.Content{Takeaway: takeaway, Storms: storms}, 1},
		"in the storms: none of them shows": {[]string{storm}, videosummary.Content{Takeaway: takeaway}, 1},
		"an amount he never said is still left out": {[]string{start + `"amounts": "99 inches.", "dependsOn": "He calls it \"a sure thing\".", "changed": "Slo`},
			videosummary.Content{Takeaway: takeaway, Storms: storms}, 1},
		"in the takeaway: asked again": {[]string{`{"covered": true, "takeaway": "Snow for the`, storm}, videosummary.Content{Takeaway: takeaway}, 2},
		"before any field":             {[]string{`{"cov`}, videosummary.Content{}, 1},
		"while it was still thinking":  {[]string{""}, videosummary.Content{}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			got, requests, logs, err := askClaude(t, "max_tokens", tc.answers...)
			if !reflect.DeepEqual(got, tc.want) || len(requests) != tc.requests {
				t.Errorf("Write = %+v after %d requests; want %+v after %d", got, len(requests), tc.want, tc.requests)
			}
			if nothing := reflect.DeepEqual(tc.want, videosummary.Content{}); nothing != errors.Is(err, summary.ErrNoSummary) {
				t.Errorf("err = %v", err)
			}
			if !strings.Contains(logs, "level=WARN") || !strings.Contains(logs, "cut off") || strings.Contains(logs, "San Juans") {
				t.Errorf("the log should say that the answer was cut off, and hold none of it: %s", logs)
			}
		})
	}
}

// The brief's $5 a month rests on the shared cap, and the morning email on what the video leaves of it (ADR-0982).
func TestTheDailyLimits(t *testing.T) {
	if anthropic.DefaultDailyCap != 40 || anthropic.MaxDailyCap != 40 {
		t.Errorf("the shared cap is %d, at most %d; want 40", anthropic.DefaultDailyCap, anthropic.MaxDailyCap)
	}
	if left := anthropic.MaxDailyCap - videosummary.MaxDailyCalls; left < 16 {
		t.Errorf("%d requests left for area summaries, want at least 16", left)
	}
	// Dollars a 30-day month on the default model ($0.10 and $0.50 per million tokens) at 20,000 input tokens a request.
	output := videosummary.MaxDailyCalls*videosummary.MaxOutputTokens + (anthropic.MaxDailyCap-videosummary.MaxDailyCalls)*anthropic.DefaultMaxTokens
	if cost := 30 * (0.10*20_000*anthropic.MaxDailyCap + 0.50*float64(output)) / 1e6; cost > 5 {
		t.Errorf("a month costs up to $%.2f, over the brief's $5", cost)
	}
}
