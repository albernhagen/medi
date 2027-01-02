// Package firestorevideosummaries is the adapter for videosummary.Store (MEDI-408, ADR-0189). Each
// summary is the Firestore document videoSummaries/{videosummary.Key}, with the fields videoId, county,
// state, country, text (the takeaway), storms (a list of when and what), amounts, dependsOn, changed,
// windAndTemperature, restOfState (ADR-0321; none counts as empty), format (the version of these fields, ADR-0273), failures (tries with no usable answer),
// refusal (the rule the last such try broke), failedBefore (those tries from before this answer; none counts as 0),
// madeAt (a timestamp) and, only while no line has text, earlier: a map with the same lines in an earlier format,
// shown until there is a new answer (ADR-0952), and earlierFormat, that format (none counts as 0, ADR-0975).
// The takeaway is empty when it failed its check (ADR-0298); with every line empty too, the video says nothing
// for the place. A document from before ADR-0273 has no format and no line but
// text, which was the whole summary: it is read as format 0. Put replaces the whole document with one PATCH.
// videoSummaryRuns/{videoId} holds the job's progress with the video: areas (the fingerprint of the saved areas it was
// written for), asks and waiting (ADR-0982; none counts as 0). It calls
// Firestore's REST API through internal/firestorerest. firestore.rules refuse the collection to every client.
package firestorevideosummaries

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"reflect"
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
	ArrayValue     *array  `json:"arrayValue,omitempty"`
	MapValue       *fields `json:"mapValue,omitempty"`
}

type array struct {
	Values []value `json:"values"`
}

type fields struct {
	Fields map[string]value `json:"fields"`
}

// text is the field's string, or "" when it has none.
func (f fields) text(name string) string {
	if v := f.Fields[name].StringValue; v != nil {
		return *v
	}
	return ""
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
	var d fields
	if err := json.Unmarshal(body, &d); err != nil {
		return videosummary.Summary{}, false, errors.New("firestore video summary answer is not JSON")
	}
	out, err := d.summary()
	return out, err == nil, err
}

// Find reads the summaries stored under the keys. One that can't be read has no entry, like a missing one.
func (s *Store) Find(ctx context.Context, keys []string) (map[string]videosummary.Summary, error) {
	docs, err := s.client.GetDocuments(ctx, Collection, keys)
	if err != nil {
		return nil, err
	}
	out := make(map[string]videosummary.Summary, len(docs))
	for key, raw := range docs {
		var d fields
		if json.Unmarshal(raw, &d.Fields) != nil {
			continue
		}
		if v, err := d.summary(); err == nil {
			out[key] = v
		}
	}
	return out, nil
}

// maxOfVideo caps the summaries read for one video, so the answer stays under firestorerest.MaxBodyBytes at
// up to about 4.5 KB each. The job looks up at most 60 places a run.
const maxOfVideo = 200

// OfVideo reads every summary stored for the video. One that can't be read is left out.
func (s *Store) OfVideo(ctx context.Context, videoID string) ([]videosummary.Summary, error) {
	if !videoforecast.ValidVideoID(videoID) {
		return nil, ErrBadKey
	}
	status, body, err := s.client.Do(ctx, http.MethodPost, s.client.ActionURL("runQuery"), map[string]any{"structuredQuery": map[string]any{
		"from":  []map[string]any{{"collectionId": Collection}},
		"where": map[string]any{"fieldFilter": map[string]any{"field": map[string]any{"fieldPath": "videoId"}, "op": "EQUAL", "value": str(videoID)}},
		"limit": maxOfVideo,
	}})
	switch {
	case err != nil:
		return nil, err
	case status != http.StatusOK:
		return nil, &firestorerest.StatusError{Status: status}
	}
	var entries []struct {
		Document *fields         `json:"document"`
		Error    json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, errors.New("firestore video summary query answer is not JSON")
	}
	var out []videosummary.Summary
	for _, e := range entries {
		if e.Error != nil {
			return nil, errors.New("firestore video summary query answer holds an error")
		}
		if e.Document == nil {
			continue
		}
		if v, err := e.Document.summary(); err == nil {
			out = append(out, v)
		}
	}
	return out, nil
}

// summary reads one document's fields.
func (d fields) summary() (videosummary.Summary, error) {
	text := map[string]string{}
	for _, name := range []string{"videoId", "county", "state", "country", "text"} {
		v := d.Fields[name].StringValue
		if v == nil {
			return videosummary.Summary{}, errors.New("firestore video summary document is missing a field")
		}
		text[name] = *v
	}
	made := d.Fields["madeAt"].TimestampValue
	if made == nil {
		return videosummary.Summary{}, errors.New("firestore video summary document is missing a field")
	}
	madeAt, err := time.Parse(time.RFC3339Nano, *made)
	if err != nil {
		return videosummary.Summary{}, errors.New("firestore video summary document has a bad madeAt")
	}
	failed := d.Fields["failures"].IntegerValue
	if failed == nil {
		return videosummary.Summary{}, errors.New("firestore video summary document is missing a field")
	}
	failures, err := strconv.Atoi(*failed)
	if err != nil || failures < 0 {
		return videosummary.Summary{}, errors.New("firestore video summary document has a bad failures")
	}
	format := 0
	if v := d.Fields["format"].IntegerValue; v != nil {
		if format, err = strconv.Atoi(*v); err != nil {
			return videosummary.Summary{}, errors.New("firestore video summary document has a bad format")
		}
	}
	failedBefore := 0
	if v := d.Fields["failedBefore"].IntegerValue; v != nil {
		if failedBefore, err = strconv.Atoi(*v); err != nil || failedBefore < 0 {
			return videosummary.Summary{}, errors.New("firestore video summary document has a bad failedBefore")
		}
	}
	out := videosummary.Summary{
		Failures:     failures,
		FailedBefore: failedBefore,
		Format:       format,
		VideoID:      text["videoId"],
		Place:        videosummary.Place{County: text["county"], State: text["state"], Country: text["country"]},
		Content:      d.content(),
		Refusal:      d.text("refusal"),
		MadeAt:       madeAt,
	}
	if earlier := d.Fields["earlier"].MapValue; earlier != nil {
		out.Earlier = earlier.content()
	}
	if v := d.Fields["earlierFormat"].IntegerValue; v != nil {
		if out.EarlierFormat, err = strconv.Atoi(*v); err != nil {
			return videosummary.Summary{}, errors.New("firestore video summary document has a bad earlierFormat")
		}
	}
	return out, nil
}

// content reads the takeaway and the lines; one that is missing is empty.
func (f fields) content() videosummary.Content {
	out := videosummary.Content{
		Takeaway:           f.text("text"),
		Amounts:            f.text("amounts"),
		DependsOn:          f.text("dependsOn"),
		Changed:            f.text("changed"),
		WindAndTemperature: f.text("windAndTemperature"),
		RestOfState:        f.text("restOfState"),
	}
	if list := f.Fields["storms"].ArrayValue; list != nil {
		for _, v := range list.Values {
			if v.MapValue != nil {
				out.Storms = append(out.Storms, videosummary.Storm{When: v.MapValue.text("when"), What: v.MapValue.text("what")})
			}
		}
	}
	return out
}

// contentFields is what content reads.
func contentFields(c videosummary.Content) map[string]value {
	storms := array{Values: []value{}}
	for _, s := range c.Storms {
		storms.Values = append(storms.Values, value{MapValue: &fields{Fields: map[string]value{"when": str(s.When), "what": str(s.What)}}})
	}
	return map[string]value{
		"text": str(c.Takeaway), "storms": {ArrayValue: &storms}, "amounts": str(c.Amounts), "dependsOn": str(c.DependsOn),
		"changed": str(c.Changed), "windAndTemperature": str(c.WindAndTemperature), "restOfState": str(c.RestOfState),
	}
}

// Put replaces the summary's document.
func (s *Store) Put(ctx context.Context, v videosummary.Summary) error {
	if !videoforecast.ValidVideoID(v.VideoID) {
		return ErrBadKey
	}
	failures, failedBefore, format := strconv.Itoa(v.Failures), strconv.Itoa(v.FailedBefore), strconv.Itoa(v.Format)
	madeAt := v.MadeAt.UTC().Format(time.RFC3339Nano)
	doc := contentFields(v.Content)
	maps.Copy(doc, map[string]value{
		"videoId": str(v.VideoID), "county": str(v.Place.County), "state": str(v.Place.State), "country": str(v.Place.Country),
		"madeAt": {TimestampValue: &madeAt}, "failures": {IntegerValue: &failures}, "refusal": str(v.Refusal),
		"failedBefore": {IntegerValue: &failedBefore}, "format": {IntegerValue: &format},
	})
	if !reflect.DeepEqual(v.Earlier, videosummary.Content{}) {
		doc["earlier"] = value{MapValue: &fields{Fields: contentFields(v.Earlier)}}
		earlierFormat := strconv.Itoa(v.EarlierFormat)
		doc["earlierFormat"] = value{IntegerValue: &earlierFormat}
	}
	status, _, err := s.client.Do(ctx, http.MethodPatch, s.client.URL(Collection, videosummary.Key(v.VideoID, v.Place)), map[string]any{
		"fields": doc,
	})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &firestorerest.StatusError{Status: status}
	}
	return nil
}

// Progress reads how far the job is with the video; a missing document is the zero Progress.
func (s *Store) Progress(ctx context.Context, videoID string) (videosummary.Progress, error) {
	if !videoforecast.ValidVideoID(videoID) {
		return videosummary.Progress{}, ErrBadKey
	}
	status, body, err := s.client.Do(ctx, http.MethodGet, s.client.URL(RunCollection, videoID), nil)
	switch {
	case err != nil:
		return videosummary.Progress{}, err
	case status == http.StatusNotFound:
		return videosummary.Progress{}, nil
	case status != http.StatusOK:
		return videosummary.Progress{}, &firestorerest.StatusError{Status: status}
	}
	var d fields
	if err := json.Unmarshal(body, &d); err != nil || d.Fields["areas"].StringValue == nil {
		return videosummary.Progress{}, errors.New("firestore video summary run document has no areas")
	}
	out := videosummary.Progress{Areas: d.text("areas")}
	for name, to := range map[string]*int{"asks": &out.Asks, "waiting": &out.Waiting} {
		if v := d.Fields[name].IntegerValue; v != nil {
			if *to, err = strconv.Atoi(*v); err != nil || *to < 0 {
				return videosummary.Progress{}, errors.New("firestore video summary run document has a bad " + name)
			}
		}
	}
	return out, nil
}

// PutProgress replaces the video's progress.
func (s *Store) PutProgress(ctx context.Context, videoID string, p videosummary.Progress) error {
	if !videoforecast.ValidVideoID(videoID) {
		return ErrBadKey
	}
	asks, waiting := strconv.Itoa(p.Asks), strconv.Itoa(p.Waiting)
	status, _, err := s.client.Do(ctx, http.MethodPatch, s.client.URL(RunCollection, videoID), map[string]any{
		"fields": map[string]value{"areas": str(p.Areas), "asks": {IntegerValue: &asks}, "waiting": {IntegerValue: &waiting}},
	})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &firestorerest.StatusError{Status: status}
	}
	return nil
}
