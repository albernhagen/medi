package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/areas/areastest"
	"medi/internal/auth"
	"medi/internal/auth/authtest"
	"medi/internal/config"
	"medi/internal/mcpauth"
	"medi/internal/mcpauth/clientdocs"
	"medi/internal/mcpauth/mcpauthtest"
	"medi/internal/ratelimit"
	"medi/internal/units"
	"medi/internal/units/unitstest"

	"github.com/gin-gonic/gin"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const mcpTestIssuer = "https://medi.example.com"

// claudeSite answers for claude.ai and claude.com with a client document for whatever address is asked.
type claudeSite struct {
	mu    sync.Mutex
	asked []string
}

func (s *claudeSite) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, r.URL.String())
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(mcpauthtest.Document(r.URL.String()))), Request: r}, nil
}

// mcpFixture is the API with Claude's connection on, over fakes and a clock the test moves.
type mcpFixture struct {
	app     *App
	store   *mcpauthtest.Store
	invites *authtest.Invites
	site    *claudeSite
	log     *bytes.Buffer

	mu  sync.Mutex
	now time.Time
}

func (f *mcpFixture) clock() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *mcpFixture) wait(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
}

func newMCPFixture(t *testing.T, issuer string) *mcpFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	f := &mcpFixture{
		store: mcpauthtest.NewStore(), invites: authtest.NewInvites("friend@example.com", "owner@example.com"),
		site: &claudeSite{}, log: &bytes.Buffer{}, now: meNow,
	}
	verifier, err := auth.NewVerifier(auth.VerifierOptions{ProjectID: authtest.ProjectID, Keys: authtest.Keys{}, Now: f.clock})
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(f.log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	me := auth.NewService(verifier, f.invites, f.clock, logger)
	f.app = &App{
		router: gin.New(), logger: logger, meService: me, ownerEmail: "owner@example.com",
		unitsService: units.NewService(unitstest.NewStore(), areaZones{store: areastest.NewStore()}),
		mcp: &mcpConnection{
			oauth: mcpauth.NewService(mcpauth.Options{
				Issuer: issuer, Store: f.store, Documents: clientdocs.New("medi (test)", f.site),
				Invites: me, Now: f.clock,
			}),
			invites: me,
			limiter: ratelimit.New(mcpCallsPerMinute, f.clock),
			now:     f.clock,
		},
	}
	f.app.registerRoutes()
	return f
}

// firebaseToken is a site token. Each email is an account of its own.
func (f *mcpFixture) firebaseToken(email string) string {
	claims := authtest.Claims(email, f.clock())
	name, _, _ := strings.Cut(email, "@")
	claims["sub"] = "uid-" + name
	return authtest.Signed(claims)
}

func (f *mcpFixture) send(method, target, token, contentType, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json, text/event-stream")
	w := httptest.NewRecorder()
	f.app.router.ServeHTTP(w, req)
	return w
}

// The PKCE pair of RFC 7636, appendix B.
const (
	testVerifier  = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	testChallenge = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
)

func testOAuthRequest() OAuthRequestBody {
	return OAuthRequestBody{
		ResponseType: "code", ClientID: mcpauthtest.ClientID, RedirectURI: mcpauthtest.RedirectURI,
		CodeChallenge: testChallenge, CodeChallengeMethod: "S256", Resource: mcpTestIssuer + "/mcp", State: "the-state",
	}
}

func (f *mcpFixture) approve(t *testing.T, email string) string {
	t.Helper()
	body, _ := json.Marshal(testOAuthRequest())
	w := f.send(http.MethodPost, "/oauth/approve", f.firebaseToken(email), "application/json", string(body))
	var answer OAuthApprovalResponse
	if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil || w.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", w.Code, w.Body)
	}
	u, err := url.Parse(answer.RedirectTo)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query().Get("code")
}

const formType = "application/x-www-form-urlencoded"

func codeForm(code string) url.Values {
	return url.Values{
		"grant_type": {"authorization_code"}, "client_id": {mcpauthtest.ClientID}, "code": {code},
		"code_verifier": {testVerifier}, "redirect_uri": {mcpauthtest.RedirectURI}, "resource": {mcpTestIssuer + "/mcp"},
	}
}

func (f *mcpFixture) connect(t *testing.T, email string) OAuthTokenResponse {
	t.Helper()
	w := f.send(http.MethodPost, "/oauth/token", "", formType, codeForm(f.approve(t, email)).Encode())
	var tokens OAuthTokenResponse
	if err := json.Unmarshal(w.Body.Bytes(), &tokens); err != nil || w.Code != http.StatusOK {
		t.Fatalf("token: %d %s", w.Code, w.Body)
	}
	return tokens
}

func (f *mcpFixture) refresh(t *testing.T, refreshToken string) OAuthTokenResponse {
	t.Helper()
	form := url.Values{"grant_type": {"refresh_token"}, "client_id": {mcpauthtest.ClientID}, "refresh_token": {refreshToken}}
	w := f.send(http.MethodPost, "/oauth/token", "", formType, form.Encode())
	var tokens OAuthTokenResponse
	if err := json.Unmarshal(w.Body.Bytes(), &tokens); err != nil || w.Code != http.StatusOK {
		t.Fatalf("refresh: %d %s", w.Code, w.Body)
	}
	return tokens
}

const whoamiCall = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"whoami","arguments":{}}}`

func (f *mcpFixture) whoami(token string) *httptest.ResponseRecorder {
	return f.send(http.MethodPost, "/mcp", token, "application/json", whoamiCall)
}

// wantChallenge fails unless the answer is /mcp's 401 with the address of its metadata.
func wantChallenge(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %s", w.Code, w.Body)
	}
	want := `Bearer resource_metadata="` + mcpTestIssuer + `/.well-known/oauth-protected-resource"`
	if got := w.Header().Get("WWW-Authenticate"); !strings.HasPrefix(got, want) {
		t.Errorf("WWW-Authenticate = %s, want %s", got, want)
	}
}

func TestMCP_GivenNoTokenOrABadOne_Then401WithTheResourceMetadata(t *testing.T) {
	f := newMCPFixture(t, mcpTestIssuer)
	tokens := f.connect(t, "friend@example.com")
	for name, token := range map[string]string{
		"no token":         "",
		"a Firebase token": f.firebaseToken("friend@example.com"),
		"a made-up token":  testChallenge,
		"other text":       "abc",
		"a refresh token":  tokens.RefreshToken,
		"a code":           f.approve(t, "friend@example.com"),
	} {
		t.Run(name, func(t *testing.T) { wantChallenge(t, f.whoami(token)) })
	}
	if w := f.whoami(tokens.AccessToken); w.Code != http.StatusOK {
		t.Fatalf("a good token: %d %s", w.Code, w.Body)
	}
	f.wait(time.Hour)
	t.Run("an expired token", func(t *testing.T) { wantChallenge(t, f.whoami(tokens.AccessToken)) })
}

func TestRoutes_GivenAnMCPToken_ThenEveryRouteButMCPRefusesIt(t *testing.T) {
	f := newMCPFixture(t, mcpTestIssuer)
	token := f.connect(t, "owner@example.com").AccessToken
	for _, route := range f.app.router.Routes() {
		key := route.Method + " " + route.Path
		if openRoutes[key] || route.Path == "/mcp" {
			continue
		}
		if w := f.send(route.Method, concretePath(route.Path), token, "", ""); w.Code != http.StatusUnauthorized {
			t.Errorf("%s: status = %d, want 401", key, w.Code)
		}
	}
}

func TestMCP_GivenAnEmailTakenOffTheInviteList_ThenRefusedWithinTheInviteCacheTime(t *testing.T) {
	f := newMCPFixture(t, mcpTestIssuer)
	tokens := f.connect(t, "friend@example.com")
	if w := f.whoami(tokens.AccessToken); w.Code != http.StatusOK {
		t.Fatalf("invited: %d %s", w.Code, w.Body)
	}
	f.invites.Remove("friend@example.com")
	f.wait(auth.InviteCacheTTL)
	w := f.whoami(tokens.AccessToken)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"not_invited"`) {
		t.Errorf("removed: %d %s, want 403 not_invited", w.Code, w.Body)
	}
}

func TestOAuthToken_GivenAnEmailTakenOffTheInviteList_ThenItsRefreshTokenIsDeadForGood(t *testing.T) {
	f := newMCPFixture(t, mcpTestIssuer)
	tokens := f.connect(t, "friend@example.com")
	form := url.Values{"grant_type": {"refresh_token"}, "client_id": {mcpauthtest.ClientID}, "refresh_token": {tokens.RefreshToken}}.Encode()
	refresh := func() *httptest.ResponseRecorder { return f.send(http.MethodPost, "/oauth/token", "", formType, form) }

	f.wait(auth.InviteCacheTTL)
	f.invites.Err = errors.New("down")
	if w := refresh(); w.Code != http.StatusServiceUnavailable {
		t.Errorf("list down: %d %s, want 503", w.Code, w.Body)
	}
	f.invites.Err = nil
	if w := refresh(); w.Code != http.StatusOK {
		t.Fatalf("invited: %d %s", w.Code, w.Body)
	}
	f.invites.Remove("friend@example.com")
	f.wait(auth.InviteCacheTTL)
	if w := refresh(); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"invalid_grant"`) {
		t.Errorf("removed: %d %s, want 400 invalid_grant", w.Code, w.Body)
	}
	f.invites.Add("friend@example.com")
	f.wait(auth.InviteCacheTTL)
	if w := refresh(); w.Code != http.StatusBadRequest {
		t.Errorf("invited again: %d %s, want 400: the person must approve again", w.Code, w.Body)
	}
}

func TestMCP_GivenTheListOrTheGrantsCantBeRead_Then503AndNobodyIn(t *testing.T) {
	for name, breakIt := range map[string]func(*mcpFixture){
		"invite list": func(f *mcpFixture) { f.invites.Err = errors.New("down") },
		"grants":      func(f *mcpFixture) { f.store.Err = errors.New("down") },
	} {
		t.Run(name, func(t *testing.T) {
			f := newMCPFixture(t, mcpTestIssuer)
			tokens := f.connect(t, "friend@example.com")
			f.wait(auth.InviteCacheTTL)
			breakIt(f)
			w := f.whoami(tokens.AccessToken)
			if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" || strings.Contains(w.Body.String(), "friend") {
				t.Errorf("%d %s", w.Code, w.Body)
			}
		})
	}
}

func TestMCP_GivenOneUserOver60CallsAMinute_Then429ForThemOnlyAndTheSiteStillAnswers(t *testing.T) {
	f := newMCPFixture(t, mcpTestIssuer)
	f.app.limiter = ratelimit.New(1, f.clock)
	tokens := f.connect(t, "friend@example.com") // uses up the site's 1
	friend, second := tokens.AccessToken, f.refresh(t, tokens.RefreshToken).AccessToken
	// Two tokens, so it is the person's limit that is reached and not one token's.
	for n := range 60 {
		if w := f.whoami([]string{friend, second}[n%2]); w.Code != http.StatusOK {
			t.Fatalf("call %d: %d %s", n+1, w.Code, w.Body)
		}
	}
	w := f.whoami(friend)
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Errorf("call 61: %d, Retry-After %q", w.Code, w.Header().Get("Retry-After"))
	}
	f.wait(time.Minute)
	if w := f.whoami(friend); w.Code != http.StatusOK {
		t.Errorf("a minute later: %d", w.Code)
	}
	if w := f.send(http.MethodGet, "/me", f.firebaseToken("friend@example.com"), "", ""); w.Code != http.StatusOK {
		t.Errorf("GET /me: %d, want 200: calls to /mcp must not count toward the site's limit", w.Code)
	}
}

func TestMCP_GivenOneTokenSentFarTooOften_Then429AndOthersAreStillLookedUp(t *testing.T) {
	f := newMCPFixture(t, mcpTestIssuer)
	// The person's own limit is out of the way: this is about one token's lookups, and both tokens are one person's.
	f.app.mcp.limiter = ratelimit.New(1000, f.clock)
	friend := f.connect(t, "friend@example.com").AccessToken
	second := f.connect(t, "friend@example.com").AccessToken
	for range 200 {
		f.whoami(friend)
	}
	w := f.whoami(friend)
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" || !strings.Contains(w.Body.String(), `"rate_limited"`) {
		t.Errorf("the busy token: %d %s, want 429 rate_limited", w.Code, w.Body)
	}
	if w := f.whoami(second); w.Code != http.StatusOK {
		t.Errorf("another token: %d %s, want 200", w.Code, w.Body)
	}
}

// The SDK runs every call of a JSON-RPC batch when the client names no protocol version, so a batch would count
// as one call however many it holds.
func TestMCP_GivenABatch_ThenRefused(t *testing.T) {
	f := newMCPFixture(t, mcpTestIssuer)
	token := f.connect(t, "friend@example.com").AccessToken
	for name, body := range map[string]string{
		"two calls":     "[" + whoamiCall + "," + strings.Replace(whoamiCall, `"id":1`, `"id":2`, 1) + "]",
		"one call":      "[" + whoamiCall + "]",
		"leading space": " \t\r\n[" + whoamiCall + "]",
	} {
		t.Run(name, func(t *testing.T) {
			w := f.send(http.MethodPost, "/mcp", token, "application/json", body)
			if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"invalid_request"`) {
				t.Errorf("%d %s, want 400 invalid_request", w.Code, w.Body)
			}
		})
	}
	if w := f.send(http.MethodPost, "/mcp", token, "application/json", " \n"+whoamiCall); w.Code != http.StatusOK {
		t.Errorf("one call after a space: %d %s", w.Code, w.Body)
	}
	if w := f.send(http.MethodPost, "/mcp", token, "application/json", strings.Repeat(" ", mcpMaxBodyBytes)+whoamiCall); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("a body over the cap: %d, want 413", w.Code)
	}
}

// The SDK's client in oauth_test.go speaks the newest protocol; older clients begin with initialize.
func TestMCP_GivenAnOlderClientsInitialize_ThenTheServerDescribesItself(t *testing.T) {
	f := newMCPFixture(t, mcpTestIssuer)
	w := f.send(http.MethodPost, "/mcp", f.connect(t, "friend@example.com").AccessToken, "application/json",
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"old","version":"1"}}}`)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"protocolVersion":"2025-06-18"`) || !strings.Contains(w.Body.String(), `"tools"`) {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	if id := w.Header().Get("Mcp-Session-Id"); id != "" {
		t.Errorf("session ID %q, want none: any instance must be able to answer the next call", id)
	}
}

func TestMCP_GivenGETOrDELETE_Then405(t *testing.T) {
	f := newMCPFixture(t, mcpTestIssuer)
	token := f.connect(t, "friend@example.com").AccessToken
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		if w := f.send(method, "/mcp", token, "", ""); w.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s: %d, want 405", method, w.Code)
		}
	}
}

// Two people's calls at once must each see their own account: one server answers everyone.
func TestMCP_GivenTwoPeopleAtOnce_ThenEachSeesTheirOwnAccount(t *testing.T) {
	f := newMCPFixture(t, mcpTestIssuer)
	var wg sync.WaitGroup
	for email, owner := range map[string]bool{"friend@example.com": false, "owner@example.com": true} {
		token := f.connect(t, email).AccessToken
		for range 20 {
			wg.Go(func() {
				w := f.whoami(token)
				if want := fmt.Sprintf(`"structuredContent":{"email":%q,"owner":%v}`, email, owner); !strings.Contains(w.Body.String(), want) {
					t.Errorf("%s: %d %s", email, w.Code, w.Body)
				}
			})
		}
	}
	wg.Wait()
}

func TestMCP_GivenAToolThatPanics_ThenAnErrorAndTheAPIKeepsRunning(t *testing.T) {
	groups := mcpToolGroups
	t.Cleanup(func() { mcpToolGroups = groups })
	addMCPTools(func(_ *App, server *mcp.Server) {
		mcp.AddTool(server, &mcp.Tool{Name: "panics"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			panic("a bug")
		})
	})
	f := newMCPFixture(t, mcpTestIssuer)
	token := f.connect(t, "friend@example.com").AccessToken
	w := f.send(http.MethodPost, "/mcp", token, "application/json", strings.Replace(whoamiCall, "whoami", "panics", 1))
	if !strings.Contains(w.Body.String(), "something went wrong in Medi") || strings.Contains(w.Body.String(), "a bug") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	if !strings.Contains(f.log.String(), "a bug") {
		t.Error("the panic is not in the log")
	}
	if w := f.whoami(token); w.Code != http.StatusOK {
		t.Errorf("the next call: %d", w.Code)
	}
}

func TestNewMCPConnection_GivenTheSettings_ThenOnOnlyWithAProjectAndAnHTTPSAddress(t *testing.T) {
	for _, c := range []struct {
		project, address, environment string
		on                            bool
	}{
		{"demo-medi", mcpTestIssuer, "production", true},
		{"demo-medi", "http://localhost:3000", "local", true},
		{"demo-medi", "http://localhost:3000", "production", false},
		{"demo-medi", "http://medi.example.com", "production", false},
		{"demo-medi", "", "production", false},
		{"", mcpTestIssuer, "production", false},
	} {
		cfg := &config.Config{
			Auth: config.AuthConfig{ProjectID: c.project}, Invites: config.InvitesConfig{PublicURL: c.address},
			App: config.AppConfig{Environment: c.environment}, RateLimit: config.RateLimitConfig{MaxInstances: 1},
		}
		app := &App{router: gin.New(), logger: slog.New(slog.DiscardHandler)}
		app.mcp = newMCPConnection(cfg, app.logger, nil, nil, nil)
		app.registerRoutes()
		routes := 0
		for _, route := range app.router.Routes() {
			if strings.HasPrefix(route.Path, "/mcp") || strings.HasPrefix(route.Path, "/oauth") || strings.HasPrefix(route.Path, "/.well-known") {
				routes++
			}
		}
		if want := map[bool]int{true: 9, false: 0}[c.on]; routes != want {
			t.Errorf("project %q, address %q, %s: %d routes, want %d", c.project, c.address, c.environment, routes, want)
		}
	}
}
