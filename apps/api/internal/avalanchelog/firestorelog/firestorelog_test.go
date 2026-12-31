package firestorelog_test

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avalanchelogtest"
	"medi/internal/avalanchelog/avcanlog"
	"medi/internal/avalanchelog/firestorelog"
	"medi/internal/firestorerest"
	"medi/internal/providers/avcan"
)

type raw = map[string]json.RawMessage

// fakeFirestore stands in for the parts of Firestore's REST API the adapter uses: commit with whole
// documents and field masks, batchGet, transactions that refuse a commit after another one's, and runQuery
// with a range on one text field, an order, a cursor, a limit and a field list.
type fakeFirestore struct {
	mu       sync.Mutex
	docs     map[string]raw
	commits  int
	begun    map[string]int
	status   int
	requests []string
	// reads counts the documents Firestore would bill: each one found, and each one asked for that isn't there.
	reads int
	// failReports refuses the commits that write reports, and dropReports takes them and forgets the reports.
	failReports, dropReports bool
}

func newFake(t *testing.T) (*fakeFirestore, *firestorelog.Store) {
	t.Helper()
	f := &fakeFirestore{docs: map[string]raw{}, begun: map[string]int{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return f, firestorelog.New(client)
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	_, action, _ := strings.Cut(r.URL.Path, "/documents:")
	f.requests = append(f.requests, action+" "+string(body))
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	switch action {
	case "beginTransaction":
		id := fmt.Sprint("tx", len(f.begun))
		f.begun[id] = f.commits
		_ = json.NewEncoder(w).Encode(map[string]string{"transaction": id})
	case "rollback":
		_, _ = w.Write([]byte(`{}`))
	case "batchGet":
		var in struct{ Documents []string }
		_ = json.Unmarshal(body, &in)
		var out []map[string]any
		f.reads += len(in.Documents)
		for _, name := range in.Documents {
			if doc, ok := f.docs[name]; ok {
				out = append(out, map[string]any{"found": map[string]any{"name": name, "fields": doc}})
			} else {
				out = append(out, map[string]any{"missing": name})
			}
		}
		_ = json.NewEncoder(w).Encode(out)
	case "commit":
		f.commit(w, body)
	case "runQuery":
		f.runQuery(w, body)
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

func (f *fakeFirestore) commit(w http.ResponseWriter, body []byte) {
	var in struct {
		Transaction string
		Writes      []struct {
			Update struct {
				Name   string
				Fields raw
			}
			UpdateMask *struct{ FieldPaths []string }
			Delete     string
		}
	}
	_ = json.Unmarshal(body, &in)
	if len(in.Writes) > 500 || len(body) > 10<<20 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if in.Transaction != "" && len(in.Writes) > 0 && f.begun[in.Transaction] != f.commits {
		w.WriteHeader(http.StatusConflict)
		return
	}
	for _, write := range in.Writes {
		if write.Delete != "" {
			delete(f.docs, write.Delete)
			continue
		}
		if strings.Contains(write.Update.Name, "/"+firestorelog.ReportCollection+"/") {
			if f.failReports {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			if f.dropReports {
				continue
			}
		}
		if write.UpdateMask == nil {
			f.docs[write.Update.Name] = write.Update.Fields
			continue
		}
		for _, path := range write.UpdateMask.FieldPaths {
			f.docs[write.Update.Name][path] = write.Update.Fields[path]
		}
	}
	if len(in.Writes) > 0 {
		f.commits++
	}
	_, _ = w.Write([]byte(`{}`))
}

type text struct{ StringValue, ReferenceValue string }

func (f *fakeFirestore) runQuery(w http.ResponseWriter, body []byte) {
	var in struct {
		StructuredQuery struct {
			From  []struct{ CollectionID string }
			Where struct {
				CompositeFilter struct {
					Filters []struct {
						FieldFilter struct {
							Field struct{ FieldPath string }
							Op    string
							Value text
						}
					}
				}
			}
			OrderBy []struct {
				Field     struct{ FieldPath string }
				Direction string
			}
			Select  *struct{ Fields []struct{ FieldPath string } }
			StartAt *struct{ Values []text }
			Limit   int
		}
	}
	_ = json.Unmarshal(body, &in)
	q := in.StructuredQuery
	filters := q.Where.CompositeFilter.Filters
	// A range on one field, in its own order, needs no composite index. Anything else would.
	if len(q.OrderBy) != 2 || q.OrderBy[0].Direction != "DESCENDING" || q.OrderBy[1].Direction != "DESCENDING" ||
		q.OrderBy[1].Field.FieldPath != "__name__" || len(filters) != 2 || q.Limit == 0 ||
		filters[0].FieldFilter.Field != q.OrderBy[0].Field || filters[1].FieldFilter.Field != q.OrderBy[0].Field {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	field := q.OrderBy[0].Field.FieldPath
	key := func(name string) string {
		var v text
		_ = json.Unmarshal(f.docs[name][field], &v)
		return v.StringValue
	}
	names := slices.SortedFunc(maps.Keys(f.docs), func(a, b string) int {
		return cmp.Or(strings.Compare(key(b), key(a)), strings.Compare(b, a))
	})
	out := []map[string]any{}
	for _, name := range names {
		k := key(name)
		if !strings.Contains(name, "/"+q.From[0].CollectionID+"/") || k < filters[0].FieldFilter.Value.StringValue || k > filters[1].FieldFilter.Value.StringValue {
			continue
		}
		if q.StartAt != nil {
			after := q.StartAt.Values
			if cmp.Or(strings.Compare(k, after[0].StringValue), strings.Compare(name, after[1].ReferenceValue)) >= 0 {
				continue
			}
		}
		fields := f.docs[name]
		if q.Select != nil {
			fields = raw{}
			for _, s := range q.Select.Fields {
				if v, ok := f.docs[name][s.FieldPath]; ok {
					fields[s.FieldPath] = v
				}
			}
		}
		if out = append(out, map[string]any{"document": map[string]any{"name": name, "fields": fields}}); len(out) == q.Limit {
			break
		}
	}
	f.reads += max(1, len(out))
	// Firestore indents its answers.
	answer := json.NewEncoder(w)
	answer.SetIndent("", "  ")
	_ = answer.Encode(append(out, map[string]any{"readTime": "2026-12-26T12:00:00Z"}))
}

func TestStore_Contract(t *testing.T) {
	avalanchelogtest.RunStoreContract(t, func(t *testing.T) avalanchelog.Store {
		_, store := newFake(t)
		return store
	})
}

func TestSave_WritesTheDocumentTheFeatureDocLists(t *testing.T) {
	fake, store := newFake(t)
	r := avalanchelogtest.Report("avcan", "abc", "2026-12-24")
	r.Latitude, r.Longitude = 51.99, -117.01
	if err := store.Save(context.Background(), []avalanchelog.Report{r}); err != nil {
		t.Fatal(err)
	}
	doc := fake.docs["projects/demo-medi/databases/(default)/documents/avalancheReports/avcan_abc"]
	for field, want := range map[string]string{
		"cellDay": `{"stringValue":"51_-118_2026-12-24"}`, "sourceDay": `{"stringValue":"avcan_2026-12-24"}`,
		"source": `{"stringValue":"avcan"}`, "sourceId": `{"stringValue":"abc"}`, "observedOn": `{"stringValue":"2026-12-24"}`,
	} {
		if string(doc[field]) != want {
			t.Errorf("%s = %s, want %s", field, doc[field], want)
		}
	}
	for _, absent := range []string{"caught", "killed", "removedAt", "postedAt"} {
		if _, ok := doc[absent]; ok {
			t.Errorf("%s is stored for a report without it", absent)
		}
	}
}

type submissions []avcan.Submission

func (s submissions) GetSubmissions(string, string) (avcan.SubmissionList, error) {
	return avcan.SubmissionList{Items: s}, nil
}

// "<" takes 6 bytes in JSON, so nothing a stranger posts is larger than these reports.
func TestNear_GivenAFullPageOfTheLargestReports_ThenAllComeBackOnce(t *testing.T) {
	long := strings.Repeat("<", 30_000)
	many := avcan.Codes(slices.Repeat([]string{long}, 30))
	var posted submissions
	for i := range 110 {
		s := avcan.Submission{SubmissionID: fmt.Sprint("r", i), Title: long, Region: long, Comments: long, Date: "2026-12-24", Activities: many, Instability: many}
		s.Location.Latitude, s.Location.Longitude = "51.3", "-117.52"
		for range 60 {
			s.Avalanches = append(s.Avalanches, avcan.SubmissionAvalanche{Size: avcan.Text(long), Elevation: long, Problem: long, StartedBy: many,
				Aspect: append(append(avcan.Codes{}, avalanchelog.Aspects...), many...)})
		}
		posted = append(posted, s)
	}
	batch, err := avcanlog.New(posted, func() time.Time { return avalanchelogtest.At }).Collect(context.Background(), "2026-12-19", "")
	if err != nil {
		t.Fatal(err)
	}
	fake, store := newFake(t)
	if err := store.Save(context.Background(), batch.Reports); err != nil {
		t.Fatal(err)
	}
	for name, doc := range fake.docs {
		if size, _ := json.MarshalIndent(doc, "", "  "); len(size) > firestorerest.MaxBodyBytes/3 {
			t.Fatalf("%s is %d bytes; one answer holds %d", name, len(size), firestorerest.MaxBodyBytes)
		}
	}
	got, err := store.Near(context.Background(), avalanchelogtest.Box, "2026-12-19", "2026-12-26", avalanchelog.Access{})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, r := range got {
		ids[r.SourceID] = true
	}
	if len(got) != 110 || len(ids) != 110 {
		t.Errorf("%d reports, %d different; want 110", len(got), len(ids))
	}
}

func TestMarks_ReadsOnlyTheShortFields(t *testing.T) {
	fake, store := newFake(t)
	if _, err := store.Marks(context.Background(), "avcan", "2026-12-19", "2026-12-26"); err != nil {
		t.Fatal(err)
	}
	if last := fake.requests[len(fake.requests)-1]; !strings.Contains(last, `"select"`) || strings.Contains(last, `"fieldPath":"text"`) {
		t.Errorf("query = %s", last)
	}
}

func TestStore_GivenAnErrorStatusOrABadID_ThenAnError(t *testing.T) {
	ctx := context.Background()
	fake, store := newFake(t)
	if err := store.Save(ctx, []avalanchelog.Report{avalanchelogtest.Report("avcan", "a/b", "2026-12-24")}); err == nil {
		t.Error("an ID with a slash: want an error")
	}
	fake.status = http.StatusInternalServerError
	_, nearErr := store.Near(ctx, avalanchelogtest.Box, "2026-12-19", "2026-12-26", avalanchelog.Access{})
	_, marksErr := store.Marks(ctx, "avcan", "2026-12-19", "2026-12-26")
	_, stateErr := store.State(ctx, "avcan")
	_, _, seasonErr := store.Season(ctx, "avcan", 2026, avalanchelog.Access{})
	_, detailsErr := store.Details(ctx, "avcan", []string{"a"}, avalanchelog.Access{})
	_, indexErr := store.IndexSeason(ctx, "avcan", 2026)
	for name, err := range map[string]error{
		"Near": nearErr, "Marks": marksErr, "State": stateErr, "Season": seasonErr, "Details": detailsErr, "IndexSeason": indexErr,
		"Save":        store.Save(ctx, []avalanchelog.Report{avalanchelogtest.Report("avcan", "a", "2026-12-24")}),
		"MarkRemoved": store.MarkRemoved(ctx, "avcan", []string{"a"}, avalanchelogtest.At),
		"UpdateState": store.UpdateState(ctx, "avcan", func(s avalanchelog.State) (avalanchelog.State, bool) { return s, true }),
	} {
		if err == nil {
			t.Errorf("%s: want an error for a 500", name)
		}
	}
}
