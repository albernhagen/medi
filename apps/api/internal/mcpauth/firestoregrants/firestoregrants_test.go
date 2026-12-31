package firestoregrants_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/mcpauth"
	"medi/internal/mcpauth/firestoregrants"
	"medi/internal/mcpauth/mcpauthtest"
)

const root = "projects/demo-medi/databases/(default)/documents"

// fakeFirestore is an in-memory stand-in for the parts of Firestore's REST API the adapter uses. A commit
// fails with 409 when a document its transaction read was deleted since, as Firestore's does.
type fakeFirestore struct {
	mu     sync.Mutex
	docs   map[string]json.RawMessage // resource name: fields
	txs    map[string][]string        // transaction: names it found
	nextTx int
	status int // when set, every call answers it
}

func newFake(t *testing.T) (*fakeFirestore, *firestoregrants.Store) {
	t.Helper()
	f := &fakeFirestore{docs: map[string]json.RawMessage{}, txs: map[string][]string{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return f, firestoregrants.New(client)
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var body struct {
		Fields      json.RawMessage `json:"fields"`
		Transaction string          `json:"transaction"`
		Documents   []string        `json:"documents"`
		Writes      []struct {
			Delete string `json:"delete"`
		} `json:"writes"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	path := strings.TrimPrefix(r.URL.Path, "/v1/")
	status, answer := http.StatusOK, any(map[string]any{})
	switch {
	case f.status != 0:
		status = f.status
	case r.Method == http.MethodPatch && r.URL.Query().Get("currentDocument.exists") == "false":
		if _, exists := f.docs[path]; exists {
			status = http.StatusConflict
			break
		}
		f.docs[path] = body.Fields
	case path == root+":beginTransaction":
		f.nextTx++
		id := fmt.Sprint("tx", f.nextTx)
		f.txs[id] = nil
		answer = map[string]string{"transaction": id}
	case path == root+":batchGet":
		entries := []any{}
		for _, name := range body.Documents {
			fields, ok := f.docs[name]
			if !ok {
				entries = append(entries, map[string]any{"missing": name})
				continue
			}
			if body.Transaction != "" {
				f.txs[body.Transaction] = append(f.txs[body.Transaction], name)
			}
			entries = append(entries, map[string]any{"found": map[string]any{"name": name, "fields": fields}})
		}
		answer = entries
	case path == root+":commit":
		for _, name := range f.txs[body.Transaction] {
			if _, ok := f.docs[name]; !ok {
				status = http.StatusConflict
			}
		}
		if status == http.StatusOK {
			for _, write := range body.Writes {
				delete(f.docs, write.Delete)
			}
		}
	case path == root+":rollback":
	default:
		status = http.StatusBadRequest
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(answer)
}

func tokens(prefix string) func() string {
	n := 0
	return func() string {
		n++
		return fmt.Sprint(prefix, n)
	}
}

func TestStore_GivenTheContract_ThenItHolds(t *testing.T) {
	_, store := newFake(t)
	mcpauthtest.RunStoreContract(t, store, tokens("token-"))
}

func TestFakeStore_GivenTheContract_ThenItHolds(t *testing.T) {
	mcpauthtest.RunStoreContract(t, mcpauthtest.NewStore(), tokens("token-"))
}

func TestCreate_GivenAGrant_ThenTheDocumentHasTheHashAndATimestampButNoToken(t *testing.T) {
	f, store := newFake(t)
	id := mcpauth.GrantID(mcpauth.KindAccess, "the-token")
	err := store.Create(context.Background(), id, mcpauth.Grant{
		UserID: "uid-1", Email: "friend@example.com", ClientID: "https://claude.ai/c", ExpiresAt: time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.docs) != 1 {
		t.Fatalf("%d documents", len(f.docs))
	}
	for path, fields := range f.docs {
		if path != root+"/mcpGrants/"+id || len(path) != len(root+"/mcpGrants/access-")+64 || strings.Contains(path+string(fields), "the-token") {
			t.Errorf("document %s = %s", path, fields)
		}
		want := `{"clientId":{"stringValue":"https://claude.ai/c"},"email":{"stringValue":"friend@example.com"},"expiresAt":{"timestampValue":"2026-12-31T09:00:00Z"},"userId":{"stringValue":"uid-1"}}`
		if string(fields) != want {
			t.Errorf("fields = %s, want %s", fields, want)
		}
	}
}

func TestStore_GivenFirestoreFailsOrADamagedGrant_ThenAnErrorThatNamesNothing(t *testing.T) {
	ctx := context.Background()
	f, store := newFake(t)
	id := mcpauth.GrantID(mcpauth.KindCode, "the-token")
	check := func(t *testing.T) {
		t.Helper()
		_, getErr := store.Get(ctx, id)
		_, takeErr := store.Take(ctx, id)
		for name, err := range map[string]error{"Get": getErr, "Take": takeErr} {
			if err == nil || errors.Is(err, mcpauth.ErrNotFound) || strings.Contains(err.Error(), id) || strings.Contains(err.Error(), "friend") {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
	f.docs[root+"/mcpGrants/"+id] = json.RawMessage(`{"email":{"stringValue":"friend@example.com"}}`)
	check(t)
	f.status = http.StatusInternalServerError
	check(t)
	if err := store.Create(ctx, id, mcpauth.Grant{}); err == nil {
		t.Error("Create: no error")
	}
}
