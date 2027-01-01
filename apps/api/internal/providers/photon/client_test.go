package photon

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"medi/internal/places"
)

// sampleServer answers every request with the recorded "red mountain pass" sample and keeps the last request.
func sampleServer(t *testing.T) (*httptest.Server, *http.Request) {
	t.Helper()
	body, err := os.ReadFile("testdata/search_red_mountain_pass.json")
	if err != nil {
		t.Fatal(err)
	}
	var last http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		last = *r
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv, &last
}

func testClient(url string) *Client {
	c := NewClient(slog.New(slog.DiscardHandler), "medi-test (https://example.com/contact)")
	c.baseURL = url + "/api/"
	c.reverseURL = url + "/reverse"
	return c
}

func TestSearch_GivenTheSample_ThenSendsTheQueryAndUserAgentAndMapsLongitudeFirst(t *testing.T) {
	srv, last := sampleServer(t)
	got, err := testClient(srv.URL).Search("red mountain pass", 20)
	if err != nil {
		t.Fatal(err)
	}

	q := last.URL.Query()
	if last.URL.Path != "/api/" || q.Get("q") != "red mountain pass" || q.Get("limit") != "20" || q.Get("lang") != "en" || q.Get("bbox") != usAndCanada {
		t.Errorf("request = %s, want /api/ with q, limit 20, lang en and the US and Canada box", last.URL)
	}
	if ua := last.Header.Get("User-Agent"); ua != "medi-test (https://example.com/contact)" {
		t.Errorf("User-Agent = %q", ua)
	}
	// 13 features, one without coordinates.
	if len(got) != 12 {
		t.Fatalf("got %d candidates, want 12", len(got))
	}
	want := places.Candidate{
		Name: "Red Mountain Pass", OSMKey: "mountain_pass", OSMValue: "yes",
		County: "San Juan County", State: "Colorado", Country: "United States", CountryCode: "US",
		Latitude: 37.8986, Longitude: -107.7123,
	}
	if got[0] != want {
		t.Errorf("first = %+v, want %+v", got[0], want)
	}
}

func TestSearch_GivenTheSampleThroughTheDomain_ThenAtMost8CoveredPlacesWithKindAndRegion(t *testing.T) {
	srv, _ := sampleServer(t)
	svc := places.NewService(testClient(srv.URL), nil, nil, func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) })

	got, err := svc.Search("Red Mountain Pass", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != places.MaxResults {
		t.Fatalf("got %d places, want %d", len(got), places.MaxResults)
	}
	want := []places.Place{
		{Name: "Red Mountain Pass", Kind: "pass", Region: "San Juan County, Colorado, United States", Latitude: 37.8986, Longitude: -107.7123},
		{Name: "Red Mountain No 3", Kind: "peak", Region: "Ouray County, Colorado, United States", Latitude: 37.9124, Longitude: -107.7187},
		{Name: "RED Mountain Resort", Kind: "ski area", Region: "Regional District of Kootenay Boundary, British Columbia, Canada", Latitude: 49.1033, Longitude: -117.8197},
		{Name: "Red Mountain Pass Trailhead", Kind: "trailhead", Region: "San Juan County, Colorado, United States", Latitude: 37.8889, Longitude: -107.7062},
		{Name: "Ouray", Kind: "town", Region: "Ouray County, Colorado, United States", Latitude: 38.0228, Longitude: -107.6712},
		{Name: "Red Mountain Lake", Kind: "lake", Region: "Ouray County, Colorado, United States", Latitude: 37.9301, Longitude: -107.7343},
		{Name: "Red Mountain Saddle", Kind: "pass", Region: "Gallatin County, Montana, United States", Latitude: 45.2833, Longitude: -111.0912},
		{Name: "Red Mountain Mine", Kind: "other", Region: "Ouray County, Colorado, United States", Latitude: 37.9054, Longitude: -107.7101},
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("place %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	for _, p := range got {
		if strings.Contains(p.Region, "Mexico") {
			t.Errorf("a place outside the US and Canada came back: %+v", p)
		}
	}
}

func TestSearch_GivenAnErrorStatus_ThenFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, strings.Repeat("x", 5000), http.StatusTooManyRequests)
	}))
	defer srv.Close()
	if _, err := testClient(srv.URL).Search("red mountain", 20); err == nil {
		t.Fatal("want an error for a 429")
	}
}

func TestSearch_GivenASlowAnswer_ThenTimesOut(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-release
	}))
	defer srv.Close()
	defer close(release)

	if Timeout != 3*time.Second {
		t.Errorf("Timeout = %s, want 3s", Timeout)
	}
	c := testClient(srv.URL)
	c.httpClient.Timeout = 50 * time.Millisecond
	_, err := c.Search("red mountain", 20)
	if err == nil {
		t.Fatal("want a timeout error")
	}
}

func TestSearch_GivenABodyOverTheCap_ThenFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"type":"FeatureCollection","features":[],"pad":"`))
		_, _ = w.Write([]byte(strings.Repeat("x", maxBodyBytes)))
		_, _ = w.Write([]byte(`"}`))
	}))
	defer srv.Close()
	if _, err := testClient(srv.URL).Search("red mountain", 20); err == nil {
		t.Fatal("want an error for a body over the cap")
	}
}

func TestHTTPSOnly_GivenARedirectToHTTP_ThenRefused(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "http://photon.komoot.io/api/", nil)
	if err := httpsOnly(req, nil); err == nil {
		t.Fatal("want a redirect off https refused")
	}
	req, _ = http.NewRequest(http.MethodGet, "https://photon.komoot.io/api/", nil)
	if err := httpsOnly(req, nil); err != nil {
		t.Fatalf("https redirect refused: %v", err)
	}
	if err := httpsOnly(req, make([]*http.Request, 3)); err == nil {
		t.Fatal("want too many redirects refused")
	}
}

func TestNear_GivenAPoint_ThenAsksReverseForPeaksPassesAndSkiAreasInsideTheRadius(t *testing.T) {
	srv, last := sampleServer(t)
	got, err := testClient(srv.URL).Near(37.8986, -107.7123, 10, 20)
	if err != nil {
		t.Fatal(err)
	}
	q := last.URL.Query()
	// 10 miles is 16.09 km, rounded up to Photon's whole kilometres.
	if last.URL.Path != "/reverse" || q.Get("lat") != "37.8986" || q.Get("lon") != "-107.7123" ||
		q.Get("radius") != "17" || q.Get("limit") != "20" || q.Get("lang") != "en" {
		t.Errorf("request = %s, want /reverse with the point, 17 km, limit 20 and lang en", last.URL)
	}
	for _, tag := range q["osm_tag"] {
		key, value, _ := strings.Cut(tag, ":")
		if kind := places.KindOf(key, value); kind != places.KindPeak && kind != places.KindPass && kind != places.KindSkiArea {
			t.Errorf("asked for %s, which the domain calls %s", tag, kind)
		}
		if tag == "natural:hill" {
			t.Error("asked for natural:hill: hills could fill the limit before a pass or ski area")
		}
	}
	if len(q["osm_tag"]) != 6 {
		t.Errorf("osm_tag = %v, want the 6 peak, pass and ski area tags", q["osm_tag"])
	}
	if len(got) != 12 {
		t.Errorf("got %d candidates, want 12", len(got))
	}
}

func TestNear_GivenAnErrorStatus_ThenFailsWithoutThePointInTheError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "slow down", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	c := testClient(srv.URL)
	if _, err := c.Near(37.8986, -107.7123, 10, 20); err == nil {
		t.Fatal("want an error for a 429")
	}
	srv.Close()
	if _, err := c.Near(37.8986, -107.7123, 10, 20); err == nil || strings.Contains(err.Error(), "37.8986") {
		t.Fatalf("err = %v, want one without the point", err)
	}
}
