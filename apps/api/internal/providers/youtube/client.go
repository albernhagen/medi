// Package youtube reads a channel's newest uploads from the YouTube Data API v3 (MEDI-420,
// ADR-0146). It implements videoforecast.Uploads with three reads, 3 quota units a run:
// channels.list (the channel's uploads playlist, by handle), playlistItems.list (its newest video
// IDs) and videos.list (title, publish time and status). It keeps only public, processed videos that
// are not an upcoming or live broadcast.
//
// It calls only www.googleapis.com, never youtube.com: no pages, captions, audio or video. It sends
// the API key in the X-Goog-Api-Key header, so the key is never in a URL or an error.
package youtube

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"medi/internal/providers/httpclient"
	"medi/internal/videoforecast"
)

// BaseURL is the YouTube Data API v3.
const BaseURL = "https://www.googleapis.com/youtube/v3"

const (
	// requestTimeout bounds each read.
	requestTimeout = 15 * time.Second
	// maxResponseBytes caps one answer; a page of 50 videos is well under it.
	maxResponseBytes = 1 << 20
	// maxResults is the most the API returns in one page.
	maxResults = 50
)

// service names YouTube in errors.
const service = "YouTube Data API"

// Client reads the YouTube Data API with an API key.
type Client struct {
	http    *http.Client
	apiKey  string
	baseURL string
}

var _ videoforecast.Uploads = (*Client)(nil)

// NewClient returns a Client. An empty baseURL means BaseURL; tests point it at a local server.
func NewClient(apiKey, userAgent, baseURL string) *Client {
	hc := httpclient.New(userAgent)
	hc.Timeout = requestTimeout
	if baseURL == "" {
		baseURL = BaseURL
	}
	return &Client{http: hc, apiKey: strings.TrimSpace(apiKey), baseURL: strings.TrimRight(baseURL, "/")}
}

// Newest returns up to max (at most 50) of the channel's newest uploads that can be watched now.
func (c *Client) Newest(ctx context.Context, handle string, max int) ([]videoforecast.Video, error) {
	if c.apiKey == "" {
		return nil, errors.New("youtube: no API key")
	}
	max = min(max, maxResults)
	if max < 1 {
		return nil, nil
	}
	var channels channelsResponse
	if err := c.get(ctx, "channels", url.Values{"part": {"contentDetails"}, "forHandle": {"@" + handle}}, &channels); err != nil {
		return nil, err
	}
	if len(channels.Items) == 0 || channels.Items[0].ContentDetails.RelatedPlaylists.Uploads == "" {
		return nil, fmt.Errorf("youtube: no channel with the handle @%s", handle)
	}
	var items playlistItemsResponse
	if err := c.get(ctx, "playlistItems", url.Values{
		"part":       {"contentDetails"},
		"playlistId": {channels.Items[0].ContentDetails.RelatedPlaylists.Uploads},
		"maxResults": {strconv.Itoa(max)},
	}, &items); err != nil {
		return nil, err
	}
	var ids []string
	for _, it := range items.Items {
		if id := it.ContentDetails.VideoID; videoforecast.ValidVideoID(id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	var videos videosResponse
	if err := c.get(ctx, "videos", url.Values{"part": {"snippet,status"}, "id": {strings.Join(ids, ",")}, "maxResults": {strconv.Itoa(maxResults)}}, &videos); err != nil {
		return nil, err
	}
	return mapVideos(videos), nil
}

// mapVideos keeps the public, processed videos that are not upcoming or live, with a valid ID and
// publish time.
func mapVideos(r videosResponse) []videoforecast.Video {
	var out []videoforecast.Video
	for _, v := range r.Items {
		if !videoforecast.ValidVideoID(v.ID) || v.Status.PrivacyStatus != "public" || v.Status.UploadStatus != "processed" {
			continue
		}
		if v.Snippet.LiveBroadcastContent != "" && v.Snippet.LiveBroadcastContent != "none" {
			continue
		}
		published, err := time.Parse(time.RFC3339, v.Snippet.PublishedAt)
		if err != nil {
			continue
		}
		out = append(out, videoforecast.Video{ID: v.ID, Title: strings.TrimSpace(v.Snippet.Title), PublishedAt: published.UTC()})
	}
	return out
}

// get reads one resource into out. An answer other than 200 is a *videoforecast.StatusError.
func (c *Client) get(ctx context.Context, resource string, query url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/"+resource+"?"+query.Encode(), nil)
	if err != nil {
		return errors.New("youtube: the request could not be built")
	}
	req.Header.Set("X-Goog-Api-Key", c.apiKey)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return fmt.Errorf("youtube %s: %w", resource, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponseBytes))
		return &videoforecast.StatusError{Service: service, Status: resp.StatusCode}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return fmt.Errorf("youtube %s: read the answer: %w", resource, err)
	}
	if len(data) > maxResponseBytes {
		return fmt.Errorf("youtube %s: the answer is over %d bytes", resource, maxResponseBytes)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("youtube %s: the answer is not JSON", resource)
	}
	return nil
}
