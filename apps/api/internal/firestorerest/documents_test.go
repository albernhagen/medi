package firestorerest_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"medi/internal/firestorerest"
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
