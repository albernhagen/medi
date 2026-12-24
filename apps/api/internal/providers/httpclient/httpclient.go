// Package httpclient builds the HTTP client every provider client uses. It adds the
// configured User-Agent header to each outgoing request: NWS requires one and
// OpenStreetMap Nominatim expects one.
package httpclient

import "net/http"

type userAgentTransport struct {
	userAgent string
	next      http.RoundTripper
}

func (t userAgentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// RoundTrippers must not modify the caller's request, so send a copy.
	clone := req.Clone(req.Context())
	clone.Header.Set("User-Agent", t.userAgent)
	return t.next.RoundTrip(clone)
}

// New returns an http.Client that sends userAgent on every request.
func New(userAgent string) *http.Client {
	return &http.Client{
		Transport: userAgentTransport{userAgent: userAgent, next: http.DefaultTransport},
	}
}
