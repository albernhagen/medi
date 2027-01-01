package firestoreareas_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/alerts"
	"medi/internal/areas"
	"medi/internal/areas/firestoreareas"
	"medi/internal/firestorerest"
	"medi/internal/placecandidates"
)

const root = "projects/demo-medi/databases/(default)/documents/"

// fakeFirestore is an in-memory stand-in for the parts of Firestore's REST API the adapter uses.
// It models a transaction's conflict the way the adapter relies on: a commit fails with 409 when
// a document the transaction read has been written since.
type fakeFirestore struct {
	mu       sync.Mutex
	docs     map[string]json.RawMessage // resource name: fields
	versions map[string]int             // resource name: writes so far
	txs      map[string]map[string]int  // transaction: resource name read: version seen
	nextTx   int
	abort    int // the next abort commits answer 409
	status   int // when set, every call answers it
	requests []string
	rollback int
	badReads int    // reads with the transaction in the URL
	query    string // when set, every query answers 200 with it
	// beforeCommit, when set, runs once before the next commit, as another request would.
	beforeCommit func()
}

func newFake(t *testing.T) (*fakeFirestore, *firestoreareas.Store) {
	t.Helper()
	f := &fakeFirestore{docs: map[string]json.RawMessage{}, versions: map[string]int{}, txs: map[string]map[string]int{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return f, firestoreareas.New(client)
}

// runQuery answers a query for the areas under one user's document, in Firestore's shape: an entry
// per document, then one with only the read time.
func (f *fakeFirestore) runQuery(w http.ResponseWriter, r *http.Request, userDoc string) {
	var body struct {
		Transaction     string `json:"transaction"`
		StructuredQuery struct {
			From []struct {
				CollectionID string `json:"collectionId"`
			} `json:"from"`
			Limit int `json:"limit"`
		} `json:"structuredQuery"`
	}
	if f.query != "" {
		_, _ = w.Write([]byte(f.query))
		return
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	reads, ok := f.txs[body.Transaction]
	if !ok || len(body.StructuredQuery.From) != 1 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	prefix := userDoc + "/" + body.StructuredQuery.From[0].CollectionID + "/"
	entries := []map[string]any{}
	for name, fields := range f.docs {
		if id, ok := strings.CutPrefix(name, prefix); ok && !strings.Contains(id, "/") && len(entries) < body.StructuredQuery.Limit {
			entries = append(entries, map[string]any{"document": map[string]any{"name": name, "fields": fields}})
			reads[name] = f.versions[name]
		}
	}
	_ = json.NewEncoder(w).Encode(append(entries, map[string]any{"readTime": "2026-12-26T09:00:00Z"}))
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	if r.Header.Get("Authorization") != "Bearer owner" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if r.URL.Query().Has("transaction") {
		f.badReads++ // the real emulator never answers this
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if userDoc, ok := strings.CutSuffix(r.URL.Path, ":runQuery"); ok {
		f.runQuery(w, r, strings.TrimPrefix(userDoc, "/v1/"))
		return
	}
	name, ok := strings.CutPrefix(r.URL.Path, "/v1/"+root)
	if !ok {
		if action, ok := strings.CutPrefix(r.URL.Path, "/v1/projects/demo-medi/databases/(default)/documents:"); ok {
			f.action(w, r, action)
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	segments := strings.Split(name, "/")
	switch {
	case r.Method == http.MethodGet && len(segments)%2 == 1: // a collection
		var docs []map[string]any
		for docName, fields := range f.docs {
			parent, _, _ := strings.Cut(docName[len(root):], "/"+lastSegment(docName))
			if parent == name && strings.Count(docName[len(root):], "/") == len(segments) {
				docs = append(docs, map[string]any{"name": docName, "fields": fields})
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"documents": docs})
	case r.Method == http.MethodGet:
		fields, ok := f.docs[root+name]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"name": root + name, "fields": fields})
	case r.Method == http.MethodPatch:
		existing, ok := f.docs[root+name]
		mask := r.URL.Query()["updateMask.fieldPaths"]
		if !ok || r.URL.Query().Get("currentDocument.exists") != "true" || len(mask) == 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var body struct {
			Fields json.RawMessage `json:"fields"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		raw := mergeFields(existing, body.Fields, mask)
		f.docs[root+name] = raw
		f.versions[root+name]++
		_ = json.NewEncoder(w).Encode(map[string]any{"name": root + name, "fields": json.RawMessage(raw)})
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

func (f *fakeFirestore) action(w http.ResponseWriter, r *http.Request, action string) {
	var body struct {
		Transaction string   `json:"transaction"`
		Documents   []string `json:"documents"`
		Writes      []struct {
			Delete string `json:"delete"`
			Update struct {
				Name   string          `json:"name"`
				Fields json.RawMessage `json:"fields"`
			} `json:"update"`
			UpdateMask *struct {
				FieldPaths []string `json:"fieldPaths"`
			} `json:"updateMask"`
			CurrentDocument *struct {
				Exists bool `json:"exists"`
			} `json:"currentDocument"`
		} `json:"writes"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	switch action {
	case "beginTransaction":
		f.nextTx++
		id := fmt.Sprintf("tx%d", f.nextTx)
		f.txs[id] = map[string]int{}
		_ = json.NewEncoder(w).Encode(map[string]string{"transaction": id})
	case "batchGet":
		reads, ok := f.txs[body.Transaction]
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		entries := []map[string]any{}
		for _, name := range body.Documents {
			reads[name] = f.versions[name]
			if fields, ok := f.docs[name]; ok {
				entries = append(entries, map[string]any{"found": map[string]any{"name": name, "fields": fields}})
			} else {
				entries = append(entries, map[string]any{"missing": name})
			}
		}
		_ = json.NewEncoder(w).Encode(entries)
	case "rollback":
		f.rollback++
		delete(f.txs, body.Transaction)
		_, _ = w.Write([]byte(`{}`))
	case "commit":
		if f.beforeCommit != nil {
			change := f.beforeCommit
			f.beforeCommit = nil
			change()
		}
		reads, ok := f.txs[body.Transaction]
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		delete(f.txs, body.Transaction)
		if f.abort > 0 {
			f.abort--
			w.WriteHeader(http.StatusConflict)
			return
		}
		for name, version := range reads {
			if f.versions[name] != version {
				w.WriteHeader(http.StatusConflict)
				return
			}
		}
		for _, wr := range body.Writes {
			if wr.CurrentDocument != nil {
				if _, ok := f.docs[wr.Update.Name]; ok != wr.CurrentDocument.Exists {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
			}
		}
		for _, wr := range body.Writes {
			if wr.Delete != "" {
				delete(f.docs, wr.Delete)
				f.versions[wr.Delete]++
				continue
			}
			fields := wr.Update.Fields
			if wr.UpdateMask != nil {
				fields = mergeFields(f.docs[wr.Update.Name], fields, wr.UpdateMask.FieldPaths)
			}
			f.docs[wr.Update.Name] = fields
			f.versions[wr.Update.Name]++
		}
		_, _ = w.Write([]byte(`{}`))
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

// mergeFields is a masked update: the named fields come from set, the others stay.
func mergeFields(existing, set json.RawMessage, mask []string) json.RawMessage {
	fields, changed := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	_ = json.Unmarshal(existing, &fields)
	_ = json.Unmarshal(set, &changed)
	for _, field := range mask {
		if v, ok := changed[field]; ok {
			fields[field] = v
		} else {
			delete(fields, field)
		}
	}
	raw, _ := json.Marshal(fields)
	return raw
}

func lastSegment(name string) string {
	return name[strings.LastIndex(name, "/")+1:]
}

func newArea(name string, offset time.Duration) areas.Area {
	return areas.Area{
		Name: name, Latitude: 39.11539, Longitude: -107, PlaceName: "Grand Mesa",
		CreatedAt: time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC).Add(offset),
	}
}

func TestCreateThenList_GivenAnArea_ThenItIsStoredUnderTheUserAndReadBack(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	created, err := store.Create(ctx, "uid-1", newArea("Mesa Lakes", 0), areas.MaxAreas, false)
	if err != nil {
		t.Fatal(err)
	}
	if !areas.ValidAreaID(created.ID) {
		t.Errorf("ID %q has the wrong shape", created.ID)
	}
	if _, ok := f.docs[root+"users/uid-1/areas/"+created.ID]; !ok {
		t.Errorf("no document at users/uid-1/areas/%s: %v", created.ID, f.docs)
	}
	list, err := store.List(ctx, "uid-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || !reflect.DeepEqual(list[0], created) {
		t.Errorf("list = %+v, want %+v", list, created)
	}
	if f.badReads != 0 {
		t.Errorf("%d reads had the transaction in the URL, which the emulator never answers", f.badReads)
	}
	other, err := store.List(ctx, "uid-2")
	if err != nil || len(other) != 0 {
		t.Errorf("another user's list = %+v, %v", other, err)
	}
}

func TestCreate_GivenAPersonWithAChoiceOfUnits_ThenTheirDocumentKeepsItsOtherFields(t *testing.T) {
	f, store := newFake(t)
	f.docs[root+"users/uid-1"] = json.RawMessage(`{"devicesChangedAt":{"timestampValue":"2026-12-26T09:00:00Z"},"units":{"stringValue":"metric"}}`)
	if _, err := store.Create(context.Background(), "uid-1", newArea("Mesa Lakes", 0), areas.MaxAreas, false); err != nil {
		t.Fatal(err)
	}
	user := string(f.docs[root+"users/uid-1"])
	for _, want := range []string{`"units":{"stringValue":"metric"}`, `"devicesChangedAt"`, `"areasChangedAt"`} {
		if !strings.Contains(user, want) {
			t.Errorf("user document = %s, want %s", user, want)
		}
	}
}

func TestCreate_GivenTheUserIsAtTheLimit_ThenErrLimitReachedAndRolledBack(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	for i := range 3 {
		if _, err := store.Create(ctx, "uid-1", newArea(fmt.Sprint(i), 0), 3, false); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.Create(ctx, "uid-1", newArea("one more", 0), 3, false); !errors.Is(err, areas.ErrLimitReached) {
		t.Errorf("err = %v, want ErrLimitReached", err)
	}
	if f.rollback != 1 {
		t.Errorf("rollbacks = %d, want 1", f.rollback)
	}
}

// A failed count must never read as "no areas", which would let the create pass the limit.
func TestCreate_GivenAQueryAnswerWithoutACount_ThenNothingIsSaved(t *testing.T) {
	for _, answer := range []string{`[]`, `[{"error":{"code":13,"status":"INTERNAL"}}]`, `{}`} {
		f, store := newFake(t)
		f.query = answer
		if _, err := store.Create(context.Background(), "uid-1", newArea("Mesa", 0), areas.MaxAreas, false); err == nil {
			t.Errorf("%s: no error", answer)
		}
		if len(f.docs) != 0 || f.rollback != 1 {
			t.Errorf("%s: docs = %v, rollbacks = %d", answer, f.docs, f.rollback)
		}
	}
}

func TestCreate_GivenACommitAbortedOnce_ThenItIsTriedAgainAndSaved(t *testing.T) {
	f, store := newFake(t)
	f.abort = 1
	if _, err := store.Create(context.Background(), "uid-1", newArea("Mesa", 0), areas.MaxAreas, false); err != nil {
		t.Fatal(err)
	}
	list, _ := store.List(context.Background(), "uid-1")
	if len(list) != 1 {
		t.Errorf("areas = %d, want 1", len(list))
	}
}

func TestCreate_GivenEveryCommitAborted_ThenErrAbortedAfterTheLastTry(t *testing.T) {
	f, store := newFake(t)
	f.abort = 100
	_, err := store.Create(context.Background(), "uid-1", newArea("Mesa", 0), areas.MaxAreas, false)
	if !errors.Is(err, firestorerest.ErrAborted) {
		t.Errorf("err = %v, want ErrAborted", err)
	}
	commits := 0
	for _, r := range f.requests {
		if strings.HasSuffix(r, ":commit") {
			commits++
		}
	}
	if commits != firestorerest.TransactionAttempts {
		t.Errorf("commits = %d, want %d", commits, firestorerest.TransactionAttempts)
	}
}

// The fake does not lock a listed collection, so only the user document read and written in each
// transaction keeps racing creates under the limit.
func TestCreate_GivenManyCreatesAtOnce_ThenTheLimitIsNeverPassed(t *testing.T) {
	_, store := newFake(t)
	ctx := context.Background()
	for i := range 20 {
		if _, err := store.Create(ctx, "uid-1", newArea(fmt.Sprint(i), 0), areas.MaxAreas, false); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for i := range 15 {
		wg.Go(func() {
			_, err := store.Create(ctx, "uid-1", newArea(fmt.Sprint("racing ", i), 0), areas.MaxAreas, false)
			if err != nil && !errors.Is(err, areas.ErrLimitReached) && !errors.Is(err, firestorerest.ErrAborted) {
				t.Errorf("err = %v", err)
			}
		})
	}
	wg.Wait()
	list, err := store.List(ctx, "uid-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) > areas.MaxAreas {
		t.Errorf("areas = %d, more than %d", len(list), areas.MaxAreas)
	}
}

func TestRename_GivenAnArea_ThenOnlyItsNameChanges(t *testing.T) {
	_, store := newFake(t)
	ctx := context.Background()
	created, _ := store.Create(ctx, "uid-1", newArea("Old", 0), areas.MaxAreas, false)
	got, err := store.Rename(ctx, "uid-1", created.ID, "New")
	if err != nil {
		t.Fatal(err)
	}
	want := created
	want.Name = "New"
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// onPass is an area on an official place, as the service saves it.
func onPass(name string) areas.Area {
	a := newArea(name, 0)
	a.Link, a.PlaceID, a.ElevationFeet, a.ElevationKnown = areas.LinkOfficial, "red-mountain-pass-co", 11017, true
	return a
}

func TestCreate_GivenAnOfficialOrACustomPlace_ThenItsLinkAndElevationAreReadBack(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	custom := newArea("Sea level", 0)
	custom.Link, custom.ElevationKnown = areas.LinkCustom, true // 0 ft is a real elevation
	for _, c := range []struct {
		area   areas.Area
		stored string
	}{{onPass("Red Mountain Pass"), `"official":{"booleanValue":true}`}, {custom, `"official":{"booleanValue":false}`}} {
		created, err := store.Create(ctx, "uid-1", c.area, areas.MaxAreas, false)
		if err != nil {
			t.Fatal(err)
		}
		got, err := store.Get(ctx, "uid-1", created.ID)
		if err != nil || !reflect.DeepEqual(got, created) || got.Link != c.area.Link || got.PlaceID != c.area.PlaceID || !got.ElevationKnown {
			t.Errorf("got %+v, %v; want %+v", got, err, created)
		}
		raw := string(f.docs[root+"users/uid-1/areas/"+created.ID])
		if !strings.Contains(raw, c.stored) || strings.Contains(raw, "placeId") != (c.area.PlaceID != "") {
			t.Errorf("stored %s, want %s in it", raw, c.stored)
		}
	}
}

func TestCreate_GivenAnAreaOnTheSameOfficialPlace_ThenRefusedByNameAndRolledBack(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	if _, err := store.Create(ctx, "uid-1", onPass("Our pass"), areas.MaxAreas, false); err != nil {
		t.Fatal(err)
	}
	var saved *areas.PlaceSavedError
	if _, err := store.Create(ctx, "uid-1", onPass("Again"), areas.MaxAreas, false); !errors.As(err, &saved) || saved.AreaName != "Our pass" {
		t.Errorf("err = %v, want a refusal that names Our pass", err)
	}
	if f.rollback != 1 {
		t.Errorf("rollbacks = %d, want 1", f.rollback)
	}
	// Another place, a custom one at the same point and another user are fine.
	other, custom := onPass("Molas"), newArea("Mine", 0)
	other.PlaceID, custom.Link = "molas-pass-co", areas.LinkCustom
	for _, c := range []struct {
		uid  string
		area areas.Area
	}{{"uid-1", other}, {"uid-1", custom}, {"uid-1", custom}, {"uid-2", onPass("Theirs")}} {
		if _, err := store.Create(ctx, c.uid, c.area, areas.MaxAreas, false); err != nil {
			t.Errorf("%s, %s: %v", c.uid, c.area.Name, err)
		}
	}
}

func TestCreate_GivenTheSameOfficialPlaceSavedManyTimesAtOnce_ThenOneArea(t *testing.T) {
	_, store := newFake(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			_, err := store.Create(ctx, "uid-1", onPass("Our pass"), areas.MaxAreas, false)
			var saved *areas.PlaceSavedError
			if err != nil && !errors.As(err, &saved) && !errors.Is(err, firestorerest.ErrAborted) {
				t.Errorf("err = %v", err)
			}
		})
	}
	wg.Wait()
	if list, err := store.List(ctx, "uid-1"); err != nil || len(list) != 1 {
		t.Errorf("areas = %+v, %v; want one", list, err)
	}
}

func TestCreate_GivenOnePerPointAndTheSamePointManyTimesAtOnce_ThenOneArea(t *testing.T) {
	_, store := newFake(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			_, err := store.Create(ctx, "uid-1", newArea("Camp", 0), areas.MaxAreas, true)
			var saved *areas.PlaceSavedError
			if err != nil && (!errors.As(err, &saved) || saved.AreaName != "Camp") && !errors.Is(err, firestorerest.ErrAborted) {
				t.Errorf("err = %v", err)
			}
		})
	}
	wg.Wait()
	if list, err := store.List(ctx, "uid-1"); err != nil || len(list) != 1 {
		t.Fatalf("areas = %+v, %v; want one", list, err)
	}

	// Another point and another user are fine, and so is the same point without the rule.
	other := newArea("Camp", 0)
	other.Latitude += 0.001
	for _, c := range []struct {
		uid         string
		area        areas.Area
		onePerPoint bool
	}{{"uid-1", other, true}, {"uid-2", newArea("Camp", 0), true}, {"uid-1", newArea("Camp", 0), false}} {
		if _, err := store.Create(ctx, c.uid, c.area, areas.MaxAreas, c.onePerPoint); err != nil {
			t.Errorf("%s at %g: %v", c.uid, c.area.Latitude, err)
		}
	}
}

// An area document from before MEDI-842: placeId is a shared place's, and there is no official field.
func TestGetAndSetPlace_GivenAnAreaOnAnOldSharedPlace_ThenUndecidedUntilItIsPutOnAPlaceOrMadeCustom(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	const id = "A0000000000000000001"
	f.docs[root+"users/uid-1/areas/"+id] = json.RawMessage(`{"name":{"stringValue":"Old area"},"latitude":{"doubleValue":39.1},"longitude":{"integerValue":"-107"},
		"createdAt":{"timestampValue":"2026-12-26T09:00:00Z"},"placeId":{"stringValue":"P0000000000000000001"},"elevationFeet":{"doubleValue":9800}}`)
	old, err := store.Get(ctx, "uid-1", id)
	if err != nil || old.Link != areas.LinkUndecided || old.PlaceID != "" || old.ElevationFeet != 9800 || !old.ElevationKnown {
		t.Fatalf("old area = %+v, %v", old, err)
	}
	for _, c := range []struct {
		placeID string
		link    areas.Link
	}{{"red-mountain-pass-co", areas.LinkOfficial}, {"", areas.LinkCustom}} {
		want := old
		want.Link, want.PlaceID = c.link, c.placeID
		if got, err := store.SetPlace(ctx, "uid-1", id, c.placeID, 9800); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %+v, %v; want %+v", c.placeID, got, err, want)
		}
	}
	if raw := string(f.docs[root+"users/uid-1/areas/"+id]); strings.Contains(raw, "placeId") {
		t.Errorf("a custom area still holds a place ID: %s", raw)
	}
	if _, err := store.SetPlace(ctx, "uid-2", id, "", 9800); !errors.Is(err, areas.ErrNotFound) {
		t.Errorf("another user's area: %v", err)
	}
}

func TestRenameAndDelete_GivenAnotherUsersOrAMissingArea_ThenErrNotFound(t *testing.T) {
	_, store := newFake(t)
	ctx := context.Background()
	theirs, _ := store.Create(ctx, "uid-2", newArea("Theirs", 0), areas.MaxAreas, false)
	for _, id := range []string{theirs.ID, "AAAAAAAAAAAAAAAAAAAA"} {
		if _, err := store.Rename(ctx, "uid-1", id, "x"); !errors.Is(err, areas.ErrNotFound) {
			t.Errorf("rename %s: err = %v", id, err)
		}
		if err := store.Delete(ctx, "uid-1", id); !errors.Is(err, areas.ErrNotFound) {
			t.Errorf("delete %s: err = %v", id, err)
		}
	}
	if err := store.Delete(ctx, "uid-2", theirs.ID); err != nil {
		t.Errorf("owner's delete: %v", err)
	}
}

func TestDelete_GivenAnAreaWithModelNotes_ThenTheyGoInTheSameCommit(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	gone, _ := store.Create(ctx, "uid-1", newArea("Gone", 0), areas.MaxAreas, false)
	kept, _ := store.Create(ctx, "uid-1", newArea("Kept", 0), areas.MaxAreas, false)
	note := func(area, id string) string { return root + "users/uid-1/areas/" + area + "/modelNotes/" + id }
	for _, name := range []string{note(gone.ID, "n1"), note(gone.ID, "n2"), note(kept.ID, "n3")} {
		f.docs[name] = json.RawMessage(`{}`)
	}
	// Every commit refused: neither the area nor a note may go.
	f.abort = firestorerest.TransactionAttempts
	if err := store.Delete(ctx, "uid-1", gone.ID); !errors.Is(err, firestorerest.ErrAborted) {
		t.Errorf("err = %v, want ErrAborted", err)
	}
	if _, err := store.Get(ctx, "uid-1", gone.ID); err != nil || f.docs[note(gone.ID, "n1")] == nil {
		t.Errorf("after a refused delete: %v, %v", err, f.docs)
	}
	f.requests = nil
	if err := store.Delete(ctx, "uid-1", gone.ID); err != nil {
		t.Fatal(err)
	}
	commits := 0
	for _, r := range f.requests {
		if strings.HasSuffix(r, ":commit") {
			commits++
		}
	}
	for name := range f.docs {
		if strings.Contains(name, gone.ID) {
			t.Errorf("%s is left", name)
		}
	}
	if commits != 1 || f.docs[note(kept.ID, "n3")] == nil {
		t.Errorf("%d commits; docs = %v", commits, f.docs)
	}
}

func TestEveryMethod_GivenAUserIDWithASlash_ThenErrInvalidUserWithoutACall(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	if _, err := store.List(ctx, "a/b"); !errors.Is(err, areas.ErrInvalidUser) {
		t.Errorf("list: %v", err)
	}
	if _, err := store.Create(ctx, "..", newArea("x", 0), 25, false); !errors.Is(err, areas.ErrInvalidUser) {
		t.Errorf("create: %v", err)
	}
	if _, err := store.Rename(ctx, "a/b", "AAAAAAAAAAAAAAAAAAAA", "x"); !errors.Is(err, areas.ErrInvalidUser) {
		t.Errorf("rename: %v", err)
	}
	if err := store.Delete(ctx, "__x__", "AAAAAAAAAAAAAAAAAAAA"); !errors.Is(err, areas.ErrInvalidUser) {
		t.Errorf("delete: %v", err)
	}
	if len(f.requests) != 0 {
		t.Errorf("requests = %v, want none", f.requests)
	}
}

func TestList_GivenFirestoreFails_ThenAnErrorWithoutTheUserID(t *testing.T) {
	f, store := newFake(t)
	f.status = http.StatusInternalServerError
	_, err := store.List(context.Background(), "secret-uid")
	if err == nil || strings.Contains(err.Error(), "secret-uid") {
		t.Errorf("err = %v", err)
	}
}

func TestGet_GivenTheOwnerAnotherUserOrAMissingArea_ThenTheAreaOrErrNotFound(t *testing.T) {
	_, store := newFake(t)
	ctx := context.Background()
	created, _ := store.Create(ctx, "uid-1", newArea("Mine", 0), areas.MaxAreas, false)
	got, err := store.Get(ctx, "uid-1", created.ID)
	if err != nil || !reflect.DeepEqual(got, created) {
		t.Errorf("owner: got %+v, %v; want %+v", got, err, created)
	}
	for _, id := range []string{created.ID, "AAAAAAAAAAAAAAAAAAAA"} {
		if _, err := store.Get(ctx, "uid-2", id); !errors.Is(err, areas.ErrNotFound) {
			t.Errorf("get %s as uid-2: err = %v", id, err)
		}
	}
	if _, err := store.Get(ctx, "a/b", created.ID); !errors.Is(err, areas.ErrInvalidUser) {
		t.Errorf("bad user: %v", err)
	}
}

func TestCreate_GivenElevations_ThenTheyAreReadBackInOrder(t *testing.T) {
	_, store := newFake(t)
	ctx := context.Background()
	a := newArea("Red Mountain Pass", 0)
	a.ElevationFeet, a.ElevationKnown = 11018, true
	a.Elevations = []areas.Elevation{{Label: "Pass", Feet: 11018}, {Label: "Skin top", Feet: 12518}}
	created, err := store.Create(ctx, "uid-1", a, areas.MaxAreas, false)
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(ctx, "uid-1", created.ID)
	if err != nil || !reflect.DeepEqual(got.Elevations, a.Elevations) {
		t.Errorf("elevations = %+v, %v; want %+v", got.Elevations, err, a.Elevations)
	}
}

func TestSetElevations_GivenAnArea_ThenOnlyTheElevationsChange(t *testing.T) {
	_, store := newFake(t)
	ctx := context.Background()
	a := newArea("Red Mountain Pass", 0)
	a.ElevationFeet, a.ElevationKnown = 11018, true
	created, _ := store.Create(ctx, "uid-1", a, areas.MaxAreas, false)
	list := []areas.Elevation{{Label: "Pass", Feet: 11018}, {Label: "Top", Feet: 12518}, {Label: "Trailhead", Feet: 9800}}
	got, err := store.SetElevations(ctx, "uid-1", created.ID, list, false)
	if err != nil {
		t.Fatal(err)
	}
	want := created
	want.Elevations = list
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	read, err := store.Get(ctx, "uid-1", created.ID)
	if err != nil || !reflect.DeepEqual(read, want) {
		t.Errorf("read back %+v, %v; want %+v", read, err, want)
	}
	if _, err := store.SetElevations(ctx, "uid-2", created.ID, list, false); !errors.Is(err, areas.ErrNotFound) {
		t.Errorf("another user's set: %v", err)
	}
}

func ptr[T any](v T) *T { return &v }

func TestSetAlerts_GivenAnArea_ThenOnlyTheChangesAreStoredOnItsDocument(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	created, _ := store.Create(ctx, "uid-1", newArea("Mesa", 0), areas.MaxAreas, false)
	if created.Alerts != nil {
		t.Fatalf("alerts at create = %+v", created.Alerts)
	}
	changes := alerts.Changes{
		alerts.Daily:  {Email: ptr(false)},
		alerts.Danger: {Email: ptr(true), Level: ptr(3)},
		alerts.Snow:   {Phone: ptr(true), Inches: ptr(12)},
	}
	got, err := store.SetAlerts(ctx, "uid-1", created.ID, changes)
	if err != nil {
		t.Fatal(err)
	}
	want := created
	want.Alerts = changes
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if read, err := store.Get(ctx, "uid-1", created.ID); err != nil || !reflect.DeepEqual(read, want) {
		t.Errorf("read back %+v, %v; want %+v", read, err, want)
	}
	var fields struct {
		AlertChoices json.RawMessage `json:"alertChoices"`
	}
	_ = json.Unmarshal(f.docs[root+"users/uid-1/areas/"+created.ID], &fields)
	const stored = `{"mapValue":{"fields":{` +
		`"daily":{"mapValue":{"fields":{"email":{"booleanValue":false}}}},` +
		`"danger":{"mapValue":{"fields":{"email":{"booleanValue":true},"level":{"integerValue":"3"}}}},` +
		`"snow":{"mapValue":{"fields":{"inches":{"integerValue":"12"},"phone":{"booleanValue":true}}}}}}}`
	if string(fields.AlertChoices) != stored {
		t.Errorf("stored %s, want %s", fields.AlertChoices, stored)
	}

	if got, err := store.SetAlerts(ctx, "uid-1", created.ID, alerts.Changes{}); err != nil || len(got.Alerts) != 0 {
		t.Errorf("set back to the defaults: %+v, %v", got.Alerts, err)
	}
	for _, id := range []string{created.ID, "AAAAAAAAAAAAAAAAAAAA"} {
		if _, err := store.SetAlerts(ctx, "uid-2", id, changes); !errors.Is(err, areas.ErrNotFound) {
			t.Errorf("another user's or a missing area: %v", err)
		}
	}
	if err := store.Delete(ctx, "uid-1", created.ID); err != nil {
		t.Fatal(err)
	}
	for name := range f.docs {
		if strings.Contains(name, created.ID) {
			t.Errorf("%s is left after the delete", name)
		}
	}
}

// The list of what Medi stores must say that an area's document also holds the person's alert choices.
func TestDataDoc_GivenTheAreaDocument_ThenItsLineListsTheAlertChoices(t *testing.T) {
	raw, err := os.ReadFile("../../../../../docs/architecture/data.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(line, "- `users/{uid}/areas/{areaId}`") {
			continue
		}
		for _, want := range []string{"`alertChoices`", "ADR-0250"} {
			if !strings.Contains(line, want) {
				t.Errorf("the area document's line does not name %s", want)
			}
		}
		return
	}
	t.Error("no line for the area document")
}

func TestCreate_GivenAlerts_ThenTheyAreReadBack(t *testing.T) {
	_, store := newFake(t)
	a := newArea("Mesa", 0)
	a.Alerts = alerts.Changes{alerts.WeatherWarning: {Email: ptr(true)}}
	created, err := store.Create(context.Background(), "uid-1", a, areas.MaxAreas, false)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := store.Get(context.Background(), "uid-1", created.ID); err != nil || !reflect.DeepEqual(got, created) {
		t.Errorf("got %+v, %v; want %+v", got, err, created)
	}
}

func TestGet_GivenAlertChoicesOfTheWrongKind_ThenTheyReadAsNotChanged(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	created, _ := store.Create(ctx, "uid-1", newArea("Mesa", 0), areas.MaxAreas, false)
	name := root + "users/uid-1/areas/" + created.ID
	for stored, dailyUnread := range map[string]bool{
		`{"stringValue":"all"}`: true,
		`{"mapValue":{}}`:       false,
		`{"mapValue":{"fields":{"daily":{"mapValue":{"fields":{"email":{"stringValue":"off"}}}}}}}`: true,
		// Another alert's bad value says nothing about the daily email.
		`{"mapValue":{"fields":{"daily":{"mapValue":{}},"danger":{"booleanValue":false}}}}`: false,
		`{"mapValue":{"fields":{"daily":{"booleanValue":false},"danger":{"mapValue":{"fields":{"level":{"stringValue":"5"},"phone":{"integerValue":"0"}}}},"snow":{"mapValue":{"fields":{"inches":{"doubleValue":2.5}}}}}}}`: true,
	} {
		f.docs[name] = mergeFields(f.docs[name], json.RawMessage(`{"alertChoices":`+stored+`}`), []string{"alertChoices"})
		got, err := store.Get(ctx, "uid-1", created.ID)
		if err != nil || !reflect.DeepEqual(got.Alerts.Choices(), alerts.Changes(nil).Choices()) {
			t.Errorf("%s: %+v, %v; want the defaults", stored, got.Alerts, err)
		}
		if got.DailyEmailUnread != dailyUnread {
			t.Errorf("%s: daily email unread %v, want %v", stored, got.DailyEmailUnread, dailyUnread)
		}
		// Choosing again replaces what could not be read.
		if list, err := store.SetAllAlerts(ctx, "uid-1", nil); err != nil || len(list) != 1 || list[0].DailyEmailUnread {
			t.Errorf("%s: after a new choice %+v, %v", stored, list, err)
		}
	}
}

func TestSetAllAlerts_GivenEveryAreaTheUserMaySave_ThenEachChangesAndNobodyElses(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	want := map[string]areas.Area{}
	changes := alerts.Changes{alerts.NewForecast: {Phone: ptr(true)}}
	for i := range areas.MaxAreas {
		a, err := store.Create(ctx, "uid-1", newArea(fmt.Sprint(i), 0), areas.MaxAreas, false)
		if err != nil {
			t.Fatal(err)
		}
		a.Alerts = changes
		want[a.ID] = a
	}
	theirs, _ := store.Create(ctx, "uid-2", newArea("Theirs", 0), areas.MaxAreas, false)

	changed, err := store.SetAllAlerts(ctx, "uid-1", changes)
	if err != nil {
		t.Fatal(err)
	}
	read, err := store.List(ctx, "uid-1")
	if err != nil {
		t.Fatal(err)
	}
	for name, list := range map[string][]areas.Area{"answer": changed, "read back": read} {
		if len(list) != len(want) {
			t.Errorf("%s: %d areas, want %d", name, len(list), len(want))
		}
		for _, a := range list {
			if !reflect.DeepEqual(a, want[a.ID]) {
				t.Errorf("%s: %+v, want %+v", name, a, want[a.ID])
			}
		}
	}
	if got, _ := store.Get(ctx, "uid-2", theirs.ID); !reflect.DeepEqual(got, theirs) {
		t.Errorf("another user's area = %+v, want %+v", got, theirs)
	}
	if f.badReads != 0 {
		t.Errorf("%d reads had the transaction in the URL, which the emulator never answers", f.badReads)
	}
	if list, err := store.SetAllAlerts(ctx, "uid-3", changes); err != nil || len(list) != 0 {
		t.Errorf("a user with no areas: %+v, %v", list, err)
	}
}

func TestSetAllAlerts_GivenAnAreaDeletedMeanwhile_ThenItIsNotMadeAgain(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	kept, _ := store.Create(ctx, "uid-1", newArea("Kept", 0), areas.MaxAreas, false)
	deleted, _ := store.Create(ctx, "uid-1", newArea("Deleted", 0), areas.MaxAreas, false)
	f.beforeCommit = func() {
		name := root + "users/uid-1/areas/" + deleted.ID
		delete(f.docs, name)
		f.versions[name]++
	}
	list, err := store.SetAllAlerts(ctx, "uid-1", alerts.Changes{alerts.Daily: {Email: ptr(false)}})
	if err != nil || len(list) != 1 || list[0].ID != kept.ID {
		t.Errorf("list = %+v, %v; want only %s", list, err, kept.ID)
	}
	if _, err := store.Get(ctx, "uid-1", deleted.ID); !errors.Is(err, areas.ErrNotFound) {
		t.Errorf("the deleted area: %v, want ErrNotFound", err)
	}
}

func TestSetAllAlerts_GivenAnAreaThatCantBeReadOrABadUser_ThenAnErrorAndNothingChanges(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	created, _ := store.Create(ctx, "uid-1", newArea("Mesa", 0), areas.MaxAreas, false)
	f.docs[root+"users/uid-1/areas/AAAAAAAAAAAAAAAAAAAA"] = json.RawMessage(`{}`)
	if _, err := store.SetAllAlerts(ctx, "uid-1", alerts.Changes{alerts.Daily: {Email: ptr(false)}}); err == nil {
		t.Error("want an error")
	}
	if got, _ := store.Get(ctx, "uid-1", created.ID); got.Alerts != nil {
		t.Errorf("alerts = %+v, want none", got.Alerts)
	}
	if _, err := store.SetAllAlerts(ctx, "a/b", nil); !errors.Is(err, areas.ErrInvalidUser) {
		t.Errorf("bad user: %v", err)
	}
}

func TestSetDefaultElevation_GivenAnArea_ThenOnlyTheDefaultChangesUntilItIsCleared(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	a := newArea("Red Mountain Pass", 0)
	a.ElevationFeet, a.ElevationKnown = 11018, true
	a.Elevations = []areas.Elevation{{Label: "Pass", Feet: 11018}, {Label: "Top", Feet: 12518}}
	created, err := store.Create(ctx, "uid-1", a, areas.MaxAreas, false)
	if err != nil {
		t.Fatal(err)
	}
	check := func(step string, got areas.Area, err error, want areas.Area) {
		t.Helper()
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: got %+v, %v; want %+v", step, got, err, want)
		}
		read, err := store.Get(ctx, "uid-1", created.ID)
		if err != nil || !reflect.DeepEqual(read, want) {
			t.Fatalf("%s: read back %+v, %v; want %+v", step, read, err, want)
		}
	}
	top := 12518.0
	withDefault := created
	withDefault.DefaultElevationFeet = &top
	got, err := store.SetDefaultElevation(ctx, "uid-1", created.ID, &top)
	check("set", got, err, withDefault)
	got, err = store.SetElevations(ctx, "uid-1", created.ID, created.Elevations, false)
	check("new elevations that keep it", got, err, withDefault)
	got, err = store.SetDefaultElevation(ctx, "uid-1", created.ID, nil)
	check("clear", got, err, created)

	if _, err := store.SetDefaultElevation(ctx, "uid-1", created.ID, &top); err != nil {
		t.Fatal(err)
	}
	onlyOwn := created
	onlyOwn.Elevations = created.Elevations[:1]
	got, err = store.SetElevations(ctx, "uid-1", created.ID, onlyOwn.Elevations, true)
	check("new elevations that clear it", got, err, onlyOwn)
	for name, fields := range f.docs {
		if strings.Contains(string(fields), "defaultElevationFeet") {
			t.Errorf("%s still holds the field: %s", name, fields)
		}
	}

	if _, err := store.SetDefaultElevation(ctx, "uid-2", created.ID, &top); !errors.Is(err, areas.ErrNotFound) {
		t.Errorf("another user's set: %v", err)
	}
	if _, err := store.SetDefaultElevation(ctx, "a/b", created.ID, &top); !errors.Is(err, areas.ErrInvalidUser) {
		t.Errorf("bad user: %v", err)
	}
}

func TestCreate_GivenADefaultElevation_ThenItIsReadBack(t *testing.T) {
	_, store := newFake(t)
	ctx := context.Background()
	top := 12518.0
	a := newArea("Red Mountain Pass", 0)
	a.DefaultElevationFeet = &top
	created, err := store.Create(ctx, "uid-1", a, areas.MaxAreas, false)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := store.Get(ctx, "uid-1", created.ID); err != nil || got.DefaultElevationFeet == nil || *got.DefaultElevationFeet != top {
		t.Errorf("got %+v, %v; want the default %v", got, err, top)
	}
}

// pointsServer answers ListPoints' queries from pages, and keeps what was asked.
func pointsServer(t *testing.T, pages ...string) (*firestoreareas.Store, *[]string) {
	t.Helper()
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		asked = append(asked, string(body))
		if !strings.HasSuffix(r.URL.Path, "/documents:runQuery") || len(asked) > len(pages) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(pages[len(asked)-1]))
	}))
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return firestoreareas.New(client), &asked
}

func areaPage(first, n int) string {
	entries := make([]string, 0, n)
	for i := range n {
		entries = append(entries, fmt.Sprintf(`{"document":{"name":"%susers/u/areas/%04d","fields":{"latitude":{"integerValue":"%d"},"longitude":{"doubleValue":-107.5}}}}`, root, first+i, first+i))
	}
	return "[" + strings.Join(entries, ",") + "]"
}

func TestListPoints_GivenMoreThanAPage_ThenItGoesOnAfterTheLastArea(t *testing.T) {
	store, asked := pointsServer(t, areaPage(0, 500), areaPage(500, 3))
	points, unreadable, err := store.ListPoints(context.Background(), 1000)
	if err != nil || unreadable != 0 || len(points) != 503 {
		t.Fatalf("%d points, %d unreadable, err %v", len(points), unreadable, err)
	}
	if points[502] != (areas.Point{Latitude: 502, Longitude: -107.5}) {
		t.Errorf("last point = %+v", points[502])
	}
	if !strings.Contains((*asked)[0], `"allDescendants":true`) || strings.Contains((*asked)[0], "startAt") {
		t.Errorf("first query = %s", (*asked)[0])
	}
	if !strings.Contains((*asked)[1], root+"users/u/areas/0499") {
		t.Errorf("second query = %s", (*asked)[1])
	}
}

func TestListPoints_GivenABadAreaTooManyOrAnError(t *testing.T) {
	store, _ := pointsServer(t, `[{"document":{"name":"x","fields":{"latitude":{"doubleValue":1}}}},{"document":{"name":"y","fields":{"latitude":{"doubleValue":1},"longitude":{"doubleValue":2}}}}]`)
	if points, unreadable, err := store.ListPoints(context.Background(), 10); err != nil || unreadable != 1 || len(points) != 1 {
		t.Errorf("points = %v, unreadable = %d, err = %v", points, unreadable, err)
	}
	store, _ = pointsServer(t, areaPage(0, 11))
	if _, _, err := store.ListPoints(context.Background(), 10); err == nil {
		t.Error("want an error past the most areas")
	}
	for _, body := range []string{"not json", `[{"error":{"code":500}}]`} {
		store, _ = pointsServer(t, body)
		if _, _, err := store.ListPoints(context.Background(), 10); err == nil {
			t.Errorf("answer %q: want an error", body)
		}
	}
	store, _ = pointsServer(t)
	if _, _, err := store.ListPoints(context.Background(), 10); err == nil {
		t.Error("want an error when Firestore refuses")
	}
}

func TestCustomAreas_GivenEveryKindOfArea_ThenAllButTheOfficialOnesWithTheirUsers(t *testing.T) {
	doc := func(name, extra string) string {
		return `{"document":{"name":"` + name + `","fields":{"name":{"stringValue":"Bowl"},"latitude":{"doubleValue":37.9},` +
			`"longitude":{"doubleValue":-107.7},"createdAt":{"timestampValue":"2026-12-01T00:00:00Z"}` + extra + `}}}`
	}
	store, asked := pointsServer(t, "["+strings.Join([]string{
		doc(root+"users/u1/areas/a", `,"official":{"booleanValue":false},"elevationFeet":{"doubleValue":11200}`),
		doc(root+"users/u2/areas/b", ""),
		doc(root+"users/u3/areas/c", `,"official":{"booleanValue":true},"placeId":{"stringValue":"alta-ut"}`),
		doc("not/an/area", ""),
		`{"document":{"name":"` + root + `users/u4/areas/d","fields":{}}}`,
	}, ",")+"]")
	got, err := store.CustomAreas(context.Background(), 10)
	want := []placecandidates.Area{
		{UserID: "u1", Name: "Bowl", Latitude: 37.9, Longitude: -107.7, ElevationFeet: 11200, ElevationKnown: true},
		{UserID: "u2", Name: "Bowl", Latitude: 37.9, Longitude: -107.7, Undecided: true},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("areas = %+v, %v; want %+v", got, err, want)
	}
	if !strings.Contains((*asked)[0], `"allDescendants":true`) || strings.Contains((*asked)[0], "alertChoices") {
		t.Errorf("query = %s", (*asked)[0])
	}
}

func TestCustomAreas_GivenMoreThanAPageTooManyOrAnError(t *testing.T) {
	page := func(first, n int) string {
		entries := make([]string, 0, n)
		for i := range n {
			entries = append(entries, fmt.Sprintf(`{"document":{"name":"%susers/u/areas/%04d","fields":{"name":{"stringValue":"A"},"latitude":{"doubleValue":1},"longitude":{"doubleValue":2},"createdAt":{"timestampValue":"2026-12-01T00:00:00Z"}}}}`, root, first+i))
		}
		return "[" + strings.Join(entries, ",") + "]"
	}
	store, asked := pointsServer(t, page(0, 500), page(500, 3))
	if got, err := store.CustomAreas(context.Background(), 1000); err != nil || len(got) != 503 || !strings.Contains((*asked)[1], root+"users/u/areas/0499") {
		t.Errorf("%d areas, err %v", len(got), err)
	}
	store, _ = pointsServer(t, page(0, 11))
	if _, err := store.CustomAreas(context.Background(), 10); err == nil {
		t.Error("want an error past the most areas")
	}
	store, _ = pointsServer(t)
	if _, err := store.CustomAreas(context.Background(), 10); err == nil {
		t.Error("want an error when Firestore refuses")
	}
}

// The API from before MEDI-842 shares every custom area again (ADR-0355), so the runbook must say not to go
// back to it before it says how to go back, and how to delete what that API shared.
func TestRunbook_WarnsBeforeGoingBackToTheAPIThatSharesPlaces(t *testing.T) {
	raw, err := os.ReadFile("../../../../../docs/runbooks/deploys.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(raw), "\n## A bad release\n")
	if !ok {
		t.Fatal("the runbook has no section for a bad release")
	}
	section, _, _ = strings.Cut(section, "\n## ")
	before, _, ok := strings.Cut(section, "**Go back now.**")
	if !ok || !strings.Contains(before, "Don't put the API back to a version from before [#817]") ||
		!strings.Contains(before, "don't revert that pull request") || !strings.Contains(before, "(#the-api-went-back-to-before-817)") {
		t.Error("the runbook must warn about the API from before MEDI-842 before it says how to go back")
	}
	_, cleanup, ok := strings.Cut(section, "\n### The API went back to before #817\n")
	if !ok || !strings.Contains(cleanup, "the `places` collection") || !strings.Contains(cleanup, "field `createdAt`") {
		t.Error("the runbook must say which places documents to delete")
	}
	forward, remove := strings.Index(cleanup, "Get the API forward first"), strings.Index(cleanup, "Delete each document")
	if forward < 0 || remove < forward {
		t.Error("the runbook must get the API forward before it deletes the documents")
	}
}
