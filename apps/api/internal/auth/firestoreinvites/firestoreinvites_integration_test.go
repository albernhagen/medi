//go:build integration

package firestoreinvites_test

import (
	"context"
	"net/http"
	"os"
	"testing"

	"medi/internal/auth"
	"medi/internal/auth/firestoreinvites"
)

// These tests need the Firestore emulator from compose.yaml:
//
//	docker compose up -d firebase-emulators
//	FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/auth/firestoreinvites/
func emulatorHost(t *testing.T) string {
	t.Helper()
	host := os.Getenv("FIRESTORE_EMULATOR_HOST")
	if host == "" {
		t.Skip("FIRESTORE_EMULATOR_HOST is not set")
	}
	return host
}

func TestEmulator_GivenAddThenRemove_ThenIsInvitedFollows(t *testing.T) {
	store, err := firestoreinvites.New(firestoreinvites.Options{ProjectID: "demo-medi", EmulatorHost: emulatorHost(t)})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	const email = "integration-test@example.com"
	if err := store.Add(ctx, email); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = store.Remove(context.Background(), email) })
	if ok, err := store.IsInvited(ctx, email); err != nil || !ok {
		t.Errorf("after add: ok = %v, err = %v", ok, err)
	}
	emails, err := store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range emails {
		found = found || e == email
	}
	if !found {
		t.Errorf("list %v lacks the added email", emails)
	}
	if removed, err := store.Remove(ctx, email); err != nil || !removed {
		t.Errorf("remove: removed = %v, err = %v", removed, err)
	}
	if ok, err := store.IsInvited(ctx, email); err != nil || ok {
		t.Errorf("after remove: ok = %v, err = %v", ok, err)
	}
}

// A browser client calls Firestore without the admin token, so firestore.rules decides: it must
// refuse reads and writes.
func TestEmulator_GivenAClientWithoutAdminRights_ThenTheRulesRefuseIt(t *testing.T) {
	base := "http://" + emulatorHost(t) + "/v1/projects/demo-medi/databases/(default)/documents/" + firestoreinvites.Collection
	for _, req := range []struct{ method, url string }{
		{http.MethodGet, base + "/" + auth.InviteID("friend@example.com")},
		{http.MethodGet, base},
		{http.MethodPatch, base + "/" + auth.InviteID("friend@example.com")},
	} {
		r, err := http.NewRequest(req.method, req.url, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s %s: status = %d, want 403", req.method, req.url, resp.StatusCode)
		}
	}
}
