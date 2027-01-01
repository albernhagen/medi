package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"medi/internal/summary"
	"medi/internal/videoforecast"
	"medi/internal/videosummary"
)

// The values of the video scenario.
const (
	// videoNew is a video that came out this morning, with a good summary.
	videoNew = "new"
	// videoNone is a channel with no forecast video.
	videoNone = "none"
	// videoOld is a newest video over videosummary.MaxAge old: too old for a new summary, and for the email.
	videoOld = "old"
	// videoBad is a new video whose takeaway holds an amount nobody says in it, in every answer. Medi must
	// refuse it and show the other lines.
	videoBad = "bad"
)

const uploadsPlaylist = "UUmade-up-uploads"

// video is the channel's newest forecast video in the scenario. Its ID is made from its day and scenario, so
// the job sees a new video when either changes.
func (p *proxy) video() (id string, published time.Time, ok bool) {
	published = issued(p.now(), zoneOf("America/Denver"))
	scenario := p.scenario("video")
	switch scenario {
	case videoNone:
		return "", time.Time{}, false
	case videoOld:
		published = published.AddDate(0, 0, -9)
	}
	return "mk" + published.Format("20060102") + scenario[:1], published, true
}

func (p *proxy) videoChannel(w http.ResponseWriter, r *http.Request) {
	items := []map[string]any{}
	if r.URL.Query().Get("forHandle") == "@"+videoforecast.ChannelHandle {
		items = append(items, map[string]any{"contentDetails": map[string]any{"relatedPlaylists": map[string]any{"uploads": uploadsPlaylist}}})
	}
	writeJSON(w, map[string]any{"items": items})
}

// otherVideo is an upload that is not a forecast, so the channel is never empty.
const otherVideo = "mkothervid0"

func (p *proxy) videoUploads(w http.ResponseWriter, _ *http.Request) {
	items := []map[string]any{{"contentDetails": map[string]any{"videoId": otherVideo}}}
	if id, _, ok := p.video(); ok {
		items = append(items, map[string]any{"contentDetails": map[string]any{"videoId": id}})
	}
	writeJSON(w, map[string]any{"items": items})
}

func (p *proxy) videoDetails(w http.ResponseWriter, r *http.Request) {
	id, published, ok := p.video()
	items := []map[string]any{}
	add := func(id, title string, at time.Time) {
		items = append(items, map[string]any{
			"id":      id,
			"snippet": map[string]any{"title": title, "publishedAt": at.UTC().Format(time.RFC3339), "liveBroadcastContent": "none"},
			"status":  map[string]any{"privacyStatus": "public", "uploadStatus": "processed"},
		})
	}
	for _, asked := range list(r.URL.Query(), "id") {
		switch {
		case asked == otherVideo:
			add(otherVideo, "Made-up video that is not a forecast", p.now().AddDate(0, 0, -1))
		case ok && asked == id:
			add(id, "Mountain Weather Update (made up for testing)", published)
		}
	}
	writeJSON(w, map[string]any{"items": items})
}

// madeUpTranscript is written for this tool. It is nobody's words, and says so.
const madeUpTranscript = `00:00 This is a made-up transcript for testing Medi. Nobody said any of this, and it is not a forecast.
00:20 It is dry today across the mountains of the US and Canada. The next storm starts tomorrow and lasts 3 days.
01:10 I like 10 to 18 inches on the high passes by the end of it, from Colorado and Wyoming to Washington, British Columbia and Alberta. That only happens if the low stays to the south, and I am not sure of it yet.
02:30 Compared to yesterday the storm is about 6 hours slower.
03:00 Ahead of it, gusts near 45 miles an hour on the ridges, and it turns colder behind it.
03:30 Away from the high passes it is less, 3 to 5 inches in the lower ranges.`

// transcript answers for Gemini, whatever the model.
func (p *proxy) transcript(w http.ResponseWriter, r *http.Request) {
	if !strings.HasSuffix(r.PathValue("call"), ":generateContent") {
		p.unmockedRequest(w, r)
		return
	}
	text, err := json.Marshal(map[string]string{"transcript": madeUpTranscript})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{
		"candidates": []map[string]any{{
			"content": map[string]any{"parts": []map[string]any{{"text": string(text)}}}, "finishReason": "STOP",
		}},
		"usageMetadata": map[string]any{"promptTokenCount": 1000, "candidatesTokenCount": 200, "thoughtsTokenCount": 0},
	})
}

// videoAnswer is Claude's made-up summary of madeUpTranscript. Every amount in it is in the transcript, or
// Medi refuses it. In the bad scenario one is not.
func (p *proxy) videoAnswer() any {
	_, published, _ := p.video()
	first, last := published.AddDate(0, 0, 1).Format("Jan 2"), published.AddDate(0, 0, 3).Format("Jan 2")
	takeaway := fmt.Sprintf("The next storm is %s to %s, and he is not sure of the amounts yet.", first, last)
	if p.scenario("video") == videoBad {
		takeaway = "The next storm brings 77 inches to the high passes."
	}
	return map[string]any{
		"covered":            true,
		"takeaway":           takeaway,
		"storms":             []map[string]string{{"when": first + " to " + last, "what": "The storm he is watching for the high passes."}},
		"amounts":            "10 to 18 inches on the high passes by the end of the storm.",
		"dependsOn":          `Only if the low stays to the south: "I am not sure of it yet".`,
		"changed":            "The storm is about 6 hours slower than the day before.",
		"windAndTemperature": "Gusts near 45 miles an hour on the ridges, then colder behind the storm.",
		"restOfState":        "3 to 5 inches in the lower ranges, away from the high passes.",
	}
}

// conditionsAnswer is Claude's made-up conditions summary. Medi takes out any slope the avalanche forecast
// doesn't rate Low or Moderate.
var conditionsAnswer = map[string]any{
	"summary": "Made-up summary for testing. It is dry today, and the next storm starts tomorrow with 10 to 18 in on the highest passes. " +
		"Wind slabs on shaded slopes near and above treeline are the main concern.",
	"ride":  []map[string]any{{"aspects": []string{"S", "SW", "W"}, "bands": []string{"below"}, "reason": "Rated lower, with no listed problem."}},
	"watch": []string{"Wind picking up on the ridges this evening."},
	"gaps":  []string{},
}

// claude picks the answer by the system prompt, which it reads from Medi's own packages. Medi adds to the
// video's when it asks again after a refused takeaway.
func (p *proxy) claude(w http.ResponseWriter, r *http.Request) {
	var ask struct {
		System string `json:"system"`
	}
	if err := json.NewDecoder(r.Body).Decode(&ask); err != nil {
		badRequest(w, err)
		return
	}
	var answer any
	switch {
	case ask.System == summary.SystemPrompt:
		answer = conditionsAnswer
	case strings.HasPrefix(ask.System, videosummary.SystemPrompt):
		answer = p.videoAnswer()
	default:
		p.unknown(w, r, "a system prompt it doesn't know")
		return
	}
	text, err := json.Marshal(answer)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{
		"content":     []map[string]string{{"type": "text", "text": string(text)}},
		"stop_reason": "end_turn", "usage": map[string]int{"input_tokens": 1000, "output_tokens": 200},
	})
}
