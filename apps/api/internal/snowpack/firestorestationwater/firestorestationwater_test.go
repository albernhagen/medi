package firestorestationwater_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/snowpack"
	"medi/internal/snowpack/firestorestationwater"
)

const documents = "projects/demo-medi/databases/(default)/documents"

// fakeFirestore stands in for commit (update writes) and a runQuery with a range of document names. Documents
// are keyed by their full name.
type fakeFirestore struct {
	mu      sync.Mutex
	docs    map[string]json.RawMessage
	status  int
	queries int
	body    string // answers a query when set
}

func newFake(t *testing.T) (*fakeFirestore, *firestorestationwater.Store) {
	t.Helper()
	f := &fakeFirestore{docs: map[string]json.RawMessage{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return f, firestorestationwater.New(client, func() time.Time { return time.Date(2026, 12, 30, 13, 0, 0, 0, time.UTC) })
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	switch r.URL.Path {
	case "/v1/" + documents + ":commit":
		var body struct {
			Writes []struct {
				Update struct {
					Name   string          `json:"name"`
					Fields json.RawMessage `json:"fields"`
				} `json:"update"`
			} `json:"writes"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		for _, wr := range body.Writes {
			f.docs[wr.Update.Name] = wr.Update.Fields
		}
		_, _ = w.Write([]byte(`{}`))
	case "/v1/" + documents + ":runQuery":
		f.queries++
		if f.body != "" {
			_, _ = w.Write([]byte(f.body))
			return
		}
		var body struct {
			StructuredQuery struct {
				From  []struct{ CollectionID string }
				Where struct {
					CompositeFilter struct {
						Filters []struct {
							FieldFilter struct {
								Field struct{ FieldPath string }
								Op    string
								Value struct{ ReferenceValue string }
							}
						}
					}
				}
				Limit int
			}
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		q := body.StructuredQuery
		var names []string
		for name := range f.docs {
			keep := strings.HasPrefix(name, documents+"/"+q.From[0].CollectionID+"/")
			for _, filter := range q.Where.CompositeFilter.Filters {
				ff := filter.FieldFilter
				keep = keep && ff.Field.FieldPath == "__name__" &&
					(ff.Op == "GREATER_THAN_OR_EQUAL" && name >= ff.Value.ReferenceValue ||
						ff.Op == "LESS_THAN_OR_EQUAL" && name <= ff.Value.ReferenceValue)
			}
			if keep {
				names = append(names, name)
			}
		}
		slices.Sort(names)
		answer := []map[string]any{{"readTime": "2026-12-30T13:00:00Z"}}
		for _, name := range names[:min(len(names), q.Limit)] {
			answer = append(answer, map[string]any{"document": map[string]any{"name": name, "fields": f.docs[name]}})
		}
		_ = json.NewEncoder(w).Encode(answer)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func reading(date string, mm float64) snowpack.DailyReading {
	day, _ := time.Parse(time.DateOnly, date)
	return snowpack.DailyReading{Date: date, WaterMM: mm, ReadAt: day.Add(30 * time.Hour)}
}

func TestPut_WritesOneDocumentPerStationAndDayAndARerunReplacesIt(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	if err := store.Put(ctx, "AB", "05BB803", []snowpack.DailyReading{reading("2026-12-29", 176), reading("2026-12-30", 178)}); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, "AB", "05BB803", []snowpack.DailyReading{reading("2026-12-30", 179)}); err != nil {
		t.Fatal(err)
	}
	if len(f.docs) != 2 {
		t.Fatalf("docs = %v, want 2", f.docs)
	}
	var got map[string]map[string]any
	if err := json.Unmarshal(f.docs[documents+"/stationSnowWater/AB_05BB803_2026-12-30"], &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]map[string]any{
		"waterMm":    {"doubleValue": 179.0},
		"readAt":     {"timestampValue": "2026-12-31T06:00:00Z"},
		"recordedAt": {"timestampValue": "2026-12-30T13:00:00Z"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("document = %v, want %v", got, want)
	}
}

func TestRange_ReturnsOneStationsDaysInOneQuery(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	// Neighbours in document ID order: another station, another season, and the season's own first and last day.
	for id, days := range map[string][]snowpack.DailyReading{
		"05BB803": {reading("2026-09-30", 0), reading("2026-10-01", 1), reading("2026-12-30", 179), reading("2027-09-30", 3), reading("2027-10-01", 4)},
		"05BB802": {reading("2026-12-30", 50)},
		"05BB804": {reading("2026-12-30", 60)},
	} {
		if err := store.Put(ctx, "AB", id, days); err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.Range(ctx, "AB", "05BB803", "2026-10-01", "2027-09-30")
	if err != nil {
		t.Fatal(err)
	}
	want := []snowpack.DailyReading{reading("2026-10-01", 1), reading("2026-12-30", 179), reading("2027-09-30", 3)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if f.queries != 1 {
		t.Errorf("queries = %d, want 1", f.queries)
	}
	if none, err := store.Range(ctx, "AB", "05AA817", "2026-10-01", "2027-09-30"); err != nil || len(none) != 0 {
		t.Errorf("a station with nothing saved = %v, %v; want none", none, err)
	}
}

func TestStore_RefusesABadIDAndReportsFirestoreErrors(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	for name, put := range map[string]error{
		"bad date":    store.Put(ctx, "AB", "05BB803", []snowpack.DailyReading{{Date: "../x"}}),
		"slash in id": store.Put(ctx, "AB", "05/803", []snowpack.DailyReading{reading("2026-12-30", 1)}),
		"no station":  store.Put(ctx, "AB", "", []snowpack.DailyReading{reading("2026-12-30", 1)}),
	} {
		if put == nil {
			t.Errorf("%s was written", name)
		}
	}
	if _, err := store.Range(ctx, "AB", "05BB803", "soon", "2027-09-30"); err == nil {
		t.Error("a bad date was read")
	}
	for name, body := range map[string]string{
		"not JSON":  `<html>`,
		"an error":  `[{"error":{"code":400}}]`,
		"no water":  `[{"document":{"name":"` + documents + `/stationSnowWater/AB_05BB803_2026-12-30","fields":{}}}]`,
		"other doc": `[{"document":{"name":"x","fields":{"waterMm":{"doubleValue":1}}}}]`,
	} {
		f.body = body
		if _, err := store.Range(ctx, "AB", "05BB803", "2026-10-01", "2027-09-30"); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	f.status = http.StatusServiceUnavailable
	_, readErr := store.Range(ctx, "AB", "05BB803", "2026-10-01", "2027-09-30")
	writeErr := store.Put(ctx, "AB", "05BB803", []snowpack.DailyReading{reading("2026-12-30", 1)})
	for _, err := range []error{readErr, writeErr} {
		var se *firestorerest.StatusError
		if !errors.As(err, &se) || se.Status != http.StatusServiceUnavailable {
			t.Errorf("err = %v, want Firestore's 503", err)
		}
	}
}
