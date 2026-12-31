// Package firestorehistory is the Firestore adapter for avalanchehistory's stores (MEDI-674, ADR-0246). Each
// record is the document avalancheForecasts/{country}_{center}_{zone}_{valid day}_{issue time}; the feature
// doc (docs/features/avalanche-history.md) lists its fields.
//
// Those documents are only ever created, never replaced, and never expire. avalancheBackfills/{country} says
// how far a country's backfill has come and is replaced after each day (MEDI-680, ADR-0286). firestore.rules
// deny every client.
package firestorehistory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"medi/internal/avalanchehistory"
	"medi/internal/firestorerest"
)

// Collection holds one document per zone, valid day and issue.
const Collection = "avalancheForecasts"

// BackfillCollection holds one document per country, such as CA.
const BackfillCollection = "avalancheBackfills"

// Store keeps the records in Firestore.
type Store struct {
	client *firestorerest.Client
	now    func() time.Time
}

var _ avalanchehistory.BackfillStore = (*Store)(nil)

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

// Progress returns how far a country's backfill has come, or a zero Progress when it has not begun.
func (s *Store) Progress(ctx context.Context, country string) (avalanchehistory.Progress, error) {
	var p avalanchehistory.Progress
	docs, err := s.client.GetDocuments(ctx, BackfillCollection, []string{country}, "nextDay", "lastDay")
	if err != nil || len(docs) == 0 {
		return p, err
	}
	var fields map[string]struct {
		Text string `json:"stringValue"`
	}
	if err := json.Unmarshal(docs[country], &fields); err != nil {
		return p, fmt.Errorf("firestorehistory: %s/%s could not be read", BackfillCollection, country)
	}
	var nextErr, lastErr error
	p.NextDay, nextErr = time.Parse(time.DateOnly, fields["nextDay"].Text)
	p.LastDay, lastErr = time.Parse(time.DateOnly, fields["lastDay"].Text)
	if err := errors.Join(nextErr, lastErr); err != nil {
		return avalanchehistory.Progress{}, fmt.Errorf("firestorehistory: %s/%s has a bad day: %w", BackfillCollection, country, err)
	}
	return p, nil
}

// SaveProgress writes how far a country's backfill has come, replacing what was there.
func (s *Store) SaveProgress(ctx context.Context, country string, p avalanchehistory.Progress) error {
	status, _, err := s.client.Do(ctx, http.MethodPatch, s.client.URL(BackfillCollection, country), value{"fields": value{
		"nextDay":   text(p.NextDay.Format(time.DateOnly)),
		"lastDay":   text(p.LastDay.Format(time.DateOnly)),
		"updatedAt": timestamp(s.now()),
	}})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &firestorerest.StatusError{Status: status}
	}
	return nil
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
