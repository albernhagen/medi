package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/digest"
	"medi/internal/digest/smtpmail"
	"medi/internal/firestorerest"
)

type fakeRunner struct {
	report digest.Report
	err    error
	ran    bool
}

func (f *fakeRunner) Run(context.Context) (digest.Report, error) {
	f.ran = true
	return f.report, f.err
}

func env(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

const testUserAgent = "medi-test (+https://example.com)"

var localEnv = env(map[string]string{"FIRESTORE_EMULATOR_HOST": "127.0.0.1:8081", "FIREBASE_AUTH_EMULATOR_HOST": "127.0.0.1:9099", "MEDI_APP_USERAGENT": testUserAgent})

// zoneless finds no avalanche zone anywhere, so no digest waits for a forecast.
type zoneless struct{}

func (zoneless) Forecast(context.Context, float64, float64) (digest.AvalancheForecast, error) {
	return digest.AvalancheForecast{}, digest.ErrNoAvalanche
}

func TestRunRefusesBadSettingsBeforeSending(t *testing.T) {
	cases := map[string]struct {
		args   []string
		getenv func(string) string
		want   string
	}{
		"no project":    {nil, localEnv, "-project is required"},
		"real project":  {[]string{"-project", "medi-prod"}, localEnv, "not a demo- project"},
		"no emulators":  {[]string{"-project", "demo-medi"}, env(nil), "FIRESTORE_EMULATOR_HOST"},
		"no auth emu":   {[]string{"-project", "demo-medi"}, env(map[string]string{"FIRESTORE_EMULATOR_HOST": "x:1"}), "FIREBASE_AUTH_EMULATOR_HOST"},
		"stray command": {[]string{"-project", "demo-medi", "send"}, localEnv, "usage"},
		"zero cap":      {[]string{"-project", "demo-medi", "-send-cap", "0"}, localEnv, "-send-cap must be 1 to 100"},
		"bad address": {[]string{"-project", "demo-medi"}, env(map[string]string{"FIRESTORE_EMULATOR_HOST": "x:1", "FIREBASE_AUTH_EMULATOR_HOST": "x:2",
			"MEDI_APP_USERAGENT": testUserAgent, "MEDI_PUBLIC_URL": "medi.example"}), "MEDI_PUBLIC_URL"},
		"cap too big":   {[]string{"-project", "demo-medi", "-send-cap", "101"}, localEnv, "-send-cap must be 1 to 100"},
		"no user agent": {[]string{"-project", "demo-medi"}, env(map[string]string{"FIRESTORE_EMULATOR_HOST": "x:1", "FIREBASE_AUTH_EMULATOR_HOST": "x:2"}), "MEDI_APP_USERAGENT"},
		"midnight cutoff": {[]string{"-project", "demo-medi"}, env(map[string]string{"FIRESTORE_EMULATOR_HOST": "x:1", "FIREBASE_AUTH_EMULATOR_HOST": "x:2",
			"MEDI_APP_USERAGENT": testUserAgent, "MEDI_DIGEST_SCHEDULE_END": "00:00"}), "can't be 00:00"},
		"other zone": {[]string{"-project", "demo-medi"}, env(map[string]string{"FIRESTORE_EMULATOR_HOST": "x:1", "FIREBASE_AUTH_EMULATOR_HOST": "x:2",
			"MEDI_APP_USERAGENT": testUserAgent, "MEDI_DIGEST_SCHEDULE_TIMEZONE": "UTC"}), "MEDI_DIGEST_SCHEDULE_TIMEZONE"},
		"bad cutoff": {[]string{"-project", "demo-medi"}, env(map[string]string{"FIRESTORE_EMULATOR_HOST": "x:1", "FIREBASE_AUTH_EMULATOR_HOST": "x:2",
			"MEDI_APP_USERAGENT": testUserAgent, "MEDI_DIGEST_SCHEDULE_END": "7:30am"}), "MEDI_DIGEST_SCHEDULE_END"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var stderr bytes.Buffer
			opened := false
			code := run(c.args, c.getenv, io.Discard, &stderr, func(settings) (runner, error) {
				opened = true
				return &fakeRunner{}, nil
			})
			if code != 2 || opened || !strings.Contains(stderr.String(), c.want) {
				t.Fatalf("code %d, opened %v, stderr %q", code, opened, stderr.String())
			}
		})
	}
}

func TestRunRefusesANonLocalSMTPServer(t *testing.T) {
	var stderr bytes.Buffer
	code := run([]string{"-project", "demo-medi", "-smtp", "smtp.gmail.com:587"}, localEnv, io.Discard, &stderr, newService)
	if code != 2 || !strings.Contains(stderr.String(), "not a local Mailpit") {
		t.Fatalf("code %d, stderr %q", code, stderr.String())
	}
}

func TestRunReportsAndExitsOneWhenAnyFailed(t *testing.T) {
	for name, c := range map[string]struct {
		r    *fakeRunner
		code int
	}{
		"all sent":   {&fakeRunner{report: digest.Report{Invited: 2, Sent: 2}}, 0},
		"one failed": {&fakeRunner{report: digest.Report{Invited: 2, Sent: 1, Failed: 1}}, 1},
		"no start":   {&fakeRunner{err: errors.New("read the invite list: firestore answered 500")}, 1},
		"cap hit":    {&fakeRunner{report: digest.Report{Invited: 3, Sent: 2, CapReached: true}}, 1},
		"waiting":    {&fakeRunner{report: digest.Report{Invited: 2, Sent: 1, Waiting: 1}}, 0},
		"late":       {&fakeRunner{report: digest.Report{Invited: 1, Sent: 1, Late: 1}}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run([]string{"-project", "demo-medi"}, localEnv, &stdout, &stderr, func(settings) (runner, error) { return c.r, nil })
			if code != c.code || !c.r.ran || !strings.Contains(stdout.String(), "invited in project demo-medi") {
				t.Fatalf("code %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
			}
		})
	}
}

func TestRunReadsTheCutoff(t *testing.T) {
	for name, c := range map[string]struct {
		end  string
		want time.Duration
	}{
		"default": {"", 7*time.Hour + 30*time.Minute},
		"set":     {"08:15", 8*time.Hour + 15*time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			var got settings
			getenv := env(map[string]string{"FIRESTORE_EMULATOR_HOST": "x:1", "FIREBASE_AUTH_EMULATOR_HOST": "x:2",
				"MEDI_APP_USERAGENT": testUserAgent, "MEDI_DIGEST_SCHEDULE_END": c.end})
			code := run([]string{"-project", "demo-medi"}, getenv, io.Discard, io.Discard, func(s settings) (runner, error) {
				got = s
				return &fakeRunner{}, nil
			})
			if code != 0 || got.cutoff != c.want {
				t.Fatalf("code %d, cutoff %v, want %v", code, got.cutoff, c.want)
			}
		})
	}
}

func TestRunPrintsLateSends(t *testing.T) {
	var stdout bytes.Buffer
	r := &fakeRunner{report: digest.Report{Invited: 2, Sent: 2, Late: 1}}
	run([]string{"-project", "demo-medi"}, localEnv, &stdout, io.Discard, func(settings) (runner, error) { return r, nil })
	if !strings.Contains(stdout.String(), "1 sent past the cutoff without an avalanche forecast, with a note.") {
		t.Fatalf("stdout %q", stdout.String())
	}
}

// fakeForecasts gives every area the same forecast, so the end-to-end test makes no forecast calls.
type fakeForecasts struct{}

func (fakeForecasts) For(context.Context, digest.Area) (digest.Forecast, error) {
	return digest.Forecast{Summary: "Snow arrives tonight."}, nil
}

// withFakeForecasts is newService with fakeForecasts in place of the live sources.
func withFakeForecasts(s settings) (runner, error) {
	mailer, err := smtpmail.New(s.smtp, s.from, time.Now)
	if err != nil {
		return nil, err
	}
	client, err := firestorerest.New(firestorerest.Options{ProjectID: s.project, EmulatorHost: s.firestore})
	if err != nil {
		return nil, err
	}
	return wire(s, client, fakeForecasts{}, zoneless{}, mailer)
}

// TestRunEndToEnd wires the real adapters to a fake Firestore and Auth emulator and a fake SMTP
// server: two invited users with areas get one email each; an invited user without areas and a
// user with areas who is no longer invited get none. A second run finds the sent records and sends
// nothing.
func TestRunEndToEnd(t *testing.T) {
	var mu sync.Mutex
	claimed := map[string]bool{}
	emulator := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const docs = "/v1/projects/demo-medi/databases/(default)/documents/"
		switch {
		case r.Method == http.MethodPost && r.URL.Path == docs+"digestSent":
			mu.Lock()
			defer mu.Unlock()
			id := r.URL.Query().Get("documentId")
			if claimed[id] {
				w.WriteHeader(http.StatusConflict)
				_, _ = io.WriteString(w, `{"error":{"code":409,"status":"ALREADY_EXISTS"}}`)
				return
			}
			claimed[id] = true
			_, _ = io.WriteString(w, `{}`)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, docs+"digestSent/"):
			mu.Lock()
			defer mu.Unlock()
			if !claimed[strings.TrimPrefix(r.URL.Path, docs+"digestSent/")] {
				w.WriteHeader(http.StatusNotFound)
			}
		case r.Method == http.MethodGet && r.URL.Path == docs+"invites":
			_, _ = io.WriteString(w, `{"documents":[
				{"name":"x/invites/1","fields":{"email":{"stringValue":"a@example.com"}}},
				{"name":"x/invites/2","fields":{"email":{"stringValue":"b@example.com"}}},
				{"name":"x/invites/3","fields":{"email":{"stringValue":"noareas@example.com"}}}]}`)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/accounts:lookup"):
			var body struct{ Email []string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			uid := map[string]string{"a@example.com": "uid-a", "b@example.com": "uid-b", "noareas@example.com": "uid-n"}[body.Email[0]]
			_, _ = io.WriteString(w, `{"users":[{"localId":"`+uid+`","email":"`+body.Email[0]+`"}]}`)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, docs+"users/"):
			uid := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, docs+"users/"), "/areas")
			area := map[string]string{"uid-a": "Alta", "uid-b": "Berthoud Pass", "uid-gone": "Gone Peak"}[uid]
			if area == "" {
				_, _ = io.WriteString(w, `{}`)
				return
			}
			_, _ = io.WriteString(w, `{"documents":[{"name":"x/users/`+uid+`/areas/A1","fields":{
				"name":{"stringValue":"`+area+`"},"latitude":{"doubleValue":40.5},"longitude":{"doubleValue":-111.6},
				"placeName":{"stringValue":"Somewhere"},"createdAt":{"timestampValue":"2026-12-01T00:00:00Z"}}}]}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer emulator.Close()
	host := strings.TrimPrefix(emulator.URL, "http://")
	smtp := startSMTP(t)

	emulators := env(map[string]string{"FIRESTORE_EMULATOR_HOST": host, "FIREBASE_AUTH_EMULATOR_HOST": host, "MEDI_APP_USERAGENT": testUserAgent})
	var stdout, stderr bytes.Buffer
	code := run([]string{"-project", "demo-medi", "-smtp", smtp.addr}, emulators, &stdout, &stderr, withFakeForecasts)
	if code != 0 {
		t.Fatalf("code %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	got := smtp.recipients()
	if len(got) != 2 || got[0] != "<a@example.com>" || got[1] != "<b@example.com>" {
		t.Fatalf("recipients %v, want a and b once each", got)
	}
	if !strings.Contains(stdout.String(), "Sent 2 of 3 invited") || !strings.Contains(stdout.String(), "1 had no saved areas, 0 already had today's, 0 waiting for the avalanche forecast, 0 failed") {
		t.Fatalf("stdout %q", stdout.String())
	}

	stdout.Reset()
	code = run([]string{"-project", "demo-medi", "-smtp", smtp.addr}, emulators, &stdout, &stderr, withFakeForecasts)
	if code != 0 || len(smtp.recipients()) != 2 {
		t.Fatalf("second run: code %d, recipients %v, stdout %q", code, smtp.recipients(), stdout.String())
	}
	if !strings.Contains(stdout.String(), "Sent 0 of 3 invited") || !strings.Contains(stdout.String(), "2 already had today's") {
		t.Fatalf("second run stdout %q", stdout.String())
	}
}

type smtpServer struct {
	addr string
	mu   sync.Mutex
	to   []string
}

func (s *smtpServer) recipients() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.to...)
}

// startSMTP runs a minimal SMTP server on 127.0.0.1 that accepts everything and records each
// delivered message's recipient.
func startSMTP(t *testing.T) *smtpServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	s := &smtpServer{addr: ln.Addr().String()}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				r := bufio.NewReader(conn)
				say := func(l string) { _, _ = io.WriteString(conn, l+"\r\n") }
				say("220 fake")
				var to string
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					cmd := strings.TrimRight(line, "\r\n")
					switch {
					case strings.HasPrefix(cmd, "RCPT TO:"):
						to = strings.TrimPrefix(cmd, "RCPT TO:")
						say("250 OK")
					case cmd == "DATA":
						say("354 go")
						for {
							l, err := r.ReadString('\n')
							if err != nil || l == ".\r\n" {
								break
							}
						}
						s.mu.Lock()
						s.to = append(s.to, to)
						s.mu.Unlock()
						say("250 queued")
					case cmd == "QUIT":
						say("221 bye")
						return
					default:
						say("250 OK")
					}
				}
			}()
		}
	}()
	return s
}
