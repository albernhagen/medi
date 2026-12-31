package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"medi/internal/areas"
	"medi/internal/areas/areastest"
	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avcanlog"
	"medi/internal/avalanchelog/memorylog"
	"medi/internal/mockseason"
	"medi/internal/providers/avcan"
)

type invited struct{ emails []string }

func (i *invited) Add(_ context.Context, email string) error {
	if !slices.Contains(i.emails, email) {
		i.emails = append(i.emails, email)
	}
	return nil
}

func env(firestore, auth string) func(string) string {
	return func(name string) string {
		return map[string]string{"FIRESTORE_EMULATOR_HOST": firestore, "FIREBASE_AUTH_EMULATOR_HOST": auth}[name]
	}
}

func TestGivenARealProjectOrARemoteEmulator_ThenItRefusesAndChangesNothing(t *testing.T) {
	const local = "127.0.0.1:8081"
	for name, c := range map[string]struct{ project, firestore, auth string }{
		"real project":          {"medi-prod", local, local},
		"no project":            {"", local, local},
		"demo in the middle":    {"my-demo-medi", local, local},
		"path in the project":   {"demo-medi/x", local, local},
		"remote Firestore":      {"demo-medi", "firestore.googleapis.com:443", local},
		"remote Auth":           {"demo-medi", local, "10.0.0.5:9099"},
		"no Firestore emulator": {"demo-medi", "", local},
		"no Auth emulator":      {"demo-medi", local, ""},
		"a name like localhost": {"demo-medi", "localhost.example.org:8081", local},
		"a path in the address": {"demo-medi", local, "127.0.0.1:9099/x"},
		"a user in the address": {"demo-medi", "127.0.0.1:1@evil.example:8081", local},
	} {
		t.Run(name, func(t *testing.T) {
			var stderr bytes.Buffer
			code := run([]string{"-project", c.project}, env(c.firestore, c.auth), io.Discard, &stderr, func(target) (stores, error) {
				t.Error("it opened the stores")
				return stores{}, nil
			})
			if code != 2 || !strings.Contains(stderr.String(), "Nothing was changed") {
				t.Errorf("exit code %d, %s", code, stderr.String())
			}
		})
	}
	for _, address := range []string{"localhost:8081", "[::1]:8081", "firebase-emulators:8081"} {
		if !localAddress(address) {
			t.Errorf("%s was refused", address)
		}
	}
}

func TestGivenTwoRuns_ThenThePeopleAreThereOnce(t *testing.T) {
	list, saved := &invited{}, areastest.NewStore()
	var accounts []string
	histories := 0
	open := func(got target) (stores, error) {
		if got != (target{"demo-medi", "127.0.0.1:8081", "127.0.0.1:9099"}) {
			t.Errorf("target %+v", got)
		}
		return stores{invites: list, areas: saved, signIn: func(_ context.Context, email string) (string, error) {
			accounts = append(accounts, email)
			return "uid-" + strings.Split(email, "@")[0], nil
		}, history: func(context.Context, time.Time) error {
			histories++
			return nil
		}}, nil
	}
	for range 2 {
		var stderr bytes.Buffer
		if code := run([]string{"-project", "demo-medi"}, env("127.0.0.1:8081", "127.0.0.1:9099"), io.Discard, &stderr, open); code != 0 {
			t.Fatalf("exit code %d: %s", code, stderr.String())
		}
	}
	if want := []string{"owner@example.com", "friend1@example.com", "friend2@example.com"}; !slices.Equal(list.emails, want) {
		t.Errorf("invited %v, want %v", list.emails, want)
	}
	if histories != 2 {
		t.Errorf("the history was stored %d times in 2 runs", histories)
	}
	if !slices.Contains(accounts, "stranger@example.com") {
		t.Error("the stranger has no account")
	}
	got, err := saved.List(t.Context(), "uid-friend1")
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(got, func(a, b areas.Area) int { return a.CreatedAt.Compare(b.CreatedAt) })
	var names []string
	for _, a := range got {
		names = append(names, a.Name)
	}
	if want := []string{"Red Mountain Pass", "Berthoud Pass", "Snoqualmie Pass", "Rogers Pass"}; !slices.Equal(names, want) {
		t.Errorf("friend1's areas %v, want %v", names, want)
	}
	if none, _ := saved.List(t.Context(), "uid-friend2"); len(none) != 0 {
		t.Errorf("friend2 has %d areas, want none", len(none))
	}
}

// noNetwork is Avalanche Canada's site out of reach. asked counts the requests.
type noNetwork struct{ asked int }

func (n *noNetwork) GetSubmissions(string, string) (avcan.SubmissionList, error) {
	n.asked++
	return avcan.SubmissionList{}, errors.New("no network")
}

func TestGivenAvalancheReportsAreAsked_ThenTheStoreServesThemWithoutTheSite(t *testing.T) {
	log := memorylog.New()
	open := func(target) (stores, error) {
		return stores{invites: &invited{}, areas: areastest.NewStore(), avalanches: log, signIn: func(_ context.Context, email string) (string, error) {
			return "uid-" + strings.Split(email, "@")[0], nil
		}, history: func(context.Context, time.Time) error { return nil }}, nil
	}
	site := &noNetwork{}
	near := func(days int, after time.Duration) avalanchelog.Found {
		t.Helper()
		now := func() time.Time { return time.Now().Add(after) }
		found, err := avalanchelog.NewService(log, []avalanchelog.Source{avcanlog.New(site, now)},
			avalanchelog.Options{Now: now, Logger: slog.New(slog.DiscardHandler)}).Near(t.Context(), 51.3014, -117.52, days, avalanchelog.Access{})
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	seedWith := func(args ...string) {
		t.Helper()
		var stderr bytes.Buffer
		if code := run(append([]string{"-project", "demo-medi"}, args...), env("127.0.0.1:8081", "127.0.0.1:9099"), io.Discard, &stderr, open); code != 0 {
			t.Fatalf("exit code %d: %s", code, stderr.String())
		}
	}

	seedWith()
	if state, _ := log.State(t.Context(), avalanchelog.AvalancheCanada); !state.CollectedAt.IsZero() {
		t.Fatal("reports were stored without the flag")
	}
	for range 2 {
		seedWith("-avalanche-reports")
		for days, want := range map[int]int{7: 2, 30: 4} {
			if found := near(days, 0); len(found.Reports) != want || found.Credits[0].Status != avalanchelog.StatusOK || site.asked != 0 {
				t.Errorf("%d days: %d reports, credit %+v, %d requests; want %d, ok and none", days, len(found.Reports), found.Credits[0], site.asked, want)
			}
		}
	}
	if found := near(30, 31*time.Minute); len(found.Reports) != 4 || found.Credits[0].Status != avalanchelog.StatusStale || site.asked != 1 {
		t.Errorf("31 minutes later: %d reports, credit %+v, %d requests; want 4, stale and one", len(found.Reports), found.Credits[0], site.asked)
	}
}

// The history is found by the area's point, so the two lists must agree.
func TestEveryAreaWithAHistoryIsASavedArea(t *testing.T) {
	for _, a := range mockseason.Areas {
		if !slices.ContainsFunc(people, func(p person) bool {
			return slices.ContainsFunc(p.areas, func(saved areas.Area) bool {
				return saved.Name == a.Name && saved.Latitude == a.Latitude && saved.Longitude == a.Longitude
			})
		}) {
			t.Errorf("no test account has %s saved at %v, %v", a.Name, a.Latitude, a.Longitude)
		}
	}
}

func TestGivenTheHistoryFails_ThenTheRunFails(t *testing.T) {
	open := func(target) (stores, error) {
		return stores{invites: &invited{}, areas: areastest.NewStore(), signIn: func(_ context.Context, email string) (string, error) { return email, nil },
			history: func(context.Context, time.Time) error { return errors.New("firestore answered 503") }}, nil
	}
	var stderr bytes.Buffer
	code := run([]string{"-project", "demo-medi"}, env("127.0.0.1:8081", "127.0.0.1:9099"), io.Discard, &stderr, open)
	if code != 1 || !strings.Contains(stderr.String(), "firestore answered 503") {
		t.Errorf("exit code %d: %s", code, stderr.String())
	}
}

func TestSignInSendsTheSignInPagesAccount(t *testing.T) {
	var account struct{ Sub, Email string }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ PostBody string }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		form, err := url.ParseQuery(body.PostBody)
		if err != nil || form.Get("providerId") != "google.com" || json.Unmarshal([]byte(form.Get("id_token")), &account) != nil {
			t.Errorf("post body %q", body.PostBody)
		}
		if r.URL.Path != "/identitytoolkit.googleapis.com/v1/accounts:signInWithIdp" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, `{"localId":"abc"}`)
	}))
	defer server.Close()
	id, err := signIn(t.Context(), strings.TrimPrefix(server.URL, "http://"), "friend1@example.com")
	if err != nil || id != "abc" {
		t.Fatalf("%q, %v", id, err)
	}
	// The first 28 characters of the email's SHA-256, as fakeGoogleSubject in apps/web/lib/auth-client.ts makes them.
	if account.Email != "friend1@example.com" || account.Sub != "3c9f2199a8c6b59c5bc26565f212" {
		t.Errorf("account %+v", account)
	}
}
