// Package firestorewater is the Firestore adapter for measuredwater.Store and measuredwater.RunLog
// (MEDI-344, ADR-0148). It calls Firestore's REST API through internal/firestorerest.
//
//   - measuredWater/{triplet}_{YYYY-MM-DD}: one document per station and date, holding the triplet (a
//     British Columbia station's is BC:{id}, MEDI-373), its network (SNOTEL or BC snow station; a document
//     written before MEDI-373 has none and is SNOTEL's), the date, the pillow (WTEQ) and gauge (PREC) gains,
//     the measured water and when it was written. A
//     missing value is null, never 0. Put writes up to maxWrites documents per commit, each a full
//     overwrite, so a rerun replaces a day rather than adding one.
//   - measuredWaterRuns/{YYYY-MM-DD}: the days that had a complete run, so the digest's several morning
//     runs record the water once.
//
// Only the jobs' service account writes them; the water factor report (MEDI-359) reads measuredWater.
// firestore.rules deny every client.
package firestorewater

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/measuredwater"
)

const (
	// Collection holds one document per station and date.
	Collection = "measuredWater"
	// RunsCollection holds one document per day that had a complete run.
	RunsCollection = "measuredWaterRuns"
	// maxWrites is the most writes in one commit; Firestore allows 500.
	maxWrites = 200
)

// Store keeps measured days and the run log in Firestore.
type Store struct {
	client *firestorerest.Client
	now    func() time.Time
}

var (
	_ measuredwater.Store  = (*Store)(nil)
	_ measuredwater.RunLog = (*Store)(nil)
)

// New returns a Store over a Firestore client. now stamps each write; nil means time.Now.
func New(client *firestorerest.Client, now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	return &Store{client: client, now: now}
}

// DocumentID is a station day's document ID, such as 713:CO:SNTL_2026-12-29.
func DocumentID(triplet, date string) string { return triplet + "_" + date }

func checkDay(day string) error {
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		return fmt.Errorf("firestorewater: %q is not a date", day)
	}
	return nil
}

func number(v *float64) map[string]any {
	if v == nil {
		return map[string]any{"nullValue": nil}
	}
	return map[string]any{"doubleValue": *v}
}

// Put overwrites each day's document, in commits of at most maxWrites.
func (s *Store) Put(ctx context.Context, days []measuredwater.Day) error {
	stamp := s.now().UTC().Format(time.RFC3339Nano)
	writes := make([]firestorerest.Write, 0, len(days))
	for _, d := range days {
		id := DocumentID(d.Triplet, d.Date)
		if err := checkDay(d.Date); err != nil {
			return err
		}
		if !firestorerest.ValidDocumentID(id) {
			return fmt.Errorf("firestorewater: %q can't be a document ID", id)
		}
		writes = append(writes, firestorerest.Write{"update": map[string]any{
			"name": s.client.Name(Collection, id),
			"fields": map[string]any{
				"triplet":    map[string]any{"stringValue": d.Triplet},
				"network":    map[string]any{"stringValue": d.Network},
				"date":       map[string]any{"stringValue": d.Date},
				"wteqGainIn": number(d.WTEQGainIn),
				"precGainIn": number(d.PRECGainIn),
				"waterIn":    number(d.WaterIn),
				"recordedAt": map[string]any{"timestampValue": stamp},
			},
		}})
	}
	for i := 0; i < len(writes); i += maxWrites {
		status, _, err := s.client.Do(ctx, http.MethodPost, s.client.ActionURL("commit"),
			map[string]any{"writes": writes[i:min(i+maxWrites, len(writes))]})
		if err != nil {
			return err
		}
		if status != http.StatusOK {
			return &firestorerest.StatusError{Status: status}
		}
	}
	return nil
}

// Water returns the station's stored water in inches by date, for the dates given. A date with no document,
// or stored as missing, has no key.
func (s *Store) Water(ctx context.Context, triplet string, dates []string) (map[string]float64, error) {
	ids := make([]string, len(dates))
	for i, d := range dates {
		if err := checkDay(d); err != nil {
			return nil, err
		}
		ids[i] = DocumentID(triplet, d)
	}
	docs, err := s.client.GetDocuments(ctx, Collection, ids, "waterIn")
	if err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for i, d := range dates {
		raw, stored := docs[ids[i]]
		if !stored {
			continue
		}
		var fields struct {
			WaterIn struct {
				Double *float64 `json:"doubleValue"`
			} `json:"waterIn"`
		}
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, fmt.Errorf("firestorewater: %s could not be read", ids[i])
		}
		if fields.WaterIn.Double != nil {
			out[d] = *fields.WaterIn.Double
		}
	}
	return out, nil
}

// Done reports whether day's run record exists.
func (s *Store) Done(ctx context.Context, day string) (bool, error) {
	if err := checkDay(day); err != nil {
		return false, err
	}
	status, _, err := s.client.Do(ctx, http.MethodGet, s.client.URL(RunsCollection, day), nil)
	switch {
	case err != nil:
		return false, err
	case status == http.StatusOK:
		return true, nil
	case status == http.StatusNotFound:
		return false, nil
	}
	return false, &firestorerest.StatusError{Status: status}
}

// MarkDone writes day's run record, overwriting one that is there.
func (s *Store) MarkDone(ctx context.Context, day string) error {
	if err := checkDay(day); err != nil {
		return err
	}
	record := map[string]any{"fields": map[string]any{
		"day":    map[string]any{"stringValue": day},
		"doneAt": map[string]any{"timestampValue": s.now().UTC().Format(time.RFC3339Nano)},
	}}
	status, _, err := s.client.Do(ctx, http.MethodPatch, s.client.URL(RunsCollection, day), record)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &firestorerest.StatusError{Status: status}
	}
	return nil
}
