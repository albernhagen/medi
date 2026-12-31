// Package firestorebackfill is the Firestore adapter for backfill.Store (MEDI-356, ADR-0182). It calls
// Firestore's REST API through internal/firestorerest.
//
// forecastBackfill/{key}, such as 3790_-10771: one document per rounded point, written once, holding the
// point, the elevation, the UTC dates (from, to), when the past forecasts were fetched and the water
// forecast for each date as waterIn.{model}.{days ahead}, an array with one entry per date. A missing day
// is null, never 0. The document existing means the point is done.
//
// Only the digest job's service account writes it; the water factor report (MEDI-359) reads it.
// firestore.rules deny every client.
package firestorebackfill

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"medi/internal/digest/backfill"
	"medi/internal/firestorerest"
)

// Collection holds one document per point.
const Collection = "forecastBackfill"

// Store keeps histories in Firestore.
type Store struct {
	client *firestorerest.Client
	now    func() time.Time
}

var _ backfill.Store = (*Store)(nil)

// New returns a Store over a Firestore client. now stamps each write; nil means time.Now.
func New(client *firestorerest.Client, now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	return &Store{client: client, now: now}
}

func checkKey(key string) error {
	if key == "" || !firestorerest.ValidDocumentID(key) {
		return fmt.Errorf("firestorebackfill: %q can't be a document ID", key)
	}
	return nil
}

// Has reports whether key's document exists.
func (s *Store) Has(ctx context.Context, key string) (bool, error) {
	if err := checkKey(key); err != nil {
		return false, err
	}
	status, _, err := s.client.Do(ctx, http.MethodGet, s.client.URL(Collection, key), nil)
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

// WaterAhead returns the stored water forecast in inches made ahead days before each day, by Open-Meteo's
// model name and then UTC date. A missing day has no key. A point with no document gives an empty map.
func (s *Store) WaterAhead(ctx context.Context, key string, ahead int) (map[string]map[string]float64, error) {
	if err := checkKey(key); err != nil {
		return nil, err
	}
	status, body, err := s.client.Do(ctx, http.MethodGet, s.client.URL(Collection, key), nil)
	switch {
	case err != nil:
		return nil, err
	case status == http.StatusNotFound:
		return map[string]map[string]float64{}, nil
	case status != http.StatusOK:
		return nil, &firestorerest.StatusError{Status: status}
	}
	var doc struct {
		Fields struct {
			From struct {
				Text string `json:"stringValue"`
			} `json:"from"`
			WaterIn struct {
				Map struct {
					Fields map[string]struct {
						Map struct {
							Fields map[string]struct {
								Array struct {
									Values []struct {
										Double *float64 `json:"doubleValue"`
									} `json:"values"`
								} `json:"arrayValue"`
							} `json:"fields"`
						} `json:"mapValue"`
					} `json:"fields"`
				} `json:"mapValue"`
			} `json:"waterIn"`
		} `json:"fields"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("firestorebackfill: %s could not be read", key)
	}
	from, err := time.Parse(time.DateOnly, doc.Fields.From.Text)
	if err != nil {
		return nil, fmt.Errorf("firestorebackfill: %s has no first date", key)
	}
	out := map[string]map[string]float64{}
	for model, m := range doc.Fields.WaterIn.Map.Fields {
		days := map[string]float64{}
		for i, v := range m.Map.Fields[strconv.Itoa(ahead)].Array.Values {
			if v.Double != nil {
				days[from.AddDate(0, 0, i).Format(time.DateOnly)] = *v.Double
			}
		}
		out[model] = days
	}
	return out, nil
}

// Save writes h's document, replacing one that is there.
func (s *Store) Save(ctx context.Context, h backfill.History) error {
	if err := checkKey(h.Key); err != nil {
		return err
	}
	if len(h.Dates) == 0 {
		return fmt.Errorf("firestorebackfill: %s has no dates", h.Key)
	}
	models := map[string]any{}
	for model, byAhead := range h.WaterIn {
		aheads := map[string]any{}
		for ahead, values := range byAhead {
			if len(values) != len(h.Dates) {
				return fmt.Errorf("firestorebackfill: %s %s day %d has %d values for %d dates", h.Key, model, ahead, len(values), len(h.Dates))
			}
			list := make([]any, len(values))
			for i, v := range values {
				list[i] = number(v)
			}
			aheads[strconv.Itoa(ahead)] = map[string]any{"arrayValue": map[string]any{"values": list}}
		}
		models[model] = map[string]any{"mapValue": map[string]any{"fields": aheads}}
	}
	doc := map[string]any{"fields": map[string]any{
		"latitude":   map[string]any{"doubleValue": h.Latitude},
		"longitude":  map[string]any{"doubleValue": h.Longitude},
		"elevationM": map[string]any{"doubleValue": h.ElevationMeters},
		"from":       map[string]any{"stringValue": h.Dates[0]},
		"to":         map[string]any{"stringValue": h.Dates[len(h.Dates)-1]},
		"fetchedAt":  map[string]any{"timestampValue": h.FetchedAt.UTC().Format(time.RFC3339Nano)},
		"recordedAt": map[string]any{"timestampValue": s.now().UTC().Format(time.RFC3339Nano)},
		"waterIn":    map[string]any{"mapValue": map[string]any{"fields": models}},
	}}
	status, _, err := s.client.Do(ctx, http.MethodPatch, s.client.URL(Collection, h.Key), doc)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &firestorerest.StatusError{Status: status}
	}
	return nil
}

func number(v *float64) map[string]any {
	if v == nil {
		return map[string]any{"nullValue": nil}
	}
	return map[string]any{"doubleValue": *v}
}
