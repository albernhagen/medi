package httpclient

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewSendsUserAgent(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("User-Agent")
	}))
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	req.Header.Set("User-Agent", "caller-set")
	resp, err := New("medi-test (https://example.org/contact)").Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()

	if got != "medi-test (https://example.org/contact)" {
		t.Errorf("User-Agent = %q", got)
	}
	if req.Header.Get("User-Agent") != "caller-set" {
		t.Error("caller's request was modified")
	}
}

func TestNewHasATimeout(t *testing.T) {
	if got := New("medi-test").Timeout; got != Timeout {
		t.Errorf("Timeout = %v, want %v", got, Timeout)
	}
}
