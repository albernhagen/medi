package avalanche

import (
	"errors"
	"math"
	"testing"
)

// square is a closed ring with corners at the given longitudes and latitudes.
func square(west, south, east, north float64) [][2]float64 {
	return [][2]float64{{west, south}, {east, south}, {east, north}, {west, north}, {west, south}}
}

func TestOverlaps(t *testing.T) {
	zone := ZoneOutline{Polygons: [][][][2]float64{
		{square(-108, 37, -107, 38), square(-107.6, 37.4, -107.4, 37.6)},
		{square(-100, 40, -99, 41)},
	}}
	// A U with its opening to the north: the box in the opening is inside the U's own box, but not in the zone.
	horseshoe := ZoneOutline{Polygons: [][][][2]float64{{{{0, 0}, {9, 0}, {9, 9}, {8, 9}, {8, 1}, {1, 1}, {1, 9}, {0, 9}, {0, 0}}}}}
	for name, tc := range map[string]struct {
		zone ZoneOutline
		box  Box
		want bool
	}{
		"the zone is in the box":              {zone, Box{36, -109, 39, -106}, true},
		"the box is in the zone":              {zone, Box{37.1, -107.9, 37.2, -107.8}, true},
		"only an edge crosses":                {zone, Box{37.2, -109, 37.3, -106}, true},
		"the second part":                     {zone, Box{40.9, -99.1, 42, -98}, true},
		"far away":                            {zone, Box{45, -120, 46, -119}, false},
		"they share only a border":            {zone, Box{38, -108, 39, -107}, false},
		"the box is in the hole":              {zone, Box{37.45, -107.55, 37.55, -107.45}, false},
		"the box is in a bay of the zone":     {horseshoe, Box{3, 3, 20, 5}, false},
		"the box reaches from the bay inland": {horseshoe, Box{3, 3, 5, 8.5}, true},
		"no outline":                          {ZoneOutline{}, Box{-90, -180, 90, 180}, false},
	} {
		if got := tc.zone.Overlaps(tc.box); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

func TestMiddle(t *testing.T) {
	zone := ZoneOutline{Polygons: [][][][2]float64{{square(-108, 37, -107, 38)}, {square(-107, 37.5, -106.5, 39)}}}
	if latitude, longitude := zone.Middle(); latitude != 38 || longitude != -107.25 {
		t.Errorf("middle = %g, %g", latitude, longitude)
	}
}

func TestBoxCheck(t *testing.T) {
	if err := (Box{South: -90, West: -180, North: 90, East: 180}).Check(); err != nil {
		t.Errorf("the whole map: %v", err)
	}
	for _, box := range []Box{{}, {38, -108, 37, -107}, {37, -107, 38, -108}, {-91, 0, 1, 1}, {0, 0, 91, 1}, {0, -181, 1, 1}, {0, 0, 1, 181}, {math.NaN(), 0, 1, 1}} {
		if err := box.Check(); !errors.Is(err, ErrInvalidBox) {
			t.Errorf("%+v: %v", box, err)
		}
	}
}
