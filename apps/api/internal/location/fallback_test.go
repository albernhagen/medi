package location

import (
	"errors"
	"io"
	"log/slog"
	"medi/internal/types"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeFallback stands in for Open-Meteo's elevation model. It answers in metres.
type fakeFallback struct {
	calls  atomic.Int32
	meters float64
	err    error
}

func (f *fakeFallback) GetElevation(lat, lon float64) (float64, error) {
	f.calls.Add(1)
	if f.err != nil {
		return 0, f.err
	}
	return f.meters, nil
}

func newFallbackService(elev ElevationProvider, fallback FallbackElevationProvider, place ReverseGeocodeProvider, now *time.Time) *locationService {
	svc := NewLocationServiceWithProviders(slog.New(slog.NewTextHandler(io.Discard, nil)), elev, fallback, place,
		&fakeTimeZoneProvider{zone: "America/Denver"}).(*locationService)
	svc.now = func() time.Time { return *now }
	return svc
}

func TestFallback_GivenUSGSFailsForCoveredPoint_ThenUsesOpenMeteoElevation(t *testing.T) {
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	elev := &countingElevation{err: errors.New(`fetch returned status 504: {"message": "Endpoint request timed out"}`)}
	fallback := &fakeFallback{meters: 3145}
	svc := newFallbackService(elev, fallback, &countingPlace{country: "ca"}, &now)

	fp, err := svc.GetForecastPoint(51.3014, -117.52)
	if err != nil {
		t.Fatalf("GetForecastPoint: %v", err)
	}
	if fp.ElevationSource != types.ElevationSourceOpenMeteo {
		t.Errorf("ElevationSource = %q, want %q", fp.ElevationSource, types.ElevationSourceOpenMeteo)
	}
	if fp.Elevation.Meters != 3145 {
		t.Errorf("Elevation.Meters = %v, want 3145", fp.Elevation.Meters)
	}
	if got := fp.Elevation.Feet; got < 10318 || got > 10319 {
		t.Errorf("Elevation.Feet = %v, want about 10318", got)
	}
	if fallback.calls.Load() != 1 {
		t.Errorf("fallback calls = %d, want 1", fallback.calls.Load())
	}
}

func TestFallback_GivenUSGSAnswers_ThenNoFallbackCall(t *testing.T) {
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	fallback := &fakeFallback{meters: 3145}
	svc := newFallbackService(&countingElevation{}, fallback, &countingPlace{country: "us"}, &now)

	fp, err := svc.GetForecastPoint(39.11539, -107.6584)
	if err != nil {
		t.Fatal(err)
	}
	if fp.ElevationSource != types.ElevationSourceUSGS || fp.Elevation.Feet != 8000 {
		t.Errorf("point = %v ft from %q, want 8000 ft from usgs", fp.Elevation.Feet, fp.ElevationSource)
	}
	if fallback.calls.Load() != 0 {
		t.Errorf("fallback calls = %d, want 0", fallback.calls.Load())
	}
}

func TestFallback_GivenFallbackElevationAnHourOld_ThenAsksUSGSAgain(t *testing.T) {
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	elev := &countingElevation{err: errors.New("usgs down")}
	fallback := &fakeFallback{meters: 3145}
	svc := newFallbackService(elev, fallback, &countingPlace{country: "us"}, &now)

	if _, err := svc.GetForecastPoint(39.11539, -107.6584); err != nil {
		t.Fatal(err)
	}
	// Within the hour the fallback answer is kept: nobody is asked.
	now = now.Add(59 * time.Minute)
	if fp, err := svc.GetForecastPoint(39.11539, -107.6584); err != nil || fp.ElevationSource != types.ElevationSourceOpenMeteo {
		t.Fatalf("within the hour: %v, %v", fp, err)
	}
	if elev.calls.Load() != 1 || fallback.calls.Load() != 1 {
		t.Errorf("within the hour: calls = %d usgs, %d fallback; want 1 each", elev.calls.Load(), fallback.calls.Load())
	}

	now = now.Add(time.Minute + time.Second)
	elev.setErr(nil)
	fp, err := svc.GetForecastPoint(39.11539, -107.6584)
	if err != nil {
		t.Fatal(err)
	}
	if fp.ElevationSource != types.ElevationSourceUSGS || elev.calls.Load() != 2 {
		t.Errorf("after an hour: source %q, usgs calls %d; want usgs and 2", fp.ElevationSource, elev.calls.Load())
	}
	// The USGS answer is kept for 30 days, like before.
	now = now.Add(29 * 24 * time.Hour)
	if _, err := svc.GetForecastPoint(39.11539, -107.6584); err != nil {
		t.Fatal(err)
	}
	if elev.calls.Load() != 2 {
		t.Errorf("usgs calls = %d after 29 days, want 2", elev.calls.Load())
	}
}

func TestFallback_GivenBothFail_ThenReturnsBothErrors(t *testing.T) {
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	elev := &countingElevation{err: errors.New("usgs down")}
	fallback := &fakeFallback{err: errors.New("open-meteo daily limit reached")}
	svc := newFallbackService(elev, fallback, &countingPlace{country: "us"}, &now)

	_, err := svc.GetForecastPoint(39.11539, -107.6584)
	if err == nil {
		t.Fatal("want error")
	}
	if !strings.Contains(err.Error(), "failed to get elevation: usgs down") {
		t.Errorf("err = %v, want today's elevation error", err)
	}
	if !errors.Is(err, fallback.err) {
		t.Errorf("err = %v, want the fallback's error too", err)
	}
	if errors.Is(err, ErrNotCovered) {
		t.Errorf("err = %v, must not be ErrNotCovered", err)
	}
}

func TestFallback_GivenPointOutsideCoverage_ThenNoFallbackCall(t *testing.T) {
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	for _, country := range []string{"fr", ""} {
		elev := &countingElevation{err: errors.New("Call failed")}
		fallback := &fakeFallback{meters: 1035}
		svc := newFallbackService(elev, fallback, &countingPlace{country: country}, &now)

		if _, err := svc.GetForecastPoint(45.9237, 6.8694); !errors.Is(err, ErrNotCovered) {
			t.Errorf("country %q: err = %v, want ErrNotCovered", country, err)
		}
		if fallback.calls.Load() != 0 {
			t.Errorf("country %q: fallback calls = %d, want 0", country, fallback.calls.Load())
		}
	}
}

func TestFallback_GivenPlaceLookupFails_ThenNoFallbackCall(t *testing.T) {
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	fallback := &fakeFallback{meters: 3145}
	svc := newFallbackService(&countingElevation{err: errors.New("usgs down")}, fallback,
		&mockLocationProvider{err: errors.New("nominatim down")}, &now)

	if _, err := svc.GetForecastPoint(39.11539, -107.6584); err == nil {
		t.Fatal("want error")
	}
	if fallback.calls.Load() != 0 {
		t.Errorf("fallback calls = %d, want 0: coverage is unknown", fallback.calls.Load())
	}
}

// The service for Claude (NewLocationServicesWithShare) has the page's answers and its own fallback.
func TestWithFallback_GivenItsFallbackIsRefused_ThenThePageStillGetsItsOwnAndThenSharesIt(t *testing.T) {
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	elev := &countingElevation{err: errors.New("usgs down")}
	fallback, refused := &fakeFallback{meters: 3145}, &fakeFallback{err: errors.New("open-meteo daily limit reached")}
	place := &countingPlace{country: "us"}
	page := newFallbackService(elev, fallback, place, &now)
	claude := page.withFallback(refused)

	if _, err := claude.GetForecastPoint(39.11539, -107.6584); err == nil {
		t.Fatal("no error from a refused fallback")
	}
	if fp, err := page.GetForecastPoint(39.11539, -107.6584); err != nil || fp.Elevation.Meters != 3145 {
		t.Fatalf("the page right after: %v, %v; want its own fallback", fp, err)
	}
	if fp, err := claude.GetForecastPoint(39.11539, -107.6584); err != nil || fp.Elevation.Meters != 3145 {
		t.Errorf("Claude then: %v, %v; want the page's answer", fp, err)
	}
	if fallback.calls.Load() != 1 || refused.calls.Load() != 1 || place.calls.Load() != 1 {
		t.Errorf("calls: %d page fallback, %d Claude's, %d place; want 1 each", fallback.calls.Load(), refused.calls.Load(), place.calls.Load())
	}
}
