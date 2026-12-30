// Package firestorevideosummaries is the adapter for videosummary.Store (MEDI-408, ADR-0189). Each
// summary is the Firestore document videoSummaries/{videosummary.Key}, with the fields videoId, county,
// state, country, text (empty when the video says nothing for the place), failures (unusable answers) and
// madeAt (a timestamp). Put replaces the whole document with one PATCH. videoSummaryRuns/{videoId} holds
// the fingerprint of the saved areas the video was written for. It calls Firestore's REST API through
// internal/firestorerest. firestore.rules refuse the collection to every client.
package firestorevideosummaries

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/videoforecast"
	"medi/internal/videosummary"
)

const (
	// Collection holds one document per video and place.
	Collection = "videoSummaries"
	// RunCollection holds one document per video.
	RunCollection = "videoSummaryRuns"
	// CallCollection holds one document per UTC day: the Claude requests made for video summaries. They
	// also count in the shared claudeCalls.
	CallCollection = "videoSummaryCalls"
)

// Store keeps video summaries in Firestore.
type Store struct {
	client *firestorerest.Client
}

var _ videosummary.Store = (*Store)(nil)

// New returns a Store over a Firestore client.
func New(client *firestorerest.Client) *Store { return &Store{client: client} }

// ErrBadKey means the key can't be a Firestore document ID, or the video ID isn't one.
var ErrBadKey = errors.New("firestorevideosummaries: not a summary key")

type value struct {
	StringValue    *string `json:"stringValue,omitempty"`
	TimestampValue *string `json:"timestampValue,omitempty"`
	IntegerValue   *string `json:"integerValue,omitempty"`
}

func str(s string) value { return value{StringValue: &s} }

// Get reads the summary stored under key; a missing document is not found.
func (s *Store) Get(ctx context.Context, key string) (videosummary.Summary, bool, error) {
	if !firestorerest.ValidDocumentID(key) {
		return videosummary.Summary{}, false, ErrBadKey
	}
	status, body, err := s.client.Do(ctx, http.MethodGet, s.client.URL(Collection, key), nil)
	switch {
	case err != nil:
		return videosummary.Summary{}, false, err
	case status == http.StatusNotFound:
		return videosummary.Summary{}, false, nil
	case status != http.StatusOK:
		return videosummary.Summary{}, false, &firestorerest.StatusError{Status: status}
	}
	var d struct {
		Fields map[string]value `json:"fields"`
	}
	if err := json.Unmarshal(body, &d); err != nil {
		return videosummary.Summary{}, false, errors.New("firestore video summary answer is not JSON")
	}
	text := map[string]string{}
	for _, name := range []string{"videoId", "county", "state", "country", "text"} {
		v := d.Fields[name].StringValue
		if v == nil {
			return videosummary.Summary{}, false, errors.New("firestore video summary document is missing a field")
		}
		text[name] = *v
	}
	made := d.Fields["madeAt"].TimestampValue
	if made == nil {
		return videosummary.Summary{}, false, errors.New("firestore video summary document is missing a field")
	}
	madeAt, err := time.Parse(time.RFC3339Nano, *made)
	if err != nil {
		return videosummary.Summary{}, false, errors.New("firestore video summary document has a bad madeAt")
	}
	failed := d.Fields["failures"].IntegerValue
	if failed == nil {
		return videosummary.Summary{}, false, errors.New("firestore video summary document is missing a field")
	}
	failures, err := strconv.Atoi(*failed)
	if err != nil || failures < 0 {
		return videosummary.Summary{}, false, errors.New("firestore video summary document has a bad failures")
	}
	return videosummary.Summary{
		Failures: failures,
		VideoID:  text["videoId"],
		Place:    videosummary.Place{County: text["county"], State: text["state"], Country: text["country"]},
		Text:     text["text"],
		MadeAt:   madeAt,
	}, true, nil
}

// Put replaces the summary's document.
func (s *Store) Put(ctx context.Context, v videosummary.Summary) error {
	if !videoforecast.ValidVideoID(v.VideoID) {
		return ErrBadKey
	}
	failures := strconv.Itoa(v.Failures)
	madeAt := v.MadeAt.UTC().Format(time.RFC3339Nano)
	status, _, err := s.client.Do(ctx, http.MethodPatch, s.client.URL(Collection, videosummary.Key(v.VideoID, v.Place)), map[string]any{
		"fields": map[string]value{
			"videoId": str(v.VideoID), "county": str(v.Place.County), "state": str(v.Place.State),
			"country": str(v.Place.Country), "text": str(v.Text), "madeAt": {TimestampValue: &madeAt},
			"failures": {IntegerValue: &failures},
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

// Covered reads the video's fingerprint; a missing document is "".
func (s *Store) Covered(ctx context.Context, videoID string) (string, error) {
	if !videoforecast.ValidVideoID(videoID) {
		return "", ErrBadKey
	}
	status, body, err := s.client.Do(ctx, http.MethodGet, s.client.URL(RunCollection, videoID), nil)
	switch {
	case err != nil:
		return "", err
	case status == http.StatusNotFound:
		return "", nil
	case status != http.StatusOK:
		return "", &firestorerest.StatusError{Status: status}
	}
	var d struct {
		Fields map[string]value `json:"fields"`
	}
	if err := json.Unmarshal(body, &d); err != nil || d.Fields["areas"].StringValue == nil {
		return "", errors.New("firestore video summary run document has no areas")
	}
	return *d.Fields["areas"].StringValue, nil
}

// MarkCovered replaces the video's fingerprint.
func (s *Store) MarkCovered(ctx context.Context, videoID, fingerprint string) error {
	if !videoforecast.ValidVideoID(videoID) {
		return ErrBadKey
	}
	status, _, err := s.client.Do(ctx, http.MethodPatch, s.client.URL(RunCollection, videoID), map[string]any{
		"fields": map[string]value{"areas": str(fingerprint)},
	})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &firestorerest.StatusError{Status: status}
	}
	return nil
}
