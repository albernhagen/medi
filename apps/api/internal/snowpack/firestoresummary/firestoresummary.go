// Package firestoresummary is the Firestore adapter for snowpack.SummaryStore (MEDI-816, ADR-0311). It calls
// Firestore's REST API through internal/firestorerest.
//
//   - snowpackSummaries/{latitude}_{longitude}, such as 37.8986_-107.7123: the last live snowpack summary worked
//     out for a point, rounded to 4 decimals (about 11 m). summary is the numbers, station and credit as JSON
//     text, and expiresAt is when they are too old to use. A newer summary replaces the whole document.
//
// The API writes and reads it; firestore.rules deny every client.
package firestoresummary

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/snowpack"
)

// Collection holds one document per point.
const Collection = "snowpackSummaries"

// Store keeps snowpack summaries in Firestore.
type Store struct {
	client *firestorerest.Client
}

var _ snowpack.SummaryStore = (*Store)(nil)

// New returns a Store over a Firestore client.
func New(client *firestorerest.Client) *Store {
	return &Store{client: client}
}

// record is the summary field's JSON. Every field of snowpack.SnowpackSummary is in it but the station's time
// zone.
type record struct {
	Station struct {
		ID            string  `json:"id"`
		Triplet       string  `json:"triplet"`
		Network       string  `json:"network"`
		Name          string  `json:"name"`
		ElevationFt   float64 `json:"elevationFt"`
		Latitude      float64 `json:"latitude"`
		Longitude     float64 `json:"longitude"`
		DistanceMiles float64 `json:"distanceMiles"`
		URL           string  `json:"url"`
	} `json:"station"`
	Date            string    `json:"date"`
	WaterIn         *float64  `json:"waterIn"`
	NormalIn        *float64  `json:"normalIn"`
	PercentOfNormal *int      `json:"percentOfNormal"`
	PercentReason   string    `json:"percentReason"`
	Peak            *peak     `json:"peak"`
	PercentOfPeak   *int      `json:"percentOfPeak"`
	Normal          normal    `json:"normal"`
	Source          credit    `json:"source"`
	FetchedAt       time.Time `json:"fetchedAt"`
}

type peak struct {
	WaterIn float64 `json:"waterIn"`
	Month   int     `json:"month"`
	Day     int     `json:"day"`
}

type normal struct {
	Kind   string `json:"kind"`
	Period string `json:"period"`
	Years  *int   `json:"years"`
}

type credit struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	Attribution string `json:"attribution"`
}

type value struct {
	StringValue    *string    `json:"stringValue,omitempty"`
	TimestampValue *time.Time `json:"timestampValue,omitempty"`
}

type document struct {
	Fields map[string]value `json:"fields"`
}

func (s *Store) url(latitude, longitude float64) string {
	return s.client.URL(Collection, fmt.Sprintf("%.4f_%.4f", latitude, longitude))
}

// Get reads the point's document; a missing one is nil.
func (s *Store) Get(ctx context.Context, latitude, longitude float64) (*snowpack.SavedSummary, error) {
	status, body, err := s.client.Do(ctx, http.MethodGet, s.url(latitude, longitude), nil)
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
		return nil, errors.New("firestore snowpack summary answer is not the expected JSON")
	}
	text, expiresAt := d.Fields["summary"].StringValue, d.Fields["expiresAt"].TimestampValue
	if text == nil || expiresAt == nil {
		return nil, errors.New("firestore snowpack summary document is missing a field")
	}
	var r record
	if err := json.Unmarshal([]byte(*text), &r); err != nil {
		return nil, errors.New("firestore snowpack summary is not the expected JSON")
	}
	if r.Date == "" || r.Station.Name == "" || r.WaterIn == nil || r.NormalIn == nil {
		return nil, errors.New("firestore snowpack summary is missing its date, station or water")
	}
	return &snowpack.SavedSummary{Summary: r.toSummary(), ExpiresAt: *expiresAt}, nil
}

// Put replaces the point's document with one PATCH; the last write wins.
func (s *Store) Put(ctx context.Context, latitude, longitude float64, saved snowpack.SavedSummary) error {
	raw, err := json.Marshal(newRecord(saved.Summary))
	if err != nil {
		return fmt.Errorf("encode the snowpack summary: %w", err)
	}
	text, expiresAt := string(raw), saved.ExpiresAt.UTC()
	status, _, err := s.client.Do(ctx, http.MethodPatch, s.url(latitude, longitude), document{Fields: map[string]value{
		"summary":   {StringValue: &text},
		"expiresAt": {TimestampValue: &expiresAt},
	}})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &firestorerest.StatusError{Status: status}
	}
	return nil
}

func newRecord(sum snowpack.SnowpackSummary) record {
	r := record{
		Date: sum.Date, WaterIn: &sum.WaterIn, NormalIn: &sum.NormalIn,
		PercentOfNormal: sum.PercentOfNormal, PercentReason: sum.PercentReason,
		Peak: (*peak)(sum.Peak), PercentOfPeak: sum.PercentOfPeak,
		Normal: normal(sum.Normal), Source: credit(sum.Source), FetchedAt: sum.FetchedAt.UTC(),
	}
	st := &r.Station
	st.ID, st.Triplet, st.Network, st.Name = sum.Station.ID, sum.Station.Triplet, sum.Station.Network, sum.Station.Name
	st.ElevationFt, st.Latitude, st.Longitude = sum.Station.ElevationFt, sum.Station.Latitude, sum.Station.Longitude
	st.DistanceMiles, st.URL = sum.Station.DistanceMiles, sum.Station.URL
	return r
}

func (r record) toSummary() snowpack.SnowpackSummary {
	st := r.Station
	return snowpack.SnowpackSummary{
		Station: snowpack.Station{
			ID: st.ID, Triplet: st.Triplet, Network: st.Network, Name: st.Name, ElevationFt: st.ElevationFt,
			Latitude: st.Latitude, Longitude: st.Longitude, DistanceMiles: st.DistanceMiles, URL: st.URL,
		},
		Date: r.Date, WaterIn: *r.WaterIn, NormalIn: *r.NormalIn,
		PercentOfNormal: r.PercentOfNormal, PercentReason: r.PercentReason,
		Peak: (*snowpack.UsualPeak)(r.Peak), PercentOfPeak: r.PercentOfPeak,
		Normal: snowpack.NormalInfo(r.Normal), Source: snowpack.Credit(r.Source), FetchedAt: r.FetchedAt,
	}
}
