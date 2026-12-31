package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"medi/internal/summary"
	"medi/internal/videoforecast"
	"medi/internal/videosummary"
)

// The video scenarios, POST /_mock/set?key=video&value=...
const (
	videoNew  = "new"  // a video from this morning
	videoNone = "none" // uploads, but no Mountain Weather Update among them
	videoOld  = "old"  // the newest video is three days old
	videoBad  = "bad"  // a new video, and a summary with a number its transcript lacks
)

var videoScenarios = []string{videoNew, videoNone, videoOld, videoBad}

// set changes a scenario. Setting the video again, even to the same value, is a new upload.
func (a *answers) set(key, value string) error {
	if key != "video" || !slices.Contains(videoScenarios, value) {
		return fmt.Errorf("the one key is video, with a value of %s", strings.Join(videoScenarios, ", "))
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.video, a.setAt = value, a.now()
	a.sets++
	return nil
}

func (a *answers) state() (settings map[string]string, pushes []push) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return map[string]string{"video": a.video}, append([]push{}, a.pushes...)
}

// upload is the scenario's newest video. Each morning brings a new one, and so does each setting.
func (a *answers) upload() (scenario string, v videoforecast.Video) {
	a.mu.Lock()
	scenario, set, sets := a.video, a.setAt, a.sets
	a.mu.Unlock()
	at := a.issued(a.denver)
	if set.After(at) {
		at = set.UTC()
	}
	at = at.Truncate(time.Microsecond)
	title := "Made-Up Mountain Weather Update " + at.In(a.denver).Format("Jan 2")
	switch scenario {
	case videoOld:
		at = at.AddDate(0, 0, -3)
	case videoNone:
		title = "Made-up ski gear talk"
	}
	// 11 characters, as a YouTube ID has.
	return scenario, videoforecast.Video{ID: fmt.Sprintf("mk%s-%02d", at.In(a.denver).Format("060102"), sets%100), Title: title, PublishedAt: at}
}

// youtube is the Data API's three reads: the channel, its uploads and the videos.
func (a *answers) youtube(w http.ResponseWriter, r *http.Request) bool {
	_, v := a.upload()
	var item map[string]any
	switch r.URL.Path {
	case "/youtube/v3/channels":
		item = map[string]any{"contentDetails": map[string]any{"relatedPlaylists": map[string]string{"uploads": "mock-uploads"}}}
	case "/youtube/v3/playlistItems":
		item = map[string]any{"contentDetails": map[string]string{"videoId": v.ID}}
	case "/youtube/v3/videos":
		item = map[string]any{"id": v.ID, "snippet": map[string]any{"title": v.Title, "publishedAt": v.PublishedAt, "liveBroadcastContent": "none"},
			"status": map[string]string{"privacyStatus": "public", "uploadStatus": "processed"}}
	default:
		return false
	}
	writeJSON(w, map[string]any{"items": []any{item}})
	return true
}

// transcript is made up, and says so. videoTexts may use only the numbers in it.
const transcript = `00:00 This is a made-up transcript for local tests. Nobody said it, and it is not a forecast.
00:20 Colorado is dry today. Snow reaches the San Juans tomorrow evening, 10 to 16 inches at Red Mountain Pass over three days, and 6 to 12 inches near Berthoud Pass.
01:10 Washington gets the storm first: 12 to 20 inches at Snoqualmie Pass, if it stays cold enough, which I'm not sure of.
01:50 Wyoming sees 8 to 14 inches in the Tetons.
02:20 British Columbia: 20 to 35 centimeters at Rogers Pass. Alberta gets less, about 5 to 10 centimeters near Banff.
03:00 That is the end of the made-up transcript.`

// videoTexts are the video summaries by state or province.
var videoTexts = map[string]string{
	"Colorado":         "Made-up summary: dry at first, then 10 to 16 inches at Red Mountain Pass over three days and 6 to 12 inches near Berthoud Pass.",
	"Washington":       "Made-up summary: 12 to 20 inches at Snoqualmie Pass, if it stays cold enough, which he isn't sure of.",
	"Wyoming":          "Made-up summary: 8 to 14 inches in the Tetons.",
	"British Columbia": "Made-up summary: 20 to 35 centimeters at Rogers Pass.",
	"Alberta":          "Made-up summary: less snow here, about 5 to 10 centimeters near Banff.",
}

// badNumber is an amount the transcript doesn't hold, so the app must refuse a summary with it.
const badNumber = " Made up: 77 inches."

// gemini writes the transcript, for any model.
func (a *answers) gemini(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/v1beta/models/") || !strings.HasSuffix(r.URL.Path, ":generateContent") {
		return false
	}
	text, _ := json.Marshal(map[string]string{"transcript": transcript})
	writeJSON(w, map[string]any{
		"candidates":    []any{map[string]any{"content": map[string]any{"parts": []any{map[string]string{"text": string(text)}}}, "finishReason": "STOP"}},
		"usageMetadata": map[string]int{"promptTokenCount": 1000, "candidatesTokenCount": 200, "thoughtsTokenCount": 0},
	})
	return true
}

// maxPromptBytes is more than the app sends: 64 KB, JSON-escaped.
const maxPromptBytes = 1 << 20

// claude answers by the system prompt. A prompt it doesn't know has no stand-in, so a new use of Claude
// shows up as unmocked.
func (a *answers) claude(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost || r.URL.Path != "/v1/messages" {
		return false
	}
	var request struct {
		System   string `json:"system"`
		Messages []struct {
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, maxPromptBytes)).Decode(&request); err != nil || len(request.Messages) != 1 {
		return badRequest(w, "not a Messages API request with one message")
	}
	var answer any
	switch request.System {
	case summary.SystemPrompt:
		answer = map[string]any{
			"summary": "Made-up summary for local tests: quiet today, with a storm on days 2 to 4. The models disagree on how much snow it brings.",
			"ride":    []any{map[string]any{"aspects": []string{"S", "SW", "W"}, "bands": []string{"below"}, "reason": "Quiet slopes before the storm."}},
			"watch":   []string{"Wind picking up tomorrow evening.", "Fresh drifts below ridges."},
			"gaps":    []string{},
		}
	case videosummary.SystemPrompt:
		answer = a.videoAnswer(request.Messages[0].Content)
	default:
		return false
	}
	text, _ := json.Marshal(answer)
	writeJSON(w, map[string]any{"content": []any{map[string]string{"type": "text", "text": string(text)}}, "stop_reason": "end_turn",
		"usage": map[string]int{"input_tokens": 1000, "output_tokens": 100}})
	return true
}

// videoAnswer reads the area from the prompt's first line, "Area: {"county":...,"state":...}".
func (a *answers) videoAnswer(prompt string) map[string]any {
	first, _, _ := strings.Cut(prompt, "\n")
	var area videosummary.Place
	_ = json.Unmarshal([]byte(strings.TrimPrefix(first, "Area: ")), &area)
	text, covered := videoTexts[area.State]
	if scenario, _ := a.upload(); scenario == videoBad && covered {
		text += badNumber
	}
	return map[string]any{"covered": covered, "summary": text}
}

// push is one Web Push message the stand-in took. The body is encrypted, so only its size is kept.
type push struct {
	Path  string            `json:"path"`
	At    time.Time         `json:"at"`
	Bytes int64             `json:"bytes"`
	Head  map[string]string `json:"headers"`
}

// webPush takes a push as Google's service does, and keeps it for the log.
func (a *answers) webPush(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	size, _ := io.Copy(io.Discard, io.LimitReader(r.Body, maxPromptBytes))
	head := map[string]string{}
	for _, name := range []string{"TTL", "Urgency", "Topic", "Content-Encoding"} {
		if v := r.Header.Get(name); v != "" {
			head[name] = v
		}
	}
	a.mu.Lock()
	a.pushes = append(a.pushes, push{Path: r.URL.Path, At: a.now().UTC(), Bytes: size, Head: head})
	if len(a.pushes) > maxPushes {
		a.pushes = a.pushes[len(a.pushes)-maxPushes:]
	}
	a.mu.Unlock()
	w.Header().Set("Location", "https://fcm.googleapis.com/mock-message")
	w.WriteHeader(http.StatusCreated)
	return true
}
