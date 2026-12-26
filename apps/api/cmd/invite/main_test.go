package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeStore struct {
	emails map[string]bool
	err    error
}

func (f *fakeStore) Add(_ context.Context, email string) error {
	if f.err != nil {
		return f.err
	}
	f.emails[email] = true
	return nil
}

func (f *fakeStore) Remove(_ context.Context, email string) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	had := f.emails[email]
	delete(f.emails, email)
	return had, nil
}

func (f *fakeStore) List(context.Context) ([]string, error) {
	var out []string
	for e := range f.emails {
		out = append(out, e)
	}
	return out, f.err
}

type result struct {
	code           int
	stdout, stderr string
	opened         *target
}

func invoke(t *testing.T, s *fakeStore, env map[string]string, args ...string) result {
	t.Helper()
	var stdout, stderr bytes.Buffer
	var opened *target
	open := func(tg target, _ func(string) string) (store, error) {
		opened = &tg
		return s, nil
	}
	code := run(args, func(k string) string { return env[k] }, &stdout, &stderr, open)
	return result{code: code, stdout: stdout.String(), stderr: stderr.String(), opened: opened}
}

var emulator = map[string]string{"FIRESTORE_EMULATOR_HOST": "127.0.0.1:8081"}

func TestRun_GivenNoProject_ThenStopsWithAnErrorAndChangesNothing(t *testing.T) {
	for name, args := range map[string][]string{
		"add":           {"add", "friend@example.com"},
		"remove":        {"remove", "friend@example.com"},
		"list":          {"list"},
		"blank project": {"-project", " ", "add", "friend@example.com"},
	} {
		t.Run(name, func(t *testing.T) {
			s := &fakeStore{emails: map[string]bool{"friend@example.com": true}}
			r := invoke(t, s, emulator, args...)
			if r.code == 0 || !strings.Contains(r.stderr, "-project is required") {
				t.Errorf("code = %d, stderr = %q", r.code, r.stderr)
			}
			if r.opened != nil {
				t.Error("the store was opened")
			}
			if len(s.emails) != 1 || !s.emails["friend@example.com"] {
				t.Errorf("emails = %v, want unchanged", s.emails)
			}
		})
	}
}

func TestRun_GivenAddRemoveAndList_ThenChangesTheListAndNamesTheProject(t *testing.T) {
	s := &fakeStore{emails: map[string]bool{}}
	r := invoke(t, s, emulator, "-project", "demo-medi", "add", " Friend@Example.com ")
	if r.code != 0 || !s.emails["friend@example.com"] {
		t.Fatalf("add: code = %d, emails = %v, stderr = %q", r.code, s.emails, r.stderr)
	}
	if !strings.Contains(r.stdout, "project demo-medi") || !strings.Contains(r.stdout, "127.0.0.1:8081") {
		t.Errorf("add output %q does not name the project and emulator", r.stdout)
	}

	r = invoke(t, s, emulator, "-project", "demo-medi", "list")
	if r.code != 0 || !strings.Contains(r.stdout, "friend@example.com\n") || !strings.Contains(r.stdout, "1 invited in project demo-medi") {
		t.Errorf("list: code = %d, stdout = %q", r.code, r.stdout)
	}

	r = invoke(t, s, emulator, "-project", "demo-medi", "remove", "friend@example.com")
	if r.code != 0 || s.emails["friend@example.com"] || !strings.Contains(r.stdout, "Removed") || !strings.Contains(r.stdout, "project demo-medi") {
		t.Errorf("remove: code = %d, stdout = %q, emails = %v", r.code, r.stdout, s.emails)
	}

	r = invoke(t, s, emulator, "-project", "demo-medi", "remove", "friend@example.com")
	if r.code != 0 || !strings.Contains(r.stdout, "was not invited") {
		t.Errorf("remove again: code = %d, stdout = %q", r.code, r.stdout)
	}
}

func TestRun_GivenBadArguments_ThenChangesNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		env  map[string]string
		args []string
	}{
		"not an email":            {emulator, []string{"-project", "demo-medi", "add", "friend"}},
		"two @":                   {emulator, []string{"-project", "demo-medi", "add", "a@b@example.com"}},
		"a space":                 {emulator, []string{"-project", "demo-medi", "add", "a b@example.com"}},
		"no email":                {emulator, []string{"-project", "demo-medi", "add"}},
		"unknown command":         {emulator, []string{"-project", "demo-medi", "drop", "friend@example.com"}},
		"no command":              {emulator, []string{"-project", "demo-medi"}},
		"emulator, real project":  {emulator, []string{"-project", "medi-prod", "add", "friend@example.com"}},
		"no emulator, demo-":      {nil, []string{"-project", "demo-medi", "add", "friend@example.com"}},
		"list with extra":         {emulator, []string{"-project", "demo-medi", "list", "x"}},
		"email over 254 chars":    {emulator, []string{"-project", "demo-medi", "add", strings.Repeat("a", 250) + "@example.com"}},
		"unknown flag":            {emulator, []string{"-projekt", "demo-medi", "list"}},
		"remove with two emails":  {emulator, []string{"-project", "demo-medi", "remove", "a@example.com", "b@example.com"}},
		"add with an empty email": {emulator, []string{"-project", "demo-medi", "add", " "}},
	} {
		t.Run(name, func(t *testing.T) {
			s := &fakeStore{emails: map[string]bool{}}
			r := invoke(t, s, tc.env, tc.args...)
			if r.code == 0 {
				t.Errorf("code = 0, stdout = %q", r.stdout)
			}
			if r.opened != nil || len(s.emails) != 0 {
				t.Errorf("opened = %v, emails = %v, want nothing changed", r.opened, s.emails)
			}
		})
	}
}

func TestRun_GivenTheStoreFails_ThenNonZeroAndNamesTheProject(t *testing.T) {
	s := &fakeStore{emails: map[string]bool{}, err: errors.New("firestore answered 503")}
	r := invoke(t, s, emulator, "-project", "demo-medi", "add", "friend@example.com")
	if r.code != 1 || !strings.Contains(r.stderr, "project demo-medi") {
		t.Errorf("code = %d, stderr = %q", r.code, r.stderr)
	}
}

func TestNewStore_GivenARealProjectWithoutAToken_ThenError(t *testing.T) {
	if _, err := newStore(target{project: "medi-prod"}, func(string) string { return "" }); err == nil || !strings.Contains(err.Error(), "GOOGLE_OAUTH_ACCESS_TOKEN") {
		t.Errorf("err = %v, want one naming GOOGLE_OAUTH_ACCESS_TOKEN", err)
	}
	if _, err := newStore(target{project: "medi-prod"}, func(string) string { return "tok" }); err != nil {
		t.Errorf("with a token: err = %v", err)
	}
}
