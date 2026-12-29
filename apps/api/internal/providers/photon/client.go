// Package photon calls Photon, the free place search over OpenStreetMap data run by Komoot at
// photon.komoot.io (ADR-0114). It implements places.Provider. Photon needs no key; Medi sends its
// provider User-Agent.
package photon

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"medi/internal/places"
	"medi/internal/providers/httpclient"
)

// API docs: https://github.com/komoot/photon#search-api
// Sample request: https://photon.komoot.io/api/?q=red+mountain+pass&limit=20&lang=en&bbox=-180,14,-50,84
const (
	baseURL = "https://photon.komoot.io/api/"
	// Timeout bounds one request. Search answers while the user types, so a slow answer is a failure.
	Timeout = 3 * time.Second
	// maxBodyBytes caps the answer. 20 features are about 10 KB.
	maxBodyBytes = 1 << 20
	// maxErrorBytes caps how much of an error body is logged.
	maxErrorBytes = 512
	// usAndCanada is a box around the US and Canada (minimum longitude, minimum latitude, maximum
	// longitude, maximum latitude). It also takes in Mexico and the Caribbean; the domain drops those by
	// country code. Alaska's islands west of 180 degrees fall outside it.
	usAndCanada = "-180,14,-50,84"
)

// Client calls Photon's search API.
type Client struct {
	httpClient *http.Client
	baseURL    string
	logger     *slog.Logger
}

// NewClient creates a client that sends userAgent on every request and gives up after Timeout.
func NewClient(logger *slog.Logger, userAgent string) *Client {
	hc := httpclient.New(userAgent)
	hc.Timeout = Timeout
	hc.CheckRedirect = httpsOnly
	return &Client{httpClient: hc, baseURL: baseURL, logger: logger.With("component", "photon-client")}
}

// httpsOnly refuses a redirect off HTTPS, and stops after 3.
func httpsOnly(req *http.Request, via []*http.Request) error {
	if req.URL.Scheme != "https" {
		return errors.New("redirect off https refused")
	}
	if len(via) >= 3 {
		return errors.New("too many redirects")
	}
	return nil
}

// Search asks Photon for up to limit places named like query, in English, inside a box around the US
// and Canada. Features without a point are skipped.
func (c *Client) Search(query string, limit int) ([]places.Candidate, error) {
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return nil, fmt.Errorf("parse base URL: %w", err)
	}
	q := url.Values{}
	q.Set("q", query)
	q.Set("limit", strconv.Itoa(limit))
	q.Set("lang", "en")
	q.Set("bbox", usAndCanada)
	u.RawQuery = q.Encode()

	resp, err := c.httpClient.Get(u.String())
	if err != nil {
		// The URL holds what the user typed; keep it out of logs and errors.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		c.logger.Warn("photon search failed", "error", err)
		return nil, fmt.Errorf("photon search: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBytes))
		c.logger.Warn("photon search answered an error", "status_code", resp.StatusCode, "response_body", string(body))
		return nil, fmt.Errorf("photon search returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read photon answer: %w", err)
	}
	if len(body) > maxBodyBytes {
		return nil, fmt.Errorf("photon answer is over %d bytes", maxBodyBytes)
	}
	var parsed SearchResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode photon answer: %w", err)
	}
	return Candidates(parsed), nil
}

// Candidates maps Photon's features to the domain's candidates. GeoJSON puts longitude first.
func Candidates(resp SearchResponse) []places.Candidate {
	out := make([]places.Candidate, 0, len(resp.Features))
	for _, f := range resp.Features {
		if len(f.Geometry.Coordinates) < 2 {
			continue
		}
		p := f.Properties
		out = append(out, places.Candidate{
			Name:        p.Name,
			OSMKey:      p.OSMKey,
			OSMValue:    p.OSMValue,
			County:      p.County,
			State:       p.State,
			Country:     p.Country,
			CountryCode: p.CountryCode,
			Longitude:   f.Geometry.Coordinates[0],
			Latitude:    f.Geometry.Coordinates[1],
		})
	}
	return out
}
