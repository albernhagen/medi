// Package firestoreinvites is the adapter for auth.InviteList (MEDI-94, ADR-0066): the invite list
// is the Firestore collection `invites`, one document per email, whose ID is auth.InviteID(email)
// and which holds the normalised email so the invite command can list it.
//
// It calls Firestore's REST API with net/http. Against the emulator it uses plain HTTP and the
// emulator's admin token; against Google it sends an OAuth access token from a TokenSource.
// Firestore security rules apply only to browser and mobile clients, so the API's service account
// is not bound by the deny-all rules in firestore.rules.
package firestoreinvites

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"medi/internal/auth"
)

const (
	// Collection is the Firestore collection that holds the invites.
	Collection = "invites"
	// GoogleURL is Firestore's REST API.
	GoogleURL = "https://firestore.googleapis.com/v1/"
	// Timeout bounds one Firestore call.
	Timeout = 5 * time.Second
	// emulatorToken is the bearer token the Firestore emulator treats as an admin, skipping the
	// security rules, as the server SDKs do.
	emulatorToken = "owner"
	// maxBodyBytes caps one Firestore answer; an invite document is about 300 bytes.
	maxBodyBytes = 1 << 20
	// listPageSize and maxListPages cap List at 3,000 invites, far above the ~10 Medi plans for.
	listPageSize = 300
	maxListPages = 10
)

// TokenSource returns an OAuth access token for Firestore.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
}

// StaticToken is a TokenSource that always returns the same token, such as one from
// `gcloud auth print-access-token` for the invite command.
type StaticToken string

// Token returns the token.
func (t StaticToken) Token(context.Context) (string, error) {
	if t == "" {
		return "", errors.New("no access token")
	}
	return string(t), nil
}

// Options configures a Store.
type Options struct {
	// ProjectID is the GCP or Firebase project that holds the database. Required.
	ProjectID string
	// EmulatorHost is FIRESTORE_EMULATOR_HOST (host:port). When set, the Store talks plain HTTP
	// to the emulator with its admin token, and Tokens is ignored.
	EmulatorHost string
	// Tokens gives the access token for Google's Firestore. Required unless EmulatorHost is set.
	Tokens TokenSource
	// UserProject, when set, is sent as X-Goog-User-Project, which Google asks for when the token
	// is a person's (gcloud) rather than a service account's.
	UserProject string
	// Client makes the calls; nil gets one with Timeout.
	Client *http.Client
	// BaseURL replaces GoogleURL, for tests.
	BaseURL string
	// Now stamps new invites; nil means time.Now.
	Now func() time.Time
}

// Store reads and changes the invite list.
type Store struct {
	client      *http.Client
	documents   string // .../projects/<p>/databases/(default)/documents/
	tokens      TokenSource
	userProject string
	now         func() time.Time
}

// New returns a Store, or an error when the options can't reach any database.
func New(opts Options) (*Store, error) {
	if strings.TrimSpace(opts.ProjectID) == "" {
		return nil, errors.New("firestoreinvites: a project ID is required")
	}
	if strings.ContainsAny(opts.ProjectID, "/?#") {
		return nil, fmt.Errorf("firestoreinvites: %q is not a project ID", opts.ProjectID)
	}
	base := opts.BaseURL
	tokens := opts.Tokens
	if opts.EmulatorHost != "" {
		if base == "" {
			base = "http://" + opts.EmulatorHost + "/v1/"
		}
		tokens = StaticToken(emulatorToken)
	}
	if base == "" {
		base = GoogleURL
	}
	if tokens == nil {
		return nil, errors.New("firestoreinvites: a token source is required outside the emulator")
	}
	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: Timeout}
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &Store{
		client:      client,
		documents:   strings.TrimSuffix(base, "/") + "/projects/" + opts.ProjectID + "/databases/(default)/documents/",
		tokens:      tokens,
		userProject: opts.UserProject,
		now:         now,
	}, nil
}

type stringValue struct {
	StringValue string `json:"stringValue"`
}

type document struct {
	Fields struct {
		Email stringValue `json:"email"`
	} `json:"fields"`
}

// IsInvited reports whether the email has an invite document. Any answer but found or not found
// is an error, so the caller fails closed.
func (s *Store) IsInvited(ctx context.Context, email string) (bool, error) {
	status, _, err := s.do(ctx, http.MethodGet, s.docURL(email), nil)
	if err != nil {
		return false, err
	}
	switch status {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	default:
		return false, fmt.Errorf("firestore answered %d", status)
	}
}

// Add writes the email's invite document, replacing one that is already there.
func (s *Store) Add(ctx context.Context, email string) error {
	body, err := json.Marshal(map[string]any{
		"fields": map[string]any{
			"email":   map[string]string{"stringValue": auth.NormaliseEmail(email)},
			"addedAt": map[string]string{"timestampValue": s.now().UTC().Format(time.RFC3339)},
		},
	})
	if err != nil {
		return err
	}
	status, _, err := s.do(ctx, http.MethodPatch, s.docURL(email), body)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("firestore answered %d", status)
	}
	return nil
}

// Remove deletes the email's invite document. It reports false when there was none.
func (s *Store) Remove(ctx context.Context, email string) (bool, error) {
	invited, err := s.IsInvited(ctx, email)
	if err != nil || !invited {
		return false, err
	}
	status, _, err := s.do(ctx, http.MethodDelete, s.docURL(email), nil)
	if err != nil {
		return false, err
	}
	if status != http.StatusOK {
		return false, fmt.Errorf("firestore answered %d", status)
	}
	return true, nil
}

// List returns every invited email, at most listPageSize*maxListPages.
func (s *Store) List(ctx context.Context) ([]string, error) {
	var emails []string
	pageToken := ""
	for range maxListPages {
		query := url.Values{"pageSize": {fmt.Sprint(listPageSize)}, "mask.fieldPaths": {"email"}}
		if pageToken != "" {
			query.Set("pageToken", pageToken)
		}
		status, body, err := s.do(ctx, http.MethodGet, s.documents+Collection+"?"+query.Encode(), nil)
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("firestore answered %d", status)
		}
		var page struct {
			Documents     []document `json:"documents"`
			NextPageToken string     `json:"nextPageToken"`
		}
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, fmt.Errorf("firestore list answer is not JSON: %w", err)
		}
		for _, d := range page.Documents {
			emails = append(emails, d.Fields.Email.StringValue)
		}
		if page.NextPageToken == "" {
			return emails, nil
		}
		pageToken = page.NextPageToken
	}
	return nil, fmt.Errorf("more than %d invites: refusing to read further", listPageSize*maxListPages)
}

func (s *Store) docURL(email string) string {
	return s.documents + Collection + "/" + auth.InviteID(email)
}

// do makes one call and returns the status and the body, at most maxBodyBytes. Its errors never
// carry the URL, which holds the email's hash.
func (s *Store) do(ctx context.Context, method, target string, body []byte) (int, []byte, error) {
	token, err := s.tokens.Token(ctx)
	if err != nil {
		return 0, nil, fmt.Errorf("firestore access token: %w", err)
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return 0, nil, errors.New("firestore request could not be built")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if s.userProject != "" {
		req.Header.Set("X-Goog-User-Project", s.userProject)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return 0, nil, fmt.Errorf("firestore %s: %w", method, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return 0, nil, fmt.Errorf("firestore answer: %w", err)
	}
	if len(data) > maxBodyBytes {
		return 0, nil, errors.New("firestore answer is too large")
	}
	return resp.StatusCode, data, nil
}
