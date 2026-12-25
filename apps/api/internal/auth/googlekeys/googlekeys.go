// Package googlekeys is the adapter for auth.KeySource: it fetches the public certificates Google
// signs Firebase ID tokens with and caches them for as long as Google's Cache-Control allows.
package googlekeys

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"medi/internal/auth"
)

// CertsURL is where Google publishes the Firebase ID token signing certificates.
const CertsURL = "https://www.googleapis.com/robot/v1/metadata/x509/securetoken@system.gserviceaccount.com"

const (
	// Timeout bounds one certificate fetch.
	Timeout = 10 * time.Second
	// maxBodyBytes caps the certificate answer; Google's is about 4 KB.
	maxBodyBytes = 64 << 10
	// maxKeys caps how many keys one answer may hold; Google publishes two or three.
	maxKeys = 10
	// defaultTTL is used when Google sends no max-age; minTTL and maxTTL bound what it sends.
	defaultTTL = time.Hour
	minTTL     = time.Minute
	maxTTL     = 24 * time.Hour
	// failureTTL is how long a failed fetch is remembered, so sign-ins during an outage answer at
	// once instead of each waiting for its own timeout.
	failureTTL = 10 * time.Second
)

// Source fetches and caches Google's signing keys. It fetches again only once the cache has
// expired, so a token with an unknown key ID can't make it call Google on every request. A failed
// fetch is remembered for failureTTL.
type Source struct {
	client *http.Client
	url    string
	now    func() time.Time

	mu         sync.Mutex // guards the fields below; never held during a fetch
	keys       map[string]*rsa.PublicKey
	expires    time.Time
	lastErr    error
	retryAfter time.Time
	refresh    *refresh // the fetch in progress, if any
}

// refresh is one fetch that every waiting caller shares. keys and err are set before done closes.
type refresh struct {
	done chan struct{}
	keys map[string]*rsa.PublicKey
	err  error
}

// New returns a Source. A nil client gets one with Timeout; an empty url means CertsURL; a nil
// now means time.Now.
func New(client *http.Client, url string, now func() time.Time) *Source {
	if client == nil {
		client = &http.Client{Timeout: Timeout}
	}
	if url == "" {
		url = CertsURL
	}
	if now == nil {
		now = time.Now
	}
	return &Source{client: client, url: url, now: now}
}

// PublicKey returns the key with this ID. It returns auth.ErrKeysUnavailable when the keys could
// not be fetched or ctx ended first, and another error when the ID is not one of them.
func (s *Source) PublicKey(ctx context.Context, keyID string) (*rsa.PublicKey, error) {
	keys, err := s.current(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", auth.ErrKeysUnavailable, err)
	}
	key, ok := keys[keyID]
	if !ok {
		return nil, errors.New("googlekeys: unknown key ID")
	}
	return key, nil
}

// current returns the cached keys, or waits for one shared fetch, for at most as long as ctx lasts.
func (s *Source) current(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	s.mu.Lock()
	if s.keys != nil && s.now().Before(s.expires) {
		defer s.mu.Unlock()
		return s.keys, nil
	}
	if s.now().Before(s.retryAfter) {
		defer s.mu.Unlock()
		return nil, s.lastErr
	}
	r := s.refresh
	if r == nil {
		r = &refresh{done: make(chan struct{})}
		s.refresh = r
		// The keys are for every caller, so one that gives up must not end the fetch for the rest.
		// The client's timeout still bounds it.
		go s.runRefresh(context.WithoutCancel(ctx), r)
	}
	s.mu.Unlock()

	select {
	case <-r.done:
		return r.keys, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *Source) runRefresh(ctx context.Context, r *refresh) {
	keys, ttl, err := s.fetch(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.lastErr, s.retryAfter = err, s.now().Add(failureTTL)
	} else {
		s.keys, s.expires = keys, s.now().Add(ttl)
	}
	r.keys, r.err = keys, err
	s.refresh = nil
	close(r.done)
}

func (s *Source) fetch(ctx context.Context) (map[string]*rsa.PublicKey, time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url, nil)
	if err != nil {
		return nil, 0, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("certificates answered %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, 0, err
	}
	if len(body) > maxBodyBytes {
		return nil, 0, errors.New("certificate answer is too large")
	}
	var pems map[string]string
	if err := json.Unmarshal(body, &pems); err != nil {
		return nil, 0, fmt.Errorf("certificate answer is not JSON: %w", err)
	}
	if len(pems) == 0 || len(pems) > maxKeys {
		return nil, 0, fmt.Errorf("certificate answer has %d keys", len(pems))
	}
	keys := make(map[string]*rsa.PublicKey, len(pems))
	for id, text := range pems {
		key, err := parseCertificate(text)
		if err != nil {
			return nil, 0, fmt.Errorf("key %q: %w", id, err)
		}
		keys[id] = key
	}
	return keys, cacheTTL(resp.Header.Get("Cache-Control")), nil
}

func parseCertificate(text string) (*rsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(text))
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, errors.New("not a PEM certificate")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := cert.PublicKey.(*rsa.PublicKey)
	if !ok {
		return nil, errors.New("not an RSA key")
	}
	return key, nil
}

// cacheTTL reads max-age from a Cache-Control header, bounded to minTTL..maxTTL.
func cacheTTL(header string) time.Duration {
	for _, part := range strings.Split(header, ",") {
		name, value, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok || !strings.EqualFold(name, "max-age") {
			continue
		}
		seconds, err := strconv.Atoi(value)
		if err != nil {
			return defaultTTL
		}
		return min(max(time.Duration(seconds)*time.Second, minTTL), maxTTL)
	}
	return defaultTTL
}
