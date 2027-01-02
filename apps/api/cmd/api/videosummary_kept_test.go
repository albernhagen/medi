package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"medi/internal/summary"
	"medi/internal/types"
	"medi/internal/videoforecast"
	"medi/internal/videosummary"
)

// MEDI-907: a saved area's Tomer tab vanished whenever the newest video had no summary in the newest format.
// These ask the route, with the real service over stores in memory. Every text here is invented.

// keptVideos holds the stored videos, newest first, and the summaries.
type keptVideos struct {
	videos    []videoforecast.Video
	summaries map[string]videosummary.Summary
	err       error
}

func (k *keptVideos) Newest(context.Context) (videoforecast.Transcript, bool, error) {
	if k.err != nil || len(k.videos) == 0 {
		return videoforecast.Transcript{}, false, k.err
	}
	return videoforecast.Transcript{Video: k.videos[0], Text: "00:00 Invented talk."}, true, nil
}

func (k *keptVideos) Recent(_ context.Context, limit int) ([]videoforecast.Video, error) {
	return k.videos[:min(limit, len(k.videos))], k.err
}

func (k *keptVideos) Get(_ context.Context, key string) (videosummary.Summary, bool, error) {
	s, ok := k.summaries[key]
	return s, ok, k.err
}

func (k *keptVideos) Find(_ context.Context, keys []string) (map[string]videosummary.Summary, error) {
	out := map[string]videosummary.Summary{}
	for _, key := range keys {
		if s, ok := k.summaries[key]; ok {
			out[key] = s
		}
	}
	return out, k.err
}

func (k *keptVideos) Put(_ context.Context, s videosummary.Summary) error {
	k.summaries[videosummary.Key(s.VideoID, s.Place)] = s
	return nil
}

func (k *keptVideos) OfVideo(_ context.Context, id string) (out []videosummary.Summary, err error) {
	for _, s := range k.summaries {
		if s.VideoID == id {
			out = append(out, s)
		}
	}
	return out, k.err
}

func (k *keptVideos) Progress(context.Context, string) (videosummary.Progress, error) {
	return videosummary.Progress{Asks: 1}, nil
}
func (k *keptVideos) PutProgress(context.Context, string, videosummary.Progress) error { return nil }

// askedClaude counts requests and answers them all the same way.
type askedClaude struct {
	calls int
	text  string
	err   error
}

func (c *askedClaude) Summarize(context.Context, summary.Request) (summary.Result, error) {
	c.calls++
	return summary.Result{Text: c.text}, c.err
}

func TestGetAreaVideoSummary_GivenSomethingStored_ThenTheNewestOfItWithItsDateAndNoClaudeRequest(t *testing.T) {
	now := time.Date(2026, 12, 31, 23, 0, 0, 0, time.UTC)
	day := func(d int, id string) videoforecast.Video {
		return videoforecast.Video{ID: id, Title: "Mountain Weather Update", PublishedAt: time.Date(2026, 12, d, 17, 6, 0, 0, time.UTC)}
	}
	newest, before, older := day(31, "aaaaaaaaa31"), day(30, "aaaaaaaaa30"), day(20, "aaaaaaaaa20")
	ouray := videosummary.Place{County: "Ouray County", State: "Colorado", Country: "US"}
	telluride := videosummary.Place{County: "San Miguel County", State: "Colorado", Country: "US"}
	steamboat := videosummary.Place{County: "Routt County", State: "Colorado", Country: "US"}
	said := func(v videoforecast.Video, p videosummary.Place, format int, text string) videosummary.Summary {
		return videosummary.Summary{VideoID: v.ID, Place: p, Format: format, Content: videosummary.Content{Takeaway: text}}
	}
	const current = videosummary.CurrentFormat

	for name, tc := range map[string]struct {
		videos []videoforecast.Video
		stored []videosummary.Summary
		// want is the text shown, and from the video it is from; empty for none.
		want, from string
		// newer is the newer video linked beside it; empty for none.
		newer string
	}{
		"the newest video's summary": {videos: []videoforecast.Video{newest, before},
			stored: []videosummary.Summary{said(newest, ouray, current, "New."), said(before, ouray, current, "Old.")}, want: "New.", from: newest.ID},
		"an earlier format of it": {videos: []videoforecast.Video{newest, before},
			stored: []videosummary.Summary{said(newest, ouray, 2, "Earlier wording."), said(newest, telluride, current, "Next door.")}, want: "Earlier wording.", from: newest.ID},
		"a new video, not written yet": {videos: []videoforecast.Video{newest, before, older},
			stored: []videosummary.Summary{said(before, ouray, current, "Yesterday's."), said(older, ouray, current, "Older.")}, want: "Yesterday's.", from: before.ID, newer: newest.ID},
		"a refused county beside one in its region": {videos: []videoforecast.Video{newest, before},
			stored: []videosummary.Summary{{VideoID: newest.ID, Place: ouray, Format: current, Failures: 2}, said(newest, telluride, current, "Next door."), said(before, ouray, current, "Yesterday's.")},
			want:   "Next door.", from: newest.ID},
		"a county elsewhere in the state is not borrowed from": {videos: []videoforecast.Video{newest, before},
			stored: []videosummary.Summary{said(newest, steamboat, current, "Up north."), said(before, ouray, current, "Yesterday's.")}, want: "Yesterday's.", from: before.ID, newer: newest.ID},
		// Since format 4 a summary is for the whole region (ADR-0975).
		"an earlier format for the region is borrowed": {videos: []videoforecast.Video{newest, before},
			stored: []videosummary.Summary{said(newest, telluride, 4, "Next door, old rules."), said(before, ouray, current, "Yesterday's.")}, want: "Next door, old rules.", from: newest.ID},
		"a format for one county is not borrowed": {videos: []videoforecast.Video{newest, before},
			stored: []videosummary.Summary{said(newest, telluride, 3, "For Telluride."), said(before, ouray, current, "Yesterday's.")}, want: "Yesterday's.", from: before.ID, newer: newest.ID},
		"the region's earlier one, last": {videos: []videoforecast.Video{newest, before},
			stored: []videosummary.Summary{said(before, telluride, current, "Next door, yesterday.")}, want: "Next door, yesterday.", from: before.ID, newer: newest.ID},
		"a video of 11 days ago, the newest there is": {videos: []videoforecast.Video{older},
			stored: []videosummary.Summary{said(older, ouray, current, "Older.")}, want: "Older.", from: older.ID},
	} {
		t.Run(name, func(t *testing.T) {
			kept := &keptVideos{videos: tc.videos, summaries: map[string]videosummary.Summary{}}
			for _, s := range tc.stored {
				_ = kept.Put(context.Background(), s)
			}
			claude := &askedClaude{err: errors.New("down")}
			body := askKept(t, kept, claude, now)
			if body.Summary != tc.want || body.Video == nil || body.Video.URL != videoforecast.WatchURL(tc.from) {
				t.Errorf("summary = %q of %+v, want %q of %s", body.Summary, body.Video, tc.want, tc.from)
			}
			if got := body.NewestVideo; (got == nil) != (tc.newer == "") || got != nil && got.URL != videoforecast.WatchURL(tc.newer) {
				t.Errorf("newer video = %+v, want %q", got, tc.newer)
			}
			if claude.calls != 0 {
				t.Errorf("%d Claude requests, want none", claude.calls)
			}
		})
	}
	t.Run("nothing stored: Claude is asked, and its failure leaves the newest video to link to", func(t *testing.T) {
		claude := &askedClaude{err: summary.ErrLimitReached}
		body := askKept(t, &keptVideos{videos: []videoforecast.Video{newest, before}, summaries: map[string]videosummary.Summary{}}, claude, now)
		if body.Video != nil || body.Summary != "" || claude.calls != 1 {
			t.Errorf("body = %+v, %d requests", body, claude.calls)
		}
		if body.NewestVideo == nil || body.NewestVideo.URL != videoforecast.WatchURL(newest.ID) || !body.NewestVideo.PublishedAt.Equal(newest.PublishedAt) {
			t.Errorf("newest video = %+v, want %s", body.NewestVideo, newest.ID)
		}
	})
}

// askKept opens a saved area in Ouray County and returns what the route answers.
func askKept(t *testing.T, kept *keptVideos, claude summary.Summarizer, now time.Time) keptAnswer {
	t.Helper()
	point := testPoint()
	point.Location = types.LocationInfo{County: "Ouray County", State: "Colorado", CountryCode: "us"}
	app, id := newGlanceTestApp(t, &stubLocationService{fp: point}, &stubTodayService{}, &stubAvalancheService{})
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	app.videoSummaries = videosummary.NewService(kept, kept, videosummary.NewWriter(func(int) summary.Summarizer { return claude }, quiet), func() time.Time { return now })
	w := areasRequest(app, http.MethodGet, "/areas/"+id+"/video-summary", tokenFor("uid-1"), "")
	var body keptAnswer
	if err := json.Unmarshal(w.Body.Bytes(), &body); w.Code != http.StatusOK || err != nil {
		t.Fatalf("code = %d, body = %s", w.Code, w.Body)
	}
	return body
}

// keptAnswer is the part of the answer these tests read.
type keptAnswer struct {
	Summary     string     `json:"summary"`
	Video       *AreaVideo `json:"video"`
	NewestVideo *AreaVideo `json:"newestVideo"`
}
