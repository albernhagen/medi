//go:build integration

package firestoredevices_test

import (
	"fmt"
	"os"
	"testing"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/push/firestoredevices"
	"medi/internal/push/pushtest"
)

// This test needs the Firestore emulator from compose.yaml:
//
//	docker compose up -d firebase-emulators
//	FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/push/firestoredevices/
func TestEmulator_GivenTheContract_ThenItHolds(t *testing.T) {
	host := os.Getenv("FIRESTORE_EMULATOR_HOST")
	if host == "" {
		t.Skip("FIRESTORE_EMULATOR_HOST is not set")
	}
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	pushtest.RunStoreContract(t, firestoredevices.New(client), users(fmt.Sprintf("push-%d", time.Now().UnixNano())))
}
