//go:build integration

package firestorestationwater_test

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/snowpack"
	"medi/internal/snowpack/firestorestationwater"
)

// This test needs the Firestore emulator from compose.yaml:
//
//	docker compose up -d firebase-emulators
//	FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/snowpack/firestorestationwater/
//
// It checks what the fake can't: that Firestore takes the range query by document ID.
func TestEmulator_RangeReadsOneStationsSavedDays(t *testing.T) {
	host := os.Getenv("FIRESTORE_EMULATOR_HOST")
	if host == "" {
		t.Skip("FIRESTORE_EMULATOR_HOST is not set")
	}
	client, err := firestorerest.New(firestorerest.Options{ProjectID: fmt.Sprintf("demo-sw-%d", time.Now().UnixNano()%1e9), EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	store := firestorestationwater.New(client, time.Now)
	ctx := context.Background()
	want := []snowpack.DailyReading{reading("2026-10-01", 1), reading("2026-12-30", 179.5)}
	if err := store.Put(ctx, "AB", "05BB803", append([]snowpack.DailyReading{reading("2026-09-30", 0)}, want...)); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, "AB", "05BB804", want); err != nil {
		t.Fatal(err)
	}
	got, err := store.Range(ctx, "AB", "05BB803", "2026-10-01", "2027-09-30")
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, %v; want %v", got, err, want)
	}
}
