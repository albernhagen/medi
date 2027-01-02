package firestorechartmodels_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"medi/internal/chartmodels"
	"medi/internal/chartmodels/firestorechartmodels"
	"medi/internal/firestorerest"
)

const documents = "/v1/projects/demo-medi/databases/(default)/documents/"

// fakeFirestore reads one document and writes the fields an update mask names, as Firestore does. Without a
// mask a write replaces the whole document.
type fakeFirestore struct {
	mu     sync.Mutex
	docs   map[string]map[string]json.RawMessage // path under documents: fields
	status int                                   // when set, every call answers it
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, documents)
	switch r.Method {
	case http.MethodGet:
		doc, ok := f.docs[path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		read := map[string]json.RawMessage{}
		for _, field := range r.URL.Query()["mask.fieldPaths"] {
			if v, ok := doc[field]; ok {
				read[field] = v
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"name": path, "fields": read})
	case http.MethodPatch:
		var body struct{ Fields map[string]json.RawMessage }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mask, doc := r.URL.Query()["updateMask.fieldPaths"], f.docs[path]
		if doc == nil || mask == nil {
			doc = map[string]json.RawMessage{}
			f.docs[path] = doc
		}
		for field, v := range body.Fields {
			if mask == nil || slices.Contains(mask, field) {
				doc[field] = v
			}
		}
		_, _ = w.Write([]byte(`{}`))
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

func newStore(t *testing.T) (*fakeFirestore, *firestorechartmodels.Store) {
	t.Helper()
	f := &fakeFirestore{docs: map[string]map[string]json.RawMessage{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return f, firestorechartmodels.New(client)
}

// checkStore is what any store of the choices must do. The emulator test runs it too.
func checkStore(t *testing.T, store chartmodels.Store, me, other string) {
	t.Helper()
	ctx := t.Context()
	if got, err := store.Hidden(ctx, me); got != nil || err != nil {
		t.Errorf("a person who never chose: %v, %v, want nil", got, err)
	}
	for _, hidden := range [][]string{{"EcmwIfs", "GfsSeamless"}, {"NcepNbmConus"}, {}} {
		if err := store.SetHidden(ctx, me, hidden); err != nil {
			t.Fatal(err)
		}
		if got, err := store.Hidden(ctx, me); err != nil || got == nil || !slices.Equal(got, hidden) {
			t.Errorf("read %v, %v after saving %v", got, err, hidden)
		}
	}
	if got, err := store.Hidden(ctx, other); got != nil || err != nil {
		t.Errorf("another person's choice: %v, %v, want nil", got, err)
	}
}

func TestStore_GivenSaves_ThenTheLastOneIsReadAndNobodyElses(t *testing.T) {
	_, store := newStore(t)
	checkStore(t, store, "uid-1", "uid-2")
}

func TestSetHidden_GivenAPersonWithAreasAndDevices_ThenOnlyItsOwnFieldChanges(t *testing.T) {
	f, store := newStore(t)
	areas, devices := `{"timestampValue":"2026-12-26T09:00:00Z"}`, `{"timestampValue":"2026-12-31T09:00:00Z"}`
	f.docs["users/uid-1"] = map[string]json.RawMessage{"areasChangedAt": json.RawMessage(areas), "devicesChangedAt": json.RawMessage(devices)}
	if got, err := store.Hidden(t.Context(), "uid-1"); got != nil || err != nil {
		t.Errorf("a document without the field: %v, %v, want nil", got, err)
	}
	for _, hidden := range [][]string{{"EcmwIfs"}, {}} {
		if err := store.SetHidden(t.Context(), "uid-1", hidden); err != nil {
			t.Fatal(err)
		}
		doc := f.docs["users/uid-1"]
		if len(doc) != 3 || string(doc["areasChangedAt"]) != areas || string(doc["devicesChangedAt"]) != devices {
			t.Errorf("the document after saving %v: %s", hidden, doc)
		}
	}
}

func TestHidden_GivenAFieldOfAnotherKind_ThenAnErrorAndNotEveryModel(t *testing.T) {
	f, store := newStore(t)
	for _, stored := range []string{`{"stringValue":"EcmwIfs"}`, `{"arrayValue":{"values":[{"integerValue":"1"}]}}`, `"EcmwIfs"`} {
		f.docs["users/uid-1"] = map[string]json.RawMessage{"hiddenModels": json.RawMessage(stored)}
		if got, err := store.Hidden(t.Context(), "uid-1"); err == nil {
			t.Errorf("%s: read %v, want an error", stored, got)
		}
	}
}

func TestStore_GivenFirestoreFails_ThenAnErrorThatNamesNobody(t *testing.T) {
	f, store := newStore(t)
	f.status = http.StatusForbidden
	_, readErr := store.Hidden(t.Context(), "uid-1")
	for name, err := range map[string]error{"Hidden": readErr, "SetHidden": store.SetHidden(t.Context(), "uid-1", nil)} {
		var status *firestorerest.StatusError
		if !errors.As(err, &status) || status.Status != http.StatusForbidden || strings.Contains(err.Error(), "uid-1") {
			t.Errorf("%s: %v, want a 403 StatusError", name, err)
		}
	}
}

func TestStore_GivenAnIDThatNamesAnotherDocument_ThenRefused(t *testing.T) {
	_, store := newStore(t)
	for _, uid := range []string{"", "uid-1/areas/a", ".."} {
		if _, err := store.Hidden(t.Context(), uid); !errors.Is(err, chartmodels.ErrInvalidUser) {
			t.Errorf("Hidden(%q): %v", uid, err)
		}
		if err := store.SetHidden(t.Context(), uid, nil); !errors.Is(err, chartmodels.ErrInvalidUser) {
			t.Errorf("SetHidden(%q): %v", uid, err)
		}
	}
}
