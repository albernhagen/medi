//go:build integration

package firestorecalls_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/summary"
	"medi/internal/summary/firestorecalls"
)

// These tests need the Firestore emulator from compose.yaml:
//
//	docker compose up -d firebase-emulators
//	FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/summary/firestorecalls/
func emulatorCounter(t *testing.T) *firestorecalls.Counter {
	t.Helper()
	host := os.Getenv("FIRESTORE_EMULATOR_HOST")
	if host == "" {
		t.Skip("FIRESTORE_EMULATOR_HOST is not set")
	}
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	return firestorecalls.New(client)
}

// testDay is a date no other run shares: a day in the far future picked from the clock.
func testDay() string {
	return time.Date(3000, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(time.Now().UnixNano()%300000)).Format("2006-01-02")
}

func TestEmulator_GivenCallsAtOnceAtTheCap_ThenAtMostTheCapAreAllowed(t *testing.T) {
	counter := emulatorCounter(t)
	day := testDay()
	const limit = 3
	var allowed atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			_, err := counter.Take(context.Background(), day, limit)
			switch {
			case err == nil:
				allowed.Add(1)
			case errors.Is(err, summary.ErrLimitReached), errors.Is(err, firestorerest.ErrAborted):
			default:
				t.Errorf("Take: %v", err)
			}
		})
	}
	wg.Wait()
	if n := allowed.Load(); n > limit {
		t.Errorf("allowed = %d, more than %d", n, limit)
	}
	n, err := counter.Take(context.Background(), day, limit+1)
	if err != nil && !errors.Is(err, summary.ErrLimitReached) {
		t.Fatal(err)
	}
	if want := int(allowed.Load()) + 1; err == nil && n != want {
		t.Errorf("next count = %d, want %d: the stored count must match the calls allowed", n, want)
	}
}

func TestEmulator_GivenTheCapOnOneDay_ThenTheNextDayStartsAtOne(t *testing.T) {
	counter := emulatorCounter(t)
	day := testDay()
	next, _ := time.Parse("2006-01-02", day)
	nextDay := next.AddDate(0, 0, 1).Format("2006-01-02")
	ctx := context.Background()
	if _, err := counter.Take(ctx, day, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := counter.Take(ctx, day, 1); !errors.Is(err, summary.ErrLimitReached) {
		t.Fatalf("err = %v, want ErrLimitReached", err)
	}
	if n, err := counter.Take(ctx, nextDay, 1); err != nil || n != 1 {
		t.Errorf("next day %s: Take = %d, %v; want 1, nil", nextDay, n, err)
	}
}
