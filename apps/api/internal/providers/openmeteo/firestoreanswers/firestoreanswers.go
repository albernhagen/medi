// Package firestoreanswers is the adapter for openmeteo.Store (MEDI-274, ADR-0115): each saved
// Open-Meteo answer is the Firestore document openMeteoAnswers/{id}, where id is the SHA-256 of the
// whole request key (point, days, time zone, variables, models). Its fields are key (the request key,
// checked on every read), body (the raw Open-Meteo body, gzipped), fetchedAt and expiresAt (fetchedAt
// plus 24 hours, for a Firestore TTL policy that deletes old answers). It calls Firestore's REST API
// through internal/firestorerest. firestore.rules deny the collection to every client.
//
// Put replaces the whole document with one PATCH; the last write wins. Two answers for one request
// fetched close together are equally good.
package firestoreanswers

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/providers/openmeteo"
)

const (
	// Collection holds one document per request.
	Collection = "openMeteoAnswers"
	// ExpiresAfter is how long after its fetch an answer's expiresAt is set.
	ExpiresAfter = 24 * time.Hour
	// MaxStoredBytes is the largest gzipped body Put saves. Firestore keeps up to 1 MiB a document, and
	// sends bytes back as base64 (4/3 larger) in an answer that firestorerest reads up to 1 MiB, so a
	// saved body must stay under about 760 KB to be read back. Measured answers are 8 to 100 KB.
	MaxStoredBytes = 700 << 10
	// maxBodyBytes caps the unzipped body Get returns, as the Open-Meteo client caps a response.
	maxBodyBytes = 32 << 20
)

// ErrTooLarge means the gzipped body is over MaxStoredBytes, so Put saved nothing.
var ErrTooLarge = errors.New("firestoreanswers: the gzipped answer is over the size Medi saves")

// Store keeps Open-Meteo answers in Firestore.
type Store struct {
	client *firestorerest.Client
}

var _ openmeteo.Store = (*Store)(nil)

// New returns a Store over a Firestore client.
func New(client *firestorerest.Client) *Store {
	return &Store{client: client}
}

// DocumentID is the document ID for a request key: its SHA-256 in hex.
func DocumentID(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

type value struct {
	StringValue    *string `json:"stringValue,omitempty"`
	BytesValue     []byte  `json:"bytesValue,omitempty"`
	TimestampValue *string `json:"timestampValue,omitempty"`
}

type document struct {
	Fields map[string]value `json:"fields"`
}

// Get returns the answer saved for key, or nil when there is none. A document saved under another
// key (a hash collision) counts as none.
func (s *Store) Get(ctx context.Context, key string) (*openmeteo.StoredAnswer, error) {
	status, body, err := s.client.Do(ctx, http.MethodGet, s.client.URL(Collection, DocumentID(key)), nil)
	switch {
	case err != nil:
		return nil, err
	case status == http.StatusNotFound:
		return nil, nil
	case status != http.StatusOK:
		return nil, &firestorerest.StatusError{Status: status}
	}
	var d document
	if err := json.Unmarshal(body, &d); err != nil {
		return nil, fmt.Errorf("firestore answer is not JSON: %w", err)
	}
	saved, fetched := d.Fields["key"], d.Fields["fetchedAt"]
	if saved.StringValue == nil || fetched.TimestampValue == nil || d.Fields["body"].BytesValue == nil {
		return nil, errors.New("saved open-meteo answer is missing a field")
	}
	if *saved.StringValue != key {
		return nil, nil
	}
	fetchedAt, err := time.Parse(time.RFC3339Nano, *fetched.TimestampValue)
	if err != nil {
		return nil, errors.New("saved open-meteo answer has a bad fetchedAt")
	}
	raw, err := gunzip(d.Fields["body"].BytesValue)
	if err != nil {
		return nil, fmt.Errorf("saved open-meteo answer does not unzip: %w", err)
	}
	return &openmeteo.StoredAnswer{Body: raw, FetchedAt: fetchedAt}, nil
}

// maxPointAnswers is the most saved answers of one point LatestForecast looks at. A point has one per
// elevation in use, plus one per change of the request in the last day or two. At the limit it fails:
// the query is in key order, so the newest answer could be one it didn't get.
const maxPointAnswers = 100

// LatestForecast returns the newest forecast answer saved for point since the given time, whatever
// elevation it was asked for, or nil when there is none. It finds it by the start of the request key, so
// the caller needs no elevation lookup, and reads only that one answer's body.
func (s *Store) LatestForecast(ctx context.Context, point openmeteo.RoundedPoint, since time.Time) (*openmeteo.StoredAnswer, error) {
	from := point.ForecastKeyPrefix()
	// The prefix ends with "|"; "}" is the next character, so this is every key that starts with it.
	to := strings.TrimSuffix(from, "|") + "}"
	keyFilter := func(op, v string) map[string]any {
		return map[string]any{"fieldFilter": map[string]any{
			"field": map[string]any{"fieldPath": "key"}, "op": op, "value": value{StringValue: &v},
		}}
	}
	status, body, err := s.client.Do(ctx, http.MethodPost, s.client.ActionURL("runQuery"), map[string]any{
		"structuredQuery": map[string]any{
			"from":   []map[string]any{{"collectionId": Collection}},
			"select": map[string]any{"fields": []map[string]any{{"fieldPath": "key"}, {"fieldPath": "fetchedAt"}}},
			"where": map[string]any{"compositeFilter": map[string]any{"op": "AND", "filters": []map[string]any{
				keyFilter("GREATER_THAN_OR_EQUAL", from), keyFilter("LESS_THAN", to),
			}}},
			"limit": maxPointAnswers,
		},
	})
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, &firestorerest.StatusError{Status: status}
	}
	var entries []struct {
		Document *document       `json:"document"`
		Error    json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, fmt.Errorf("firestore query answer is not JSON: %w", err)
	}
	newest, newestKey, count := since, "", 0
	for _, e := range entries {
		if e.Error != nil {
			return nil, errors.New("firestore query answer holds an error")
		}
		if e.Document == nil {
			continue
		}
		if count++; count == maxPointAnswers {
			return nil, fmt.Errorf("the point has %d or more saved open-meteo answers, so the newest may be missing", maxPointAnswers)
		}
		saved, fetched := e.Document.Fields["key"], e.Document.Fields["fetchedAt"]
		if saved.StringValue == nil || fetched.TimestampValue == nil {
			return nil, errors.New("saved open-meteo answer is missing a field")
		}
		fetchedAt, err := time.Parse(time.RFC3339Nano, *fetched.TimestampValue)
		if err != nil {
			return nil, errors.New("saved open-meteo answer has a bad fetchedAt")
		}
		if fetchedAt.After(newest) {
			newest, newestKey = fetchedAt, *saved.StringValue
		}
	}
	if newestKey == "" {
		return nil, nil
	}
	return s.Get(ctx, newestKey)
}

// Put saves answer under key, gzipped, with expiresAt ExpiresAfter its fetch time. A body over
// MaxStoredBytes once gzipped is refused with ErrTooLarge.
func (s *Store) Put(ctx context.Context, key string, answer openmeteo.StoredAnswer) error {
	zipped, err := gzipBytes(answer.Body)
	if err != nil {
		return err
	}
	if len(zipped) > MaxStoredBytes {
		return fmt.Errorf("%w: %d bytes", ErrTooLarge, len(zipped))
	}
	fetchedAt := answer.FetchedAt.UTC().Format(time.RFC3339Nano)
	expiresAt := answer.FetchedAt.UTC().Add(ExpiresAfter).Format(time.RFC3339Nano)
	status, _, err := s.client.Do(ctx, http.MethodPatch, s.client.URL(Collection, DocumentID(key)), map[string]any{
		"fields": map[string]value{
			"key":       {StringValue: &key},
			"body":      {BytesValue: zipped},
			"fetchedAt": {TimestampValue: &fetchedAt},
			"expiresAt": {TimestampValue: &expiresAt},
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

func gzipBytes(b []byte) ([]byte, error) {
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write(b); err != nil {
		return nil, fmt.Errorf("gzip the answer: %w", err)
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("gzip the answer: %w", err)
	}
	return buf.Bytes(), nil
}

func gunzip(b []byte) ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	out, err := io.ReadAll(io.LimitReader(r, maxBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(out) > maxBodyBytes {
		return nil, errors.New("unzipped answer is too large")
	}
	return out, nil
}
