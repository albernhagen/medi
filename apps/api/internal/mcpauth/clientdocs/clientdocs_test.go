package clientdocs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestFetch_GivenTheSitesAnswer_ThenTheBodyOf200Only(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/ok":
			if r.Header.Get("User-Agent") != "medi (test)" || r.Header.Get("Accept") != "application/json" {
				t.Errorf("headers = %v", r.Header)
			}
			_, _ = w.Write([]byte(`{"client_id":"x"}`))
		case "/full":
			_, _ = w.Write([]byte(strings.Repeat("a", maxBytes)))
		case "/large":
			_, _ = w.Write([]byte(strings.Repeat("a", maxBytes+1)))
		case "/moved":
			http.Redirect(w, r, "/ok", http.StatusFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	f := New("medi (test)", nil)
	for path, size := range map[string]int{"/ok": 17, "/full": maxBytes, "/large": -1, "/moved": -1, "/missing": -1} {
		body, err := f.Fetch(context.Background(), server.URL+path)
		if (size < 0) != (err != nil) || (err == nil && len(body) != size) {
			t.Errorf("%s: %d bytes, %v", path, len(body), err)
		}
	}
	if len(paths) != 5 {
		t.Errorf("%d requests, want 5: the redirect was followed (%q)", len(paths), paths)
	}
}

// silent is a site that never answers.
type silent struct{}

func (silent) RoundTrip(r *http.Request) (*http.Response, error) {
	<-r.Context().Done()
	return nil, r.Context().Err()
}

func TestFetch_GivenASiteThatNeverAnswers_ThenGivesUpAfter5Seconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		if _, err := New("medi (test)", silent{}).Fetch(context.Background(), "https://claude.ai/client"); err == nil {
			t.Error("no error")
		}
		if waited := time.Since(start); waited != 5*time.Second {
			t.Errorf("waited %v, want 5s", waited)
		}
	})
}
