//go:build integration

package photon

import (
	"log/slog"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"medi/internal/livetest"
	"medi/internal/places"
)

func TestMain(m *testing.M) { livetest.Main(m) }

// TestClient_Integration searches for Red Mountain Pass, Colorado, by name and round its position, and checks
// every field place search reads. Two requests.
func TestClient_Integration(t *testing.T) {
	c := NewClient(slog.New(slog.NewTextHandler(os.Stderr, nil)), "medi-integration-test")

	found, err := c.Search("red mountain pass", 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range found {
		t.Logf("%+v", p)
	}
	if !slices.ContainsFunc(found, func(p places.Candidate) bool {
		return strings.EqualFold(p.Name, "Red Mountain Pass") && p.State == "Colorado" && p.CountryCode == "US" &&
			p.Country != "" && p.County != "" && places.KindOf(p.OSMKey, p.OSMValue) == places.KindPass &&
			math.Abs(p.Latitude-37.8986) < 0.05 && math.Abs(p.Longitude+107.7123) < 0.05
	}) {
		t.Errorf("none of the %d places found is Red Mountain Pass, a pass in Colorado, with every field", len(found))
	}

	near, err := c.Near(37.8986, -107.7123, 10, 20)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(near, func(p places.Candidate) bool {
		return p.Name != "" && places.KindOf(p.OSMKey, p.OSMValue) == places.KindPeak
	}) {
		t.Errorf("none of the %d places near Red Mountain Pass is a named peak", len(near))
	}
}
