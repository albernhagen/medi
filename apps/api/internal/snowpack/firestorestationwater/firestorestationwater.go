// Package firestorestationwater is the Firestore adapter for snowpack.StationWaterStore (MEDI-496, ADR-0204).
// It calls Firestore's REST API through internal/firestorerest.
//
//   - stationSnowWater/{network}_{stationId}_{YYYY-MM-DD}, such as AB_05BB803_2026-12-30: one document per
//     station and day, holding the snow water in mm (waterMm), when the station read it (readAt) and when it
//     was written (recordedAt). Put overwrites whole documents.
//
// Range reads by document ID, which Firestore always indexes, so the collection needs no index of its own.
// The digest job writes the days and the API reads them; firestore.rules deny every client.
package firestorestationwater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/snowpack"
)

const (
	// Collection holds one document per station and day.
	Collection = "stationSnowWater"
	// maxDays is the most days one Range returns: a whole season.
	maxDays = 366
)

// Store keeps daily snow water readings in Firestore.
type Store struct {
	client *firestorerest.Client
	now    func() time.Time
}

var _ snowpack.StationWaterStore = (*Store)(nil)

// New returns a Store over a Firestore client. now stamps each write.
func New(client *firestorerest.Client, now func() time.Time) *Store {
	return &Store{client: client, now: now}
}

// documentID is a station day's document ID, or an error when a part can't be in one.
func documentID(network, stationID, date string) (string, error) {
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return "", fmt.Errorf("firestorestationwater: %q is not a date", date)
	}
	id := network + "_" + stationID + "_" + date
	if network == "" || stationID == "" || !firestorerest.ValidDocumentID(id) {
		return "", fmt.Errorf("firestorestationwater: %q can't be a document ID", id)
	}
	return id, nil
}

// Put overwrites each day's document, all in one commit. The caller passes a few days at a time.
func (s *Store) Put(ctx context.Context, network, stationID string, readings []snowpack.DailyReading) error {
	stamp := s.now().UTC().Format(time.RFC3339Nano)
	writes := make([]firestorerest.Write, 0, len(readings))
	for _, r := range readings {
		id, err := documentID(network, stationID, r.Date)
		if err != nil {
			return err
		}
		writes = append(writes, firestorerest.Write{"update": map[string]any{
			"name": s.client.Name(Collection, id),
			"fields": map[string]any{
				"waterMm":    map[string]any{"doubleValue": r.WaterMM},
				"readAt":     map[string]any{"timestampValue": r.ReadAt.UTC().Format(time.RFC3339Nano)},
				"recordedAt": map[string]any{"timestampValue": stamp},
			},
		}})
	}
	status, _, err := s.client.Do(ctx, http.MethodPost, s.client.ActionURL("commit"), map[string]any{"writes": writes})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &firestorerest.StatusError{Status: status}
	}
	return nil
}

type document struct {
	Name   string `json:"name"`
	Fields struct {
		WaterMM struct {
			DoubleValue *float64 `json:"doubleValue"`
		} `json:"waterMm"`
		ReadAt struct {
			TimestampValue time.Time `json:"timestampValue"`
		} `json:"readAt"`
	} `json:"fields"`
}

// Range queries the station's days from one date to another, both included, oldest first.
func (s *Store) Range(ctx context.Context, network, stationID, from, to string) ([]snowpack.DailyReading, error) {
	first, err := documentID(network, stationID, from)
	if err != nil {
		return nil, err
	}
	last, err := documentID(network, stationID, to)
	if err != nil {
		return nil, err
	}
	name := map[string]any{"fieldPath": "__name__"}
	bound := func(op, id string) map[string]any {
		return map[string]any{"fieldFilter": map[string]any{
			"field": name, "op": op, "value": map[string]any{"referenceValue": s.client.Name(Collection, id)},
		}}
	}
	status, body, err := s.client.Do(ctx, http.MethodPost, s.client.ActionURL("runQuery"), map[string]any{
		"structuredQuery": map[string]any{
			"from": []map[string]any{{"collectionId": Collection}},
			"where": map[string]any{"compositeFilter": map[string]any{
				"op":      "AND",
				"filters": []any{bound("GREATER_THAN_OR_EQUAL", first), bound("LESS_THAN_OR_EQUAL", last)},
			}},
			"orderBy": []map[string]any{{"field": name, "direction": "ASCENDING"}},
			"limit":   maxDays,
		},
	})
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, &firestorerest.StatusError{Status: status}
	}
	// One entry per document, and at least one without a document that only carries the read time.
	var entries []struct {
		Document *document       `json:"document"`
		Error    json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, fmt.Errorf("firestore query answer is not the expected JSON: %w", err)
	}
	prefix := s.client.Name(Collection, network+"_"+stationID+"_")
	var out []snowpack.DailyReading
	for _, e := range entries {
		if e.Error != nil {
			return nil, errors.New("firestore query answer holds an error")
		}
		if e.Document == nil {
			continue
		}
		date, ok := strings.CutPrefix(e.Document.Name, prefix)
		if water := e.Document.Fields.WaterMM.DoubleValue; ok && water != nil {
			out = append(out, snowpack.DailyReading{Date: date, WaterMM: *water, ReadAt: e.Document.Fields.ReadAt.TimestampValue})
			continue
		}
		return nil, errors.New("firestore station snow water document is missing its water")
	}
	return out, nil
}
