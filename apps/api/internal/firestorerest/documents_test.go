package firestorerest_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"medi/internal/firestorerest"
	"medi/internal/firestorerest/firestoretest"
)

func documentsClient(t *testing.T, answer http.HandlerFunc) *firestorerest.Client {
	t.Helper()
	server := httptest.NewServer(answer)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestGetDocumentsReadsInBatchesAndLeavesOutMissingOnes(t *testing.T) {
	calls := 0
	client := documentsClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		var ask struct {
			Documents []string
			Mask      struct{ FieldPaths []string }
		}
		_ = json.NewDecoder(r.Body).Decode(&ask)
		if !strings.HasSuffix(r.URL.Path, "/documents:batchGet") || len(ask.Documents) > 20 || len(ask.Mask.FieldPaths) != 1 || ask.Mask.FieldPaths[0] != "v" {
			t.Errorf("%s asked %+v", r.URL.Path, ask)
		}
		var out []string
		for _, name := range ask.Documents {
			switch {
			case strings.HasSuffix(name, "/d3"):
				out = append(out, fmt.Sprintf(`{"missing": %q}`, name))
			case strings.HasSuffix(name, "/d4"): // none of the masked fields
				out = append(out, fmt.Sprintf(`{"found": {"name": %q}}`, name))
			default:
				out = append(out, fmt.Sprintf(`{"found": {"name": %q, "fields": {"v": {"stringValue": %q}}}}`, name, name[strings.LastIndex(name, "/")+1:]))
			}
		}
		_, _ = fmt.Fprintf(w, "[%s]", strings.Join(out, ","))
	})
	ids := make([]string, 45)
	for i := range ids {
		ids[i] = fmt.Sprintf("d%d", i)
	}
	got, err := client.GetDocuments(context.Background(), "things", ids, "v")
	if err != nil {
		t.Fatal(err)
	}
	if _, has := got["d3"]; has || len(got) != 44 || calls != 3 || string(got["d4"]) != "{}" || !strings.Contains(string(got["d44"]), `"d44"`) {
		t.Errorf("%d documents after %d calls: %s", len(got), calls, got)
	}
}

func TestGetDocumentsFails(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
		id     string
	}{
		"refused":          {403, `[]`, "a"},
		"not json":         {200, `<html>`, "a"},
		"left out":         {200, `[{"readTime": "2026-12-30T00:00:00Z"}]`, "a"},
		"not a document":   {200, `[]`, "a/b"},
		"another document": {200, `[{"found": {"name": "projects/x/things/b", "fields": {}}}]`, "a"},
	} {
		client := documentsClient(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		})
		if got, err := client.GetDocuments(context.Background(), "things", []string{tc.id}); err == nil {
			t.Errorf("%s: got %v and no error", name, got)
		}
	}
}

func TestRangeReadsEveryDocumentBetweenTwoIDsAPageAtATime(t *testing.T) {
	docs := map[string]json.RawMessage{"others/a_05": json.RawMessage(`{}`), "things/a_08": json.RawMessage(`{"w": {"stringValue": "x"}}`)}
	for _, id := range []string{"a_01", "a_02", "a_03", "a_04", "a_05", "a_06", "a_07", "b_03"} {
		docs["things/"+id] = json.RawMessage(`{"v": {"mapValue": {"fields": {"0": {"stringValue": "` + id + `"}, "1": {"stringValue": "no"}}}}}`)
	}
	calls := 0
	client := documentsClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		firestoretest.AnswerRange(w, r, docs)
	})
	got, err := client.Range(context.Background(), "things", "a_02", "a_08", 3, "v.`0`")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, d := range got {
		ids = append(ids, d.ID)
	}
	if strings.Join(ids, " ") != "a_02 a_03 a_04 a_05 a_06 a_07 a_08" || calls != 3 {
		t.Errorf("read %v in %d calls, want a_02 to a_08 in 3", ids, calls)
	}
	if f := string(got[0].Fields); !strings.Contains(f, `"a_02"`) || strings.Contains(f, `"no"`) || string(got[6].Fields) != "{}" {
		t.Errorf("fields = %s and %s", f, got[6].Fields)
	}
	if got, err := client.Range(context.Background(), "things", "c", "d", 3); err != nil || len(got) != 0 {
		t.Errorf("an empty range = %v, %v", got, err)
	}
}

func TestRangeGivenAPageOverTheCapAsksForLess(t *testing.T) {
	docs := map[string]json.RawMessage{}
	for i := range 5 {
		docs[fmt.Sprintf("things/%d", i)] = json.RawMessage(`{"v": {"stringValue": "` + strings.Repeat("x", 400_000) + `"}}`)
	}
	client := documentsClient(t, func(w http.ResponseWriter, r *http.Request) { firestoretest.AnswerRange(w, r, docs) })
	if got, err := client.Range(context.Background(), "things", "0", "9", 5); err != nil || len(got) != 5 {
		t.Errorf("%d documents, %v; want 5", len(got), err)
	}
	docs["things/5"] = json.RawMessage(`{"v": {"stringValue": "` + strings.Repeat("x", firestorerest.MaxBodyBytes) + `"}}`)
	if _, err := client.Range(context.Background(), "things", "0", "9", 5); err == nil {
		t.Error("one document over the cap: no error")
	}
}

func TestRangeFails(t *testing.T) {
	const name = "projects/demo-medi/databases/(default)/documents/things/"
	for what, tc := range map[string]struct {
		status int
		answer string
	}{
		"refused":      {http.StatusForbidden, `[]`},
		"not JSON":     {http.StatusOK, `nope`},
		"an error":     {http.StatusOK, `[{"error": {"code": 13}}]`},
		"out of order": {http.StatusOK, `[{"document": {"name": "` + name + `b"}}, {"document": {"name": "` + name + `a"}}]`},
		"elsewhere":    {http.StatusOK, `[{"document": {"name": "projects/other/databases/(default)/documents/things/a"}}]`},
	} {
		client := documentsClient(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = fmt.Fprint(w, tc.answer)
		})
		// A page of 2 that never ends would ask for ever.
		if got, err := client.Range(context.Background(), "things", "a", "z", 2); err == nil {
			t.Errorf("%s: %v and no error", what, got)
		}
		if _, err := client.Range(context.Background(), "things", "a/b", "z", 2); err == nil {
			t.Error("a bad ID: no error")
		}
	}
}

// ExistsIn and IDsIn decide whether something may be written or deleted, so an answer that says neither yes nor
// no must be an error.
func TestExistsInAndIDsIn_GivenAnswers_ThenOnlyAClearOneCounts(t *testing.T) {
	const doc = "projects/medi/databases/(default)/documents/users/u1/areas/a1"
	var status int
	var body, path string
	var asked map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, asked = r.URL.Path, nil
		_ = json.NewDecoder(r.Body).Decode(&asked)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()
	c, err := firestorerest.New(firestorerest.Options{ProjectID: "medi", BaseURL: server.URL + "/v1/", Tokens: firestorerest.StaticToken("t")})
	if err != nil {
		t.Fatal(err)
	}
	ctx, tx := context.Background(), firestorerest.Tx{ID: "tx1"}
	for _, tc := range []struct {
		status int
		body   string
		want   bool
		fails  bool
	}{
		{200, `[{"found":{"name":"` + doc + `"}}]`, true, false},
		{200, `[{"missing":"` + doc + `"}]`, false, false},
		{200, `[]`, false, true},
		{200, `{}`, false, true},
		{500, ``, false, true},
	} {
		status, body = tc.status, tc.body
		got, err := c.ExistsIn(ctx, tx, "users", "u1", "areas", "a1")
		if got != tc.want || (err != nil) != tc.fails {
			t.Errorf("ExistsIn %d %s = %v, %v", tc.status, tc.body, got, err)
		}
		if asked["transaction"] != "tx1" {
			t.Errorf("asked %v without the transaction", asked)
		}
	}
	for _, tc := range []struct {
		status int
		body   string
		want   string
		fails  bool
	}{
		{200, `[{"document":{"name":"` + doc + `/notes/n1"}},{"document":{"name":"` + doc + `/notes/n2"}},{"readTime":"x"}]`, "n1,n2", false},
		{200, `[{"readTime":"x"}]`, "", false},
		{200, `[]`, "", true},
		{200, `{}`, "", true},
		{200, `[{"error":{"code":13}}]`, "", true},
		{200, `[{"document":{"name":"` + doc + `/other/n1"}}]`, "", true},
		{500, ``, "", true},
	} {
		status, body = tc.status, tc.body
		got, err := c.IDsIn(ctx, tx, 5, "notes", "users", "u1", "areas", "a1")
		if strings.Join(got, ",") != tc.want || (err != nil) != tc.fails {
			t.Errorf("IDsIn %d %s = %v, %v", tc.status, tc.body, got, err)
		}
		if asked["transaction"] != "tx1" || path != "/v1/"+doc+":runQuery" {
			t.Errorf("asked %s with %v", path, asked)
		}
	}
	status, body = http.StatusConflict, ``
	_, existsErr := c.ExistsIn(ctx, tx, "users", "u1")
	_, idsErr := c.IDsIn(ctx, tx, 5, "areas", "users", "u1")
	if !errors.Is(existsErr, firestorerest.ErrContention) || !errors.Is(idsErr, firestorerest.ErrContention) {
		t.Errorf("409: %v, %v; want ErrContention", existsErr, idsErr)
	}
}
