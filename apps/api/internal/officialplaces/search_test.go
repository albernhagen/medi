package officialplaces

import (
	"strings"
	"testing"
)

func searchList() *List {
	place := func(id, name, kind string, alsoCalled ...string) Place {
		return Place{ID: id, Name: name, Kind: kind, AlsoCalled: alsoCalled}
	}
	return &List{places: []Place{
		place("bald-pass", "Bald Mountain Pass", "pass"),
		place("stevens", "Stevens Pass", "pass"),
		place("helens", "Mount St. Helens", "peak"),
		place("baker-ski", "Mount Baker Ski Area", "ski area", "Mt. Baker", "Baker"),
		place("baker", "Mount Baker", "peak"),
		place("red-pass", "Red Mountain Pass", "pass"),
		place("redfish", "Redfish Lake", "lake"),
		place("red-resort", "Red Mountain Resort", "ski area", "RED Mountain"),
		place("sun-valley", "Sun Valley", "ski area", "Bald Mountain", "Baldy"),
		place("kings", "Kings Peak", "peak"),
		place("basin", "Arapahoe Basin", "ski area", "A-Basin"),
	}}
}

func TestListSearch_GivenAQuery_ThenTheMatchesBestFirst(t *testing.T) {
	for name, c := range map[string]struct{ query, want string }{
		"the whole name, then another name":           {"mount baker", "baker baker-ski"},
		"case and punctuation ignored, mt. is mount":  {"MT. Baker!", "baker baker-ski"},
		"another name whole, before a name's start":   {"Red Mountain", "red-resort red-pass"},
		"another name before a start of the other":    {"bald mountain", "sun-valley bald-pass"},
		"the start of a word":                         {"redf", "redfish"},
		"a whole word inside, in the file's order":    {"mountain", "bald-pass red-pass red-resort sun-valley"},
		"each word starts a word":                     {"red pa", "red-pass"},
		"st is saint":                                 {"mount st helens", "helens"},
		"st starts Stevens too, before a word inside": {"st", "stevens helens"},
		"an apostrophe the list doesn't write":        {"king's", "kings"},
		"the same with a curly one":                   {"king’s", "kings"},
		"a hyphen is a space":                         {"a basin", "basin"},
		"letters inside a word don't match":           {"ountain", ""},
		"a word more than the name has":               {"red mountain pass colorado", ""},
		"punctuation alone":                           {"--", ""},
		"nothing like it":                             {"zzz", ""},
	} {
		t.Run(name, func(t *testing.T) {
			var ids []string
			for _, p := range searchList().Search(c.query, 10) {
				ids = append(ids, p.ID)
			}
			if got := strings.Join(ids, " "); got != c.want {
				t.Errorf("Search(%q) = %q, want %q", c.query, got, c.want)
			}
		})
	}
	if got := searchList().Search("mountain", 2); len(got) != 2 || got[0].ID != "bald-pass" {
		t.Errorf("with a limit of 2: %+v", got)
	}
}

func TestListSearch_GivenTheRealList_ThenEveryPlaceAnswersToEachOfItsNames(t *testing.T) {
	list, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list.All() {
		for _, name := range append([]string{p.Name}, p.AlsoCalled...) {
			found := list.Search(name, 5)
			ok := false
			for _, f := range found {
				ok = ok || f.ID == p.ID
			}
			if !ok {
				t.Errorf("a search for %q doesn't find %s", name, p.ID)
			}
		}
	}
}

func TestPlaceIs_GivenAPlaceOnTheMap_ThenTheSameOnlyNearbyAndByName(t *testing.T) {
	alta := Place{Name: "Alta", AlsoCalled: []string{"Alta Ski Area"}, Kind: "ski area", Latitude: 40.58, Longitude: -111.63}
	pass := Place{Name: "Red Mountain Pass", AlsoCalled: []string{"Skyway"}, Kind: "pass", Latitude: 37.898, Longitude: -107.713}
	kings := Place{Name: "Kings Peak", AlsoCalled: []string{"Parleys Pass"}, Kind: "peak", Latitude: 40.776, Longitude: -110.373}
	for name, c := range map[string]struct {
		place      Place
		name, kind string
		north      float64 // degrees: 0.014 is just under a mile, 0.015 just over
		want       bool
	}{
		"the same name":                     {pass, "red mountain pass", "pass", 0.014, true},
		"another kind, as the map files it": {pass, "Red Mountain Pass", "other", 0, true},
		"another name":                      {pass, "Skyway", "other", 0, true},
		"over a mile away":                  {pass, "Red Mountain Pass", "pass", 0.015, false},
		"another name nearby":               {pass, "Red Mountain No 3", "peak", 0, false},
		"its trailhead":                     {pass, "Red Mountain Pass Trailhead", "trailhead", 0, false},
		"a ski area's longer name":          {alta, "Alta Ski Resort", "ski area", 0, true},
		"a shop named after a ski area":     {alta, "Alta Ski Shop", "other", 0, false},
		"an apostrophe on the map":          {kings, "King’s Peak", "peak", 0, true},
		"an apostrophe in another name":     {kings, "Parley's Pass", "pass", 0, true},
	} {
		if got := c.place.Is(c.name, c.kind, c.place.Latitude+c.north, c.place.Longitude); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
