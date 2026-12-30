package firestoreplaces_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/placeregistry"
	"medi/internal/placeregistry/firestoreplaces"
)

const root = "projects/demo-medi/databases/(default)/documents/"

// fakeFirestore stands in for the parts of Firestore's REST API the adapter uses: create with a
// document ID, get, and a runQuery with a latitude range.
type fakeFirestore struct {
	mu     sync.Mutex
	docs   map[string]map[string]json.RawMessage // resource name: fields
	status int
	query  []byte // the last runQuery body
}

func newFake(t *testing.T) (*fakeFirestore, *firestoreplaces.Store) {
	t.Helper()
	f := &fakeFirestore{docs: map[string]map[string]json.RawMessage{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return f, firestoreplaces.New(client)
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	if r.Header.Get("Authorization") != "Bearer owner" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/documents:runQuery") {
		f.runQuery(w, r)
		return
	}
	name, ok := strings.CutPrefix(r.URL.Path, "/v1/"+root)
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	switch r.Method {
	case http.MethodPost:
		id := r.URL.Query().Get("documentId")
		if name != firestoreplaces.Collection || id == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if _, taken := f.docs[root+name+"/"+id]; taken {
			w.WriteHeader(http.StatusConflict)
			return
		}
		var body struct {
			Fields map[string]json.RawMessage `json:"fields"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.docs[root+name+"/"+id] = body.Fields
		_ = json.NewEncoder(w).Encode(map[string]any{"name": root + name + "/" + id, "fields": body.Fields})
	case http.MethodGet:
		fields, ok := f.docs[root+name]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"name": root + name, "fields": fields})
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

func (f *fakeFirestore) runQuery(w http.ResponseWriter, r *http.Request) {
	var body struct {
		StructuredQuery struct {
			From []struct {
				CollectionID string `json:"collectionId"`
			} `json:"from"`
			Where struct {
				CompositeFilter struct {
					Op      string `json:"op"`
					Filters []struct {
						FieldFilter struct {
							Field struct {
								FieldPath string `json:"fieldPath"`
							} `json:"field"`
							Op    string `json:"op"`
							Value struct {
								DoubleValue float64 `json:"doubleValue"`
							} `json:"value"`
						} `json:"fieldFilter"`
					} `json:"filters"`
				} `json:"compositeFilter"`
			} `json:"where"`
			Limit int `json:"limit"`
		} `json:"structuredQuery"`
	}
	raw, _ := io.ReadAll(r.Body)
	f.query = raw
	_ = json.Unmarshal(raw, &body)
	q := body.StructuredQuery
	if len(q.From) != 1 || q.From[0].CollectionID != firestoreplaces.Collection || q.Where.CompositeFilter.Op != "AND" || len(q.Where.CompositeFilter.Filters) != 2 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	lo, hi := -1000.0, 1000.0
	for _, ff := range q.Where.CompositeFilter.Filters {
		if ff.FieldFilter.Field.FieldPath != "latitude" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch ff.FieldFilter.Op {
		case "GREATER_THAN_OR_EQUAL":
			lo = ff.FieldFilter.Value.DoubleValue
		case "LESS_THAN_OR_EQUAL":
			hi = ff.FieldFilter.Value.DoubleValue
		}
	}
	entries := []map[string]any{}
	for name, fields := range f.docs {
		var lat struct {
			DoubleValue float64 `json:"doubleValue"`
		}
		_ = json.Unmarshal(fields["latitude"], &lat)
		if lat.DoubleValue >= lo && lat.DoubleValue <= hi && len(entries) < q.Limit {
			entries = append(entries, map[string]any{"document": map[string]any{"name": name, "fields": fields}})
		}
	}
	_ = json.NewEncoder(w).Encode(append(entries, map[string]any{"readTime": "2026-12-29T09:00:00Z"}))
}

func newPlace(name string, lat float64) placeregistry.Place {
	return placeregistry.Place{
		Name: name, Kind: placeregistry.KindPass, Latitude: lat, Longitude: -107.7123, ElevationFeet: 11018,
		CreatedAt: time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC),
	}
}

func TestCreateThenGet_GivenAPlace_ThenItIsStoredInThePlacesCollectionWithNoUserID(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	created, err := store.Create(ctx, newPlace("Red Mountain Pass", 37.8986))
	if err != nil {
		t.Fatal(err)
	}
	if !placeregistry.ValidID(created.ID) {
		t.Errorf("ID %q has the wrong shape", created.ID)
	}
	fields, ok := f.docs[root+"places/"+created.ID]
	if !ok {
		t.Fatalf("no document at places/%s: %v", created.ID, f.docs)
	}
	for field := range fields {
		switch field {
		case "name", "kind", "latitude", "longitude", "elevationFeet", "createdAt":
		default:
			t.Errorf("unexpected field %q on a shared place", field)
		}
	}
	got, err := store.Get(ctx, created.ID)
	if err != nil || got != created {
		t.Errorf("get = %+v, %v; want %+v", got, err, created)
	}
}

func TestGet_GivenAMissingOrBadID_ThenErrNotFound(t *testing.T) {
	_, store := newFake(t)
	for _, id := range []string{"P0000000000000000001", "a/b", ""} {
		if _, err := store.Get(context.Background(), id); !errors.Is(err, placeregistry.ErrNotFound) {
			t.Errorf("%q: err = %v", id, err)
		}
	}
}

func TestInLatitudeBand_GivenPlacesInAndOutOfTheBand_ThenOnlyTheOnesInside(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	in, _ := store.Create(ctx, newPlace("in", 37.9))
	if _, err := store.Create(ctx, newPlace("out", 38.5)); err != nil {
		t.Fatal(err)
	}
	got, err := store.InLatitudeBand(ctx, 37.8, 38.0, 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != in {
		t.Errorf("got %+v, want only %+v", got, in)
	}
	if !strings.Contains(string(f.query), `"limit":200`) {
		t.Errorf("query %s has no limit", f.query)
	}
}

func TestEveryMethod_GivenFirestoreFails_ThenAnError(t *testing.T) {
	f, store := newFake(t)
	f.status = http.StatusInternalServerError
	ctx := context.Background()
	if _, err := store.Get(ctx, "P0000000000000000001"); err == nil || errors.Is(err, placeregistry.ErrNotFound) {
		t.Errorf("get: %v", err)
	}
	if _, err := store.InLatitudeBand(ctx, 0, 1, 10); err == nil {
		t.Error("band: no error")
	}
	if _, err := store.Create(ctx, newPlace("x", 1)); err == nil {
		t.Error("create: no error")
	}
}

func TestInLatitudeBand_GivenAQueryAnswerWithAnError_ThenAnError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"error":{"code":13}}]`))
	}))
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := firestoreplaces.New(client).InLatitudeBand(context.Background(), 0, 1, 10); err == nil {
		t.Error("no error")
	}
}

// The shared places must stay API-only: firestore.rules refuses every client read and write, and
// no rule opens the places collection.
func TestFirestoreRules_GivenTheRepoRules_ThenClientsCantReadOrWritePlaces(t *testing.T) {
	raw, err := os.ReadFile("../../../../../firestore.rules")
	if err != nil {
		t.Fatal(err)
	}
	rules := string(raw)
	var allows []string
	for _, line := range strings.Split(rules, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "allow ") {
			allows = append(allows, line)
		}
		if strings.HasPrefix(line, "match /places") {
			t.Errorf("a rule matches the places collection: %q", line)
		}
	}
	if len(allows) != 1 || allows[0] != "allow read, write: if false;" || !strings.Contains(rules, "match /{document=**}") {
		t.Errorf("allow lines = %q, want only `allow read, write: if false;` on every document", allows)
	}
	if !strings.Contains(rules, "places") {
		t.Error("firestore.rules does not name the places collection in its comment")
	}
}
