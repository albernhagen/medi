// Package firestorerecords is the Firestore adapter for forecastcheck.Store (MEDI-343, ADR-0167). Each
// record is the document forecastRecords/{latE2}_{lonE2}_{YYYY-MM-DD}: the point in hundredths of a
// degree and the issue date. Its fields are latitude, longitude, issueDate, timeZone, fetchedAt,
// elevationM, recordedAt and models: a map from Medi's model ID (such as GfsSeamless) to waterIn and
// snowIn, each a map from days ahead ("0" to "14") to inches, and today: the issue date's gustMph, windMph,
// windFromDeg, lowF, highF, rainIn, freezingLowFt and freezingHighFt (ADR-0247). A day or a value the model
// does not have is absent. Records from before ADR-0247 have no today.
//
// Put replaces the whole document; Create leaves one that exists alone. The documents never expire, and firestore.rules deny every client.
package firestorerecords

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/forecastcheck"
	"medi/internal/weather"
)

// Collection holds one document per point and issue date.
const Collection = "forecastRecords"

// Store keeps the records in Firestore.
type Store struct {
	client *firestorerest.Client
	now    func() time.Time
}

var _ forecastcheck.Store = (*Store)(nil)

// New returns a Store over a Firestore client. now stamps each write.
func New(client *firestorerest.Client, now func() time.Time) *Store {
	return &Store{client: client, now: now}
}

// DocumentID is a record's document ID, such as 3790_-10772_2026-12-30.
func DocumentID(r forecastcheck.Record) string {
	return documentID(r.Point.LatE2, r.Point.LonE2, r.IssueDate)
}

func documentID(latE2, lonE2 int64, issueDate string) string {
	return fmt.Sprintf("%d_%d_%s", latE2, lonE2, issueDate)
}

func text(s string) map[string]any    { return map[string]any{"stringValue": s} }
func number(v float64) map[string]any { return map[string]any{"doubleValue": v} }
func timestamp(t time.Time) map[string]any {
	return map[string]any{"timestampValue": t.UTC().Format(time.RFC3339Nano)}
}
func mapValue(fields map[string]any) map[string]any {
	return map[string]any{"mapValue": map[string]any{"fields": fields}}
}

func byDay(inches map[int]float64) map[string]any {
	fields := make(map[string]any, len(inches))
	for day, v := range inches {
		fields[strconv.Itoa(day)] = number(v)
	}
	return mapValue(fields)
}

// today is the issue date's weather, with only the values the model has.
func today(w weather.DayWeather) map[string]any {
	fields := map[string]any{}
	for name, v := range map[string]*float64{
		"gustMph": w.GustMph, "windMph": w.WindMph, "lowF": w.LowF, "highF": w.HighF, "rainIn": w.RainIn,
		"freezingLowFt": w.FreezingLowFt, "freezingHighFt": w.FreezingHighFt,
	} {
		if v != nil {
			fields[name] = number(*v)
		}
	}
	if w.WindFromDeg != nil {
		fields["windFromDeg"] = number(float64(*w.WindFromDeg))
	}
	return mapValue(fields)
}

// Put replaces the record's document.
func (s *Store) Put(ctx context.Context, r forecastcheck.Record) error {
	body, err := s.document(r)
	if err != nil {
		return err
	}
	status, _, err := s.client.Do(ctx, http.MethodPatch, s.client.URL(Collection, DocumentID(r)), body)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &firestorerest.StatusError{Status: status}
	}
	return nil
}

// Create makes the record's document, or returns false when there is one.
func (s *Store) Create(ctx context.Context, r forecastcheck.Record) (bool, error) {
	body, err := s.document(r)
	if err != nil {
		return false, err
	}
	target := s.client.URL(Collection) + "?" + url.Values{"documentId": {DocumentID(r)}}.Encode()
	status, answer, err := s.client.Do(ctx, http.MethodPost, target, body)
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

// WaterAhead returns the water in inches each model forecast for the day ahead days after each issue date,
// by issue date and then Medi's model ID, for the point in hundredths of a degree. An issue date with no
// record, and a model with no value for that day, have no key.
func (s *Store) WaterAhead(ctx context.Context, latE2, lonE2 int64, issueDates []string, ahead int) (map[string]map[string]float64, error) {
	ids := make([]string, len(issueDates))
	for i, d := range issueDates {
		ids[i] = documentID(latE2, lonE2, d)
	}
	docs, err := s.client.GetDocuments(ctx, Collection, ids, "models")
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]float64{}
	for i, d := range issueDates {
		raw, stored := docs[ids[i]]
		if !stored {
			continue
		}
		var fields struct {
			Models struct {
				Map struct {
					Fields map[string]struct {
						Map struct {
							Fields struct {
								WaterIn struct {
									Map struct {
										Fields map[string]struct {
											Double *float64 `json:"doubleValue"`
										} `json:"fields"`
									} `json:"mapValue"`
								} `json:"waterIn"`
							} `json:"fields"`
						} `json:"mapValue"`
					} `json:"fields"`
				} `json:"mapValue"`
			} `json:"models"`
		}
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, fmt.Errorf("firestorerecords: %s could not be read", ids[i])
		}
		byModel := map[string]float64{}
		for model, m := range fields.Models.Map.Fields {
			if v := m.Map.Fields.WaterIn.Map.Fields[strconv.Itoa(ahead)].Double; v != nil {
				byModel[model] = *v
			}
		}
		out[d] = byModel
	}
	return out, nil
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

// document is the record in Firestore's JSON shape.
func (s *Store) document(r forecastcheck.Record) (map[string]any, error) {
	if _, err := time.Parse(time.DateOnly, r.IssueDate); err != nil {
		return nil, fmt.Errorf("firestorerecords: %q is not a date", r.IssueDate)
	}
	models := make(map[string]any, len(r.Models))
	for name, days := range r.Models {
		fields := map[string]any{"waterIn": byDay(days.Water), "snowIn": byDay(days.Snow)}
		if days.Today != (weather.DayWeather{}) {
			fields["today"] = today(days.Today)
		}
		models[name] = mapValue(fields)
	}
	return map[string]any{
		"fields": map[string]any{
			"latitude":   number(r.Point.Latitude()),
			"longitude":  number(r.Point.Longitude()),
			"issueDate":  text(r.IssueDate),
			"timeZone":   text(r.TimeZone),
			"fetchedAt":  timestamp(r.FetchedAt),
			"elevationM": number(r.ElevationMeters),
			"recordedAt": timestamp(s.now()),
			"models":     mapValue(models),
		},
	}, nil
}
