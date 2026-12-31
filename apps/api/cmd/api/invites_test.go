package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"medi/internal/auth"
	"medi/internal/auth/authtest"
	"medi/internal/config"
	"medi/internal/digest/resendmail"
	"medi/internal/digest/smtpmail"
	"medi/internal/invites"
)

// memoryInvites is the invite list the page changes.
type memoryInvites struct {
	emails []string
	days   map[string]string
	caic   map[string]bool
	err    error
}

func (m *memoryInvites) Add(_ context.Context, email string) error {
	if m.err == nil {
		m.emails = append(m.emails, email)
	}
	return m.err
}

func (m *memoryInvites) Remove(_ context.Context, email string) (bool, error) {
	delete(m.caic, email)
	m.emails = slices.DeleteFunc(m.emails, func(e string) bool { return e == email })
	return true, m.err
}

func (m *memoryInvites) SetReadsCAIC(_ context.Context, email string, on bool) error {
	if m.caic == nil {
		m.caic = map[string]bool{}
	}
	m.caic[email] = on
	return nil
}

func (m *memoryInvites) People(context.Context) ([]auth.Invite, error) {
	var people []auth.Invite
	for _, email := range m.emails {
		// One person in each state: used, not used yet, and no record.
		people = append(people, auth.Invite{Email: email, LastUsedOn: m.days[email], NotUsedYet: strings.HasPrefix(email, "new@"), ReadsCAIC: m.caic[email]})
	}
	return people, m.err
}

// newInvitesTestApp signs in owner@example.com and friend@example.com; owner names the owner setting.
func newInvitesTestApp(t *testing.T, owner string, store *memoryInvites) (*App, *bytes.Buffer) {
	t.Helper()
	app := newMeTestAppWithInvites(t, authtest.Keys{}, authtest.NewInvites("owner@example.com", "friend@example.com"))
	logs := &bytes.Buffer{}
	app.logger = slog.New(slog.NewTextHandler(logs, nil))
	app.ownerEmail = owner
	app.invitesService = invites.NewService(invites.Options{Store: store, Logger: app.logger})
	return app, logs
}

func callAs(app *App, email, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+authtest.Signed(claims(email, nil)))
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, req)
	return w
}

func errorCodeOf(w *httptest.ResponseRecorder) string {
	var body ErrorResponse
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	return body.Code
}

func TestInvites_GivenAnyoneButTheOwner_Then403AndNothingChanges(t *testing.T) {
	for name, tc := range map[string]struct{ owner, caller string }{
		"another invited user":      {"owner@example.com", "friend@example.com"},
		"no owner setting at all":   {"", "owner@example.com"},
		"no owner setting, a guest": {"", "friend@example.com"},
	} {
		t.Run(name, func(t *testing.T) {
			store := &memoryInvites{emails: []string{"secret@example.com"}}
			app, _ := newInvitesTestApp(t, tc.owner, store)
			for _, call := range [][3]string{
				{http.MethodGet, "/invites", ""},
				{http.MethodPost, "/invites", `{"email":"new@example.com"}`},
				{http.MethodPost, "/invites/welcome", `{"email":"secret@example.com"}`},
				{http.MethodPost, "/invites/remove", `{"email":"secret@example.com"}`},
				{http.MethodPost, "/invites/caic-discussion", `{"email":"secret@example.com","on":true}`},
			} {
				w := callAs(app, tc.caller, call[0], call[1], call[2])
				if w.Code != http.StatusForbidden || errorCodeOf(w) != "not_owner" || strings.Contains(w.Body.String(), "secret@") {
					t.Errorf("%s %s: status %d, body %s", call[0], call[1], w.Code, w.Body)
				}
			}
			if !slices.Equal(store.emails, []string{"secret@example.com"}) || len(store.caic) != 0 {
				t.Errorf("emails = %v, CAIC choices = %v, want unchanged", store.emails, store.caic)
			}
		})
	}
}

func TestInvites_GivenTheOwner_ThenListsAddsAndRemoves(t *testing.T) {
	store := &memoryInvites{emails: []string{"owner@example.com", "before@example.com"}, days: map[string]string{"owner@example.com": "2026-12-25"}}
	app, logs := newInvitesTestApp(t, "owner@example.com", store)

	w := callAs(app, "owner@example.com", http.MethodPost, "/invites", `{"email":"New@Example.com"}`)
	var invited InviteResponse
	_ = json.Unmarshal(w.Body.Bytes(), &invited)
	if w.Code != http.StatusOK || invited != (InviteResponse{Email: "new@example.com", Welcome: "off"}) {
		t.Fatalf("invite: status %d, body %s", w.Code, w.Body)
	}

	w = callAs(app, "owner@example.com", http.MethodGet, "/invites", "")
	want := `{"people":[{"email":"before@example.com","notUsedYet":false,"caicDiscussion":"off"},{"email":"new@example.com","notUsedYet":true,"caicDiscussion":"off"},` +
		`{"email":"owner@example.com","lastUsedOn":"2026-12-25","notUsedYet":false,"caicDiscussion":"off"}],` +
		`"emails":["before@example.com","new@example.com","owner@example.com"],"owner":"owner@example.com"}`
	if w.Code != http.StatusOK || w.Body.String() != want || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("list: status %d, body %s, want %s", w.Code, w.Body, want)
	}

	if w = callAs(app, "owner@example.com", http.MethodPost, "/invites/remove", `{"email":"new@example.com"}`); w.Code != http.StatusNoContent {
		t.Fatalf("remove: status %d, body %s", w.Code, w.Body)
	}
	if !slices.Equal(store.emails, []string{"owner@example.com", "before@example.com"}) {
		t.Errorf("emails = %v", store.emails)
	}
	if strings.Contains(logs.String(), "@") {
		t.Errorf("the log holds an address: %s", logs)
	}
}

// The whole way: the owner's change on the page, then what the person's own forecast gets.
func TestCAICReaders_GivenTheOwnersChoice_ThenTheDiscussionRouteFollowsIt(t *testing.T) {
	store := &memoryInvites{emails: []string{"owner@example.com", "friend@example.com", "a@example.com", "b@example.com"}}
	app, logs := newInvitesTestApp(t, "owner@example.com", store)
	now := time.Now()
	app.invitesService = invites.NewService(invites.Options{Store: store, CAICReaders: []string{"owner@example.com"},
		Now: func() time.Time { return now }, Logger: app.logger})
	app.avalancheService = &stubAvalancheService{forecast: caicForecast()}
	app.regionalDiscussionService = shownRegional()
	set := func(email string, on bool) *httptest.ResponseRecorder {
		return callAs(app, "owner@example.com", http.MethodPost, "/invites/caic-discussion", fmt.Sprintf(`{"email":%q,"on":%v}`, email, on))
	}
	expect := func(when, want string) {
		t.Helper()
		now = now.Add(time.Minute)
		w := callAs(app, "friend@example.com", http.MethodGet, "/avalanche/discussion?latitude=39.5&longitude=-106", "")
		if got := decodeDiscussion(t, w); got.Status != want || (got.Discussion != nil) != (want == "shown") {
			t.Errorf("%s: body = %s, want %s", when, w.Body, want)
		}
	}

	expect("before", "link_only")
	if w := set("friend@example.com", true); w.Code != http.StatusNoContent {
		t.Fatalf("on: status %d, body %s", w.Code, w.Body)
	}
	expect("turned on", "shown")
	if w := set("a@example.com", true); w.Code != http.StatusNoContent {
		t.Fatalf("the third reader: status %d, body %s", w.Code, w.Body)
	}
	if w := set("b@example.com", true); w.Code != http.StatusConflict || errorCodeOf(w) != "caic_limit" {
		t.Errorf("a fourth reader: status %d, body %s", w.Code, w.Body)
	}
	if w := set("owner@example.com", false); w.Code != http.StatusConflict || errorCodeOf(w) != "caic_setting" {
		t.Errorf("someone the setting names: status %d, body %s", w.Code, w.Body)
	}
	list := callAs(app, "owner@example.com", http.MethodGet, "/invites", "").Body.String()
	for email, access := range map[string]string{"owner": "setting", "friend": "on", "a": "on", "b": "off"} {
		if want := fmt.Sprintf(`{"email":"%s@example.com","notUsedYet":false,"caicDiscussion":%q}`, email, access); !strings.Contains(list, want) {
			t.Errorf("list = %s, want %s", list, want)
		}
	}
	if w := set("friend@example.com", false); w.Code != http.StatusNoContent {
		t.Fatalf("off: status %d, body %s", w.Code, w.Body)
	}
	expect("turned off", "link_only")

	_ = set("friend@example.com", true)
	for _, path := range []string{"/invites/remove", "/invites"} {
		if w := callAs(app, "owner@example.com", http.MethodPost, path, `{"email":"friend@example.com"}`); w.Code >= 300 {
			t.Fatalf("%s: status %d, body %s", path, w.Code, w.Body)
		}
	}
	expect("removed and invited again", "link_only")

	store.caic, store.err = map[string]bool{"friend@example.com": true}, errors.New("firestore answered Unavailable")
	expect("the choices can't be read", "link_only")
	if !strings.Contains(logs.String(), "could not read who the owner chose") || strings.Contains(logs.String(), "@") {
		t.Errorf("log = %s, want the failure without an address", logs)
	}
}

func TestInvites_GivenABadRequestOrNoStore_ThenSaysWhyWithoutTheAddress(t *testing.T) {
	for name, tc := range map[string]struct {
		path, body string
		err        error
		status     int
		code       string
	}{
		"not an address":       {"/invites", `{"email":"nobody"}`, nil, 400, "invalid_email"},
		"no email":             {"/invites", `{}`, nil, 400, "invalid_email"},
		"not JSON":             {"/invites", `nobody`, nil, 400, "invalid_request"},
		"body over 1 KB":       {"/invites", `{"email":"` + strings.Repeat("a", 2000) + `@example.com"}`, nil, 400, "invalid_request"},
		"remove yourself":      {"/invites/remove", `{"email":"owner@example.com"}`, nil, 400, "own_invite"},
		"welcome, not invited": {"/invites/welcome", `{"email":"gone@example.com"}`, nil, 404, "invite_not_found"},
		"CAIC, not invited":    {"/invites/caic-discussion", `{"email":"gone@example.com","on":true}`, nil, 404, "invite_not_found"},
		"CAIC, no on or off":   {"/invites/caic-discussion", `{"email":"owner@example.com"}`, nil, 400, "invalid_request"},
		"CAIC, store down":     {"/invites/caic-discussion", `{"email":"owner@example.com","on":true}`, errors.New("firestore answered 503"), 503, "invites_unavailable"},
		"add, store down":      {"/invites", `{"email":"new@example.com"}`, errors.New("firestore answered 503"), 503, "invites_unavailable"},
		"remove, store down":   {"/invites/remove", `{"email":"new@example.com"}`, errors.New("firestore answered 503"), 503, "invites_unavailable"},
	} {
		t.Run(name, func(t *testing.T) {
			store := &memoryInvites{emails: []string{"owner@example.com"}, err: tc.err}
			app, logs := newInvitesTestApp(t, "owner@example.com", store)
			w := callAs(app, "owner@example.com", http.MethodPost, tc.path, tc.body)
			if w.Code != tc.status || errorCodeOf(w) != tc.code {
				t.Errorf("status %d, body %s, want %d %s", w.Code, w.Body, tc.status, tc.code)
			}
			if strings.Contains(w.Body.String()+logs.String(), "@example.com") && tc.code != "invalid_email" {
				t.Errorf("an address leaked: body %s, log %s", w.Body, logs)
			}
			if tc.err == nil && !slices.Equal(store.emails, []string{"owner@example.com"}) {
				t.Errorf("emails = %v, want unchanged", store.emails)
			}
		})
	}
}

func TestHandleGetMe_GivenTheOwnerSetting_ThenOnlyThatAccountIsTheOwner(t *testing.T) {
	app, _ := newInvitesTestApp(t, "owner@example.com", &memoryInvites{})
	for email, want := range map[string]bool{"owner@example.com": true, "friend@example.com": false} {
		var me MeResponse
		_ = json.Unmarshal(callAs(app, email, http.MethodGet, "/me", "").Body.Bytes(), &me)
		if me.Owner != want {
			t.Errorf("%s: owner = %v, want %v", email, me.Owner, want)
		}
	}
}

type noCounter struct{}

func (noCounter) Take(context.Context, string, int) (int, error) { return 0, nil }

func TestNewWelcomeMailer_GivenTheSettings_ThenResendMailpitOrNone(t *testing.T) {
	full := config.InvitesConfig{ResendAPIKey: "re_key", From: "Medi <digest@example.com>", PublicURL: "https://medi.example"}
	without := func(change func(*config.InvitesConfig)) config.InvitesConfig {
		c := full
		change(&c)
		return c
	}
	for name, tc := range map[string]struct {
		cfg  config.InvitesConfig
		want string
	}{
		"all set":             {full, "resend"},
		"no key":              {without(func(c *config.InvitesConfig) { c.ResendAPIKey = "" }), "none"},
		"no sender":           {without(func(c *config.InvitesConfig) { c.From = "" }), "none"},
		"no public URL":       {without(func(c *config.InvitesConfig) { c.PublicURL = "" }), "none"},
		"sender not one":      {without(func(c *config.InvitesConfig) { c.From = "Medi" }), "none"},
		"local Mailpit":       {config.InvitesConfig{SMTPAddr: "mailpit:1025"}, "mailpit"},
		"SMTP host not local": {config.InvitesConfig{SMTPAddr: "smtp.example.com:25"}, "none"},
	} {
		t.Run(name, func(t *testing.T) {
			got := "none"
			switch m := newWelcomeMailer(&config.Config{Invites: tc.cfg}, slog.New(slog.DiscardHandler), noCounter{}).(type) {
			case nil:
			case *resendmail.Mailer:
				got = "resend"
			case *smtpmail.Mailer:
				got = "mailpit"
			default:
				t.Fatalf("mailer is a %T", m)
			}
			if got != tc.want {
				t.Errorf("mailer = %s, want %s", got, tc.want)
			}
		})
	}
}
