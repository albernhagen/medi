package region

import (
	"slices"
	"testing"
)

func TestOf(t *testing.T) {
	for name, tc := range map[string]struct{ county, state, country, want string }{
		"Red Mountain Pass":           {"Ouray County", "Colorado", "US", "San Juans"},
		"no word County, other case":  {" ouray ", "colorado", "us", "San Juans"},
		"a county of several words":   {"Lewis and Clark County", "Montana", "US", "Rocky Mountain Front"},
		"a district, as looked up":    {"Regional District of Kootenay Boundary", "British Columbia", "CA", "West Kootenay"},
		"a district, the other way":   {"Kootenay Boundary Regional District", "British Columbia", "CA", "West Kootenay"},
		"a district with a dash":      {"Columbia–Shuswap Regional District", "British Columbia", "CA", "northern Selkirks and Monashees"},
		"a district with a number":    {"Improvement District No. 9", "Alberta", "CA", "Banff and Lake Louise"},
		"another number":              {"Improvement District No. 12", "Alberta", "CA", "Jasper"},
		"a county not in the table":   {"Denver County", "Colorado", "US", ""},
		"no county":                   {"", "Colorado", "US", ""},
		"nothing but the word County": {"County", "Colorado", "US", ""},
		"a state not in the table":    {"Ouray County", "Nevada", "US", ""},
		"the state in another land":   {"Ouray County", "Colorado", "CA", ""},
	} {
		t.Run(name, func(t *testing.T) {
			got, others, ok := Of(tc.county, tc.state, tc.country)
			if got.Name != tc.want || ok != (tc.want != "") || ok != (len(others) > 0) {
				t.Errorf("Of = %+v, %d others, %v; want %q", got, len(others), ok, tc.want)
			}
		})
	}
	// Four states have a San Juan County, and each is another place.
	for state, want := range map[string]string{"Colorado": "San Juans", "Utah": "La Sal and Abajo Mountains", "New Mexico": "", "Washington": ""} {
		if got, _, _ := Of("San Juan County", state, "US"); got.Name != want {
			t.Errorf("San Juan County, %s = %q, want %q", state, got.Name, want)
		}
	}
}

func TestOf_RedMountainPassIsInTheSanJuansWithTheOtherRegionsApart(t *testing.T) {
	got, others, _ := Of("Ouray County", "Colorado", "US")
	if got.Corner != "southwest Colorado" || !slices.Contains(got.Places, "Red Mountain Pass") || !slices.Contains(got.AlsoCalled, "southern mountains") {
		t.Errorf("Of = %+v", got)
	}
	names := []string{}
	for _, o := range others {
		names = append(names, o.Name)
	}
	if len(others) != 9 || slices.Contains(names, "San Juans") || !slices.Contains(names, "Park Range") {
		t.Errorf("others = %v", names)
	}
}

func TestHas(t *testing.T) {
	for _, tc := range []struct {
		name, state, country string
		want                 bool
	}{
		{"San Juans", "Colorado", "US", true},
		{"Sangre de Cristo", "New Mexico", "US", true},
		{"San Juans", "Utah", "US", false},
		{"San Juans", "Colorado", "CA", false},
		{"san juans", "Colorado", "US", false},
		{"", "Colorado", "US", false},
	} {
		if got := Has(tc.name, tc.state, tc.country); got != tc.want {
			t.Errorf("Has(%q, %q, %q) = %v", tc.name, tc.state, tc.country, got)
		}
	}
}

// Every county is in one region, or two areas of a county could get different answers.
func TestTable_EachCountyIsInOneRegion(t *testing.T) {
	counts := map[string]int{}
	for _, s := range table {
		names, counties := map[string]bool{}, map[string]string{}
		for _, r := range s.regions {
			if r.Name == "" || r.Corner == "" || len(r.Places) == 0 || len(r.counties) == 0 || names[r.Name] {
				t.Errorf("%s: %q is not whole, or is there twice", s.name, r.Name)
			}
			names[r.Name] = true
			for _, c := range r.counties {
				if other, dup := counties[key(c)]; dup || key(c) == "" {
					t.Errorf("%s: %q is in %q and in %q", s.name, c, other, r.Name)
				}
				counties[key(c)] = r.Name
				if got, _, ok := Of(c, s.name, s.country); !ok || got.Name != r.Name {
					t.Errorf("%s: Of(%q) = %q, want %q", s.name, c, got.Name, r.Name)
				}
			}
		}
		if counts[s.name] > 0 {
			t.Errorf("%s is there twice", s.name)
		}
		counts[s.name] = len(counties)
	}
	if counts["Colorado"] != 39 || len(counts) != 9 {
		t.Errorf("counties = %v, want 39 for Colorado and 9 states and provinces", counts)
	}
}
