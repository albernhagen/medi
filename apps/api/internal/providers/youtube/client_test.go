package youtube

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medi/internal/videoforecast"
)

const testKey = "test-youtube-key"

// Invented channel and videos; never real data.
const (
	channelsJSON = `{"items":[{"contentDetails":{"relatedPlaylists":{"uploads":"UUtest"}}}]}`
	itemsJSON    = `{"items":[{"contentDetails":{"videoId":"aaaaaaaaaa1"}},{"contentDetails":{"videoId":"bbbbbbbbbb2"}},
{"contentDetails":{"videoId":"cccccccccc3"}},{"contentDetails":{"videoId":"dddddddddd4"}},{"contentDetails":{"videoId":"bad id"}}]}`
	videosJSON = `{"items":[
{"id":"aaaaaaaaaa1","snippet":{"title":" Mountain Weather Update 12/30 ","publishedAt":"2026-12-30T13:00:00Z","liveBroadcastContent":"none"},"status":{"privacyStatus":"public","uploadStatus":"processed"}},
{"id":"bbbbbbbbbb2","snippet":{"title":"Mountain Weather Update premiere","publishedAt":"2026-12-30T15:00:00Z","liveBroadcastContent":"upcoming"},"status":{"privacyStatus":"public","uploadStatus":"processed"}},
{"id":"cccccccccc3","snippet":{"title":"Members only","publishedAt":"2026-12-29T15:00:00Z","liveBroadcastContent":"none"},"status":{"privacyStatus":"unlisted","uploadStatus":"processed"}},
{"id":"dddddddddd4","snippet":{"title":"Still processing","publishedAt":"2026-12-29T15:00:00Z","liveBroadcastContent":"none"},"status":{"privacyStatus":"public","uploadStatus":"uploaded"}}]}`
)

type seen struct {
	paths []string
	keys  []string
	query []string
}

func server(t *testing.T, s *seen, status int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.paths = append(s.paths, r.URL.Path)
		s.keys = append(s.keys, r.Header.Get("X-Goog-Api-Key"))
		s.query = append(s.query, r.URL.RawQuery)
		if status != 0 {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":{"message":"invented error"}}`))
			return
		}
		switch r.URL.Path {
		case "/channels":
			_, _ = w.Write([]byte(channelsJSON))
		case "/playlistItems":
			_, _ = w.Write([]byte(itemsJSON))
		case "/videos":
			_, _ = w.Write([]byte(videosJSON))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestNewestReadsOnlyTheDataAPIAndKeepsWatchableVideos(t *testing.T) {
	var s seen
	srv := server(t, &s, 0)
	got, err := NewClient(testKey, "medi-test", srv.URL).Newest(context.Background(), "TheChristomer", 50)
	if err != nil {
		t.Fatal(err)
	}
	want := []videoforecast.Video{{ID: "aaaaaaaaaa1", Title: "Mountain Weather Update 12/30", PublishedAt: time.Date(2026, 12, 30, 13, 0, 0, 0, time.UTC)}}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("Newest = %+v, want %+v", got, want)
	}
	if strings.Join(s.paths, " ") != "/channels /playlistItems /videos" {
		t.Errorf("paths = %v", s.paths)
	}
	for i, k := range s.keys {
		if k != testKey {
			t.Errorf("call %d key header = %q", i, k)
		}
		if strings.Contains(s.query[i], testKey) {
			t.Errorf("call %d has the key in its URL", i)
		}
	}
	if !strings.Contains(s.query[0], "forHandle=%40TheChristomer") || !strings.Contains(s.query[1], "playlistId=UUtest") {
		t.Errorf("queries = %v", s.query)
	}
	if !strings.Contains(s.query[2], "id=aaaaaaaaaa1%2Cbbbbbbbbbb2%2Ccccccccccc3%2Cdddddddddd4&") {
		t.Errorf("videos query = %s", s.query[2])
	}
}

func TestDefaultBaseURLIsTheDataAPI(t *testing.T) {
	if c := NewClient(testKey, "medi-test", ""); c.baseURL != "https://www.googleapis.com/youtube/v3" {
		t.Errorf("baseURL = %s", c.baseURL)
	}
}

func TestNewestErrorCarriesStatusNotKey(t *testing.T) {
	var s seen
	srv := server(t, &s, http.StatusForbidden)
	_, err := NewClient(testKey, "medi-test", srv.URL).Newest(context.Background(), "TheChristomer", 50)
	var status *videoforecast.StatusError
	if !errors.As(err, &status) || status.Status != http.StatusForbidden {
		t.Fatalf("err = %v, want a 403 status error", err)
	}
	if strings.Contains(err.Error(), testKey) || strings.Contains(err.Error(), srv.URL) {
		t.Errorf("error %q holds the key or URL", err)
	}
}

func TestNewestWithoutKeyMakesNoCall(t *testing.T) {
	var s seen
	srv := server(t, &s, 0)
	if _, err := NewClient(" ", "medi-test", srv.URL).Newest(context.Background(), "TheChristomer", 50); err == nil || len(s.paths) != 0 {
		t.Errorf("err = %v, calls = %d", err, len(s.paths))
	}
}

func TestNewestWithUnknownChannel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer srv.Close()
	if _, err := NewClient(testKey, "medi-test", srv.URL).Newest(context.Background(), "nobody", 50); err == nil {
		t.Error("want an error for a missing channel")
	}
}
