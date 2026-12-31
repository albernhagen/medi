// Package firestorebenchmark is the Firestore adapter for benchmark.Store (MEDI-367, ADR-0237). A record is
// the document forecastRecords/benchmark_{site}_{YYYY-MM-DD}, beside the saved areas' records (ADR-0167),
// whose IDs start with a number, so the two never meet. Its fields are in docs/features/benchmark-sites.md.
//
// The documents have no expiresAt and the collection no TTL policy, so nothing deletes them. The ensembles
// sit in models beside the forecast models because that field has no index: Firestore would otherwise write
// thousands of index entries a record.
package firestorebenchmark

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"medi/internal/benchmark"
	"medi/internal/firestorerest"
	"medi/internal/forecastcheck/firestorerecords"
)

// Collection holds the records, with the saved areas' ones.
const Collection = firestorerecords.Collection

// Store keeps the records in Firestore.
type Store struct {
	client *firestorerest.Client
	now    func() time.Time
}

var _ benchmark.Store = (*Store)(nil)

// New returns a Store over a Firestore client. now stamps each write.
func New(client *firestorerest.Client, now func() time.Time) *Store {
	return &Store{client: client, now: now}
}

// DocumentID is a record's document ID, such as benchmark_alta_2026-12-30.
func DocumentID(siteID, issueDate string) string {
	return fmt.Sprintf("benchmark_%s_%s", siteID, issueDate)
}

// State reads whether the record is there, its complete field, and whether it has any ensemble.
func (s *Store) State(ctx context.Context, siteID, issueDate string) (benchmark.State, error) {
	id := DocumentID(siteID, issueDate)
	docs, err := s.client.GetDocuments(ctx, Collection, []string{id}, "complete", "ensembleFetchedAt")
	if err != nil {
		return benchmark.StateNone, err
	}
	raw, stored := docs[id]
	if !stored {
		return benchmark.StateNone, nil
	}
	var fields struct {
		Complete struct {
			Boolean *bool `json:"booleanValue"`
		} `json:"complete"`
		EnsembleFetchedAt json.RawMessage `json:"ensembleFetchedAt"`
	}
	if err := json.Unmarshal(raw, &fields); err != nil || fields.Complete.Boolean == nil {
		return benchmark.StateNone, fmt.Errorf("firestorebenchmark: %s could not be read", id)
	}
	if *fields.Complete.Boolean {
		return benchmark.StateComplete, nil
	}
	if fields.EnsembleFetchedAt == nil {
		return benchmark.StateForecastOnly, nil
	}
	return benchmark.StatePartial, nil
}

// Put replaces the record's document.
func (s *Store) Put(ctx context.Context, r benchmark.Record) error {
	status, _, err := s.client.Do(ctx, http.MethodPatch, s.client.URL(Collection, DocumentID(r.Site.ID, r.IssueDate)),
		map[string]any{"fields": s.fields(r)})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &firestorerest.StatusError{Status: status}
	}
	return nil
}

func text(s string) map[string]any    { return map[string]any{"stringValue": s} }
func number(v float64) map[string]any { return map[string]any{"doubleValue": v} }
func timestamp(t time.Time) map[string]any {
	return map[string]any{"timestampValue": t.UTC().Format(time.RFC3339Nano)}
}
func mapValue(fields map[string]any) map[string]any {
	return map[string]any{"mapValue": map[string]any{"fields": fields}}
}
func list(values []any) map[string]any {
	return map[string]any{"arrayValue": map[string]any{"values": values}}
}
func numbers(vs []float64) map[string]any {
	out := make([]any, len(vs))
	for i, v := range vs {
		out[i] = number(v)
	}
	return list(out)
}

// fields is the record in Firestore's JSON shape.
func (s *Store) fields(r benchmark.Record) map[string]any {
	stations := make([]any, len(r.Site.Stations))
	for i, station := range r.Site.Stations {
		stations[i] = mapValue(map[string]any{"network": text(station.Network), "id": text(station.ID)})
	}
	models := map[string]any{}
	for name, days := range r.Models {
		models[name] = modelDays(days)
	}
	for name, days := range r.Ensembles {
		models[name] = ensembleDays(days)
	}
	out := map[string]any{
		"site":        text(r.Site.ID),
		"siteName":    text(r.Site.Name),
		"latitude":    number(r.Site.Latitude),
		"longitude":   number(r.Site.Longitude),
		"stations":    list(stations),
		"issueDate":   text(r.IssueDate),
		"timeZone":    text(r.Site.TimeZone),
		"fetchedAt":   timestamp(r.FetchedAt),
		"elevationM":  number(r.ElevationMeters),
		"recordedAt":  timestamp(s.now()),
		"complete":    map[string]any{"booleanValue": r.Complete},
		"percentiles": numbers(r.Percentiles),
		"models":      mapValue(models),
	}
	if len(r.Ensembles) > 0 {
		out["ensembleFetchedAt"] = timestamp(r.EnsembleFetchedAt)
	}
	return out
}

// modelDays uses the same waterIn and snowIn as the saved areas' records.
func modelDays(days map[int]benchmark.ModelDay) map[string]any {
	water, snow, ratio := map[string]any{}, map[string]any{}, map[string]any{}
	for ahead, d := range days {
		put(water, ahead, d.WaterIn)
		put(snow, ahead, d.SnowIn)
		put(ratio, ahead, d.SnowRatio)
	}
	return mapValue(map[string]any{"waterIn": mapValue(water), "snowIn": mapValue(snow), "snowRatio": mapValue(ratio)})
}

func put(fields map[string]any, ahead int, v *float64) {
	if v != nil {
		fields[strconv.Itoa(ahead)] = number(*v)
	}
}

func ensembleDays(days map[int]benchmark.EnsembleDay) map[string]any {
	water, snow, snowChance, gustChance := map[string]any{}, map[string]any{}, map[string]any{}, map[string]any{}
	for ahead, d := range days {
		day := strconv.Itoa(ahead)
		if len(d.WaterIn) > 0 {
			water[day] = numbers(d.WaterIn)
		}
		if len(d.SnowIn) > 0 {
			snow[day] = numbers(d.SnowIn)
		}
		if len(d.SnowChance) > 0 {
			snowChance[day] = byThreshold(d.SnowChance)
		}
		if len(d.GustChance) > 0 {
			gustChance[day] = byThreshold(d.GustChance)
		}
	}
	return mapValue(map[string]any{"waterPercentilesIn": mapValue(water), "snowPercentilesIn": mapValue(snow),
		"snowChance": mapValue(snowChance), "gustChance": mapValue(gustChance)})
}

func byThreshold(chances map[float64]float64) map[string]any {
	fields := make(map[string]any, len(chances))
	for threshold, chance := range chances {
		fields[strconv.FormatFloat(threshold, 'f', -1, 64)] = number(chance)
	}
	return mapValue(fields)
}
