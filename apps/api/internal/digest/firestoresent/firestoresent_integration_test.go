//go:build integration

package firestoresent_test

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"medi/internal/digest"
	"medi/internal/digest/firestoresent"
	"medi/internal/firestorerest"
)

// These tests need the Firestore emulator from compose.yaml:
//
//	docker compose up -d firebase-emulators
//	FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/digest/firestoresent/
func emulatorLog(t *testing.T) *firestoresent.Log {
	t.Helper()
	host := os.Getenv("FIRESTORE_EMULATOR_HOST")
	if host == "" {
		t.Skip("FIRESTORE_EMULATOR_HOST is not set")
	}
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	return firestoresent.New(client, nil)
}

// testEmail is an address no other run shares.
func testEmail() string {
	return fmt.Sprintf("it-%d@example.com", time.Now().UnixNano())
}

func TestEmulator_GivenClaimsAtOnce_ThenExactlyOneWins(t *testing.T) {
	log := emulatorLog(t)
	email, day := testEmail(), "2026-12-27"
	var won atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			ok, err := log.Claim(context.Background(), email, day)
			if err != nil {
				t.Errorf("Claim: %v", err)
			}
			if ok {
				won.Add(1)
			}
		})
	}
	wg.Wait()
	if n := won.Load(); n != 1 {
		t.Fatalf("%d claims won, want 1", n)
	}
}

func TestEmulator_GivenARelease_ThenTheNextClaimWins(t *testing.T) {
	log := emulatorLog(t)
	ctx := context.Background()
	email, day := testEmail(), "2026-12-27"
	if sent, err := log.Sent(ctx, email, day); err != nil || sent {
		t.Fatalf("sent before the claim = %v, %v", sent, err)
	}
	if ok, err := log.Claim(ctx, email, day); err != nil || !ok {
		t.Fatalf("claim = %v, %v", ok, err)
	}
	if sent, err := log.Sent(ctx, email, day); err != nil || !sent {
		t.Fatalf("sent after the claim = %v, %v; want true", sent, err)
	}
	if ok, err := log.Claim(ctx, email, day); err != nil || ok {
		t.Fatalf("second claim = %v, %v; want false", ok, err)
	}
	if err := log.Release(ctx, email, day); err != nil {
		t.Fatal(err)
	}
	if ok, err := log.Claim(ctx, email, day); err != nil || !ok {
		t.Fatalf("claim after release = %v, %v; want true", ok, err)
	}
}

func TestEmulator_GivenASentEmail_ThenWhatItCarriedIsAddedToItsRecord(t *testing.T) {
	log := emulatorLog(t)
	ctx := context.Background()
	email, day := testEmail(), "2026-12-27"
	carried := map[string]digest.SentArea{"1a": {Forecast: true, Danger: 3}, "B2": {}}
	if err := log.Record(ctx, email, day, carried); err == nil {
		t.Fatal("a record was made with no claim")
	}
	if ok, err := log.Claim(ctx, email, day); err != nil || !ok {
		t.Fatalf("claim = %v, %v", ok, err)
	}
	if got, err := log.Areas(ctx, email, day); err != nil || len(got) != 0 {
		t.Fatalf("before the send: %v, %v", got, err)
	}
	if err := log.Record(ctx, email, day, carried); err != nil {
		t.Fatal(err)
	}
	if got, err := log.Areas(ctx, email, day); err != nil || !reflect.DeepEqual(got, carried) {
		t.Fatalf("after the send: %v, %v; want %v", got, err, carried)
	}
	if ok, err := log.Claim(ctx, email, day); err != nil || ok {
		t.Fatalf("a second claim = %v, %v; want false", ok, err)
	}
}
