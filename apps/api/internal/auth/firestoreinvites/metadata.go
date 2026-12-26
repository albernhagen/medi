package firestoreinvites

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// MetadataURL is where Cloud Run gives the service account's access token. It answers only inside
// Google Cloud.
const MetadataURL = "http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/token"

// tokenEarly is how long before its expiry a token is fetched again.
const tokenEarly = time.Minute

// MetadataTokens is a TokenSource that fetches the service account's token from the metadata
// server and reuses it until a minute before it expires. Callers wait for one fetch at a time.
type MetadataTokens struct {
	client *http.Client
	url    string
	now    func() time.Time

	mu      sync.Mutex
	token   string
	expires time.Time
}

// NewMetadataTokens returns a MetadataTokens. A nil client gets one with Timeout; an empty url means
// MetadataURL; a nil now means time.Now.
func NewMetadataTokens(client *http.Client, url string, now func() time.Time) *MetadataTokens {
	if client == nil {
		client = &http.Client{Timeout: Timeout}
	}
	if url == "" {
		url = MetadataURL
	}
	if now == nil {
		now = time.Now
	}
	return &MetadataTokens{client: client, url: url, now: now}
}

// Token returns a token that is good for at least another minute.
func (m *MetadataTokens) Token(ctx context.Context) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.token != "" && m.now().Before(m.expires) {
		return m.token, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Metadata-Flavor", "Google")
	resp, err := m.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("metadata server: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("metadata server answered %d", resp.StatusCode)
	}
	var answer struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&answer); err != nil {
		return "", errors.New("metadata server answer is not JSON")
	}
	if answer.AccessToken == "" || answer.ExpiresIn <= 0 {
		return "", errors.New("metadata server gave no token")
	}
	m.token = answer.AccessToken
	m.expires = m.now().Add(time.Duration(answer.ExpiresIn)*time.Second - tokenEarly)
	return m.token, nil
}
