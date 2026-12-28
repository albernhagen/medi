// Package authaccounts is the adapter for digest.Accounts (MEDI-170, ADR-0081): it finds the
// Firebase Auth user IDs for an email with the Identity Toolkit admin call accounts:lookup. Saved
// areas are kept under the user ID (ADR-0067) and the invite list under the email (ADR-0066), so
// the digest needs this to join them.
//
// For a demo- project it talks to the Auth emulator with the emulator's admin token. For a real
// project it calls Google's Identity Toolkit with an OAuth access token from a TokenSource: in the
// Cloud Run job, the runtime service account's token from the metadata server (MEDI-204). The two
// can't mix: a real project refuses an emulator host and a demo- project needs one.
package authaccounts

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
)

const (
	// Timeout bounds one lookup.
	Timeout = 5 * time.Second
	// MaxBodyBytes caps one answer.
	MaxBodyBytes = 1 << 20
	// emulatorToken is the bearer token the Auth emulator treats as an admin.
	emulatorToken = "owner"
	// GoogleURL is Google's Identity Toolkit.
	GoogleURL = "https://identitytoolkit.googleapis.com"
)

// TokenSource returns an OAuth access token for Google's Identity Toolkit.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
}

// Options configures an Accounts.
type Options struct {
	// ProjectID is the Firebase project. A demo- project uses the emulator; any other uses Google.
	ProjectID string
	// EmulatorHost is FIREBASE_AUTH_EMULATOR_HOST (host:port). Required for a demo- project;
	// refused for a real one.
	EmulatorHost string
	// Tokens gives the access token for a real project. Required for a real project; ignored for a
	// demo- one.
	Tokens TokenSource
	// HTTPClient makes the calls; nil gets one with Timeout.
	HTTPClient *http.Client
	// BaseURL replaces http://<EmulatorHost> for a demo- project, or GoogleURL for a real one, for
	// tests.
	BaseURL string
}

// Accounts looks users up in Firebase Auth or its emulator.
type Accounts struct {
	http   *http.Client
	lookup string
	tokens TokenSource
}

// New returns an Accounts, or an error when the options mix a real project with the emulator, or
// lack what the project needs.
func New(opts Options) (*Accounts, error) {
	project := strings.TrimSpace(opts.ProjectID)
	if project == "" || strings.ContainsAny(project, "/?#%") {
		return nil, fmt.Errorf("authaccounts: %q is not a project ID", opts.ProjectID)
	}
	emulator := strings.TrimSpace(opts.EmulatorHost)
	path := "/v1/projects/" + url.PathEscape(project) + "/accounts:lookup"
	base := opts.BaseURL
	tokens := opts.Tokens
	if strings.HasPrefix(project, "demo-") {
		if base == "" {
			if emulator == "" {
				return nil, errors.New("authaccounts: a demo- project needs the Auth emulator host")
			}
			base = "http://" + emulator
		}
		// The emulator serves the API under its Google host name.
		path = "/identitytoolkit.googleapis.com" + path
		tokens = staticToken(emulatorToken)
	} else {
		if emulator != "" {
			return nil, errors.New("authaccounts: a real project can't use the Auth emulator")
		}
		if tokens == nil {
			return nil, errors.New("authaccounts: a real project needs a token source")
		}
		if base == "" {
			base = GoogleURL
		}
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: Timeout}
	}
	return &Accounts{
		http:   client,
		lookup: strings.TrimSuffix(base, "/") + path,
		tokens: tokens,
	}, nil
}

type staticToken string

func (t staticToken) Token(context.Context) (string, error) { return string(t), nil }

// UserIDs returns the user ID of each account whose email is the given one, case aside. No account
// is an empty list.
func (a *Accounts) UserIDs(ctx context.Context, email string) ([]string, error) {
	raw, err := json.Marshal(map[string][]string{"email": {email}})
	if err != nil {
		return nil, err
	}
	token, err := a.tokens.Token(ctx)
	if err != nil {
		return nil, fmt.Errorf("auth access token: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.lookup, bytes.NewReader(raw))
	if err != nil {
		return nil, errors.New("auth lookup request could not be built")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.http.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return nil, fmt.Errorf("auth lookup: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("auth lookup answer: %w", err)
	}
	if len(body) > MaxBodyBytes {
		return nil, errors.New("auth lookup answer is too large")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("auth lookup answered %d", resp.StatusCode)
	}
	var answer struct {
		Users []struct {
			LocalID string `json:"localId"`
			Email   string `json:"email"`
		} `json:"users"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return nil, fmt.Errorf("auth lookup answer is not JSON: %w", err)
	}
	ids := []string{}
	for _, u := range answer.Users {
		// Only the asked-for email counts, in case the lookup ever matches more loosely.
		if u.LocalID != "" && strings.EqualFold(strings.TrimSpace(u.Email), strings.TrimSpace(email)) {
			ids = append(ids, u.LocalID)
		}
	}
	return ids, nil
}
