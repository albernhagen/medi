package mcpauth_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"medi/internal/auth"
	"medi/internal/mcpauth"
	"medi/internal/mcpauth/mcpauthtest"
)

const (
	issuer   = "https://medi.example.com"
	verifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
)

var (
	ctx    = context.Background()
	friend = auth.User{UID: "uid-1", Email: "friend@example.com"}
)

// documents serves mcpauthtest.Document for every address but those in bodies, and records each fetch.
type documents struct {
	fetched []string
	bodies  map[string]string
	err     error
}

func (d *documents) Fetch(_ context.Context, address string) ([]byte, error) {
	d.fetched = append(d.fetched, address)
	if d.err != nil {
		return nil, d.err
	}
	if body, ok := d.bodies[address]; ok {
		return []byte(body), nil
	}
	return mcpauthtest.Document(address), nil
}

type fixture struct {
	*mcpauth.Service
	store   *mcpauthtest.Store
	docs    *documents
	invites *invites
	now     time.Time
}

// invites invites everyone, unless err is set.
type invites struct{ err error }

func (i *invites) CheckInvited(context.Context, string) error { return i.err }

func newFixture() *fixture {
	f := &fixture{store: mcpauthtest.NewStore(), docs: &documents{}, invites: &invites{}, now: time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)}
	f.Service = mcpauth.NewService(mcpauth.Options{
		Issuer: issuer, Store: f.store, Documents: f.docs, Invites: f.invites, Now: func() time.Time { return f.now },
	})
	return f
}

func challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func goodRequest() mcpauth.AuthorizationRequest {
	return mcpauth.AuthorizationRequest{
		ResponseType: "code", ClientID: mcpauthtest.ClientID, RedirectURI: mcpauthtest.RedirectURI,
		CodeChallenge: challenge(verifier), CodeChallengeMethod: "S256", Resource: issuer + "/mcp", State: "a state",
	}
}

// approve returns the code of an approved goodRequest.
func (f *fixture) approve(t *testing.T) string {
	t.Helper()
	address, err := f.Approve(ctx, friend, goodRequest())
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query().Get("code")
}

func codeRequest(code string) mcpauth.TokenRequest {
	return mcpauth.TokenRequest{
		GrantType: "authorization_code", ClientID: mcpauthtest.ClientID, Code: code, CodeVerifier: verifier,
		RedirectURI: mcpauthtest.RedirectURI, Resource: issuer + "/mcp",
	}
}

func refreshRequest(token string) mcpauth.TokenRequest {
	return mcpauth.TokenRequest{GrantType: "refresh_token", ClientID: mcpauthtest.ClientID, RefreshToken: token}
}

func (f *fixture) connect(t *testing.T) mcpauth.Tokens {
	t.Helper()
	tokens, err := f.Exchange(ctx, codeRequest(f.approve(t)))
	if err != nil {
		t.Fatal(err)
	}
	return tokens
}

// wantCode fails the test unless err is a refusal with this OAuth error code.
func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var refusal *mcpauth.Error
	if !errors.As(err, &refusal) || refusal.Code != code {
		t.Errorf("err = %v, want %s", err, code)
	}
}

func TestApprove_GivenAGoodRequest_ThenTheRedirectHasTheCodeStateAndIssuer(t *testing.T) {
	f := newFixture()
	consent, err := f.Check(ctx, goodRequest())
	if err != nil || consent != (mcpauth.Consent{ClientName: "Claude", RedirectHost: "claude.ai"}) {
		t.Fatalf("Check = %+v, %v", consent, err)
	}
	if len(f.store.Grants()) != 0 {
		t.Error("Check made a grant")
	}
	address, err := f.Approve(ctx, friend, goodRequest())
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if !strings.HasPrefix(address, mcpauthtest.RedirectURI+"?") || len(q.Get("code")) != 43 || q.Get("state") != "a state" || q.Get("iss") != issuer {
		t.Errorf("redirect = %s", address)
	}
	tokens, err := f.Exchange(ctx, codeRequest(q.Get("code")))
	if err != nil {
		t.Fatal(err)
	}
	if user, err := f.User(ctx, tokens.Access); err != nil || user != friend {
		t.Errorf("User = %+v, %v", user, err)
	}
	if tokens.AccessExpiry != time.Hour {
		t.Errorf("AccessExpiry = %v", tokens.AccessExpiry)
	}
}

func TestApprove_GivenABadRequest_ThenRefusedWithNoCode(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*mcpauth.AuthorizationRequest)
		code   string
	}{
		"no client":         {func(r *mcpauth.AuthorizationRequest) { r.ClientID = "" }, "invalid_request"},
		"another client":    {func(r *mcpauth.AuthorizationRequest) { r.ClientID = "https://evil.example/client" }, "invalid_client"},
		"no redirect":       {func(r *mcpauth.AuthorizationRequest) { r.RedirectURI = "" }, "invalid_request"},
		"another redirect":  {func(r *mcpauth.AuthorizationRequest) { r.RedirectURI = "https://claude.ai/other" }, "invalid_request"},
		"response type":     {func(r *mcpauth.AuthorizationRequest) { r.ResponseType = "token" }, "unsupported_response_type"},
		"no challenge":      {func(r *mcpauth.AuthorizationRequest) { r.CodeChallenge = "" }, "invalid_request"},
		"plain challenge":   {func(r *mcpauth.AuthorizationRequest) { r.CodeChallengeMethod = "plain" }, "invalid_request"},
		"short challenge":   {func(r *mcpauth.AuthorizationRequest) { r.CodeChallenge = "abc" }, "invalid_request"},
		"no resource":       {func(r *mcpauth.AuthorizationRequest) { r.Resource = "" }, "invalid_target"},
		"another resource":  {func(r *mcpauth.AuthorizationRequest) { r.Resource = "https://other.example/mcp" }, "invalid_target"},
		"a very long state": {func(r *mcpauth.AuthorizationRequest) { r.State = strings.Repeat("a", 3000) }, "invalid_request"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture()
			req := goodRequest()
			c.change(&req)
			_, err := f.Check(ctx, req)
			wantCode(t, err, c.code)
			_, err = f.Approve(ctx, friend, req)
			wantCode(t, err, c.code)
			if len(f.store.Grants()) != 0 {
				t.Error("a code was made")
			}
		})
	}
}

func TestClient_GivenAnyHostButClaudes_ThenNothingIsSent(t *testing.T) {
	f := newFixture()
	for _, id := range []string{
		"https://evil.example/client", "http://claude.ai/client", "https://claude.ai", "https://claude.ai/", "claude.ai/client",
		"https://claude.ai.evil.example/client", "https://evil.example/claude.ai", "https://www.claude.ai/client",
		"https://claude.ai@evil.example/client", "https://user@claude.ai/client", "https://claude.ai:8443/client",
		"https://claude.ai/client?next=1", "https://claude.ai/client?", "https://claude.ai/client#x", "https://CLAUDE.ai/client",
		"https://claude.ai/a/../client", "https://claude.ai\\@evil.example/client", "https://169.254.169.254/token",
		"https://claude.ai/" + strings.Repeat("a", 2000),
	} {
		req := goodRequest()
		req.ClientID = id
		_, err := f.Check(ctx, req)
		wantCode(t, err, "invalid_client")
	}
	if len(f.docs.fetched) != 0 {
		t.Errorf("fetched %q", f.docs.fetched)
	}
	for _, id := range []string{"https://claude.ai/oauth/client", "https://claude.com/client.json"} {
		req := goodRequest()
		req.ClientID = id
		if _, err := f.Check(ctx, req); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
}

func TestClient_GivenABadDocument_ThenInvalidClientForAMinute(t *testing.T) {
	for name, body := range map[string]string{
		"not JSON":       "<html>",
		"another client": string(mcpauthtest.Document("https://claude.ai/another")),
		"no redirects":   fmt.Sprintf(`{"client_id":%q,"client_name":"Claude"}`, mcpauthtest.ClientID),
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture()
			f.docs.bodies = map[string]string{mcpauthtest.ClientID: body}
			for range 3 {
				_, err := f.Check(ctx, goodRequest())
				wantCode(t, err, "invalid_client")
			}
			if len(f.docs.fetched) != 1 {
				t.Errorf("%d fetches in a minute, want 1", len(f.docs.fetched))
			}
			f.docs.bodies = nil
			f.now = f.now.Add(time.Minute)
			if _, err := f.Check(ctx, goodRequest()); err != nil {
				t.Errorf("after a minute: %v", err)
			}
		})
	}
}

func TestClient_GivenADocument_ThenKeptForAnHourAndOutagesForAMinute(t *testing.T) {
	f := newFixture()
	f.docs.err = errors.New("timeout")
	for range 2 {
		if _, err := f.Check(ctx, goodRequest()); !errors.Is(err, mcpauth.ErrUnavailable) {
			t.Fatalf("err = %v, want ErrUnavailable", err)
		}
	}
	f.docs.err = nil
	f.now = f.now.Add(time.Minute)
	for range 3 {
		if _, err := f.Check(ctx, goodRequest()); err != nil {
			t.Fatal(err)
		}
		f.now = f.now.Add(19 * time.Minute)
	}
	if len(f.docs.fetched) != 2 {
		t.Errorf("%d fetches, want 2: the failure and the document", len(f.docs.fetched))
	}
	f.now = f.now.Add(3 * time.Minute)
	if _, err := f.Check(ctx, goodRequest()); err != nil || len(f.docs.fetched) != 3 {
		t.Errorf("after an hour: %v, %d fetches", err, len(f.docs.fetched))
	}
}

func TestClient_GivenManyClients_ThenAtMost30FetchesAMinute(t *testing.T) {
	f := newFixture()
	check := func(n int) error {
		req := goodRequest()
		req.ClientID = fmt.Sprintf("https://claude.ai/client/%d", n)
		_, err := f.Check(ctx, req)
		return err
	}
	for n := range 30 {
		if err := check(n); err != nil {
			t.Fatal(err)
		}
	}
	if err := check(30); !errors.Is(err, mcpauth.ErrBusy) || len(f.docs.fetched) != 30 {
		t.Errorf("err = %v after %d fetches, want ErrBusy after 30", err, len(f.docs.fetched))
	}
	// At most 20 are kept, so asking for all 30 again fetches at least 10.
	f.now = f.now.Add(time.Minute)
	for n := range 30 {
		_ = check(n)
	}
	if again := len(f.docs.fetched) - 30; again < 10 {
		t.Errorf("%d fetched again, want at least 10", again)
	}
	// The refusal itself was not kept.
	f.now = f.now.Add(time.Minute)
	if err := check(30); err != nil {
		t.Errorf("a minute later: %v", err)
	}
}

func TestRedirect_GivenTheDocumentsList_ThenExactButForALoopbackPort(t *testing.T) {
	doc := func(uris ...string) string {
		raw, _ := json.Marshal(map[string]any{"client_id": mcpauthtest.ClientID, "client_name": "C", "redirect_uris": uris})
		return string(raw)
	}
	f := newFixture()
	f.docs.bodies = map[string]string{mcpauthtest.ClientID: doc("https://claude.ai/cb", "https://claude.ai:8443/port", "http://localhost/callback",
		"http://127.0.0.1:1234/callback", "http://plain.example/cb", "javascript:alert(1)", "claude://cb", "http://localhost:/listed",
		"https://claude.ai:/cb")}
	for uri, host := range map[string]string{
		"https://claude.ai/cb":            "claude.ai",
		"https://claude.ai:8443/port":     "claude.ai:8443",
		"http://localhost/callback":       "localhost",
		"http://localhost:54321/callback": "localhost:54321",
		"http://127.0.0.1:9/callback":     "127.0.0.1:9",
		"http://127.0.0.1/callback":       "127.0.0.1",
		// Refused: the host is empty.
		"https://claude.ai:443/cb": "", "https://claude.ai/cb/": "", "https://claude.ai/cb?x=1": "", "https://claude.ai/cb#x": "",
		"https://claude.ai:1/port": "", "https://localhost/callback": "", "http://localhost:1/other": "", "http://localhost:1/callback?x=1": "",
		"http://localhost:1@evil.example/callback": "", "http://localhost.evil.example/callback": "", "http://u@localhost/callback": "",
		"http://plain.example/cb": "", "javascript:alert(1)": "", "claude://cb": "", "/cb": "",
		// An empty port, even when the document lists the address.
		"http://localhost:/callback": "", "http://127.0.0.1:/callback": "", "http://localhost:/listed": "", "https://claude.ai:/cb": "",
	} {
		req := goodRequest()
		req.RedirectURI = uri
		consent, err := f.Check(ctx, req)
		if host == "" {
			wantCode(t, err, "invalid_request")
		} else if err != nil || consent.RedirectHost != host {
			t.Errorf("%s: %+v, %v", uri, consent, err)
		}
	}
}

func TestApprove_GivenARedirectWithAQuery_ThenTheQueryIsKept(t *testing.T) {
	f := newFixture()
	f.docs.bodies = map[string]string{mcpauthtest.ClientID: fmt.Sprintf(`{"client_id":%q,"redirect_uris":["https://claude.ai/cb?b=2&a=1"]}`, mcpauthtest.ClientID)}
	req := goodRequest()
	req.RedirectURI, req.State = "https://claude.ai/cb?b=2&a=1", ""
	address, err := f.Approve(ctx, friend, req)
	if err != nil || !strings.HasPrefix(address, "https://claude.ai/cb?b=2&a=1&code=") || strings.Contains(address, "state=") {
		t.Errorf("redirect = %s, %v", address, err)
	}
}

func TestCheck_GivenAClientNameWithHiddenOrTooMuchText_ThenOnePlainLine(t *testing.T) {
	for name, want := range map[string]string{
		"Claude\u202e\n Code\u200b": "Claude Code",
		"":                          "Claude",
		strings.Repeat("é", 200):    strings.Repeat("é", 100),
	} {
		f := newFixture()
		raw, _ := json.Marshal(map[string]any{"client_id": mcpauthtest.ClientID, "client_name": name, "redirect_uris": []string{mcpauthtest.RedirectURI}})
		f.docs.bodies = map[string]string{mcpauthtest.ClientID: string(raw)}
		if consent, err := f.Check(ctx, goodRequest()); err != nil || consent.ClientName != want {
			t.Errorf("%q: %+v, %v", name, consent, err)
		}
	}
}

func TestExchange_GivenACodeUsedTwiceOrLateOrByAnother_ThenInvalidGrant(t *testing.T) {
	t.Run("twice", func(t *testing.T) {
		f := newFixture()
		code := f.approve(t)
		if _, err := f.Exchange(ctx, codeRequest(code)); err != nil {
			t.Fatal(err)
		}
		_, err := f.Exchange(ctx, codeRequest(code))
		wantCode(t, err, "invalid_grant")
	})
	t.Run("in the 60th second", func(t *testing.T) {
		f := newFixture()
		code := f.approve(t)
		f.now = f.now.Add(59 * time.Second)
		if _, err := f.Exchange(ctx, codeRequest(code)); err != nil {
			t.Error(err)
		}
	})
	t.Run("after 60 seconds", func(t *testing.T) {
		f := newFixture()
		code := f.approve(t)
		f.now = f.now.Add(60 * time.Second)
		_, err := f.Exchange(ctx, codeRequest(code))
		wantCode(t, err, "invalid_grant")
	})
	for name, change := range map[string]func(*mcpauth.TokenRequest){
		"wrong verifier":     func(r *mcpauth.TokenRequest) { r.CodeVerifier = strings.Repeat("a", 43) },
		"short verifier":     func(r *mcpauth.TokenRequest) { r.CodeVerifier = "a" },
		"another client":     func(r *mcpauth.TokenRequest) { r.ClientID = "https://claude.com/client" },
		"another redirect":   func(r *mcpauth.TokenRequest) { r.RedirectURI = "http://localhost:1/callback" },
		"made-up code":       func(r *mcpauth.TokenRequest) { r.Code = challenge("made up") },
		"text of no code":    func(r *mcpauth.TokenRequest) { r.Code = "abc" },
		"challenge as proof": func(r *mcpauth.TokenRequest) { r.CodeVerifier = challenge(verifier) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture()
			req := codeRequest(f.approve(t))
			change(&req)
			tokens, err := f.Exchange(ctx, req)
			wantCode(t, err, "invalid_grant")
			if tokens != (mcpauth.Tokens{}) {
				t.Error("tokens given")
			}
		})
	}
}

func TestExchange_GivenAnIncompleteRequest_ThenItsErrorAndTheCodeStillWorks(t *testing.T) {
	f := newFixture()
	code := f.approve(t)
	for name, c := range map[string]struct {
		change func(*mcpauth.TokenRequest)
		code   string
	}{
		"grant type":  {func(r *mcpauth.TokenRequest) { r.GrantType = "password" }, "unsupported_grant_type"},
		"no client":   {func(r *mcpauth.TokenRequest) { r.ClientID = "" }, "invalid_request"},
		"no verifier": {func(r *mcpauth.TokenRequest) { r.CodeVerifier = "" }, "invalid_request"},
		"no redirect": {func(r *mcpauth.TokenRequest) { r.RedirectURI = "" }, "invalid_request"},
		"no code":     {func(r *mcpauth.TokenRequest) { r.Code = "" }, "invalid_request"},
		"resource":    {func(r *mcpauth.TokenRequest) { r.Resource = "https://other.example" }, "invalid_target"},
		"no refresh":  {func(r *mcpauth.TokenRequest) { r.GrantType = "refresh_token" }, "invalid_request"},
	} {
		t.Run(name, func(t *testing.T) {
			req := codeRequest(code)
			c.change(&req)
			_, err := f.Exchange(ctx, req)
			wantCode(t, err, c.code)
		})
	}
	if _, err := f.Exchange(ctx, codeRequest(code)); err != nil {
		t.Errorf("the code no longer works: %v", err)
	}
}

func TestExchange_GivenARefreshToken_ThenANewOneOnlyInItsLast7Days(t *testing.T) {
	f := newFixture()
	first := f.connect(t)
	f.now = f.now.Add(23 * 24 * time.Hour) // exactly 7 days left
	second, err := f.Exchange(ctx, refreshRequest(first.Refresh))
	if err != nil || second.Refresh != first.Refresh || second.Access == first.Access {
		t.Fatalf("with 7 days left: same refresh %v, same access %v, %v", second.Refresh == first.Refresh, second.Access == first.Access, err)
	}
	f.now = f.now.Add(time.Second)
	third, err := f.Exchange(ctx, refreshRequest(first.Refresh))
	if err != nil || third.Refresh == first.Refresh {
		t.Fatalf("with under 7 days left: same refresh %v, %v", third.Refresh == first.Refresh, err)
	}
	// The answer with the new token may have been lost, so the old one works until it expires.
	if _, err := f.Exchange(ctx, refreshRequest(first.Refresh)); err != nil {
		t.Errorf("the old token: %v", err)
	}
	f.now = f.now.Add(7 * 24 * time.Hour)
	_, err = f.Exchange(ctx, refreshRequest(first.Refresh))
	wantCode(t, err, "invalid_grant")
	if _, err := f.Exchange(ctx, refreshRequest(third.Refresh)); err != nil {
		t.Errorf("the new token: %v", err)
	}
}

func TestExchange_GivenARefreshTokenOfAnotherClientOrKind_ThenInvalidGrant(t *testing.T) {
	f := newFixture()
	tokens := f.connect(t)
	req := refreshRequest(tokens.Refresh)
	req.ClientID = "https://claude.com/client"
	_, err := f.Exchange(ctx, req)
	wantCode(t, err, "invalid_grant")
	_, err = f.Exchange(ctx, refreshRequest(tokens.Access))
	wantCode(t, err, "invalid_grant")
	_, err = f.Exchange(ctx, codeRequest(tokens.Refresh))
	wantCode(t, err, "invalid_grant")
	if _, err := f.User(ctx, tokens.Refresh); !errors.Is(err, mcpauth.ErrInvalidToken) {
		t.Errorf("a refresh token as an access token: %v", err)
	}
	if _, err := f.Exchange(ctx, refreshRequest(tokens.Refresh)); err != nil {
		t.Errorf("the refresh token no longer works: %v", err)
	}
}

func TestExchange_GivenAnEmailTakenOffTheInviteList_ThenInvalidGrantEvenIfInvitedAgain(t *testing.T) {
	f := newFixture()
	tokens, code := f.connect(t), f.approve(t)
	f.now = f.now.Add(59 * time.Second)
	made := len(f.store.Grants())

	f.invites.err = auth.ErrNotInvited
	_, err := f.Exchange(ctx, codeRequest(code))
	wantCode(t, err, "invalid_grant")
	_, err = f.Exchange(ctx, refreshRequest(tokens.Refresh))
	wantCode(t, err, "invalid_grant")
	if n := len(f.store.Grants()); n != made-2 { // the code and the refresh token are gone, and nothing is new
		t.Errorf("%d grants, want %d", n, made-2)
	}
	f.invites.err = nil
	_, err = f.Exchange(ctx, refreshRequest(tokens.Refresh))
	wantCode(t, err, "invalid_grant")
}

func TestExchange_GivenTheInviteListCantBeRead_ThenUnavailableAndTheRefreshTokenStillWorks(t *testing.T) {
	f := newFixture()
	tokens, code := f.connect(t), f.approve(t)
	f.invites.err = auth.ErrInvitesUnavailable
	for name, req := range map[string]mcpauth.TokenRequest{"code": codeRequest(code), "refresh": refreshRequest(tokens.Refresh)} {
		if _, err := f.Exchange(ctx, req); !errors.Is(err, mcpauth.ErrUnavailable) {
			t.Errorf("%s: %v, want ErrUnavailable", name, err)
		}
	}
	f.invites.err = nil
	if _, err := f.Exchange(ctx, refreshRequest(tokens.Refresh)); err != nil {
		t.Errorf("the list is back: %v", err)
	}
}

func TestExchange_GivenARefreshTokenUsedInALoop_ThenAtMost30GrantsAnHourForThatPerson(t *testing.T) {
	f := newFixture()
	tokens := f.connect(t)
	var err error
	for range 100 {
		if _, err = f.Exchange(ctx, refreshRequest(tokens.Refresh)); err != nil {
			break
		}
	}
	// The code was the first of the 30, and is deleted.
	if n := len(f.store.Grants()); n != 29 || !errors.Is(err, mcpauth.ErrBusy) {
		t.Errorf("%d grants, %v; want 29 and ErrBusy", n, err)
	}
	if _, err := f.Approve(ctx, friend, goodRequest()); !errors.Is(err, mcpauth.ErrBusy) {
		t.Errorf("a new code: %v, want ErrBusy", err)
	}
	if _, err := f.Approve(ctx, auth.User{UID: "uid-2", Email: "other@example.com"}, goodRequest()); err != nil {
		t.Errorf("another person: %v", err)
	}
	f.now = f.now.Add(time.Hour)
	if _, err := f.Exchange(ctx, refreshRequest(tokens.Refresh)); err != nil {
		t.Errorf("an hour later: %v", err)
	}
}

func TestUser_GivenAnExpiredToken_ThenInvalidThoughStillStored(t *testing.T) {
	f := newFixture()
	tokens := f.connect(t)
	f.now = f.now.Add(time.Hour - time.Second)
	if _, err := f.User(ctx, tokens.Access); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(time.Second)
	if _, err := f.User(ctx, tokens.Access); !errors.Is(err, mcpauth.ErrInvalidToken) {
		t.Errorf("err = %v, want ErrInvalidToken", err)
	}
	if _, stored := f.store.Grants()[mcpauth.GrantID(mcpauth.KindAccess, tokens.Access)]; !stored {
		t.Error("the grant is gone, so this test shows nothing")
	}
}

func TestUser_GivenTextNoTokenCanBe_ThenTheStoreIsNotAsked(t *testing.T) {
	f := newFixture()
	for _, token := range []string{
		"", "abc", "header.payload.signature", strings.Repeat("a", 42), strings.Repeat("a", 44), strings.Repeat("é", 43),
		strings.Repeat("a", 42) + "/", strings.Repeat("a", 42) + "b", // the last one has bits set past the 32nd byte
	} {
		if _, err := f.User(ctx, token); !errors.Is(err, mcpauth.ErrInvalidToken) {
			t.Errorf("%q: %v, want ErrInvalidToken", token, err)
		}
	}
	if n := f.store.Reads(); n != 0 {
		t.Errorf("%d reads, want 0", n)
	}
}

func TestUser_GivenManyMadeUpTokens_ThenAtMost120LookupsAMinute(t *testing.T) {
	f := newFixture()
	for n := range 200 {
		_, err := f.User(ctx, challenge(fmt.Sprint(n)))
		if want := map[bool]error{true: mcpauth.ErrInvalidToken, false: mcpauth.ErrBusy}[n < 120]; !errors.Is(err, want) {
			t.Fatalf("lookup %d: %v, want %v", n+1, err, want)
		}
	}
	if n := f.store.Reads(); n != 120 {
		t.Errorf("%d reads, want 120", n)
	}
	f.now = f.now.Add(time.Minute)
	if _, err := f.User(ctx, challenge("x")); !errors.Is(err, mcpauth.ErrInvalidToken) {
		t.Errorf("a minute later: %v", err)
	}
}

func TestUser_GivenOneTokenSentTooOften_ThenOtherTokensAreStillLookedUp(t *testing.T) {
	f := newFixture()
	first, second := f.connect(t), f.connect(t)
	reads := f.store.Reads()
	for n := range 200 {
		_, err := f.User(ctx, first.Access)
		if n < 60 && err != nil || n >= 60 && !errors.Is(err, mcpauth.ErrBusy) {
			t.Fatalf("call %d: %v", n+1, err)
		}
	}
	if n := f.store.Reads() - reads; n != 60 {
		t.Errorf("%d reads, want 60: a refused call must not be looked up", n)
	}
	if _, err := f.User(ctx, second.Access); err != nil {
		t.Errorf("another token: %v", err)
	}
	f.now = f.now.Add(time.Minute)
	if _, err := f.User(ctx, first.Access); err != nil {
		t.Errorf("a minute later: %v", err)
	}
}

func TestUser_GivenOneStringSentAsEveryKind_ThenItStillGetsOneShare(t *testing.T) {
	f := newFixture()
	other := f.connect(t)
	reads := f.store.Reads()
	token := challenge("made up")
	for range 60 {
		_, _ = f.User(ctx, token)
	}
	for name, req := range map[string]mcpauth.TokenRequest{"refresh": refreshRequest(token), "code": codeRequest(token)} {
		for range 60 {
			if _, err := f.Exchange(ctx, req); !errors.Is(err, mcpauth.ErrTokenBusy) {
				t.Fatalf("as a %s: %v, want ErrTokenBusy", name, err)
			}
		}
	}
	if n := f.store.Reads() - reads; n != 60 {
		t.Errorf("%d reads, want 60", n)
	}
	if _, err := f.User(ctx, other.Access); err != nil {
		t.Errorf("another token: %v", err)
	}
}

// Were each token's minute its own, one token could spend the end of one and the start of the next inside one
// minute of all the lookups, and use them all up.
func TestUser_GivenATokensCallsAroundTheEndOfAMinute_ThenItNeverTakesEveryLookup(t *testing.T) {
	f := newFixture()
	first, second := f.connect(t), f.connect(t)
	use := func(after time.Duration, token string, times int) {
		f.now = f.now.Add(after)
		for range times {
			_, _ = f.User(ctx, token)
		}
	}
	use(time.Minute, second.Access, 1)   // a minute of all the lookups starts
	use(30*time.Second, first.Access, 1) // the first token's first call, halfway through it
	use(30*time.Second, second.Access, 1)
	use(29*time.Second, first.Access, 100)
	use(2*time.Second, first.Access, 100) // over a minute after the first token's first call
	if _, err := f.User(ctx, second.Access); err != nil {
		t.Errorf("another token: %v", err)
	}
}

func TestService_GivenTheStoreFails_ThenUnavailableNotRefused(t *testing.T) {
	f := newFixture()
	code, tokens := f.approve(t), f.connect(t)
	f.store.Err = errors.New("firestore answered 500")
	_, approveErr := f.Approve(ctx, friend, goodRequest())
	_, codeErr := f.Exchange(ctx, codeRequest(code))
	_, refreshErr := f.Exchange(ctx, refreshRequest(tokens.Refresh))
	_, userErr := f.User(ctx, tokens.Access)
	for name, err := range map[string]error{"approve": approveErr, "code": codeErr, "refresh": refreshErr, "user": userErr} {
		if !errors.Is(err, mcpauth.ErrUnavailable) {
			t.Errorf("%s: %v, want ErrUnavailable", name, err)
		}
	}
}

func TestStore_GivenEveryKindOfToken_ThenOnlyItsHashIsStored(t *testing.T) {
	f := newFixture()
	code, tokens := f.approve(t), f.connect(t)
	stored := fmt.Sprintf("%+v", f.store.Grants())
	for name, token := range map[string]string{"code": code, "access": tokens.Access, "refresh": tokens.Refresh} {
		if strings.Contains(stored, token) {
			t.Errorf("the %s token is stored", name)
		}
		if !strings.Contains(stored, mcpauth.GrantID(mcpauth.Kind(name), token)) {
			t.Errorf("the %s token's hash is not stored", name)
		}
	}
}

func TestOrigin_GivenThePublicURL_ThenItsHTTPSOriginOnly(t *testing.T) {
	for _, c := range []struct {
		address string
		local   bool
		want    string
	}{
		{"https://medi.example.com", false, issuer},
		{" https://medi.example.com/areas?x=1 ", false, issuer},
		{"http://medi.example.com", true, ""},
		{"http://localhost:3000", true, "http://localhost:3000"},
		{"http://localhost:3000", false, ""},
		{"https://user@medi.example.com", false, ""},
		{"medi.example.com", false, ""},
		{"ftp://localhost", true, ""},
		{"", true, ""},
	} {
		got, err := mcpauth.Origin(c.address, c.local)
		if got != c.want || (err == nil) != (c.want != "") {
			t.Errorf("Origin(%q, %v) = %q, %v; want %q", c.address, c.local, got, err, c.want)
		}
	}
}
