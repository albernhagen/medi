// Package firestorefactors is the Firestore adapter for waterfactor.Store (MEDI-355, ADR-0181) and
// waterfactor.Locations (MEDI-359, ADR-0207). Each saved location's factors are the document
// waterFactors/{latE2}_{lonE2}: the point in hundredths of a degree. Its fields are latitude, longitude,
// station, network, from, to, computedAt and models: a map from the model's name (such as gfs_seamless) to
// factor, days, measuredIn and forecastIn.
//
// Apply sends every write in one commit, which Firestore applies all or nothing. A put replaces the whole
// document, so a model that no longer qualifies leaves with it. firestore.rules deny every client.
package firestorefactors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/waterfactor"
)

const (
	// Collection holds one document per saved location.
	Collection = "waterFactors"
	// pageSize is how many documents one list call asks for.
	pageSize = 300
	// maxPages bounds the list calls of one read: 10 pages hold 3,000 documents, far above MaxWrites.
	maxPages = 10
)

// Store keeps the factors in Firestore.
type Store struct {
	client *firestorerest.Client
}

var (
	_ waterfactor.Store     = (*Store)(nil)
	_ waterfactor.Locations = (*Store)(nil)
)

// New returns a Store over a Firestore client.
func New(client *firestorerest.Client) *Store {
	return &Store{client: client}
}

// DocumentID is a location's document ID, such as 3790_-10771.
func DocumentID(p waterfactor.Point) string {
	return fmt.Sprintf("%d_%d", p.LatE2, p.LonE2)
}

// ParseDocumentID reads a point back from its document ID.
func ParseDocumentID(id string) (waterfactor.Point, bool) {
	lat, lon, found := strings.Cut(id, "_")
	if !found {
		return waterfactor.Point{}, false
	}
	latE2, errLat := strconv.ParseInt(lat, 10, 64)
	lonE2, errLon := strconv.ParseInt(lon, 10, 64)
	if errLat != nil || errLon != nil || latE2 < -9000 || latE2 > 9000 || lonE2 < -18000 || lonE2 > 18000 {
		return waterfactor.Point{}, false
	}
	return waterfactor.Point{LatE2: latE2, LonE2: lonE2}, true
}

// Points lists the locations that have a document. It reads only the names. A document whose name is not
// a point is an error, so nothing is removed on a guess.
func (s *Store) Points(ctx context.Context) ([]waterfactor.Point, error) {
	var out []waterfactor.Point
	err := s.list(ctx, "computedAt", func(p waterfactor.Point, _ document) error {
		out = append(out, p)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Locations lists the locations that have a document, each with its station (MEDI-359). A document with no
// station is an error.
func (s *Store) Locations(ctx context.Context) ([]waterfactor.Location, error) {
	var out []waterfactor.Location
	err := s.list(ctx, "station", func(p waterfactor.Point, d document) error {
		if d.Fields.Station.Text == "" {
			return fmt.Errorf("firestorefactors: %s has no station", DocumentID(p))
		}
		out = append(out, waterfactor.Location{Point: p, Station: d.Fields.Station.Text})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// document is the part of a listed document the reads use.
type document struct {
	Name   string `json:"name"`
	Fields struct {
		Station struct {
			Text string `json:"stringValue"`
		} `json:"station"`
	} `json:"fields"`
}

// list calls each for every document, reading only field.
func (s *Store) list(ctx context.Context, field string, each func(waterfactor.Point, document) error) error {
	token := ""
	for range maxPages {
		query := url.Values{"pageSize": {strconv.Itoa(pageSize)}, "mask.fieldPaths": {field}}
		if token != "" {
			query.Set("pageToken", token)
		}
		status, body, err := s.client.Do(ctx, http.MethodGet, s.client.URL(Collection)+"?"+query.Encode(), nil)
		if err != nil {
			return err
		}
		if status != http.StatusOK {
			return &firestorerest.StatusError{Status: status}
		}
		var page struct {
			Documents     []document `json:"documents"`
			NextPageToken string     `json:"nextPageToken"`
		}
		if err := json.Unmarshal(body, &page); err != nil {
			return errors.New("firestorefactors: the document list could not be read")
		}
		for _, d := range page.Documents {
			id := d.Name[strings.LastIndex(d.Name, "/")+1:]
			p, ok := ParseDocumentID(id)
			if !ok {
				return fmt.Errorf("firestorefactors: %q is not a point", id)
			}
			if err := each(p, d); err != nil {
				return err
			}
		}
		if page.NextPageToken == "" {
			return nil
		}
		token = page.NextPageToken
	}
	return fmt.Errorf("firestorefactors: more than %d documents", pageSize*maxPages)
}

// Apply replaces every document in put and deletes every one in remove, in one commit.
func (s *Store) Apply(ctx context.Context, put []waterfactor.Factors, remove []waterfactor.Point) error {
	if len(put)+len(remove) > waterfactor.MaxWrites {
		return waterfactor.ErrTooManyWrites
	}
	writes := make([]map[string]any, 0, len(put)+len(remove))
	for _, f := range put {
		doc, err := encode(f)
		if err != nil {
			return err
		}
		doc["name"] = s.client.Name(Collection, DocumentID(f.Point))
		writes = append(writes, map[string]any{"update": doc})
	}
	for _, p := range remove {
		writes = append(writes, map[string]any{"delete": s.client.Name(Collection, DocumentID(p))})
	}
	if len(writes) == 0 {
		return nil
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

func text(s string) map[string]any    { return map[string]any{"stringValue": s} }
func number(v float64) map[string]any { return map[string]any{"doubleValue": v} }
func integer(v int) map[string]any    { return map[string]any{"integerValue": strconv.Itoa(v)} }
func mapValue(fields map[string]any) map[string]any {
	return map[string]any{"mapValue": map[string]any{"fields": fields}}
}

// encode is one location's factors in Firestore's JSON shape, without its name.
func encode(f waterfactor.Factors) (map[string]any, error) {
	for _, d := range []string{f.From, f.To} {
		if _, err := time.Parse(time.DateOnly, d); err != nil {
			return nil, fmt.Errorf("firestorefactors: %q is not a date", d)
		}
	}
	models := make(map[string]any, len(f.Models))
	for _, m := range f.Models {
		if !firestorerest.ValidDocumentID(m.Model) {
			return nil, fmt.Errorf("firestorefactors: %q is not a model name", m.Model)
		}
		models[m.Model] = mapValue(map[string]any{
			"factor":     number(m.Factor),
			"days":       integer(m.Days),
			"measuredIn": number(m.MeasuredInches),
			"forecastIn": number(m.ForecastInches),
		})
	}
	return map[string]any{
		"fields": map[string]any{
			"latitude":   number(f.Point.Latitude()),
			"longitude":  number(f.Point.Longitude()),
			"station":    text(f.Station),
			"network":    text(f.Network),
			"from":       text(f.From),
			"to":         text(f.To),
			"computedAt": map[string]any{"timestampValue": f.ComputedAt.UTC().Format(time.RFC3339Nano)},
			"models":     mapValue(models),
		},
	}, nil
}
