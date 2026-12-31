package firestorediscussions_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/avalanche"
	"medi/internal/avalanche/firestorediscussions"
	"medi/internal/firestorerest"
	"medi/internal/providers/caic"
)

const documents = "projects/demo-medi/databases/(default)/documents"

// fakeFirestore stands in for a transaction's calls and a GET of one document, keyed by full name.
type fakeFirestore struct {
	mu        sync.Mutex
	docs      map[string]json.RawMessage
	calls     []string
	status    int    // answers every call when set
	conflicts int    // commits still to refuse for contention
	batch     string // answers batchGet when set
}

func newFake(t *testing.T) (*fakeFirestore, *firestorediscussions.Store) {
	t.Helper()
	f := &fakeFirestore{docs: map[string]json.RawMessage{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return f, firestorediscussions.New(client)
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	name := strings.TrimPrefix(r.URL.Path, "/v1/")
	f.calls = append(f.calls, r.Method+" "+strings.TrimPrefix(name, documents))
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	var body struct {
		Transaction string
		Documents   []string
		Mask        struct{ FieldPaths []string }
		Writes      []struct {
			Update struct {
				Name   string
				Fields json.RawMessage
			}
		}
	}
	if r.Method == http.MethodPost && json.NewDecoder(r.Body).Decode(&body) != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	action := strings.TrimPrefix(name, documents)
	if (action == ":batchGet" || action == ":commit") && body.Transaction != "tx" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	switch action {
	case ":beginTransaction":
		_, _ = w.Write([]byte(`{"transaction":"tx"}`))
	case ":batchGet":
		if f.batch != "" {
			_, _ = w.Write([]byte(f.batch))
			return
		}
		var answer []map[string]any
		for _, doc := range body.Documents {
			raw, ok := f.docs[doc]
			if !ok {
				answer = append(answer, map[string]any{"missing": doc})
				continue
			}
			var all map[string]json.RawMessage
			_ = json.Unmarshal(raw, &all)
			for field := range all {
				if !slices.Contains(body.Mask.FieldPaths, field) {
					delete(all, field)
				}
			}
			answer = append(answer, map[string]any{"found": map[string]any{"name": doc, "fields": all}})
		}
		_ = json.NewEncoder(w).Encode(answer)
	case ":commit":
		if f.conflicts > 0 {
			f.conflicts--
			w.WriteHeader(http.StatusConflict)
			return
		}
		for _, wr := range body.Writes {
			f.docs[wr.Update.Name] = wr.Update.Fields
		}
		_, _ = w.Write([]byte(`{}`))
	case ":rollback":
		_, _ = w.Write([]byte(`{}`))
	default:
		fields, ok := f.docs[name]
		if r.Method != http.MethodGet || !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"name": name, "fields": fields})
	}
}

var issued = time.Date(2026, 12, 25, 23, 30, 0, 0, time.UTC)

// saved is an invented discussion; never CAIC's own words.
func saved(region, content string, issuedAt time.Time) avalanche.SavedDiscussion {
	return avalanche.SavedDiscussion{
		RegionID: region, Date: "2026-12-25", Title: "Central Mountains", IssuedAt: issuedAt,
		ExpiresAt: issuedAt.Add(24 * time.Hour), Content: content, SavedAt: issuedAt.Add(time.Hour),
	}
}

func TestSave_ThenGetReturnsTheCopyAndADateWithNoneIsNotFound(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	want := saved("area-central", "<p>Invented.</p>", issued)
	noExpiry := saved("area-north", "<p>North.</p>", issued)
	noExpiry.ExpiresAt = time.Time{}
	if err := store.Save(ctx, []avalanche.SavedDiscussion{want, noExpiry}); err != nil {
		t.Fatal(err)
	}
	for _, w := range []avalanche.SavedDiscussion{want, noExpiry} {
		if got, found, err := store.Get(ctx, w.RegionID, "2026-12-25"); err != nil || !found || got != w {
			t.Errorf("got %+v, %v, %v; want %+v", got, found, err, w)
		}
	}
	if got, found, err := store.Get(ctx, "area-central", "2026-12-24"); err != nil || found || got != (avalanche.SavedDiscussion{}) {
		t.Errorf("a day with no copy = %+v, %v, %v; want not found", got, found, err)
	}
	var doc map[string]map[string]string
	if err := json.Unmarshal(f.docs[documents+"/regionalDiscussions/area-central_2026-12-25"], &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc) != 7 || doc["regionId"]["stringValue"] != "area-central" || doc["date"]["stringValue"] != "2026-12-25" ||
		doc["expiresAt"]["timestampValue"] != "2026-12-26T23:30:00Z" || doc["savedAt"]["timestampValue"] != "2026-12-26T00:30:00Z" {
		t.Errorf("document = %v", doc)
	}
}

// The runbook is the only way to delete the copies, so it must stop the saving first and name the real
// collection.
func TestRunbook_StopsSavingAndThenDeletesThisCollection(t *testing.T) {
	raw, err := os.ReadFile("../../../../../docs/runbooks/delete-caic-discussions.md")
	if err != nil {
		t.Fatal(err)
	}
	before, after, ok := strings.Cut(string(raw), "\n## Delete the copies\n")
	if !ok || !strings.Contains(before, "\n## Stop saving\n") || !strings.Contains(before, "`medi-caic-owner-email`") {
		t.Error("the runbook must stop the saving before it deletes the copies")
	}
	if !strings.Contains(after, "`"+firestorediscussions.Collection+"` collection") {
		t.Errorf("the runbook must delete the %s collection", firestorediscussions.Collection)
	}
}

func TestSave_KeepsTheOneIssuedLast(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	for _, step := range []struct {
		copy avalanche.SavedDiscussion
		want string
	}{
		{saved("a", "first", issued), "first"},
		{saved("a", "corrected", issued), "corrected"},
		{saved("a", "later", issued.Add(time.Hour)), "later"},
		{saved("a", "older", issued.Add(-time.Hour)), "later"},
	} {
		if err := store.Save(ctx, []avalanche.SavedDiscussion{step.copy}); err != nil {
			t.Fatal(err)
		}
		if got, _, err := store.Get(ctx, "a", "2026-12-25"); err != nil || got.Content != step.want {
			t.Errorf("after %q: %q, %v; want %q", step.copy.Content, got.Content, err, step.want)
		}
	}
	if len(f.docs) != 1 {
		t.Errorf("documents = %d, want 1", len(f.docs))
	}
}

func TestSave_GivenABadRegionID_ThenSavesTheOthersAndSaysSo(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	var copies []avalanche.SavedDiscussion
	bad := []string{"", "a/b", "..", "__a__", strings.Repeat("x", 1495)}
	for _, id := range bad {
		copies = append(copies, saved(id, "bad", issued))
	}
	if err := store.Save(ctx, append(copies, saved("a", "good", issued))); !errors.Is(err, firestorediscussions.ErrBadID) {
		t.Errorf("err = %v, want ErrBadID", err)
	}
	if len(f.docs) != 1 {
		t.Errorf("documents = %v, want only the good one", f.docs)
	}
	calls := len(f.calls)
	if err := store.Save(ctx, copies); !errors.Is(err, firestorediscussions.ErrBadID) || len(f.calls) != calls {
		t.Errorf("only bad ids: err = %v, %d calls; want ErrBadID and none", err, len(f.calls)-calls)
	}
	for _, id := range bad {
		if _, _, err := store.Get(ctx, id, "2026-12-25"); !errors.Is(err, firestorediscussions.ErrBadID) {
			t.Errorf("Get(%.10q) = %v, want ErrBadID", id, err)
		}
	}
	if _, _, err := store.Get(ctx, "a", "yesterday"); !errors.Is(err, firestorediscussions.ErrBadID) {
		t.Errorf("a bad date = %v, want ErrBadID", err)
	}
}

func TestSave_GivenContention_ThenTriesAgain(t *testing.T) {
	f, store := newFake(t)
	f.conflicts = 1
	if err := store.Save(context.Background(), []avalanche.SavedDiscussion{saved("a", "text", issued)}); err != nil || len(f.docs) != 1 {
		t.Errorf("err = %v, documents = %d; want it saved on the second try", err, len(f.docs))
	}
}

func TestStore_ReportsFirestoreErrorsWithoutTheText(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	one := []avalanche.SavedDiscussion{saved("a", "Invented", issued)}
	for name, batch := range map[string]string{"not JSON": `<html>Invented`, "no answer": `[{"readTime":"2026-12-26T00:00:00Z"}]`} {
		f.batch = batch
		if err := store.Save(ctx, one); err == nil || strings.Contains(err.Error(), "Invented") || len(f.docs) != 0 {
			t.Errorf("%s: err = %v, documents = %d", name, err, len(f.docs))
		}
	}
	f.docs[documents+"/regionalDiscussions/a_2026-12-25"] = json.RawMessage(`{"title":{"stringValue":"x"}}`)
	if _, found, err := store.Get(ctx, "a", "2026-12-25"); err == nil || found {
		t.Error("a document with fields missing was read")
	}
	f.status = http.StatusServiceUnavailable
	_, _, getErr := store.Get(ctx, "a", "2026-12-25")
	for _, err := range []error{store.Save(ctx, one), getErr} {
		var se *firestorerest.StatusError
		if !errors.As(err, &se) || se.Status != http.StatusServiceUnavailable {
			t.Errorf("err = %v, want Firestore's 503", err)
		}
	}
}

// oneRegion answers as CAIC with one region that covers the test's point.
type oneRegion struct {
	products []caic.Product
	fetches  int
}

func (*oneRegion) GetRobots() (*caic.RobotsResponse, error) {
	return &caic.RobotsResponse{StatusCode: http.StatusNotFound}, nil
}

func (o *oneRegion) GetRegionalDiscussions() ([]caic.Product, error) {
	o.fetches++
	return o.products, nil
}

func (*oneRegion) GetRegionalAreas() (*caic.AreaCollection, error) {
	return &caic.AreaCollection{Features: []caic.AreaFeature{{
		Properties: caic.AreaProperties{ID: "area-central"},
		Geometry:   caic.AreaGeometry{Polygons: [][][][2]float64{{{{-109, 38}, {-102, 38}, {-102, 41}, {-109, 41}, {-109, 38}}}}},
	}}}, nil
}

func TestService_GivenTheSameDiscussionFetchedTwiceInADay_ThenOneDocument(t *testing.T) {
	f, store := newFake(t)
	now := issued.Add(time.Hour)
	provider := &oneRegion{products: []caic.Product{{AreaID: "area-central", IssueDateTime: issued, Message: "<p>Invented.</p>"}}}
	svc := avalanche.NewRegionalDiscussionServiceWithProvider(slog.New(slog.NewTextHandler(io.Discard, nil)), provider, store, "medi", func() time.Time { return now })
	for range 2 {
		if _, err := svc.GetRegionalDiscussion(39.5, -106); err != nil {
			t.Fatal(err)
		}
		now = now.Add(2 * time.Hour) // no expiry time, so the text is kept an hour
	}
	if provider.fetches != 2 || len(f.docs) != 1 {
		t.Errorf("fetches = %d, documents = %d; want 2 and 1", provider.fetches, len(f.docs))
	}
	if got, found, err := store.Get(context.Background(), "area-central", "2026-12-25"); err != nil || !found || got.Content != "<p>Invented.</p>" {
		t.Errorf("got %+v, %v, %v", got, found, err)
	}
}
