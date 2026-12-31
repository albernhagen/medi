package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"medi/internal/firestorerest"
)

func runWith(args []string, emulator string, connect func(firestorerest.Options) (*firestorerest.Client, error)) (int, string, string) {
	var stdout, stderr bytes.Buffer
	getenv := func(k string) string { return map[string]string{"FIRESTORE_EMULATOR_HOST": emulator}[k] }
	code := run(args, getenv, &stdout, &stderr, connect)
	return code, stdout.String(), stderr.String()
}

func TestBadSettingsExit2BeforeAnything(t *testing.T) {
	const emulator = "127.0.0.1:8081"
	for name, tc := range map[string]struct {
		args     []string
		emulator string
	}{
		"no project":                 {nil, emulator},
		"demo without the emulator":  {[]string{"-project", "demo-medi"}, ""},
		"real project with emulator": {[]string{"-project", "medi-prod-1"}, emulator},
		"not a project ID":           {[]string{"-project", "Not/A/Project"}, ""},
		"extra argument":             {[]string{"-project", "demo-medi", "x"}, emulator},
		"unknown flag":               {[]string{"-nope"}, emulator},
	} {
		code, _, _ := runWith(tc.args, tc.emulator, func(firestorerest.Options) (*firestorerest.Client, error) {
			t.Errorf("%s: connected", name)
			return nil, nil
		})
		if code != 2 {
			t.Errorf("%s: exit %d, want 2", name, code)
		}
	}
}

func TestARealProjectUsesTheServiceAccount(t *testing.T) {
	opts, problem := options("medi-prod-1", "")
	if problem != "" || opts.Tokens == nil || opts.EmulatorHost != "" || opts.ProjectID != "medi-prod-1" {
		t.Errorf("opts = %+v, problem = %q", opts, problem)
	}
}

func TestExitCode(t *testing.T) {
	area := func(lat string) string {
		return `{"document":{"name":"projects/demo-medi/databases/(default)/documents/users/u/areas/a","fields":{"latitude":` + lat + `,"longitude":{"doubleValue":-107.7}}}}`
	}
	for name, tc := range map[string]struct {
		areas  string
		status int
		code   int
		out    string
	}{
		"no areas":            {`[{"readTime":"2026-12-30T00:00:00Z"}]`, 200, 0, "0 points, 0 written, 0 kept"},
		"no saved forecast":   {"[" + area(`{"doubleValue":37.9}`) + "]", 200, 0, "1 points, 0 written, 0 kept, 1 with no saved forecast, 0 failed"},
		"an area with no lat": {"[" + area(`{"stringValue":"x"}`) + "]", 200, 1, "1 failed"},
		"Firestore refuses":   {"", 403, 1, "0 points"},
	} {
		t.Run(name, func(t *testing.T) {
			calls, recorded := 0, ""
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.WriteHeader(tc.status)
				if r.Method == http.MethodPatch && strings.HasSuffix(r.URL.Path, "/jobRuns/forecast_check") {
					body, _ := io.ReadAll(r.Body)
					recorded = string(body)
				}
				if calls == 1 {
					_, _ = w.Write([]byte(tc.areas))
				} else {
					_, _ = w.Write([]byte(`[{"readTime":"2026-12-30T00:00:00Z"}]`))
				}
			}))
			defer server.Close()
			code, out, logs := runWith([]string{"-project", "demo-medi"}, strings.TrimPrefix(server.URL, "http://"), firestorerest.New)
			// "Firestore refuses" also refuses the record, and the exit code stays the run's own.
			if want := fmt.Sprintf(`"worked":{"booleanValue":%v}`, tc.code == 0); !strings.Contains(recorded, want) {
				t.Errorf("recorded %q, want %s", recorded, want)
			}
			if code != tc.code || !strings.Contains(out, tc.out) {
				t.Errorf("exit %d, out %q, logs %q; want %d and %q", code, out, logs, tc.code, tc.out)
			}
		})
	}
}
