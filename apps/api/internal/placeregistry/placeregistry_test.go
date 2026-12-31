package placeregistry_test

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"medi/internal/placeregistry"
	"medi/internal/placeregistry/placeregistrytest"
)

var testNow = time.Date(2026, 12, 29, 9, 0, 0, 123456789, time.UTC)

func newService() (*placeregistry.Service, *placeregistrytest.Store) {
	store := placeregistrytest.NewStore()
	return placeregistry.NewService(store, func() time.Time { return testNow }), store
}

// milesNorth is the latitude a given number of miles north of lat.
func milesNorth(lat, miles float64) float64 { return lat + miles/69.05 }

func TestNearbyPlaces_GivenPlacesInAndOutOfAMile_ThenTheOnesWithinNearestFirstWithDistances(t *testing.T) {
	svc, store := newService()
	const lat, lon = 37.8986, -107.7123
	far := store.Add(placeregistry.Place{Name: "far", Latitude: milesNorth(lat, 0.9), Longitude: lon})
	near := store.Add(placeregistry.Place{Name: "near", Latitude: milesNorth(lat, 0.2), Longitude: lon})
	store.Add(placeregistry.Place{Name: "out", Latitude: milesNorth(lat, 1.2), Longitude: lon})
	store.Add(placeregistry.Place{Name: "east", Latitude: lat, Longitude: lon + 0.05}) // about 2.7 miles
	got, err := svc.NearbyPlaces(context.Background(), lat, lon)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != near.ID || got[1].ID != far.ID {
		t.Fatalf("got %+v", got)
	}
	if math.Abs(got[0].DistanceMiles-0.2) > 0.01 || math.Abs(got[1].DistanceMiles-0.9) > 0.01 {
		t.Errorf("distances = %v, %v", got[0].DistanceMiles, got[1].DistanceMiles)
	}
}

func TestNearbyPlaces_GivenSevenPlacesWithinAMile_ThenTheNearestFive(t *testing.T) {
	svc, store := newService()
	for i := range 7 {
		store.Add(placeregistry.Place{Name: "p", Latitude: milesNorth(40, 0.1*float64(7-i)), Longitude: -106})
	}
	got, err := svc.NearbyPlaces(context.Background(), 40, -106)
	if err != nil || len(got) != placeregistry.MaxNearby {
		t.Fatalf("got %d places, %v", len(got), err)
	}
	for i := 1; i < len(got); i++ {
		if got[i].DistanceMiles < got[i-1].DistanceMiles {
			t.Errorf("not nearest first: %+v", got)
		}
	}
	if got[4].DistanceMiles > 0.51 {
		t.Errorf("fifth is %v miles away, want the nearest five", got[4].DistanceMiles)
	}
}

func TestNearbyPlaces_GivenABadPoint_ThenErrInvalidPointWithoutTheStore(t *testing.T) {
	svc, store := newService()
	store.Err = errors.New("must not be called")
	for _, p := range [][2]float64{{91, 0}, {0, -181}, {math.NaN(), 0}} {
		if _, err := svc.NearbyPlaces(context.Background(), p[0], p[1]); !errors.Is(err, placeregistry.ErrInvalidPoint) {
			t.Errorf("%v: err = %v", p, err)
		}
	}
}

func TestCreate_GivenANameWithControlCharacters_ThenTheyAreStrippedAndTheKindDefaultsToOther(t *testing.T) {
	svc, store := newService()
	got, err := svc.Create(context.Background(), " Red\u0000 Mountain\u202e\n Pass ", "", 37.9, -107.7, 11018)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Red Mountain\u202e Pass" && got.Name != "Red Mountain Pass" {
		t.Errorf("name = %q", got.Name)
	}
	if got.Kind != placeregistry.KindOther || got.ElevationFeet != 11018 {
		t.Errorf("place = %+v", got)
	}
	if !got.CreatedAt.Equal(testNow.Truncate(time.Microsecond)) {
		t.Errorf("createdAt = %v", got.CreatedAt)
	}
	if _, ok := store.Places[got.ID]; !ok {
		t.Error("not saved")
	}
}

func TestCreate_GivenABadNameKindOrPoint_ThenAnErrorAndNothingSaved(t *testing.T) {
	svc, store := newService()
	ctx := context.Background()
	cases := []struct {
		name, kind string
		lat        float64
		want       error
	}{
		{"", "", 39, placeregistry.ErrInvalidName},
		{"\u0007\u0008", "", 39, placeregistry.ErrInvalidName},
		{strings.Repeat("é", 61), "", 39, placeregistry.ErrInvalidName},
		{"Mesa", "volcano", 39, placeregistry.ErrInvalidKind},
		{"Mesa", "peak", 95, placeregistry.ErrInvalidPoint},
	}
	for _, c := range cases {
		if _, err := svc.Create(ctx, c.name, c.kind, c.lat, -107, 0); !errors.Is(err, c.want) {
			t.Errorf("%q %q %v: err = %v, want %v", c.name, c.kind, c.lat, err, c.want)
		}
	}
	if store.Creates != 0 {
		t.Errorf("creates = %d", store.Creates)
	}
}

func TestAtPoint_GivenAPlaceAtTheSamePoint_ThenItIsReused(t *testing.T) {
	svc, store := newService()
	existing := store.Add(placeregistry.Place{Name: "Red Mountain Pass", Kind: "pass", Latitude: 37.8986, Longitude: -107.7123})
	got, err := svc.AtPoint(context.Background(), "My pass", "", 37.8986, -107.7123, 0)
	if err != nil || got.ID != existing.ID || store.Creates != 0 {
		t.Errorf("got %+v, %v; creates %d", got, err, store.Creates)
	}
}

func TestAtPoint_GivenOnlyAPlaceTwentyMetresAway_ThenANewPlaceIsMade(t *testing.T) {
	svc, store := newService()
	store.Add(placeregistry.Place{Name: "nearby", Latitude: milesNorth(37.8986, 0.0125), Longitude: -107.7123})
	got, err := svc.AtPoint(context.Background(), "Old area", "", 37.8986, -107.7123, 9000)
	if err != nil || got.Name != "Old area" || got.ElevationFeet != 9000 || store.Creates != 1 {
		t.Errorf("got %+v, %v; creates %d", got, err, store.Creates)
	}
}

func TestGet_GivenAnIDOfTheWrongShape_ThenErrNotFoundWithoutTheStore(t *testing.T) {
	svc, store := newService()
	store.Err = errors.New("must not be called")
	for _, id := range []string{"", "short", "../../users/uid-1/aa", strings.Repeat("a", 21)} {
		if _, err := svc.Get(context.Background(), id); !errors.Is(err, placeregistry.ErrNotFound) {
			t.Errorf("%q: err = %v", id, err)
		}
	}
}

func TestDistanceMiles_GivenOneDegreeOfLatitude_ThenAbout69Miles(t *testing.T) {
	if d := placeregistry.DistanceMiles(39, -107, 40, -107); math.Abs(d-69.1) > 0.2 {
		t.Errorf("distance = %v", d)
	}
}
