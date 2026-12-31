package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestRun_GivenARealProjectOrAnEmulatorThatIsNotLocal_ThenItRefusesAndMakesNoCall(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
	defer server.Close()
	here := strings.TrimPrefix(server.URL, "http://")
	for name, c := range map[string]struct{ project, firestore, auth string }{
		"no project":          {"", here, here},
		"a real project":      {"medi-prod", here, here},
		"demo- in the middle": {"medi-demo-1", here, here},
		"a path in the name":  {"demo-medi/databases", here, here},
		"no Firestore":        {"demo-medi", "", here},
		"no Auth":             {"demo-medi", here, ""},
		"Google's Firestore":  {"demo-medi", "firestore.googleapis.com:443", here},
		"Google's Auth":       {"demo-medi", here, "identitytoolkit.googleapis.com:443"},
		"another machine":     {"demo-medi", "192.168.1.20:8081", here},
		"every address":       {"demo-medi", "0.0.0.0:8081", here},
		"a name that starts":  {"demo-medi", "localhost.example.org:8081", here},
		"a user in the name":  {"demo-medi", here, "localhost:9099@example.org"},
		"a path in the port":  {"demo-medi", here, "localhost:9099/x"},
		"no port":             {"demo-medi", "localhost", here},
	} {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr strings.Builder
			code := run([]string{"-project", c.project}, env(map[string]string{"FIRESTORE_EMULATOR_HOST": c.firestore, "FIREBASE_AUTH_EMULATOR_HOST": c.auth}), &stdout, &stderr)
			if code != 2 || !strings.Contains(stderr.String(), "Nothing was changed") || stdout.String() != "" {
				t.Errorf("exit %d, %q, %q", code, stdout.String(), stderr.String())
			}
		})
	}
	if calls != 0 {
		t.Errorf("%d calls were made", calls)
	}
}

func TestLocal_GivenThisMachineOrTheComposeService_ThenAllowed(t *testing.T) {
	for _, address := range []string{"127.0.0.1:8081", "localhost:8081", "[::1]:8081", "firebase-emulators:8081"} {
		if !local(address) {
			t.Errorf("%s was refused", address)
		}
	}
}

func TestPeople_GivenTheTestAccounts_ThenOnlyExampleAddressesAndOneIsNotInvited(t *testing.T) {
	notInvited := 0
	for _, p := range people {
		if !strings.HasSuffix(p.email, "@example.com") {
			t.Errorf("%s is not an example.com address", p.email)
		}
		if !p.invited {
			notInvited++
		}
	}
	if notInvited != 1 {
		t.Errorf("%d people are not invited, want 1", notInvited)
	}
}

func TestRun_GivenTheAuthEmulatorFails_ThenExit1(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) }))
	defer server.Close()
	here := strings.TrimPrefix(server.URL, "http://")
	var stderr strings.Builder
	code := run([]string{"-project", "demo-medi"}, env(map[string]string{"FIRESTORE_EMULATOR_HOST": here, "FIREBASE_AUTH_EMULATOR_HOST": here}), &strings.Builder{}, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "owner@example.com") {
		t.Errorf("exit %d, %q", code, stderr.String())
	}
}
