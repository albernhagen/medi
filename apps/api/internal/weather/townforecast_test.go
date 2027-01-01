package weather

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/providers/eccc"
	"medi/internal/timezone"
)

// Rogers Pass, British Columbia, and the Canadian side of White Pass.
const (
	rogersLat, rogersLon = 51.30, -117.52
	whiteLat, whiteLon   = 59.62, -135.13
)

var townTestNow = time.Date(2026, 12, 25, 20, 0, 0, 0, time.UTC)

// fakeTownProvider serves the fixture towns, filtered by the box as Environment Canada does, and the
// fixture alerts. It counts calls.
type fakeTownProvider struct {
	mu         sync.Mutex
	towns      *eccc.CityPageResponse
	alerts     *eccc.AlertResponse
	townErr    error
	alertErr   error
	townCalls  int
	alertCalls int
}

func (f *fakeTownProvider) GetCityPages(west, south, east, north float64) (*eccc.CityPageResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.townCalls++
	if f.townErr != nil {
		return nil, f.townErr
	}
	out := &eccc.CityPageResponse{Type: "FeatureCollection", Features: []eccc.CityPageFeature{}}
	for _, ft := range f.towns.Features {
		lon, lat := ft.Geometry.Coordinates[0], ft.Geometry.Coordinates[1]
		if lon >= west && lon <= east && lat >= south && lat <= north {
			out.Features = append(out.Features, ft)
		}
	}
	return out, nil
}

func (f *fakeTownProvider) GetAlerts(_, _, _, _ float64) (*eccc.AlertResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.alertCalls++
	return f.alerts, f.alertErr
}

func loadJSON[T any](t *testing.T, path string) *T {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	return &v
}

func newFakeTownProvider(t *testing.T) *fakeTownProvider {
	return &fakeTownProvider{
		towns:  loadJSON[eccc.CityPageResponse](t, "testdata/eccc_citypages_response.json"),
		alerts: loadJSON[eccc.AlertResponse](t, "testdata/eccc_alerts_response.json"),
	}
}

// newTownService returns a service on the fake provider with a clock the test moves.
func newTownService(p TownForecastProvider, zone string, now *time.Time) TownForecastService {
	svc := NewTownForecastServiceWithProvider(p, fakeTimezoneService{tz: zone}, testLogger())
	svc.(*townForecastService).now = func() time.Time { return *now }
	return svc
}

func TestGetTownForecast_ReturnsNearestTownByDistance(t *testing.T) {
	p := newFakeTownProvider(t)
	now := townTestNow
	r, err := newTownService(p, "America/Vancouver", &now).GetTownForecast(rogersLat, rogersLon)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if r.TownErr != nil {
		t.Fatalf("TownErr = %v", r.TownErr)
	}
	town := r.Town
	// Golden is 38 km away; Revelstoke 57 km. The smallest box holds neither, so the box grew once.
	if town.Name != "Golden" || town.ID != "bc-34" || town.Region != "East Columbia" {
		t.Errorf("town = %s (%s, %s), want Golden (bc-34, East Columbia)", town.Name, town.ID, town.Region)
	}
	if town.DistanceKm < 37 || town.DistanceKm > 40 {
		t.Errorf("DistanceKm = %v, want about 38", town.DistanceKm)
	}
	if town.Latitude != 51.3 || town.Longitude != -116.97 {
		t.Errorf("position = %v,%v, want 51.3,-116.97 (an elevation after them is ignored)", town.Latitude, town.Longitude)
	}
	if want := time.Date(2026, 12, 25, 18, 0, 0, 0, time.UTC); !town.IssuedAt.Equal(want) {
		t.Errorf("IssuedAt = %v, want %v", town.IssuedAt, want)
	}
	if town.URL != "https://weather.gc.ca/en/location/index.html?coords=51.3,-116.97" {
		t.Errorf("URL = %q", town.URL)
	}
	if len(town.Periods) != 2 || town.Periods[1].Name != "Tonight" || town.Periods[1].Label != "Friday night" ||
		town.Periods[1].Text != "Snow at times heavy. Amount 10 to 15 cm. Low minus 9." {
		t.Errorf("Periods = %+v", town.Periods)
	}
	if p.townCalls != 2 {
		t.Errorf("town calls = %d, want 2 (one small box, one wider)", p.townCalls)
	}
}

func TestGetTownForecast_WidensTheBoxInTheNorth(t *testing.T) {
	p := newFakeTownProvider(t)
	now := townTestNow
	r, _ := newTownService(p, "America/Vancouver", &now).GetTownForecast(whiteLat, whiteLon)
	if r.Town == nil || r.Town.Name != "Carcross" {
		t.Fatalf("town = %+v, err %v, want Carcross", r.Town, r.TownErr)
	}
}

func TestGetTownForecast_NoTownNearby(t *testing.T) {
	p := newFakeTownProvider(t)
	now := townTestNow
	// Far out in the Arctic, no fixture town is within the largest box.
	r, err := newTownService(p, "America/Iqaluit", &now).GetTownForecast(80, -70)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if !errors.Is(r.TownErr, ErrNoTownNearby) || r.Town != nil {
		t.Errorf("TownErr = %v, Town = %+v, want ErrNoTownNearby", r.TownErr, r.Town)
	}
	if p.townCalls != len(townSearchSteps) {
		t.Errorf("town calls = %d, want %d (every box, then stop)", p.townCalls, len(townSearchSteps))
	}
}

func TestGetTownForecast_OutsideCanadaCallsNothing(t *testing.T) {
	for _, zone := range []string{"America/Denver", "America/Los_Angeles", ""} {
		p := newFakeTownProvider(t)
		now := townTestNow
		_, err := newTownService(p, zone, &now).GetTownForecast(39.11539, -107.65840)
		if !errors.Is(err, ErrNotInCanada) {
			t.Errorf("%q: err = %v, want ErrNotInCanada", zone, err)
		}
		if p.townCalls+p.alertCalls != 0 {
			t.Errorf("%q: Environment Canada was called %d times, want 0", zone, p.townCalls+p.alertCalls)
		}
	}
}

func TestGetTownForecast_RejectsBadCoordinates(t *testing.T) {
	p := newFakeTownProvider(t)
	now := townTestNow
	svc := newTownService(p, "America/Vancouver", &now)
	if _, err := svc.GetTownForecast(91, 0); !errors.Is(err, ErrInvalidLatitude) {
		t.Errorf("lat 91: err = %v", err)
	}
	if _, err := svc.GetTownForecast(50, -181); !errors.Is(err, ErrInvalidLongitude) {
		t.Errorf("lon -181: err = %v", err)
	}
}

func TestGetTownForecast_Alerts(t *testing.T) {
	p := newFakeTownProvider(t)
	now := townTestNow
	r, _ := newTownService(p, "America/Vancouver", &now).GetTownForecast(rogersLat, rogersLon)
	if r.AlertsErr != nil {
		t.Fatalf("AlertsErr = %v", r.AlertsErr)
	}
	// Left out: the ended cold warning, the expired wind warning, and the fog advisory whose hole holds the point.
	if len(r.Alerts) != 2 {
		t.Fatalf("alerts = %+v, want 2", r.Alerts)
	}
	w := r.Alerts[0]
	if w.Type != "warning" || w.Name != "snowfall warning" || w.Text != "Heavy snowfall is expected. Total snowfall: 25 to 35 cm." {
		t.Errorf("first alert = %+v, want the snowfall warning first", w)
	}
	// The same warning came for three areas; the point is in two of them.
	if len(w.Areas) != 2 || w.Areas[0] != "Glacier National Park - Rogers Pass" || w.Areas[1] != "Columbia - Shuswap" {
		t.Errorf("Areas = %v", w.Areas)
	}
	if w.ExpiresAt == nil || !w.ExpiresAt.Equal(time.Date(2026, 12, 26, 18, 0, 0, 0, time.UTC)) {
		t.Errorf("ExpiresAt = %v", w.ExpiresAt)
	}
	s := r.Alerts[1]
	if s.Name != "special weather statement" || s.Text != "A Pacific frontal system will bring snow to the passes.\n\nTravel may be hazardous." {
		t.Errorf("statement = %+v, text must be unchanged", s)
	}
}

func TestCanadaGetAlerts_GivenAPoint_ThenItsAlertsWithNoTownCall(t *testing.T) {
	p := newFakeTownProvider(t)
	now := func() time.Time { return townTestNow }
	alerts, err := NewCanadaAlertService(p, fakeTimezoneService{tz: "America/Vancouver"}, testLogger(), now).GetAlerts(rogersLat, rogersLon)
	if err != nil || len(alerts) != 2 || alerts[0].Name != "snowfall warning" || p.townCalls != 0 || p.alertCalls != 1 {
		t.Errorf("alerts %+v, err %v, %d town and %d alert calls", alerts, err, p.townCalls, p.alertCalls)
	}
	if _, err := NewCanadaAlertService(p, fakeTimezoneService{tz: "America/Denver"}, testLogger(), now).GetAlerts(39.1, -107.7); !errors.Is(err, ErrNotInCanada) || p.alertCalls != 1 {
		t.Errorf("a US point: err %v, %d alert calls", err, p.alertCalls)
	}
	p.alertErr = errors.New("timeout")
	if alerts, err := NewCanadaAlertService(p, fakeTimezoneService{tz: "America/Vancouver"}, testLogger(), now).GetAlerts(rogersLat, rogersLon); err == nil || alerts != nil {
		t.Errorf("a failed read: %v, %v, want an error", alerts, err)
	}
}

// The fixture's warning is orange and new in one of the point's areas, yellow and continued in the other.
func TestMapAlerts_GivenOneWarningInTwoOfThePointsAreas_ThenTheWorstLevelAndNotNewInAnyOrder(t *testing.T) {
	resp := loadJSON[eccc.AlertResponse](t, "testdata/eccc_alerts_response.json")
	for range 2 {
		a := mapAlerts(rogersLat, rogersLon, resp, townTestNow)[0]
		if a.RiskColour != "orange" || a.Level() != 2 || a.Status != "continued" || len(a.Areas) != 2 {
			t.Errorf("alert = %+v, level %d", a, a.Level())
		}
		slices.Reverse(resp.Features)
	}
}

func TestSplitRiskColour(t *testing.T) {
	for _, c := range []struct{ name, sent, event, colour string }{
		{"snowfall warning", "orange", "snowfall warning", "orange"},
		{"Snowfall  Warning", " Red ", "snowfall warning", "red"},
		{"yellow warning - snowfall", "", "warning - snowfall", "yellow"},
		{"yellow warning - snowfall", "orange", "warning - snowfall", "orange"},
		{"snowfall warning", "purple", "snowfall warning", ""},
	} {
		if event, colour := splitRiskColour(c.name, c.sent); event != c.event || colour != c.colour {
			t.Errorf("%q, %q: %q, %q", c.name, c.sent, event, colour)
		}
	}
}

// A renamed colour field looks the same as warnings with no level, so the log must say so.
func TestCanadaGetAlerts_GivenWarningsWithNoColour_ThenLogged(t *testing.T) {
	for _, c := range []struct {
		properties string
		logged     bool
	}{
		{`"alert_type": "warning", "alert_name_en": "snowfall warning", "status_en": "issued", "renamed_colour": "orange"`, true},
		{`"alert_type": "warning", "alert_name_en": "snowfall warning", "status_en": "issued", "risk_colour_en": "orange"`, false},
		{`"alert_type": "warning", "alert_name_en": "yellow warning - snowfall", "status_en": "issued"`, false},
		{`"alert_type": "warning", "alert_name_en": "snowfall warning", "status_en": "ended"`, false},
		{`"alert_type": "statement", "alert_name_en": "special weather statement", "status_en": "issued"`, false},
	} {
		p := newFakeTownProvider(t)
		p.alerts = &eccc.AlertResponse{}
		if err := json.Unmarshal([]byte(`{"features": [{"properties": {`+c.properties+`}}]}`), p.alerts); err != nil {
			t.Fatal(err)
		}
		var log bytes.Buffer
		svc := NewCanadaAlertService(p, fakeTimezoneService{tz: "America/Vancouver"}, slog.New(slog.NewTextHandler(&log, nil)),
			func() time.Time { return townTestNow })
		if _, err := svc.GetAlerts(rogersLat, rogersLon); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(log.String(), "risk_colour_en") && strings.Contains(log.String(), "warnings=1"); got != c.logged {
			t.Errorf("%s: logged %v, want %v:\n%s", c.properties, got, c.logged, log.String())
		}
	}
}

func TestLevel_GivenASourcesWord_ThenWorseIsHigher(t *testing.T) {
	for i, colour := range []string{"", "yellow", "orange", "red"} {
		if got := (WeatherAlert{RiskColour: colour}).Level(); got != i {
			t.Errorf("%q is level %d, want %d", colour, got, i)
		}
	}
	for i, severity := range []string{"", "minor", "moderate", "severe", "extreme"} {
		if got := (WeatherAlert{Severity: severity}).Level(); got != i || got > MaxAlertLevel {
			t.Errorf("%q is level %d, want %d", severity, got, i)
		}
	}
}

func TestGetTownForecast_FailedAlertsAreNotAnEmptyList(t *testing.T) {
	p := newFakeTownProvider(t)
	p.alertErr = errors.New("timeout")
	now := townTestNow
	r, err := newTownService(p, "America/Vancouver", &now).GetTownForecast(rogersLat, rogersLon)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if r.AlertsErr == nil || r.Alerts != nil {
		t.Errorf("AlertsErr = %v, Alerts = %v, want an error and no list", r.AlertsErr, r.Alerts)
	}
	if r.Town == nil || r.Town.Name != "Golden" {
		t.Errorf("town = %+v, want Golden despite the alert failure", r.Town)
	}
}

func TestGetTownForecast_FailedTownStillReturnsAlerts(t *testing.T) {
	p := newFakeTownProvider(t)
	p.townErr = errors.New("503")
	now := townTestNow
	r, err := newTownService(p, "America/Vancouver", &now).GetTownForecast(rogersLat, rogersLon)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if r.TownErr == nil || errors.Is(r.TownErr, ErrNoTownNearby) || r.Town != nil {
		t.Errorf("TownErr = %v, want a failure", r.TownErr)
	}
	if r.AlertsErr != nil || len(r.Alerts) != 2 {
		t.Errorf("alerts = %v (err %v), want 2", r.Alerts, r.AlertsErr)
	}
}

func TestGetTownForecast_CachesBothParts(t *testing.T) {
	p := newFakeTownProvider(t)
	now := townTestNow
	svc := newTownService(p, "America/Vancouver", &now)
	_, _ = svc.GetTownForecast(rogersLat, rogersLon)
	townCalls := p.townCalls

	now = now.Add(4*time.Minute + 59*time.Second)
	_, _ = svc.GetTownForecast(rogersLat, rogersLon)
	if p.townCalls != townCalls || p.alertCalls != 1 {
		t.Errorf("within 5 minutes: town calls %d (want %d), alert calls %d (want 1)", p.townCalls, townCalls, p.alertCalls)
	}

	now = townTestNow.Add(6 * time.Minute)
	_, _ = svc.GetTownForecast(rogersLat, rogersLon)
	if p.townCalls != townCalls || p.alertCalls != 2 {
		t.Errorf("after 6 minutes: town calls %d (want %d), alert calls %d (want 2)", p.townCalls, townCalls, p.alertCalls)
	}

	now = townTestNow.Add(16 * time.Minute)
	_, _ = svc.GetTownForecast(rogersLat, rogersLon)
	if p.townCalls == townCalls {
		t.Errorf("after 16 minutes the town forecast was not fetched again")
	}
}

func TestGetTownForecast_NearbyPointsShareCallsButGetTheirOwnAnswer(t *testing.T) {
	p := newFakeTownProvider(t)
	now := townTestNow
	svc := newTownService(p, "America/Vancouver", &now)
	first, _ := svc.GetTownForecast(rogersLat, rogersLon)
	townCalls := p.townCalls
	for _, d := range []float64{0.0001, 0.001, 0.02, -0.02} {
		r, _ := svc.GetTownForecast(rogersLat+d, rogersLon+d)
		if r.Town == nil {
			t.Fatalf("offset %v: no town, err %v", d, r.TownErr)
		}
		if d == 0.02 && r.Town.DistanceKm >= first.Town.DistanceKm {
			t.Errorf("a point nearer Golden: %v km, want under %v", r.Town.DistanceKm, first.Town.DistanceKm)
		}
	}
	if p.townCalls != townCalls || p.alertCalls != 1 {
		t.Errorf("town calls %d (want %d), alert calls %d (want 1)", p.townCalls, townCalls, p.alertCalls)
	}
}

// Every point in a cell must get its own nearest town, whichever point filled the cache.
func TestGetTownForecast_CellCacheKeepsEveryPossibleNearestTown(t *testing.T) {
	town := func(name string, lat, lon float64) eccc.CityPageFeature {
		f := eccc.CityPageFeature{Geometry: eccc.PointGeometry{Coordinates: []float64{lon, lat}}}
		f.Properties.Name.En = name
		f.Properties.LastUpdated = "2026-12-25T18:00:00Z"
		f.Properties.ForecastGroup.Forecasts = []eccc.ForecastPeriod{{TextSummary: eccc.Text{En: "Snow."}}}
		return f
	}
	p := newFakeTownProvider(t)
	p.towns = &eccc.CityPageResponse{Features: []eccc.CityPageFeature{
		town("West", 51.0, -117.20), town("East", 51.0, -116.81), town("Far", 51.0, -115.0),
	}}
	now := townTestNow
	svc := newTownService(p, "America/Edmonton", &now)
	for lon, want := range map[float64]string{-117.04: "West", -116.96: "East"} {
		r, _ := svc.GetTownForecast(51.0, lon)
		if r.Town == nil || r.Town.Name != want {
			t.Errorf("lon %v: town = %+v (err %v), want %s", lon, r.Town, r.TownErr, want)
		}
	}
	towns, _ := svc.(*townForecastService).fetchTowns(510, -1170)
	if len(towns) != 2 {
		t.Errorf("cached towns = %d, want 2: Far is never the nearest", len(towns))
	}
}

func TestGetTownForecast_CachedFailureRetriesAfterAMinute(t *testing.T) {
	p := newFakeTownProvider(t)
	p.alertErr = errors.New("timeout")
	now := townTestNow
	svc := newTownService(p, "America/Vancouver", &now)
	_, _ = svc.GetTownForecast(rogersLat, rogersLon)
	now = now.Add(30 * time.Second)
	_, _ = svc.GetTownForecast(rogersLat, rogersLon)
	if p.alertCalls != 1 {
		t.Errorf("alert calls after 30 s = %d, want 1", p.alertCalls)
	}
	p.alertErr = nil
	now = townTestNow.Add(61 * time.Second)
	r, _ := svc.GetTownForecast(rogersLat, rogersLon)
	if p.alertCalls != 2 || r.AlertsErr != nil {
		t.Errorf("alert calls after 61 s = %d (err %v), want 2 and no error", p.alertCalls, r.AlertsErr)
	}
}

func TestGetTownForecast_DropsCachedAlertsOnceExpired(t *testing.T) {
	p := newFakeTownProvider(t)
	// The statement expires at 2026-12-26T15:00Z. Ask 2 minutes before, then 1 minute after.
	now := time.Date(2026, 12, 26, 14, 58, 0, 0, time.UTC)
	svc := newTownService(p, "America/Vancouver", &now)
	r, _ := svc.GetTownForecast(rogersLat, rogersLon)
	if len(r.Alerts) != 2 {
		t.Fatalf("alerts before expiry = %d, want 2", len(r.Alerts))
	}
	now = now.Add(3 * time.Minute)
	r, _ = svc.GetTownForecast(rogersLat, rogersLon)
	if p.alertCalls != 1 || len(r.Alerts) != 1 || r.Alerts[0].Name != "snowfall warning" {
		t.Errorf("after expiry: calls %d, alerts %+v, want the cached warning only", p.alertCalls, r.Alerts)
	}
}

func TestTownURL_KeepsOnlyWeatherGcCaLinks(t *testing.T) {
	for raw, want := range map[string]string{
		"https://weather.gc.ca/en/location/index.html?coords=51.0,-118.2": "https://weather.gc.ca/en/location/index.html?coords=51.0,-118.2",
		"javascript:alert(1)":                  "https://weather.gc.ca/en/location/index.html?coords=51.000,-118.200",
		"https://weather.gc.ca.evil.example/x": "https://weather.gc.ca/en/location/index.html?coords=51.000,-118.200",
		"http://weather.gc.ca/en/location/x":   "https://weather.gc.ca/en/location/index.html?coords=51.000,-118.200",
		"":                                     "https://weather.gc.ca/en/location/index.html?coords=51.000,-118.200",
	} {
		if got := townURL(raw, 51.0, -118.2); got != want {
			t.Errorf("townURL(%q) = %q, want %q", raw, got, want)
		}
	}
}

// The real time zone lookup follows the border, so the zone list sorts Canadian and US points correctly.
func TestCanadianTimeZones_RealLookup(t *testing.T) {
	tz, err := timezone.NewService()
	if err != nil {
		t.Fatalf("timezone: %v", err)
	}
	for _, c := range []struct {
		name     string
		lat, lon float64
		canada   bool
	}{
		{"Rogers Pass", rogersLat, rogersLon, true},
		{"White Pass, Canadian side", 59.71, -135.05, true},
		{"Whitehorse", 60.72, -135.05, true},
		{"Montreal", 45.5, -73.57, true},
		{"Creston", 49.1, -116.5, true},
		{"Yellowknife", 62.45, -114.37, true},
		{"St. John's", 47.56, -52.71, true},
		{"Skagway, Alaska", 59.45, -135.31, false},
		{"Point Roberts, Washington", 48.99, -123.06, false},
		{"Grand Junction, Colorado", 39.11539, -107.65840, false},
		{"Anchorage", 61.2, -149.9, false},
	} {
		zone, _ := tz.GetTimezone(c.lat, c.lon)
		if timezone.IsCanadian(zone) != c.canada {
			t.Errorf("%s: zone %q, in Canada = %v, want %v", c.name, zone, timezone.IsCanadian(zone), c.canada)
		}
	}
}
