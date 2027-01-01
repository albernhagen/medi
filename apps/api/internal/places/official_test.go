package places

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"medi/internal/officialplaces"
)

func officialList(t *testing.T) *officialplaces.List {
	t.Helper()
	list, err := officialplaces.Load()
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func names(found []Place) []string {
	var all []string
	for _, p := range found {
		all = append(all, p.Name)
	}
	return all
}

// molasPass is the official place as Search answers it.
var molasPass = Place{Name: "Molas Pass", Kind: KindPass, Region: "San Juans, Colorado, United States",
	Latitude: 37.7383, Longitude: -107.698, Official: true, PlaceID: "molas-pass-co"}

func TestSearch_GivenAnOfficialPlacesNameOrOtherName_ThenItIsBeforeTheMapsResultsWithItsID(t *testing.T) {
	now := fixedNow
	p := &fakeProvider{candidates: []Candidate{peak("Molas Lake Peak", "US")}}
	svc := NewService(p, nil, officialList(t), clockAt(&now))
	for _, q := range []string{"Molas Pass", "molas divide", "MOLAS-pass", "mola"} {
		got, err := svc.Search(q, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || got[0] != molasPass || got[1].Name != "Molas Lake Peak" || got[1].Official || got[1].PlaceID != "" {
			t.Errorf("%q: %+v, want Molas Pass and then the map's", q, got)
		}
	}
}

func TestSearch_GivenManyOfBoth_ThenAtMost5OfficialAndTheMapFillsUpTo8(t *testing.T) {
	now := fixedNow
	var many []Candidate
	for i := range 15 {
		many = append(many, peak(fmt.Sprintf("Peak %d", i), "US"))
	}
	svc := NewService(&fakeProvider{candidates: many}, nil, officialList(t), clockAt(&now))
	for _, c := range []struct{ limit, official, all int }{{0, 5, 8}, {3, 3, 3}, {6, 5, 6}} {
		got, err := svc.Search("pass", c.limit)
		if err != nil {
			t.Fatal(err)
		}
		official := 0
		for official < len(got) && got[official].Official {
			official++
		}
		if official != c.official || len(got) != c.all || slices.ContainsFunc(got[official:], func(p Place) bool { return p.Official }) {
			t.Errorf("limit %d: %d official first of %v, want %d of %d", c.limit, official, names(got), c.official, c.all)
		}
	}
}

func TestSearch_GivenTheMapHasTheOfficialPlaceToo_ThenItsDoubleIsLeftOutAndTheMapStillFillsUpTo8(t *testing.T) {
	now := fixedNow
	at := func(name string, latitude float64) Candidate {
		return Candidate{Name: name, OSMKey: "natural", OSMValue: "saddle", CountryCode: "US", Latitude: latitude, Longitude: -107.698}
	}
	found := []Candidate{
		at("Molas Pass", 37.739), at("Molas Divide", 37.74), // the same place, by either name
		at("Molas Pass", 38.5),            // 50 miles away
		at("Molas Pass Trailhead", 37.74), // close by, and somewhere else
	}
	for i := range 10 {
		found = append(found, at(fmt.Sprintf("Molas %d", i), 37.74))
	}
	got, err := NewService(&fakeProvider{candidates: found}, nil, officialList(t), clockAt(&now)).Search("molas pass", 0)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Molas Pass", "Molas Pass", "Molas Pass Trailhead", "Molas 0", "Molas 1", "Molas 2", "Molas 3", "Molas 4"}
	if !slices.Equal(names(got), want) || got[0] != molasPass || got[1].Latitude != 38.5 {
		t.Errorf("got %+v, want %v", got, want)
	}
}

func TestSearch_GivenTheMapFailsOrTheDaysCallsAreSpent_ThenTheOfficialPlacesWithErrUnavailable(t *testing.T) {
	now := fixedNow
	down := NewService(&fakeProvider{err: errors.New("dial tcp: timeout")}, nil, officialList(t), clockAt(&now))
	spent := NewService(&fakeProvider{}, nil, officialList(t), clockAt(&now))
	spent.searchCalls.limit = 0
	for name, svc := range map[string]*Service{"down": down, "spent": spent} {
		// Twice: the second answer comes from the remembered failure.
		for range 2 {
			if got, err := svc.Search("molas", 0); !errors.Is(err, ErrUnavailable) || len(got) != 1 || got[0] != molasPass {
				t.Errorf("%s: %+v, %v, want Molas Pass and ErrUnavailable", name, got, err)
			}
		}
		if got, err := svc.Search("moab", 0); !errors.Is(err, ErrUnavailable) || len(got) != 0 {
			t.Errorf("%s, no official match: %+v, %v", name, got, err)
		}
	}
}

func TestSearchMap_GivenAnOfficialPlacesName_ThenOnlyTheMapsResultsAndNoneLeftOut(t *testing.T) {
	now := fixedNow
	p := &fakeProvider{candidates: []Candidate{{Name: "Molas Pass", OSMKey: "mountain_pass", CountryCode: "US", Latitude: 37.739, Longitude: -107.698}}}
	svc := NewService(p, nil, officialList(t), clockAt(&now))
	if got, err := svc.SearchMap("Molas Pass"); err != nil || len(got) != 1 || got[0].Official || got[0].Latitude != 37.739 {
		t.Errorf("got %+v, %v, want the map's own", got, err)
	}
	if _, err := svc.Search("molas pass", 0); err != nil || p.calls != 1 {
		t.Errorf("%d outside calls, %v: both read one cached answer", p.calls, err)
	}
}
