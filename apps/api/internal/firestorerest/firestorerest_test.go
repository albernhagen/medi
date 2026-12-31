package firestorerest_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"medi/internal/firestorerest"
)

func TestNew_GivenBadOptions_ThenAnError(t *testing.T) {
	for name, opts := range map[string]firestorerest.Options{
		"no project":         {Tokens: firestorerest.StaticToken("t")},
		"project with slash": {ProjectID: "a/b", Tokens: firestorerest.StaticToken("t")},
		"no token source":    {ProjectID: "medi"},
	} {
		if _, err := firestorerest.New(opts); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestURLAndName_GivenSegments_ThenTheURLEscapesThem(t *testing.T) {
	c, err := firestorerest.New(firestorerest.Options{ProjectID: "medi", Tokens: firestorerest.StaticToken("t")})
	if err != nil {
		t.Fatal(err)
	}
	if got := c.URL("users", "a b?#", "areas"); got != "https://firestore.googleapis.com/v1/projects/medi/databases/(default)/documents/users/a%20b%3F%23/areas" {
		t.Errorf("URL = %s", got)
	}
	if got := c.Name("users", "u1"); got != "projects/medi/databases/(default)/documents/users/u1" {
		t.Errorf("Name = %s", got)
	}
}

func TestValidDocumentID(t *testing.T) {
	for id, want := range map[string]bool{
		"uid-1": true, "_a_": true, "é": true,
		"": false, ".": false, "..": false, "a/b": false, "__x__": false, "a\nb": false, "\xff": false,
		strings.Repeat("a", 1501): false,
	} {
		if got := firestorerest.ValidDocumentID(id); got != want {
			t.Errorf("ValidDocumentID(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestDo_GivenAnAnswer_ThenItSendsTheTokenAndCapsTheBody(t *testing.T) {
	var auth, userProject string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, userProject = r.Header.Get("Authorization"), r.Header.Get("X-Goog-User-Project")
		if r.URL.Path == "/big" {
			_, _ = w.Write([]byte(strings.Repeat("a", firestorerest.MaxBodyBytes+1)))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(server.Close)
	c, err := firestorerest.New(firestorerest.Options{ProjectID: "medi", Tokens: firestorerest.StaticToken("tok"), UserProject: "medi", BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	status, body, err := c.Do(context.Background(), http.MethodPost, server.URL+"/ok", map[string]string{"a": "b"})
	if err != nil || status != 200 || string(body) != "{}" {
		t.Errorf("got %d %s %v", status, body, err)
	}
	if auth != "Bearer tok" || userProject != "medi" {
		t.Errorf("headers: %q %q", auth, userProject)
	}
	if _, _, err := c.Do(context.Background(), http.MethodGet, server.URL+"/big", nil); !errors.Is(err, firestorerest.ErrTooLarge) {
		t.Error("an answer over the cap was read")
	}
}

func TestDo_GivenNoServer_ThenTheErrorHasNoURL(t *testing.T) {
	c, _ := firestorerest.New(firestorerest.Options{ProjectID: "medi", EmulatorHost: "127.0.0.1:1"})
	_, _, err := c.Do(context.Background(), http.MethodGet, c.URL("users", "secret-uid"), nil)
	if err == nil || strings.Contains(err.Error(), "secret-uid") {
		t.Errorf("err = %v", err)
	}
}

// transactionServer answers beginTransaction and counts commits and rollbacks; commit answers
// commitStatus.
func transactionServer(t *testing.T, commitStatus int) (*firestorerest.Client, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	var commits, rollbacks atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, ":beginTransaction"):
			_, _ = w.Write([]byte(`{"transaction":"dHg="}`))
		case strings.HasSuffix(r.URL.Path, ":commit"):
			commits.Add(1)
			w.WriteHeader(commitStatus)
		case strings.HasSuffix(r.URL.Path, ":rollback"):
			rollbacks.Add(1)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(server.Close)
	c, err := firestorerest.New(firestorerest.Options{ProjectID: "medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return c, &commits, &rollbacks
}

func TestRunInTransaction_GivenContentionEveryTime_ThenErrAbortedAfterTheCap(t *testing.T) {
	c, commits, _ := transactionServer(t, http.StatusConflict)
	err := c.RunInTransaction(context.Background(), func(tx firestorerest.Tx) ([]firestorerest.Write, error) {
		if tx.ID != "dHg=" {
			t.Errorf("tx = %q", tx.ID)
		}
		return nil, nil
	})
	if !errors.Is(err, firestorerest.ErrAborted) || commits.Load() != firestorerest.TransactionAttempts {
		t.Errorf("err = %v, commits = %d", err, commits.Load())
	}
}

func TestRunInTransaction_GivenTheRequestIsCancelledBeforeARetry_ThenItStops(t *testing.T) {
	c, commits, _ := transactionServer(t, http.StatusOK)
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	err := c.RunInTransaction(ctx, func(firestorerest.Tx) ([]firestorerest.Write, error) {
		calls++
		cancel()
		return nil, firestorerest.ErrContention
	})
	if !errors.Is(err, context.Canceled) || calls != 1 || commits.Load() != 0 {
		t.Errorf("err = %v, calls = %d, commits = %d", err, calls, commits.Load())
	}
}

func TestRunInTransaction_GivenFnFails_ThenRolledBackAndNoCommit(t *testing.T) {
	c, commits, rollbacks := transactionServer(t, http.StatusOK)
	boom := errors.New("boom")
	err := c.RunInTransaction(context.Background(), func(firestorerest.Tx) ([]firestorerest.Write, error) { return nil, boom })
	if !errors.Is(err, boom) || commits.Load() != 0 || rollbacks.Load() != 1 {
		t.Errorf("err = %v, commits = %d, rollbacks = %d", err, commits.Load(), rollbacks.Load())
	}
}

func TestRunInTransaction_GivenAReadMeetsContention_ThenTriedAgain(t *testing.T) {
	c, commits, _ := transactionServer(t, http.StatusOK)
	calls := 0
	err := c.RunInTransaction(context.Background(), func(firestorerest.Tx) ([]firestorerest.Write, error) {
		calls++
		if calls == 1 {
			return nil, firestorerest.ErrContention
		}
		return []firestorerest.Write{{"delete": "x"}}, nil
	})
	if err != nil || calls != 2 || commits.Load() != 1 {
		t.Errorf("err = %v, calls = %d, commits = %d", err, calls, commits.Load())
	}
}

func TestRunInTransaction_GivenACommitRefusedOtherwise_ThenAStatusError(t *testing.T) {
	c, commits, _ := transactionServer(t, http.StatusForbidden)
	err := c.RunInTransaction(context.Background(), func(firestorerest.Tx) ([]firestorerest.Write, error) { return nil, nil })
	var status *firestorerest.StatusError
	if !errors.As(err, &status) || status.Status != 403 || commits.Load() != 1 {
		t.Errorf("err = %v, commits = %d", err, commits.Load())
	}
}

func TestMetadataTokens_GivenAToken_ThenReusedUntilAMinuteBeforeExpiry(t *testing.T) {
	var fetches atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Metadata-Flavor") != "Google" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		fetches.Add(1)
		_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":120}`))
	}))
	t.Cleanup(server.Close)
	now := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	m := firestorerest.NewMetadataTokens(nil, server.URL, func() time.Time { return now })
	for range 2 {
		if tok, err := m.Token(context.Background()); err != nil || tok != "tok" {
			t.Fatalf("token = %q, %v", tok, err)
		}
	}
	now = now.Add(61 * time.Second)
	if _, err := m.Token(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fetches.Load() != 2 {
		t.Errorf("fetches = %d, want 2", fetches.Load())
	}
}
