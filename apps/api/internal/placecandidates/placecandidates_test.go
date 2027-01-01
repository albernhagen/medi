package placecandidates

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
)

// at is an area a mile is about 0.0145 degrees of latitude from another.
func at(user, name string, latitude float64) Area {
	return Area{UserID: user, Name: name, Latitude: latitude, Longitude: -107.71234, ElevationFeet: 11240, ElevationKnown: true}
}

func TestFind_GivenTwoUsersWithinAMile_ThenOneRowWithARoundedPointAndElevation(t *testing.T) {
	a, b := at("u1", "Secret Bowl", 37.90123), at("u2", "Secret Bowl", 37.91223)
	b.ElevationFeet = 11480
	got := Find([]Area{b, a})
	want := Candidate{Name: "Secret Bowl", Latitude: 37.91, Longitude: -107.71, ElevationFeet: 11400, ElevationKnown: true, Users: 2}
	if len(got) != 1 || got[0] != want {
		t.Errorf("rows = %+v, want %+v", got, want)
	}
}

func TestFind_GivenNoTwoUsersWithinAMile_ThenNoRows(t *testing.T) {
	for name, list := range map[string][]Area{
		"nothing saved":             nil,
		"one user's two areas":      {at("u1", "A", 37.9), at("u1", "B", 37.901)},
		"two users over a mile off": {at("u1", "A", 37.9), at("u2", "A", 37.915)},
		"the same latitude, 5 miles east": {at("u1", "A", 37.9),
			{UserID: "u2", Name: "A", Latitude: 37.9, Longitude: -107.62}},
	} {
		if got := Find(list); got == nil || len(got) != 0 {
			t.Errorf("%s: rows = %#v, want an empty list", name, got)
		}
	}
}

func TestFind_GivenAChainOfAreas_ThenTheMiddleOneGathersThemAndEachIsInOneRow(t *testing.T) {
	got := Find([]Area{at("u1", "West", 37.900), at("u2", "Middle", 37.913), at("u3", "East", 37.926)})
	if len(got) != 1 || got[0].Users != 3 || got[0].Latitude != 37.91 {
		t.Errorf("rows = %+v, want one of 3 users", got)
	}
}

func TestFind_GivenSeveralNames_ThenTheOneMostUsersGaveWhateverItsCase(t *testing.T) {
	for name, tc := range map[string]struct {
		list []Area
		want string
	}{
		"most users": {[]Area{at("u1", "Alpha", 37.9), at("u2", "the bowl", 37.9), at("u3", "The Bowl", 37.9)}, "The Bowl"},
		"one user's repeats count once": {[]Area{at("u1", "Zed", 37.9), at("u1", "Zed", 37.9001), at("u1", "Zed", 37.9002),
			at("u2", "Alpha", 37.9), at("u3", "alpha", 37.9)}, "Alpha"},
		"a tie":                     {[]Area{at("u1", "Beta", 37.9), at("u2", "Alpha", 37.9)}, "Alpha"},
		"marks that turn text over": {[]Area{at("u1", "Bo\u202ewl", 37.9), at("u2", "Bowl", 37.9)}, "Bowl"},
	} {
		if got := Find(tc.list); len(got) != 1 || got[0].Name != tc.want {
			t.Errorf("%s: rows = %+v, want the name %q", name, got, tc.want)
		}
	}
}

func TestFind_GivenNamesThatAreOrHoldAPoint_ThenNeverShowsOne(t *testing.T) {
	// Medi names an unnamed pin by its coordinates to 5 decimals, about a metre.
	for name, tc := range map[string]struct {
		first, second, want string
	}{
		"two unnamed pins":          {"39.11539, -107.6584", "39.11601, -107.6590", UnnamedSpot},
		"beside a real name":        {"39.11539, -107.6584", "Secret Bowl", "Secret Bowl"},
		"inside a name":             {"Camp 39.11539 -107.6584", "Secret Bowl", "Secret Bowl"},
		"3 decimals, no minus":      {"39.115 N 107.658 W", "39.115,107", UnnamedSpot},
		"degrees, minutes, seconds": {`39°06'55"N 107°39'30"W`, "39.11539", UnnamedSpot},
		"wide digits":               {"３９.１１５３９", "３９.１１５３９", UnnamedSpot},
		"only marks":                {"\u202e", "\u202e", UnnamedSpot},
		"an elevation":              {"Point 13,472", "Point 13,472", "Point 13,472"},
	} {
		got := Find([]Area{at("u1", tc.first, 37.9), at("u2", tc.second, 37.9)})
		if len(got) != 1 || got[0].Name != tc.want {
			t.Errorf("%s: rows = %+v, want the name %q", name, got, tc.want)
		}
	}
}

func TestFind_GivenNoStoredElevation_ThenTheRowSaysSo(t *testing.T) {
	a, b := at("u1", "A", 37.9), at("u2", "A", 37.9)
	a.ElevationKnown, b.ElevationKnown = false, false
	if got := Find([]Area{a, b}); len(got) != 1 || got[0].ElevationKnown || got[0].ElevationFeet != 0 {
		t.Errorf("rows = %+v", got)
	}
}

func TestFind_GivenMoreGroupsThanRowsFit_ThenTheOnesWithTheMostUsers(t *testing.T) {
	var list []Area
	for i := range MaxRows + 5 {
		latitude := 35 + float64(i)/10 // 7 miles apart
		list = append(list, at("u1", fmt.Sprint(i), latitude), at("u2", fmt.Sprint(i), latitude))
	}
	list = append(list, at("u3", "last", 35+float64(MaxRows+4)/10))
	got := Find(list)
	if len(got) != MaxRows || got[0].Users != 3 {
		t.Fatalf("%d rows, first %+v", len(got), got[0])
	}
	if !slices.IsSortedFunc(got, func(a, b Candidate) int { return b.Users - a.Users }) {
		t.Errorf("not most users first: %+v", got)
	}
}

type fakeSource struct {
	list []Area
	err  error
	max  int
}

func (f *fakeSource) CustomAreas(_ context.Context, maxAreas int) ([]Area, error) {
	f.max = maxAreas
	return f.list, f.err
}

func TestList_GivenUndecidedAreasOnAnOfficialPlace_ThenLeavesThemOut(t *testing.T) {
	listed := func(name string, _, _ float64) bool { return name == "Red Mountain Pass" }
	old := func(user, name string, latitude float64) Area {
		a := at(user, name, latitude)
		a.Undecided = true
		return a
	}
	source := &fakeSource{list: []Area{
		old("u1", "Red Mountain Pass", 37.9), old("u2", "Red Mountain Pass", 37.9),
		old("u1", "Secret Bowl", 38.5), at("u2", "Secret Bowl", 38.5),
		// A decided custom area counts under any name: the user chose it.
		at("u1", "Red Mountain Pass", 39.5), at("u2", "Red Mountain Pass", 39.5),
	}}
	got, err := NewService(source, listed).List(context.Background())
	if err != nil || len(got) != 2 || got[0].Latitude != 38.5 || got[1].Latitude != 39.5 || source.max != MaxAreas {
		t.Errorf("rows = %+v, %v, asked for at most %d", got, err, source.max)
	}
}

func TestList_GivenTheReadFails_ThenTheError(t *testing.T) {
	down := errors.New("down")
	if got, err := NewService(&fakeSource{err: down}, nil).List(context.Background()); got != nil || !errors.Is(err, down) {
		t.Errorf("rows = %v, err = %v", got, err)
	}
}
