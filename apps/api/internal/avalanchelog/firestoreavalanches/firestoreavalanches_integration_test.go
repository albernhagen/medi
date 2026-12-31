//go:build integration

package firestoreavalanches_test

import (
	"fmt"
	"os"
	"testing"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avalanchelogtest"
	"medi/internal/avalanchelog/firestoreavalanches"
	"medi/internal/firestorerest"
)

// This test needs the Firestore emulator from compose.yaml:
//
//	docker compose up -d firebase-emulators
//	FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/avalanchelog/firestoreavalanches/
//
// It checks what the fake can't: that Firestore takes the query by date and the transaction.
func TestEmulator_KeepsTheStoreContract(t *testing.T) {
	host := os.Getenv("FIRESTORE_EMULATOR_HOST")
	if host == "" {
		t.Skip("FIRESTORE_EMULATOR_HOST is not set")
	}
	avalanchelogtest.RunStore(t, func(t *testing.T) avalanchelog.Store {
		client, err := firestorerest.New(firestorerest.Options{ProjectID: fmt.Sprintf("demo-av-%d", time.Now().UnixNano()%1e12), EmulatorHost: host})
		if err != nil {
			t.Fatal(err)
		}
		return firestoreavalanches.New(client)
	})
}
