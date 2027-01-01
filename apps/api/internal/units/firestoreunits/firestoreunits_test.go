package firestoreunits_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"medi/internal/firestorerest"
	"medi/internal/units"
	"medi/internal/units/firestoreunits"
)

const root = "projects/demo-medi/databases/(default)/documents/"

type fieldMap = map[string]any

// fakeFirestore is the two calls the adapter makes: a masked batchGet and a masked PATCH, which makes a
// missing document, as Firestore's does.
type fakeFirestore struct {
	t      *testing.T
	docs   map[string]fieldMap // resource name: fields
	status int                 // when set, every call answers it
	calls  int
}

func newFake(t *testing.T) (*fakeFirestore, *firestoreunits.Store) {
	t.Helper()
	f := &fakeFirestore{t: t, docs: map[string]fieldMap{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return f, firestoreunits.New(client)
}

// masked is the fields the mask names; no mask is every field.
func masked(fields fieldMap, mask []string) fieldMap {
	if len(mask) == 0 {
		return fields
	}
	out := fieldMap{}
	for _, name := range mask {
		if v, ok := fields[name]; ok {
			out[name] = v
		}
	}
	return out
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.calls++
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	var body struct {
		Documents []string                      `json:"documents"`
		Mask      struct{ FieldPaths []string } `json:"mask"`
		Fields    fieldMap                      `json:"fields"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	path := strings.TrimPrefix(r.URL.Path, "/v1/")
	switch {
	case r.Method == http.MethodPost && strings.HasSuffix(path, ":batchGet"):
		if !slices.Equal(body.Mask.FieldPaths, []string{"units"}) {
			f.t.Errorf("read asked for the fields %v", body.Mask.FieldPaths)
		}
		var out []any
		for _, name := range body.Documents {
			if fields, ok := f.docs[name]; ok {
				out = append(out, fieldMap{"found": fieldMap{"name": name, "fields": masked(fields, body.Mask.FieldPaths)}})
			} else {
				out = append(out, fieldMap{"missing": name})
			}
		}
		_ = json.NewEncoder(w).Encode(out)
	case r.Method == http.MethodPatch:
		mask := r.URL.Query()["updateMask.fieldPaths"]
		updated := fieldMap{}
		if len(mask) > 0 { // without a mask, a PATCH replaces the document
			maps.Copy(updated, f.docs[path])
		}
		maps.Copy(updated, masked(body.Fields, mask))
		f.docs[path] = updated
		_ = json.NewEncoder(w).Encode(fieldMap{"name": path, "fields": updated})
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

func TestSet_GivenADocumentWithOtherFields_ThenOnlyTheUnitsChange(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	areas, devices := fieldMap{"timestampValue": "2026-12-26T09:00:00Z"}, fieldMap{"timestampValue": "2026-12-27T09:00:00Z"}
	f.docs[root+"users/uid-1"] = fieldMap{"areasChangedAt": areas, "devicesChangedAt": devices}
	f.docs[root+"users/uid-2"] = fieldMap{"areasChangedAt": areas}
	for _, want := range []units.System{units.Metric, units.Imperial} {
		if err := store.Set(ctx, "uid-1", want); err != nil {
			t.Fatal(err)
		}
		if got, err := store.Get(ctx, "uid-1"); err != nil || got != want {
			t.Errorf("units = %q, %v; want %q", got, err, want)
		}
	}
	want := map[string]fieldMap{
		root + "users/uid-1": {"areasChangedAt": areas, "devicesChangedAt": devices, "units": fieldMap{"stringValue": "imperial"}},
		root + "users/uid-2": {"areasChangedAt": areas},
	}
	if !reflect.DeepEqual(f.docs, want) {
		t.Errorf("documents = %v, want %v", f.docs, want)
	}
}

func TestSet_GivenNoDocumentYet_ThenItIsMade(t *testing.T) {
	f, store := newFake(t)
	if err := store.Set(context.Background(), "uid-1", units.Metric); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Get(context.Background(), "uid-1"); err != nil || got != units.Metric || len(f.docs) != 1 {
		t.Errorf("units = %q, %v; documents = %v", got, err, f.docs)
	}
}

func TestGet_GivenTheStoredField_ThenTheChoiceNoneOrAnError(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fields fieldMap // nil is no document
		want   units.System
		fails  bool
	}{
		{"no document", nil, units.None, false},
		{"no units", fieldMap{"areasChangedAt": fieldMap{"timestampValue": "2026-12-26T09:00:00Z"}}, units.None, false},
		{"metric", fieldMap{"units": fieldMap{"stringValue": "metric"}}, units.Metric, false},
		{"another word", fieldMap{"units": fieldMap{"stringValue": "kelvin"}}, units.None, true},
		{"not text", fieldMap{"units": fieldMap{"booleanValue": true}}, units.None, true},
	} {
		f, store := newFake(t)
		if tc.fields != nil {
			f.docs[root+"users/uid-1"] = tc.fields
		}
		if got, err := store.Get(context.Background(), "uid-1"); got != tc.want || (err != nil) != tc.fails {
			t.Errorf("%s: units = %q, %v", tc.name, got, err)
		}
	}
}

func TestStore_GivenFirestoreFails_ThenAnErrorThatNamesNobody(t *testing.T) {
	f, store := newFake(t)
	f.status = http.StatusServiceUnavailable
	_, getErr := store.Get(context.Background(), "uid-1")
	for what, err := range map[string]error{"get": getErr, "set": store.Set(context.Background(), "uid-1", units.Metric)} {
		if err == nil || strings.Contains(err.Error(), "uid-1") {
			t.Errorf("%s: err = %v", what, err)
		}
	}
}

func TestStore_GivenAnIDThatCantBeADocument_ThenErrInvalidUserAndNoCall(t *testing.T) {
	f, store := newFake(t)
	for _, uid := range []string{"", "..", "uid-1/areas/x", "__x__"} {
		if _, err := store.Get(context.Background(), uid); !errors.Is(err, units.ErrInvalidUser) {
			t.Errorf("get %q: %v", uid, err)
		}
		if err := store.Set(context.Background(), uid, units.Metric); !errors.Is(err, units.ErrInvalidUser) {
			t.Errorf("set %q: %v", uid, err)
		}
	}
	if f.calls != 0 {
		t.Errorf("%d calls to Firestore", f.calls)
	}
}
