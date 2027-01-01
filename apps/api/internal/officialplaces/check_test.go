package officialplaces

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
)

type fakeLookups struct {
	spot            Spot
	near, found     []Feature
	spotErr         error
	nearErr, askErr error
	queries         []string
}

func (f *fakeLookups) Spot(float64, float64) (Spot, error)               { return f.spot, f.spotErr }
func (f *fakeLookups) Near(float64, float64, float64) ([]Feature, error) { return f.near, f.nearErr }
func (f *fakeLookups) Search(query string) ([]Feature, error) {
	f.queries = append(f.queries, query)
	return f.found, f.askErr
}

func TestCheck(t *testing.T) {
	molas := Place{ID: "molas-pass-co", Name: "Molas Pass", AlsoCalled: []string{"Molas Divide"}, Latitude: 37.7383, Longitude: -107.698,
		ElevationFeet: 10910, State: "Colorado"}
	at := func(name string, north float64) []Feature { // north in miles
		return []Feature{{Name: name, Latitude: molas.Latitude + north/69.1, Longitude: molas.Longitude}}
	}
	spot := func(feet float64) Spot { return Spot{Name: "US 550", ElevationFeet: feet, ElevationSource: "usgs"} }
	for name, tc := range map[string]struct {
		lookups fakeLookups
		want    []string // a part of each reason
	}{
		"all matches":                       {fakeLookups{spot: spot(10910), near: at("Molas Pass", 0.9)}, nil},
		"300 ft off is allowed":             {fakeLookups{spot: spot(11210), near: at("Molas Pass", 0)}, nil},
		"301 ft too high":                   {fakeLookups{spot: spot(11211), near: at("Molas Pass", 0)}, []string{"the file says 10910 ft, the elevation lookup (usgs) says 11211 ft"}},
		"301 ft too low":                    {fakeLookups{spot: spot(10609), near: at("Molas Pass", 0)}, []string{"says 10609 ft"}},
		"no elevation data":                 {fakeLookups{spot: spot(-1000000), near: at("Molas Pass", 0)}, []string{"no usable elevation here: -1000000 ft"}},
		"another name for it":               {fakeLookups{spot: spot(10910), near: at("Molas Divide", 0)}, nil},
		"found only by name":                {fakeLookups{spot: spot(10910), near: at("Snowdon Peak", 0), found: at("Molas Pass", 0.5)}, nil},
		"the name is too far away":          {fakeLookups{spot: spot(10910), near: at("Molas Pass", 1.1), found: at("Molas Pass", 1.1)}, []string{`no feature called ["Molas Pass" "Molas Divide"] is within 1 mile of the point; the map calls the point "US 550"`}},
		"the location lookup fails":         {fakeLookups{spotErr: errors.New("status 503:\n<html>"), near: at("Molas Pass", 0)}, []string{"the location and elevation lookup failed: status 503: <html>"}},
		"the nearby search fails":           {fakeLookups{spot: spot(10910), nearErr: errors.New("timeout")}, []string{"the name lookup failed: timeout"}},
		"the search by name fails":          {fakeLookups{spot: spot(10910), askErr: errors.New("timeout")}, []string{"the name lookup failed: timeout"}},
		"both the elevation and name wrong": {fakeLookups{spot: spot(9000)}, []string{"says 9000 ft", "no feature called"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := Check(molas, &tc.lookups)
			if len(got) != len(tc.want) {
				t.Fatalf("reasons = %q, want %d", got, len(tc.want))
			}
			for i, want := range tc.want {
				if !strings.Contains(got[i], want) {
					t.Errorf("reason %q, want %q in it", got[i], want)
				}
			}
			for _, q := range tc.lookups.queries {
				if q != "Molas Pass, Colorado" {
					t.Errorf("searched for %q", q)
				}
			}
		})
	}
}

// Check lets an elevation be off by MaxElevationDifferenceFeet, so the texts that say elevationFeet is the
// ground height must say how exact that is.
func TestElevationRule_SaysHowFarAnEntryMayBeFromTheGround(t *testing.T) {
	want := fmt.Sprintf("within %g ft of the looked-up height", MaxElevationDifferenceFeet)
	texts := map[string]string{"places.yaml": string(file)}
	for _, path := range []string{"docs/features/official-places.md", "docs/runbooks/official-places.md"} {
		raw, err := os.ReadFile("../../../../" + path)
		if err != nil {
			t.Fatal(err)
		}
		texts[path] = string(raw)
	}
	for name, text := range texts {
		// A YAML comment wraps onto lines that start with "#".
		if joined := strings.Join(strings.Fields(strings.ReplaceAll(text, "\n#", " ")), " "); !strings.Contains(joined, want) {
			t.Errorf("%s doesn't say %q", name, want)
		}
	}
}

func TestSameName(t *testing.T) {
	for _, tc := range []struct {
		want, feature string
		same          bool
	}{
		{"Alta", "Alta Ski Area", true},
		{"Mount St. Helens", "Mt Saint Helens", true},
		{"RED Mountain", "Red Mountain Resort", true},
		{"49° North", "49° North Mountain Resort", true},
		{"Red Mountain Pass", "Red Mountain No 3", false},
		{"Alta", "Altavista Peak", false},
		{"Alta Ski Area", "Alta", false},
		{"Alta", "", false},
		{"°", "Alta", false},
	} {
		if got := sameName(tc.want, tc.feature); got != tc.same {
			t.Errorf("sameName(%q, %q) = %v", tc.want, tc.feature, got)
		}
	}
}

func TestOneLine_GivenALongAnswerWithControlCharacters_ThenOneShortLine(t *testing.T) {
	got := oneLine("a\x1b[31m\r\nb " + strings.Repeat("x", 500))
	if strings.ContainsAny(got, "\x1b\r\n") || len([]rune(got)) != maxReasonRunes+3 || !strings.HasPrefix(got, "a [31m b x") {
		t.Errorf("oneLine = %q", got)
	}
}
