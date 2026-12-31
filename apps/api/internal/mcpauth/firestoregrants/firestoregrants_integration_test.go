//go:build integration

package firestoregrants_test

import (
	"fmt"
	"os"
	"testing"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/mcpauth/firestoregrants"
	"medi/internal/mcpauth/mcpauthtest"
)

// This test needs the Firestore emulator from compose.yaml:
//
//	docker compose up -d firebase-emulators
//	FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/mcpauth/firestoregrants/
func TestEmulator_GivenTheContract_ThenItHolds(t *testing.T) {
	host := os.Getenv("FIRESTORE_EMULATOR_HOST")
	if host == "" {
		t.Skip("FIRESTORE_EMULATOR_HOST is not set")
	}
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	mcpauthtest.RunStoreContract(t, firestoregrants.New(client), tokens(fmt.Sprintf("mcp-%d-", time.Now().UnixNano())))
}
