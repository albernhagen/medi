package summary

import (
	"fmt"
	"strconv"
	"strings"
)

// dangerWords names the ratings that put a whole band in the avoid list.
var dangerWords = map[int]string{3: "Considerable", 4: "High", 5: "Extreme"}

// Fixed words for avoid items.
const (
	reasonRated       = "Rated by the avalanche center for today."
	reasonListed      = "Listed by the avalanche center."
	reasonCut         = "The avalanche center lists more problems than Medi reads. See its forecast."
	reasonNoLocations = "Medi can't read every place the center names. See its forecast."
	unnamedProblem    = "Avalanche problem"
	moreProblems      = "More problems"
)

// avoidOf builds the avoid list from the center's own ratings and problems, so nothing the center names
// is left out and nothing is added: one item for each danger rating of Considerable or higher, highest
// first, then one for each listed problem in the center's order. When some of a problem's locations are
// missing, cut or unreadable, its reason says so and sends the reader to the center's forecast.
func avoidOf(danger DangerDay, av AvalancheSection) []Suggestion {
	out := []Suggestion{}
	for level := 5; level >= 3; level-- {
		set := map[cell]bool{}
		for _, band := range Bands {
			if r := bandOf(danger, band); r.State != "rated" || r.Level != level {
				continue
			}
			for _, a := range Aspects {
				set[cell{aspect: a, band: band}] = true
			}
		}
		if len(set) > 0 {
			out = append(out, Suggestion{Title: dangerWords[level] + " danger", Places: placesOf(set), Reason: reasonRated})
		}
	}
	for _, p := range av.Problems {
		s := Suggestion{Title: p.Name, Places: []Place{}, Reason: problemReason(p)}
		if s.Title == "" {
			s.Title = unnamedProblem
		}
		places, rest := PlacesOf(p.Locations)
		s.Places = append(s.Places, places...)
		if len(places) == 0 || len(rest) > 0 || p.LocationsCut {
			s.Reason = reasonNoLocations
		}
		out = append(out, s)
	}
	if av.ProblemsCut {
		out = append(out, Suggestion{Title: moreProblems, Places: []Place{}, Reason: reasonCut})
	}
	return out
}

// problemReason is the center's likelihood and size, such as "Likelihood possible, size 1 to 2."
func problemReason(p Problem) string {
	var parts []string
	if p.Likelihood != "" {
		parts = append(parts, "likelihood "+strings.ToLower(p.Likelihood))
	}
	if size := SizeText(p.SizeMin, p.SizeMax); size != "" {
		parts = append(parts, "size "+size)
	}
	if len(parts) == 0 {
		return reasonListed
	}
	text := strings.Join(parts, ", ")
	return fmt.Sprintf("%s%s.", strings.ToUpper(text[:1]), text[1:])
}

// SizeText is a problem's size range, such as "1 to 2.5", or "" when the center gave none.
func SizeText(low, high *float64) string {
	num := func(v *float64) string { return strconv.FormatFloat(*v, 'f', -1, 64) }
	switch {
	case low != nil && high != nil && *low != *high:
		return num(low) + " to " + num(high)
	case low != nil:
		return num(low)
	case high != nil:
		return num(high)
	}
	return ""
}
