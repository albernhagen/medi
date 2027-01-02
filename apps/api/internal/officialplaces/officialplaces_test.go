package officialplaces

import (
	"errors"
	"math"
	"slices"
	"strconv"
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

// A live check of every entry corrected these (docs/features/official-places.md): the ones whose point moved,
// and the ones whose elevation is the ground's at a point that stayed.
func TestLoad_HoldsTheLiveChecksCorrections(t *testing.T) {
	byID := map[string]Place{}
	for _, p := range load(t).All() {
		byID[p.ID] = p
	}
	for id, want := range map[string][3]float64{
		"slumgullion-pass-co":    {37.9847, -107.2231, 11530},
		"grand-mesa-co":          {39.0433, -108.0671, 10621},
		"battle-pass-wy":         {41.1538, -106.9809, 9955},
		"fourth-of-july-pass-id": {47.6211, -116.5231, 3069},
		"bobcat-pass-nm":         {36.7, -105.34, 9820},
		"enchanted-forest-nm":    {36.7001, -105.3479, 9800},
		"boulder-mountain-ut":    {38.0869, -111.4341, 11079},
		"coquihalla-summit-bc":   {49.5974, -121.0782, 4081},
		"cayoosh-pass-bc":        {50.3779, -122.4844, 4183},
		"duffey-lake-bc":         {50.4052, -122.3122, 3725},
		"pine-pass-bc":           {55.3495, -122.6146, 3061},
		"abraham-lake-ab":        {52.2064, -116.4526, 4330},
		"crowsnest-pass-ab":      {49.63, -114.693, 4455},
		"mount-edith-cavell-ab":  {52.6673, -118.0572, 11033},
	} {
		if p := byID[id]; [3]float64{p.Latitude, p.Longitude, p.ElevationFeet} != want {
			t.Errorf("%s is at %v, %v and %v ft, want %v", id, p.Latitude, p.Longitude, p.ElevationFeet, want)
		}
	}
	for id, feet := range map[string]float64{
		"wolf-creek-ski-area-co": 10640, "echo-mountain-co": 10455, "sundance-ut": 6485, "fairview-canyon-ut": 9530,
		"jackson-hole-wy": 7985, "sleeping-giant-wy": 6946, "turner-mountain-mt": 4929, "maverick-mountain-mt": 7066,
		"hyalite-canyon-mt": 7038, "apex-mountain-bc": 5530, "boulder-mountain-bc": 5564, "clemina-creek-bc": 3332,
		"shames-mountain-bc": 2667,
	} {
		if byID[id].ElevationFeet != feet {
			t.Errorf("%s is at %v ft, want %v", id, byID[id].ElevationFeet, feet)
		}
	}
}

// The plateau's peak is not Utah Route 12's summit, so a search for the road summit must not answer it (MEDI-871).
func TestLoad_BoulderMountainUtahIsNotCalledASummit(t *testing.T) {
	for _, p := range load(t).All() {
		if p.ID == "boulder-mountain-ut" {
			if want := []string{"Aquarius Plateau"}; !slices.Equal(p.AlsoCalled, want) {
				t.Errorf("%s is also called %q, want %q", p.ID, p.AlsoCalled, want)
			}
			return
		}
	}
	t.Error("boulder-mountain-ut is not in the list")
}

// A search for a town, a long road or a whole canyon must not answer one place in or near it.
func TestLoad_NoPlaceIsAlsoCalledByTheNameOfAnother(t *testing.T) {
	others := []string{"West Yellowstone", "Island Park", "Waterton", "Icefields Parkway", "Going-to-the-Sun Road", "Little Cottonwood Canyon"}
	for _, p := range load(t).All() {
		for _, name := range p.AlsoCalled {
			if slices.Contains(others, name) {
				t.Errorf("%s is also called %q, which is another place", p.ID, name)
			}
		}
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
		"a second document":           {valid, valid + "---\n" + valid, "more than one YAML document"},
		"a broken second document":    {valid, valid + "---\n- id: [", "can't be read"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(strings.Replace(valid, tc.from, tc.to, 1)))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want %q in it", err, tc.want)
			}
		})
	}
}

func TestInState_GivenANameOrItsLetters_ThenThatStatesPlacesOnly(t *testing.T) {
	list := load(t)
	total := 0
	for name, state := range states {
		want, err := list.InState(name)
		if err != nil || len(want) == 0 || slices.ContainsFunc(want, func(p Place) bool { return p.State != name }) {
			t.Fatalf("%s: %d places, %v", name, len(want), err)
		}
		total += len(want)
		if got, err := list.InState(" " + strings.ToUpper(state.code) + " "); err != nil || len(got) != len(want) {
			t.Errorf("%s by its letters: %d places, %v; want %d", name, len(got), err, len(want))
		}
	}
	if total != len(list.All()) {
		t.Errorf("the states have %d places, the list %d", total, len(list.All()))
	}
	for _, state := range []string{"", "Texas"} {
		if got, err := list.InState(state); !errors.Is(err, ErrUnknownState) || got != nil {
			t.Errorf("%q: %v, %v", state, got, err)
		}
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

func TestNearby_GivenAPoint_ThenOnlyThePlacesWithinAMileAndAtMostFive(t *testing.T) {
	near, err := load(t).Nearby(37.9, -107.713)
	if err != nil || len(near) != 1 || near[0].ID != "red-mountain-pass-co" || near[0].DistanceMiles <= 0 {
		t.Errorf("near = %+v, %v", near, err)
	}
	var file strings.Builder
	for i := range 8 {
		// Each 0.14 miles farther north, so the last is 0.97 miles away.
		entry := strings.Replace(valid, "molas-pass-co", "molas-"+string(rune('a'+7-i))+"-co", 1)
		file.WriteString(strings.Replace(entry, "37.7383", strconv.FormatFloat(37.7383+float64(7-i)*0.002, 'f', -1, 64), 1))
	}
	list, err := Parse([]byte(file.String()))
	if err != nil {
		t.Fatal(err)
	}
	near, err = list.Nearby(37.7383, -107.698)
	if err != nil || len(near) != MaxNearby || near[0].ID != "molas-a-co" || near[4].ID != "molas-e-co" {
		t.Errorf("near = %+v, %v; want the nearest five", near, err)
	}
	if near, err := list.Nearby(91, 0); !errors.Is(err, ErrInvalidPoint) || len(near) != 0 {
		t.Errorf("a bad point: %+v, %v", near, err)
	}
}

func TestGet_GivenAnID_ThenThePlaceOrFalse(t *testing.T) {
	if p, ok := load(t).Get("wolf-creek-pass-co"); !ok || p.Name != "Wolf Creek Pass" {
		t.Errorf("got %+v, %v", p, ok)
	}
	for _, id := range []string{"", "Wolf Creek Pass", "P0000000000000000001"} {
		if p, ok := load(t).Get(id); ok {
			t.Errorf("%q = %+v, want none", id, p)
		}
	}
}

func TestNamed_GivenANameAndAPoint_ThenThePlaceOfThatNameWithinAMile(t *testing.T) {
	list, err := Parse([]byte(valid + strings.NewReplacer("molas-pass-co", "mount-molas-co", "Molas Pass", "Mount Molas", "[Molas Divide]", "[]", "37.7383", "37.74").Replace(valid)))
	if err != nil {
		t.Fatal(err)
	}
	const lat, lon = 37.7383, -107.698
	for _, c := range []struct {
		name     string
		lat, lon float64
		want     string
	}{
		{"Molas Pass", lat, lon, "molas-pass-co"},
		{" molas  PASS ", lat + 0.9/69.1, lon, "molas-pass-co"},
		{"Molas Divide", lat, lon, "molas-pass-co"},
		{"Mt. Molas", lat, lon, "mount-molas-co"},
		{"Molas Pass", lat - 1.1/69.1, lon, ""},
		{"Molas Pass parking", lat, lon, ""},
		{"Molas", lat, lon, ""},
		{"US 550", lat, lon, ""},
		{"!", lat, lon, ""},
		{"", lat, lon, ""},
		{"Molas Pass", math.NaN(), lon, ""},
	} {
		if p, ok := list.Named(c.name, c.lat, c.lon); p.ID != c.want || ok != (c.want != "") {
			t.Errorf("%q at %v, %v = %q, %v; want %q", c.name, c.lat, c.lon, p.ID, ok, c.want)
		}
	}
}

func TestForArea_GivenANameAndAPoint_ThenThePlaceTheSiteWouldSaveItOn(t *testing.T) {
	list := load(t)
	for _, c := range []struct {
		about, name string
		lat, lon    float64
		want        string
	}{
		{"its name, 0.7 miles off", "wolf creek pass", 37.4929, -106.8018, "wolf-creek-pass-co"},
		{"another name at its point", "My pass", 37.4829, -106.8018, "wolf-creek-pass-co"},
		{"another name, 0.07 miles off", "My pass", 37.4839, -106.8018, "wolf-creek-pass-co"},
		{"another name, 0.3 miles off", "My pass", 37.4872, -106.8018, ""},
		{"no name, 0.3 miles off", "", 37.4872, -106.8018, ""},
		{"far from any", "Wolf Creek Pass", 41, -100, ""},
	} {
		if p, ok := list.ForArea(c.name, c.lat, c.lon); p.ID != c.want || ok != (c.want != "") {
			t.Errorf("%s: %q, %v, want %q", c.about, p.ID, ok, c.want)
		}
	}
}

func TestSameWholeName(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"Mt. Baker", "mount baker", true}, {"Rogers Pass", "Rogers Pass Discovery Centre", false}, {"", "", false}} {
		if got := SameWholeName(c.a, c.b); got != c.want {
			t.Errorf("SameWholeName(%q, %q) = %v", c.a, c.b, got)
		}
	}
}
