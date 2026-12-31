package location

import (
	"errors"
	"io"
	"log/slog"
	"medi/internal/providers/openstreetmap"
	"medi/internal/providers/usgs"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type countingElevation struct {
	calls atomic.Int32
	mu    sync.Mutex
	err   error
	lat   float64
	lon   float64
}

func (c *countingElevation) GetElevationPoint(lat, lon float64) (*usgs.ElevationPointAPIResponse, error) {
	c.calls.Add(1)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lat, c.lon = lat, lon
	if c.err != nil {
		return nil, c.err
	}
	return &usgs.ElevationPointAPIResponse{Value: 8000}, nil
}

func (c *countingElevation) setErr(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.err = err
}

type countingPlace struct {
	calls   atomic.Int32
	country string
}

func (c *countingPlace) Lookup(lat, lon float64) (*openstreetmap.LookupAPIResponse, error) {
	c.calls.Add(1)
	return lookupIn("Aspen", c.country), nil
}

func newCachedService(elev ElevationProvider, place ReverseGeocodeProvider, now *time.Time) *locationService {
	svc := NewLocationServiceWithProviders(slog.New(slog.NewTextHandler(io.Discard, nil)), elev, nil, place, &fakeTimeZoneProvider{zone: "America/Denver"}).(*locationService)
	svc.now = func() time.Time { return *now }
	return svc
}

func TestCache_RepeatWithin30DaysCallsNobody(t *testing.T) {
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	elev, place := &countingElevation{}, &countingPlace{country: "us"}
	svc := newCachedService(elev, place, &now)

	for i := 0; i < 3; i++ {
		if _, err := svc.GetForecastPoint(39.1911, -106.8175); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	// A point under 1 m away shares the key; providers get the rounded values.
	if _, err := svc.GetForecastPoint(39.1911004, -106.8175004); err != nil {
		t.Fatal(err)
	}
	if elev.calls.Load() != 1 || place.calls.Load() != 1 {
		t.Errorf("calls = %d elevation, %d place; want 1 each", elev.calls.Load(), place.calls.Load())
	}
	if elev.lat != 39.1911 || elev.lon != -106.8175 {
		t.Errorf("provider got %v,%v; want rounded 39.1911,-106.8175", elev.lat, elev.lon)
	}

	now = now.Add(30*24*time.Hour + time.Second)
	if _, err := svc.GetForecastPoint(39.1911, -106.8175); err != nil {
		t.Fatal(err)
	}
	if elev.calls.Load() != 2 || place.calls.Load() != 2 {
		t.Errorf("after 30 days: calls = %d, %d; want 2 each", elev.calls.Load(), place.calls.Load())
	}
}

func TestCache_ConcurrentRequestsShareOneCall(t *testing.T) {
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	elev, place := &countingElevation{}, &countingPlace{country: "us"}
	svc := newCachedService(elev, place, &now)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := svc.GetForecastPoint(39.1911, -106.8175); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if elev.calls.Load() != 1 || place.calls.Load() != 1 {
		t.Errorf("calls = %d, %d; want 1 each", elev.calls.Load(), place.calls.Load())
	}
}

func TestCache_ElevationFailureRetriedAfterAMinuteAndPlaceKept(t *testing.T) {
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	elev, place := &countingElevation{err: errors.New("usgs down")}, &countingPlace{country: "us"}
	svc := newCachedService(elev, place, &now)

	if _, err := svc.GetForecastPoint(39.1911, -106.8175); err == nil {
		t.Fatal("want error")
	}
	if _, err := svc.GetForecastPoint(39.1911, -106.8175); err == nil {
		t.Fatal("want cached error")
	}
	if elev.calls.Load() != 1 {
		t.Errorf("elevation calls = %d within a minute; want 1", elev.calls.Load())
	}

	now = now.Add(time.Minute + time.Second)
	elev.setErr(nil)
	if _, err := svc.GetForecastPoint(39.1911, -106.8175); err != nil {
		t.Fatalf("after recovery: %v", err)
	}
	if elev.calls.Load() != 2 {
		t.Errorf("elevation calls = %d; want 2", elev.calls.Load())
	}
	if place.calls.Load() != 1 {
		t.Errorf("place calls = %d; want 1 (kept)", place.calls.Load())
	}
}

func TestCache_NotCoveredRepeatsWithoutACallEvenAfterAMinute(t *testing.T) {
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	elev, place := &countingElevation{err: errors.New("Call failed")}, &countingPlace{country: "mx"}
	svc := newCachedService(elev, place, &now)

	if _, err := svc.GetForecastPoint(19.43, -99.13); !errors.Is(err, ErrNotCovered) {
		t.Fatalf("first: err = %v, want ErrNotCovered", err)
	}
	now = now.Add(time.Hour)
	if _, err := svc.GetForecastPoint(19.43, -99.13); !errors.Is(err, ErrNotCovered) {
		t.Fatalf("second: err = %v, want ErrNotCovered", err)
	}
	if elev.calls.Load() != 1 || place.calls.Load() != 1 {
		t.Errorf("calls = %d, %d; want 1 each", elev.calls.Load(), place.calls.Load())
	}
}

func TestCache_PlaceWithoutACountryIsAskedAgainAfterAMinute(t *testing.T) {
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	elev, place := &countingElevation{err: errors.New("usgs down")}, &countingPlace{country: ""}
	svc := newCachedService(elev, place, &now)

	for i := 0; i < 2; i++ {
		if _, err := svc.GetForecastPoint(39.1911, -106.8175); !errors.Is(err, ErrNotCovered) {
			t.Fatalf("call %d: err = %v, want ErrNotCovered", i, err)
		}
	}
	if elev.calls.Load() != 1 || place.calls.Load() != 1 {
		t.Errorf("within a minute: calls = %d, %d; want 1 each", elev.calls.Load(), place.calls.Load())
	}

	// Both sources recover: neither may still hold the bad answer.
	now = now.Add(time.Minute + time.Second)
	elev.setErr(nil)
	place.country = "us"
	if _, err := svc.GetForecastPoint(39.1911, -106.8175); err != nil {
		t.Fatalf("after recovery: %v", err)
	}
}

func TestGetLocationInfo_AsksOnlyForThePlaceAndSharesItsCache(t *testing.T) {
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	elev, place := &countingElevation{err: errors.New("usgs down")}, &countingPlace{country: "us"}
	svc := newCachedService(elev, place, &now)

	for range 2 {
		got, err := svc.GetLocationInfo(39.1911, -106.8175)
		if err != nil || got.Name != "Aspen" || got.CountryCode != "us" {
			t.Fatalf("GetLocationInfo = %+v, %v", got, err)
		}
	}
	if elev.calls.Load() != 0 || place.calls.Load() != 1 {
		t.Errorf("elevation calls %d, place calls %d, want 0 and 1", elev.calls.Load(), place.calls.Load())
	}
	// The full lookup of the same point reuses the place.
	elev.setErr(nil)
	if _, err := svc.GetForecastPoint(39.1911, -106.8175); err != nil {
		t.Fatal(err)
	}
	if place.calls.Load() != 1 {
		t.Errorf("place calls %d, want 1", place.calls.Load())
	}
}

func TestGetLocationInfo_Errors(t *testing.T) {
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	svc := newCachedService(&countingElevation{}, &countingPlace{country: "mx"}, &now)

	if _, err := svc.GetLocationInfo(19.4, -99.1); !errors.Is(err, ErrNotCovered) {
		t.Errorf("outside the US and Canada: err = %v, want ErrNotCovered", err)
	}
	if _, err := svc.GetLocationInfo(91, 0); !errors.Is(err, ErrInvalidLatitude) {
		t.Errorf("latitude 91: err = %v, want ErrInvalidLatitude", err)
	}
	down := newCachedService(&countingElevation{}, failingPlace{}, &now)
	if _, err := down.GetLocationInfo(39.1911, -106.8175); err == nil {
		t.Error("a failed place lookup: want an error")
	}
}

type failingPlace struct{}

func (failingPlace) Lookup(_, _ float64) (*openstreetmap.LookupAPIResponse, error) {
	return nil, errors.New("nominatim down")
}

func TestCache_FullCacheDropsAnOldEntry(t *testing.T) {
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	elev, place := &countingElevation{}, &countingPlace{country: "us"}
	svc := newCachedService(elev, place, &now)

	for i := 0; i < MaxCachedPoints+10; i++ {
		if _, err := svc.GetForecastPoint(40+float64(i)*0.001, -105); err != nil {
			t.Fatal(err)
		}
		now = now.Add(time.Second)
	}
	// Peek at sizes through a Load that must not fetch: the newest point is still cached.
	before := elev.calls.Load()
	if _, err := svc.GetForecastPoint(40+float64(MaxCachedPoints+9)*0.001, -105); err != nil {
		t.Fatal(err)
	}
	if elev.calls.Load() != before {
		t.Error("newest point was dropped")
	}
	// The oldest point was dropped, so it is fetched again.
	if _, err := svc.GetForecastPoint(40, -105); err != nil {
		t.Fatal(err)
	}
	if elev.calls.Load() != before+1 {
		t.Error("oldest point should have been dropped")
	}
}
