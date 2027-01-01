// Package mcpauth is the sign-in for Claude's connectors (MEDI-830, ADR-0333): a small OAuth 2 server whose
// tokens open POST /mcp and nothing else. It checks an authorization request, makes a code for the person who
// approved it, trades the code (with PKCE) or a refresh token for an access token, and says whose access token
// one is. It holds no network or framework code: grants are kept behind the Store port, which
// internal/mcpauth/firestoregrants implements, and a client's metadata document comes through the Documents
// port, which internal/mcpauth/clientdocs implements.
//
// No code or token is ever stored, logged or put in an error: a grant is stored under its token's SHA-256.
package mcpauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"medi/internal/auth"
	"medi/internal/ratelimit"
	"medi/internal/ttlcache"
)

const (
	// CodeTTL is how long an authorization code works. It works once.
	CodeTTL = 60 * time.Second
	// AccessTTL is how long an access token works.
	AccessTTL = time.Hour
	// RefreshTTL is how long a refresh token works.
	RefreshTTL = 30 * 24 * time.Hour
	// RefreshRenewal is how little time a refresh token must have left to be replaced by a refresh. Before
	// that the same one is returned, so an answer lost on the way doesn't sign the person out.
	RefreshRenewal = 7 * 24 * time.Hour
	// MaxLookupsPerMinute caps the grants one process looks up, whoever asks: anyone can send a made-up token.
	MaxLookupsPerMinute = 120
	// MaxLookupsPerTokenPerMinute is one token's share of them, so a token sent over and over leaves the rest for
	// the others. It is the calls /mcp allows one person in a minute.
	MaxLookupsPerTokenPerMinute = 60
	// MaxGrantsPerHour caps the codes and tokens one process makes for one person. Each is a document in the
	// store, and someone with a refresh token could otherwise make them as fast as the lookups allow. Normal use
	// is one an hour for each connection, and three to connect.
	MaxGrantsPerHour = 30

	// tokenBytes is the size of every code and token: 256 random bits.
	tokenBytes = 32
	// challengeMethod is the one PKCE method allowed (RFC 7636).
	challengeMethod = "S256"
	// maxStateBytes caps the client's state, which goes back in the redirect address.
	maxStateBytes = 2048
)

var (
	// ErrInvalidToken means the access token is not one Medi gave out, or has expired. The caller answers 401.
	ErrInvalidToken = errors.New("not a valid access token")
	// ErrBusy means this process reached one of its caps. The caller answers 503.
	ErrBusy = errors.New("too many sign-in checks right now")
	// ErrTokenBusy is the ErrBusy of one token that had MaxLookupsPerTokenPerMinute. /mcp answers it with 429.
	ErrTokenBusy = fmt.Errorf("%w for this token", ErrBusy)
	// ErrNotFound is the Store's answer when it holds no such grant.
	ErrNotFound = errors.New("no such grant")
	// ErrUnavailable means the grants, the invite list or the client's document could not be read. The caller
	// answers 503.
	ErrUnavailable = errors.New("can't be checked right now")
)

// Error is a refusal with the OAuth 2 error code to answer (RFC 6749). It never holds a code or token.
type Error struct {
	Code        string
	Description string
}

func (e *Error) Error() string { return e.Code + ": " + e.Description }

// The OAuth 2 error codes used here (RFC 6749; invalid_target is RFC 8707).
const (
	CodeInvalidRequest          = "invalid_request"
	CodeInvalidClient           = "invalid_client"
	CodeInvalidGrant            = "invalid_grant"
	CodeInvalidTarget           = "invalid_target"
	CodeUnsupportedGrantType    = "unsupported_grant_type"
	CodeUnsupportedResponseType = "unsupported_response_type"
)

func refuse(code, description string) error { return &Error{Code: code, Description: description} }

// Kind is what a grant's token is for. It is part of the grant's ID, so a token works only as its own kind.
type Kind string

// The kinds of grant.
const (
	KindCode    Kind = "code"
	KindAccess  Kind = "access"
	KindRefresh Kind = "refresh"
)

// Grant is what one code or token stands for.
type Grant struct {
	UserID   string
	Email    string
	ClientID string
	// RedirectURI and CodeChallenge are set on a code only: the token request must match both.
	RedirectURI   string
	CodeChallenge string
	ExpiresAt     time.Time
}

// GrantID is the only form in which a code or token is stored: its kind and hex SHA-256.
func GrantID(kind Kind, token string) string {
	sum := sha256.Sum256([]byte(token))
	return string(kind) + "-" + hex.EncodeToString(sum[:])
}

// Store keeps grants by GrantID. It may return an expired grant: Service checks the time. Its errors never
// hold an ID or a grant.
type Store interface {
	// Create stores a new grant.
	Create(ctx context.Context, id string, grant Grant) error
	// Get returns the grant, or ErrNotFound.
	Get(ctx context.Context, id string) (Grant, error)
	// Take returns the grant and deletes it in one step, or returns ErrNotFound. Of two calls at once for
	// one ID, only one gets the grant.
	Take(ctx context.Context, id string) (Grant, error)
}

// InviteChecker says whether an email is still on the invite list: nil when it is, auth.ErrNotInvited when it
// is not, and any other error when the list can't be read. *auth.Service satisfies it.
type InviteChecker interface {
	CheckInvited(ctx context.Context, email string) error
}

// Options configures a Service.
type Options struct {
	// Issuer is the site's origin, from Origin.
	Issuer    string
	Store     Store
	Documents Documents
	// Invites is asked before any token is made.
	Invites InviteChecker
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// Service is the OAuth 2 server.
type Service struct {
	issuer  string
	store   Store
	invites InviteChecker
	now     func() time.Time
	lookups *lookupLimit
	made    *ratelimit.Limiter

	documents Documents
	clients   *ttlcache.Cache[client]
	fetches   *ratelimit.Limiter
}

// NewService returns a Service.
func NewService(opts Options) *Service {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &Service{
		issuer: opts.Issuer, store: opts.Store, invites: opts.Invites, now: now,
		lookups:   &lookupLimit{now: now},
		made:      ratelimit.NewWindow(MaxGrantsPerHour, time.Hour, now),
		documents: opts.Documents,
		clients:   ttlcache.New[client](maxClients),
		fetches:   ratelimit.New(maxFetchesPerMinute, now),
	}
}

// Origin returns the scheme and host of the site's public address, which is the issuer of its tokens. The
// address must be https; http is allowed only for localhost and only when allowLocal is set.
func Origin(publicURL string, allowLocal bool) (string, error) {
	u, err := url.Parse(strings.TrimSpace(publicURL))
	if err != nil || u.Host == "" || u.User != nil {
		return "", errors.New("not a web address")
	}
	if u.Scheme != "https" && (!allowLocal || !isLoopback(u)) {
		return "", errors.New("not an https address")
	}
	return u.Scheme + "://" + u.Host, nil
}

// Resource is the address the tokens are for.
func (s *Service) Resource() string { return s.issuer + "/mcp" }

// ResourceMetadataURL is where the resource's metadata is, which a 401 from /mcp names (RFC 9728).
func (s *Service) ResourceMetadataURL() string {
	return s.issuer + "/.well-known/oauth-protected-resource"
}

// ResourceMetadata describes the resource (RFC 9728).
type ResourceMetadata struct {
	Resource               string   `json:"resource" example:"https://medi.example.com/mcp"`
	AuthorizationServers   []string `json:"authorization_servers" example:"https://medi.example.com"`
	BearerMethodsSupported []string `json:"bearer_methods_supported" example:"header"`
	ResourceName           string   `json:"resource_name" example:"Medi"`
}

// ResourceMetadata returns the resource's metadata.
func (s *Service) ResourceMetadata() ResourceMetadata {
	return ResourceMetadata{
		Resource:               s.Resource(),
		AuthorizationServers:   []string{s.issuer},
		BearerMethodsSupported: []string{"header"},
		ResourceName:           "Medi",
	}
}

// ServerMetadata describes the authorization server (RFC 8414).
type ServerMetadata struct {
	Issuer                            string   `json:"issuer" example:"https://medi.example.com"`
	AuthorizationEndpoint             string   `json:"authorization_endpoint" example:"https://medi.example.com/connect"`
	TokenEndpoint                     string   `json:"token_endpoint" example:"https://medi.example.com/oauth/token"`
	ResponseTypesSupported            []string `json:"response_types_supported" example:"code"`
	GrantTypesSupported               []string `json:"grant_types_supported" example:"authorization_code,refresh_token"`
	CodeChallengeMethodsSupported     []string `json:"code_challenge_methods_supported" example:"S256"`
	TokenEndpointAuthMethodsSupported []string `json:"token_endpoint_auth_methods_supported" example:"none"`
	// ClientIDMetadataDocumentSupported is what makes Claude send its document's address as its client ID,
	// together with the auth method "none". Without both it asks for dynamic registration, which Medi hasn't.
	ClientIDMetadataDocumentSupported bool `json:"client_id_metadata_document_supported" example:"true"`
	// IssParameterSupported says the redirect names the issuer (RFC 9207).
	IssParameterSupported bool `json:"authorization_response_iss_parameter_supported" example:"true"`
}

// ServerMetadata returns the authorization server's metadata.
func (s *Service) ServerMetadata() ServerMetadata {
	return ServerMetadata{
		Issuer:                            s.issuer,
		AuthorizationEndpoint:             s.issuer + "/connect",
		TokenEndpoint:                     s.issuer + "/oauth/token",
		ResponseTypesSupported:            []string{"code"},
		GrantTypesSupported:               []string{"authorization_code", "refresh_token"},
		CodeChallengeMethodsSupported:     []string{challengeMethod},
		TokenEndpointAuthMethodsSupported: []string{"none"},
		ClientIDMetadataDocumentSupported: true,
		IssParameterSupported:             true,
	}
}

// AuthorizationRequest is what the client asked for in the browser.
type AuthorizationRequest struct {
	ResponseType        string
	ClientID            string
	RedirectURI         string
	CodeChallenge       string
	CodeChallengeMethod string
	Resource            string
	State               string
}

// Consent is what the person is told before they approve.
type Consent struct {
	// ClientName is the name in the client's document: text from claude.ai or claude.com.
	ClientName string
	// RedirectHost is the host, with its port if it has one, that gets the code.
	RedirectHost string
}

// Check says whether the request may be approved, and what to show the person. A refusal is an *Error; it is
// for the page to show, never to redirect with.
func (s *Service) Check(ctx context.Context, req AuthorizationRequest) (Consent, error) {
	// The client and where it wants the answer first: until both are known good, nothing else matters.
	c, err := s.client(ctx, req.ClientID)
	if err != nil {
		return Consent{}, err
	}
	redirect, ok := c.redirect(req.RedirectURI)
	if !ok {
		return Consent{}, refuse(CodeInvalidRequest, "redirect_uri is not one the client's document lists")
	}
	switch {
	case req.ResponseType != "code":
		return Consent{}, refuse(CodeUnsupportedResponseType, "response_type must be code")
	case req.CodeChallengeMethod != challengeMethod:
		return Consent{}, refuse(CodeInvalidRequest, "code_challenge_method must be S256")
	case !isTokenShaped(req.CodeChallenge): // an S256 challenge is 32 bytes too
		return Consent{}, refuse(CodeInvalidRequest, "code_challenge is not an S256 challenge")
	case req.Resource != s.Resource():
		return Consent{}, refuse(CodeInvalidTarget, "resource must be "+s.Resource())
	case len(req.State) > maxStateBytes:
		return Consent{}, refuse(CodeInvalidRequest, "state is too long")
	}
	return Consent{ClientName: c.name, RedirectHost: redirect.Host}, nil
}

// Approve checks the request again, makes a code for the person and returns the address to send their browser
// to, with the code, the client's state and the issuer.
func (s *Service) Approve(ctx context.Context, user auth.User, req AuthorizationRequest) (string, error) {
	if _, err := s.Check(ctx, req); err != nil {
		return "", err
	}
	redirect, err := url.Parse(req.RedirectURI)
	if err != nil {
		return "", refuse(CodeInvalidRequest, "redirect_uri is not a web address")
	}
	code, err := s.create(ctx, KindCode, CodeTTL, Grant{
		UserID: user.UID, Email: user.Email, ClientID: req.ClientID,
		RedirectURI: req.RedirectURI, CodeChallenge: req.CodeChallenge,
	})
	if err != nil {
		return "", err
	}
	answer := url.Values{"code": {code}, "iss": {s.issuer}}
	if req.State != "" {
		answer.Set("state", req.State)
	}
	// The address's own query is kept as it was (RFC 6749, 3.1.2).
	if redirect.RawQuery != "" {
		redirect.RawQuery += "&"
	}
	redirect.RawQuery += answer.Encode()
	return redirect.String(), nil
}

// TokenRequest is a client's request for tokens.
type TokenRequest struct {
	GrantType    string
	ClientID     string
	Code         string
	CodeVerifier string
	RedirectURI  string
	RefreshToken string
	// Resource may be left out here: the code or refresh token already stands for the only one there is.
	Resource string
}

// Tokens is the answer to a TokenRequest.
type Tokens struct {
	Access       string
	Refresh      string
	AccessExpiry time.Duration
}

// Exchange trades a code or a refresh token for an access token. A refusal is an *Error.
func (s *Service) Exchange(ctx context.Context, req TokenRequest) (Tokens, error) {
	if req.GrantType != "authorization_code" && req.GrantType != "refresh_token" {
		return Tokens{}, refuse(CodeUnsupportedGrantType, "grant_type must be authorization_code or refresh_token")
	}
	if req.ClientID == "" {
		return Tokens{}, refuse(CodeInvalidRequest, "client_id is required")
	}
	if req.Resource != "" && req.Resource != s.Resource() {
		return Tokens{}, refuse(CodeInvalidTarget, "resource must be "+s.Resource())
	}
	if req.GrantType == "refresh_token" {
		return s.refresh(ctx, req)
	}
	return s.exchangeCode(ctx, req)
}

// errDeadCode is one answer for every way a code can fail, so it says nothing about which.
var errDeadCode = refuse(CodeInvalidGrant, "the code has expired, was used already or doesn't match this request")

func (s *Service) exchangeCode(ctx context.Context, req TokenRequest) (Tokens, error) {
	if req.Code == "" || req.CodeVerifier == "" || req.RedirectURI == "" {
		return Tokens{}, refuse(CodeInvalidRequest, "code, code_verifier and redirect_uri are required")
	}
	// Taken before it is checked, so a code works for one try, right or wrong.
	grant, err := s.find(ctx, KindCode, req.Code, s.store.Take)
	if errors.Is(err, ErrNotFound) {
		return Tokens{}, errDeadCode
	}
	if err != nil {
		return Tokens{}, err
	}
	if grant.ClientID != req.ClientID || grant.RedirectURI != req.RedirectURI || !verifies(req.CodeVerifier, grant.CodeChallenge) {
		return Tokens{}, errDeadCode
	}
	invited, err := s.isInvited(ctx, grant)
	if err != nil {
		return Tokens{}, err
	}
	if !invited {
		return Tokens{}, errDeadCode
	}
	return s.issue(ctx, grant, "")
}

// errDeadRefresh is one answer for every way a refresh token can fail.
var errDeadRefresh = refuse(CodeInvalidGrant, "the refresh token has expired or doesn't match this client")

func (s *Service) refresh(ctx context.Context, req TokenRequest) (Tokens, error) {
	if req.RefreshToken == "" {
		return Tokens{}, refuse(CodeInvalidRequest, "refresh_token is required")
	}
	grant, err := s.find(ctx, KindRefresh, req.RefreshToken, s.store.Get)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Tokens{}, err
	}
	if err != nil || grant.ClientID != req.ClientID {
		return Tokens{}, errDeadRefresh
	}
	invited, err := s.isInvited(ctx, grant)
	if err != nil {
		return Tokens{}, err
	}
	if !invited {
		// Deleted, so it stays dead if the person is invited again: whoever holds it may not be them.
		if _, err := s.store.Take(ctx, GrantID(KindRefresh, req.RefreshToken)); err != nil && !errors.Is(err, ErrNotFound) {
			return Tokens{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
		return Tokens{}, errDeadRefresh
	}
	keep := req.RefreshToken
	if grant.ExpiresAt.Sub(s.now()) < RefreshRenewal {
		// The old one still works until it expires, in case this answer is lost.
		keep = ""
	}
	return s.issue(ctx, grant, keep)
}

// isInvited reports whether the grant's person is still on the invite list.
func (s *Service) isInvited(ctx context.Context, grant Grant) (bool, error) {
	err := s.invites.CheckInvited(ctx, grant.Email)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, auth.ErrNotInvited):
		return false, nil
	default:
		return false, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
}

// issue makes an access token for the grant's person and client, and a refresh token unless there is one to keep.
func (s *Service) issue(ctx context.Context, from Grant, refresh string) (Tokens, error) {
	grant := Grant{UserID: from.UserID, Email: from.Email, ClientID: from.ClientID}
	access, err := s.create(ctx, KindAccess, AccessTTL, grant)
	if err != nil {
		return Tokens{}, err
	}
	if refresh == "" {
		if refresh, err = s.create(ctx, KindRefresh, RefreshTTL, grant); err != nil {
			return Tokens{}, err
		}
	}
	return Tokens{Access: access, Refresh: refresh, AccessExpiry: AccessTTL}, nil
}

// User returns whose access token it is, or ErrInvalidToken. It doesn't check the invite list: the caller must.
func (s *Service) User(ctx context.Context, accessToken string) (auth.User, error) {
	grant, err := s.find(ctx, KindAccess, accessToken, s.store.Get)
	if errors.Is(err, ErrNotFound) {
		return auth.User{}, ErrInvalidToken
	}
	if err != nil {
		return auth.User{}, err
	}
	return auth.User{UID: grant.UserID, Email: grant.Email}, nil
}

// find reads a token's grant with Get or Take. It returns ErrNotFound for text no token can be, without asking
// the store, and for a grant that has expired but is still stored.
func (s *Service) find(ctx context.Context, kind Kind, token string, read func(context.Context, string) (Grant, error)) (Grant, error) {
	if !isTokenShaped(token) {
		return Grant{}, ErrNotFound
	}
	if err := s.lookups.take(sha256.Sum256([]byte(token))); err != nil {
		return Grant{}, err
	}
	grant, err := read(ctx, GrantID(kind, token))
	switch {
	case errors.Is(err, ErrNotFound):
		return Grant{}, ErrNotFound
	case err != nil:
		return Grant{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	case !s.now().Before(grant.ExpiresAt):
		return Grant{}, ErrNotFound
	}
	return grant, nil
}

// create stores the grant under a new random token and returns the token, or ErrBusy when its person has had
// MaxGrantsPerHour.
func (s *Service) create(ctx context.Context, kind Kind, ttl time.Duration, grant Grant) (string, error) {
	if ok, _ := s.made.Allow(grant.UserID); !ok {
		return "", ErrBusy
	}
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	grant.ExpiresAt = s.now().Add(ttl)
	if err := s.store.Create(ctx, GrantID(kind, token), grant); err != nil {
		return "", fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return token, nil
}

// isTokenShaped reports whether text is 32 bytes in base64url, as every code, token and S256 challenge is. A
// Firebase ID token never is.
func isTokenShaped(text string) bool {
	if len(text) != base64.RawURLEncoding.EncodedLen(tokenBytes) {
		return false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(text)
	return err == nil && len(raw) == tokenBytes
}

// verifies checks a PKCE verifier against its S256 challenge (RFC 7636, 4.6).
func verifies(verifier, challenge string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	return subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(challenge)) == 1
}
