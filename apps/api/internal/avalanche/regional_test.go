package avalanche

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"medi/internal/providers/caic"
)

// Invented text in the shape of CAIC's answers; never CAIC's own words.
const regionalAreasJSON = `{"type":"FeatureCollection","features":[
{"type":"Feature","properties":{"id":"area-north"},"geometry":{"type":"MultiPolygon","coordinates":[[[[-109,40],[-102,40],[-102,41],[-109,41],[-109,40]]]]}},
{"type":"Feature","properties":{"id":"area-central"},"geometry":{"type":"MultiPolygon","coordinates":[[[[-109,38.5],[-102,38.5],[-102,40],[-109,40],[-109,38.5]]]]}}]}`

var regionalNow = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

func regionalProducts() []caic.Product {
	return []caic.Product{
		{ID: "p-north", Type: "regionaldiscussion", AreaID: "area-north", PublicTitle: "Northern Mountains Regional Discussion",
			IssueDateTime: regionalNow.Add(-12 * time.Hour), ExpiryDateTime: regionalNow.Add(11 * time.Hour),
			Message: `<p>Invented north text.</p>`},
		{ID: "p-central", Type: "regionaldiscussion", AreaID: "area-central", PublicTitle: "Central Mountains Regional Discussion",
			IssueDateTime: regionalNow.Add(-12 * time.Hour), ExpiryDateTime: regionalNow.Add(12 * time.Hour),
			Message: `<p onclick="x()">Invented <a href="https://example.com/a">central</a> text.</p><script>bad()</script>`},
	}
}

type fakeCAIC struct {
	robots      *caic.RobotsResponse
	robotsErr   error
	products    []caic.Product
	productsErr error
	areasErr    error
	calls       []string
}

func (f *fakeCAIC) GetRobots() (*caic.RobotsResponse, error) {
	f.calls = append(f.calls, "robots")
	if f.robotsErr != nil {
		return nil, f.robotsErr
	}
	if f.robots == nil {
		return &caic.RobotsResponse{StatusCode: http.StatusNotFound}, nil
	}
	return f.robots, nil
}

func (f *fakeCAIC) GetRegionalDiscussions() ([]caic.Product, error) {
	f.calls = append(f.calls, "products")
	if f.productsErr != nil {
		return nil, f.productsErr
	}
	if f.products == nil {
		return regionalProducts(), nil
	}
	return f.products, nil
}

func (f *fakeCAIC) GetRegionalAreas() (*caic.AreaCollection, error) {
	f.calls = append(f.calls, "areas")
	if f.areasErr != nil {
		return nil, f.areasErr
	}
	var a caic.AreaCollection
	if err := json.Unmarshal([]byte(regionalAreasJSON), &a); err != nil {
		panic(err)
	}
	return &a, nil
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newRegional(f *fakeCAIC) (RegionalDiscussionService, *clock) {
	return newRegionalWithHistory(f, &fakeHistory{}, io.Discard)
}

func newRegionalWithHistory(f *fakeCAIC, history DiscussionStore, logs io.Writer) (RegionalDiscussionService, *clock) {
	c := &clock{t: regionalNow}
	return NewRegionalDiscussionServiceWithProvider(slog.New(slog.NewTextHandler(logs, nil)), f, history, "medi (+https://example.org/contact)", c.now), c
}

const (
	centralLat, centralLon = 39.5, -106.0
)

func TestRegional_GivenAPointInARegion_ThenReadsRobotsFirstAndReturnsItsSanitisedText(t *testing.T) {
	f := &fakeCAIC{}
	svc, _ := newRegional(f)
	d, err := svc.GetRegionalDiscussion(centralLat, centralLon)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.calls, ",") != "robots,areas,products" {
		t.Errorf("calls = %v, want robots first", f.calls)
	}
	if d.Title != "Central Mountains" || d.Expired || !d.IssuedAt.Equal(regionalNow.Add(-12*time.Hour)) {
		t.Errorf("discussion = %+v", d)
	}
	want := `<p>Invented <a href="https://example.com/a" rel="noopener noreferrer nofollow">central</a> text.</p>`
	if d.Content != want {
		t.Errorf("content = %q, want %q", d.Content, want)
	}
}

func TestRegional_GivenASecondPointBeforeTheEarliestExpiry_ThenServesTheCacheWithoutARequest(t *testing.T) {
	f := &fakeCAIC{}
	svc, c := newRegional(f)
	if _, err := svc.GetRegionalDiscussion(centralLat, centralLon); err != nil {
		t.Fatal(err)
	}
	c.t = regionalNow.Add(10 * time.Hour) // the north text expires at 11 hours
	d, err := svc.GetRegionalDiscussion(40.5, -106)
	if err != nil {
		t.Fatal(err)
	}
	if d.Title != "Northern Mountains" || len(f.calls) != 3 {
		t.Errorf("title %q, calls %v: want the cached answers", d.Title, f.calls)
	}
	c.t = regionalNow.Add(11*time.Hour + time.Minute)
	if _, err := svc.GetRegionalDiscussion(40.5, -106); err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.calls, ",") != "robots,areas,products,products" {
		t.Errorf("calls = %v, want only the text asked again after its expiry", f.calls)
	}
}

func TestRegional_GivenTextThatExpiresSoon_ThenKeepsItAtLeastAnHour(t *testing.T) {
	products := regionalProducts()
	products[0].ExpiryDateTime = regionalNow.Add(5 * time.Minute)
	f := &fakeCAIC{products: products}
	svc, c := newRegional(f)
	if _, err := svc.GetRegionalDiscussion(centralLat, centralLon); err != nil {
		t.Fatal(err)
	}
	c.t = regionalNow.Add(59 * time.Minute)
	d, err := svc.GetRegionalDiscussion(40.5, -106)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 3 {
		t.Errorf("calls = %v, want no new request within the hour", f.calls)
	}
	if !d.Expired {
		t.Error("the north text expired at 5 minutes: want expired")
	}
}

func TestRegional_GivenRobotsDisallowsAvid_ThenPausesForADayWithoutAskingForTheText(t *testing.T) {
	f := &fakeCAIC{robots: &caic.RobotsResponse{StatusCode: http.StatusOK, Body: "User-agent: *\nDisallow: /avid/\n"}}
	svc, c := newRegional(f)
	if _, err := svc.GetRegionalDiscussion(centralLat, centralLon); !errors.Is(err, ErrDiscussionPaused) {
		t.Fatalf("err = %v, want paused", err)
	}
	c.t = regionalNow.Add(23 * time.Hour)
	if _, err := svc.GetRegionalDiscussion(centralLat, centralLon); !errors.Is(err, ErrDiscussionPaused) {
		t.Fatalf("err = %v, want still paused", err)
	}
	if strings.Join(f.calls, ",") != "robots" {
		t.Errorf("calls = %v, want robots.txt only, once", f.calls)
	}
	f.robots = &caic.RobotsResponse{StatusCode: http.StatusOK, Body: "User-agent: *\nDisallow:\n"}
	c.t = regionalNow.Add(24*time.Hour + time.Minute)
	if _, err := svc.GetRegionalDiscussion(centralLat, centralLon); err != nil {
		t.Fatalf("after a day: err = %v", err)
	}
	if strings.Join(f.calls, ",") != "robots,robots,areas,products" {
		t.Errorf("calls = %v, want robots.txt read again after a day", f.calls)
	}
}

func TestRegional_GivenCAICRefuses_ThenPausesForADay(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			f := &fakeCAIC{productsErr: &caic.StatusError{StatusCode: status}}
			svc, c := newRegional(f)
			if _, err := svc.GetRegionalDiscussion(centralLat, centralLon); !errors.Is(err, ErrDiscussionPaused) {
				t.Fatalf("err = %v, want paused", err)
			}
			f.productsErr = nil
			c.t = regionalNow.Add(23 * time.Hour)
			if _, err := svc.GetRegionalDiscussion(centralLat, centralLon); !errors.Is(err, ErrDiscussionPaused) {
				t.Fatalf("err = %v, want still paused", err)
			}
			if len(f.calls) != 3 {
				t.Errorf("calls = %v, want none while paused", f.calls)
			}
		})
	}
}

func TestRegional_GivenRobotsAnswers403_ThenPauses(t *testing.T) {
	f := &fakeCAIC{robots: &caic.RobotsResponse{StatusCode: http.StatusForbidden}}
	svc, _ := newRegional(f)
	if _, err := svc.GetRegionalDiscussion(centralLat, centralLon); !errors.Is(err, ErrDiscussionPaused) {
		t.Fatalf("err = %v, want paused", err)
	}
	if len(f.calls) != 1 {
		t.Errorf("calls = %v", f.calls)
	}
}

func TestRegional_GivenAFailure_ThenTriesAgainOnlyAfterAnHour(t *testing.T) {
	f := &fakeCAIC{productsErr: errors.New("connection reset")}
	svc, c := newRegional(f)
	if _, err := svc.GetRegionalDiscussion(centralLat, centralLon); !errors.Is(err, ErrSourceFailed) {
		t.Fatalf("err = %v, want source failed", err)
	}
	f.productsErr = nil
	c.t = regionalNow.Add(59 * time.Minute)
	if _, err := svc.GetRegionalDiscussion(centralLat, centralLon); !errors.Is(err, ErrSourceFailed) {
		t.Fatalf("err = %v, want the failure kept", err)
	}
	c.t = regionalNow.Add(61 * time.Minute)
	if _, err := svc.GetRegionalDiscussion(centralLat, centralLon); err != nil {
		t.Fatalf("after an hour: err = %v", err)
	}
	if strings.Join(f.calls, ",") != "robots,areas,products,products" {
		t.Errorf("calls = %v", f.calls)
	}
}

func TestRegional_GivenRobotsFails_ThenNoOtherRequest(t *testing.T) {
	f := &fakeCAIC{robots: &caic.RobotsResponse{StatusCode: http.StatusBadGateway}}
	svc, _ := newRegional(f)
	if _, err := svc.GetRegionalDiscussion(centralLat, centralLon); !errors.Is(err, ErrSourceFailed) {
		t.Fatalf("err = %v", err)
	}
	if strings.Join(f.calls, ",") != "robots" {
		t.Errorf("calls = %v", f.calls)
	}
}

func TestRegional_GivenAPointOutsideColorado_ThenNoDiscussionAndNoTextRequest(t *testing.T) {
	f := &fakeCAIC{}
	svc, _ := newRegional(f)
	if _, err := svc.GetRegionalDiscussion(45, -110); !errors.Is(err, ErrNoDiscussion) {
		t.Fatalf("err = %v", err)
	}
	if strings.Join(f.calls, ",") != "robots,areas" {
		t.Errorf("calls = %v", f.calls)
	}
}

func TestRegional_GivenABadLatitude_ThenNoRequest(t *testing.T) {
	f := &fakeCAIC{}
	svc, _ := newRegional(f)
	if _, err := svc.GetRegionalDiscussion(91, 0); !errors.Is(err, ErrInvalidLatitude) {
		t.Fatalf("err = %v", err)
	}
	if len(f.calls) != 0 {
		t.Errorf("calls = %v", f.calls)
	}
}

func TestTextTTL(t *testing.T) {
	p := regionalProducts()
	if got := textTTL(p, regionalNow); got != 11*time.Hour {
		t.Errorf("ttl = %v, want the earliest expiry, 11h", got)
	}
	p[0].ExpiryDateTime = regionalNow.Add(-time.Hour)
	if got := textTTL(p, regionalNow); got != time.Hour {
		t.Errorf("ttl = %v, want at least an hour", got)
	}
	p[0].ExpiryDateTime, p[1].ExpiryDateTime = regionalNow.Add(72*time.Hour), time.Time{}
	if got := textTTL(p, regionalNow); got != 24*time.Hour {
		t.Errorf("ttl = %v, want at most a day", got)
	}
}
