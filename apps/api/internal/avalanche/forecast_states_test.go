package avalanche

import (
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"medi/internal/providers/nac"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Aspen, inside CAIC's Aspen zone in the map layer snapshot.
const aspenLat, aspenLon = 39.11539, -107.65840

func loadForecastSnapshot(t *testing.T) *nac.ForecastResponse {
	t.Helper()
	data, err := os.ReadFile("testdata/nac_forecast_response.json")
	if err != nil {
		t.Fatalf("read forecast testdata: %v", err)
	}
	var resp nac.ForecastResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		t.Fatalf("unmarshal forecast: %v", err)
	}
	return &resp
}

// fakeClock is a settable clock for tests.
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }

// countingMapLayer counts map layer fetches.
type countingMapLayer struct {
	resp  *nac.MapLayerResponse
	err   error
	calls int
}

func (m *countingMapLayer) GetMapLayer() (*nac.MapLayerResponse, error) {
	m.calls++
	return m.resp, m.err
}

// countingForecast counts forecast fetches.
type countingForecast struct {
	resp  *nac.ForecastResponse
	err   error
	calls int
}

func (f *countingForecast) GetForecast(centerId string, zoneId int) (*nac.ForecastResponse, error) {
	f.calls++
	return f.resp, f.err
}

func newTestService(ml MapLayerProvider, fp ForecastProvider, clock *fakeClock) *avalancheService {
	return newAvalancheService(slog.New(slog.DiscardHandler), ml, fp, clock.now)
}

func TestGetForecast_ReturnsForecastBeforeExpiry(t *testing.T) {
	fc := loadForecastSnapshot(t)
	clock := &fakeClock{t: fc.ExpiresTime.Add(-time.Hour)}
	svc := newTestService(&countingMapLayer{resp: loadMapLayerSnapshot(t)}, &countingForecast{resp: fc}, clock)

	got, err := svc.GetForecast(aspenLat, aspenLon)
	if err != nil {
		t.Fatalf("GetForecast() error = %v", err)
	}
	if got.Expired {
		t.Error("Expired = true, want false")
	}
	if len(got.DangerRatings) != 2 {
		t.Fatalf("DangerRatings = %d, want 2 (today and tomorrow)", len(got.DangerRatings))
	}
	today := got.DangerRatings[0]
	if today.ValidDay != "current" || today.Lower != DangerConsiderable || today.Middle != DangerHigh || today.Upper != DangerHigh {
		t.Errorf("today = %+v, want current 3/4/4", today)
	}
	if !strings.Contains(got.BottomLine, "Avalanche Warning has been extended") {
		t.Errorf("BottomLine lost its words: %q", got.BottomLine)
	}
	if got.ForecastURL == "" || got.PublishedTime.IsZero() || got.ExpiresTime.IsZero() {
		t.Errorf("missing link or times: url=%q published=%v expires=%v", got.ForecastURL, got.PublishedTime, got.ExpiresTime)
	}
}

func TestGetForecast_ExpiredHasNoDangerRatings(t *testing.T) {
	fc := loadForecastSnapshot(t)
	for _, now := range []time.Time{fc.ExpiresTime, fc.ExpiresTime.Add(time.Minute)} {
		svc := newTestService(&countingMapLayer{resp: loadMapLayerSnapshot(t)}, &countingForecast{resp: fc}, &fakeClock{t: now})

		got, err := svc.GetForecast(aspenLat, aspenLon)
		if err != nil {
			t.Fatalf("GetForecast() error = %v", err)
		}
		if !got.Expired {
			t.Errorf("at %v: Expired = false, want true", now)
		}
		if len(got.DangerRatings) != 0 {
			t.Errorf("at %v: DangerRatings = %v, want none", now, got.DangerRatings)
		}
		if got.BottomLine == "" || len(got.Problems) == 0 {
			t.Errorf("at %v: expired forecast should keep its text and problems", now)
		}
	}
}

func TestGetForecast_MissingExpiryCountsAsExpired(t *testing.T) {
	fc := loadForecastSnapshot(t)
	fc.ExpiresTime = time.Time{}
	svc := newTestService(&countingMapLayer{resp: loadMapLayerSnapshot(t)}, &countingForecast{resp: fc}, &fakeClock{t: fc.PublishedTime})

	got, err := svc.GetForecast(aspenLat, aspenLon)
	if err != nil {
		t.Fatalf("GetForecast() error = %v", err)
	}
	if !got.Expired || len(got.DangerRatings) != 0 {
		t.Errorf("Expired = %v, ratings = %d; want expired with no ratings", got.Expired, len(got.DangerRatings))
	}
}

func TestGetForecast_MissingRatingIsNoRating(t *testing.T) {
	fc := loadForecastSnapshot(t)
	fc.Danger[0].Lower = -1 // avalanche.org's "no rating"
	fc.Danger[0].Middle = 0 // a null in the JSON decodes to 0
	svc := newTestService(&countingMapLayer{resp: loadMapLayerSnapshot(t)}, &countingForecast{resp: fc}, &fakeClock{t: fc.PublishedTime})

	got, err := svc.GetForecast(aspenLat, aspenLon)
	if err != nil {
		t.Fatalf("GetForecast() error = %v", err)
	}
	today := got.DangerRatings[0]
	if today.Lower.Rated() || today.Middle.Rated() {
		t.Errorf("lower=%v middle=%v, want both unrated", today.Lower, today.Middle)
	}
	if !today.Upper.Rated() {
		t.Errorf("upper=%v, want rated", today.Upper)
	}
}

func TestGetForecast_NullDangerDecodesAsNoRating(t *testing.T) {
	var resp nac.ForecastResponse
	if err := json.Unmarshal([]byte(`{"id":1,"danger":[{"lower":null,"middle":null,"upper":null,"valid_day":"current"}]}`), &resp); err != nil {
		t.Fatal(err)
	}
	ratings := mapDangerRatings(&resp)
	if ratings[0].Lower.Rated() || ratings[0].Middle.Rated() || ratings[0].Upper.Rated() {
		t.Errorf("ratings = %+v, want all unrated", ratings[0])
	}
}

func TestGetForecast_TextIsSanitized(t *testing.T) {
	fc := loadForecastSnapshot(t)
	fc.BottomLine = `<p onmouseover="x()">Stay off steep slopes.</p><script>steal()</script><a href="javascript:x()">more</a>`
	fc.ForecastAvalancheProblems[0].Discussion = `<img src=x onerror=alert(1)>Wind slabs`
	svc := newTestService(&countingMapLayer{resp: loadMapLayerSnapshot(t)}, &countingForecast{resp: fc}, &fakeClock{t: fc.PublishedTime})

	got, err := svc.GetForecast(aspenLat, aspenLon)
	if err != nil {
		t.Fatalf("GetForecast() error = %v", err)
	}
	if got.BottomLine != "<p>Stay off steep slopes.</p><a>more</a>" {
		t.Errorf("BottomLine = %q", got.BottomLine)
	}
	if got.Problems[0].Discussion != "Wind slabs" {
		t.Errorf("Problems[0].Discussion = %q", got.Problems[0].Discussion)
	}
}

func TestGetForecast_NoZoneIsNotAFailure(t *testing.T) {
	fp := &countingForecast{}
	svc := newTestService(&countingMapLayer{resp: loadMapLayerSnapshot(t)}, fp, &fakeClock{})

	_, err := svc.GetForecast(30.0, -40.0) // the Atlantic
	if !errors.Is(err, ErrNoZone) {
		t.Fatalf("error = %v, want ErrNoZone", err)
	}
	if errors.Is(err, ErrSourceFailed) {
		t.Error("no zone must not be ErrSourceFailed")
	}
	if fp.calls != 0 {
		t.Errorf("forecast fetched %d times, want 0", fp.calls)
	}
}

func TestGetForecast_OffSeasonZone(t *testing.T) {
	ml := loadMapLayerSnapshot(t)
	nac.FindZone(aspenLat, aspenLon, ml).Properties.OffSeason = true
	fc := loadForecastSnapshot(t)

	for name, tc := range map[string]struct {
		resp *nac.ForecastResponse
		now  time.Time
	}{
		"nothing published":     {nil, fc.PublishedTime},
		"last forecast expired": {fc, fc.ExpiresTime},
	} {
		svc := newTestService(&countingMapLayer{resp: ml}, &countingForecast{resp: tc.resp}, &fakeClock{t: tc.now})
		_, err := svc.GetForecast(aspenLat, aspenLon)
		if !errors.Is(err, ErrOffSeason) || !errors.Is(err, ErrNoForecast) {
			t.Errorf("%s: error = %v, want ErrOffSeason (an ErrNoForecast)", name, err)
		}
	}

	// The Adirondacks published a current forecast on 2026-12-25 while still marked off-season.
	svc := newTestService(&countingMapLayer{resp: ml}, &countingForecast{resp: fc}, &fakeClock{t: fc.PublishedTime})
	if got, err := svc.GetForecast(aspenLat, aspenLon); err != nil || got.BottomLine == "" {
		t.Errorf("current forecast in an off-season zone: got %v, %v; want the forecast", got, err)
	}
}

func TestGetForecast_NoForecastProduct(t *testing.T) {
	other := loadForecastSnapshot(t)
	other.ProductType = "watch"
	for name, resp := range map[string]*nac.ForecastResponse{
		"nil":           nil,
		"empty":         {},
		"other product": other,
	} {
		t.Run(name, func(t *testing.T) {
			svc := newTestService(&countingMapLayer{resp: loadMapLayerSnapshot(t)}, &countingForecast{resp: resp}, &fakeClock{})
			_, err := svc.GetForecast(aspenLat, aspenLon)
			if !errors.Is(err, ErrNoForecast) || errors.Is(err, ErrSourceFailed) {
				t.Fatalf("error = %v, want ErrNoForecast only", err)
			}
		})
	}
}

func TestGetForecast_SummaryKeepsItsText(t *testing.T) {
	// Mount Washington's early-season answer: text, and no danger ratings.
	summary := loadForecastSnapshot(t)
	summary.ProductType = "summary"
	summary.Danger = nil
	svc := newTestService(&countingMapLayer{resp: loadMapLayerSnapshot(t)}, &countingForecast{resp: summary}, &fakeClock{t: summary.PublishedTime})

	got, err := svc.GetForecast(aspenLat, aspenLon)
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != KindSummary || got.BottomLine == "" || len(got.DangerRatings) != 0 || got.LinkOnly {
		t.Errorf("kind=%q bottomLine=%q ratings=%d linkOnly=%v; want a summary with text and no ratings",
			got.Kind, got.BottomLine, len(got.DangerRatings), got.LinkOnly)
	}
}

func TestGetForecast_LinkOnlyForecast(t *testing.T) {
	// Utah's answer: an id, times and a link, with every content field empty.
	fc := loadForecastSnapshot(t)
	fc.BottomLine, fc.HazardDiscussion, fc.Danger, fc.ForecastAvalancheProblems = "", "", nil, nil
	ml := loadMapLayerSnapshot(t)
	nac.FindZone(aspenLat, aspenLon, ml).Properties.DangerLevel = 2

	for name, tc := range map[string]struct {
		now  time.Time
		want DangerLevel
	}{
		"current": {fc.PublishedTime, DangerModerate},
		"expired": {fc.ExpiresTime, DangerNone},
	} {
		svc := newTestService(&countingMapLayer{resp: ml}, &countingForecast{resp: fc}, &fakeClock{t: tc.now})
		got, err := svc.GetForecast(aspenLat, aspenLon)
		if err != nil {
			t.Fatal(err)
		}
		if !got.LinkOnly || got.OverallDanger != tc.want || got.ForecastURL == "" {
			t.Errorf("%s: linkOnly=%v overall=%v url=%q, want true, %v and a link", name, got.LinkOnly, got.OverallDanger, got.ForecastURL, tc.want)
		}
	}
}

func TestGetForecast_SourceFailures(t *testing.T) {
	down := errors.New("connection refused")
	tests := map[string]*avalancheService{
		"map layer": newTestService(&countingMapLayer{err: down}, &countingForecast{}, &fakeClock{}),
		"forecast":  newTestService(&countingMapLayer{resp: loadMapLayerSnapshot(t)}, &countingForecast{err: down}, &fakeClock{}),
	}
	for name, svc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := svc.GetForecast(aspenLat, aspenLon)
			if !errors.Is(err, ErrSourceFailed) || !errors.Is(err, down) {
				t.Fatalf("error = %v, want ErrSourceFailed wrapping the cause", err)
			}
			if errors.Is(err, ErrNoZone) || errors.Is(err, ErrNoForecast) {
				t.Error("a failure must not look like no zone or no forecast")
			}
		})
	}
}

func TestGetForecast_InvalidCoordinates(t *testing.T) {
	svc := newTestService(&countingMapLayer{}, &countingForecast{}, &fakeClock{})
	if _, err := svc.GetForecast(91, 0); !errors.Is(err, ErrInvalidLatitude) {
		t.Errorf("lat 91: error = %v, want ErrInvalidLatitude", err)
	}
	if _, err := svc.GetForecast(math.NaN(), 0); !errors.Is(err, ErrInvalidLatitude) {
		t.Errorf("lat NaN: error = %v, want ErrInvalidLatitude", err)
	}
	if _, err := svc.GetForecast(0, math.NaN()); !errors.Is(err, ErrInvalidLongitude) {
		t.Errorf("lon NaN: error = %v, want ErrInvalidLongitude", err)
	}
	if _, err := svc.GetForecast(0, -181); !errors.Is(err, ErrInvalidLongitude) {
		t.Errorf("lon -181: error = %v, want ErrInvalidLongitude", err)
	}
}

func TestGetForecast_CachesMapLayerForAnHour(t *testing.T) {
	fc := loadForecastSnapshot(t)
	clock := &fakeClock{t: fc.PublishedTime}
	ml := &countingMapLayer{resp: loadMapLayerSnapshot(t)}
	svc := newTestService(ml, &countingForecast{resp: fc}, clock)

	for _, step := range []time.Duration{0, 30 * time.Minute, 29 * time.Minute} {
		clock.t = clock.t.Add(step)
		if _, err := svc.GetForecast(aspenLat, aspenLon); err != nil {
			t.Fatal(err)
		}
	}
	if ml.calls != 1 {
		t.Errorf("map layer fetched %d times within an hour, want 1", ml.calls)
	}
	clock.t = clock.t.Add(time.Minute) // 60 minutes after the first fetch
	if _, err := svc.GetForecast(aspenLat, aspenLon); err != nil {
		t.Fatal(err)
	}
	if ml.calls != 2 {
		t.Errorf("map layer fetched %d times after an hour, want 2", ml.calls)
	}
}

func TestGetForecast_CachesForecastFor15MinutesNotPastExpiry(t *testing.T) {
	fc := loadForecastSnapshot(t)
	clock := &fakeClock{t: fc.PublishedTime}
	fp := &countingForecast{resp: fc}
	svc := newTestService(&countingMapLayer{resp: loadMapLayerSnapshot(t)}, fp, clock)

	call := func() {
		t.Helper()
		if _, err := svc.GetForecast(aspenLat, aspenLon); err != nil {
			t.Fatal(err)
		}
	}
	call()
	clock.t = clock.t.Add(14 * time.Minute)
	call()
	if fp.calls != 1 {
		t.Fatalf("forecast fetched %d times within 15 minutes, want 1", fp.calls)
	}
	clock.t = clock.t.Add(time.Minute)
	call()
	if fp.calls != 2 {
		t.Fatalf("forecast fetched %d times after 15 minutes, want 2", fp.calls)
	}

	// Five minutes before expiry the cache entry lasts only until expiry.
	clock.t = fc.ExpiresTime.Add(-5 * time.Minute)
	call()
	calls := fp.calls
	clock.t = fc.ExpiresTime
	call()
	if fp.calls != calls+1 {
		t.Errorf("forecast served from cache past its expiry time")
	}
}

func TestGetForecast_KeepsAFailureForAMinute(t *testing.T) {
	fc := loadForecastSnapshot(t)
	clock := &fakeClock{t: fc.PublishedTime}
	ml := &countingMapLayer{err: errors.New("down")}
	svc := newTestService(ml, &countingForecast{resp: fc}, clock)
	for range 2 {
		if _, err := svc.GetForecast(aspenLat, aspenLon); !errors.Is(err, ErrSourceFailed) {
			t.Fatalf("error = %v, want ErrSourceFailed", err)
		}
	}
	if ml.calls != 1 {
		t.Errorf("map layer fetched %d times within a minute of a failure, want 1", ml.calls)
	}
	ml.err, ml.resp = nil, loadMapLayerSnapshot(t)
	clock.t = clock.t.Add(retryTTL)
	if _, err := svc.GetForecast(aspenLat, aspenLon); err != nil {
		t.Errorf("a minute after the failure: %v", err)
	}
}

func TestGetForecast_KeepsAnAnswerWithNoCurrentForecastForAMinute(t *testing.T) {
	expired := loadForecastSnapshot(t)
	noExpiry := loadForecastSnapshot(t)
	noExpiry.ExpiresTime = time.Time{}
	for name, resp := range map[string]*nac.ForecastResponse{"nil": nil, "empty": {}, "expired": expired, "no expiry": noExpiry} {
		clock := &fakeClock{t: expired.ExpiresTime.Add(time.Hour)}
		fp := &countingForecast{resp: resp}
		svc := newTestService(&countingMapLayer{resp: loadMapLayerSnapshot(t)}, fp, clock)
		for _, step := range []time.Duration{0, retryTTL - time.Second, time.Second} {
			clock.t = clock.t.Add(step)
			_, _ = svc.GetForecast(aspenLat, aspenLon)
		}
		if fp.calls != 2 {
			t.Errorf("%s: fetched %d times, want 2: once, then again after a minute", name, fp.calls)
		}
	}
}

func TestGetForecast_OneFetchForRequestsThatArriveTogether(t *testing.T) {
	fc := loadForecastSnapshot(t)
	ml := &blockingMapLayer{resp: loadMapLayerSnapshot(t), release: make(chan struct{})}
	svc := newTestService(ml, &countingForecast{resp: fc}, &fakeClock{t: fc.PublishedTime})

	const n = 10
	errs := make(chan error, n)
	for range n {
		go func() {
			_, err := svc.GetForecast(aspenLat, aspenLon)
			errs <- err
		}()
	}
	for ml.calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	// Give the others a moment to join. One that comes later finds the answer in the cache.
	time.Sleep(20 * time.Millisecond)
	close(ml.release)
	for range n {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	if got := ml.calls.Load(); got != 1 {
		t.Errorf("map layer fetched %d times, want 1", got)
	}
}

// blockingMapLayer holds each fetch until release is closed.
type blockingMapLayer struct {
	resp    *nac.MapLayerResponse
	release chan struct{}
	calls   atomic.Int32
}

func (m *blockingMapLayer) GetMapLayer() (*nac.MapLayerResponse, error) {
	m.calls.Add(1)
	<-m.release
	return m.resp, nil
}

func TestGetForecast_DropsLinksThatAreNotHTTP(t *testing.T) {
	fc := loadForecastSnapshot(t)
	fc.AvalancheCenter.Url = "javascript:alert(1)"
	for i := range fc.ForecastZone {
		fc.ForecastZone[i].Url = "data:text/html,hi"
	}
	ml := loadMapLayerSnapshot(t)
	nac.FindZone(aspenLat, aspenLon, ml).Properties.Link = " JavaScript:alert(1)"
	svc := newTestService(&countingMapLayer{resp: ml}, &countingForecast{resp: fc}, &fakeClock{t: fc.PublishedTime})
	got, err := svc.GetForecast(aspenLat, aspenLon)
	if err != nil {
		t.Fatal(err)
	}
	if got.Center.URL != "" || got.Zone.URL != "" || got.ForecastURL != "" {
		t.Errorf("center=%q zone=%q forecast=%q, want all empty", got.Center.URL, got.Zone.URL, got.ForecastURL)
	}
}

func TestTTLCache_IsBounded(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c := newTTLCache[int](2)
	for i, key := range []string{"a", "b", "c"} {
		c.put(key, cacheEntry[int]{value: i, expiresAt: now.Add(time.Duration(i+1) * time.Minute)}, now)
	}
	if len(c.entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(c.entries))
	}
	if _, ok := c.entries["a"]; ok {
		t.Error("the entry expiring soonest should have been evicted")
	}
	c.put("d", cacheEntry[int]{expiresAt: now}, now) // already expired: not stored
	if _, ok := c.entries["d"]; ok {
		t.Error("an expired value was stored")
	}
}
