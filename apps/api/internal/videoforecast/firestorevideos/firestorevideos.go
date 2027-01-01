// Package firestorevideos is the adapter for videoforecast.Store (MEDI-420, ADR-0146). It calls
// Firestore's REST API through internal/firestorerest.
//
//   - Each transcript is the document videoTranscripts/{videoId}, with the fields videoId, title,
//     publishedAt (a timestamp), transcript (text), model
//     and storedAt (a timestamp). Put replaces the whole document with one PATCH. Old transcripts
//     stay, so the newest is the one with the latest publishedAt.
//   - Each UTC day's Gemini requests are the document geminiCalls/{YYYY-MM-DD}, whose integer field
//     count is read and raised in one transaction, so overlapping runs share the cap.
//
// firestore.rules refuse both collections to every client.
package firestorevideos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/videoforecast"
)

const (
	// TranscriptCollection holds one document per video.
	TranscriptCollection = "videoTranscripts"
	// CallCollection holds one document per UTC day.
	CallCollection = "geminiCalls"
)

// Store keeps transcripts and the daily Gemini count in Firestore.
type Store struct {
	client *firestorerest.Client
}

var _ videoforecast.Store = (*Store)(nil)

// New returns a Store over a Firestore client.
func New(client *firestorerest.Client) *Store { return &Store{client: client} }

// ErrBadID means the video ID is not a YouTube video ID.
var ErrBadID = errors.New("firestorevideos: not a video ID")

// Has reports whether the video's document exists. It reads the videoId field only, not the text.
func (s *Store) Has(ctx context.Context, videoID string) (bool, error) {
	if !videoforecast.ValidVideoID(videoID) {
		return false, ErrBadID
	}
	status, _, err := s.client.Do(ctx, http.MethodGet, s.client.URL(TranscriptCollection, videoID)+"?mask.fieldPaths=videoId", nil)
	switch {
	case err != nil:
		return false, err
	case status == http.StatusNotFound:
		return false, nil
	case status != http.StatusOK:
		return false, &firestorerest.StatusError{Status: status}
	}
	return true, nil
}

func str(s string) map[string]any { return map[string]any{"stringValue": s} }

func timestamp(t time.Time) map[string]any {
	return map[string]any{"timestampValue": t.UTC().Format(time.RFC3339Nano)}
}

// Put replaces the video's document.
func (s *Store) Put(ctx context.Context, t videoforecast.Transcript) error {
	if !videoforecast.ValidVideoID(t.Video.ID) {
		return ErrBadID
	}
	status, _, err := s.client.Do(ctx, http.MethodPatch, s.client.URL(TranscriptCollection, t.Video.ID), map[string]any{
		"fields": map[string]any{
			"videoId":     str(t.Video.ID),
			"title":       str(t.Video.Title),
			"publishedAt": timestamp(t.Video.PublishedAt),
			"transcript":  str(t.Text),
			"model":       str(t.Model),
			"storedAt":    timestamp(t.StoredAt),
		},
	})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &firestorerest.StatusError{Status: status}
	}
	return nil
}

// Newest returns the transcript of the most recently published video; found is false when none is stored.
func (s *Store) Newest(ctx context.Context) (videoforecast.Transcript, bool, error) {
	status, body, err := s.client.Do(ctx, http.MethodPost, s.client.ActionURL("runQuery"), map[string]any{"structuredQuery": map[string]any{
		"from":    []map[string]any{{"collectionId": TranscriptCollection}},
		"orderBy": []map[string]any{{"field": map[string]any{"fieldPath": "publishedAt"}, "direction": "DESCENDING"}},
		"limit":   1,
	}})
	switch {
	case err != nil:
		return videoforecast.Transcript{}, false, err
	case status != http.StatusOK:
		return videoforecast.Transcript{}, false, &firestorerest.StatusError{Status: status}
	}
	var entries []struct {
		Document *struct {
			Fields struct {
				VideoID     struct{ StringValue string }    `json:"videoId"`
				Title       struct{ StringValue string }    `json:"title"`
				PublishedAt struct{ TimestampValue string } `json:"publishedAt"`
				Transcript  struct{ StringValue string }    `json:"transcript"`
				Model       struct{ StringValue string }    `json:"model"`
				StoredAt    struct{ TimestampValue string } `json:"storedAt"`
			} `json:"fields"`
		} `json:"document"`
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(body, &entries); err != nil {
		return videoforecast.Transcript{}, false, errors.New("firestore query answer is not JSON")
	}
	for _, e := range entries {
		if e.Error != nil {
			return videoforecast.Transcript{}, false, errors.New("firestore query answer holds an error")
		}
		if e.Document == nil {
			continue
		}
		f := e.Document.Fields
		published, perr := time.Parse(time.RFC3339Nano, f.PublishedAt.TimestampValue)
		stored, serr := time.Parse(time.RFC3339Nano, f.StoredAt.TimestampValue)
		if perr != nil || serr != nil || !videoforecast.ValidVideoID(f.VideoID.StringValue) || f.Transcript.StringValue == "" {
			return videoforecast.Transcript{}, false, errors.New("firestore transcript document has a missing or bad field")
		}
		return videoforecast.Transcript{
			Video:    videoforecast.Video{ID: f.VideoID.StringValue, Title: f.Title.StringValue, PublishedAt: published},
			Text:     f.Transcript.StringValue,
			Model:    f.Model.StringValue,
			StoredAt: stored,
		}, true, nil
	}
	return videoforecast.Transcript{}, false, nil
}

// Recent returns the most recently published videos, newest first, at most limit. It reads no transcript. A
// video whose document can't be read is left out.
func (s *Store) Recent(ctx context.Context, limit int) ([]videoforecast.Video, error) {
	field := func(path string) map[string]any { return map[string]any{"fieldPath": path} }
	status, body, err := s.client.Do(ctx, http.MethodPost, s.client.ActionURL("runQuery"), map[string]any{"structuredQuery": map[string]any{
		"select":  map[string]any{"fields": []map[string]any{field("videoId"), field("title"), field("publishedAt")}},
		"from":    []map[string]any{{"collectionId": TranscriptCollection}},
		"orderBy": []map[string]any{{"field": field("publishedAt"), "direction": "DESCENDING"}},
		"limit":   limit,
	}})
	switch {
	case err != nil:
		return nil, err
	case status != http.StatusOK:
		return nil, &firestorerest.StatusError{Status: status}
	}
	var entries []struct {
		Document *struct {
			Fields struct {
				VideoID     struct{ StringValue string }    `json:"videoId"`
				Title       struct{ StringValue string }    `json:"title"`
				PublishedAt struct{ TimestampValue string } `json:"publishedAt"`
			} `json:"fields"`
		} `json:"document"`
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, errors.New("firestore query answer is not JSON")
	}
	var out []videoforecast.Video
	for _, e := range entries {
		if e.Error != nil {
			return nil, errors.New("firestore query answer holds an error")
		}
		if e.Document == nil {
			continue
		}
		f := e.Document.Fields
		published, err := time.Parse(time.RFC3339Nano, f.PublishedAt.TimestampValue)
		if err != nil || !videoforecast.ValidVideoID(f.VideoID.StringValue) {
			continue
		}
		out = append(out, videoforecast.Video{ID: f.VideoID.StringValue, Title: f.Title.StringValue, PublishedAt: published})
	}
	return out, nil
}

// TakeAttempt records one Gemini request on day if fewer than limit are recorded, in one transaction.
func (s *Store) TakeAttempt(ctx context.Context, day string, limit int) (int, error) {
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		return 0, fmt.Errorf("firestorevideos: %q is not a UTC date", day)
	}
	var count int
	err := s.client.RunInTransaction(ctx, func(tx firestorerest.Tx) ([]firestorerest.Write, error) {
		n, err := s.readCount(ctx, day, tx.ID)
		if err != nil {
			return nil, err
		}
		count = n
		if n >= limit {
			return nil, fmt.Errorf("%w: %d requests sent on %s, the cap is %d", videoforecast.ErrLimitReached, n, day, limit)
		}
		count = n + 1
		return []firestorerest.Write{{
			"update": map[string]any{
				"name":   s.client.Name(CallCollection, day),
				"fields": map[string]any{"count": map[string]any{"integerValue": strconv.Itoa(count)}},
			},
			"updateMask": map[string]any{"fieldPaths": []string{"count"}},
		}}, nil
	})
	return count, err
}

// readCount returns the day's count in the transaction; a missing document is 0. It reads with POST
// (batchGet): the emulator never answers a GET with the transaction in its URL (ADR-0069).
func (s *Store) readCount(ctx context.Context, day, transaction string) (int, error) {
	status, body, err := s.client.Do(ctx, http.MethodPost, s.client.ActionURL("batchGet"), map[string]any{
		"documents":   []string{s.client.Name(CallCollection, day)},
		"transaction": transaction,
	})
	switch {
	case err != nil:
		return 0, err
	case firestorerest.Contention(status):
		return 0, firestorerest.ErrContention
	case status != http.StatusOK:
		return 0, &firestorerest.StatusError{Status: status}
	}
	var entries []struct {
		Found *struct {
			Fields map[string]struct {
				IntegerValue *string `json:"integerValue"`
			} `json:"fields"`
		} `json:"found"`
		Missing string `json:"missing"`
	}
	if err := json.Unmarshal(body, &entries); err != nil {
		return 0, errors.New("firestore batchGet answer is not JSON")
	}
	for _, e := range entries {
		if e.Missing != "" {
			return 0, nil
		}
		if e.Found == nil {
			continue
		}
		v := e.Found.Fields["count"].IntegerValue
		if v == nil {
			return 0, errors.New("firestore Gemini count document has no count")
		}
		n, err := strconv.Atoi(*v)
		if err != nil || n < 0 {
			return 0, errors.New("firestore Gemini count is not a count")
		}
		return n, nil
	}
	return 0, errors.New("firestore batchGet answer has no document")
}
