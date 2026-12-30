package main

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
	"time"

	"medi/internal/config"
	"medi/internal/videoforecast"
)

type fakeRefresher struct {
	result videoforecast.Result
	err    error
	calls  int
}

func (f *fakeRefresher) Refresh(context.Context) (videoforecast.Result, error) {
	f.calls++
	return f.result, f.err
}

func env(values map[string]string) func(string) string {
	return func(k string) string { return values[k] }
}

func goodEnv() map[string]string {
	return map[string]string{
		"MEDI_GEMINI_APIKEY":      "secret-gemini",
		"MEDI_YOUTUBE_APIKEY":     "secret-youtube",
		"MEDI_APP_USERAGENT":      "medi-test (https://example.org/contact)",
		"FIRESTORE_EMULATOR_HOST": "127.0.0.1:8081",
	}
}

func runWith(t *testing.T, args []string, values map[string]string, f *fakeRefresher) (int, string, string, bool) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	opened := false
	code := run(args, env(values), &stdout, &stderr, func(settings) (refresher, error) {
		opened = true
		return f, nil
	})
	return code, stdout.String(), stderr.String(), opened
}

func TestOffWithoutGeminiKey(t *testing.T) {
	values := goodEnv()
	delete(values, "MEDI_GEMINI_APIKEY")
	code, out, logs, opened := runWith(t, []string{"-project", "demo-medi"}, values, &fakeRefresher{})
	if code != 0 || opened {
		t.Fatalf("code = %d, opened = %v; want 0 and nothing built", code, opened)
	}
	if !strings.Contains(logs, "transcripts are off") || !strings.Contains(out, "off") {
		t.Errorf("stdout = %q, logs = %q", out, logs)
	}
}

func TestLimitReachedLogsWarning(t *testing.T) {
	f := &fakeRefresher{result: videoforecast.Result{Outcome: videoforecast.LimitReached, Video: videoforecast.Video{ID: "aaaaaaaaaa1"}}}
	code, _, logs, _ := runWith(t, []string{"-project", "demo-medi"}, goodEnv(), f)
	if code != 0 {
		t.Errorf("code = %d, want 0", code)
	}
	if !strings.Contains(logs, "level=WARN") || !strings.Contains(logs, "earlier runs today failed") {
		t.Errorf("logs = %q, want a warning that earlier runs failed", logs)
	}
}

func TestBadSettingsExit2WithoutPrintingValues(t *testing.T) {
	cases := map[string]struct {
		args  []string
		unset string
		set   map[string]string
	}{
		"no project":       {args: nil},
		"demo without emu": {args: []string{"-project", "demo-medi"}, unset: "FIRESTORE_EMULATOR_HOST"},
		"real with emu":    {args: []string{"-project", "medi-prod-123"}},
		"bad real project": {args: []string{"-project", "Not/A/Project"}, unset: "FIRESTORE_EMULATOR_HOST"},
		"no YouTube key":   {args: []string{"-project", "demo-medi"}, unset: "MEDI_YOUTUBE_APIKEY"},
		"no User-Agent":    {args: []string{"-project", "demo-medi"}, unset: "MEDI_APP_USERAGENT"},
		"extra argument":   {args: []string{"-project", "demo-medi", "extra"}},
		"unknown flag":     {args: []string{"-nope"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			values := goodEnv()
			delete(values, tc.unset)
			f := &fakeRefresher{}
			code, out, logs, _ := runWith(t, tc.args, values, f)
			if code != 2 || f.calls != 0 {
				t.Fatalf("code = %d, calls = %d; want 2 and no run", code, f.calls)
			}
			if strings.Contains(out+logs, "secret-") {
				t.Errorf("a key was printed: %s %s", out, logs)
			}
		})
	}
}

func TestOutcomes(t *testing.T) {
	video := videoforecast.Video{ID: "aaaaaaaaaa1", Title: "Mountain Weather Update (invented)", PublishedAt: time.Date(2026, 12, 30, 13, 0, 0, 0, time.UTC)}
	for outcome, want := range map[videoforecast.Outcome]string{
		videoforecast.Stored:        "Stored the transcript",
		videoforecast.AlreadyStored: "already stored",
		videoforecast.NoVideo:       "None of the channel",
		videoforecast.LimitReached:  "used up",
	} {
		f := &fakeRefresher{result: videoforecast.Result{Outcome: outcome, Video: video}}
		code, out, _, _ := runWith(t, []string{"-project", "demo-medi"}, goodEnv(), f)
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("%s: code = %d, out = %q", outcome, code, out)
		}
	}
}

func TestFailureLogsStatusAndExits1(t *testing.T) {
	f := &fakeRefresher{
		result: videoforecast.Result{Outcome: videoforecast.Failed, Video: videoforecast.Video{ID: "aaaaaaaaaa1"}},
		err:    errors.Join(errors.New("transcribe"), &videoforecast.StatusError{Service: "Gemini API", Status: 402}),
	}
	code, _, logs, _ := runWith(t, []string{"-project", "demo-medi"}, goodEnv(), f)
	if code != 1 || !strings.Contains(logs, "status=402") || strings.Contains(logs, "secret-") {
		t.Errorf("code = %d, logs = %q", code, logs)
	}
}

// TestBuildEndToEnd wires the real adapters to local fakes of Firestore, YouTube and Gemini: the
// first run stores the transcript, the second stops without a Gemini request.
func TestBuildEndToEnd(t *testing.T) {
	var geminiCalls int
	var hosts []string
	docs := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hosts = append(hosts, r.URL.Path)
		p := r.URL.Path
		switch {
		case p == "/yt/channels":
			_, _ = w.Write([]byte(`{"items":[{"contentDetails":{"relatedPlaylists":{"uploads":"UUtest"}}}]}`))
		case p == "/yt/playlistItems":
			_, _ = w.Write([]byte(`{"items":[{"contentDetails":{"videoId":"aaaaaaaaaa1"}}]}`))
		case p == "/yt/videos":
			_, _ = w.Write([]byte(`{"items":[{"id":"aaaaaaaaaa1","snippet":{"title":"Mountain Weather Update (invented)","publishedAt":"2026-12-30T13:00:00Z","liveBroadcastContent":"none"},"status":{"privacyStatus":"public","uploadStatus":"processed"}}]}`))
		case strings.HasPrefix(p, "/gm/models/"):
			geminiCalls++
			text, _ := json.Marshal(`{"transcript":"00:00 Invented words.","onScreenNumbers":[]}`)
			_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":` + string(text) + `}]},"finishReason":"STOP"}]}`))
		case strings.HasSuffix(p, ":beginTransaction"):
			_, _ = w.Write([]byte(`{"transaction":"tx"}`))
		case strings.HasSuffix(p, ":batchGet"):
			_, _ = w.Write([]byte(`[{"missing":"x"}]`))
		case strings.HasSuffix(p, ":commit"):
			_, _ = w.Write([]byte(`{}`))
		case r.Method == http.MethodGet:
			if !docs[p] {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write([]byte(`{}`))
		case r.Method == http.MethodPatch:
			_, _ = io.Copy(io.Discard, r.Body)
			docs[p] = true
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	cfg := &config.Config{
		App:     config.AppConfig{UserAgent: "medi-test"},
		Gemini:  config.GeminiConfig{APIKey: "k", Model: "gemini-test"},
		YouTube: config.YouTubeConfig{APIKey: "y"},
	}
	s := settings{project: "demo-medi", firestore: strings.TrimPrefix(srv.URL, "http://"), logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	svc, err := build(s, cfg, endpoints{firestore: srv.URL + "/v1/", youtube: srv.URL + "/yt", gemini: srv.URL + "/gm"})
	if err != nil {
		t.Fatal(err)
	}
	if res, err := svc.Refresh(context.Background()); err != nil || res.Outcome != videoforecast.Stored {
		t.Fatalf("first run = %v, %v", res, err)
	}
	if res, err := svc.Refresh(context.Background()); err != nil || res.Outcome != videoforecast.AlreadyStored {
		t.Fatalf("second run = %v, %v", res, err)
	}
	if geminiCalls != 1 {
		t.Errorf("Gemini calls = %d, want 1", geminiCalls)
	}
	if !docs["/v1/projects/demo-medi/databases/(default)/documents/videoTranscripts/aaaaaaaaaa1"] {
		t.Errorf("docs = %v", docs)
	}
}
