//go:build integration

package firestoreareas_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"sync"
	"testing"
	"time"

	"medi/internal/alerts"
	"medi/internal/areas"
	"medi/internal/areas/firestoreareas"
	"medi/internal/firestorerest"
)

// These tests need the Firestore emulator from compose.yaml:
//
//	docker compose up -d firebase-emulators
//	FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/areas/firestoreareas/
func emulatorStore(t *testing.T) *firestoreareas.Store {
	t.Helper()
	host := os.Getenv("FIRESTORE_EMULATOR_HOST")
	if host == "" {
		t.Skip("FIRESTORE_EMULATOR_HOST is not set")
	}
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	return firestoreareas.New(client)
}

// testUser is a user ID no other run shares, with its areas deleted afterwards.
func testUser(t *testing.T, store *firestoreareas.Store) string {
	t.Helper()
	uid := fmt.Sprintf("integration-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		list, _ := store.List(context.Background(), uid)
		for _, a := range list {
			_ = store.Delete(context.Background(), uid, a.ID)
		}
	})
	return uid
}

func TestEmulator_GivenCreateRenameDelete_ThenListFollows(t *testing.T) {
	store := emulatorStore(t)
	ctx := context.Background()
	uid, other := testUser(t, store), testUser(t, store)
	created, err := store.Create(ctx, uid, newArea("Mesa Lakes", 0), areas.MaxAreas, false)
	if err != nil {
		t.Fatal(err)
	}
	list, err := store.List(ctx, uid)
	if err != nil || len(list) != 1 || !reflect.DeepEqual(list[0], created) {
		t.Fatalf("list = %+v, %v; want %+v", list, err, created)
	}
	renamed, err := store.Rename(ctx, uid, created.ID, "Mesa north")
	if err != nil || renamed.Name != "Mesa north" || renamed.Latitude != created.Latitude {
		t.Errorf("rename = %+v, %v", renamed, err)
	}
	if _, err := store.Rename(ctx, other, created.ID, "theirs"); !errors.Is(err, areas.ErrNotFound) {
		t.Errorf("another user's rename: %v", err)
	}
	if err := store.Delete(ctx, other, created.ID); !errors.Is(err, areas.ErrNotFound) {
		t.Errorf("another user's delete: %v", err)
	}
	if err := store.Delete(ctx, uid, created.ID); err != nil {
		t.Errorf("delete: %v", err)
	}
	if err := store.Delete(ctx, uid, created.ID); !errors.Is(err, areas.ErrNotFound) {
		t.Errorf("second delete: %v", err)
	}
}

func TestEmulator_GivenAnAreaPutOnAnOfficialPlaceThenMadeCustom_ThenTheListFollowsAndASecondSaveIsRefused(t *testing.T) {
	store := emulatorStore(t)
	ctx := context.Background()
	uid := testUser(t, store)
	old, err := store.Create(ctx, uid, newArea("Our pass", 0), areas.MaxAreas, false)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := store.SetPlace(ctx, uid, old.ID, onPass("").PlaceID, 11017); err != nil || got.Link != areas.LinkOfficial || got.PlaceID != onPass("").PlaceID {
		t.Errorf("official = %+v, %v", got, err)
	}
	var saved *areas.PlaceSavedError
	if _, err := store.Create(ctx, uid, onPass("Again"), areas.MaxAreas, false); !errors.As(err, &saved) || saved.AreaName != "Our pass" {
		t.Errorf("second save: %v", err)
	}
	if _, err := store.SetPlace(ctx, uid, old.ID, "", 11017); err != nil {
		t.Fatal(err)
	}
	if list, err := store.List(ctx, uid); err != nil || len(list) != 1 || list[0].Link != areas.LinkCustom || list[0].PlaceID != "" {
		t.Errorf("custom = %+v, %v", list, err)
	}
}

func TestEmulator_GivenCreatesAtOnce_ThenTheLimitHolds(t *testing.T) {
	store := emulatorStore(t)
	ctx := context.Background()
	uid := testUser(t, store)
	const max = 3
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			_, err := store.Create(ctx, uid, newArea(fmt.Sprint(i), 0), max, false)
			if err != nil && !errors.Is(err, areas.ErrLimitReached) && !errors.Is(err, firestorerest.ErrAborted) {
				t.Errorf("create: %v", err)
			}
		})
	}
	wg.Wait()
	list, err := store.List(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) > max {
		t.Errorf("areas = %d, more than %d", len(list), max)
	}
}

func TestEmulator_GivenAlertsSetOnOneThenAllAreas_ThenListFollows(t *testing.T) {
	store := emulatorStore(t)
	ctx := context.Background()
	uid := testUser(t, store)
	first, err := store.Create(ctx, uid, newArea("First", 0), areas.MaxAreas, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create(ctx, uid, newArea("Second", 0), areas.MaxAreas, false); err != nil {
		t.Fatal(err)
	}
	one := alerts.Changes{alerts.Danger: {Email: ptr(true), Level: ptr(3)}}
	if got, err := store.SetAlerts(ctx, uid, first.ID, one); err != nil || !reflect.DeepEqual(got.Alerts, one) {
		t.Errorf("set one = %+v, %v", got.Alerts, err)
	}
	all := alerts.Changes{alerts.Snow: {Phone: ptr(true), Inches: ptr(12)}}
	if _, err := store.SetAllAlerts(ctx, uid, all); err != nil {
		t.Fatal(err)
	}
	list, err := store.List(ctx, uid)
	if err != nil || len(list) != 2 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	for _, a := range list {
		if !reflect.DeepEqual(a.Alerts, all) {
			t.Errorf("%s: alerts = %+v, want %+v", a.Name, a.Alerts, all)
		}
	}
	if got, err := store.SetAlerts(ctx, uid, first.ID, alerts.Changes{}); err != nil || len(got.Alerts) != 0 {
		t.Errorf("back to the defaults = %+v, %v", got.Alerts, err)
	}
}

// A browser client calls Firestore without the admin token, so firestore.rules decides.
func TestEmulator_GivenAClientWithoutAdminRights_ThenTheRulesRefuseAreas(t *testing.T) {
	host := os.Getenv("FIRESTORE_EMULATOR_HOST")
	if host == "" {
		t.Skip("FIRESTORE_EMULATOR_HOST is not set")
	}
	resp, err := http.Get("http://" + host + "/v1/projects/demo-medi/databases/(default)/documents/users/uid-1/areas")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", resp.StatusCode)
	}
}
