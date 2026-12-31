package summary

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"medi/internal/location"
	"medi/internal/providers/openstreetmap"
	"medi/internal/providers/usgs"
	"medi/internal/types"
	"medi/internal/weather"
)

// countyLookup answers every point with one county, and keeps the points it was asked about.
type countyLookup struct {
	county, state, country string
	err                    error
	asked                  []types.Coords
}

func (l *countyLookup) GetLocationInfo(latitude, longitude float64) (types.LocationInfo, error) {
	l.asked = append(l.asked, types.Coords{Latitude: latitude, Longitude: longitude})
	if l.err != nil {
		return types.LocationInfo{}, l.err
	}
	return types.LocationInfo{County: l.county, State: l.state, CountryCode: l.country}, nil
}

func ouray() *countyLookup {
	return &countyLookup{county: "Ouray County", state: "Colorado", country: "us"}
}

// redMountainPass is on the Ouray and San Juan county line.
var redMountainPass = types.ForecastPoint{
	Coordinates: types.Coords{Latitude: 37.8989, Longitude: -107.7128},
	Elevation:   types.Elevation{Meters: 3390},
	TimeZone:    "America/Denver",
}

// inventedDiscussion gives two regions different amounts.
type inventedDiscussion struct{}

const inventedText = "Snow tonight. The northern mountains get 10 to 16 inches. The San Juans get 2 to 4 inches."

func (inventedDiscussion) GetForecastDiscussion(_, _ float64) (*weather.ForecastDiscussion, error) {
	return &weather.ForecastDiscussion{OfficeID: "GJT", IssuedAt: usNow, Text: inventedText}, nil
}

func TestBuild_GivenAPointInOurayCounty_ThenTheBundleHasTheSanJuans(t *testing.T) {
	b := build(t, Sources{Locations: ouray()}, redMountainPass, usNow)

	got := b.MountainRegion
	if got == nil || got.Name != "San Juans" || got.Corner != "southwest Colorado" {
		t.Fatalf("MountainRegion = %+v, want the San Juans in southwest Colorado", got)
	}
	if len(got.AlsoCalled) == 0 || len(got.Places) == 0 {
		t.Errorf("MountainRegion = %+v, want its other names and places", got)
	}
	if b.Version != 3 {
		t.Errorf("Version = %d, want 3: the bundle's shape changed", b.Version)
	}
}

func TestNewRequest_GivenADiscussionWithTwoRegionsAmounts_ThenClaudeIsToldToUseOnlyTheAreasRegion(t *testing.T) {
	b := build(t, Sources{Discussion: inventedDiscussion{}, Locations: ouray()}, redMountainPass, usNow)

	req, err := NewRequest(b, usNow)
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range []string{
		"When there is a mountainRegion, use the parts that are for that region, one of its places, or a wider area that holds it.",
		"Never give an amount, wind or timing for another region as if it were for this one. When only a wider area has a number, say which area it is for.",
		"You may name the region from it, as this is not adding a place name.",
	} {
		if !strings.Contains(req.System, rule) {
			t.Errorf("the system prompt lacks %q", rule)
		}
	}
	_, data, _ := strings.Cut(req.Prompt, fenceOpen)
	for _, want := range []string{`"mountainRegion":{"name":"San Juans","corner":"southwest Colorado"`, "Red Mountain Pass", inventedText} {
		if !strings.Contains(data, want) {
			t.Errorf("the source data lacks %q", want)
		}
	}
}

func TestBuild_GivenNoKnownRegion_ThenTheSummaryIsBuiltWithoutIt(t *testing.T) {
	for name, lookup := range map[string]LocationSource{
		"no lookup":                 nil,
		"the lookup fails":          &countyLookup{err: errors.New("nominatim is down")},
		"a county not in the table": &countyLookup{county: "Denver County", state: "Colorado", country: "us"},
		"no county":                 &countyLookup{state: "Colorado", country: "us"},
	} {
		t.Run(name, func(t *testing.T) {
			b := build(t, Sources{Discussion: inventedDiscussion{}, Locations: lookup}, redMountainPass, usNow)

			data, err := json.Marshal(b)
			if err != nil {
				t.Fatal(err)
			}
			if b.MountainRegion != nil || strings.Contains(string(data), "mountainRegion") {
				t.Errorf("MountainRegion = %+v, want it left out", b.MountainRegion)
			}
			if b.Discussion.Text == nil || b.ShareKey == "" || b.Hash == "" {
				t.Errorf("discussion %+v, key %q, hash %q: the rest of the bundle should be there", b.Discussion, b.ShareKey, b.Hash)
			}
		})
	}
}

type downElevation struct{ calls int }

func (e *downElevation) GetElevationPoint(_, _ float64) (*usgs.ElevationPointAPIResponse, error) {
	e.calls++
	return nil, errors.New("usgs is down")
}

type ourayPlace struct{}

func (ourayPlace) Lookup(_, _ float64) (*openstreetmap.LookupAPIResponse, error) {
	resp := &openstreetmap.LookupAPIResponse{}
	resp.Address.County, resp.Address.State, resp.Address.CountryCode = "Ouray County", "Colorado", "us"
	return resp, nil
}

func TestBuild_GivenElevationFails_ThenTheBundleStillHasTheRegionAndElevationIsNotAsked(t *testing.T) {
	elevation := &downElevation{}
	lookup := location.NewLocationServiceWithProviders(slog.New(slog.NewTextHandler(io.Discard, nil)), elevation, nil, ourayPlace{}, nil)

	b := build(t, Sources{Locations: lookup}, redMountainPass, usNow)

	if b.MountainRegion == nil || b.MountainRegion.Name != "San Juans" {
		t.Errorf("MountainRegion = %+v, want the San Juans", b.MountainRegion)
	}
	if elevation.calls != 0 {
		t.Errorf("elevation was asked %d times, want 0", elevation.calls)
	}
}

func TestBuild_GivenTwoPointsWithOneShareKey_ThenTheyShareTheRegionAndTheHash(t *testing.T) {
	lookup := ouray()
	near := redMountainPass
	near.Coordinates = types.Coords{Latitude: 37.9012, Longitude: -107.7091}

	a := build(t, Sources{Locations: lookup}, redMountainPass, usNow)
	b := build(t, Sources{Locations: lookup}, near, usNow)

	if a.ShareKey != b.ShareKey || a.Hash != b.Hash {
		t.Errorf("keys %q and %q, hashes %q and %q", a.ShareKey, b.ShareKey, a.Hash, b.Hash)
	}
	// The county is asked of the rounded point, so a county line between two such points can't split them.
	want := types.Coords{Latitude: 37.9, Longitude: -107.71}
	if len(lookup.asked) != 2 || lookup.asked[0] != want || lookup.asked[1] != want {
		t.Errorf("asked about %+v, want %+v twice", lookup.asked, want)
	}
	// The region is content, not identity: a failed lookup must not give the point a second stored summary.
	without := build(t, Sources{Locations: &countyLookup{err: errors.New("down")}}, redMountainPass, usNow)
	if without.ShareKey != a.ShareKey || without.Hash == a.Hash {
		t.Errorf("without the region: key %q, hash %q; with it: key %q, hash %q", without.ShareKey, without.Hash, a.ShareKey, a.Hash)
	}
}
