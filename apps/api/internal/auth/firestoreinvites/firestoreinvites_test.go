package firestoreinvites_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/auth"
	"medi/internal/auth/firestoreinvites"
)

// fakeFirestore is an in-memory stand-in for the Firestore REST API's invites documents.
type fakeFirestore struct {
	mu       sync.Mutex
	docs     map[string]string // document ID: email
	status   int               // when set, every call answers it
	lastAuth string
	requests []string
}

func newFake(t *testing.T) (*fakeFirestore, *firestoreinvites.Store) {
	t.Helper()
	f := &fakeFirestore{docs: map[string]string{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	store, err := firestoreinvites.New(firestoreinvites.Options{
		ProjectID:    "demo-medi",
		EmulatorHost: strings.TrimPrefix(server.URL, "http://"),
		Now:          func() time.Time { return time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatal(err)
	}
	return f, store
}

const prefix = "/v1/projects/demo-medi/databases/(default)/documents/invites"

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastAuth = r.Header.Get("Authorization")
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	path := r.URL.Path
	if path == prefix && r.Method == http.MethodGet {
		var docs []map[string]any
		for _, email := range f.docs {
			docs = append(docs, map[string]any{"fields": map[string]any{"email": map[string]string{"stringValue": email}}})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"documents": docs})
		return
	}
	id, ok := strings.CutPrefix(path, prefix+"/")
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	switch r.Method {
	case http.MethodGet:
		if _, ok := f.docs[id]; !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, `{}`)
	case http.MethodPatch:
		var body struct {
			Fields struct {
				Email struct {
					StringValue string `json:"stringValue"`
				} `json:"email"`
			} `json:"fields"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.docs[id] = body.Fields.Email.StringValue
		_, _ = io.WriteString(w, `{}`)
	case http.MethodDelete:
		delete(f.docs, id)
		_, _ = io.WriteString(w, `{}`)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func TestStore_GivenAddThenRemove_ThenIsInvitedFollows(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	if ok, err := store.IsInvited(ctx, "friend@example.com"); err != nil || ok {
		t.Fatalf("before add: ok = %v, err = %v", ok, err)
	}
	if err := store.Add(ctx, " Friend@Example.com "); err != nil {
		t.Fatal(err)
	}
	if f.docs[auth.InviteID("friend@example.com")] != "friend@example.com" {
		t.Errorf("docs = %v, want the normalised email under its hash", f.docs)
	}
	if ok, err := store.IsInvited(ctx, "friend@example.com"); err != nil || !ok {
		t.Errorf("after add: ok = %v, err = %v", ok, err)
	}
	if emails, err := store.List(ctx); err != nil || len(emails) != 1 || emails[0] != "friend@example.com" {
		t.Errorf("list = %v, err = %v", emails, err)
	}
	if removed, err := store.Remove(ctx, "friend@example.com"); err != nil || !removed {
		t.Errorf("remove: removed = %v, err = %v", removed, err)
	}
	if ok, err := store.IsInvited(ctx, "friend@example.com"); err != nil || ok {
		t.Errorf("after remove: ok = %v, err = %v", ok, err)
	}
	if removed, err := store.Remove(ctx, "friend@example.com"); err != nil || removed {
		t.Errorf("remove again: removed = %v, err = %v", removed, err)
	}
	if f.lastAuth != "Bearer owner" {
		t.Errorf("Authorization = %q, want the emulator's admin token", f.lastAuth)
	}
}

func TestStore_GivenTheDocumentPath_ThenNoEmailInIt(t *testing.T) {
	f, store := newFake(t)
	_, _ = store.IsInvited(context.Background(), "friend@example.com")
	if len(f.requests) != 1 || strings.Contains(f.requests[0], "@") || !regexp.MustCompile(`/invites/[0-9a-f]{64}$`).MatchString(f.requests[0]) {
		t.Errorf("requests = %v", f.requests)
	}
}

func TestStore_GivenAnErrorAnswer_ThenErrorNotNotInvited(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusInternalServerError, http.StatusServiceUnavailable} {
		f, store := newFake(t)
		f.status = status
		if ok, err := store.IsInvited(context.Background(), "friend@example.com"); err == nil || ok {
			t.Errorf("status %d: ok = %v, err = %v, want an error", status, ok, err)
		}
	}
}

func TestStore_GivenFirestoreUnreachable_ThenErrorWithoutTheURL(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	host := strings.TrimPrefix(server.URL, "http://")
	server.Close()
	store, err := firestoreinvites.New(firestoreinvites.Options{ProjectID: "demo-medi", EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.IsInvited(context.Background(), "friend@example.com")
	if err == nil {
		t.Fatal("err = nil")
	}
	if strings.Contains(err.Error(), auth.InviteID("friend@example.com")) {
		t.Errorf("error %q holds the document ID", err)
	}
}

func TestNew_GivenNoProjectOrNoTokens_ThenFails(t *testing.T) {
	if _, err := firestoreinvites.New(firestoreinvites.Options{EmulatorHost: "localhost:8081"}); err == nil {
		t.Error("no project: err = nil")
	}
	if _, err := firestoreinvites.New(firestoreinvites.Options{ProjectID: "medi-prod"}); err == nil {
		t.Error("no tokens outside the emulator: err = nil")
	}
	if _, err := firestoreinvites.New(firestoreinvites.Options{ProjectID: "a/b", EmulatorHost: "localhost:8081"}); err == nil {
		t.Error("project with a slash: err = nil")
	}
}

func TestStore_GivenGoogleMode_ThenSendsTheTokenAndUserProject(t *testing.T) {
	var gotAuth, gotProject, gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotProject, gotPath = r.Header.Get("Authorization"), r.Header.Get("X-Goog-User-Project"), r.URL.Path
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	store, err := firestoreinvites.New(firestoreinvites.Options{
		ProjectID: "medi-prod", Tokens: firestoreinvites.StaticToken("tok"), UserProject: "medi-prod", BaseURL: server.URL + "/v1/",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.IsInvited(context.Background(), "friend@example.com"); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer tok" || gotProject != "medi-prod" || !strings.HasPrefix(gotPath, "/v1/projects/medi-prod/databases/(default)/documents/invites/") {
		t.Errorf("auth = %q, project = %q, path = %q", gotAuth, gotProject, gotPath)
	}
}

func TestMetadataTokens_GivenAToken_ThenReusesItUntilAMinuteBeforeExpiry(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Metadata-Flavor") != "Google" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = io.WriteString(w, `{"access_token":"tok","expires_in":3600,"token_type":"Bearer"}`)
	}))
	defer server.Close()
	clock := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	tokens := firestoreinvites.NewMetadataTokens(nil, server.URL, func() time.Time { return clock })
	for range 2 {
		if tok, err := tokens.Token(context.Background()); err != nil || tok != "tok" {
			t.Fatalf("tok = %q, err = %v", tok, err)
		}
	}
	if calls != 1 {
		t.Errorf("calls = %d, want 1", calls)
	}
	clock = clock.Add(59 * time.Minute)
	if _, err := tokens.Token(context.Background()); err != nil || calls != 2 {
		t.Errorf("near expiry: calls = %d, err = %v, want a new fetch", calls, err)
	}
}

func TestMetadataTokens_GivenAnError_ThenError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	if _, err := firestoreinvites.NewMetadataTokens(nil, server.URL, nil).Token(context.Background()); err == nil {
		t.Error("err = nil")
	}
}

// The repo's firestore.rules must refuse every client read and write: only the API, with a
// service account that rules don't apply to, touches the database.
func TestFirestoreRules_GivenTheRepoRules_ThenEveryClientReadAndWriteIsDenied(t *testing.T) {
	raw, err := os.ReadFile("../../../../../firestore.rules")
	if err != nil {
		t.Fatal(err)
	}
	var allows []string
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "allow ") {
			allows = append(allows, line)
		}
	}
	if len(allows) != 1 || allows[0] != "allow read, write: if false;" {
		t.Errorf("allow lines = %q, want only `allow read, write: if false;`", allows)
	}
	if !strings.Contains(string(raw), "match /{document=**}") {
		t.Error("the deny rule does not cover every document")
	}
}
