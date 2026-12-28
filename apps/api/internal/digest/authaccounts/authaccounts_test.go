package authaccounts

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func newTestAccounts(t *testing.T, handler http.HandlerFunc) *Accounts {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	a, err := New(Options{ProjectID: "demo-medi", BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestUserIDsSendsTheAdminLookupAndKeepsMatchingEmails(t *testing.T) {
	a := newTestAccounts(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/identitytoolkit.googleapis.com/v1/projects/demo-medi/accounts:lookup" {
			t.Errorf("request %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer owner" {
			t.Errorf("authorization %q", r.Header.Get("Authorization"))
		}
		var body map[string][]string
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &body); err != nil || !reflect.DeepEqual(body["email"], []string{"friend@example.com"}) {
			t.Errorf("body %s", raw)
		}
		_, _ = io.WriteString(w, `{"kind":"identitytoolkit#GetAccountInfoResponse","users":[
			{"localId":"uid-1","email":"Friend@Example.com"},
			{"localId":"uid-2","email":"other@example.com"},
			{"localId":"","email":"friend@example.com"}]}`)
	})
	ids, err := a.UserIDs(context.Background(), "friend@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ids, []string{"uid-1"}) {
		t.Fatalf("ids %v, want [uid-1]", ids)
	}
}

func TestUserIDsWithNoAccountIsEmpty(t *testing.T) {
	a := newTestAccounts(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"kind":"identitytoolkit#GetAccountInfoResponse"}`)
	})
	ids, err := a.UserIDs(context.Background(), "nobody@example.com")
	if err != nil || len(ids) != 0 {
		t.Fatalf("ids %v, err %v; want none and no error", ids, err)
	}
}

func TestUserIDsReturnsAnErrorForABadAnswer(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{
		"status":   func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
		"not json": func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "<html>") },
		"too large": func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"users":[],"x":"`+strings.Repeat("a", MaxBodyBytes)+`"}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := newTestAccounts(t, handler)
			if _, err := a.UserIDs(context.Background(), "friend@example.com"); err == nil {
				t.Fatal("want an error")
			}
		})
	}
}

func TestNewKeepsARealProjectAndTheEmulatorApart(t *testing.T) {
	tokens := fakeTokens{token: "sa-token"}
	if _, err := New(Options{ProjectID: "medi-prod", EmulatorHost: "127.0.0.1:9099", Tokens: tokens}); err == nil {
		t.Error("accepted a real project on the emulator")
	}
	if _, err := New(Options{ProjectID: "medi-prod"}); err == nil {
		t.Error("accepted a real project without a token source")
	}
	if _, err := New(Options{ProjectID: "demo-medi"}); err == nil {
		t.Error("accepted a demo- project with no emulator host")
	}
	a, err := New(Options{ProjectID: "demo-medi", EmulatorHost: "127.0.0.1:9099"})
	if err != nil {
		t.Fatal(err)
	}
	if a.lookup != "http://127.0.0.1:9099/identitytoolkit.googleapis.com/v1/projects/demo-medi/accounts:lookup" {
		t.Fatalf("lookup URL %q", a.lookup)
	}
	a, err = New(Options{ProjectID: "medi-prod", Tokens: tokens})
	if err != nil {
		t.Fatal(err)
	}
	if a.lookup != "https://identitytoolkit.googleapis.com/v1/projects/medi-prod/accounts:lookup" {
		t.Fatalf("lookup URL %q", a.lookup)
	}
}

type fakeTokens struct {
	token string
	err   error
}

func (f fakeTokens) Token(context.Context) (string, error) { return f.token, f.err }

func TestUserIDsForARealProjectSendsTheServiceAccountToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/projects/medi-prod/accounts:lookup" {
			t.Errorf("path %q", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer sa-token" {
			t.Errorf("authorization %q", r.Header.Get("Authorization"))
		}
		_, _ = io.WriteString(w, `{"users":[{"localId":"uid-1","email":"friend@example.com"}]}`)
	}))
	t.Cleanup(server.Close)
	a, err := New(Options{ProjectID: "medi-prod", Tokens: fakeTokens{token: "sa-token"}, BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	ids, err := a.UserIDs(context.Background(), "friend@example.com")
	if err != nil || !reflect.DeepEqual(ids, []string{"uid-1"}) {
		t.Fatalf("ids %v, err %v", ids, err)
	}
}

func TestUserIDsMakesNoCallWithoutAToken(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	t.Cleanup(server.Close)
	a, err := New(Options{ProjectID: "medi-prod", Tokens: fakeTokens{err: errors.New("metadata server answered 404")}, BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.UserIDs(context.Background(), "friend@example.com"); err == nil || called {
		t.Fatalf("err %v, called %v; want an error and no call", err, called)
	}
}
