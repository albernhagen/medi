package officialplaces

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func load(t *testing.T) *List {
	t.Helper()
	list, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// Load checks every entry: this is the test that fails for a duplicate id, an unknown kind or region, or a
// point out of range in places.yaml.
func TestLoad_TheFileIsValidAndCoversNineStatesAndProvinces(t *testing.T) {
	counts := map[string]int{}
	for _, p := range load(t).All() {
		counts[p.State]++
	}
	total := 0
	for state := range states {
		if counts[state] < 10 {
			t.Errorf("%s has %d places, want at least 10", state, counts[state])
		}
		total += counts[state]
	}
	if total < 200 || len(states) != 9 {
		t.Errorf("%d places in %d states and provinces, want at least 200 in 9", total, len(states))
	}
}

func TestLoad_HoldsThePlacesTheTicketNames(t *testing.T) {
	byID := map[string]Place{}
	for _, p := range load(t).All() {
		byID[p.ID] = p
	}
	for id, name := range map[string]string{
		"red-mountain-pass-co": "Red Mountain Pass", "wolf-creek-pass-co": "Wolf Creek Pass", "togwotee-pass-wy": "Togwotee Pass",
		"snowy-range-pass-wy": "Snowy Range Pass", "grand-mesa-co": "Grand Mesa", "boulder-mountain-bc": "Boulder Mountain",
		"alta-ut": "Alta", "jackson-hole-wy": "Jackson Hole", "rogers-pass-bc": "Rogers Pass",
	} {
		if byID[id].Name != name {
			t.Errorf("%s is %q, want %q", id, byID[id].Name, name)
		}
	}
	if got := byID["grand-mesa-co"].AlsoCalled; len(got) == 0 || got[0] != "Skyway" {
		t.Errorf("Grand Mesa is also called %v, want Skyway", got)
	}
}

const valid = `- id: molas-pass-co
  name: Molas Pass
  alsoCalled: [Molas Divide]
  kind: pass
  latitude: 37.7383
  longitude: -107.698
  elevationFeet: 10910
  region: San Juans
  state: Colorado
  country: US
`

func TestParse_GivenAWrongEntry_ThenAnErrorThatNamesItAndTheReason(t *testing.T) {
	if _, err := Parse([]byte(valid)); err != nil {
		t.Fatalf("the valid entry: %v", err)
	}
	for name, tc := range map[string]struct{ from, to, want string }{
		"a duplicate id":              {valid, valid + valid, "molas-pass-co: the id is there twice"},
		"an unknown kind":             {"kind: pass", "kind: col", `molas-pass-co: the kind "col" is unknown`},
		"no kind":                     {"  kind: pass\n", "", `molas-pass-co: the kind "" is unknown`},
		"an unknown region":           {"San Juans", "San Juan Mountains", `molas-pass-co: the region "San Juan Mountains"`},
		"another state's region":      {"San Juans", "Tetons", `molas-pass-co: the region "Tetons"`},
		"a latitude out of range":     {"37.7383", "97.7383", "molas-pass-co: the point 97.7383, -107.698"},
		"a lost minus sign":           {"-107.698", "107.698", "molas-pass-co: the point 37.7383, 107.698"},
		"a latitude not a number":     {"37.7383", ".nan", "molas-pass-co: the point NaN, -107.698"},
		"no longitude":                {"  longitude: -107.698\n", "", "molas-pass-co: the point 37.7383, 0"},
		"no elevation":                {"  elevationFeet: 10910\n", "", "molas-pass-co: the elevation 0 ft"},
		"an elevation above Denali":   {"10910", "109100", "molas-pass-co: the elevation 109100 ft"},
		"no alsoCalled":               {"  alsoCalled: [Molas Divide]\n", "", "molas-pass-co: alsoCalled is missing"},
		"an empty other name":         {"Molas Divide", `""`, `molas-pass-co: the other name ""`},
		"no name":                     {"  name: Molas Pass\n", "", `molas-pass-co: the name ""`},
		"a name with a control mark":  {"name: Molas Pass", "name: Molas\u202ePass", "molas-pass-co: the name"},
		"an unknown state":            {"state: Colorado", "state: Nevada", `molas-pass-co: the state "Nevada"`},
		"another country":             {"country: US", "country: CA", `molas-pass-co: the country is "CA"`},
		"an id with another state":    {"id: molas-pass-co", "id: molas-pass-ut", "molas-pass-ut: the id must end in -co"},
		"an id that is no slug":       {"id: molas-pass-co", "id: Molas Pass-co", "Molas Pass-co: the id"},
		"no id":                       {"id: molas-pass-co", `id: ""`, `entry 1 ("Molas Pass"): the id ""`},
		"a field that does not exist": {"  country: US\n", "  country: US\n  county: Ouray\n", "field county not found"},
		"an empty file":               {valid, "[]", "the list has 0 places"},
		"too many places":             {valid, strings.Repeat(valid, MaxPlaces+1), "the list has 501 places"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(strings.Replace(valid, tc.from, tc.to, 1)))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want %q in it", err, tc.want)
			}
		})
	}
}

func TestNear_GivenAPoint_ThenThePlacesWithinTheRadiusNearestFirst(t *testing.T) {
	list := load(t)
	near, err := list.Near(37.898, -107.713, DefaultRadiusMiles)
	if err != nil || len(near) < 4 || near[0].ID != "red-mountain-pass-co" || near[0].DistanceMiles != 0 {
		t.Fatalf("near = %+v, %v", near, err)
	}
	for i, p := range near {
		if p.DistanceMiles > DefaultRadiusMiles || i > 0 && p.DistanceMiles < near[i-1].DistanceMiles {
			t.Errorf("place %d, %s, is %v miles away", i, p.ID, p.DistanceMiles)
		}
	}
	wide, err := list.Near(37.898, -107.713, MaxRadiusMiles)
	if err != nil || len(wide) <= len(near) {
		t.Errorf("%d places within 100 miles and %d within 25, %v", len(wide), len(near), err)
	}
	if none, err := list.Near(0, 0, MaxRadiusMiles); err != nil || len(none) != 0 {
		t.Errorf("near 0, 0 = %v, %v", none, err)
	}
}

func TestNear_GivenABadPointOrRadius_ThenAnError(t *testing.T) {
	list, nan := load(t), math.NaN()
	for _, p := range [][2]float64{{91, 0}, {-91, 0}, {0, 181}, {0, -181}, {nan, 0}, {0, nan}} {
		if _, err := list.Near(p[0], p[1], 25); !errors.Is(err, ErrInvalidPoint) {
			t.Errorf("point %v: %v", p, err)
		}
	}
	for _, miles := range []float64{0, -1, 100.1, nan, math.Inf(1)} {
		if _, err := list.Near(40, -106, miles); !errors.Is(err, ErrInvalidRadius) {
			t.Errorf("radius %v: %v", miles, err)
		}
	}
}
