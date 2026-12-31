package areas_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"medi/internal/alerts"
	"medi/internal/areas"
	"medi/internal/areas/areastest"
)

var testNow = time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)

// fakeLocator answers as the Locator port asks: ErrInvalidPoint out of range, ErrNotCovered east
// of -50° longitude, else "Grand Mesa". It counts calls.
type fakeLocator struct {
	calls int
	err   error
}

func (l *fakeLocator) Lookup(lat, lon float64) (areas.Lookup, error) {
	l.calls++
	switch {
	case l.err != nil:
		return areas.Lookup{}, l.err
	case lat < -90 || lat > 90 || lon < -180 || lon > 180:
		return areas.Lookup{}, areas.ErrInvalidPoint
	case lon > -50:
		return areas.Lookup{}, areas.ErrNotCovered
	}
	return areas.Lookup{PlaceName: "Grand Mesa", ElevationFeet: 10000}, nil
}

func newService() (*areas.Service, *areastest.Store, *fakeLocator) {
	svc, store, _, locator := newServiceWithPlaces()
	return svc, store, locator
}

func newServiceWithPlaces() (*areas.Service, *areastest.Store, *areastest.Places, *fakeLocator) {
	store, places, locator := areastest.NewStore(), areastest.NewPlaces(), &fakeLocator{}
	now := testNow
	return areas.NewService(store, places, locator, func() time.Time { now = now.Add(time.Second); return now }), store, places, locator
}

func TestCreate_GivenANameAndACoveredPoint_ThenItIsSavedUnderTheUserWithThePlaceName(t *testing.T) {
	svc, store, _ := newService()
	got, err := svc.Create(context.Background(), "uid-1", areas.NewArea{Name: "  Mesa Lakes  ", Latitude: 39.1, Longitude: -107.6})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID == "" || got.Name != "Mesa Lakes" || got.PlaceName != "Grand Mesa" || got.Latitude != 39.1 || got.Longitude != -107.6 {
		t.Errorf("area = %+v", got)
	}
	if !got.CreatedAt.After(testNow) || got.CreatedAt.Location() != time.UTC {
		t.Errorf("createdAt = %v", got.CreatedAt)
	}
	if _, ok := store.Users["uid-1"][got.ID]; !ok {
		t.Error("area not saved under uid-1")
	}
}

func TestCreate_GivenABadName_ThenErrInvalidNameAndNoLookup(t *testing.T) {
	for name, input := range map[string]string{
		"empty":         "",
		"spaces":        "   ",
		"61 characters": strings.Repeat("a", 61),
		"newline":       "Mesa\nLakes",
		"tab":           "Mesa\tLakes",
		"bad UTF-8":     "Mesa \xff",
	} {
		t.Run(name, func(t *testing.T) {
			svc, _, locator := newService()
			_, err := svc.Create(context.Background(), "uid-1", areas.NewArea{Name: input, Latitude: 39, Longitude: -107})
			if !errors.Is(err, areas.ErrInvalidName) {
				t.Errorf("err = %v, want ErrInvalidName", err)
			}
			if locator.calls != 0 {
				t.Errorf("lookups = %d, want 0", locator.calls)
			}
		})
	}
}

func TestNormaliseName_Given60CharactersOfAccentedLetters_ThenAccepted(t *testing.T) {
	name := strings.Repeat("é", 60)
	got, err := areas.NormaliseName(" " + name + " ")
	if err != nil || got != name {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestCreate_GivenCoordinatesOutOfRange_ThenErrInvalidPoint(t *testing.T) {
	svc, _, _ := newService()
	for _, p := range [][2]float64{{91, -107}, {-91, -107}, {39, -181}, {39, 181}} {
		if _, err := svc.Create(context.Background(), "uid-1", areas.NewArea{Name: "Somewhere", Latitude: p[0], Longitude: p[1]}); !errors.Is(err, areas.ErrInvalidPoint) {
			t.Errorf("%v: err = %v, want ErrInvalidPoint", p, err)
		}
	}
}

func TestCreate_GivenAPointOutsideTheUSAndCanada_ThenErrNotCovered(t *testing.T) {
	svc, store, _ := newService()
	if _, err := svc.Create(context.Background(), "uid-1", areas.NewArea{Name: "Chamonix", Latitude: 45.9, Longitude: 6.9}); !errors.Is(err, areas.ErrNotCovered) {
		t.Errorf("err = %v, want ErrNotCovered", err)
	}
	if len(store.Users["uid-1"]) != 0 {
		t.Error("an uncovered area was saved")
	}
}

func TestCreate_GivenTheLookupFails_ThenErrLookupFailed(t *testing.T) {
	svc, _, locator := newService()
	locator.err = errors.New("usgs down")
	if _, err := svc.Create(context.Background(), "uid-1", areas.NewArea{Name: "Mesa", Latitude: 39, Longitude: -107}); !errors.Is(err, areas.ErrLookupFailed) {
		t.Errorf("err = %v, want ErrLookupFailed", err)
	}
}

func TestCreate_GivenTheUserHas25Areas_ThenErrLimitReachedWithoutALookup(t *testing.T) {
	svc, _, locator := newService()
	for i := range areas.MaxAreas {
		if _, err := svc.Create(context.Background(), "uid-1", areas.NewArea{Name: fmt.Sprint("Area ", i), Latitude: 39, Longitude: -107}); err != nil {
			t.Fatal(err)
		}
	}
	calls := locator.calls
	if _, err := svc.Create(context.Background(), "uid-1", areas.NewArea{Name: "One more", Latitude: 39, Longitude: -107}); !errors.Is(err, areas.ErrLimitReached) {
		t.Errorf("err = %v, want ErrLimitReached", err)
	}
	if locator.calls != calls {
		t.Errorf("a full user spent %d lookups", locator.calls-calls)
	}
	if _, err := svc.Create(context.Background(), "uid-2", areas.NewArea{Name: "Another user", Latitude: 39, Longitude: -107}); err != nil {
		t.Errorf("another user's create: %v", err)
	}
}

func TestList_GivenAreasOfTwoUsers_ThenOnlyTheCallersOldestFirst(t *testing.T) {
	svc, store, _ := newService()
	ctx := context.Background()
	store.Users["uid-1"] = map[string]areas.Area{
		"b": {ID: "b", Name: "second", CreatedAt: testNow.Add(time.Hour)},
		"c": {ID: "c", Name: "first", CreatedAt: testNow},
		"a": {ID: "a", Name: "third", CreatedAt: testNow.Add(2 * time.Hour)},
	}
	store.Users["uid-2"] = map[string]areas.Area{"z": {ID: "z", Name: "theirs", CreatedAt: testNow.Add(-time.Hour)}}
	list, err := svc.List(ctx, "uid-1")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, a := range list {
		names = append(names, a.Name)
	}
	if strings.Join(names, ",") != "first,second,third" {
		t.Errorf("names = %v", names)
	}
}

func TestRenameAndDelete_GivenAnotherUsersArea_ThenErrNotFound(t *testing.T) {
	svc, _, _ := newService()
	ctx := context.Background()
	theirs, err := svc.Create(ctx, "uid-2", areas.NewArea{Name: "Theirs", Latitude: 39, Longitude: -107})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Rename(ctx, "uid-1", theirs.ID, "Mine now"); !errors.Is(err, areas.ErrNotFound) {
		t.Errorf("rename: err = %v, want ErrNotFound", err)
	}
	if err := svc.Delete(ctx, "uid-1", theirs.ID); !errors.Is(err, areas.ErrNotFound) {
		t.Errorf("delete: err = %v, want ErrNotFound", err)
	}
	list, _ := svc.List(ctx, "uid-2")
	if len(list) != 1 || list[0].Name != "Theirs" {
		t.Errorf("the owner's areas changed: %+v", list)
	}
}

func TestRename_GivenTheOwner_ThenTheNameChangesTrimmed(t *testing.T) {
	svc, _, _ := newService()
	ctx := context.Background()
	a, _ := svc.Create(ctx, "uid-1", areas.NewArea{Name: "Old", Latitude: 39, Longitude: -107})
	got, err := svc.Rename(ctx, "uid-1", a.ID, " New ")
	if err != nil || got.Name != "New" {
		t.Errorf("got %+v, %v", got, err)
	}
	if _, err := svc.Rename(ctx, "uid-1", a.ID, ""); !errors.Is(err, areas.ErrInvalidName) {
		t.Errorf("empty name: err = %v", err)
	}
	if err := svc.Delete(ctx, "uid-1", a.ID); err != nil {
		t.Errorf("delete: %v", err)
	}
}

func TestRenameAndDelete_GivenAnIDThatCantBeAnArea_ThenErrNotFoundWithoutTheStore(t *testing.T) {
	svc, store, _ := newService()
	store.Err = errors.New("store must not be called")
	for _, id := range []string{"", "../other-user", "abc", strings.Repeat("a", 21), "aaaaaaaaaaaaaaaaaaa/"} {
		if _, err := svc.Rename(context.Background(), "uid-1", id, "x"); !errors.Is(err, areas.ErrNotFound) {
			t.Errorf("rename %q: err = %v", id, err)
		}
		if err := svc.Delete(context.Background(), "uid-1", id); !errors.Is(err, areas.ErrNotFound) {
			t.Errorf("delete %q: err = %v", id, err)
		}
	}
}

func TestEveryMethod_GivenAUserIDThatCantBeADocumentID_ThenErrInvalidUser(t *testing.T) {
	svc, store, _ := newService()
	store.Err = errors.New("store must not be called")
	ctx := context.Background()
	for _, uid := range []string{"", "a/b", ".", "..", "__x__", "a\x00b", strings.Repeat("a", 129), "\xff"} {
		if _, err := svc.List(ctx, uid); !errors.Is(err, areas.ErrInvalidUser) {
			t.Errorf("list %q: err = %v", uid, err)
		}
		if _, err := svc.Create(ctx, uid, areas.NewArea{Name: "x", Latitude: 39, Longitude: -107}); !errors.Is(err, areas.ErrInvalidUser) {
			t.Errorf("create %q: err = %v", uid, err)
		}
		if _, err := svc.Rename(ctx, uid, strings.Repeat("a", 20), "x"); !errors.Is(err, areas.ErrInvalidUser) {
			t.Errorf("rename %q: err = %v", uid, err)
		}
		if _, err := svc.SetAlerts(ctx, uid, strings.Repeat("a", 20), nil); !errors.Is(err, areas.ErrInvalidUser) {
			t.Errorf("set alerts %q: err = %v", uid, err)
		}
		if _, err := svc.SetAllAlerts(ctx, uid, nil); !errors.Is(err, areas.ErrInvalidUser) {
			t.Errorf("set all alerts %q: err = %v", uid, err)
		}
		if err := svc.Delete(ctx, uid, strings.Repeat("a", 20)); !errors.Is(err, areas.ErrInvalidUser) {
			t.Errorf("delete %q: err = %v", uid, err)
		}
	}
}

func TestValidUserID_GivenAFirebaseUID_ThenValid(t *testing.T) {
	if !areas.ValidUserID("Hk3x9AbCdEfGhIjKlMnOpQrStUv2") || !areas.ValidUserID("_x_") {
		t.Error("a normal UID was refused")
	}
}

// Firestore keeps microseconds, so a create must not answer with more than a later list will.
func TestCreate_GivenAClockWithNanoseconds_ThenCreatedAtHasMicroseconds(t *testing.T) {
	_, store, locator := newService()
	svc := areas.NewService(store, areastest.NewPlaces(), locator, func() time.Time { return testNow.Add(123456789 * time.Nanosecond) })
	got, err := svc.Create(context.Background(), "uid-1", areas.NewArea{Name: "Mesa", Latitude: 39, Longitude: -107})
	if err != nil {
		t.Fatal(err)
	}
	if want := testNow.Add(123456 * time.Microsecond); !got.CreatedAt.Equal(want) {
		t.Errorf("createdAt = %v, want %v", got.CreatedAt, want)
	}
}

func TestGet_GivenTheOwnerAndAnotherUser_ThenTheAreaOrErrNotFound(t *testing.T) {
	svc, _, _ := newService()
	ctx := context.Background()
	mine, err := svc.Create(ctx, "uid-1", areas.NewArea{Name: "Mine", Latitude: 39, Longitude: -107})
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.Get(ctx, "uid-1", mine.ID)
	if err != nil || !reflect.DeepEqual(got, mine) {
		t.Errorf("owner: got %+v, %v; want %+v", got, err, mine)
	}
	if _, err := svc.Get(ctx, "uid-2", mine.ID); !errors.Is(err, areas.ErrNotFound) {
		t.Errorf("other user: err = %v, want ErrNotFound", err)
	}
	if _, err := svc.Get(ctx, "uid-1", "not-an-id"); !errors.Is(err, areas.ErrNotFound) {
		t.Errorf("bad id: err = %v, want ErrNotFound", err)
	}
	if _, err := svc.Get(ctx, "a/b", mine.ID); !errors.Is(err, areas.ErrInvalidUser) {
		t.Errorf("bad user: err = %v, want ErrInvalidUser", err)
	}
}

func TestCreate_GivenAnExistingPlaceID_ThenTheAreaTakesThePlacesNamePointAndElevation(t *testing.T) {
	svc, store, places, _ := newServiceWithPlaces()
	pass := places.Add(areas.Place{Name: "Red Mountain Pass", Latitude: 37.8986, Longitude: -107.7123, ElevationFeet: 11018})
	got, err := svc.Create(context.Background(), "uid-1", areas.NewArea{Name: "ignored", Latitude: 1, Longitude: 1, PlaceID: pass.ID})
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Red Mountain Pass" || got.Latitude != 37.8986 || got.Longitude != -107.7123 || got.ElevationFeet != 11018 || got.PlaceID != pass.ID {
		t.Errorf("area = %+v", got)
	}
	if len(places.Places) != 1 {
		t.Errorf("places = %d, want the one shared place only", len(places.Places))
	}
	if _, ok := store.Users["uid-1"][got.ID]; !ok {
		t.Error("area not saved")
	}
}

func TestCreate_GivenNoPlaceID_ThenTheAreaKeepsItsNameAndTheSharedPlaceTakesTheLookups(t *testing.T) {
	svc, _, places, _ := newServiceWithPlaces()
	got, err := svc.Create(context.Background(), "uid-1", areas.NewArea{Name: " Mesa Lakes ", Kind: "lake", Latitude: 39.1, Longitude: -107.6})
	if err != nil {
		t.Fatal(err)
	}
	place, ok := places.Places[got.PlaceID]
	if !ok {
		t.Fatalf("area %+v points at no place: %+v", got, places.Places)
	}
	want := areas.Place{ID: got.PlaceID, Name: "Grand Mesa", Latitude: 39.1, Longitude: -107.6, ElevationFeet: 10000}
	if got.Name != "Mesa Lakes" || place != want || places.Kinds[place.ID] != "lake" || got.ElevationFeet != 10000 {
		t.Errorf("area = %+v, place = %+v kind %q, want %+v", got, place, places.Kinds[place.ID], want)
	}
}

func TestCreate_GivenAPlaceIDThatDoesNotExist_ThenErrPlaceNotFoundAndNothingSaved(t *testing.T) {
	svc, store, places, locator := newServiceWithPlaces()
	_, err := svc.Create(context.Background(), "uid-1", areas.NewArea{Name: "Mesa", Latitude: 39, Longitude: -107, PlaceID: "P0000000000000000099"})
	if !errors.Is(err, areas.ErrPlaceNotFound) {
		t.Errorf("err = %v, want ErrPlaceNotFound", err)
	}
	if len(store.Users["uid-1"]) != 0 || len(places.Places) != 0 || locator.calls != 0 {
		t.Errorf("saved %v, places %v, lookups %d", store.Users, places.Places, locator.calls)
	}
}

func TestRenameAndDelete_GivenAnAreaOnASharedPlace_ThenThePlaceIsUnchanged(t *testing.T) {
	svc, _, places, _ := newServiceWithPlaces()
	ctx := context.Background()
	pass := places.Add(areas.Place{Name: "Red Mountain Pass", Latitude: 37.9, Longitude: -107.7, ElevationFeet: 11018})
	a, err := svc.Create(ctx, "uid-1", areas.NewArea{PlaceID: pass.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Rename(ctx, "uid-1", a.ID, "My pass"); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, "uid-1", a.ID); err != nil {
		t.Fatal(err)
	}
	if got := places.Places[pass.ID]; got != pass || len(places.Places) != 1 {
		t.Errorf("places = %+v, want only %+v", places.Places, pass)
	}
}

func TestListAndGet_GivenAnAreaSavedBeforePlaces_ThenItIsLinkedToAPlaceNamedByTheLookup(t *testing.T) {
	svc, store, places, _ := newServiceWithPlaces()
	ctx := context.Background()
	existing := places.Add(areas.Place{Name: "Grand Mesa top", Latitude: 39.05, Longitude: -108.0, ElevationFeet: 10800})
	store.Users["uid-1"] = map[string]areas.Area{
		"A0000000000000000001": {ID: "A0000000000000000001", Name: "Old one", Latitude: 39.05, Longitude: -108.0, CreatedAt: testNow},
		"A0000000000000000002": {ID: "A0000000000000000002", Name: "Old two", Latitude: 39.2, Longitude: -107.9, CreatedAt: testNow.Add(time.Second)},
	}
	list, err := svc.List(ctx, "uid-1")
	if err != nil {
		t.Fatal(err)
	}
	if list[0].PlaceID != existing.ID || list[0].ElevationFeet != 10800 {
		t.Errorf("first area = %+v, want linked to %s", list[0], existing.ID)
	}
	made, ok := places.Places[list[1].PlaceID]
	// The user's own name for an old area is never shared: the place takes the lookup's name.
	if !ok || made.Name != "Grand Mesa" || made.Latitude != 39.2 || made.Longitude != -107.9 {
		t.Errorf("second area = %+v, place %+v", list[1], made)
	}
	if list[1].Name != "Old two" {
		t.Errorf("the area's own name changed: %+v", list[1])
	}
	if store.Users["uid-1"]["A0000000000000000002"].PlaceID != made.ID {
		t.Error("the link was not saved")
	}
	// A second read makes no new place.
	if _, err := svc.Get(ctx, "uid-1", "A0000000000000000002"); err != nil || len(places.Places) != 2 {
		t.Errorf("get: %v, places = %d", err, len(places.Places))
	}
}

func TestList_GivenThePlacesFailForAnOldArea_ThenTheAreaIsAnsweredUnlinked(t *testing.T) {
	svc, store, places, _ := newServiceWithPlaces()
	places.Err = errors.New("firestore down")
	store.Users["uid-1"] = map[string]areas.Area{
		"A0000000000000000001": {ID: "A0000000000000000001", Name: "Old", Latitude: 39, Longitude: -107, CreatedAt: testNow},
	}
	list, err := svc.List(context.Background(), "uid-1")
	if err != nil || len(list) != 1 || list[0].PlaceID != "" {
		t.Errorf("list = %+v, %v", list, err)
	}
}

// limitRaceStore is a store whose Create loses the race for the last free slot.
type limitRaceStore struct{ areas.Store }

func (limitRaceStore) Create(context.Context, string, areas.Area, int) (areas.Area, error) {
	return areas.Area{}, areas.ErrLimitReached
}

func TestCreate_GivenTheStoreRefusesTheSave_ThenNoSharedPlaceIsMade(t *testing.T) {
	_, store, places, locator := newServiceWithPlaces()
	svc := areas.NewService(limitRaceStore{store}, places, locator, func() time.Time { return testNow })
	_, err := svc.Create(context.Background(), "uid-1", areas.NewArea{Name: "Mesa Lakes", Kind: "lake", Latitude: 39.1, Longitude: -107.6})
	if !errors.Is(err, areas.ErrLimitReached) || len(places.Places) != 0 {
		t.Errorf("err = %v, places = %+v", err, places.Places)
	}
}

func TestCreate_GivenTheSamePointSavedAgain_ThenNoSecondPlaceIsMade(t *testing.T) {
	svc, _, places, _ := newServiceWithPlaces()
	ctx := context.Background()
	first, err := svc.Create(ctx, "uid-1", areas.NewArea{Name: "Mesa Lakes", Kind: "lake", Latitude: 39.1, Longitude: -107.6})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, "uid-1", first.ID); err != nil {
		t.Fatal(err)
	}
	second, err := svc.Create(ctx, "uid-1", areas.NewArea{Name: "My lake", Latitude: 39.1, Longitude: -107.6})
	if err != nil || second.PlaceID != first.PlaceID || len(places.Places) != 1 || second.Name != "My lake" {
		t.Errorf("second = %+v, %v, places = %+v", second, err, places.Places)
	}
}

func TestCreate_GivenThePlacesFail_ThenTheAreaIsSavedUnlinked(t *testing.T) {
	svc, store, places, _ := newServiceWithPlaces()
	places.Err = errors.New("firestore down")
	a, err := svc.Create(context.Background(), "uid-1", areas.NewArea{Name: "Mesa Lakes", Latitude: 39.1, Longitude: -107.6})
	if err != nil || a.PlaceID != "" || len(store.Users["uid-1"]) != 1 {
		t.Errorf("area = %+v, %v, saved = %+v", a, err, store.Users["uid-1"])
	}
}

func TestPublicName_GivenALookupName_ThenItIsCutAtACommaToFit(t *testing.T) {
	long := "Million Dollar Highway, Ouray County, Colorado, United States"
	for _, c := range []struct{ in, want string }{
		{"Grand Mesa", "Grand Mesa"},
		{long, "Million Dollar Highway, Ouray County, Colorado"},
		{"", "39.1000, -107.6000"},
		{strings.Repeat("x", areas.MaxNameRunes+1) + ", Colorado", "39.1000, -107.6000"},
	} {
		if got := areas.PublicName(c.in, 39.1, -107.6); got != c.want {
			t.Errorf("PublicName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestList_GivenMoreOldAreasThanTheCap_ThenEachReadLinksAtMostTheCap(t *testing.T) {
	svc, store, _, _ := newServiceWithPlaces()
	store.Users["uid-1"] = map[string]areas.Area{}
	for i := range areas.MaxLinksPerRead + 2 {
		id := fmt.Sprintf("A%019d", i)
		store.Users["uid-1"][id] = areas.Area{ID: id, Name: fmt.Sprint("Old ", i), Latitude: 39 + float64(i)/10, Longitude: -107, CreatedAt: testNow}
	}
	count := func(list []areas.Area) (n int) {
		for _, a := range list {
			if a.PlaceID != "" {
				n++
			}
		}
		return n
	}
	first, _ := svc.List(context.Background(), "uid-1")
	second, _ := svc.List(context.Background(), "uid-1")
	if count(first) != areas.MaxLinksPerRead || count(second) != areas.MaxLinksPerRead+2 {
		t.Errorf("linked after one read = %d, after two = %d", count(first), count(second))
	}
}

func TestCreate_GivenNoElevations_ThenTheAreaHoldsOnlyThePlacesOwn(t *testing.T) {
	svc, _, _ := newService()
	got, err := svc.Create(context.Background(), "uid-1", areas.NewArea{Name: "Mesa", Latitude: 39.1, Longitude: -107.6})
	if err != nil {
		t.Fatal(err)
	}
	want := []areas.Elevation{{Label: areas.OwnElevationLabel, Feet: 10000}}
	if !reflect.DeepEqual(got.Elevations, want) {
		t.Errorf("elevations = %+v, want %+v", got.Elevations, want)
	}
}

func TestCreate_GivenThreeElevations_ThenTheFirstIsThePlacesOwnAndAllAreStored(t *testing.T) {
	svc, store, _ := newService()
	got, err := svc.Create(context.Background(), "uid-1", areas.NewArea{
		Name: "Red Mountain Pass", Latitude: 37.9, Longitude: -107.7,
		Elevations: []areas.Elevation{{Label: " Pass ", Feet: 1}, {Label: "Skin top", Feet: 11500}, {Feet: 8000}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []areas.Elevation{{Label: "Pass", Feet: 10000}, {Label: "Skin top", Feet: 11500}, {Label: "8,000 ft", Feet: 8000}}
	if !reflect.DeepEqual(got.Elevations, want) {
		t.Errorf("elevations = %+v, want %+v", got.Elevations, want)
	}
	if stored := store.Users["uid-1"][got.ID].Elevations; !reflect.DeepEqual(stored, want) {
		t.Errorf("stored = %+v, want %+v", stored, want)
	}
}

func TestCreate_GivenAFourthOrAnOutOfRangeElevation_ThenRefusedAndNothingSaved(t *testing.T) {
	cases := []struct {
		name string
		in   []areas.Elevation
		want error
	}{
		{"four", []areas.Elevation{{}, {Feet: 11000}, {Feet: 12000}, {Feet: 13000}}, areas.ErrTooManyElevations},
		{"over 6,000 ft above", []areas.Elevation{{}, {Feet: 16001}}, areas.ErrInvalidElevation},
		{"over 6,000 ft below", []areas.Elevation{{}, {Feet: 3999}}, areas.ErrInvalidElevation},
		{"over 20,500 ft", []areas.Elevation{{}, {Feet: 20501}}, areas.ErrInvalidElevation},
		{"a label too long", []areas.Elevation{{}, {Label: strings.Repeat("x", 61), Feet: 11000}}, areas.ErrInvalidElevationLabel},
	}
	for _, c := range cases {
		svc, store, _ := newService()
		_, err := svc.Create(context.Background(), "uid-1", areas.NewArea{Name: "Mesa", Latitude: 39.1, Longitude: -107.6, Elevations: c.in})
		if !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
		if len(store.Users["uid-1"]) != 0 {
			t.Errorf("%s: an area was saved", c.name)
		}
	}
}

func TestSetElevations_GivenTwoMore_ThenReplacedWithThePlacesOwnFirst(t *testing.T) {
	svc, _, _ := newService()
	ctx := context.Background()
	a, err := svc.Create(ctx, "uid-1", areas.NewArea{Name: "Mesa", Latitude: 39.1, Longitude: -107.6})
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.SetElevations(ctx, "uid-1", a.ID, []areas.Elevation{{Label: "Lake"}, {Label: "Ridge", Feet: 11500}})
	if err != nil {
		t.Fatal(err)
	}
	want := []areas.Elevation{{Label: "Lake", Feet: 10000}, {Label: "Ridge", Feet: 11500}}
	if !reflect.DeepEqual(got.Elevations, want) {
		t.Errorf("elevations = %+v, want %+v", got.Elevations, want)
	}
	read, _ := svc.Get(ctx, "uid-1", a.ID)
	if !reflect.DeepEqual(read.Elevations, want) {
		t.Errorf("read back = %+v, want %+v", read.Elevations, want)
	}
}

func TestSetElevations_GivenAFourthOrOutOfRange_ThenRefusedAndNothingChanges(t *testing.T) {
	svc, store, _ := newService()
	ctx := context.Background()
	a, err := svc.Create(ctx, "uid-1", areas.NewArea{Name: "Mesa", Latitude: 39.1, Longitude: -107.6,
		Elevations: []areas.Elevation{{}, {Label: "Ridge", Feet: 11500}}})
	if err != nil {
		t.Fatal(err)
	}
	before := store.Users["uid-1"][a.ID].Elevations
	for _, in := range [][]areas.Elevation{
		{{}, {Feet: 11000}, {Feet: 12000}, {Feet: 13000}},
		{{}, {Feet: 17000}},
		{{}, {Feet: -1}},
	} {
		if _, err := svc.SetElevations(ctx, "uid-1", a.ID, in); err == nil {
			t.Errorf("%+v: err = nil, want a refusal", in)
		}
	}
	if after := store.Users["uid-1"][a.ID].Elevations; !reflect.DeepEqual(after, before) {
		t.Errorf("elevations changed: %+v, was %+v", after, before)
	}
}

func TestSetElevations_GivenAnotherUsersArea_ThenErrNotFound(t *testing.T) {
	svc, _, _ := newService()
	ctx := context.Background()
	a, err := svc.Create(ctx, "uid-1", areas.NewArea{Name: "Mesa", Latitude: 39.1, Longitude: -107.6})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetElevations(ctx, "uid-2", a.ID, nil); !errors.Is(err, areas.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestGet_GivenAnAreaSavedBeforeElevations_ThenItHoldsThePlacesOwn(t *testing.T) {
	svc, store, _ := newService()
	ctx := context.Background()
	a, err := svc.Create(ctx, "uid-1", areas.NewArea{Name: "Mesa", Latitude: 39.1, Longitude: -107.6})
	if err != nil {
		t.Fatal(err)
	}
	old := store.Users["uid-1"][a.ID]
	old.Elevations = nil
	store.Users["uid-1"][a.ID] = old
	got, err := svc.Get(ctx, "uid-1", a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := []areas.Elevation{{Label: areas.OwnElevationLabel, Feet: 10000}}; !reflect.DeepEqual(got.Elevations, want) {
		t.Errorf("elevations = %+v, want %+v", got.Elevations, want)
	}
}

func TestSuggestedElevations_GivenAnArea_ThenItsOwnAnd1500FeetUp(t *testing.T) {
	svc, _, locator := newService()
	ctx := context.Background()
	a, err := svc.Create(ctx, "uid-1", areas.NewArea{Name: "Mesa", Latitude: 39.1, Longitude: -107.6})
	if err != nil {
		t.Fatal(err)
	}
	calls := locator.calls
	got, err := svc.SuggestedElevations(ctx, "uid-1", a.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []areas.Elevation{{Label: areas.OwnElevationLabel, Feet: 10000}, {Label: "1,500 ft up", Feet: 11500}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("suggested = %+v, want %+v", got, want)
	}
	if locator.calls != calls {
		t.Errorf("%d lookups, want none", locator.calls-calls)
	}
}

func TestSuggestedElevations_GivenAPlaceNearTheTop_ThenOnlyItsOwn(t *testing.T) {
	svc, _, places, _ := newServiceWithPlaces()
	ctx := context.Background()
	high := places.Add(areas.Place{Name: "Denali", Latitude: 63.07, Longitude: -151.0, ElevationFeet: 20310})
	a, err := svc.Create(ctx, "uid-1", areas.NewArea{PlaceID: high.ID})
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.SuggestedElevations(ctx, "uid-1", a.ID)
	if err != nil || len(got) != 1 || got[0].Feet != 20310 {
		t.Errorf("suggested = %+v, %v; want only the place's own 20310", got, err)
	}
}

func TestCreate_GivenAPlaceAlreadyThereAtAnotherElevation_ThenExtrasThatNoLongerFitAreLeftOut(t *testing.T) {
	// The lookup says 10,000 ft, so 15,000 ft passes the 6,000 ft limit. The shared place already at
	// the point is at 9,500 ft, and 15,000 ft is 5,500 ft above it: kept. A place at 3,500 ft puts
	// 15,000 ft outside the limit, where the forecast route would refuse it: left out.
	for _, c := range []struct {
		placeFeet float64
		want      []areas.Elevation
	}{
		{9500, []areas.Elevation{{Label: "Pass", Feet: 9500}, {Label: "Summit", Feet: 15000}}},
		{3500, []areas.Elevation{{Label: "Pass", Feet: 3500}}},
	} {
		svc, _, places, _ := newServiceWithPlaces()
		places.Add(areas.Place{Name: "Old place", Latitude: 37.9, Longitude: -107.7, ElevationFeet: c.placeFeet})
		got, err := svc.Create(context.Background(), "uid-1", areas.NewArea{
			Name: "Red Mountain Pass", Latitude: 37.9, Longitude: -107.7,
			Elevations: []areas.Elevation{{Label: "Pass"}, {Label: "Summit", Feet: 15000}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if got.PlaceID == "" || got.ElevationFeet != c.placeFeet {
			t.Fatalf("place %v ft: linked to %q at %v ft", c.placeFeet, got.PlaceID, got.ElevationFeet)
		}
		if !reflect.DeepEqual(got.Elevations, c.want) {
			t.Errorf("place %v ft: elevations = %+v, want %+v", c.placeFeet, got.Elevations, c.want)
		}
		read, err := svc.Get(context.Background(), "uid-1", got.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(read.Elevations, c.want) {
			t.Errorf("place %v ft: read back = %+v, want %+v", c.placeFeet, read.Elevations, c.want)
		}
		for _, e := range read.Elevations {
			if e != read.Elevations[0] && !areas.ValidElevation(read.ElevationFeet, e.Feet) {
				t.Errorf("place %v ft: %v ft is offered but is outside the limits", c.placeFeet, e.Feet)
			}
		}
	}
}

func TestCreate_GivenThePlaceCantBeMade_ThenTheAnswerUsesTheLookupsElevationAndLaterReadsHaveNone(t *testing.T) {
	svc, _, places, _ := newServiceWithPlaces()
	places.Err = errors.New("places are down")
	ctx := context.Background()
	got, err := svc.Create(ctx, "uid-1", areas.NewArea{
		Name: "Red Mountain Pass", Latitude: 37.9, Longitude: -107.7,
		Elevations: []areas.Elevation{{}, {Label: "Skin top", Feet: 11500}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.PlaceID != "" {
		t.Fatalf("linked to %q with the places port failing", got.PlaceID)
	}
	// Never a first entry at 0 ft: the forecast route would refuse 0 ft at a 10,000 ft point.
	want := []areas.Elevation{{Label: areas.OwnElevationLabel, Feet: 10000}, {Label: "Skin top", Feet: 11500}}
	if !reflect.DeepEqual(got.Elevations, want) {
		t.Errorf("elevations = %+v, want %+v", got.Elevations, want)
	}
	read, err := svc.Get(ctx, "uid-1", got.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(read.Elevations) != 0 {
		t.Errorf("an unlinked area read back with elevations %+v, want none", read.Elevations)
	}
	list, err := svc.List(ctx, "uid-1")
	if err != nil || len(list) != 1 || len(list[0].Elevations) != 0 {
		t.Errorf("list = %+v, %v; want one area with no elevations", list, err)
	}
	// Once the places port works, the next read links the area and its elevations are back.
	places.Err = nil
	read, err = svc.Get(ctx, "uid-1", got.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(read.Elevations, want) {
		t.Errorf("after linking = %+v, want %+v", read.Elevations, want)
	}
}

func TestSetAlerts_GivenOneArea_ThenOnlyItsChangesAreStored(t *testing.T) {
	svc, store, _ := newService()
	ctx := context.Background()
	mine, _ := svc.Create(ctx, "uid-1", areas.NewArea{Name: "Mesa", Latitude: 39.1, Longitude: -107.6})
	other, _ := svc.Create(ctx, "uid-1", areas.NewArea{Name: "Pass", Latitude: 37.9, Longitude: -107.7})
	on, level := true, 4
	got, err := svc.SetAlerts(ctx, "uid-1", mine.ID, alerts.Changes{alerts.Danger: {Email: &on, Phone: &on, Level: &level}})
	if err != nil {
		t.Fatal(err)
	}
	want := alerts.Changes{alerts.Danger: {Email: &on}}
	if !reflect.DeepEqual(got.Alerts, want) || !reflect.DeepEqual(store.Users["uid-1"][mine.ID].Alerts, want) {
		t.Errorf("alerts = %+v, want only the change %+v", got.Alerts, want)
	}
	if len(got.Elevations) != 1 {
		t.Errorf("elevations = %+v, want the place's own", got.Elevations)
	}
	if a := store.Users["uid-1"][other.ID]; len(a.Alerts) != 0 {
		t.Errorf("the other area changed: %+v", a.Alerts)
	}
	for uid, id := range map[string]string{"uid-2": mine.ID, "uid-1": "not-an-area-id"} {
		if _, err := svc.SetAlerts(ctx, uid, id, nil); !errors.Is(err, areas.ErrNotFound) {
			t.Errorf("%s as %s: err = %v, want ErrNotFound", id, uid, err)
		}
	}
}

func TestSetAllAlerts_GivenSeveralAreas_ThenAllChangeAndComeOldestFirst(t *testing.T) {
	svc, store, _ := newService()
	ctx := context.Background()
	for _, name := range []string{"first", "second", "third"} {
		if _, err := svc.Create(ctx, "uid-1", areas.NewArea{Name: name, Latitude: 39.1, Longitude: -107.6}); err != nil {
			t.Fatal(err)
		}
	}
	off, level := false, 9
	list, err := svc.SetAllAlerts(ctx, "uid-1", alerts.Changes{alerts.Daily: {Email: &off}})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, a := range list {
		names = append(names, a.Name)
		if a.Alerts.Choices()[alerts.Daily].Email || len(a.Elevations) != 1 {
			t.Errorf("area = %+v", a)
		}
	}
	if strings.Join(names, ",") != "first,second,third" {
		t.Errorf("names = %v", names)
	}

	if _, err := svc.SetAllAlerts(ctx, "uid-1", alerts.Changes{alerts.Danger: {Level: &level}}); !errors.Is(err, alerts.ErrInvalidLevel) {
		t.Errorf("err = %v, want ErrInvalidLevel", err)
	}
	for id, a := range store.Users["uid-1"] {
		if a.Alerts.Choices()[alerts.Daily].Email {
			t.Errorf("%s changed by a refused request: %+v", id, a.Alerts)
		}
	}
}

// areaWithThreeElevations is uid-1's area at 10,000 ft that also follows 11,500.4 and 9,000 ft.
func areaWithThreeElevations(t *testing.T, svc *areas.Service) areas.Area {
	t.Helper()
	a, err := svc.Create(context.Background(), "uid-1", areas.NewArea{Name: "Mesa", Latitude: 39.1, Longitude: -107.6,
		Elevations: []areas.Elevation{{Label: "Lake"}, {Label: "Ridge", Feet: 11500.4}, {Label: "Trailhead", Feet: 9000}}})
	if err != nil {
		t.Fatal(err)
	}
	if a.DefaultElevation() != 0 || a.DefaultElevationFeet != nil {
		t.Fatalf("a new area's default is %d (%v), want its own elevation", a.DefaultElevation(), a.DefaultElevationFeet)
	}
	return a
}

func TestSetDefaultElevation_GivenEachOfTheAreasElevations_ThenStoredAndTheOwnOneAsNoDefault(t *testing.T) {
	svc, store, _ := newService()
	ctx := context.Background()
	a := areaWithThreeElevations(t, svc)
	// Whole feet match an elevation with decimals.
	for _, c := range []struct {
		feet   float64
		index  int
		stored any
	}{{11500, 1, 11500.4}, {9000, 2, 9000.0}, {10000, 0, nil}} {
		got, err := svc.SetDefaultElevation(ctx, "uid-1", a.ID, c.feet)
		if err != nil || got.DefaultElevation() != c.index {
			t.Fatalf("%v ft: default %d, %v; want %d", c.feet, got.DefaultElevation(), err, c.index)
		}
		if read, err := svc.Get(ctx, "uid-1", a.ID); err != nil || read.DefaultElevation() != c.index {
			t.Errorf("%v ft: read back %d, %v; want %d", c.feet, read.DefaultElevation(), err, c.index)
		}
		var stored any
		if d := store.Users["uid-1"][a.ID].DefaultElevationFeet; d != nil {
			stored = *d
		}
		if stored != c.stored {
			t.Errorf("%v ft: stored %v, want %v", c.feet, stored, c.stored)
		}
	}
}

func TestSetDefaultElevation_GivenARefusal_ThenNothingChanges(t *testing.T) {
	svc, store, _ := newService()
	ctx := context.Background()
	a := areaWithThreeElevations(t, svc)
	if _, err := svc.SetDefaultElevation(ctx, "uid-1", a.ID, 9000); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		user, id string
		feet     float64
		want     error
	}{
		{"uid-1", a.ID, 12000, areas.ErrNotAreaElevation},
		{"uid-1", a.ID, math.NaN(), areas.ErrNotAreaElevation},
		{"uid-2", a.ID, 11500, areas.ErrNotFound},
		{"uid-1", "bad", 11500, areas.ErrNotFound},
		{"a/b", a.ID, 11500, areas.ErrInvalidUser},
	} {
		if _, err := svc.SetDefaultElevation(ctx, c.user, c.id, c.feet); !errors.Is(err, c.want) {
			t.Errorf("%s, %s, %v ft: err = %v, want %v", c.user, c.id, c.feet, err, c.want)
		}
	}
	if d := store.Users["uid-1"][a.ID].DefaultElevationFeet; d == nil || *d != 9000 {
		t.Errorf("stored default = %v, want 9000 still", d)
	}
}

func TestSetDefaultElevation_GivenAnAreaNotLinkedToItsPlace_ThenErrNoOwnElevation(t *testing.T) {
	svc, _, places, _ := newServiceWithPlaces()
	places.Err = errors.New("places are down")
	a, err := svc.Create(context.Background(), "uid-1", areas.NewArea{Name: "Mesa", Latitude: 39.1, Longitude: -107.6})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetDefaultElevation(context.Background(), "uid-1", a.ID, 10000); !errors.Is(err, areas.ErrNoOwnElevation) {
		t.Errorf("err = %v, want ErrNoOwnElevation", err)
	}
}

func TestSetElevations_GivenADefault_ThenKeptWhileItIsInTheListAndClearedWhenItIsRemoved(t *testing.T) {
	svc, store, _ := newService()
	ctx := context.Background()
	a := areaWithThreeElevations(t, svc)
	if _, err := svc.SetDefaultElevation(ctx, "uid-1", a.ID, 11500); err != nil {
		t.Fatal(err)
	}
	// The web's editor sends whole feet, and the list can change its order.
	got, err := svc.SetElevations(ctx, "uid-1", a.ID, []areas.Elevation{{}, {Feet: 9000}, {Label: "Top", Feet: 11500}})
	if err != nil || got.DefaultElevation() != 2 {
		t.Fatalf("default = %d, %v; want the third elevation", got.DefaultElevation(), err)
	}
	got, err = svc.SetElevations(ctx, "uid-1", a.ID, []areas.Elevation{{}, {Feet: 9000}})
	if err != nil || got.DefaultElevation() != 0 {
		t.Fatalf("default = %d, %v; want the place's own", got.DefaultElevation(), err)
	}
	if d := store.Users["uid-1"][a.ID].DefaultElevationFeet; d != nil {
		t.Errorf("stored default = %v, want it cleared", *d)
	}
	// Following it again doesn't bring the default back.
	if got, err = svc.SetElevations(ctx, "uid-1", a.ID, []areas.Elevation{{}, {Feet: 11500}}); err != nil || got.DefaultElevation() != 0 {
		t.Errorf("default = %d, %v; want the place's own", got.DefaultElevation(), err)
	}
}

func TestWithOwnElevation_GivenAStoredDefaultThatNoLongerFits_ThenThePlacesOwn(t *testing.T) {
	top := 15000.0
	stored := areas.Area{PlaceID: "P0000000000000000001", ElevationFeet: 9500, DefaultElevationFeet: &top,
		Elevations: []areas.Elevation{{Label: "Pass", Feet: 9500}, {Label: "Summit", Feet: 15000}}}
	if got := areas.WithOwnElevation(stored); got.DefaultElevation() != 1 {
		t.Errorf("default = %d, want the summit", got.DefaultElevation())
	}
	// 15,000 ft is more than 6,000 ft above a place at 3,500 ft.
	moved := stored
	moved.ElevationFeet = 3500
	unlinked := stored
	unlinked.PlaceID = ""
	for name, a := range map[string]areas.Area{"out of range": moved, "not linked": unlinked} {
		if got := areas.WithOwnElevation(a); got.DefaultElevation() != 0 || got.DefaultElevationFeet != nil {
			t.Errorf("%s: default = %d (%v), want the place's own", name, got.DefaultElevation(), got.DefaultElevationFeet)
		}
	}
}
