//go:build integration

package firestoresummaries_test

import (
	"os"
	"testing"

	"medi/internal/firestorerest"
	"medi/internal/summary"
	"medi/internal/summary/firestoresummaries"
	"medi/internal/summary/summarytest"
)

// This test needs the Firestore emulator from compose.yaml:
//
//	docker compose up -d firebase-emulators
//	FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/summary/firestoresummaries/
//
// It runs the same contract suite as the in-memory fake (summarytest.StoreContract). Each test
// uses share keys no other run shares, so the emulator needs no cleanup between runs.
func TestEmulator_StoreContract(t *testing.T) {
	host := os.Getenv("FIRESTORE_EMULATOR_HOST")
	if host == "" {
		t.Skip("FIRESTORE_EMULATOR_HOST is not set")
	}
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	summarytest.StoreContract(t, func(*testing.T) summary.Store { return firestoresummaries.New(client) })
}
