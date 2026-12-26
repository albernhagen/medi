package areas_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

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

func (l *fakeLocator) PlaceName(lat, lon float64) (string, error) {
	l.calls++
	switch {
	case l.err != nil:
		return "", l.err
	case lat < -90 || lat > 90 || lon < -180 || lon > 180:
		return "", areas.ErrInvalidPoint
	case lon > -50:
		return "", areas.ErrNotCovered
	}
	return "Grand Mesa", nil
}

func newService() (*areas.Service, *areastest.Store, *fakeLocator) {
	store, locator := areastest.NewStore(), &fakeLocator{}
	now := testNow
	return areas.NewService(store, locator, func() time.Time { now = now.Add(time.Second); return now }), store, locator
}

func TestCreate_GivenANameAndACoveredPoint_ThenItIsSavedUnderTheUserWithThePlaceName(t *testing.T) {
	svc, store, _ := newService()
	got, err := svc.Create(context.Background(), "uid-1", "  Mesa Lakes  ", 39.1, -107.6)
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
			_, err := svc.Create(context.Background(), "uid-1", input, 39, -107)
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
		if _, err := svc.Create(context.Background(), "uid-1", "Somewhere", p[0], p[1]); !errors.Is(err, areas.ErrInvalidPoint) {
			t.Errorf("%v: err = %v, want ErrInvalidPoint", p, err)
		}
	}
}

func TestCreate_GivenAPointOutsideTheUSAndCanada_ThenErrNotCovered(t *testing.T) {
	svc, store, _ := newService()
	if _, err := svc.Create(context.Background(), "uid-1", "Chamonix", 45.9, 6.9); !errors.Is(err, areas.ErrNotCovered) {
		t.Errorf("err = %v, want ErrNotCovered", err)
	}
	if len(store.Users["uid-1"]) != 0 {
		t.Error("an uncovered area was saved")
	}
}

func TestCreate_GivenTheLookupFails_ThenErrLookupFailed(t *testing.T) {
	svc, _, locator := newService()
	locator.err = errors.New("usgs down")
	if _, err := svc.Create(context.Background(), "uid-1", "Mesa", 39, -107); !errors.Is(err, areas.ErrLookupFailed) {
		t.Errorf("err = %v, want ErrLookupFailed", err)
	}
}

func TestCreate_GivenTheUserHas25Areas_ThenErrLimitReachedWithoutALookup(t *testing.T) {
	svc, _, locator := newService()
	for i := range areas.MaxAreas {
		if _, err := svc.Create(context.Background(), "uid-1", fmt.Sprint("Area ", i), 39, -107); err != nil {
			t.Fatal(err)
		}
	}
	calls := locator.calls
	if _, err := svc.Create(context.Background(), "uid-1", "One more", 39, -107); !errors.Is(err, areas.ErrLimitReached) {
		t.Errorf("err = %v, want ErrLimitReached", err)
	}
	if locator.calls != calls {
		t.Errorf("a full user spent %d lookups", locator.calls-calls)
	}
	if _, err := svc.Create(context.Background(), "uid-2", "Another user", 39, -107); err != nil {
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
	theirs, err := svc.Create(ctx, "uid-2", "Theirs", 39, -107)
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
	a, _ := svc.Create(ctx, "uid-1", "Old", 39, -107)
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
		if _, err := svc.Create(ctx, uid, "x", 39, -107); !errors.Is(err, areas.ErrInvalidUser) {
			t.Errorf("create %q: err = %v", uid, err)
		}
		if _, err := svc.Rename(ctx, uid, strings.Repeat("a", 20), "x"); !errors.Is(err, areas.ErrInvalidUser) {
			t.Errorf("rename %q: err = %v", uid, err)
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
	svc := areas.NewService(store, locator, func() time.Time { return testNow.Add(123456789 * time.Nanosecond) })
	got, err := svc.Create(context.Background(), "uid-1", "Mesa", 39, -107)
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
	mine, err := svc.Create(ctx, "uid-1", "Mine", 39, -107)
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.Get(ctx, "uid-1", mine.ID)
	if err != nil || got != mine {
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
