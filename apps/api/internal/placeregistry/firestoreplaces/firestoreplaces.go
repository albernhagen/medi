// Package firestoreplaces is the adapter for placeregistry.Store (MEDI-347, ADR-0135): each place
// is the Firestore document places/{placeId}, holding name, kind, latitude, longitude,
// elevationFeet and createdAt, and no user ID. It calls Firestore's REST API through
// internal/firestorerest. Only the API reads and writes it; firestore.rules refuses every client.
package firestoreplaces

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/placeregistry"
)

const (
	// Collection holds the shared places.
	Collection = "places"
	idAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
)

// Store keeps the shared places in Firestore.
type Store struct {
	client *firestorerest.Client
	newID  func() (string, error)
}

// New returns a Store over a Firestore client.
func New(client *firestorerest.Client) *Store {
	return &Store{client: client, newID: randomID}
}

// randomID is a place ID: placeregistry.IDLength letters and digits from crypto/rand.
func randomID() (string, error) {
	b := make([]byte, placeregistry.IDLength)
	max := big.NewInt(int64(len(idAlphabet)))
	for i := range b {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b[i] = idAlphabet[n.Int64()]
	}
	return string(b), nil
}

type value struct {
	StringValue    *string  `json:"stringValue,omitempty"`
	DoubleValue    *float64 `json:"doubleValue,omitempty"`
	IntegerValue   *string  `json:"integerValue,omitempty"`
	TimestampValue *string  `json:"timestampValue,omitempty"`
}

type document struct {
	Name   string           `json:"name"`
	Fields map[string]value `json:"fields"`
}

func stringValue(s string) value  { return value{StringValue: &s} }
func doubleValue(f float64) value { return value{DoubleValue: &f} }
func timestampValue(t time.Time) value {
	s := t.UTC().Format(time.RFC3339Nano)
	return value{TimestampValue: &s}
}

func (v value) number() (float64, bool) {
	switch {
	case v.DoubleValue != nil:
		return *v.DoubleValue, true
	case v.IntegerValue != nil:
		var f float64
		_, err := fmt.Sscan(*v.IntegerValue, &f)
		return f, err == nil
	}
	return 0, false
}

func fields(p placeregistry.Place) map[string]value {
	return map[string]value{
		"name":          stringValue(p.Name),
		"kind":          stringValue(p.Kind),
		"latitude":      doubleValue(p.Latitude),
		"longitude":     doubleValue(p.Longitude),
		"elevationFeet": doubleValue(p.ElevationFeet),
		"createdAt":     timestampValue(p.CreatedAt),
	}
}

// toPlace reads a document; one missing a field it needs is an error.
func toPlace(d document) (placeregistry.Place, error) {
	id := lastSegment(d.Name)
	name, kind, created := d.Fields["name"], d.Fields["kind"], d.Fields["createdAt"]
	latitude, latOK := d.Fields["latitude"].number()
	longitude, lonOK := d.Fields["longitude"].number()
	if id == "" || name.StringValue == nil || kind.StringValue == nil || !latOK || !lonOK || created.TimestampValue == nil {
		return placeregistry.Place{}, errors.New("firestore place document is missing a field")
	}
	createdAt, err := time.Parse(time.RFC3339Nano, *created.TimestampValue)
	if err != nil {
		return placeregistry.Place{}, errors.New("firestore place document has a bad createdAt")
	}
	elevation, _ := d.Fields["elevationFeet"].number()
	return placeregistry.Place{
		ID: id, Name: *name.StringValue, Kind: *kind.StringValue, Latitude: latitude, Longitude: longitude,
		ElevationFeet: elevation, CreatedAt: createdAt,
	}, nil
}

func lastSegment(name string) string {
	for i := len(name) - 1; i >= 0; i-- {
		if name[i] == '/' {
			return name[i+1:]
		}
	}
	return name
}

// Get reads one place. A missing one is placeregistry.ErrNotFound.
func (s *Store) Get(ctx context.Context, id string) (placeregistry.Place, error) {
	if !firestorerest.ValidDocumentID(id) {
		return placeregistry.Place{}, placeregistry.ErrNotFound
	}
	status, body, err := s.client.Do(ctx, http.MethodGet, s.client.URL(Collection, id), nil)
	if err != nil {
		return placeregistry.Place{}, err
	}
	if status == http.StatusNotFound {
		return placeregistry.Place{}, placeregistry.ErrNotFound
	}
	if status != http.StatusOK {
		return placeregistry.Place{}, &firestorerest.StatusError{Status: status}
	}
	var d document
	if err := json.Unmarshal(body, &d); err != nil {
		return placeregistry.Place{}, fmt.Errorf("firestore get answer is not JSON: %w", err)
	}
	return toPlace(d)
}

// InLatitudeBand queries the places whose latitude is in the band. A range on one field needs no
// composite index.
func (s *Store) InLatitudeBand(ctx context.Context, minLatitude, maxLatitude float64, limit int) ([]placeregistry.Place, error) {
	bound := func(op string, v float64) map[string]any {
		return map[string]any{"fieldFilter": map[string]any{
			"field": map[string]any{"fieldPath": "latitude"},
			"op":    op,
			"value": doubleValue(v),
		}}
	}
	status, body, err := s.client.Do(ctx, http.MethodPost, s.client.ActionURL("runQuery"), map[string]any{
		"structuredQuery": map[string]any{
			"from": []map[string]any{{"collectionId": Collection}},
			"where": map[string]any{"compositeFilter": map[string]any{
				"op":      "AND",
				"filters": []any{bound("GREATER_THAN_OR_EQUAL", minLatitude), bound("LESS_THAN_OR_EQUAL", maxLatitude)},
			}},
			"limit": limit,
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
		return nil, fmt.Errorf("firestore query answer is not JSON: %w", err)
	}
	var list []placeregistry.Place
	for _, e := range entries {
		if e.Error != nil {
			return nil, errors.New("firestore query answer holds an error")
		}
		if e.Document == nil {
			continue
		}
		p, err := toPlace(*e.Document)
		if err != nil {
			return nil, err
		}
		list = append(list, p)
	}
	return list, nil
}

// Create saves the place under a new ID. Firestore refuses the write if the ID is taken.
func (s *Store) Create(ctx context.Context, place placeregistry.Place) (placeregistry.Place, error) {
	id, err := s.newID()
	if err != nil {
		return placeregistry.Place{}, fmt.Errorf("place ID: %w", err)
	}
	place.ID = id
	query := url.Values{"documentId": {id}}
	status, _, err := s.client.Do(ctx, http.MethodPost, s.client.URL(Collection)+"?"+query.Encode(),
		map[string]any{"fields": fields(place)})
	if err != nil {
		return placeregistry.Place{}, err
	}
	if status != http.StatusOK {
		return placeregistry.Place{}, &firestorerest.StatusError{Status: status}
	}
	return place, nil
}
