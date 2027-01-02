package firestoremodelnotes_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/areas"
	"medi/internal/areas/firestoreareas"
	"medi/internal/firestorerest"
	"medi/internal/modelnotes"
	"medi/internal/modelnotes/firestoremodelnotes"
)

const root = "projects/demo-medi/databases/(default)/documents/"

type fieldMap = map[string]json.RawMessage

// fakeFirestore is an in-memory stand-in for the parts of Firestore's REST API the adapter and the areas' Delete
// use. A commit fails with 409 when a document its transaction read has been written since. It does not lock a
// queried collection, so only the area's document keeps two requests apart, as the adapter means it to.
type fakeFirestore struct {
	mu       sync.Mutex
	docs     map[string]fieldMap       // resource name: fields
	versions map[string]int            // resource name: writes so far
	txs      map[string]map[string]int // transaction: name read: version seen
	nextTx   int
	status   int    // when set, every call answers it
	query    string // when set, every query answers 200 with it
	// beforeCommit, when set, runs once before the next commit, as another request would.
	beforeCommit func()
}

func newFake(t *testing.T) (*fakeFirestore, *firestoremodelnotes.Store, *firestoreareas.Store) {
	t.Helper()
	f := &fakeFirestore{docs: map[string]fieldMap{}, versions: map[string]int{}, txs: map[string]map[string]int{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	for _, area := range []string{"users/uid-1/areas/a1", "users/uid-1/areas/a2", "users/uid-2/areas/b1"} {
		f.docs[root+area] = fieldMap{"name": json.RawMessage(`{"stringValue":"Mesa"}`)}
	}
	return f, firestoremodelnotes.New(client), firestoreareas.New(client)
}

// in lists the documents directly in a collection, as full names.
func (f *fakeFirestore) in(collection string) []map[string]any {
	docs := []map[string]any{}
	for name, fields := range f.docs {
		if id, ok := strings.CutPrefix(name, collection+"/"); ok && !strings.Contains(id, "/") {
			docs = append(docs, map[string]any{"name": name, "fields": fields})
		}
	}
	return docs
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/v1/")
	if change := f.beforeCommit; change != nil && strings.HasSuffix(path, ":commit") {
		f.beforeCommit = nil
		change()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	_, exists := f.docs[path]
	name, action, isAction := strings.Cut(path, ":")
	switch {
	case f.status != 0:
		w.WriteHeader(f.status)
	case isAction:
		f.action(w, r, name, action)
	case r.Method == http.MethodGet:
		answer(map[string]any{"documents": f.in(path)})
	case r.Method == http.MethodDelete && exists && r.URL.Query().Get("currentDocument.exists") == "true":
		delete(f.docs, path)
		f.versions[path]++
		answer(map[string]any{})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeFirestore) action(w http.ResponseWriter, r *http.Request, parent, action string) {
	var body struct {
		Transaction     string   `json:"transaction"`
		Documents       []string `json:"documents"`
		StructuredQuery struct {
			From []struct {
				CollectionID string `json:"collectionId"`
			} `json:"from"`
			Limit int `json:"limit"`
		} `json:"structuredQuery"`
		Writes []struct {
			Delete string `json:"delete"`
			Update struct {
				Name   string   `json:"name"`
				Fields fieldMap `json:"fields"`
			} `json:"update"`
			UpdateMask *struct {
				FieldPaths []string `json:"fieldPaths"`
			} `json:"updateMask"`
		} `json:"writes"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	if action == "beginTransaction" {
		f.nextTx++
		id := fmt.Sprint("tx", f.nextTx)
		f.txs[id] = map[string]int{}
		answer(map[string]string{"transaction": id})
		return
	}
	reads, ok := f.txs[body.Transaction]
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	switch action {
	case "batchGet":
		name := body.Documents[0]
		reads[name] = f.versions[name]
		if fields, ok := f.docs[name]; ok {
			answer([]any{map[string]any{"found": map[string]any{"name": name, "fields": fields}}})
		} else {
			answer([]any{map[string]any{"missing": name}})
		}
	case "runQuery":
		if f.query != "" {
			_, _ = w.Write([]byte(f.query))
			return
		}
		entries := []any{map[string]any{"readTime": "2026-12-29T18:00:00Z"}}
		for _, doc := range f.in(parent + "/" + body.StructuredQuery.From[0].CollectionID) {
			if len(entries) <= body.StructuredQuery.Limit {
				entries = append(entries, map[string]any{"document": map[string]any{"name": doc["name"]}})
			}
		}
		answer(entries)
	case "rollback":
		delete(f.txs, body.Transaction)
		answer(map[string]any{})
	case "commit":
		delete(f.txs, body.Transaction)
		for name, version := range reads {
			if f.versions[name] != version {
				w.WriteHeader(http.StatusConflict)
				return
			}
		}
		for _, wr := range body.Writes {
			name := wr.Update.Name
			if wr.Delete != "" {
				delete(f.docs, wr.Delete)
				f.versions[wr.Delete]++
				continue
			}
			fields := wr.Update.Fields
			if wr.UpdateMask != nil {
				merged := fieldMap{}
				for k, v := range f.docs[name] {
					merged[k] = v
				}
				for _, k := range wr.UpdateMask.FieldPaths {
					merged[k] = fields[k]
				}
				fields = merged
			}
			f.docs[name] = fields
			f.versions[name]++
		}
		answer(map[string]any{})
	}
}

func ecmwf(text string) modelnotes.Note {
	return modelnotes.Note{Model: "EcmwIfs", Date: "2026-12-29", Text: text, CreatedAt: time.Date(2026, 12, 29, 18, 0, 0, 0, time.UTC)}
}

func TestAddListDelete_GivenANote_ThenItIsStoredUnderTheAreaAndThenGone(t *testing.T) {
	f, notes, _ := newFake(t)
	ctx := context.Background()
	added, err := notes.Add(ctx, "uid-1", "a1", ecmwf("Ran <b>low</b>"), 100)
	if err != nil || added.ID == "" {
		t.Fatalf("add = %+v, %v", added, err)
	}
	if _, ok := f.docs[root+"users/uid-1/areas/a1/modelNotes/"+added.ID]; !ok {
		t.Errorf("no document for the note: %v", f.docs)
	}
	if area := f.docs[root+"users/uid-1/areas/a1"]; area["name"] == nil || area["notesChangedAt"] == nil {
		t.Errorf("the area's document = %v, want its name and notesChangedAt", area)
	}
	list, err := notes.List(ctx, "uid-1", "a1")
	if err != nil || len(list) != 1 || !reflect.DeepEqual(list[0], added) {
		t.Errorf("list = %+v, %v; want %+v", list, err, added)
	}
	if other, err := notes.List(ctx, "uid-1", "a2"); err != nil || len(other) != 0 {
		t.Errorf("another area's notes = %+v, %v", other, err)
	}
	// Another user's delete, and one through another area, find nothing.
	for _, path := range [][2]string{{"uid-2", "a1"}, {"uid-1", "a2"}} {
		if err := notes.Delete(ctx, path[0], path[1], added.ID); !errors.Is(err, modelnotes.ErrNoteNotFound) {
			t.Errorf("delete as %v: %v", path, err)
		}
	}
	if err := notes.Delete(ctx, "uid-1", "a1", added.ID); err != nil {
		t.Fatal(err)
	}
	if err := notes.Delete(ctx, "uid-1", "a1", added.ID); !errors.Is(err, modelnotes.ErrNoteNotFound) {
		t.Errorf("second delete: %v", err)
	}
	if list, err := notes.List(ctx, "uid-1", "a1"); err != nil || len(list) != 0 {
		t.Errorf("after the delete: %+v, %v", list, err)
	}
}

func TestAdd_GivenAnotherUsersOrAMissingArea_ThenErrAreaNotFoundAndNothingIsStored(t *testing.T) {
	f, notes, _ := newFake(t)
	before := len(f.docs)
	for _, area := range []string{"b1", "nope", "a/b", ""} {
		if _, err := notes.Add(context.Background(), "uid-1", area, ecmwf("x"), 100); !errors.Is(err, modelnotes.ErrAreaNotFound) {
			t.Errorf("%q: %v", area, err)
		}
	}
	if _, err := notes.Add(context.Background(), "a/b", "a1", ecmwf("x"), 100); !errors.Is(err, modelnotes.ErrInvalidUser) {
		t.Errorf("bad user: %v", err)
	}
	if len(f.docs) != before {
		t.Errorf("docs = %v", f.docs)
	}
}

func TestAdd_GivenManyAtOnce_ThenTheLimitHolds(t *testing.T) {
	_, notes, _ := newFake(t)
	ctx := context.Background()
	for range 97 {
		if _, err := notes.Add(ctx, "uid-1", "a1", ecmwf("x"), modelnotes.MaxNotes); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			_, err := notes.Add(ctx, "uid-1", "a1", ecmwf("racing"), modelnotes.MaxNotes)
			if err != nil && !errors.Is(err, modelnotes.ErrLimitReached) && !errors.Is(err, firestorerest.ErrAborted) {
				t.Errorf("err = %v", err)
			}
		})
	}
	wg.Wait()
	// Fill what contention left, then one more.
	for range 4 {
		_, _ = notes.Add(ctx, "uid-1", "a1", ecmwf("x"), modelnotes.MaxNotes)
	}
	if _, err := notes.Add(ctx, "uid-1", "a1", ecmwf("x"), modelnotes.MaxNotes); !errors.Is(err, modelnotes.ErrLimitReached) {
		t.Errorf("err = %v, want ErrLimitReached", err)
	}
	if list, err := notes.List(ctx, "uid-1", "a1"); err != nil || len(list) != modelnotes.MaxNotes {
		t.Errorf("%d notes, %v", len(list), err)
	}
}

// A failed count must never read as "no notes", which would let the add pass the limit.
func TestAdd_GivenAQueryAnswerWithoutACount_ThenNothingIsSaved(t *testing.T) {
	for _, answer := range []string{`[]`, `[{"error":{"code":13}}]`, `{}`, `[{"document":{"name":"other/x"}}]`} {
		f, notes, _ := newFake(t)
		before := len(f.docs)
		f.query = answer
		if _, err := notes.Add(context.Background(), "uid-1", "a1", ecmwf("x"), 100); err == nil || len(f.docs) != before {
			t.Errorf("%s: err = %v, %d docs", answer, err, len(f.docs))
		}
	}
}

func TestAreaDelete_GivenNotes_ThenTheyGoWithTheAreaAndNoOthersDo(t *testing.T) {
	f, notes, saved := newFake(t)
	ctx := context.Background()
	for _, path := range [][2]string{{"uid-1", "a1"}, {"uid-1", "a1"}, {"uid-1", "a2"}, {"uid-2", "b1"}} {
		if _, err := notes.Add(ctx, path[0], path[1], ecmwf("x"), 100); err != nil {
			t.Fatal(err)
		}
	}
	// A note added while the delete runs goes too: the delete meets contention and looks again.
	f.beforeCommit = func() {
		if _, err := notes.Add(ctx, "uid-1", "a1", ecmwf("meanwhile"), 100); err != nil {
			t.Error(err)
		}
	}
	if err := saved.Delete(ctx, "uid-1", "a1"); err != nil {
		t.Fatal(err)
	}
	for name := range f.docs {
		if strings.Contains(name, "/a1") {
			t.Errorf("%s is left", name)
		}
	}
	for _, path := range [][2]string{{"uid-1", "a2"}, {"uid-2", "b1"}} {
		if list, err := notes.List(ctx, path[0], path[1]); err != nil || len(list) != 1 {
			t.Errorf("%v: %+v, %v", path, list, err)
		}
	}
	if err := saved.Delete(ctx, "uid-1", "b1"); !errors.Is(err, areas.ErrNotFound) {
		t.Errorf("another user's area: %v", err)
	}
}

func TestAdd_GivenTheAreaIsDeletedMeanwhile_ThenErrAreaNotFoundAndNoNoteIsLeft(t *testing.T) {
	f, notes, saved := newFake(t)
	ctx := context.Background()
	f.beforeCommit = func() {
		if err := saved.Delete(ctx, "uid-1", "a1"); err != nil {
			t.Error(err)
		}
	}
	if _, err := notes.Add(ctx, "uid-1", "a1", ecmwf("x"), 100); !errors.Is(err, modelnotes.ErrAreaNotFound) {
		t.Errorf("err = %v, want ErrAreaNotFound", err)
	}
	if left := f.in(root + "users/uid-1/areas/a1/modelNotes"); len(left) != 0 {
		t.Errorf("left: %v", left)
	}
}

func TestEveryMethod_GivenFirestoreFailsOrHoldsAnOddNote_ThenAnErrorWithoutTheText(t *testing.T) {
	f, notes, _ := newFake(t)
	ctx := context.Background()
	f.docs[root+"users/uid-1/areas/a1/modelNotes/n1"] = fieldMap{"text": json.RawMessage(`{"stringValue":"secret words"}`)}
	if _, err := notes.List(ctx, "uid-1", "a1"); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("odd note: %v", err)
	}
	f.status = http.StatusInternalServerError
	_, listErr := notes.List(ctx, "uid-1", "a1")
	_, addErr := notes.Add(ctx, "uid-1", "a1", ecmwf("secret words"), 100)
	for name, err := range map[string]error{"list": listErr, "add": addErr, "delete": notes.Delete(ctx, "uid-1", "a1", "n1")} {
		var status *firestorerest.StatusError
		if !errors.As(err, &status) || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
