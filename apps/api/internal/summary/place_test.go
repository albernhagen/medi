package summary

import (
	"slices"
	"testing"
)

func TestWhereWords(t *testing.T) {
	cases := []struct {
		aspects []string
		bands   []string
		want    string
	}{
		{[]string{"N"}, []string{"above"}, "N, above treeline"},
		{[]string{"N", "NE"}, []string{"near", "above"}, "N and NE, near and above treeline"},
		{[]string{"N", "NE", "NW"}, []string{"below"}, "NW to NE, below treeline"},
		{[]string{"N", "S"}, []string{"above"}, "N and S, above treeline"},
		{[]string{"N", "NE", "E", "SW"}, []string{"above"}, "N to E and SW, above treeline"},
		{[]string{"N", "NE", "E", "SE", "S"}, []string{"above"}, "all aspects except SW to NW, above treeline"},
		{Aspects, Bands, "all aspects, all elevations"},
	}
	for _, tc := range cases {
		if got := Where([]Place{{Aspects: tc.aspects, Bands: tc.bands}}); got != tc.want {
			t.Errorf("%v %v: got %q, want %q", tc.aspects, tc.bands, got, tc.want)
		}
	}
}

// Every one of the 256 sets of aspects, on its own and beside another band, comes back from its places
// unchanged, and no two sets read the same.
func TestPlacesNeverLoseOrAddACell(t *testing.T) {
	words := map[string]int{}
	for mask := 1; mask < 1<<len(Aspects); mask++ {
		for _, other := range []int{0, 0b10110001, mask} {
			set := map[cell]bool{}
			for i, a := range Aspects {
				if mask&(1<<i) != 0 {
					set[cell{a, BandAbove}] = true
				}
				if other&(1<<i) != 0 {
					set[cell{a, BandBelow}] = true
				}
			}
			var got []cell
			for _, p := range placesOf(set) {
				got = append(got, p.cells()...)
			}
			if len(got) != len(set) || slices.ContainsFunc(got, func(c cell) bool { return !set[c] }) {
				t.Fatalf("mask %08b, other %08b: cells %v, want %v", mask, other, got, set)
			}
			if other == 0 {
				text := Where(placesOf(set))
				if before, seen := words[text]; seen {
					t.Fatalf("%q means both %08b and %08b", text, before, mask)
				}
				words[text] = mask
			}
		}
	}
}
