//go:build integration

package firestoresummaries_test

import (
	"net/http"
	"os"
	"strings"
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

// A browser client calls Firestore without the admin token, so firestore.rules decides.
func TestEmulator_GivenAClientWithoutAdminRights_ThenTheRulesRefuseDatedCopies(t *testing.T) {
	host := os.Getenv("FIRESTORE_EMULATOR_HOST")
	if host == "" {
		t.Skip("FIRESTORE_EMULATOR_HOST is not set")
	}
	target := "http://" + host + "/v1/projects/demo-medi/databases/(default)/documents/" + firestoresummaries.DatedCollection + "/sk1-a_2026-12-27"
	for _, method := range []string{http.MethodGet, http.MethodPatch, http.MethodDelete} {
		body := ""
		if method == http.MethodPatch {
			body = `{"fields":{}}`
		}
		req, err := http.NewRequest(method, target, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s: status = %d, want 403", method, resp.StatusCode)
		}
	}
}
