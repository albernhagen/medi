package nws

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientSendsUserAgent(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("User-Agent")
		_, _ = w.Write([]byte("{}"))
	}))
	defer srv.Close()

	c := NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test (https://example.org/contact)")
	c.baseURL = srv.URL
	// The decoded result doesn't matter; the header the server saw does.
	_, _ = c.GetPoint(1, 2)

	if got != "medi-test (https://example.org/contact)" {
		t.Errorf("User-Agent = %q", got)
	}
}

func TestClientReports404AsNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"title":"Data Unavailable For Requested Point"}`, http.StatusNotFound)
	}))
	defer srv.Close()

	c := NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test")
	c.baseURL = srv.URL
	if _, err := c.GetPoint(51.18, -115.57); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetPoint error = %v, want ErrNotFound", err)
	}
	if _, err := c.GetAreaForecastDiscussion("XXX"); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetAreaForecastDiscussion error = %v, want ErrNotFound", err)
	}
}

func TestClientKeepsProductTextExactly(t *testing.T) {
	text := "\n.SYNOPSIS...\n  a  b\n\n 1   2\n"
	body, _ := json.Marshal(map[string]string{"productText": text})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	c := NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test")
	c.baseURL = srv.URL
	resp, err := c.GetAreaForecastDiscussion("GJT")
	if err != nil {
		t.Fatal(err)
	}
	if resp.ProductText != text {
		t.Errorf("ProductText = %q, want %q", resp.ProductText, text)
	}
}
