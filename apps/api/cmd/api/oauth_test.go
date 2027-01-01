package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"medi/internal/mcpauth"
	"medi/internal/mcpauth/mcpauthtest"

	mcpclientauth "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/oauth2"
)

// The SDK's own client does what Claude does: it is refused, finds the sign-in from the refusal, sends the
// person to approve, trades the code, and calls the tool. Its first access token is then made to look expired,
// so it refreshes too.
func TestOAuth_GivenTheSDKsOwnClient_ThenItConnectsCallsWhoamiAndRefreshes(t *testing.T) {
	var api http.Handler
	var asked []string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.Path)
		api.ServeHTTP(w, r)
	}))
	defer server.Close()
	f := newMCPFixture(t, server.URL)
	api = f.app.router

	const redirect = "http://localhost:54321/callback"
	handler, err := mcpclientauth.NewAuthorizationCodeHandler(&mcpclientauth.AuthorizationCodeHandlerConfig{
		ClientIDMetadataDocumentConfig: &mcpclientauth.ClientIDMetadataDocumentConfig{URL: mcpauthtest.ClientID},
		RedirectURL:                    redirect,
		Client:                         server.Client(),
		// Stands in for the browser and the consent page.
		AuthorizationCodeFetcher: func(_ context.Context, args *mcpclientauth.AuthorizationArgs) (*mcpclientauth.AuthorizationResult, error) {
			page, err := url.Parse(args.URL)
			if err != nil || !strings.HasPrefix(args.URL, server.URL+"/connect?") {
				return nil, fmt.Errorf("the browser was sent to %s, %w", args.URL, err)
			}
			token := f.firebaseToken("owner@example.com")
			w := f.send(http.MethodGet, "/oauth/request?"+page.RawQuery, token, "", "")
			if want := `{"clientName":"Claude","redirectHost":"localhost:54321"}`; w.Code != http.StatusOK || w.Body.String() != want {
				t.Errorf("GET /oauth/request: %d %s, want %s", w.Code, w.Body, want)
			}
			parameters := map[string]string{}
			for name := range page.Query() {
				parameters[name] = page.Query().Get(name)
			}
			body, _ := json.Marshal(parameters)
			w = f.send(http.MethodPost, "/oauth/approve", token, "application/json", string(body))
			var answer OAuthApprovalResponse
			if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil || !strings.HasPrefix(answer.RedirectTo, redirect+"?") {
				return nil, fmt.Errorf("approve: %d %s", w.Code, w.Body)
			}
			back, err := url.Parse(answer.RedirectTo)
			if err != nil {
				return nil, err
			}
			q := back.Query()
			return &mcpclientauth.AuthorizationResult{Code: q.Get("code"), State: q.Get("state"), Iss: q.Get("iss")}, nil
		},
		NewTokenSource: func(ctx context.Context, cfg *oauth2.Config, token *oauth2.Token) (oauth2.TokenSource, error) {
			expired := *token
			expired.Expiry = time.Now().Add(-time.Minute)
			return cfg.TokenSource(ctx, &expired), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: server.URL + "/mcp", HTTPClient: server.Client(), OAuthHandler: handler,
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v (asked for %q)", err, asked)
	}
	defer func() { _ = session.Close() }()

	tools, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	whoami := false
	for _, tool := range tools.Tools {
		whoami = whoami || tool.Name == "whoami"
		// save_area is the one tool that changes anything, and it only adds.
		if a := tool.Annotations; a.ReadOnlyHint == (tool.Name == "save_area") {
			t.Errorf("%s: read-only is %v", tool.Name, a.ReadOnlyHint)
		} else if !a.ReadOnlyHint && (a.DestructiveHint == nil || *a.DestructiveHint) {
			t.Errorf("%s is marked as one that can destroy something", tool.Name)
		}
	}
	if !whoami {
		t.Errorf("tools = %+v, want whoami among them", tools)
	}
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "whoami"})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(result.StructuredContent)
	if want := `{"email":"owner@example.com","owner":true}`; string(got) != want || result.IsError {
		t.Errorf("whoami = %s, want %s", got, want)
	}

	kinds := map[string]int{}
	for id := range f.store.Grants() {
		kind, _, _ := strings.Cut(id, "-")
		kinds[kind]++
	}
	// Two access tokens: the code's and the refresh's. The code is gone, and the refresh token is the same one.
	if kinds["access"] != 2 || kinds["refresh"] != 1 || kinds["code"] != 0 {
		t.Errorf("grants = %v, want 2 access and 1 refresh (asked for %q)", kinds, asked)
	}
	if len(f.site.asked) != 1 || f.site.asked[0] != mcpauthtest.ClientID {
		t.Errorf("client documents fetched: %q", f.site.asked)
	}
}

func TestOAuthDiscovery_GivenNoToken_ThenTheMetadata(t *testing.T) {
	f := newMCPFixture(t, mcpTestIssuer)
	resource := `{"resource":"https://medi.example.com/mcp","authorization_servers":["https://medi.example.com"],"bearer_methods_supported":["header"],"resource_name":"Medi"}`
	for path, want := range map[string]string{
		"/.well-known/oauth-protected-resource":     resource,
		"/.well-known/oauth-protected-resource/mcp": resource,
		"/.well-known/oauth-authorization-server": `{"issuer":"https://medi.example.com","authorization_endpoint":"https://medi.example.com/connect",` +
			`"token_endpoint":"https://medi.example.com/oauth/token","response_types_supported":["code"],"grant_types_supported":["authorization_code","refresh_token"],` +
			`"code_challenge_methods_supported":["S256"],"token_endpoint_auth_methods_supported":["none"],"client_id_metadata_document_supported":true,` +
			`"authorization_response_iss_parameter_supported":true}`,
	} {
		if w := f.send(http.MethodGet, path, "", "", ""); w.Code != http.StatusOK || w.Body.String() != want {
			t.Errorf("%s: %d %s\nwant %s", path, w.Code, w.Body, want)
		}
	}
}

func requestQuery(change func(url.Values)) string {
	b := testOAuthRequest()
	q := url.Values{
		"response_type": {b.ResponseType}, "client_id": {b.ClientID}, "redirect_uri": {b.RedirectURI}, "code_challenge": {b.CodeChallenge},
		"code_challenge_method": {b.CodeChallengeMethod}, "resource": {b.Resource}, "state": {b.State},
	}
	change(q)
	return "/oauth/request?" + q.Encode()
}

func TestOAuthRequest_GivenABadRequest_ThenTheErrorIsReturnedNotRedirected(t *testing.T) {
	f := newMCPFixture(t, mcpTestIssuer)
	token := f.firebaseToken("friend@example.com")
	for name, c := range map[string]struct {
		change func(url.Values)
		code   string
	}{
		"client elsewhere":   {func(q url.Values) { q.Set("client_id", "https://evil.example/client") }, "invalid_client"},
		"redirect elsewhere": {func(q url.Values) { q.Set("redirect_uri", "https://evil.example/cb") }, "invalid_request"},
		"repeated parameter": {func(q url.Values) { q.Add("redirect_uri", "https://evil.example/cb") }, "invalid_request"},
		"response type":      {func(q url.Values) { q.Set("response_type", "token") }, "unsupported_response_type"},
		"resource":           {func(q url.Values) { q.Del("resource") }, "invalid_target"},
	} {
		t.Run(name, func(t *testing.T) {
			w := f.send(http.MethodGet, requestQuery(c.change), token, "", "")
			if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"code":"`+c.code+`"`) || w.Header().Get("Location") != "" {
				t.Errorf("%d %s, want 400 %s", w.Code, w.Body, c.code)
			}
		})
	}
	if w := f.send(http.MethodPost, "/oauth/approve", token, "application/json", `{"client_id":"https://evil.example/client"}`); w.Code != http.StatusBadRequest {
		t.Errorf("approve: %d %s", w.Code, w.Body)
	}
	for _, address := range f.site.asked {
		if address != mcpauthtest.ClientID {
			t.Errorf("asked %s", address)
		}
	}
	if len(f.store.Grants()) != 0 {
		t.Error("a grant was made")
	}
}

func TestOAuthToken_GivenABadRequest_ThenAnOAuthErrorNeverCached(t *testing.T) {
	f := newMCPFixture(t, mcpTestIssuer)
	used := codeForm(f.approve(t, "friend@example.com")).Encode()
	if w := f.send(http.MethodPost, "/oauth/token", "", formType, used); w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("first use: %d %s", w.Code, w.Body)
	}
	for name, c := range map[string]struct{ target, contentType, body, code string }{
		"a used code":          {"/oauth/token", formType, used, "invalid_grant"},
		"a dead refresh token": {"/oauth/token", formType, url.Values{"grant_type": {"refresh_token"}, "client_id": {mcpauthtest.ClientID}, "refresh_token": {testChallenge}}.Encode(), "invalid_grant"},
		"JSON":                 {"/oauth/token", "application/json", `{"grant_type":"refresh_token"}`, "invalid_request"},
		"repeated parameter":   {"/oauth/token", formType, used + "&code=x", "invalid_request"},
		"in the address":       {"/oauth/token?" + used, formType, "", "unsupported_grant_type"},
		"too large":            {"/oauth/token", formType, "grant_type=" + strings.Repeat("a", maxOAuthBodyBytes), "invalid_request"},
	} {
		t.Run(name, func(t *testing.T) {
			w := f.send(http.MethodPost, c.target, "", c.contentType, c.body)
			if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"error":"`+c.code+`"`) || w.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("%d %s, want 400 %s", w.Code, w.Body, c.code)
			}
		})
	}
	f.store.Err = errors.New("firestore answered 500")
	refresh := url.Values{"grant_type": {"refresh_token"}, "client_id": {mcpauthtest.ClientID}, "refresh_token": {testChallenge}}
	if w := f.send(http.MethodPost, "/oauth/token", "", formType, refresh.Encode()); w.Code != http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "invalid_grant") {
		t.Errorf("an outage must not sign the person out: %d %s", w.Code, w.Body)
	}
}

func TestOAuth_GivenEveryStepAndFailure_ThenNoTokenCodeOrEmailIsLoggedAndOnlyHashesStored(t *testing.T) {
	f := newMCPFixture(t, mcpTestIssuer)
	code := f.approve(t, "friend@example.com")
	f.send(http.MethodPost, "/oauth/token", "", formType, codeForm(code).Encode())
	unused := f.approve(t, "friend@example.com")
	tokens := f.connect(t, "friend@example.com")
	f.whoami(tokens.AccessToken)
	f.whoami(testChallenge)
	secrets := map[string]string{"code": code, "unused code": unused, "access token": tokens.AccessToken, "refresh token": tokens.RefreshToken}
	stored := fmt.Sprintf("%+v", f.store.Grants())
	for name, secret := range secrets {
		if secret == "" || strings.Contains(stored, secret) {
			t.Errorf("the %s is stored, or empty", name)
		}
	}
	if !strings.Contains(stored, mcpauth.GrantID(mcpauth.KindAccess, tokens.AccessToken)) {
		t.Error("the access token's hash is not stored")
	}

	// Every way to fail, with the store and then the invite list down.
	f.store.Err = errors.New("firestore answered 500")
	f.whoami(tokens.AccessToken)
	f.send(http.MethodPost, "/oauth/token", "", formType, codeForm(unused).Encode())
	body, _ := json.Marshal(testOAuthRequest())
	f.send(http.MethodPost, "/oauth/approve", f.firebaseToken("friend@example.com"), "application/json", string(body))
	f.store.Err = nil
	f.wait(2 * time.Minute)
	f.invites.Err = errors.New("firestore answered 500")
	f.whoami(tokens.AccessToken)
	logged := f.log.String()
	if strings.Count(logged, "could not check a sign-in for Claude") != 4 {
		t.Errorf("the log doesn't have the 4 failures: %s", logged)
	}
	secrets["email"] = "friend@example.com"
	secrets["user ID"] = "uid-1"
	secrets["state"] = "the-state"
	for name, secret := range secrets {
		if strings.Contains(logged, secret) {
			t.Errorf("the %s is in the log", name)
		}
	}
}
