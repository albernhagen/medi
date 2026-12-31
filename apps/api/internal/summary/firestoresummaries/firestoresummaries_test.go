package firestoresummaries_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"

	"medi/internal/firestorerest"
	"medi/internal/firestorerest/firestoretest"
	"medi/internal/summary"
	"medi/internal/summary/firestoresummaries"
	"medi/internal/summary/summarytest"
)

const prefix = "/v1/projects/demo-medi/databases/(default)/documents/"

// fakeFirestore answers the document GET and PATCH calls, the commits and the queries the adapter makes, keeping each
// document's fields as sent.
type fakeFirestore struct {
	mu     sync.Mutex
	docs   map[string]json.RawMessage // collection/document ID: fields
	status int                        // when set, every call answers it
	answer string                     // when set, every GET answers it
	calls  int
}

func newFake(t *testing.T) (*fakeFirestore, *firestoresummaries.Store) {
	t.Helper()
	f := &fakeFirestore{docs: map[string]json.RawMessage{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return f, firestoresummaries.New(client)
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	if strings.HasSuffix(r.URL.Path, ":runQuery") {
		firestoretest.AnswerRange(w, r, f.docs)
		return
	}
	if strings.HasSuffix(r.URL.Path, ":commit") {
		var body struct {
			Writes []map[string]struct {
				Name   string
				Fields json.RawMessage
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		for _, write := range body.Writes {
			id, ok := strings.CutPrefix("/v1/"+write["update"].Name, prefix)
			if !ok || len(write) != 1 { // a mask or a condition would be a second key
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			f.docs[id] = write["update"].Fields
		}
		_, _ = io.WriteString(w, `{}`)
		return
	}
	path, err := url.PathUnescape(r.URL.EscapedPath())
	id, ok := strings.CutPrefix(path, prefix)
	collection, _, _ := strings.Cut(id, "/")
	if err != nil || !ok || strings.Count(id, "/") != 1 || (collection != "summaries" && collection != "summaryDays") {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	switch r.Method {
	case http.MethodGet:
		if f.answer != "" {
			_, _ = io.WriteString(w, f.answer)
			return
		}
		fields, ok := f.docs[id]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"name": id, "fields": fields})
	case http.MethodPatch:
		if r.URL.RawQuery != "" {
			w.WriteHeader(http.StatusBadRequest) // a mask would keep old fields
			return
		}
		var body struct {
			Fields json.RawMessage `json:"fields"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.docs[id] = body.Fields
		_, _ = io.WriteString(w, `{}`)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func TestStoreContract_FirestoreAdapterOnAFake(t *testing.T) {
	summarytest.StoreContract(t, func(t *testing.T) summary.Store {
		_, store := newFake(t)
		return store
	})
}

func TestPut_GivenASummary_ThenOneDocumentWithItsFourFields(t *testing.T) {
	f, store := newFake(t)
	st := summary.Stored{ShareKey: "sk1-a", InputHash: "sha256:x", MadeAt: summarytest.ContractNow,
		Conditions: summary.Conditions{Summary: "Calm.", Ride: []summary.Suggestion{}, Watch: []string{}, Gaps: []string{}}}
	if err := store.Put(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	var fields map[string]map[string]string
	if err := json.Unmarshal(f.docs["summaries/sk1-a"], &fields); err != nil {
		t.Fatal(err)
	}
	if fields["inputHash"]["stringValue"] != "sha256:x" || fields["madeAt"]["timestampValue"] != "2026-12-27T13:00:00Z" ||
		!strings.Contains(fields["summary"]["stringValue"], `"summary":"Calm."`) || fields["forecast"]["stringValue"] == "" {
		t.Errorf("fields = %v", fields)
	}
}

// Four fields and no other: no expiry, no forecast and no Regional Discussion. The point's document has only
// the share key.
func TestPutDated_GivenACopy_ThenOnlyTheSummarySuggestionsHashAndTimeAndThePointsDay(t *testing.T) {
	f, store := newFake(t)
	c := summary.DatedCopy{ShareKey: "sk1-a", Date: "2026-12-27", InputHash: "sha256:x", MadeAt: summarytest.ContractNow,
		Conditions: summary.Conditions{Summary: "Calm.", Ride: []summary.Suggestion{}, Watch: []string{}, Gaps: []string{},
			Avoid: []summary.Suggestion{{Title: "Wind Slab", Places: []summary.Place{}, Reason: "Size 1."}}}}
	if err := store.PutDated(context.Background(), summary.Point{Latitude: 37.9, Longitude: -107.71, ElevationM: 3400}, c); err != nil {
		t.Fatal(err)
	}
	var fields map[string]map[string]string
	if err := json.Unmarshal(f.docs["summaryDays/sk1-a_2026-12-27"], &fields); err != nil {
		t.Fatal(err)
	}
	want := map[string]map[string]string{
		"summary":   {"stringValue": `{"summary":"Calm.","ride":[],"watch":[],"gaps":[]}`},
		"avoid":     {"stringValue": `[{"title":"Wind Slab","places":[],"reason":"Size 1."}]`},
		"inputHash": {"stringValue": "sha256:x"},
		"madeAt":    {"timestampValue": "2026-12-27T13:00:00Z"},
	}
	if !reflect.DeepEqual(fields, want) || len(f.docs) != 2 {
		t.Errorf("fields = %v, %d documents; want %v and the point's day", fields, len(f.docs), want)
	}
	if got := string(f.docs["summaryPoints/3790_-10771_2026-12-27"]); got != `{"shareKey":{"stringValue":"sk1-a"}}` {
		t.Errorf("the point's day = %s", got)
	}
}

func TestGet_GivenFirestoreFails_ThenAnError(t *testing.T) {
	f, store := newFake(t)
	f.status = http.StatusServiceUnavailable
	if _, _, err := store.Get(context.Background(), "sk1-a"); err == nil {
		t.Error("Get err = nil")
	}
	if err := store.Put(context.Background(), summary.Stored{ShareKey: "sk1-a"}); err == nil {
		t.Error("Put err = nil")
	}
	if _, _, err := store.GetDated(context.Background(), "sk1-a", "2026-12-27"); err == nil {
		t.Error("GetDated err = nil")
	}
	if _, err := store.DatedDays(context.Background(), summary.Point{}, "2026-12-27", "2026-12-28"); err == nil {
		t.Error("DatedDays err = nil")
	}
	if err := store.PutDated(context.Background(), summary.Point{}, summary.DatedCopy{ShareKey: "sk1-a", Date: "2026-12-27"}); err == nil {
		t.Error("PutDated err = nil")
	}
}

func TestGet_GivenABadDocument_ThenAnError(t *testing.T) {
	ok := `"inputHash":{"stringValue":"h"},"madeAt":{"timestampValue":"2026-12-27T13:00:00Z"},"forecast":{"stringValue":"{}"}`
	for name, answer := range map[string]string{
		"not JSON":        `nope`,
		"no summary":      `{"fields":{` + ok + `}}`,
		"summary not set": `{"fields":{"summary":{"stringValue":"[1]"},` + ok + `}}`,
		"unknown field":   `{"fields":{"summary":{"stringValue":"{\"extra\":1}"},` + ok + `}}`,
		"bad madeAt":      `{"fields":{"summary":{"stringValue":"{}"},"inputHash":{"stringValue":"h"},"madeAt":{"timestampValue":"today"},"forecast":{"stringValue":"{}"}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			f, store := newFake(t)
			f.answer = answer
			if _, found, err := store.Get(context.Background(), "sk1-a"); err == nil || found {
				t.Errorf("Get = found %v, %v; want an error", found, err)
			}
		})
	}
}

func TestGetDated_GivenABadDocument_ThenAnError(t *testing.T) {
	ok := `"summary":{"stringValue":"{}"},"inputHash":{"stringValue":"h"},"madeAt":{"timestampValue":"2026-12-27T13:00:00Z"}`
	for name, answer := range map[string]string{
		"no avoid list":  `{"fields":{` + ok + `}}`,
		"bad avoid list": `{"fields":{"avoid":{"stringValue":"{}"},` + ok + `}}`,
		"no summary":     `{"fields":{"avoid":{"stringValue":"[]"}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			f, store := newFake(t)
			f.answer = answer
			if _, found, err := store.GetDated(context.Background(), "sk1-a", "2026-12-27"); err == nil || found {
				t.Errorf("GetDated = found %v, %v; want an error", found, err)
			}
		})
	}
}

func TestDated_GivenAKeyOrDateThatCantBeInADocumentID_ThenAnErrorWithoutACall(t *testing.T) {
	f, store := newFake(t)
	for _, c := range summarytest.BadDatedIDs {
		if _, _, err := store.GetDated(context.Background(), c.Key, c.Date); !isBadID(err) {
			t.Errorf("GetDated(%.20q, %q) err = %v", c.Key, c.Date, err)
		}
		if err := store.PutDated(context.Background(), summary.Point{}, summary.DatedCopy{ShareKey: c.Key, Date: c.Date}); !isBadID(err) {
			t.Errorf("PutDated(%.20q, %q) err = %v", c.Key, c.Date, err)
		}
	}
	if f.calls != 0 {
		t.Errorf("Firestore was called %d times, want 0", f.calls)
	}
}

func isBadID(err error) bool {
	return errors.Is(err, firestoresummaries.ErrBadKey) || errors.Is(err, firestoresummaries.ErrBadDate)
}

func TestGetPut_GivenAKeyThatIsNotADocumentID_ThenErrBadKeyWithoutACall(t *testing.T) {
	f, store := newFake(t)
	f.status = http.StatusTeapot // any call would fail differently
	for _, key := range []string{"", "a/b", "..", "__x__"} {
		if _, _, err := store.Get(context.Background(), key); !errors.Is(err, firestoresummaries.ErrBadKey) {
			t.Errorf("Get(%q) err = %v", key, err)
		}
		if err := store.Put(context.Background(), summary.Stored{ShareKey: key}); !errors.Is(err, firestoresummaries.ErrBadKey) {
			t.Errorf("Put(%q) err = %v", key, err)
		}
	}
}
