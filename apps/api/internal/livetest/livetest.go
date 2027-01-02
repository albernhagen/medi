// Package livetest caps what the live tests (build tag integration) ask of the real services. A package
// with live tests calls Main from its TestMain. The caps are written in
// .github/workflows/live-sources.yml, which runs the tests every week; a run by hand has none.
package livetest

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
)

const (
	// CapsEnv holds the most requests one run may send each source, as "host=number" separated by white space.
	// A host covers its subdomains. Without it nothing is capped.
	CapsEnv = "LIVE_REQUEST_CAPS"
	// LogEnv is the file each request's source is added to, one a line. Every test process of a run shares
	// it, so the caps hold for the run. Run the packages one at a time (go test -p 1).
	LogEnv = "LIVE_REQUEST_LOG"
	// caicDomain is the Colorado Avalanche Information Center's. Its terms rule out automated checks, so no
	// live test may call it, whatever the caps say.
	caicDomain = "avalanche.state.co.us"
)

var (
	errCAIC     = errors.New("live tests never call CAIC's hosts")
	errUnlisted = errors.New("the host has no cap in " + CapsEnv)
	errCapped   = errors.New("the run's request cap is reached")
)

// Main runs a package's tests with every request through http.DefaultTransport, which all provider clients
// use, counted against the run's caps.
func Main(m *testing.M) {
	g, err := newGuard(os.Getenv(CapsEnv), os.Getenv(LogEnv), http.DefaultTransport)
	if err != nil {
		fmt.Fprintln(os.Stderr, "livetest:", err)
		os.Exit(1)
	}
	http.DefaultTransport = g
	os.Exit(m.Run())
}

// ParseCaps reads the value of CapsEnv.
func ParseCaps(text string) (map[string]int, error) {
	caps := map[string]int{}
	for _, entry := range strings.Fields(text) {
		host, number, _ := strings.Cut(entry, "=")
		limit, err := strconv.Atoi(number)
		if host == "" || err != nil || limit < 1 {
			return nil, fmt.Errorf("%s: %q is not host=number", CapsEnv, entry)
		}
		caps[host] = limit
	}
	return caps, nil
}

// guard refuses a request that is to CAIC, to a host with no cap, or over the host's cap.
type guard struct {
	next http.RoundTripper
	caps map[string]int // empty: nothing is capped
	log  string

	mu sync.Mutex
}

func newGuard(caps, log string, next http.RoundTripper) (*guard, error) {
	parsed, err := ParseCaps(caps)
	if err != nil {
		return nil, err
	}
	if len(parsed) > 0 && log == "" {
		return nil, fmt.Errorf("%s is set without %s, so the caps can't be counted", CapsEnv, LogEnv)
	}
	return &guard{next: next, caps: parsed, log: log}, nil
}

// RoundTrip sees every request on its own, redirects included.
func (g *guard) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := g.spend(req.URL.Hostname()); err != nil {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, err
	}
	return g.next.RoundTrip(req)
}

func (g *guard) spend(host string) error {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if within(host, caicDomain) {
		return fmt.Errorf("%s: %w", host, errCAIC)
	}
	if len(g.caps) == 0 {
		return nil
	}
	source := ""
	for domain := range g.caps {
		if within(host, domain) {
			source = domain
		}
	}
	if source == "" {
		return fmt.Errorf("%s: %w", host, errUnlisted)
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	sent, err := os.ReadFile(g.log)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read the request log: %w", err)
	}
	used := 0
	for _, line := range strings.Fields(string(sent)) {
		if line == source {
			used++
		}
	}
	if used >= g.caps[source] {
		return fmt.Errorf("%s: %w (%d)", source, errCapped, used)
	}
	// Counted before it is sent, so a request that fails counts too.
	if err := os.WriteFile(g.log, append(sent, source+"\n"...), 0o600); err != nil {
		return fmt.Errorf("write the request log: %w", err)
	}
	return nil
}

// within tells whether host is domain or one of its subdomains.
func within(host, domain string) bool {
	return host == domain || strings.HasSuffix(host, "."+domain)
}
