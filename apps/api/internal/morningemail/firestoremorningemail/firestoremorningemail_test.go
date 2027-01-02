package firestoremorningemail_test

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
	"medi/internal/morningemail"
	"medi/internal/morningemail/firestoremorningemail"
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

func newFake(t *testing.T) (*fakeFirestore, *firestoremorningemail.Store) {
	t.Helper()
	f := &fakeFirestore{t: t, docs: map[string]fieldMap{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return f, firestoremorningemail.New(client)
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.calls++
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	var body struct {
		Documents []string
		Mask      struct{ FieldPaths []string }
		Fields    fieldMap
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	path := strings.TrimPrefix(r.URL.Path, "/v1/")
	mask := body.Mask.FieldPaths
	if r.Method == http.MethodPatch {
		mask = r.URL.Query()["updateMask.fieldPaths"]
	}
	if !slices.Equal(mask, []string{"morningEmail"}) {
		f.t.Errorf("%s names the fields %v", r.Method, mask)
	}
	if r.Method == http.MethodPatch {
		updated := maps.Clone(f.docs[path])
		if updated == nil {
			updated = fieldMap{}
		}
		updated["morningEmail"] = body.Fields["morningEmail"]
		f.docs[path] = updated
		_ = json.NewEncoder(w).Encode(fieldMap{"name": path})
		return
	}
	name := body.Documents[0]
	fields, ok := f.docs[name]
	if !ok {
		_ = json.NewEncoder(w).Encode([]any{fieldMap{"missing": name}})
		return
	}
	only := fieldMap{}
	if v, ok := fields["morningEmail"]; ok {
		only["morningEmail"] = v
	}
	_ = json.NewEncoder(w).Encode([]any{fieldMap{"found": fieldMap{"name": name, "fields": only}}})
}

func text(v string) fieldMap { return fieldMap{"stringValue": v} }

func stored(sendAt, zone, waitUntil string) fieldMap {
	return fieldMap{"mapValue": fieldMap{"fields": fieldMap{"sendAt": text(sendAt), "timeZone": text(zone), "waitUntil": text(waitUntil)}}}
}

func words(s morningemail.Settings) string {
	if s.Zone == nil {
		return "none"
	}
	return s.SendAt.String() + " " + s.Zone.String() + " " + s.WaitUntil.String()
}

func TestSet_GivenADocumentWithOtherFieldsOrNone_ThenOnlyTheSettingsChange(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	f.docs[root+"users/uid-1"] = fieldMap{"units": text("metric"), "morningEmail": stored("05:00", "America/Denver", "05:00")}
	settings, err := morningemail.Parse("06:15", "Europe/Zurich", "07:00")
	if err != nil {
		t.Fatal(err)
	}
	for _, uid := range []string{"uid-1", "uid-2"} {
		if err := store.Set(ctx, uid, settings); err != nil {
			t.Fatal(err)
		}
		if got, saved, err := store.Get(ctx, uid); err != nil || !saved || words(got) != "06:15 Europe/Zurich 07:00" {
			t.Errorf("%s: %s, %v, %v", uid, words(got), saved, err)
		}
	}
	want := map[string]fieldMap{
		root + "users/uid-1": {"units": text("metric"), "morningEmail": stored("06:15", "Europe/Zurich", "07:00")},
		root + "users/uid-2": {"morningEmail": stored("06:15", "Europe/Zurich", "07:00")},
	}
	if !reflect.DeepEqual(f.docs, want) {
		t.Errorf("documents = %v, want %v", f.docs, want)
	}
}

func TestGet_GivenTheStoredField_ThenTheSettingsNoneOrErrStored(t *testing.T) {
	for name, c := range map[string]struct {
		fields fieldMap // nil is no document
		want   string
		fails  bool
	}{
		"no document":     {nil, "none", false},
		"no settings":     {fieldMap{"units": text("metric")}, "none", false},
		"settings":        {fieldMap{"morningEmail": stored("07:00", "America/Denver", "08:00")}, "07:00 America/Denver 08:00", false},
		"a bad time":      {fieldMap{"morningEmail": stored("noon", "America/Denver", "noon")}, "none", true},
		"an unknown zone": {fieldMap{"morningEmail": stored("07:00", "Mars/Olympus", "07:00")}, "none", true},
		"an empty map":    {fieldMap{"morningEmail": fieldMap{"mapValue": fieldMap{}}}, "none", true},
		"not a map":       {fieldMap{"morningEmail": text("07:00")}, "none", true},
		"a number in it":  {fieldMap{"morningEmail": fieldMap{"mapValue": fieldMap{"fields": fieldMap{"sendAt": fieldMap{"stringValue": 7}}}}}, "none", true},
	} {
		f, store := newFake(t)
		if c.fields != nil {
			f.docs[root+"users/uid-1"] = c.fields
		}
		got, saved, err := store.Get(context.Background(), "uid-1")
		if words(got) != c.want || saved != (c.want != "none") || errors.Is(err, morningemail.ErrStored) != c.fails || !c.fails && err != nil {
			t.Errorf("%s: %s, %v, %v", name, words(got), saved, err)
		}
	}
}

func TestStore_GivenFirestoreFails_ThenAnErrorThatNamesNobody(t *testing.T) {
	f, store := newFake(t)
	f.status = http.StatusServiceUnavailable
	_, _, getErr := store.Get(context.Background(), "uid-1")
	for what, err := range map[string]error{"get": getErr, "set": store.Set(context.Background(), "uid-1", morningemail.Default())} {
		if err == nil || errors.Is(err, morningemail.ErrStored) || strings.Contains(err.Error(), "uid-1") {
			t.Errorf("%s: err = %v", what, err)
		}
	}
}

func TestStore_GivenAnIDThatCantBeADocument_ThenErrInvalidUserAndNoCall(t *testing.T) {
	f, store := newFake(t)
	for _, uid := range []string{"", "..", "uid-1/areas/x"} {
		if _, _, err := store.Get(context.Background(), uid); !errors.Is(err, morningemail.ErrInvalidUser) {
			t.Errorf("get %q: %v", uid, err)
		}
		if err := store.Set(context.Background(), uid, morningemail.Default()); !errors.Is(err, morningemail.ErrInvalidUser) {
			t.Errorf("set %q: %v", uid, err)
		}
	}
	if f.calls != 0 {
		t.Errorf("%d calls to Firestore", f.calls)
	}
}
