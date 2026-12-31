package main

import (
	"errors"
	"mime"
	"net/http"
	"net/url"

	"medi/internal/mcpauth"

	"github.com/gin-gonic/gin"
)

const (
	// maxOAuthBodyBytes caps the body of POST /oauth/approve and POST /oauth/token.
	maxOAuthBodyBytes = 16 << 10
	// errorCodeTemporarilyUnavailable is OAuth's code for a check that can't be made right now.
	errorCodeTemporarilyUnavailable = "temporarily_unavailable"
	// retryAfterSeconds is when to try such a check again: the caps count by the minute.
	retryAfterSeconds = "60"
)

// OAuthRequestBody is the body of POST /oauth/approve: the authorization request's own parameters, under their
// OAuth names.
type OAuthRequestBody struct {
	ResponseType        string `json:"response_type" example:"code"`
	ClientID            string `json:"client_id" example:"https://claude.ai/oauth/mcp-oauth-client-metadata"`
	RedirectURI         string `json:"redirect_uri" example:"https://claude.ai/api/mcp/auth_callback"`
	CodeChallenge       string `json:"code_challenge" example:"E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"`
	CodeChallengeMethod string `json:"code_challenge_method" example:"S256"`
	Resource            string `json:"resource" example:"https://medi.example.com/mcp"`
	State               string `json:"state,omitempty" example:"af0ifjsldkj"`
}

// OAuthConsentResponse is the body of GET /oauth/request: what the consent page tells the person.
type OAuthConsentResponse struct {
	// ClientName is the name in the client's document: text from outside Medi, to show as text only.
	ClientName string `json:"clientName" example:"Claude"`
	// RedirectHost is the host the answer goes to.
	RedirectHost string `json:"redirectHost" example:"claude.ai"`
}

// OAuthApprovalResponse is the body of POST /oauth/approve.
type OAuthApprovalResponse struct {
	// RedirectTo is where to send the person's browser. It holds a code that works once, for 60 seconds: never
	// log it.
	RedirectTo string `json:"redirectTo" example:"https://claude.ai/api/mcp/auth_callback?code=...&iss=https%3A%2F%2Fmedi.example.com&state=af0ifjsldkj"`
}

// OAuthTokenResponse is the answer of POST /oauth/token (RFC 6749, 5.1).
type OAuthTokenResponse struct {
	AccessToken  string `json:"access_token" example:"..."`
	TokenType    string `json:"token_type" example:"Bearer"`
	ExpiresIn    int    `json:"expires_in" example:"3600"`
	RefreshToken string `json:"refresh_token" example:"..."`
}

// OAuthErrorResponse is a refusal of POST /oauth/token (RFC 6749, 5.2).
type OAuthErrorResponse struct {
	Error       string `json:"error" example:"invalid_grant"`
	Description string `json:"error_description" example:"the refresh token has expired or doesn't match this client"`
}

// handleGetResourceMetadata godoc
// @Summary      Describe what an MCP token opens
// @Description  OAuth 2 protected resource metadata (RFC 9728) for POST /mcp: its address and who gives out its tokens. Open: it holds none of Medi's data. The same answer is at this path with /mcp after it. The route exists only when MEDI_PUBLIC_URL is set.
// @Tags         mcp
// @Produce      json
// @Success      200  {object}  mcpauth.ResourceMetadata
// @Router       /.well-known/oauth-protected-resource [get]
func (app *App) handleGetResourceMetadata(c *gin.Context) {
	c.JSON(http.StatusOK, app.mcp.oauth.ResourceMetadata())
}

// handleGetServerMetadata godoc
// @Summary      Describe the sign-in for Claude's connectors
// @Description  OAuth 2 authorization server metadata (RFC 8414). A client sends its metadata document's address as its client ID; there is no registration. Open: it holds none of Medi's data. The route exists only when MEDI_PUBLIC_URL is set.
// @Tags         mcp
// @Produce      json
// @Success      200  {object}  mcpauth.ServerMetadata
// @Router       /.well-known/oauth-authorization-server [get]
func (app *App) handleGetServerMetadata(c *gin.Context) {
	c.JSON(http.StatusOK, app.mcp.oauth.ServerMetadata())
}

// handleGetOAuthRequest godoc
// @Summary      Check a client's request to connect
// @Description  Checks an OAuth 2 authorization request and returns what to tell the person before they approve it. The client must be a metadata document on claude.ai or claude.com that lists the redirect URI. Show a refusal on the page; never redirect with it.
// @Tags         mcp
// @Produce      json
// @Param        Authorization          header    string  true   "Bearer <Firebase ID token>"
// @Param        response_type          query     string  true   "code"
// @Param        client_id              query     string  true   "The address of the client's metadata document"
// @Param        redirect_uri           query     string  true   "Where the client wants the code"
// @Param        code_challenge         query     string  true   "The PKCE challenge"
// @Param        code_challenge_method  query     string  true   "S256"
// @Param        resource               query     string  true   "The address of Medi's /mcp"
// @Param        state                  query     string  false  "The client's own text, returned with the code"
// @Success      200  {object}  OAuthConsentResponse
// @Failure      400  {object}  ErrorResponse  "invalid_request, invalid_client, invalid_target or unsupported_response_type"
// @Failure      401  {object}  ErrorResponse  "no valid token"
// @Failure      503  {object}  ErrorResponse  "temporarily_unavailable: the client's document can't be read right now"
// @Router       /oauth/request [get]
func (app *App) handleGetOAuthRequest(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil || repeated(query) {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: "the query can't be read, or repeats a parameter", Code: errorCodeInvalidRequest})
		return
	}
	consent, err := app.mcp.oauth.Check(c.Request.Context(), mcpauth.AuthorizationRequest{
		ResponseType: query.Get("response_type"), ClientID: query.Get("client_id"), RedirectURI: query.Get("redirect_uri"),
		CodeChallenge: query.Get("code_challenge"), CodeChallengeMethod: query.Get("code_challenge_method"),
		Resource: query.Get("resource"), State: query.Get("state"),
	})
	if err != nil {
		app.writeOAuthRequestError(c, err)
		return
	}
	c.JSON(http.StatusOK, OAuthConsentResponse{ClientName: consent.ClientName, RedirectHost: consent.RedirectHost})
}

// handleApproveOAuth godoc
// @Summary      Approve a client's request to connect
// @Description  Checks the request again, as GET /oauth/request does, and makes a code for the signed-in user. Returns the address to send their browser to. The code works once, within 60 seconds.
// @Tags         mcp
// @Accept       json
// @Produce      json
// @Param        Authorization  header    string            true  "Bearer <Firebase ID token>"
// @Param        request        body      OAuthRequestBody  true  "The authorization request's parameters"
// @Success      200  {object}  OAuthApprovalResponse
// @Failure      400  {object}  ErrorResponse  "invalid_request, invalid_client, invalid_target or unsupported_response_type; no code made"
// @Failure      401  {object}  ErrorResponse  "no valid token"
// @Failure      503  {object}  ErrorResponse  "temporarily_unavailable: the client's document can't be read, or the code can't be stored"
// @Router       /oauth/approve [post]
func (app *App) handleApproveOAuth(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	var body OAuthRequestBody
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxOAuthBodyBytes)
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: "the body must be a JSON object", Code: errorCodeInvalidRequest})
		return
	}
	address, err := app.mcp.oauth.Approve(c.Request.Context(), user, mcpauth.AuthorizationRequest(body))
	if err != nil {
		app.writeOAuthRequestError(c, err)
		return
	}
	c.JSON(http.StatusOK, OAuthApprovalResponse{RedirectTo: address})
}

// writeOAuthRequestError answers a refused authorization request in the site's own error form.
func (app *App) writeOAuthRequestError(c *gin.Context, err error) {
	var refusal *mcpauth.Error
	if errors.As(err, &refusal) {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: refusal.Description, Code: refusal.Code})
		return
	}
	app.logMCPOutage(err)
	c.Header("Retry-After", retryAfterSeconds)
	c.JSON(http.StatusServiceUnavailable, ErrorResponse{Error: "the connection can't be checked right now", Code: errorCodeTemporarilyUnavailable})
}

// handleOAuthToken godoc
// @Summary      Get tokens for /mcp
// @Description  The OAuth 2 token endpoint: trades a code with its PKCE verifier, or a refresh token, for an access token that works on /mcp only, for an hour. A refresh returns the same refresh token until it has less than 7 of its 30 days left, then a new one. Open: the code or refresh token is the proof.
// @Tags         mcp
// @Accept       x-www-form-urlencoded
// @Produce      json
// @Param        grant_type     formData  string  true   "authorization_code or refresh_token"
// @Param        client_id      formData  string  true   "The client the code or refresh token was made for"
// @Param        code           formData  string  false  "For authorization_code"
// @Param        code_verifier  formData  string  false  "For authorization_code"
// @Param        redirect_uri   formData  string  false  "For authorization_code: the same as in the request"
// @Param        refresh_token  formData  string  false  "For refresh_token"
// @Param        resource       formData  string  false  "The address of Medi's /mcp"
// @Success      200  {object}  OAuthTokenResponse
// @Failure      400  {object}  OAuthErrorResponse  "invalid_request, invalid_grant, invalid_target or unsupported_grant_type"
// @Failure      503  {object}  OAuthErrorResponse  "temporarily_unavailable"
// @Router       /oauth/token [post]
func (app *App) handleOAuthToken(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxOAuthBodyBytes)
	mediaType, _, _ := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err := c.Request.ParseForm(); err != nil || mediaType != "application/x-www-form-urlencoded" || repeated(c.Request.PostForm) {
		c.JSON(http.StatusBadRequest, OAuthErrorResponse{Error: errorCodeInvalidRequest, Description: "the body must be form-encoded, with each parameter once"})
		return
	}
	// PostForm holds the body only: a code or token in the address could end up in a log, so it doesn't count.
	form := c.Request.PostForm
	tokens, err := app.mcp.oauth.Exchange(c.Request.Context(), mcpauth.TokenRequest{
		GrantType: form.Get("grant_type"), ClientID: form.Get("client_id"),
		Code: form.Get("code"), CodeVerifier: form.Get("code_verifier"), RedirectURI: form.Get("redirect_uri"),
		RefreshToken: form.Get("refresh_token"), Resource: form.Get("resource"),
	})
	var refusal *mcpauth.Error
	switch {
	case err == nil:
		c.JSON(http.StatusOK, OAuthTokenResponse{
			AccessToken: tokens.Access, TokenType: "Bearer", ExpiresIn: int(tokens.AccessExpiry.Seconds()), RefreshToken: tokens.Refresh,
		})
	case errors.As(err, &refusal):
		c.JSON(http.StatusBadRequest, OAuthErrorResponse{Error: refusal.Code, Description: refusal.Description})
	default:
		app.logMCPOutage(err)
		c.Header("Retry-After", retryAfterSeconds)
		c.JSON(http.StatusServiceUnavailable, OAuthErrorResponse{Error: errorCodeTemporarilyUnavailable, Description: "tokens can't be checked right now"})
	}
}

// repeated reports whether a parameter is given twice, which OAuth 2 forbids (RFC 6749, 3.1).
func repeated(values url.Values) bool {
	for _, v := range values {
		if len(v) > 1 {
			return true
		}
	}
	return false
}
