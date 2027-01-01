package main

import (
	"errors"
	"strings"
	"testing"

	"medi/internal/officialplaces"
	"medi/internal/places"
	"medi/internal/types"
)

const twoPlaces = `
- {id: molas-pass-co, name: Molas Pass, alsoCalled: [], kind: pass, latitude: 37.7383, longitude: -107.698, elevationFeet: 10910, region: San Juans, state: Colorado, country: US}
- {id: alta-ut, name: Alta, alsoCalled: [Alta Ski Area], kind: ski area, latitude: 40.588, longitude: -111.638, elevationFeet: 8530, region: Wasatch, state: Utah, country: US}
`

// fakeLocations answers both places' elevations; err fails the lookup for Alta only.
type fakeLocations struct {
	altaFeet float64
	err      error
}

func (f fakeLocations) GetForecastPoint(lat, _ float64) (*types.ForecastPoint, error) {
	feet := 10900.0
	if lat > 40 {
		if f.err != nil {
			return nil, f.err
		}
		feet = f.altaFeet
	}
	return &types.ForecastPoint{Elevation: types.NewElevationFromFeet(feet), ElevationSource: types.ElevationSourceUSGS,
		Location: types.LocationInfo{Name: "US 550"}}, nil
}

func (fakeLocations) GetLocationInfo(float64, float64) (types.LocationInfo, error) {
	return types.LocationInfo{}, nil
}

// fakeSearch finds features by the point only.
type fakeSearch struct{ found []places.Candidate }

func (f fakeSearch) Near(float64, float64, float64, int) ([]places.Candidate, error) {
	return f.found, nil
}
func (f fakeSearch) Search(string, int) ([]places.Candidate, error) { return f.found, nil }

var bothFound = fakeSearch{found: []places.Candidate{
	{Name: "Molas Pass", Latitude: 37.738, Longitude: -107.698},
	{Name: "Alta Ski Area", Latitude: 40.589, Longitude: -111.637},
}}

func runCheck(t *testing.T, file string, l officialplaces.Lookups, args ...string) (code int, stdout, stderr string, pauses int) {
	t.Helper()
	var out, errOut strings.Builder
	code = run(append([]string{"check"}, args...), &out, &errOut, deps{
		load: func() (*officialplaces.List, error) { return officialplaces.Parse([]byte(file)) },
		open: func() (officialplaces.Lookups, error) {
			if l == nil {
				t.Error("the live lookups were opened")
				return nil, errors.New("not expected")
			}
			return l, nil
		},
		pause: func() { pauses++ },
	})
	return code, out.String(), errOut.String(), pauses
}

func TestCheck_GivenOffline_ThenTheBuiltInFileIsValidWithoutAnyLookup(t *testing.T) {
	var out, errOut strings.Builder
	code := run([]string{"check", "-offline"}, &out, &errOut, deps{
		load: officialplaces.Load,
		open: func() (officialplaces.Lookups, error) {
			t.Error("the live lookups were opened")
			return nil, errors.New("not expected")
		},
	})
	if code != 0 || !strings.Contains(out.String(), "The file is valid") {
		t.Errorf("code %d, stdout %q, stderr %q", code, out.String(), errOut.String())
	}
}

func TestCheck_GivenAWrongFile_ThenEachEntryIsNamedAndExit1WithoutAnyLookup(t *testing.T) {
	file := strings.NewReplacer("kind: pass", "kind: col", "-111.638", "111.638").Replace(twoPlaces)
	code, out, _, _ := runCheck(t, file, nil)
	if code != 1 || !strings.Contains(out, `molas-pass-co: the kind "col" is unknown`) || !strings.Contains(out, "alta-ut: the point 40.588, 111.638 is not in Utah") {
		t.Errorf("code %d, stdout %q", code, out)
	}
}

func TestCheck_GivenEveryEntryMatches_ThenExit0AndAPauseBetweenEntries(t *testing.T) {
	code, out, _, pauses := runCheck(t, twoPlaces, lookups{fakeLocations{altaFeet: 8600}, bothFound})
	if code != 0 || !strings.Contains(out, "Checked 2 places against the live lookups: 0 failed.") || pauses != 1 {
		t.Errorf("code %d, stdout %q, %d pauses", code, out, pauses)
	}
}

func TestCheck_GivenAWrongElevationAndAMissingName_ThenTheEntryAndTheReasonsAndExit1(t *testing.T) {
	onlyMolas := fakeSearch{found: bothFound.found[:1]}
	code, out, _, _ := runCheck(t, twoPlaces, lookups{fakeLocations{altaFeet: 9000}, onlyMolas})
	if code != 1 || strings.Contains(out, "molas-pass-co") ||
		!strings.Contains(out, "alta-ut: the file says 8530 ft, the elevation lookup (usgs) says 9000 ft\n") ||
		!strings.Contains(out, `alta-ut: no feature called ["Alta" "Alta Ski Area"] is within 1 mile of the point; the map calls the point "US 550"`) ||
		!strings.Contains(out, "Checked 2 places against the live lookups: 1 failed.") {
		t.Errorf("code %d, stdout %q", code, out)
	}
}

func TestCheck_GivenALookupFails_ThenTheEntryAndTheReasonAndExit1(t *testing.T) {
	code, out, _, _ := runCheck(t, twoPlaces, lookups{fakeLocations{err: errors.New("status 503")}, bothFound})
	if code != 1 || !strings.Contains(out, "alta-ut: the location and elevation lookup failed: status 503") {
		t.Errorf("code %d, stdout %q", code, out)
	}
}

func TestCheck_GivenIDs_ThenOnlyThoseAreLookedUp(t *testing.T) {
	code, out, _, _ := runCheck(t, twoPlaces, lookups{fakeLocations{altaFeet: 100}, bothFound}, "molas-pass-co")
	if code != 0 || !strings.Contains(out, "Checked 1 places") {
		t.Errorf("code %d, stdout %q", code, out)
	}
	code, _, errOut, _ := runCheck(t, twoPlaces, nil, "molas-pass-ut")
	if code != 2 || !strings.Contains(errOut, `no official place has the id "molas-pass-ut"`) {
		t.Errorf("unknown id: code %d, stderr %q", code, errOut)
	}
}

func TestRun_GivenNoOrAnUnknownCommand_ThenTheUsageAndExit2(t *testing.T) {
	for _, args := range [][]string{nil, {"chek"}, {"check", "-online"}} {
		var out, errOut strings.Builder
		if code := run(args, &out, &errOut, deps{}); code != 2 || errOut.Len() == 0 {
			t.Errorf("%v: code %d, stderr %q", args, code, errOut.String())
		}
	}
}

func TestCheck_GivenTheLookupsCanNotBeSetUp_ThenExit1(t *testing.T) {
	var out, errOut strings.Builder
	code := run([]string{"check"}, &out, &errOut, deps{
		load: officialplaces.Load,
		open: func() (officialplaces.Lookups, error) { return nil, errors.New("MEDI_APP_USERAGENT is required") },
	})
	if code != 1 || !strings.Contains(errOut.String(), "MEDI_APP_USERAGENT is required") {
		t.Errorf("code %d, stderr %q", code, errOut.String())
	}
}
