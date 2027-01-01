package areas_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"sync"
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

// redMountain is the one official place the services under test know.
var redMountain = areas.Place{ID: "red-mountain-pass-co", Name: "Red Mountain Pass", Latitude: 37.898, Longitude: -107.713, ElevationFeet: 11017}

func newService() (*areas.Service, *areastest.Store, *fakeLocator) {
	store, locator := areastest.NewStore(), &fakeLocator{}
	now := testNow
	clock := func() time.Time { now = now.Add(time.Second); return now }
	return areas.NewService(store, areastest.Places{redMountain}, locator, clock), store, locator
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
	svc := areas.NewService(store, areastest.Places{}, locator, func() time.Time { return testNow.Add(123456789 * time.Nanosecond) })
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

func TestCreate_GivenAnOfficialPlaceID_ThenTheAreaTakesItsPointAndElevationAndKeepsTheSentName(t *testing.T) {
	for sent, want := range map[string]string{" The pass ": "The pass", "": "Red Mountain Pass", "  ": "Red Mountain Pass"} {
		svc, store, _ := newService()
		got, err := svc.Create(context.Background(), "uid-1", areas.NewArea{Name: sent, Latitude: 1, Longitude: 1, PlaceID: redMountain.ID})
		if err != nil {
			t.Fatal(err)
		}
		if got.Name != want || got.Latitude != 37.898 || got.Longitude != -107.713 || got.ElevationFeet != 11017 ||
			got.Link != areas.LinkOfficial || got.PlaceID != redMountain.ID || got.PlaceName != "Grand Mesa" {
			t.Errorf("name %q: area = %+v", sent, got)
		}
		if got.Elevations[0].Feet != 11017 {
			t.Errorf("elevations = %+v, want the official place's own", got.Elevations)
		}
		if _, ok := store.Users["uid-1"][got.ID]; !ok {
			t.Error("area not saved")
		}
	}
}

func TestCreate_GivenNoPlaceID_ThenACustomPlaceAtItsOwnPointEvenByTheNameOfAnOfficialOne(t *testing.T) {
	svc, store, _ := newService()
	ctx := context.Background()
	got, err := svc.Create(ctx, "uid-1", areas.NewArea{Name: " Red Mountain Pass ", Latitude: 37.8986, Longitude: -107.7123})
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Red Mountain Pass" || got.Link != areas.LinkCustom || got.PlaceID != "" || got.Latitude != 37.8986 || got.ElevationFeet != 10000 {
		t.Errorf("area = %+v", got)
	}
	// The user chose their own point, so a later read doesn't link it.
	if read, err := svc.Get(ctx, "uid-1", got.ID); err != nil || !reflect.DeepEqual(read, got) {
		t.Errorf("read back = %+v, %v; want %+v", read, err, got)
	}
	if len(store.Users) != 1 {
		t.Errorf("saved for other users too: %+v", store.Users)
	}
}

func TestCreate_GivenAPlaceIDThatDoesNotExist_ThenErrPlaceNotFoundAndNothingSaved(t *testing.T) {
	svc, store, locator := newService()
	_, err := svc.Create(context.Background(), "uid-1", areas.NewArea{Name: "Mesa", Latitude: 39, Longitude: -107, PlaceID: "no-such-pass-co"})
	if !errors.Is(err, areas.ErrPlaceNotFound) {
		t.Errorf("err = %v, want ErrPlaceNotFound", err)
	}
	if len(store.Users["uid-1"]) != 0 || locator.calls != 0 {
		t.Errorf("saved %v, lookups %d", store.Users, locator.calls)
	}
}

func TestCreate_GivenAnOfficialPlaceTheUserHas_ThenRefusedByTheAreasNameAndNothingSaved(t *testing.T) {
	svc, store, locator := newService()
	ctx := context.Background()
	mine, err := svc.Create(ctx, "uid-1", areas.NewArea{Name: "Our pass", PlaceID: redMountain.ID})
	if err != nil {
		t.Fatal(err)
	}
	// uid-2 saved it before MEDI-842, and has not read it since.
	store.Users["uid-2"] = map[string]areas.Area{"A0000000000000000001": oldArea("red mountain pass", 37.8986)}
	calls := locator.calls
	for uid, name := range map[string]string{"uid-1": "Our pass", "uid-2": "red mountain pass"} {
		_, err := svc.Create(ctx, uid, areas.NewArea{PlaceID: redMountain.ID})
		var saved *areas.PlaceSavedError
		if !errors.As(err, &saved) || saved.AreaName != name {
			t.Errorf("%s: err = %v, want a refusal that names %q", uid, err, name)
		}
		if len(store.Users[uid]) != 1 {
			t.Errorf("%s has %d areas", uid, len(store.Users[uid]))
		}
	}
	if locator.calls != calls {
		t.Errorf("%d lookups for refused saves", locator.calls-calls)
	}
	// Once deleted it can be saved again, and another user can have it too.
	if err := svc.Delete(ctx, "uid-1", mine.ID); err != nil {
		t.Fatal(err)
	}
	for _, uid := range []string{"uid-1", "uid-3"} {
		if _, err := svc.Create(ctx, uid, areas.NewArea{PlaceID: redMountain.ID}); err != nil {
			t.Errorf("%s: %v", uid, err)
		}
	}
}

// raceStore is a store whose Create loses a race to another create of the same user.
type raceStore struct {
	areas.Store
	err error
}

func (s raceStore) Create(context.Context, string, areas.Area, int, bool) (areas.Area, error) {
	return areas.Area{}, s.err
}

func TestCreate_GivenOnePerPoint_ThenAPointTheUserHasIsRefusedByTheAreasName(t *testing.T) {
	svc, store, locator := newService()
	ctx := context.Background()
	camp := areas.NewArea{Name: "Camp", Latitude: 39.1, Longitude: -107.6}
	if _, err := svc.Create(ctx, "uid-1", camp); err != nil {
		t.Fatal(err)
	}
	lookups := locator.calls
	again := areas.NewArea{Name: "Camp again", Latitude: 39.1000001, Longitude: -107.6, OnePerPoint: true}
	var saved *areas.PlaceSavedError
	if _, err := svc.Create(ctx, "uid-1", again); !errors.As(err, &saved) || saved.AreaName != "Camp" {
		t.Errorf("err = %v, want already saved as Camp", err)
	}
	if len(store.Users["uid-1"]) != 1 || locator.calls != lookups {
		t.Errorf("%d areas and %d more lookups, want 1 and 0", len(store.Users["uid-1"]), locator.calls-lookups)
	}

	// An area of the user's own at an official place's point is that place too.
	if _, err := svc.Create(ctx, "uid-1", areas.NewArea{Name: "The pass", Latitude: redMountain.Latitude, Longitude: redMountain.Longitude}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, "uid-1", areas.NewArea{PlaceID: redMountain.ID, OnePerPoint: true}); !errors.As(err, &saved) || saved.AreaName != "The pass" {
		t.Errorf("err = %v, want already saved as The pass", err)
	}

	// Another point, another user, and the site, which doesn't set it, are not refused.
	again.Latitude = 39.1001
	for name, create := range map[string]func() error{
		"another point": func() error { _, err := svc.Create(ctx, "uid-1", again); return err },
		"another user": func() error {
			_, err := svc.Create(ctx, "uid-2", areas.NewArea{Name: "Camp", Latitude: 39.1, Longitude: -107.6, OnePerPoint: true})
			return err
		},
		"the site": func() error { _, err := svc.Create(ctx, "uid-1", camp); return err },
	} {
		if err := create(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// bothLooking holds each lookup until two calls are in one, so both have listed the areas before either saves.
type bothLooking struct{ arrived *sync.WaitGroup }

func (l bothLooking) Lookup(float64, float64) (areas.Lookup, error) {
	l.arrived.Done()
	l.arrived.Wait()
	return areas.Lookup{PlaceName: "Grand Mesa", ElevationFeet: 10000}, nil
}

func TestCreate_GivenOnePerPointSentAgainDuringTheLookup_ThenOneArea(t *testing.T) {
	var arrived sync.WaitGroup
	arrived.Add(2)
	store := areastest.NewStore()
	svc := areas.NewService(store, areastest.Places{redMountain}, bothLooking{&arrived}, nil)
	errs := make([]error, 2)
	var done sync.WaitGroup
	for i := range errs {
		done.Go(func() {
			_, errs[i] = svc.Create(context.Background(), "uid-1", areas.NewArea{Name: "Camp", Latitude: 39.1, Longitude: -107.6, OnePerPoint: true})
		})
	}
	done.Wait()

	var saved *areas.PlaceSavedError
	first, second := errs[0], errs[1]
	if first != nil {
		first, second = second, first
	}
	if first != nil || !errors.As(second, &saved) || saved.AreaName != "Camp" || len(store.Users["uid-1"]) != 1 {
		t.Errorf("errs = %v, %d areas; want one saved and one refused as Camp", errs, len(store.Users["uid-1"]))
	}
}

func TestCreate_GivenTheStoreRefusesTheSave_ThenItsError(t *testing.T) {
	for _, want := range []error{areas.ErrLimitReached, &areas.PlaceSavedError{AreaName: "Our pass"}} {
		svc := areas.NewService(raceStore{areastest.NewStore(), want}, areastest.Places{redMountain}, &fakeLocator{}, nil)
		if got, err := svc.Create(context.Background(), "uid-1", areas.NewArea{PlaceID: redMountain.ID}); !errors.Is(err, want) || got.ID != "" {
			t.Errorf("got %+v, %v; want %v", got, err, want)
		}
	}
}

// oldArea is an area as it was stored before MEDI-842, linked to a shared place at its point.
func oldArea(name string, latitude float64) areas.Area {
	return areas.Area{ID: "A0000000000000000001", Name: name, Latitude: latitude, Longitude: -107.7123, ElevationFeet: 10800, ElevationKnown: true, CreatedAt: testNow}
}

func TestListAndGet_GivenAnAreaSavedBeforeOfficialPlaces_ThenLinkedByNameAndPointElseCustom(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name     string
		latitude float64
		link     areas.Link
		placeID  string
	}{
		{"red mountain pass", 37.8986, areas.LinkOfficial, redMountain.ID},
		{"US 550", 37.8986, areas.LinkCustom, ""},
		{"Red Mountain Pass", 38.5, areas.LinkCustom, ""},
	} {
		svc, store, locator := newService()
		old := oldArea(c.name, c.latitude)
		store.Users["uid-1"] = map[string]areas.Area{old.ID: old}
		want := old
		want.Link, want.PlaceID = c.link, c.placeID
		if got := store.Users["uid-1"][old.ID]; got.Link != areas.LinkUndecided {
			t.Fatalf("the old area is %q", got.Link)
		}
		got, err := svc.Get(ctx, "uid-1", old.ID)
		if err != nil {
			t.Fatal(err)
		}
		// Only the link is new: the area keeps its own name, point and elevation.
		if !reflect.DeepEqual(got, areas.WithOwnElevation(want)) || !reflect.DeepEqual(store.Users["uid-1"][old.ID], want) {
			t.Errorf("%s at %v: got %+v, stored %+v, want %+v", c.name, c.latitude, got, store.Users["uid-1"][old.ID], want)
		}
		// Renaming doesn't decide it again, in either direction.
		for _, name := range []string{"Red Mountain Pass", "Home"} {
			if got, err := svc.Rename(ctx, "uid-1", old.ID, name); err != nil || got.Link != c.link || got.Name != name {
				t.Errorf("%s renamed to %s: %+v, %v", c.name, name, got, err)
			}
		}
		if locator.calls != 0 {
			t.Errorf("%d lookups, want none: the elevation was known", locator.calls)
		}
	}
}

func TestList_GivenMoreOldAreasThanTheCap_ThenAllAreAnsweredDecidedAndAtMostTheCapWritten(t *testing.T) {
	svc, store, _ := newService()
	store.Users["uid-1"] = map[string]areas.Area{}
	for i := range areas.MaxLinksPerRead + 2 {
		a := oldArea("Red Mountain Pass", 37.8986)
		a.ID = fmt.Sprintf("A%019d", i)
		store.Users["uid-1"][a.ID] = a
	}
	for _, want := range []int{areas.MaxLinksPerRead, areas.MaxLinksPerRead + 2} {
		list, err := svc.List(context.Background(), "uid-1")
		if err != nil {
			t.Fatal(err)
		}
		written := 0
		for _, a := range list {
			if a.Link != areas.LinkOfficial || a.PlaceID != redMountain.ID {
				t.Errorf("answered %+v, want it on the official place", a)
			}
			if store.Users["uid-1"][a.ID].Link != areas.LinkUndecided {
				written++
			}
		}
		if written != want {
			t.Errorf("written = %d, want %d", written, want)
		}
	}
}

// writeFailsStore is a store that can be read but not put on a place.
type writeFailsStore struct{ areas.Store }

func (writeFailsStore) SetPlace(context.Context, string, string, string, float64) (areas.Area, error) {
	return areas.Area{}, errors.New("firestore down")
}

func TestListAndRename_GivenTheLinkCantBeWritten_ThenAnsweredDecidedAndNotRenamed(t *testing.T) {
	store := areastest.NewStore()
	old := oldArea("Red Mountain Pass", 37.8986)
	store.Users["uid-1"] = map[string]areas.Area{old.ID: old}
	svc := areas.NewService(writeFailsStore{store}, areastest.Places{redMountain}, &fakeLocator{}, nil)
	list, err := svc.List(context.Background(), "uid-1")
	if err != nil || len(list) != 1 || list[0].Link != areas.LinkOfficial || len(list[0].Elevations) != 1 {
		t.Errorf("list = %+v, %v", list, err)
	}
	// A new name stored without the link would decide the area from that name on the next read.
	if _, err := svc.Rename(context.Background(), "uid-1", old.ID, "Home"); err == nil {
		t.Error("renamed an area whose link could not be stored")
	}
	if got := store.Users["uid-1"][old.ID]; !reflect.DeepEqual(got, old) {
		t.Errorf("stored = %+v, want it unchanged", got)
	}
}

func TestRename_GivenAnOldAreaPastTheCap_ThenDecidedByTheNameItHad(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		from, to, placeID string
		link              areas.Link
	}{
		{"Red Mountain Pass", "Home", redMountain.ID, areas.LinkOfficial},
		{"Home", "Red Mountain Pass", "", areas.LinkCustom},
	} {
		svc, store, _ := newService()
		store.Users["uid-1"] = map[string]areas.Area{}
		var last string
		for i := range areas.MaxLinksPerRead + 1 {
			a := oldArea(c.from, 37.8986)
			a.ID = fmt.Sprintf("A%019d", i)
			store.Users["uid-1"][a.ID], last = a, a.ID
		}
		if _, err := svc.List(ctx, "uid-1"); err != nil {
			t.Fatal(err)
		}
		if got := store.Users["uid-1"][last].Link; got != areas.LinkUndecided {
			t.Fatalf("the area past the cap is stored as %q", got)
		}
		got, err := svc.Rename(ctx, "uid-1", last, c.to)
		if err != nil || got.Name != c.to || got.Link != c.link || got.PlaceID != c.placeID {
			t.Errorf("%s renamed to %s: %+v, %v", c.from, c.to, got, err)
		}
		if got := store.Users["uid-1"][last]; got.Name != c.to || got.Link != c.link || got.PlaceID != c.placeID {
			t.Errorf("%s renamed to %s: stored %+v", c.from, c.to, got)
		}
	}
}

func TestRename_GivenAnOldAreaWithNoElevation_ThenRefusedUntilTheLookupWorks(t *testing.T) {
	svc, store, locator := newService()
	ctx := context.Background()
	old := oldArea("Red Mountain Pass", 37.8986)
	old.ElevationFeet, old.ElevationKnown = 0, false
	store.Users["uid-1"] = map[string]areas.Area{old.ID: old}
	locator.err = areas.ErrNotCovered
	// The lookup's error is not the rename's: the caller sent only a name.
	if _, err := svc.Rename(ctx, "uid-1", old.ID, "Home"); err == nil || errors.Is(err, areas.ErrNotCovered) {
		t.Errorf("err = %v, want a failure that is not ErrNotCovered", err)
	}
	if got := store.Users["uid-1"][old.ID]; !reflect.DeepEqual(got, old) {
		t.Errorf("stored = %+v, want it unchanged", got)
	}
	locator.err = nil
	got, err := svc.Rename(ctx, "uid-1", old.ID, "Home")
	if err != nil || got.Link != areas.LinkOfficial || got.ElevationFeet != 10000 || got.Name != "Home" {
		t.Errorf("once it works = %+v, %v", got, err)
	}
}

// Areas saved before MEDI-347 have no elevation stored.
func TestGet_GivenAnOldAreaWithNoElevation_ThenItIsLookedUpAndUntilThenThereAreNoElevations(t *testing.T) {
	svc, store, locator := newService()
	ctx := context.Background()
	old := areas.Area{ID: "A0000000000000000001", Name: "Old", Latitude: 39, Longitude: -107, CreatedAt: testNow,
		Elevations: []areas.Elevation{{Label: areas.OwnElevationLabel, Feet: 10000}, {Label: "Skin top", Feet: 11500}}}
	store.Users["uid-1"] = map[string]areas.Area{old.ID: old}
	locator.err = errors.New("usgs down")
	got, err := svc.Get(ctx, "uid-1", old.ID)
	// Never a first entry at 0 ft: the forecast route would refuse 0 ft at a 10,000 ft point.
	if err != nil || got.Link != areas.LinkCustom || len(got.Elevations) != 0 || store.Users["uid-1"][old.ID].Link != areas.LinkUndecided {
		t.Errorf("with the lookup down = %+v, %v", got, err)
	}
	if _, err := svc.SetDefaultElevation(ctx, "uid-1", old.ID, 10000); !errors.Is(err, areas.ErrNoOwnElevation) {
		t.Errorf("default: err = %v, want ErrNoOwnElevation", err)
	}
	if _, err := svc.SetElevations(ctx, "uid-1", old.ID, nil); !errors.Is(err, areas.ErrNoOwnElevation) {
		t.Errorf("elevations: err = %v, want ErrNoOwnElevation", err)
	}
	if _, err := svc.SuggestedElevations(ctx, "uid-1", old.ID); !errors.Is(err, areas.ErrNoOwnElevation) {
		t.Errorf("suggested: err = %v, want ErrNoOwnElevation", err)
	}
	locator.err = nil
	got, err = svc.Get(ctx, "uid-1", old.ID)
	if err != nil || got.ElevationFeet != 10000 || !reflect.DeepEqual(got.Elevations, old.Elevations) || store.Users["uid-1"][old.ID].Link != areas.LinkCustom {
		t.Errorf("once it works = %+v, %v", got, err)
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
	high := areas.Place{ID: "denali-ak", Name: "Denali", Latitude: 63.07, Longitude: -151.0, ElevationFeet: 20310}
	svc := areas.NewService(areastest.NewStore(), areastest.Places{high}, &fakeLocator{}, nil)
	ctx := context.Background()
	a, err := svc.Create(ctx, "uid-1", areas.NewArea{PlaceID: high.ID})
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.SuggestedElevations(ctx, "uid-1", a.ID)
	if err != nil || len(got) != 1 || got[0].Feet != 20310 {
		t.Errorf("suggested = %+v, %v; want only the place's own 20310", got, err)
	}
}

func TestGet_GivenStoredExtrasThatNoLongerFit_ThenTheyAreLeftOut(t *testing.T) {
	// Before MEDI-842 extras were checked against the lookup's elevation, and the area could then get a shared
	// place's. 15,000 ft is 5,500 ft above 9,500 ft: kept. It is outside the 6,000 ft limit for 3,500 ft, where
	// the forecast route would refuse it: left out.
	for own, want := range map[float64][]areas.Elevation{
		9500: {{Label: "Pass", Feet: 9500}, {Label: "Summit", Feet: 15000}},
		3500: {{Label: "Pass", Feet: 3500}},
	} {
		svc, store, _ := newService()
		old := oldArea("Old place", 39)
		old.ElevationFeet, old.Elevations = own, []areas.Elevation{{Label: "Pass", Feet: 10000}, {Label: "Summit", Feet: 15000}}
		store.Users["uid-1"] = map[string]areas.Area{old.ID: old}
		if read, err := svc.Get(context.Background(), "uid-1", old.ID); err != nil || !reflect.DeepEqual(read.Elevations, want) {
			t.Errorf("%v ft: elevations = %+v, %v; want %+v", own, read.Elevations, err, want)
		}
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
	stored := areas.Area{ElevationFeet: 9500, ElevationKnown: true, DefaultElevationFeet: &top,
		Elevations: []areas.Elevation{{Label: "Pass", Feet: 9500}, {Label: "Summit", Feet: 15000}}}
	if got := areas.WithOwnElevation(stored); got.DefaultElevation() != 1 {
		t.Errorf("default = %d, want the summit", got.DefaultElevation())
	}
	// 15,000 ft is more than 6,000 ft above a place at 3,500 ft.
	moved := stored
	moved.ElevationFeet = 3500
	unknown := stored
	unknown.ElevationKnown = false
	for name, a := range map[string]areas.Area{"out of range": moved, "own elevation not known": unknown} {
		if got := areas.WithOwnElevation(a); got.DefaultElevation() != 0 || got.DefaultElevationFeet != nil {
			t.Errorf("%s: default = %d (%v), want the place's own", name, got.DefaultElevation(), got.DefaultElevationFeet)
		}
	}
}
