package firestoredevices_test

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
	"medi/internal/push"
	"medi/internal/push/firestoredevices"
	"medi/internal/push/pushtest"
)

const root = "projects/demo-medi/databases/(default)/documents/"

type fieldMap = map[string]json.RawMessage

// fakeFirestore is an in-memory stand-in for the parts of Firestore's REST API the adapter uses. A commit
// fails with 409 when a document its transaction read has been written since, as Firestore's does.
type fakeFirestore struct {
	mu       sync.Mutex
	docs     map[string]fieldMap       // resource name: fields
	versions map[string]int            // resource name: writes so far
	txs      map[string]map[string]int // transaction: name read: version seen
	nextTx   int
	status   int // when set, every call answers it
}

func newFake(t *testing.T) (*fakeFirestore, *firestoredevices.Store) {
	t.Helper()
	f := &fakeFirestore{docs: map[string]fieldMap{}, versions: map[string]int{}, txs: map[string]map[string]int{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return f, firestoredevices.New(client)
}

type requestBody struct {
	Fields          fieldMap `json:"fields"`
	Transaction     string   `json:"transaction"`
	Documents       []string `json:"documents"`
	StructuredQuery struct {
		From []struct {
			CollectionID string `json:"collectionId"`
		} `json:"from"`
		Limit int `json:"limit"`
	} `json:"structuredQuery"`
	Writes []struct {
		Update struct {
			Name   string   `json:"name"`
			Fields fieldMap `json:"fields"`
		} `json:"update"`
		UpdateMask *struct {
			FieldPaths []string `json:"fieldPaths"`
		} `json:"updateMask"`
	} `json:"writes"`
}

func (f *fakeFirestore) write(name string, fields fieldMap, mask []string) {
	if mask != nil {
		merged := fieldMap{}
		for k, v := range f.docs[name] {
			merged[k] = v
		}
		for _, k := range mask {
			merged[k] = fields[k]
		}
		fields = merged
	}
	f.docs[name] = fields
	f.versions[name]++
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	var body requestBody
	_ = json.NewDecoder(r.Body).Decode(&body)
	answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	path := strings.TrimPrefix(r.URL.Path, "/v1/")
	name, action, isAction := strings.Cut(path, ":")
	_, exists := f.docs[path]
	mustExist := r.URL.Query().Get("currentDocument.exists") == "true"
	switch {
	case isAction:
		f.action(w, name, action, body)
	case r.Method == http.MethodGet && strings.Count(strings.TrimPrefix(path, root), "/")%2 == 0: // a collection
		docs := []any{}
		for n, fields := range f.docs {
			if strings.HasPrefix(n, path+"/") {
				docs = append(docs, map[string]any{"name": n, "fields": fields})
			}
		}
		answer(map[string]any{"documents": docs})
	case !exists:
		w.WriteHeader(http.StatusNotFound)
	case r.Method == http.MethodGet:
		answer(map[string]any{"name": path, "fields": f.docs[path]})
	case r.Method == http.MethodPatch && mustExist:
		f.write(path, body.Fields, r.URL.Query()["updateMask.fieldPaths"])
		answer(map[string]any{})
	case r.Method == http.MethodDelete && mustExist:
		delete(f.docs, path)
		f.versions[path]++
		answer(map[string]any{})
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

func (f *fakeFirestore) action(w http.ResponseWriter, name, action string, body requestBody) {
	reads, ok := f.txs[body.Transaction]
	if !ok && action != "beginTransaction" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	var answer any = map[string]any{}
	switch action {
	case "beginTransaction":
		f.nextTx++
		id := fmt.Sprint("tx", f.nextTx)
		f.txs[id] = map[string]int{}
		answer = map[string]string{"transaction": id}
	case "batchGet":
		entries := []any{}
		for _, n := range body.Documents {
			reads[n] = f.versions[n]
			if fields, ok := f.docs[n]; ok {
				entries = append(entries, map[string]any{"found": map[string]any{"name": n, "fields": fields}})
			} else {
				entries = append(entries, map[string]any{"missing": n})
			}
		}
		answer = entries
	case "runQuery":
		entries := []any{}
		for n := range f.docs {
			if strings.HasPrefix(n, name+"/"+body.StructuredQuery.From[0].CollectionID+"/") && len(entries) < body.StructuredQuery.Limit {
				entries = append(entries, map[string]any{"document": map[string]any{"name": n}})
			}
		}
		answer = append(entries, map[string]any{"readTime": "2026-12-31T09:00:00Z"})
	case "commit":
		delete(f.txs, body.Transaction)
		for n, seen := range reads {
			if f.versions[n] != seen {
				w.WriteHeader(http.StatusConflict)
				return
			}
		}
		for _, wr := range body.Writes {
			var mask []string
			if wr.UpdateMask != nil {
				mask = wr.UpdateMask.FieldPaths
			}
			f.write(wr.Update.Name, wr.Update.Fields, mask)
		}
	case "rollback":
		delete(f.txs, body.Transaction)
	}
	_ = json.NewEncoder(w).Encode(answer)
}

// users returns a function that gives a new user ID each time.
func users(prefix string) func() string {
	n := 0
	return func() string { n++; return fmt.Sprintf("%s-%d", prefix, n) }
}

func TestStore_GivenTheContract_ThenItHolds(t *testing.T) {
	_, store := newFake(t)
	pushtest.RunStoreContract(t, store, users("uid"))
}

func TestFakeStore_GivenTheContract_ThenItHolds(t *testing.T) {
	pushtest.RunStoreContract(t, pushtest.NewStore(), users("uid"))
}

var phone = push.Device{ID: push.DeviceID("https://fcm.googleapis.com/fcm/send/secret-path"), Label: "iPhone",
	CreatedAt:    time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC),
	Subscription: push.Subscription{Endpoint: "https://fcm.googleapis.com/fcm/send/secret-path", P256DH: "key", Auth: "secret"}}

func TestSave_GivenAPersonWithAreas_ThenTheirDocumentKeepsItsOtherFields(t *testing.T) {
	f, store := newFake(t)
	f.docs[root+"users/uid-1"] = fieldMap{"areasChangedAt": json.RawMessage(`{"timestampValue":"2026-12-26T09:00:00Z"}`), "units": json.RawMessage(`{"stringValue":"metric"}`)}
	if _, err := store.Save(context.Background(), "uid-1", phone, 10); err != nil {
		t.Fatal(err)
	}
	user := f.docs[root+"users/uid-1"]
	if user["areasChangedAt"] == nil || user["devicesChangedAt"] == nil || string(user["units"]) != `{"stringValue":"metric"}` {
		t.Errorf("user document = %v", user)
	}
	if f.docs[root+"users/uid-1/devices/"+phone.ID] == nil {
		t.Errorf("no device document at users/uid-1/devices/{hash}: %v", f.docs)
	}
}

func TestStore_GivenFirestoreFails_ThenAnErrorThatNamesNobodyAndNoDevice(t *testing.T) {
	f, store := newFake(t)
	f.status = http.StatusForbidden
	ctx := context.Background()
	_, listErr := store.List(ctx, "uid-1")
	_, getErr := store.Get(ctx, "uid-1", phone.ID)
	_, saveErr := store.Save(ctx, "uid-1", phone, 10)
	for name, err := range map[string]error{
		"List": listErr, "Get": getErr, "Save": saveErr,
		"Delete":      store.Delete(ctx, "uid-1", phone.ID),
		"MarkSuccess": store.MarkSuccess(ctx, "uid-1", phone.ID, phone.CreatedAt),
		"CountSend":   store.CountSend(ctx, "uid-1", "2026-12-31", 200),
	} {
		var status *firestorerest.StatusError
		if !errors.As(err, &status) || status.Status != http.StatusForbidden {
			t.Errorf("%s: %v, want a 403 StatusError", name, err)
			continue
		}
		for _, secret := range []string{"uid-1", phone.ID, "secret", "googleapis"} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("%s error holds %q: %v", name, secret, err)
			}
		}
	}
}

func TestGet_GivenADocumentWithAFieldMissing_ThenAnError(t *testing.T) {
	f, store := newFake(t)
	f.docs[root+"users/uid-1/devices/"+phone.ID] = fieldMap{"label": json.RawMessage(`{"stringValue":"iPhone"}`)}
	if d, err := store.Get(context.Background(), "uid-1", phone.ID); err == nil {
		t.Errorf("Get = %+v, want an error", d)
	}
}
