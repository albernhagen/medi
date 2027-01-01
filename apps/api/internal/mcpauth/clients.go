package mcpauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
	"unicode"
)

const (
	// maxClients caps the client documents kept, each for clientTTL.
	maxClients = 20
	clientTTL  = time.Hour
	// failedClientTTL is how long a document that couldn't be fetched or used is not asked for again.
	failedClientTTL = time.Minute
	// maxFetchesPerMinute caps the documents one process asks for, whoever asks.
	maxFetchesPerMinute = 30
	// maxURLBytes caps a client ID and a redirect URI.
	maxURLBytes = 1024
	// maxClientName caps the name shown to the person, in characters.
	maxClientName = 100
)

// Documents fetches a client's metadata document. Service calls it only with an address isClientID accepts.
type Documents interface {
	// Fetch returns the body of the document at address. It must have a timeout and a size limit, and must not
	// follow a redirect.
	Fetch(ctx context.Context, address string) ([]byte, error)
}

// client is what Medi uses of a client's metadata document.
type client struct {
	name         string
	redirectURIs []string
}

// isClientID reports whether id is an https address on claude.ai or claude.com, written in its plain form: no
// port, user name, query, fragment or dot segments. Nothing is ever sent to any other address.
func isClientID(id string) bool {
	if len(id) > maxURLBytes {
		return false
	}
	u, err := url.Parse(id)
	if err != nil || u.Scheme != "https" || (u.Host != "claude.ai" && u.Host != "claude.com") {
		return false
	}
	return len(u.Path) > 1 && id == "https://"+u.Host+u.EscapedPath() && u.JoinPath().EscapedPath() == u.EscapedPath()
}

// client returns the client an ID names, from its document. Requests that arrive together share one fetch.
func (s *Service) client(ctx context.Context, id string) (client, error) {
	if id == "" {
		return client{}, refuse(CodeInvalidRequest, "client_id is required")
	}
	if !isClientID(id) {
		return client{}, refuse(CodeInvalidClient, "client_id must be an https address on claude.ai or claude.com")
	}
	return s.clients.Load(id, s.now(),
		func() (client, error) {
			if ok, _ := s.fetches.Allow("fetches"); !ok {
				return client{}, ErrBusy
			}
			// The fetch is shared, so one caller hanging up must not fail the others. It has its own timeout.
			body, err := s.documents.Fetch(context.WithoutCancel(ctx), id)
			if err != nil {
				return client{}, fmt.Errorf("client document: %w: %w", ErrUnavailable, err)
			}
			return parseClient(id, body)
		},
		func(_ client, err error) time.Duration {
			switch {
			case err == nil:
				return clientTTL
			case errors.Is(err, ErrBusy):
				return 0 // nothing was fetched
			default:
				return failedClientTTL
			}
		})
}

// parseClient reads a client's document, which must name its own address as the client ID.
func parseClient(id string, body []byte) (client, error) {
	var doc struct {
		ClientID     string   `json:"client_id"`
		ClientName   string   `json:"client_name"`
		RedirectURIs []string `json:"redirect_uris"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return client{}, refuse(CodeInvalidClient, "the client's document is not the JSON expected")
	}
	if doc.ClientID != id {
		return client{}, refuse(CodeInvalidClient, "the client's document is for another client_id")
	}
	if len(doc.RedirectURIs) == 0 {
		return client{}, refuse(CodeInvalidClient, "the client's document lists no redirect_uris")
	}
	return client{name: displayName(doc.ClientName), redirectURIs: doc.RedirectURIs}, nil
}

// displayName is the client's name on one line, without invisible characters, or "Claude" when it has none:
// only Anthropic's own hosts get this far.
func displayName(name string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r):
			return -1
		}
		return r
	}, name)
	name = strings.Join(strings.Fields(name), " ")
	if runes := []rune(name); len(runes) > maxClientName {
		name = string(runes[:maxClientName])
	}
	if name == "" {
		return "Claude"
	}
	return name
}

// redirect returns the parsed redirect URI and whether the client's document lists it: the same text, or, for
// an http address on the person's own computer, the same text but for the port (RFC 8252, 7.3).
func (c client) redirect(uri string) (*url.URL, bool) {
	if uri == "" || len(uri) > maxURLBytes || strings.Contains(uri, "#") {
		return nil, false
	}
	u, err := url.Parse(uri)
	// url.Parse allows an empty port, as in "localhost:", which the consent page would not know as this computer.
	if err != nil || u.Host == "" || strings.HasSuffix(u.Host, ":") || u.User != nil {
		return nil, false
	}
	loopback := isLoopback(u)
	if u.Scheme != "https" && !loopback {
		return nil, false
	}
	for _, listed := range c.redirectURIs {
		if listed == uri {
			return u, true
		}
		if l, err := url.Parse(listed); err == nil && loopback && isLoopback(l) && withoutPort(l) == withoutPort(u) {
			return u, true
		}
	}
	return nil, false
}

// isLoopback reports whether u is an http address on the computer that opens it, by one of the two names
// allowed.
func isLoopback(u *url.URL) bool {
	return u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1")
}

// withoutPort is the address with its port left out.
func withoutPort(u *url.URL) string {
	plain := *u
	if host, _, err := net.SplitHostPort(u.Host); err == nil {
		plain.Host = host
	}
	return plain.String()
}
