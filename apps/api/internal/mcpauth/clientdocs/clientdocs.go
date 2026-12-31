// Package clientdocs is the adapter for mcpauth.Documents (MEDI-830, ADR-0333): it fetches a client's metadata
// document over https. mcpauth allows only addresses on claude.ai and claude.com.
package clientdocs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"medi/internal/mcpauth"
)

const (
	// timeout bounds one fetch, the body included.
	timeout = 5 * time.Second
	// maxBytes caps one document.
	maxBytes = 16 << 10
)

// Fetcher fetches documents.
type Fetcher struct {
	http      *http.Client
	userAgent string
}

var _ mcpauth.Documents = (*Fetcher)(nil)

// New returns a Fetcher that sends userAgent. transport is nil outside tests.
func New(userAgent string, transport http.RoundTripper) *Fetcher {
	return &Fetcher{userAgent: userAgent, http: &http.Client{
		Timeout:       timeout,
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Fetch returns the document's body. Any answer but 200 is an error, a redirect included.
func (f *Fetcher) Fetch(ctx context.Context, address string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New("the request could not be built")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", f.userAgent)
	resp, err := f.http.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the client's site answered %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxBytes {
		return nil, fmt.Errorf("the document is over %d bytes", maxBytes)
	}
	return body, nil
}
