package firestorealerts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"medi/internal/firestorerest"
	"medi/internal/videosummary"
)

// PlacesCollection holds the county, state and country of each point the check looked up for the new video
// follow-up (MEDI-783): alertPlaces/{sha256 of the point}. It holds no person, name or coordinates.
const PlacesCollection = "alertPlaces"

// Places keeps each point's county between checks.
type Places struct{ client *firestorerest.Client }

// NewPlaces returns Places over a Firestore client.
func NewPlaces(client *firestorerest.Client) *Places { return &Places{client: client} }

// PlaceID is a point's document ID.
func PlaceID(latitude, longitude float64) string {
	format := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	sum := sha256.Sum256([]byte(format(latitude) + "\n" + format(longitude)))
	return hex.EncodeToString(sum[:])
}

// Place is what was kept for the point; found is false when nothing was.
func (p *Places) Place(ctx context.Context, latitude, longitude float64) (videosummary.Place, bool, error) {
	status, body, err := p.client.Do(ctx, http.MethodGet, p.client.URL(PlacesCollection, PlaceID(latitude, longitude)), nil)
	switch {
	case err != nil:
		return videosummary.Place{}, false, err
	case status == http.StatusNotFound:
		return videosummary.Place{}, false, nil
	case status != http.StatusOK:
		return videosummary.Place{}, false, &firestorerest.StatusError{Status: status}
	}
	type text struct {
		StringValue string `json:"stringValue"`
	}
	var doc struct {
		Fields struct{ County, State, Country text } `json:"fields"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return videosummary.Place{}, false, fmt.Errorf("read a point's county: %w", err)
	}
	f := doc.Fields
	return videosummary.Place{County: f.County.StringValue, State: f.State.StringValue, Country: f.Country.StringValue}, true, nil
}

// Keep stores the point's county. One already kept stays.
func (p *Places) Keep(ctx context.Context, latitude, longitude float64, place videosummary.Place) error {
	text := func(v string) map[string]any { return map[string]any{"stringValue": v} }
	_, err := p.client.CreateOnce(ctx, PlacesCollection, PlaceID(latitude, longitude),
		map[string]any{"county": text(place.County), "state": text(place.State), "country": text(place.Country)})
	return err
}
