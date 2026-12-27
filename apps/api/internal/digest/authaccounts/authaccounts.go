// Package authaccounts is the adapter for digest.Accounts (MEDI-170, ADR-0081): it finds the
// Firebase Auth user IDs for an email with the Identity Toolkit admin call accounts:lookup. Saved
// areas are kept under the user ID (ADR-0067) and the invite list under the email (ADR-0066), so
// the digest needs this to join them.
//
// For now it talks only to the Auth emulator, with the emulator's admin token, so it needs no
// credential. Reading Google's real Auth is a later change.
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
)

// Options configures an Accounts.
type Options struct {
	// ProjectID is the Firebase project. It must be a demo- project.
	ProjectID string
	// EmulatorHost is FIREBASE_AUTH_EMULATOR_HOST (host:port). Required.
	EmulatorHost string
	// HTTPClient makes the calls; nil gets one with Timeout.
	HTTPClient *http.Client
	// BaseURL replaces http://<EmulatorHost>, for tests.
	BaseURL string
}

// Accounts looks users up in the Auth emulator.
type Accounts struct {
	http   *http.Client
	lookup string
}

// New returns an Accounts, or an error when the options don't name a demo- project on the emulator.
func New(opts Options) (*Accounts, error) {
	project := strings.TrimSpace(opts.ProjectID)
	if !strings.HasPrefix(project, "demo-") || strings.ContainsAny(project, "/?#%") {
		return nil, fmt.Errorf("authaccounts: %q is not a demo- project; only the Auth emulator is supported", opts.ProjectID)
	}
	base := opts.BaseURL
	if base == "" {
		if strings.TrimSpace(opts.EmulatorHost) == "" {
			return nil, errors.New("authaccounts: the Auth emulator host is required")
		}
		base = "http://" + opts.EmulatorHost
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: Timeout}
	}
	return &Accounts{
		http:   client,
		lookup: strings.TrimSuffix(base, "/") + "/identitytoolkit.googleapis.com/v1/projects/" + url.PathEscape(project) + "/accounts:lookup",
	}, nil
}

// UserIDs returns the user ID of each account whose email is the given one, case aside. No account
// is an empty list.
func (a *Accounts) UserIDs(ctx context.Context, email string) ([]string, error) {
	raw, err := json.Marshal(map[string][]string{"email": {email}})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.lookup, bytes.NewReader(raw))
	if err != nil {
		return nil, errors.New("auth lookup request could not be built")
	}
	req.Header.Set("Authorization", "Bearer "+emulatorToken)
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
