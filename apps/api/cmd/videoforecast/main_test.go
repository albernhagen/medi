package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medi/internal/areas"
	"medi/internal/config"
	"medi/internal/location"
	"medi/internal/logtest"
	"medi/internal/providers/openstreetmap"
	"medi/internal/providers/usgs"
	"medi/internal/summary"
	"medi/internal/videoforecast"
	"medi/internal/videosummary"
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
	code := run(args, env(values), &stdout, &stderr, func(settings) (tasks, error) {
		opened = true
		return tasks{transcripts: f}, nil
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
	if !strings.Contains(logs, "level=WARN") || !strings.Contains(logs, "earlier runs today may have failed") {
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
			text, _ := json.Marshal(`{"transcript":"00:00 Invented words."}`)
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
	work, err := build(s, cfg, endpoints{firestore: srv.URL + "/v1/", youtube: srv.URL + "/yt", gemini: srv.URL + "/gm"})
	if err != nil {
		t.Fatal(err)
	}
	if res, err := work.transcripts.Refresh(context.Background()); err != nil || res.Outcome != videoforecast.Stored {
		t.Fatalf("first run = %v, %v", res, err)
	}
	if res, err := work.transcripts.Refresh(context.Background()); err != nil || res.Outcome != videoforecast.AlreadyStored {
		t.Fatalf("second run = %v, %v", res, err)
	}
	if work.summaries != nil {
		t.Error("summaries are on without a Claude key")
	}
	work.record(context.Background(), true)
	if !docs["/v1/projects/demo-medi/databases/(default)/documents/jobRuns/tomer_video"] {
		t.Errorf("the run was not recorded: docs = %v", docs)
	}
	if geminiCalls != 1 {
		t.Errorf("Gemini calls = %d, want 1", geminiCalls)
	}
	if !docs["/v1/projects/demo-medi/databases/(default)/documents/videoTranscripts/aaaaaaaaaa1"] {
		t.Errorf("docs = %v", docs)
	}
}

func TestSummariesRunAfterTheTranscript(t *testing.T) {
	limit := fmt.Errorf("claude: %w", summary.ErrLimitReached)
	for name, tc := range map[string]struct {
		refreshErr, err error
		off             bool
		code, calls     int
		logs            string
	}{
		"written":             {calls: 1, logs: "video summaries run"},
		"a limit":             {err: limit, calls: 1, logs: "a limit on Claude requests was reached"},
		"a failure":           {err: errors.New("down"), code: 1, calls: 1, logs: "video summaries stopped; the next run"},
		"no Claude key":       {off: true, logs: "video summaries are off"},
		"a failed transcript": {refreshErr: errors.New("down"), code: 1, calls: 1, logs: "video transcript not stored"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			work := tasks{transcripts: &fakeRefresher{result: videoforecast.Result{Outcome: videoforecast.Stored}, err: tc.refreshErr}}
			if !tc.off {
				work.summaries = func(context.Context) (videosummary.Report, error) {
					calls++
					return videosummary.Report{Written: 2}, tc.err
				}
			}
			var out, logs bytes.Buffer
			code := run([]string{"-project", "demo-medi"}, env(goodEnv()), &out, &logs, func(settings) (tasks, error) { return work, nil })
			if code != tc.code || calls != tc.calls || !strings.Contains(logs.String(), tc.logs) {
				t.Errorf("code = %d, calls = %d, logs = %s", code, calls, logs.String())
			}
		})
	}
}

func TestRecordsWhetherTheRunWorkedAndKeepsTheExitCode(t *testing.T) {
	for name, tc := range map[string]struct {
		outcome        videoforecast.Outcome
		err, summaries error
		code           int
		worked         bool
	}{
		"stored":                  {outcome: videoforecast.Stored, worked: true},
		"already stored":          {outcome: videoforecast.AlreadyStored, worked: true},
		"no video":                {outcome: videoforecast.NoVideo, worked: true},
		"no Gemini requests left": {outcome: videoforecast.LimitReached},
		"no transcript":           {outcome: videoforecast.Failed, err: errors.New("down"), code: 1},
		"the summaries failed":    {outcome: videoforecast.Stored, summaries: errors.New("down"), code: 1},
	} {
		t.Run(name, func(t *testing.T) {
			var recorded []bool
			work := tasks{
				transcripts: &fakeRefresher{result: videoforecast.Result{Outcome: tc.outcome}, err: tc.err},
				summaries:   func(context.Context) (videosummary.Report, error) { return videosummary.Report{}, tc.summaries },
				record:      func(_ context.Context, worked bool) { recorded = append(recorded, worked) },
			}
			code := run([]string{"-project", "demo-medi"}, env(goodEnv()), io.Discard, io.Discard, func(settings) (tasks, error) { return work, nil })
			if code != tc.code || len(recorded) != 1 || recorded[0] != tc.worked {
				t.Errorf("code = %d, recorded %v; want %d and one %v", code, recorded, tc.code, tc.worked)
			}
		})
	}
}

type fakeAreas []areas.Point

func (f fakeAreas) ListPoints(context.Context, int) ([]areas.Point, int, error) { return f, 0, nil }

func TestSavedPlacesLooksUpEachPointOnce(t *testing.T) {
	calls := 0
	lookup := func(lat, _ float64) (*openstreetmap.LookupAPIResponse, error) {
		calls++
		if lat == 40 {
			return nil, errors.New("down")
		}
		var r openstreetmap.LookupAPIResponse
		r.Address.County, r.Address.State, r.Address.CountryCode = "San Juan County", "Colorado", "us"
		return &r, nil
	}
	var logs bytes.Buffer
	s := &savedPlaces{areas: fakeAreas{{Latitude: 37.9, Longitude: -107.7}, {Latitude: 37.9, Longitude: -107.7}, {Latitude: 40, Longitude: -106}},
		lookup: lookup, logger: slog.New(logtest.Handler(&logs))}
	places, complete, err := s.Places(context.Background())
	if err != nil || complete || len(places) != 1 || places[0].State != "Colorado" || calls != 2 {
		t.Errorf("Places = %v, %v, %d lookups", places, err, calls)
	}
	for _, point := range []string{"37.9", "-107.7", "40", "-106"} {
		if strings.Contains(logs.String(), point) {
			t.Errorf("a saved point (%s) is in the log: %s", point, logs.String())
		}
	}
	first, _ := s.Fingerprint(context.Background())
	reordered := &savedPlaces{areas: fakeAreas{{Latitude: 40, Longitude: -106}, {Latitude: 37.9, Longitude: -107.7}}}
	if again, err := reordered.Fingerprint(context.Background()); err != nil || again != first || len(first) != 64 {
		t.Errorf("fingerprint of the same points = %q, want %q", again, first)
	}
	s = &savedPlaces{areas: fakeAreas{{Latitude: 40, Longitude: -106}}, lookup: lookup, logger: s.logger}
	if other, _ := s.Fingerprint(context.Background()); other == first {
		t.Error("other points share a fingerprint")
	}
	if _, _, err := s.Places(context.Background()); err == nil {
		t.Error("no point could be looked up, and no error")
	}
}

func TestSavedPlacesAFailedLookupIsNeverDoneNorInTheLog(t *testing.T) {
	const url = "https://nominatim.openstreetmap.org/reverse?lat=37.898900&lon=-107.712800"
	for name, tc := range map[string]struct {
		answer *openstreetmap.LookupAPIResponse
		err    error
		reason string
	}{
		"a status":       {err: errors.New("fetch returned status 403: " + url), reason: "status 403"},
		"no connection":  {err: fmt.Errorf("failed to fetch: Get %q: timeout", url), reason: "no usable answer"},
		"no answer":      {reason: "no usable answer"},
		"names no state": {answer: &openstreetmap.LookupAPIResponse{}, reason: "no state or country"},
	} {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			s := &savedPlaces{areas: fakeAreas{{Latitude: 37.4833, Longitude: -106.8021}, {Latitude: 37.8989, Longitude: -107.7128}},
				logger: slog.New(logtest.Handler(&logs)),
				lookup: func(lat, _ float64) (*openstreetmap.LookupAPIResponse, error) {
					if lat > 37.5 {
						return tc.answer, tc.err
					}
					return inColorado("Mineral County"), nil
				}}
			places, complete, err := s.Places(context.Background())
			if err != nil || complete || len(places) != 1 {
				t.Errorf("Places = %v, complete %v, %v; want one place, and not complete", places, complete, err)
			}
			s = &savedPlaces{areas: fakeAreas{{Latitude: 37.8989, Longitude: -107.7128}}, lookup: s.lookup, logger: s.logger}
			_, complete, err = s.Places(context.Background())
			if out := fmt.Sprint(logs.String(), err); complete || !strings.Contains(out, tc.reason) || strings.Contains(out, "37.4") || strings.Contains(out, "106.8") || strings.Contains(out, "37.8") || strings.Contains(out, "107.7") {
				t.Errorf("complete %v, logs and error = %s; want %q and no point", complete, out, tc.reason)
			}
		})
	}
}

func inColorado(county string) *openstreetmap.LookupAPIResponse {
	var r openstreetmap.LookupAPIResponse
	r.Address.County, r.Address.State, r.Address.CountryCode = county, "Colorado", "us"
	return &r
}

type lookupFunc func(lat, lon float64) (*openstreetmap.LookupAPIResponse, error)

func (f lookupFunc) Lookup(lat, lon float64) (*openstreetmap.LookupAPIResponse, error) {
	return f(lat, lon)
}

type flatEarth struct{}

func (flatEarth) GetElevationPoint(_, _ float64) (*usgs.ElevationPointAPIResponse, error) {
	return &usgs.ElevationPointAPIResponse{Value: 11000}, nil
}

func (flatEarth) GetTimezone(_, _ float64) (string, error) { return "America/Denver", nil }

// The digest reads the key of the point location.Service gives it, and so does the page (cmd/digest's
// videoFor, cmd/api's handleGetAreaVideoSummary). The job looks points up itself.
func TestTheJobAndTheDigestUseTheSameKeyForAPointInOurayCounty(t *testing.T) {
	// Red Mountain Pass, as a map click saves it.
	point := areas.Point{Latitude: 37.898904999, Longitude: -107.712804999}
	var asked [][2]float64
	lookup := lookupFunc(func(lat, lon float64) (*openstreetmap.LookupAPIResponse, error) {
		asked = append(asked, [2]float64{lat, lon})
		return inColorado("Ouray County"), nil
	})
	quiet := slog.New(slog.DiscardHandler)
	places, complete, err := (&savedPlaces{areas: fakeAreas{point}, lookup: lookup, logger: quiet}).Places(context.Background())
	if err != nil || !complete || len(places) != 1 {
		t.Fatalf("Places = %v, %v, %v", places, complete, err)
	}
	digestPoint, err := location.NewLocationServiceWithProviders(quiet, flatEarth{}, nil, lookup, flatEarth{}).GetForecastPoint(point.Latitude, point.Longitude)
	if err != nil {
		t.Fatal(err)
	}
	place, ok := videosummary.PlaceOf(digestPoint.Location)
	want := videosummary.Place{County: "Ouray County", State: "Colorado", Country: "US"}
	if !ok || place != want || videosummary.Key("aaaaaaaaaa1", place) != videosummary.Key("aaaaaaaaaa1", places[0]) {
		t.Errorf("the digest's place = %+v, the job's = %+v; want %+v for both", place, places[0], want)
	}
	if len(asked) != 2 || asked[0] != asked[1] {
		t.Errorf("points looked up = %v, want the same one twice", asked)
	}
}
