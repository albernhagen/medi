package firestorebranding_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"medi/internal/branding"
	"medi/internal/branding/brandingtest"
	"medi/internal/branding/firestorebranding"
	"medi/internal/firestorerest"
)

const root = "/v1/projects/demo-medi/databases/(default)/documents/"

// fakeFirestore keeps documents by path, as Firestore's GET and PATCH with a mask do.
type fakeFirestore struct {
	mu     sync.Mutex
	docs   map[string]map[string]json.RawMessage
	status int
	masks  []string
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, root)
	switch r.Method {
	case http.MethodGet:
		f.masks = append(f.masks, strings.Join(r.URL.Query()["mask.fieldPaths"], ","))
		doc, ok := f.docs[path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fields := map[string]json.RawMessage{}
		for name, v := range doc {
			if mask := r.URL.Query()["mask.fieldPaths"]; len(mask) == 0 || mask[0] == name {
				fields[name] = v
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"name": path, "fields": fields})
	case http.MethodPatch:
		var body struct {
			Fields map[string]json.RawMessage `json:"fields"`
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		doc := f.docs[path]
		if doc == nil {
			doc = map[string]json.RawMessage{}
			f.docs[path] = doc
		}
		for _, name := range r.URL.Query()["updateMask.fieldPaths"] {
			doc[name] = body.Fields[name]
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"name": path})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func newStore(t *testing.T) (*fakeFirestore, *firestorebranding.Store) {
	t.Helper()
	f := &fakeFirestore{docs: map[string]map[string]json.RawMessage{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return f, firestorebranding.New(client)
}

func TestFullLogo_GivenANewAccount_ThenOff(t *testing.T) {
	_, store := newStore(t)
	on, err := store.FullLogo(context.Background(), "uid1")
	if err != nil || on {
		t.Errorf("FullLogo = %v, %v; want off", on, err)
	}
}

func TestSetFullLogo_ThenReadBackAndAreasFieldKept(t *testing.T) {
	f, store := newStore(t)
	f.docs["users/uid1"] = map[string]json.RawMessage{"areasChangedAt": json.RawMessage(`{"timestampValue":"2026-12-30T00:00:00Z"}`)}
	ctx := context.Background()
	if err := store.SetFullLogo(ctx, "uid1", true); err != nil {
		t.Fatal(err)
	}
	if on, err := store.FullLogo(ctx, "uid1"); err != nil || !on {
		t.Errorf("after on: %v, %v", on, err)
	}
	if _, ok := f.docs["users/uid1"]["areasChangedAt"]; !ok {
		t.Error("the areas' field was lost")
	}
	if err := store.SetFullLogo(ctx, "uid1", false); err != nil {
		t.Fatal(err)
	}
	if on, _ := store.FullLogo(ctx, "uid1"); on {
		t.Error("still on after turning it off")
	}
	if f.masks[0] != "fullLogo" {
		t.Errorf("read mask = %q, want fullLogo only", f.masks[0])
	}
}

func TestFullLogo_GivenABadUserID_ThenAnError(t *testing.T) {
	_, store := newStore(t)
	if _, err := store.FullLogo(context.Background(), "a/b"); err == nil {
		t.Error("no error for a user ID with a slash")
	}
	if err := store.SetFullLogo(context.Background(), "", true); err == nil {
		t.Error("no error for an empty user ID")
	}
}

func TestArtwork_GivenNoneUploaded_ThenErrNoArtwork(t *testing.T) {
	_, store := newStore(t)
	if _, err := store.Artwork(context.Background()); !errors.Is(err, branding.ErrNoArtwork) {
		t.Errorf("err = %v, want ErrNoArtwork", err)
	}
	if has, err := store.HasArtwork(context.Background()); err != nil || has {
		t.Errorf("HasArtwork = %v, %v", has, err)
	}
}

func TestPutArtwork_ThenReadBack(t *testing.T) {
	f, store := newStore(t)
	ctx := context.Background()
	want := branding.Artwork{ContentType: branding.TypePNG, Data: brandingtest.PlaceholderPNG}
	if err := store.PutArtwork(ctx, want); err != nil {
		t.Fatal(err)
	}
	got, err := store.Artwork(ctx)
	if err != nil || got.ContentType != want.ContentType || !bytes.Equal(got.Data, want.Data) {
		t.Errorf("Artwork = %+v, %v", got, err)
	}
	if has, err := store.HasArtwork(ctx); err != nil || !has {
		t.Errorf("HasArtwork = %v, %v", has, err)
	}
	if last := f.masks[len(f.masks)-1]; last != "contentType" {
		t.Errorf("HasArtwork mask = %q, want contentType only", last)
	}
}

func TestArtwork_GivenAStoredFileThatIsNotAnImage_ThenAnError(t *testing.T) {
	f, store := newStore(t)
	f.docs["branding/fullLogo"] = map[string]json.RawMessage{
		"contentType": json.RawMessage(`{"stringValue":"image/png"}`),
		"data":        json.RawMessage(`{"bytesValue":"PGh0bWw+"}`), // <html>
	}
	if _, err := store.Artwork(context.Background()); err == nil {
		t.Error("no error for a stored file that is not a PNG")
	}
}

func TestStore_GivenFirestoreFails_ThenAnError(t *testing.T) {
	f, store := newStore(t)
	f.status = http.StatusServiceUnavailable
	ctx := context.Background()
	if _, err := store.FullLogo(ctx, "uid1"); err == nil {
		t.Error("FullLogo: no error")
	}
	if err := store.PutArtwork(ctx, branding.Artwork{ContentType: branding.TypeSVG, Data: brandingtest.PlaceholderSVG}); err == nil {
		t.Error("PutArtwork: no error")
	}
	if _, err := store.HasArtwork(ctx); err == nil {
		t.Error("HasArtwork: no error")
	}
}
