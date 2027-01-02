//go:build integration

package firestorechartmodels_test

import (
	"fmt"
	"os"
	"testing"
	"time"

	"medi/internal/chartmodels/firestorechartmodels"
	"medi/internal/firestorerest"
)

// This test needs the Firestore emulator from compose.yaml:
//
//	docker compose up -d firebase-emulators
//	FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/chartmodels/firestorechartmodels/
func TestEmulator_GivenSaves_ThenTheLastOneIsReadAndNobodyElses(t *testing.T) {
	host := os.Getenv("FIRESTORE_EMULATOR_HOST")
	if host == "" {
		t.Skip("FIRESTORE_EMULATOR_HOST is not set")
	}
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	user := fmt.Sprintf("models-%d", time.Now().UnixNano())
	checkStore(t, firestorechartmodels.New(client), user, user+"-other")
}
