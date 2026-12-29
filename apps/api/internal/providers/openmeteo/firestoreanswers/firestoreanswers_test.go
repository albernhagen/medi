package firestoreanswers_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/providers/openmeteo"
	"medi/internal/providers/openmeteo/firestoreanswers"
)

const prefix = "/v1/projects/demo-medi/databases/(default)/documents/openMeteoAnswers/"

// fakeFirestore answers the document GET and PATCH calls the adapter makes, keeping each document's
// body as sent.
type fakeFirestore struct {
	mu      sync.Mutex
	docs    map[string]json.RawMessage
	status  int // when set, every call answers it
	patches int
}

func newStore(t *testing.T) (*fakeFirestore, *firestoreanswers.Store) {
	t.Helper()
	f := &fakeFirestore{docs: map[string]json.RawMessage{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return f, firestoreanswers.New(client)
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	path, err := url.PathUnescape(r.URL.EscapedPath())
	if err != nil || !strings.HasPrefix(path, prefix) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	id := path[len(prefix):]
	switch r.Method {
	case http.MethodGet:
		doc, ok := f.docs[id]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(doc)
	case http.MethodPatch:
		f.patches++
		body, _ := io.ReadAll(r.Body)
		f.docs[id] = body
		_, _ = w.Write(body)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *fakeFirestore) fields(t *testing.T, id string) map[string]map[string]any {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	var d struct {
		Fields map[string]map[string]any `json:"fields"`
	}
	if err := json.Unmarshal(f.docs[id], &d); err != nil {
		t.Fatalf("document %s: %v", id, err)
	}
	return d.Fields
}

const key = "v1|forecast|lat=3911|lon=-10765|elev=3000|days=16|tz=America/Denver|hourly=snowfall;daily=|models=gfs_seamless"

var fetched = time.Date(2026, 12, 29, 15, 4, 5, 0, time.UTC)

func TestPutThenGet_GivenAnAnswer_ThenTheSameBodyAndFetchTimeComeBack(t *testing.T) {
	f, store := newStore(t)
	body := []byte(`{"latitude":39.11,"hourly":{"snowfall_gfs_seamless":[0.1,null]}}`)
	if err := store.Put(context.Background(), key, openmeteo.StoredAnswer{Body: body, FetchedAt: fetched}); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(context.Background(), key)
	if err != nil || got == nil {
		t.Fatalf("got %v, %v", got, err)
	}
	if !bytes.Equal(got.Body, body) || !got.FetchedAt.Equal(fetched) {
		t.Errorf("got %s at %v, want %s at %v", got.Body, got.FetchedAt, body, fetched)
	}
	if f.patches != 1 {
		t.Errorf("patches = %d, want 1", f.patches)
	}
}

func TestPut_GivenAnAnswer_ThenExpiresAtIs24HoursAfterTheFetchAndTheBodyIsGzipped(t *testing.T) {
	f, store := newStore(t)
	body := bytes.Repeat([]byte(`{"snowfall":[0.1,0.2,0.3]}`), 200)
	if err := store.Put(context.Background(), key, openmeteo.StoredAnswer{Body: body, FetchedAt: fetched}); err != nil {
		t.Fatal(err)
	}
	fields := f.fields(t, firestoreanswers.DocumentID(key))
	if got := fields["expiresAt"]["timestampValue"]; got != "2026-12-30T15:04:05Z" {
		t.Errorf("expiresAt = %v, want 2026-12-30T15:04:05Z", got)
	}
	if got := fields["fetchedAt"]["timestampValue"]; got != "2026-12-29T15:04:05Z" {
		t.Errorf("fetchedAt = %v, want 2026-12-29T15:04:05Z", got)
	}
	if got := fields["key"]["stringValue"]; got != key {
		t.Errorf("key = %v, want %s", got, key)
	}
	zipped, _ := fields["body"]["bytesValue"].(string)
	if zipped == "" || len(zipped) >= len(body) {
		t.Errorf("body is %d base64 characters for %d bytes, want it gzipped", len(zipped), len(body))
	}
}

func TestDocumentID_GivenTwoKeys_ThenEachIsAHexHashThatFirestoreAccepts(t *testing.T) {
	a, b := firestoreanswers.DocumentID(key), firestoreanswers.DocumentID(key+"x")
	if a == b || len(a) != 64 || !firestorerest.ValidDocumentID(a) {
		t.Errorf("IDs %q and %q, want two different 64-character hex IDs", a, b)
	}
}

func TestGet_GivenNoDocument_ThenNilAndNoError(t *testing.T) {
	_, store := newStore(t)
	got, err := store.Get(context.Background(), key)
	if got != nil || err != nil {
		t.Errorf("got %v, %v; want nil and nil", got, err)
	}
}

func TestGet_GivenADocumentSavedUnderAnotherKey_ThenItIsNotRead(t *testing.T) {
	f, store := newStore(t)
	if err := store.Put(context.Background(), "another request", openmeteo.StoredAnswer{Body: []byte(`{}`), FetchedAt: fetched}); err != nil {
		t.Fatal(err)
	}
	// Pretend the other request's hash matched this one's.
	f.mu.Lock()
	f.docs[firestoreanswers.DocumentID(key)] = f.docs[firestoreanswers.DocumentID("another request")]
	f.mu.Unlock()
	got, err := store.Get(context.Background(), key)
	if got != nil || err != nil {
		t.Errorf("got %v, %v; want nil: the saved key differs", got, err)
	}
}

func TestPut_GivenAnAnswerOverTheSizeLimit_ThenItIsRefusedAndNothingIsSent(t *testing.T) {
	f, store := newStore(t)
	body := make([]byte, firestoreanswers.MaxStoredBytes+1024)
	_, _ = rand.Read(body) // random bytes do not compress
	err := store.Put(context.Background(), key, openmeteo.StoredAnswer{Body: body, FetchedAt: fetched})
	if !errors.Is(err, firestoreanswers.ErrTooLarge) || f.patches != 0 {
		t.Errorf("err = %v, patches = %d; want ErrTooLarge and none", err, f.patches)
	}
}

func TestGetAndPut_GivenFirestoreFails_ThenAnError(t *testing.T) {
	f, store := newStore(t)
	f.status = http.StatusServiceUnavailable
	if _, err := store.Get(context.Background(), key); err == nil {
		t.Error("Get: err = nil, want one")
	}
	if err := store.Put(context.Background(), key, openmeteo.StoredAnswer{Body: []byte(`{}`), FetchedAt: fetched}); err == nil {
		t.Error("Put: err = nil, want one")
	}
}
