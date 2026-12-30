// Package videoforecast keeps a transcript of Chris Tomer's newest "Mountain Weather Update" video
// (MEDI-420, ADR-0146). Refresh finds the channel's newest matching upload through the Uploads port
// (the YouTube Data API), asks the Transcriber port (Gemini) for its transcript and the numbers shown
// on screen, and keeps them through the Store port (Firestore).
//
// Refresh is safe to run many times a day. It stops before any Gemini request when the newest video
// is already stored, and it sends at most MaxAttemptsPerDay Gemini requests a UTC day in all, counted
// in the Store, so a video that keeps failing costs at most that many a day. A failed or cut-off
// answer stores nothing, so the last stored transcript stays.
//
// The package has no network, database or framework imports; its adapters live in
// internal/providers/youtube, internal/providers/gemini and internal/videoforecast/firestorevideos.
package videoforecast

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// ChannelHandle is the YouTube channel the videos come from, without its @.
const ChannelHandle = "TheChristomer"

// TitleMatch is the text a video's title must hold, in any case, to be a forecast video.
const TitleMatch = "mountain weather update"

// MaxAttemptsPerDay caps the Gemini requests sent per UTC day, retries and every video included. It
// bounds the spend: a 27-minute video was about 137,000 tokens in and 16,000 out on gemini-3.8-flash.
const MaxAttemptsPerDay = 3

// UploadsToRead is how many of the channel's newest uploads are read to find a match: one page of the
// YouTube Data API.
const UploadsToRead = 50

// Limits on what is stored, so one answer can't fill a Firestore document (1 MiB).
const (
	MaxTranscriptBytes = 512 << 10
	MaxNumbers         = 200
	MaxNumberBytes     = 200
	MaxTitleBytes      = 300
)

// Video is one upload on the channel.
type Video struct {
	ID          string
	Title       string
	PublishedAt time.Time
}

// Number is one figure the video shows on screen, such as a town on a snowfall map and its amount.
type Number struct {
	Label string
	Value string
}

// Answer is the Transcriber's answer for one video.
type Answer struct {
	Text    string
	Numbers []Number
	// Complete is true only when the model finished on its own: not cut off at the token cap, not
	// blocked.
	Complete bool
	// FinishReason is the model's reason for stopping, for the log.
	FinishReason   string
	InputTokens    int
	OutputTokens   int
	ThinkingTokens int
}

// Transcript is what the Store keeps for one video.
type Transcript struct {
	Video    Video
	Text     string
	Numbers  []Number
	Model    string
	StoredAt time.Time
}

// Uploads lists the channel's newest public uploads that can be watched now (no upcoming premieres
// or live streams), newest first or in any order.
type Uploads interface {
	Newest(ctx context.Context, handle string, max int) ([]Video, error)
}

// Transcriber asks a model for one video's transcript. The video is given by its public YouTube
// address; the model reads it there, Medi never fetches it.
type Transcriber interface {
	Transcribe(ctx context.Context, videoURL, prompt string) (Answer, error)
	Model() string
}

// Store keeps transcripts and the day's Gemini request count.
type Store interface {
	// Has reports whether a transcript of the video is stored.
	Has(ctx context.Context, videoID string) (bool, error)
	// Put stores a transcript, replacing any for the same video.
	Put(ctx context.Context, t Transcript) error
	// TakeAttempt records one request on day (YYYY-MM-DD, UTC) if fewer than limit are recorded, and
	// returns the count with it. At the limit it returns ErrLimitReached and records nothing.
	TakeAttempt(ctx context.Context, day string, limit int) (int, error)
}

// ErrLimitReached means the day's Gemini requests are used up.
var ErrLimitReached = errors.New("videoforecast: daily Gemini request limit reached")

// ErrNoTranscript means the model's answer was cut off, blocked or empty, so nothing was stored.
var ErrNoTranscript = errors.New("videoforecast: no usable transcript in the answer")

// StatusError is an HTTP error answer from an outside service. It never holds the request's URL or
// key, so it is safe to log.
type StatusError struct {
	Service string
	Status  int
}

func (e *StatusError) Error() string { return fmt.Sprintf("%s answered HTTP %d", e.Service, e.Status) }

// videoID is the form of a YouTube video ID. Checking it keeps the watch address and the Firestore
// document ID safe.
var videoID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// ValidVideoID reports whether id has the form of a YouTube video ID.
func ValidVideoID(id string) bool { return videoID.MatchString(id) }

// WatchURL is the public YouTube address of a video, which the Transcriber passes to the model.
func WatchURL(id string) string { return "https://www.youtube.com/watch?v=" + id }

// Prompt asks the model for the transcript and the on-screen numbers as JSON.
const Prompt = `Transcribe this weather forecast video in full, in English, as plain text with a timestamp (mm:ss) at the start of each paragraph. Leave out filler words and sponsor messages.
Also list every number the video shows on screen, such as snowfall amounts on a map: give each as a label (the place or item and the period, if shown) and a value (the number with its unit or range, as shown).
Answer with JSON only: {"transcript": "...", "onScreenNumbers": [{"label": "...", "value": "..."}]}.`

// Outcome says what one Refresh did.
type Outcome string

const (
	// Stored means a new transcript was stored.
	Stored Outcome = "stored"
	// AlreadyStored means the newest video was stored before; no Gemini request was made.
	AlreadyStored Outcome = "already stored"
	// NoVideo means none of the newest uploads is a Mountain Weather Update.
	NoVideo Outcome = "no matching video"
	// LimitReached means the day's Gemini requests are used up; no request was made.
	LimitReached Outcome = "daily limit reached"
	// Failed means a step failed; Refresh's error says which. Nothing was stored.
	Failed Outcome = "failed"
)

// Result is what one Refresh did, and for which video.
type Result struct {
	Outcome Outcome
	Video   Video
}

// Service refreshes the stored transcript.
type Service struct {
	uploads     Uploads
	transcriber Transcriber
	store       Store
	now         func() time.Time
}

// NewService returns a Service. A nil now means time.Now.
func NewService(uploads Uploads, transcriber Transcriber, store Store, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{uploads: uploads, transcriber: transcriber, store: store, now: now}
}

// Refresh stores a transcript of the newest matching video unless it is stored already. On any error
// it stores nothing and returns Failed with the error; what was stored before stays.
func (s *Service) Refresh(ctx context.Context) (Result, error) {
	uploads, err := s.uploads.Newest(ctx, ChannelHandle, UploadsToRead)
	if err != nil {
		return Result{Outcome: Failed}, fmt.Errorf("list the channel's uploads: %w", err)
	}
	video, ok := Newest(uploads)
	if !ok {
		return Result{Outcome: NoVideo}, nil
	}
	result := Result{Outcome: Failed, Video: video}
	stored, err := s.store.Has(ctx, video.ID)
	if err != nil {
		return result, fmt.Errorf("check the stored transcripts: %w", err)
	}
	if stored {
		result.Outcome = AlreadyStored
		return result, nil
	}
	if _, err := s.store.TakeAttempt(ctx, s.now().UTC().Format(time.DateOnly), MaxAttemptsPerDay); err != nil {
		if errors.Is(err, ErrLimitReached) {
			result.Outcome = LimitReached
			return result, nil
		}
		return result, fmt.Errorf("count today's Gemini requests: %w", err)
	}
	answer, err := s.transcriber.Transcribe(ctx, WatchURL(video.ID), Prompt)
	if err != nil {
		return result, fmt.Errorf("transcribe video %s: %w", video.ID, err)
	}
	transcript, err := Check(video, answer)
	if err != nil {
		return result, fmt.Errorf("transcribe video %s: %w", video.ID, err)
	}
	transcript.Model = s.transcriber.Model()
	transcript.StoredAt = s.now().UTC()
	if err := s.store.Put(ctx, transcript); err != nil {
		return result, fmt.Errorf("store the transcript of %s: %w", video.ID, err)
	}
	result.Outcome = Stored
	return result, nil
}

// Newest returns the most recently published video whose title holds TitleMatch and whose ID is
// valid; false when there is none.
func Newest(videos []Video) (Video, bool) {
	var best Video
	found := false
	for _, v := range videos {
		if !ValidVideoID(v.ID) || !strings.Contains(strings.ToLower(v.Title), TitleMatch) {
			continue
		}
		if !found || v.PublishedAt.After(best.PublishedAt) {
			best, found = v, true
		}
	}
	if found {
		best.Title = cut(best.Title, MaxTitleBytes)
	}
	return best, found
}

// Check turns a complete answer into a Transcript. A cut-off, blocked or empty answer, or one over
// MaxTranscriptBytes, is ErrNoTranscript. Numbers with an empty label or value are dropped; the rest
// are cut to MaxNumbers of at most MaxNumberBytes each.
func Check(video Video, a Answer) (Transcript, error) {
	if !a.Complete {
		return Transcript{}, fmt.Errorf("%w: the answer stopped early (%s)", ErrNoTranscript, a.FinishReason)
	}
	text := strings.TrimSpace(a.Text)
	if text == "" {
		return Transcript{}, fmt.Errorf("%w: the transcript is empty", ErrNoTranscript)
	}
	if len(text) > MaxTranscriptBytes {
		return Transcript{}, fmt.Errorf("%w: the transcript is %d bytes, over %d", ErrNoTranscript, len(text), MaxTranscriptBytes)
	}
	var numbers []Number
	for _, n := range a.Numbers {
		label, value := strings.TrimSpace(n.Label), strings.TrimSpace(n.Value)
		if label == "" || value == "" {
			continue
		}
		if len(numbers) == MaxNumbers {
			break
		}
		numbers = append(numbers, Number{Label: cut(label, MaxNumberBytes), Value: cut(value, MaxNumberBytes)})
	}
	return Transcript{Video: video, Text: text, Numbers: numbers}, nil
}

// cut shortens s to at most max bytes without splitting a character.
func cut(s string, max int) string {
	if len(s) <= max {
		return s
	}
	s = s[:max]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}
