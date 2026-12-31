//go:build integration

package firestorediscussions_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanche"
	"medi/internal/avalanche/firestorediscussions"
	"medi/internal/firestorerest"
)

// These tests need the Firestore emulator from compose.yaml:
//
//	docker compose up -d firebase-emulators
//	FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/avalanche/firestorediscussions/
func emulatorHost(t *testing.T) string {
	t.Helper()
	host := os.Getenv("FIRESTORE_EMULATOR_HOST")
	if host == "" {
		t.Skip("FIRESTORE_EMULATOR_HOST is not set")
	}
	return host
}

func TestEmulator_KeepsTheOneIssuedLast(t *testing.T) {
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: emulatorHost(t)})
	if err != nil {
		t.Fatal(err)
	}
	store := firestorediscussions.New(client)
	ctx := context.Background()
	region := fmt.Sprintf("test-%d", time.Now().UnixNano()) // no other run shares it
	later := saved(region, "later", issued.Add(time.Hour))
	for _, c := range []avalanche.SavedDiscussion{saved(region, "first", issued), later, saved(region, "older", issued)} {
		if err := store.Save(ctx, []avalanche.SavedDiscussion{c}); err != nil {
			t.Fatal(err)
		}
	}
	if got, found, err := store.Get(ctx, region, "2026-12-25"); err != nil || !found || got != later {
		t.Errorf("got %+v, %v, %v; want %+v", got, found, err, later)
	}
}

// A browser client calls Firestore without the admin token, so firestore.rules decides.
func TestEmulator_GivenAClientWithoutAdminRights_ThenTheRulesRefuse(t *testing.T) {
	target := "http://" + emulatorHost(t) + "/v1/projects/demo-medi/databases/(default)/documents/" + firestorediscussions.Collection + "/a_2026-12-25"
	for method, body := range map[string]string{http.MethodGet: "", http.MethodPatch: `{"fields":{}}`, http.MethodDelete: ""} {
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
