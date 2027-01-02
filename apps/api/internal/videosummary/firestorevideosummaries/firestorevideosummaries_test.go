package firestorevideosummaries_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/videosummary"
	"medi/internal/videosummary/firestorevideosummaries"
)

func newStore(t *testing.T, h http.HandlerFunc) *firestorevideosummaries.Store {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(srv.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return firestorevideosummaries.New(client)
}

func TestPutThenGet(t *testing.T) {
	docs := map[string]string{}
	store := newStore(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch {
			raw, _ := io.ReadAll(r.Body)
			docs[r.URL.Path] = string(raw)
		}
		doc, ok := docs[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, doc)
	})
	ctx := context.Background()
	place := videosummary.Place{County: "San Juan County", State: "Colorado", Country: "US"}
	key := videosummary.Key("aaaaaaaaaa1", place)
	if _, found, err := store.Get(ctx, key); found || err != nil {
		t.Fatalf("Get before Put = %v, %v", found, err)
	}
	for i, content := range []videosummary.Content{
		{Takeaway: "Invented snow.", Storms: []videosummary.Storm{{When: "Jan 1", What: "One."}, {When: "Jan 3", What: "Two."}},
			Amounts: "An inch.", DependsOn: "The track.", Changed: "Slower.", WindAndTemperature: "Colder.", RestOfState: "Less up north."},
		{Takeaway: "Only a takeaway."},
		{Amounts: "Only a line."},
		{},
	} {
		want := videosummary.Summary{VideoID: "aaaaaaaaaa1", Place: place, Content: content, Format: videosummary.CurrentFormat, Failures: i, Refusal: "no words", FailedBefore: i + 1, MadeAt: time.Date(2026, 12, 30, 17, 0, 0, 0, time.UTC)}
		if i == 3 {
			want.Earlier = videosummary.Content{Takeaway: "The old wording.", Storms: []videosummary.Storm{{When: "Jan 1", What: "One."}}, Changed: "Slower."}
			want.EarlierFormat = 4
		}
		if err := store.Put(ctx, want); err != nil {
			t.Fatal(err)
		}
		if got, found, err := store.Get(ctx, key); err != nil || !found || !reflect.DeepEqual(got, want) {
			t.Errorf("Get = %+v, %v, %v; want %+v", got, found, err, want)
		}
	}
	if _, ok := docs["/v1/projects/demo-medi/databases/(default)/documents/videoSummaries/"+key]; !ok {
		t.Errorf("docs = %v", docs)
	}
}

// A document from before ADR-0273 has no format and no lines: it reads as format 0, never as an error.
func TestGetReadsAnOldDocument(t *testing.T) {
	store := newStore(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"fields":{"videoId":{"stringValue":"aaaaaaaaaa1"},"county":{"stringValue":"San Juan County"},"state":{"stringValue":"Colorado"},
"country":{"stringValue":"US"},"text":{"stringValue":"One invented paragraph."},"madeAt":{"timestampValue":"2026-12-30T17:00:00Z"},"failures":{"integerValue":"0"}}}`)
	})
	got, found, err := store.Get(context.Background(), "k")
	if err != nil || !found || got.Format != 0 || got.FailedBefore != 0 || got.Takeaway != "One invented paragraph." || got.Storms != nil {
		t.Errorf("Get = %+v, %v, %v", got, found, err)
	}
}

func TestFind(t *testing.T) {
	doc := func(key, failures string) string {
		return `{"found":{"name":"projects/demo-medi/databases/(default)/documents/videoSummaries/` + key + `","fields":{"videoId":{"stringValue":"aaaaaaaaaa1"},"county":{"stringValue":"Mineral County"},
"state":{"stringValue":"Colorado"},"country":{"stringValue":"US"},"text":{"stringValue":"Snow."},"madeAt":{"timestampValue":"2026-12-30T17:00:00Z"},"failures":{"integerValue":"` + failures + `"}}}}`
	}
	status := http.StatusOK
	store := newStore(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, ":batchGet") {
			t.Errorf("path = %s", r.URL.Path)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, "["+doc("a", "0")+","+doc("b", "x")+`,{"missing":"projects/demo-medi/databases/(default)/documents/videoSummaries/c"}]`)
	})
	got, err := store.Find(context.Background(), []string{"a", "b", "c"})
	if err != nil || len(got) != 1 || got["a"].Takeaway != "Snow." || got["a"].Place.County != "Mineral County" {
		t.Errorf("Find = %+v, %v; want the one that can be read", got, err)
	}
	status = http.StatusForbidden
	if _, err := store.Find(context.Background(), []string{"a"}); err == nil {
		t.Error("Find on a refusal: no error")
	}
}

func TestOfVideo(t *testing.T) {
	doc := func(county, failures string) string {
		return `{"document":{"fields":{"videoId":{"stringValue":"aaaaaaaaaa1"},"county":{"stringValue":"` + county + `"},"state":{"stringValue":"Colorado"},"country":{"stringValue":"US"},
"text":{"stringValue":""},"changed":{"stringValue":"Slower."},"format":{"integerValue":"2"},"madeAt":{"timestampValue":"2026-12-30T17:00:00Z"},"failures":{"integerValue":"` + failures + `"}}}}`
	}
	ctx := context.Background()
	for name, tc := range map[string]struct {
		status int
		answer string
		want   []string
		ok     bool
	}{
		"two, and one that can't be read": {200, "[" + doc("Mineral County", "0") + "," + doc("Bad County", "x") + "," + doc("Mesa County", "0") + "]", []string{"Mineral County", "Mesa County"}, true},
		"none":                            {200, `[{"readTime":"2026-12-30T17:00:00Z"}]`, nil, true},
		"an error in the answer":          {200, `[{"error":{"code":8}}]`, nil, false},
		"not JSON":                        {200, "x", nil, false},
		"a refusal":                       {403, "", nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			asked := ""
			store := newStore(t, func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				asked = r.Method + " " + r.URL.Path + " " + string(raw)
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.answer)
			})
			got, err := store.OfVideo(ctx, "aaaaaaaaaa1")
			var counties []string
			for _, s := range got {
				counties = append(counties, s.Place.County)
				if s.Changed != "Slower." || s.Format != 2 {
					t.Errorf("summary = %+v", s)
				}
			}
			if (err == nil) != tc.ok || !reflect.DeepEqual(counties, tc.want) {
				t.Errorf("OfVideo = %v, %v; want %v", counties, err, tc.want)
			}
			for _, want := range []string{"POST ", ":runQuery ", `"collectionId":"videoSummaries"`, `"fieldPath":"videoId"`, `"op":"EQUAL"`, `"stringValue":"aaaaaaaaaa1"`, `"limit":`} {
				if !strings.Contains(asked, want) {
					t.Errorf("asked %s, want %s in it", asked, want)
				}
			}
		})
	}
	if _, err := newStore(t, func(http.ResponseWriter, *http.Request) {}).OfVideo(ctx, "../x"); err != firestorevideosummaries.ErrBadKey {
		t.Errorf("OfVideo(../x) = %v", err)
	}
}

func TestPutProgressThenProgress(t *testing.T) {
	doc := ""
	store := newStore(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/videoSummaryRuns/aaaaaaaaaa1") {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.Method == http.MethodPatch {
			raw, _ := io.ReadAll(r.Body)
			doc = string(raw)
		}
		if doc == "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, doc)
	})
	ctx := context.Background()
	if got, err := store.Progress(ctx, "aaaaaaaaaa1"); got != (videosummary.Progress{}) || err != nil {
		t.Fatalf("Progress before = %+v, %v", got, err)
	}
	for _, want := range []videosummary.Progress{{Asks: 7, Waiting: 7}, {Areas: "print", Asks: 7}} {
		if err := store.PutProgress(ctx, "aaaaaaaaaa1", want); err != nil {
			t.Fatal(err)
		}
		if got, err := store.Progress(ctx, "aaaaaaaaaa1"); got != want || err != nil {
			t.Errorf("Progress = %+v, %v; want %+v", got, err, want)
		}
	}
	// From before ADR-0982.
	doc = `{"fields":{"areas":{"stringValue":"print"}}}`
	if got, err := store.Progress(ctx, "aaaaaaaaaa1"); got != (videosummary.Progress{Areas: "print"}) || err != nil {
		t.Errorf("Progress with no numbers = %+v, %v", got, err)
	}
	for _, doc = range []string{"{}", `{"fields":{"areas":{"stringValue":"a"},"asks":{"integerValue":"x"}}}`, `{"fields":{"areas":{"stringValue":"a"},"waiting":{"integerValue":"-1"}}}`} {
		if _, err := store.Progress(ctx, "aaaaaaaaaa1"); err == nil {
			t.Errorf("%s is no error", doc)
		}
	}
	if _, err := store.Progress(ctx, "../x"); err != firestorevideosummaries.ErrBadKey {
		t.Errorf("Progress(../x) = %v", err)
	}
	if err := store.PutProgress(ctx, "../x", videosummary.Progress{}); err != firestorevideosummaries.ErrBadKey {
		t.Errorf("PutProgress(../x) = %v", err)
	}
}

func TestBadAnswersAndKeysAreErrors(t *testing.T) {
	ctx := context.Background()
	for name, answer := range map[string]string{"not JSON": "x", "a missing field": `{"fields":{"videoId":{"stringValue":"a"}}}`,
		"a bad format": `{"fields":{"videoId":{"stringValue":"a"},"county":{"stringValue":""},"state":{"stringValue":"a"},"country":{"stringValue":"a"},"text":{"stringValue":""},` +
			`"madeAt":{"timestampValue":"2026-12-30T17:00:00Z"},"failures":{"integerValue":"0"},"format":{"integerValue":"x"}}}`,
		"a bad failedBefore": `{"fields":{"videoId":{"stringValue":"a"},"county":{"stringValue":""},"state":{"stringValue":"a"},"country":{"stringValue":"a"},"text":{"stringValue":""},` +
			`"madeAt":{"timestampValue":"2026-12-30T17:00:00Z"},"failures":{"integerValue":"0"},"failedBefore":{"integerValue":"-1"}}}`,
		"a bad earlierFormat": `{"fields":{"videoId":{"stringValue":"a"},"county":{"stringValue":""},"state":{"stringValue":"a"},"country":{"stringValue":"a"},"text":{"stringValue":""},` +
			`"madeAt":{"timestampValue":"2026-12-30T17:00:00Z"},"failures":{"integerValue":"0"},"earlierFormat":{"integerValue":"x"}}}`} {
		store := newStore(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, answer) })
		if _, _, err := store.Get(ctx, "k"); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	down := newStore(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	if _, _, err := down.Get(ctx, "k"); err == nil {
		t.Error("Get on a refusal: no error")
	}
	if err := down.Put(ctx, videosummary.Summary{VideoID: "aaaaaaaaaa1"}); err == nil {
		t.Error("Put on a refusal: no error")
	}
	if _, _, err := down.Get(ctx, "a/b"); err != firestorevideosummaries.ErrBadKey {
		t.Errorf("Get(a/b) = %v", err)
	}
	if err := down.Put(ctx, videosummary.Summary{VideoID: "../x"}); err != firestorevideosummaries.ErrBadKey {
		t.Errorf("Put(../x) = %v", err)
	}
}
