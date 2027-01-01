//go:build integration

package firestoremodelnotes_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"sync"
	"testing"
	"time"

	"medi/internal/areas"
	"medi/internal/areas/firestoreareas"
	"medi/internal/firestorerest"
	"medi/internal/modelnotes"
	"medi/internal/modelnotes/firestoremodelnotes"
)

// emulatorArea is a new area in the Firestore emulator (compose.yaml), of a user no other run shares.
func emulatorArea(t *testing.T) (notes *firestoremodelnotes.Store, saved *firestoreareas.Store, uid, areaID string) {
	t.Helper()
	host := os.Getenv("FIRESTORE_EMULATOR_HOST")
	if host == "" {
		t.Skip("FIRESTORE_EMULATOR_HOST is not set")
	}
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	notes, saved, uid = firestoremodelnotes.New(client), firestoreareas.New(client), fmt.Sprintf("integration-notes-%d", time.Now().UnixNano())
	area, err := saved.Create(context.Background(), uid, areas.Area{Name: "Mesa", Latitude: 39, Longitude: -107, CreatedAt: time.Now()}, areas.MaxAreas, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = saved.Delete(context.Background(), uid, area.ID) })
	return notes, saved, uid, area.ID
}

func TestEmulator_GivenNotes_ThenTheyAreListedDeletedAndGoWithTheArea(t *testing.T) {
	notes, saved, uid, area := emulatorArea(t)
	ctx := context.Background()
	first, err := notes.Add(ctx, uid, area, ecmwf("first"), 100)
	if err != nil {
		t.Fatal(err)
	}
	second, err := notes.Add(ctx, uid, area, ecmwf("second"), 100)
	if err != nil {
		t.Fatal(err)
	}
	if err := notes.Delete(ctx, uid, area, first.ID); err != nil {
		t.Errorf("delete: %v", err)
	}
	if err := notes.Delete(ctx, uid, area, first.ID); !errors.Is(err, modelnotes.ErrNoteNotFound) {
		t.Errorf("second delete: %v", err)
	}
	if list, err := notes.List(ctx, uid, area); err != nil || len(list) != 1 || !reflect.DeepEqual(list[0], second) {
		t.Errorf("list = %+v, %v; want %+v", list, err, second)
	}
	if err := saved.Delete(ctx, uid, area); err != nil {
		t.Fatal(err)
	}
	if list, err := notes.List(ctx, uid, area); err != nil || len(list) != 0 {
		t.Errorf("after the area's delete: %+v, %v", list, err)
	}
	if _, err := notes.Add(ctx, uid, area, ecmwf("late"), 100); !errors.Is(err, modelnotes.ErrAreaNotFound) {
		t.Errorf("add to a deleted area: %v", err)
	}
}

func TestEmulator_GivenNotesAddedAtOnce_ThenTheLimitHolds(t *testing.T) {
	notes, _, uid, area := emulatorArea(t)
	ctx := context.Background()
	const max = 3
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			_, err := notes.Add(ctx, uid, area, ecmwf("x"), max)
			if err != nil && !errors.Is(err, modelnotes.ErrLimitReached) && !errors.Is(err, firestorerest.ErrAborted) {
				t.Errorf("add: %v", err)
			}
		})
	}
	wg.Wait()
	if list, err := notes.List(ctx, uid, area); err != nil || len(list) == 0 || len(list) > max {
		t.Errorf("%d notes, %v; want 1 to %d", len(list), err, max)
	}
}
