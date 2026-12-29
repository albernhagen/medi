package summary

import (
	"slices"
	"strings"
)

// Place is a set of aspects that all apply in every one of a set of elevation bands. Both lists are in
// a fixed order: aspects clockwise from N, bands from below treeline up.
type Place struct {
	Aspects []string `json:"aspects"`
	Bands   []string `json:"bands"`
}

// cell is one aspect in one band, the unit every safety rule works on.
type cell struct{ aspect, band string }

// cells lists each aspect and band pair in the place.
func (p Place) cells() []cell {
	out := make([]cell, 0, len(p.Aspects)*len(p.Bands))
	for _, b := range p.Bands {
		for _, a := range p.Aspects {
			out = append(out, cell{aspect: a, band: b})
		}
	}
	return out
}

// placesOf groups cells without losing or adding one: bands with exactly the same aspects share a
// place, the highest band first.
func placesOf(set map[cell]bool) []Place {
	var out []Place
	for _, band := range slices.Backward(Bands) {
		var aspects []string
		for _, a := range Aspects {
			if set[cell{aspect: a, band: band}] {
				aspects = append(aspects, a)
			}
		}
		if len(aspects) == 0 {
			continue
		}
		same := slices.IndexFunc(out, func(p Place) bool { return slices.Equal(p.Aspects, aspects) })
		if same < 0 {
			out = append(out, Place{Aspects: aspects, Bands: []string{band}})
			continue
		}
		out[same].Bands = slices.Insert(out[same].Bands, 0, band)
	}
	return out
}

// PlacesOf groups a problem's locations, such as "north upper", into places. rest holds, once each,
// the locations Medi can't read, as the center wrote them.
func PlacesOf(locations []string) (places []Place, rest []string) {
	set := map[cell]bool{}
	for _, loc := range locations {
		aspect, band, _ := strings.Cut(strings.ToLower(strings.TrimSpace(loc)), " ")
		a, okA := problemAspect[aspect]
		b, okB := problemBand[strings.TrimSpace(band)]
		switch {
		case okA && okB:
			set[cell{aspect: a, band: b}] = true
		case !slices.Contains(rest, loc):
			rest = append(rest, loc)
		}
	}
	return placesOf(set), rest
}

// Where writes places in words, such as "N to E, near and above treeline; S, below treeline".
func Where(places []Place) string {
	parts := make([]string, 0, len(places))
	for _, p := range places {
		parts = append(parts, aspectWords(p.Aspects)+", "+bandWords(p.Bands))
	}
	return strings.Join(parts, "; ")
}

// aspectWords names aspects clockwise. A range such as "N to E" is only used for 3 or 4 aspects in a
// row, where it can be read one way round the compass. 5 or more are named by the ones left out:
// "NW to S" could be read as either side.
func aspectWords(aspects []string) string {
	if len(aspects) == len(Aspects) {
		return "all aspects"
	}
	if len(aspects) > 4 {
		var out []string
		for _, a := range Aspects {
			if !slices.Contains(aspects, a) {
				out = append(out, a)
			}
		}
		return "all aspects except " + aspectWords(out)
	}
	var names []string
	for i, a := range Aspects {
		before := Aspects[(i+len(Aspects)-1)%len(Aspects)]
		if !slices.Contains(aspects, a) || slices.Contains(aspects, before) {
			continue // not in the list, or not the first of its run
		}
		var run []string
		for j := i; slices.Contains(aspects, Aspects[j%len(Aspects)]); j++ {
			run = append(run, Aspects[j%len(Aspects)])
		}
		if len(run) > 2 {
			run = []string{run[0] + " to " + run[len(run)-1]}
		}
		names = append(names, run...)
	}
	return joinAnd(names)
}

func bandWords(bands []string) string {
	if len(bands) == len(Bands) {
		return "all elevations"
	}
	return joinAnd(bands) + " treeline"
}

func joinAnd(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	last := len(words) - 1
	return strings.Join(words[:last], ", ") + " and " + words[last]
}
