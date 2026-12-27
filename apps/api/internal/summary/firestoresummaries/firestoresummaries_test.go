package firestoresummaries_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"medi/internal/firestorerest"
	"medi/internal/summary"
	"medi/internal/summary/firestoresummaries"
	"medi/internal/summary/summarytest"
)

const prefix = "/v1/projects/demo-medi/databases/(default)/documents/summaries/"

// fakeFirestore answers the document GET and PATCH calls the adapter makes, keeping each
// document's fields as sent.
type fakeFirestore struct {
	mu      sync.Mutex
	docs    map[string]json.RawMessage // document ID: fields
	status  int                        // when set, every call answers it
	answer  string                     // when set, every GET answers it
	patches int
}

func newFake(t *testing.T) (*fakeFirestore, *firestoresummaries.Store) {
	t.Helper()
	f := &fakeFirestore{docs: map[string]json.RawMessage{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return f, firestoresummaries.New(client)
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	path, err := url.PathUnescape(r.URL.EscapedPath())
	if err != nil || !strings.HasPrefix(path, prefix) || strings.Contains(path[len(prefix):], "/") {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	id := path[len(prefix):]
	switch r.Method {
	case http.MethodGet:
		if f.answer != "" {
			_, _ = io.WriteString(w, f.answer)
			return
		}
		fields, ok := f.docs[id]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"name": id, "fields": fields})
	case http.MethodPatch:
		if r.URL.RawQuery != "" {
			w.WriteHeader(http.StatusBadRequest) // a mask would keep old fields
			return
		}
		var body struct {
			Fields json.RawMessage `json:"fields"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.docs[id] = body.Fields
		f.patches++
		_, _ = io.WriteString(w, `{}`)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func TestStoreContract_FirestoreAdapterOnAFake(t *testing.T) {
	summarytest.StoreContract(t, func(t *testing.T) summary.Store {
		_, store := newFake(t)
		return store
	})
}

func TestPut_GivenASummary_ThenOneDocumentWithItsFourFields(t *testing.T) {
	f, store := newFake(t)
	st := summary.Stored{ShareKey: "sk1-a", InputHash: "sha256:x", MadeAt: summarytest.ContractNow,
		Conditions: summary.Conditions{Summary: "Calm.", Ride: []summary.Suggestion{}, Avoid: []summary.Suggestion{}, Watch: []string{}, Gaps: []string{}}}
	if err := store.Put(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	var fields map[string]map[string]string
	if err := json.Unmarshal(f.docs["sk1-a"], &fields); err != nil {
		t.Fatal(err)
	}
	if fields["inputHash"]["stringValue"] != "sha256:x" || fields["madeAt"]["timestampValue"] != "2026-12-27T13:00:00Z" ||
		!strings.Contains(fields["summary"]["stringValue"], `"summary":"Calm."`) || fields["forecast"]["stringValue"] == "" {
		t.Errorf("fields = %v", fields)
	}
}

func TestGet_GivenFirestoreFails_ThenAnError(t *testing.T) {
	f, store := newFake(t)
	f.status = http.StatusServiceUnavailable
	if _, _, err := store.Get(context.Background(), "sk1-a"); err == nil {
		t.Error("Get err = nil")
	}
	if err := store.Put(context.Background(), summary.Stored{ShareKey: "sk1-a"}); err == nil {
		t.Error("Put err = nil")
	}
}

func TestGet_GivenABadDocument_ThenAnError(t *testing.T) {
	ok := `"inputHash":{"stringValue":"h"},"madeAt":{"timestampValue":"2026-12-27T13:00:00Z"},"forecast":{"stringValue":"{}"}`
	for name, answer := range map[string]string{
		"not JSON":        `nope`,
		"no summary":      `{"fields":{` + ok + `}}`,
		"summary not set": `{"fields":{"summary":{"stringValue":"[1]"},` + ok + `}}`,
		"unknown field":   `{"fields":{"summary":{"stringValue":"{\"extra\":1}"},` + ok + `}}`,
		"bad madeAt":      `{"fields":{"summary":{"stringValue":"{}"},"inputHash":{"stringValue":"h"},"madeAt":{"timestampValue":"today"},"forecast":{"stringValue":"{}"}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			f, store := newFake(t)
			f.answer = answer
			if _, found, err := store.Get(context.Background(), "sk1-a"); err == nil || found {
				t.Errorf("Get = found %v, %v; want an error", found, err)
			}
		})
	}
}

func TestGetPut_GivenAKeyThatIsNotADocumentID_ThenErrBadKeyWithoutACall(t *testing.T) {
	f, store := newFake(t)
	f.status = http.StatusTeapot // any call would fail differently
	for _, key := range []string{"", "a/b", "..", "__x__"} {
		if _, _, err := store.Get(context.Background(), key); !errors.Is(err, firestoresummaries.ErrBadKey) {
			t.Errorf("Get(%q) err = %v", key, err)
		}
		if err := store.Put(context.Background(), summary.Stored{ShareKey: key}); !errors.Is(err, firestoresummaries.ErrBadKey) {
			t.Errorf("Put(%q) err = %v", key, err)
		}
	}
}
