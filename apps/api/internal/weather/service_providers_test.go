package weather

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"medi/internal/config"
	"medi/internal/providers/nws"
	"medi/internal/providers/openmeteo"
	"medi/internal/types"
	"os"
	"strings"
	"testing"
	"time"
)

// snapshotNow is 13:30 Denver time on the first day of testdata/openmeteo_forecast_response.json,
// so current conditions come from the 13:00 entry (index 13) on every run.
var snapshotNow = time.Date(2026, 2, 19, 20, 30, 0, 0, time.UTC)

type fakeForecastProvider struct {
	response *openmeteo.ForecastAPIResponse
	err      error

	gotTimezone     string
	gotForecastDays int
	gotElevation    float64
}

func (f *fakeForecastProvider) GetForecast(latitude, longitude, elevationMeters float64, forecastDays int, timezone string) (*openmeteo.ForecastAPIResponse, error) {
	f.gotTimezone = timezone
	f.gotForecastDays = forecastDays
	f.gotElevation = elevationMeters
	return f.response, f.err
}

type fakeDiscussionProvider struct {
	point    *nws.PointAPIResponse
	pointErr error
	afd      *nws.AFDAPIResponse
	afdErr   error

	gotLocationID string
}

func (f *fakeDiscussionProvider) GetPoint(latitude, longitude float64) (*nws.PointAPIResponse, error) {
	return f.point, f.pointErr
}

func (f *fakeDiscussionProvider) GetAreaForecastDiscussion(locationId string) (*nws.AFDAPIResponse, error) {
	f.gotLocationID = locationId
	return f.afd, f.afdErr
}

type fakeTimezoneService struct {
	tz  string
	err error
}

func (f fakeTimezoneService) GetTimezone(latitude, longitude float64) (string, error) {
	return f.tz, f.err
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func testConfig() *config.Config {
	return &config.Config{App: config.AppConfig{ForecastDays: 16}}
}

func loadForecastSnapshot(t *testing.T) *openmeteo.ForecastAPIResponse {
	t.Helper()
	data, err := os.ReadFile("testdata/openmeteo_forecast_response.json")
	if err != nil {
		t.Fatalf("read testdata: %v", err)
	}
	var resp openmeteo.ForecastAPIResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		t.Fatalf("unmarshal testdata: %v", err)
	}
	return &resp
}

func newTestService(fp ForecastProvider, dp ForecastDiscussionProvider, tz fakeTimezoneService) *weatherService {
	svc := NewWeatherServiceWithProvider(fp, dp, tz, testConfig(), testLogger()).(*weatherService)
	svc.now = func() time.Time { return snapshotNow }
	return svc
}

var aspen = types.ForecastPoint{
	Coordinates: types.Coords{Latitude: 39.11539, Longitude: -107.6584},
	Elevation:   types.Elevation{Meters: 2743.5},
}

func TestWeatherService_GetForecast_PassesTimezoneAndConfigToProvider(t *testing.T) {
	fp := &fakeForecastProvider{response: loadForecastSnapshot(t)}
	svc := newTestService(fp, &fakeDiscussionProvider{}, fakeTimezoneService{tz: "America/Denver"})

	forecast, err := svc.GetForecast(aspen)
	if err != nil {
		t.Fatalf("GetForecast error: %v", err)
	}

	if fp.gotTimezone != "America/Denver" {
		t.Errorf("provider timezone = %q, want America/Denver", fp.gotTimezone)
	}
	if fp.gotForecastDays != 16 {
		t.Errorf("provider forecastDays = %d, want 16", fp.gotForecastDays)
	}
	if fp.gotElevation != aspen.Elevation.Meters {
		t.Errorf("provider elevation = %v, want %v", fp.gotElevation, aspen.Elevation.Meters)
	}
	if !forecast.Timestamp.Equal(snapshotNow) {
		t.Errorf("Timestamp = %v, want %v", forecast.Timestamp, snapshotNow)
	}
	if forecast.PrimaryModel != ModelGfsSeamless {
		t.Errorf("PrimaryModel = %q, want %q", forecast.PrimaryModel, ModelGfsSeamless)
	}
}

func TestWeatherService_GetForecast_TimezoneError(t *testing.T) {
	fp := &fakeForecastProvider{response: loadForecastSnapshot(t)}
	tzErr := errors.New("no timezone")
	svc := newTestService(fp, &fakeDiscussionProvider{}, fakeTimezoneService{err: tzErr})

	_, err := svc.GetForecast(aspen)
	if !errors.Is(err, tzErr) {
		t.Fatalf("error = %v, want it to wrap %v", err, tzErr)
	}
	if fp.gotTimezone != "" {
		t.Error("forecast provider was called after the timezone lookup failed")
	}
}

func TestWeatherService_GetForecast_ProviderError(t *testing.T) {
	providerErr := errors.New("open-meteo down")
	fp := &fakeForecastProvider{err: providerErr}
	svc := newTestService(fp, &fakeDiscussionProvider{}, fakeTimezoneService{tz: "America/Denver"})

	_, err := svc.GetForecast(aspen)
	if !errors.Is(err, providerErr) {
		t.Fatalf("error = %v, want it to wrap %v", err, providerErr)
	}
}

func TestWeatherService_GetForecast_KeepsTheFetchTime(t *testing.T) {
	resp := loadForecastSnapshot(t)
	fetchedAt := snapshotNow.Add(-5 * time.Hour)
	resp.FetchedAt = fetchedAt
	svc := newTestService(&fakeForecastProvider{response: resp}, &fakeDiscussionProvider{}, fakeTimezoneService{tz: "America/Denver"})

	forecast, err := svc.GetForecast(aspen)
	if err != nil {
		t.Fatal(err)
	}
	if !forecast.FetchedAt.Equal(fetchedAt) {
		t.Errorf("FetchedAt = %v, want %v", forecast.FetchedAt, fetchedAt)
	}
}

func TestWeatherService_GetForecast_DailyLimitStaysDistinct(t *testing.T) {
	fp := &fakeForecastProvider{err: &openmeteo.DailyLimitError{ResetAt: snapshotNow}}
	svc := newTestService(fp, &fakeDiscussionProvider{}, fakeTimezoneService{tz: "America/Denver"})

	_, err := svc.GetForecast(aspen)
	if !errors.Is(err, openmeteo.ErrDailyLimit) {
		t.Fatalf("error = %v, want it to match openmeteo.ErrDailyLimit", err)
	}
}

func TestMapForecastAPIResponseToForecast_CurrentConditionsUseLatestHourAtOrBeforeNow(t *testing.T) {
	resp := loadForecastSnapshot(t)

	forecast, err := mapForecastAPIResponseToForecast(aspen, ModelGfsSeamless, resp, snapshotNow)
	if err != nil {
		t.Fatalf("map error: %v", err)
	}

	const wantIndex = 13 // 13:00 Denver time
	if got := resp.Hourly.Time[wantIndex]; got != "2026-02-19T13:00" {
		t.Fatalf("testdata hour %d = %q, want 2026-02-19T13:00", wantIndex, got)
	}
	want := *resp.Hourly.Temperature2MGfsSeamless[wantIndex]
	got := forecast.CurrentConditions.Temperature[ModelGfsSeamless].Fahrenheit
	if got != want {
		t.Errorf("current GFS temperature = %v, want %v (hour %d)", got, want, wantIndex)
	}
}

func TestMapForecastAPIResponseToForecast_BeforeFirstHourUsesFirstEntry(t *testing.T) {
	resp := loadForecastSnapshot(t)
	early := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

	forecast, err := mapForecastAPIResponseToForecast(aspen, ModelGfsSeamless, resp, early)
	if err != nil {
		t.Fatalf("map error: %v", err)
	}

	want := *resp.Hourly.Temperature2MGfsSeamless[0]
	got := forecast.CurrentConditions.Temperature[ModelGfsSeamless].Fahrenheit
	if got != want {
		t.Errorf("current GFS temperature = %v, want first entry %v", got, want)
	}
}

// countingDiscussionProvider counts calls so the cache tests can tell a cached answer from a fetch.
type countingDiscussionProvider struct {
	fakeDiscussionProvider
	pointCalls, afdCalls int
}

func (f *countingDiscussionProvider) GetPoint(latitude, longitude float64) (*nws.PointAPIResponse, error) {
	f.pointCalls++
	return f.fakeDiscussionProvider.GetPoint(latitude, longitude)
}

func (f *countingDiscussionProvider) GetAreaForecastDiscussion(id string) (*nws.AFDAPIResponse, error) {
	f.afdCalls++
	return f.fakeDiscussionProvider.GetAreaForecastDiscussion(id)
}

const afdText = "\n000\nFXUS65 KGJT 191200\nAFDGJT\n\n.DISCUSSION...\n  Snow  likely.\n\nTEMP  LOW\n 12    -3\n"

func gjtProvider() *countingDiscussionProvider {
	point := &nws.PointAPIResponse{}
	point.Properties.Cwa = "GJT"
	return &countingDiscussionProvider{fakeDiscussionProvider: fakeDiscussionProvider{
		point: point,
		afd: &nws.AFDAPIResponse{
			ProductName:  "Area Forecast Discussion",
			IssuanceTime: time.Date(2026, 2, 19, 12, 0, 0, 0, time.UTC),
			ProductText:  afdText,
		},
	}}
}

func TestWeatherService_GetForecastDiscussion(t *testing.T) {
	dp := gjtProvider()
	svc := newTestService(&fakeForecastProvider{}, dp, fakeTimezoneService{tz: "America/Denver"})

	d, err := svc.GetForecastDiscussion(39.11539, -107.6584)
	if err != nil {
		t.Fatalf("GetForecastDiscussion error: %v", err)
	}
	if d.Text != afdText {
		t.Errorf("text = %q, want it unchanged: %q", d.Text, afdText)
	}
	if d.OfficeID != "GJT" || d.ProductName != "Area Forecast Discussion" {
		t.Errorf("office/product = %q/%q", d.OfficeID, d.ProductName)
	}
	if !d.IssuedAt.Equal(time.Date(2026, 2, 19, 12, 0, 0, 0, time.UTC)) {
		t.Errorf("IssuedAt = %v", d.IssuedAt)
	}
	if want := "https://forecast.weather.gov/product.php?site=GJT&issuedby=GJT&product=AFD"; d.URL != want {
		t.Errorf("URL = %q, want %q", d.URL, want)
	}
	if dp.gotLocationID != "GJT" {
		t.Errorf("AFD location id = %q, want GJT", dp.gotLocationID)
	}
}

// The office's name comes from the text's own heading, with no other request to NWS.
func TestWeatherService_GetForecastDiscussion_GivenTwoOffices_ThenEachNamesItsOwn(t *testing.T) {
	for office, heading := range map[string]string{"GJT": "Grand Junction", "BOU": "Denver/Boulder"} {
		dp := gjtProvider()
		dp.point.Properties.Cwa = office
		dp.afd.ProductText = "\n000\nFXUS65 K" + office + " 191200\nAFD" + office + "\n\nArea Forecast Discussion\nNational Weather Service " + heading + " CO\n500 AM MST Thu Feb 19 2026\n\n.DISCUSSION...\nSnow.\n"
		d, err := newTestService(&fakeForecastProvider{}, dp, fakeTimezoneService{tz: "America/Denver"}).GetForecastDiscussion(39.11539, -107.6584)
		if err != nil {
			t.Fatal(err)
		}
		if d.OfficeID != office || d.OfficeName != heading || d.Text != dp.afd.ProductText {
			t.Errorf("office = %q %q, want %q %q and the text unchanged", d.OfficeID, d.OfficeName, office, heading)
		}
		if dp.pointCalls != 1 || dp.afdCalls != 1 {
			t.Errorf("%d point and %d text calls, want 1 of each", dp.pointCalls, dp.afdCalls)
		}
	}
}

func TestOfficeName(t *testing.T) {
	const nws = "National Weather Service "
	for name, c := range map[string]struct{ text, want string }{
		"a place and its state":      {"AFDGJT\n\nArea Forecast Discussion\n" + nws + "Grand Junction CO\n457 PM MST", "Grand Junction"},
		"Windows line breaks":        {"AFDBOU\r\n" + nws + "Denver/Boulder CO\r\n", "Denver/Boulder"},
		"a state for each place":     {nws + "Baltimore MD/Washington DC", "Baltimore/Washington"},
		"two states for one place":   {nws + "Quad Cities IA/IL", "Quad Cities"},
		"two states with a space":    {nws + "Quad Cities IA IL", "Quad Cities"},
		"a comma before the state":   {nws + "Medford, OR", "Medford"},
		"a full stop and a hyphen":   {nws + "St. Louis-Weldon MO", "St. Louis-Weldon"},
		"no state":                   {nws + "Northern Indiana", "Northern Indiana"},
		"no heading":                 {"AFDGJT\n\n.DISCUSSION...\nSnow.", ""},
		"only a state":               {nws + "CO", ""},
		"only in the text":           {".DISCUSSION...\n" + nws + "Boulder CO has more.", ""},
		"a sentence, not a name":     {nws + "offices are closed today", ""},
		"markup":                     {nws + "<b>Boulder</b> CO", ""},
		"a name longer than any one": {nws + strings.Repeat("Boulder ", 10) + "CO", ""},
	} {
		if got := officeName(c.text); got != c.want {
			t.Errorf("%s: officeName = %q, want %q", name, got, c.want)
		}
	}
}

func TestWeatherService_GetForecastDiscussion_CachesTextForFifteenMinutes(t *testing.T) {
	dp := gjtProvider()
	svc := newTestService(&fakeForecastProvider{}, dp, fakeTimezoneService{tz: "America/Denver"})
	now := snapshotNow
	svc.now = func() time.Time { return now }

	if _, err := svc.GetForecastDiscussion(39.11539, -107.6584); err != nil {
		t.Fatal(err)
	}
	// A different point in the same office: the text is fetched once, the office looked up twice.
	now = now.Add(14 * time.Minute)
	if _, err := svc.GetForecastDiscussion(39.5, -107.7); err != nil {
		t.Fatal(err)
	}
	if dp.afdCalls != 1 || dp.pointCalls != 2 {
		t.Errorf("afd calls = %d, point calls = %d; want 1 and 2", dp.afdCalls, dp.pointCalls)
	}

	// The same point again within a day: the office comes from the cache. The text is 15 minutes old.
	now = now.Add(2 * time.Minute)
	if _, err := svc.GetForecastDiscussion(39.11539, -107.6584); err != nil {
		t.Fatal(err)
	}
	if dp.afdCalls != 2 || dp.pointCalls != 2 {
		t.Errorf("afd calls = %d, point calls = %d; want 2 and 2", dp.afdCalls, dp.pointCalls)
	}

	// A day later the office is looked up again.
	now = now.Add(25 * time.Hour)
	if _, err := svc.GetForecastDiscussion(39.11539, -107.6584); err != nil {
		t.Fatal(err)
	}
	if dp.pointCalls != 3 {
		t.Errorf("point calls = %d, want 3", dp.pointCalls)
	}
}

func TestWeatherService_GetForecastDiscussion_KeepsFailuresAMinuteAndNotCoveredADay(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		keep time.Duration
	}{
		"failure":     {errors.New("down"), time.Minute},
		"not covered": {nws.ErrNotFound, 24 * time.Hour},
	} {
		dp := gjtProvider()
		dp.pointErr = tc.err
		svc := newTestService(&fakeForecastProvider{}, dp, fakeTimezoneService{})
		now := snapshotNow
		svc.now = func() time.Time { return now }
		for _, step := range []time.Duration{0, tc.keep - time.Second, time.Second} {
			now = now.Add(step)
			if _, err := svc.GetForecastDiscussion(39.1, -107.6); err == nil {
				t.Errorf("%s: no error", name)
			}
		}
		if dp.pointCalls != 2 {
			t.Errorf("%s: NWS asked %d times, want 2: once, then again after %v", name, dp.pointCalls, tc.keep)
		}
	}
}

func TestWeatherService_GetForecastDiscussion_NotCovered(t *testing.T) {
	tests := []struct {
		name string
		dp   *fakeDiscussionProvider
	}{
		{"point 404", &fakeDiscussionProvider{pointErr: fmt.Errorf("wrapped: %w", nws.ErrNotFound)}},
		{"discussion 404", &fakeDiscussionProvider{point: gjtProvider().point, afdErr: nws.ErrNotFound}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := newTestService(&fakeForecastProvider{}, tt.dp, fakeTimezoneService{})
			_, err := svc.GetForecastDiscussion(51.18, -115.57)
			if !errors.Is(err, ErrNotCovered) {
				t.Errorf("error = %v, want ErrNotCovered", err)
			}
		})
	}
}

func TestWeatherService_GetForecastDiscussion_Errors(t *testing.T) {
	pointErr := errors.New("point failed")
	afdErr := errors.New("afd failed")
	badPoint := &nws.PointAPIResponse{}
	badPoint.Properties.Cwa = "../x"

	tests := []struct {
		name    string
		dp      *fakeDiscussionProvider
		wantErr error
	}{
		{"point lookup fails", &fakeDiscussionProvider{pointErr: pointErr}, pointErr},
		{"discussion fetch fails", &fakeDiscussionProvider{point: gjtProvider().point, afdErr: afdErr}, afdErr},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := newTestService(&fakeForecastProvider{}, tt.dp, fakeTimezoneService{})
			_, err := svc.GetForecastDiscussion(39.1, -107.6)
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("error = %v, want it to wrap %v", err, tt.wantErr)
			}
			if errors.Is(err, ErrNotCovered) {
				t.Error("a failure was reported as not covered")
			}
		})
	}

	t.Run("unusable office id", func(t *testing.T) {
		svc := newTestService(&fakeForecastProvider{}, &fakeDiscussionProvider{point: badPoint}, fakeTimezoneService{})
		if _, err := svc.GetForecastDiscussion(39.1, -107.6); err == nil || errors.Is(err, ErrNotCovered) {
			t.Errorf("error = %v, want a failure", err)
		}
	})
}

func TestWeatherService_GetForecastDiscussion_RejectsOutOfRange(t *testing.T) {
	svc := newTestService(&fakeForecastProvider{}, &fakeDiscussionProvider{}, fakeTimezoneService{})
	if _, err := svc.GetForecastDiscussion(91, 0); !errors.Is(err, ErrInvalidLatitude) {
		t.Errorf("latitude error = %v", err)
	}
	if _, err := svc.GetForecastDiscussion(0, 181); !errors.Is(err, ErrInvalidLongitude) {
		t.Errorf("longitude error = %v", err)
	}
	if _, err := svc.GetForecastDiscussion(math.NaN(), 0); !errors.Is(err, ErrInvalidLatitude) {
		t.Errorf("NaN latitude error = %v", err)
	}
	if _, err := svc.GetForecastDiscussion(0, math.NaN()); !errors.Is(err, ErrInvalidLongitude) {
		t.Errorf("NaN longitude error = %v", err)
	}
}
