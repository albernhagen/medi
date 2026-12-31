// Package firestorehistory is the Firestore adapter for avalanchehistory.Store (MEDI-674, ADR-0246). Each
// record is the document avalancheForecasts/{country}_{center}_{zone}_{valid day}_{issue time}; the feature
// doc (docs/features/avalanche-history.md) lists its fields.
//
// Documents are only ever created, never replaced, and never expire. firestore.rules deny every client.
package firestorehistory

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"medi/internal/avalanchehistory"
	"medi/internal/firestorerest"
)

// Collection holds one document per zone, valid day and issue.
const Collection = "avalancheForecasts"

// Store keeps the records in Firestore.
type Store struct {
	client *firestorerest.Client
	now    func() time.Time
}

var _ avalanchehistory.Store = (*Store)(nil)

// New returns a Store over a Firestore client. now stamps each write.
func New(client *firestorerest.Client, now func() time.Time) *Store {
	return &Store{client: client, now: now}
}

// Stored returns which of the record IDs have a document.
func (s *Store) Stored(ctx context.Context, ids []string) (map[string]bool, error) {
	docs, err := s.client.GetDocuments(ctx, Collection, ids, "validDay")
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(docs))
	for id := range docs {
		out[id] = true
	}
	return out, nil
}

// Create makes the record's document, or returns false when there is one.
func (s *Store) Create(ctx context.Context, r avalanchehistory.Record) (bool, error) {
	target := s.client.URL(Collection) + "?" + url.Values{"documentId": {r.ID()}}.Encode()
	status, answer, err := s.client.Do(ctx, http.MethodPost, target, s.document(r))
	switch {
	case err != nil:
		return false, err
	case status == http.StatusOK:
		return true, nil
	case status == http.StatusConflict && alreadyExists(answer):
		return false, nil
	default:
		return false, &firestorerest.StatusError{Status: status}
	}
}

// alreadyExists tells a 409 for a document that exists from one for contention (ABORTED), where nothing
// was stored.
func alreadyExists(answer []byte) bool {
	var body struct {
		Error struct {
			Status string `json:"status"`
		} `json:"error"`
	}
	return json.Unmarshal(answer, &body) == nil && body.Error.Status == "ALREADY_EXISTS"
}

type value = map[string]any

func text(s string) value { return value{"stringValue": s} }
func integer(n int) value { return value{"integerValue": strconv.Itoa(n)} }

// timestamp is null for a time the source didn't give.
func timestamp(t time.Time) value {
	if t.IsZero() {
		return value{"nullValue": nil}
	}
	return value{"timestampValue": t.UTC().Format(time.RFC3339Nano)}
}

func fields(f map[string]any) value { return value{"mapValue": value{"fields": f}} }

func list[T any](items []T, encode func(T) value) value {
	values := make([]value, len(items))
	for i, item := range items {
		values[i] = encode(item)
	}
	return value{"arrayValue": value{"values": values}}
}

func band(b avalanchehistory.Band) value {
	return fields(value{"level": integer(b.Level), "given": text(b.Given)})
}

// document is the record in Firestore's JSON shape.
func (s *Store) document(r avalanchehistory.Record) value {
	return value{"fields": value{
		"country":    text(r.Country),
		"centerId":   text(r.CenterID),
		"centerName": text(r.CenterName),
		"zoneId":     text(r.ZoneID),
		"zoneName":   text(r.ZoneName),
		"productId":  text(r.ProductID),
		"validDay":   text(r.ValidDay),
		"timeZone":   text(r.TimeZone),
		"issuedAt":   timestamp(r.IssuedAt),
		"validFrom":  timestamp(r.ValidFrom),
		"validUntil": timestamp(r.ValidUntil),
		"sourceUrl":  text(r.SourceURL),
		"danger": list(r.Danger, func(d avalanchehistory.DangerDay) value {
			return fields(value{"date": text(d.Date), "overall": integer(d.Overall),
				"upper": band(d.Upper), "middle": band(d.Middle), "lower": band(d.Lower)})
		}),
		"problems": list(r.Problems, func(p avalanchehistory.Problem) value {
			return fields(value{"type": text(p.Type), "name": text(p.Name), "rank": integer(p.Rank),
				"likelihood": text(p.Likelihood), "sizes": list(p.Sizes, text), "locations": list(p.Locations, text)})
		}),
		"bottomLine": text(r.BottomLine),
		"recordedAt": timestamp(s.now()),
	}}
}
