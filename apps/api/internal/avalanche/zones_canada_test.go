package avalanche

import (
	"encoding/json"
	"errors"
	"log/slog"
	"medi/internal/providers/avcan"
	"os"
	"testing"
	"time"
)

// canadaZones serves Avalanche Canada's areas and products, or an error, and counts calls.
type canadaZones struct {
	areas       *avcan.AreasResponse
	products    []avcan.PointForecastResponse
	areasErr    error
	productsErr error
	areaCalls   int
	prodCalls   int
}

func (p *canadaZones) GetForecastAreas() (*avcan.AreasResponse, error) {
	p.areaCalls++
	return p.areas, p.areasErr
}

func (p *canadaZones) GetForecastProducts() ([]avcan.PointForecastResponse, error) {
	p.prodCalls++
	return p.products, p.productsErr
}

func readSample[T any](t *testing.T, file string) T {
	t.Helper()
	data, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// loadSampleCanadaZones reads the answers recorded from api.avalanche.ca on 2026-12-29.
func loadSampleCanadaZones(t *testing.T) *canadaZones {
	t.Helper()
	areas := readSample[avcan.AreasResponse](t, "avcan_areas_response.json")
	return &canadaZones{areas: &areas, products: readSample[[]avcan.PointForecastResponse](t, "avcan_products_response.json")}
}

// canadaSampleTime is noon in British Columbia on the day the sample was recorded: before most
// forecasts' expiry at 23:00 UTC.
var canadaSampleTime = time.Date(2026, 12, 29, 20, 0, 0, 0, time.UTC)

func newTestZonesWithCanada(us MapLayerProvider, canada CanadaZonesProvider) (ZonesService, *zonesClock) {
	clock := &zonesClock{t: canadaSampleTime}
	return NewZonesServiceWithSources(slog.New(slog.DiscardHandler), us, canada, clock.now), clock
}

func canadaOnly(m *ZoneMap) map[string]ZoneOutline {
	out := map[string]ZoneOutline{}
	for _, z := range m.Zones {
		if z.Source == ZoneSourceAvalancheCanada {
			out[z.Zone] = z
		}
	}
	return out
}

func sourceOf(t *testing.T, m *ZoneMap, id string) ZoneSource {
	t.Helper()
	for _, s := range m.Sources {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("no source %q in %+v", id, m.Sources)
	return ZoneSource{}
}

func TestGetZones_GivenBothSources_ThenCanadianZonesHaveTheSameFieldsAsUSZones(t *testing.T) {
	zones, _ := newTestZonesWithCanada(&zonesMapLayer{layer: loadSampleMapLayer(t)}, loadSampleCanadaZones(t))
	m, err := zones.GetZones()
	if err != nil {
		t.Fatal(err)
	}
	canada := canadaOnly(m)
	if len(m.Zones) != 93+25 || len(canada) != 25 || m.Stale {
		t.Fatalf("got %d zones, %d Canadian, stale %v; want 118, 25, fresh", len(m.Zones), len(canada), m.Stale)
	}
	for name, z := range canada {
		if z.ID == "" || z.CenterID == "" || z.Center == "" || name == "" || z.Link == "" || z.ValidUntil.IsZero() || len(z.Polygons) == 0 {
			t.Errorf("Canadian zone %q is missing a field: id %q, center %q %q, link %q", name, z.ID, z.CenterID, z.Center, z.Link)
		}
	}
	glacier := canada["Glacier"]
	if glacier.Center != "Parks Canada" || glacier.CenterID != "parks-glacier" ||
		len(glacier.ID) != 64 ||
		!glacier.ValidUntil.Equal(time.Date(2026, 12, 29, 23, 0, 0, 0, time.UTC)) {
		t.Errorf("Glacier = %+v", glacier)
	}
	if len(glacier.Link) < 30 || glacier.Link[:30] != "https://avalanche.ca/forecasts" {
		t.Errorf("Glacier link = %q", glacier.Link)
	}
}

func TestGetZones_GivenACanadianZoneRatedToday_ThenItsDangerIsTheHighestOfItsThreeBands(t *testing.T) {
	zones, _ := newTestZonesWithCanada(&zonesMapLayer{layer: loadSampleMapLayer(t)}, loadSampleCanadaZones(t))
	m, err := zones.GetZones()
	if err != nil {
		t.Fatal(err)
	}
	canada := canadaOnly(m)
	// McGregor-Pine Pass: high in the alpine, considerable at treeline, moderate below.
	if got := canada["McGregor-Pine Pass"].Danger; got != DangerHigh {
		t.Errorf("McGregor-Pine Pass = %v, want high", got)
	}
	// Glacier: considerable, considerable, moderate.
	if got := canada["Glacier"].Danger; got != DangerConsiderable {
		t.Errorf("Glacier = %v, want considerable", got)
	}
	// The whole sample: 2 high, 16 considerable, 4 moderate, 1 low and 2 with no rating.
	counts := map[DangerLevel]int{}
	for _, z := range canada {
		counts[z.Danger]++
	}
	want := map[DangerLevel]int{DangerHigh: 2, DangerConsiderable: 16, DangerModerate: 4, DangerLow: 1, DangerNone: 2}
	for level, n := range want {
		if counts[level] != n {
			t.Errorf("%d zones at %v, want %d (all: %v)", counts[level], level, n, counts)
		}
	}
}

func TestGetZones_GivenACanadianForecastWithNoRatingOrExpired_ThenDangerIsNone(t *testing.T) {
	zones, clock := newTestZonesWithCanada(&zonesMapLayer{layer: loadSampleMapLayer(t)}, loadSampleCanadaZones(t))
	m, err := zones.GetZones()
	if err != nil {
		t.Fatal(err)
	}
	canada := canadaOnly(m)
	// Haines Pass is valid until March but its days are from early December, all "no rating".
	// Corner Brook's are "early season".
	for _, name := range []string{"Haines Pass", "Corner Brook-Gros Morne-Northern Peninsula"} {
		z, ok := canada[name]
		if !ok || z.Danger != DangerNone {
			t.Errorf("%s: found %v, danger %v; want no rating", name, ok, z.Danger)
		}
	}

	// 20 minutes later most forecasts are still current; an hour after their 23:00 UTC expiry the copy
	// is asked again, the source fails, and the stale copy must not show the expired ratings.
	clock.t = time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	m, err = zones.GetZones()
	if err != nil {
		t.Fatal(err)
	}
	if got := canadaOnly(m)["McGregor-Pine Pass"]; got.Danger != DangerNone {
		t.Errorf("McGregor-Pine Pass after its expiry = %v, want no rating", got.Danger)
	}
	// Waterton is valid until 2026-12-30 23:00 UTC, so it is still rated.
	if got := canadaOnly(m)["Waterton"]; !got.Danger.Rated() {
		t.Errorf("Waterton = %v, want a rating", got.Danger)
	}
}

func TestZoneRecord_DangerAt_GivenCanadianDays(t *testing.T) {
	vancouver, err := time.LoadLocation("America/Vancouver")
	if err != nil {
		t.Fatal(err)
	}
	// Issued at 16:00 on Dec 29 for Dec 30 and 31, valid until 16:00 on Dec 30.
	r := zoneRecord{
		outline: ZoneOutline{ValidUntil: time.Date(2026, 12, 30, 16, 0, 0, 0, vancouver)},
		days:    []zoneDay{{date: "2026-12-30", level: DangerConsiderable}, {date: "2026-12-31", level: DangerHigh}},
		loc:     vancouver,
	}
	cases := []struct {
		name string
		at   time.Time
		want DangerLevel
	}{
		{"the evening it was issued, the first day stands in", time.Date(2026, 12, 29, 18, 0, 0, 0, vancouver), DangerConsiderable},
		{"its own day", time.Date(2026, 12, 30, 9, 0, 0, 0, vancouver), DangerConsiderable},
		{"at its expiry", time.Date(2026, 12, 30, 16, 0, 0, 0, vancouver), DangerNone},
		{"after its expiry", time.Date(2026, 12, 31, 9, 0, 0, 0, vancouver), DangerNone},
	}
	for _, c := range cases {
		if got := r.dangerAt(c.at); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	// Every day has passed but the forecast is still valid (an early-season notice): no rating.
	r.outline.ValidUntil = time.Date(2027, 3, 1, 0, 0, 0, 0, vancouver)
	if got := r.dangerAt(time.Date(2027, 1, 5, 9, 0, 0, 0, vancouver)); got != DangerNone {
		t.Errorf("days all passed: %v, want no rating", got)
	}
	// No days at all is not a US zone: it has no rating, whatever level is.
	r.days, r.level = []zoneDay{}, DangerHigh
	if got := r.dangerAt(time.Date(2027, 1, 5, 9, 0, 0, 0, vancouver)); got != DangerNone {
		t.Errorf("no days: %v, want no rating", got)
	}
}

func TestGetZones_GivenAvalancheCanadaFails_ThenUSZonesComeBackAndTheCanadianSourceIsMarkedFailed(t *testing.T) {
	for name, canada := range map[string]*canadaZones{
		"areas fail":    {areasErr: errors.New("503")},
		"products fail": {areas: loadSampleCanadaZones(t).areas, productsErr: errors.New("timeout")},
		"no areas":      {areas: &avcan.AreasResponse{}},
	} {
		t.Run(name, func(t *testing.T) {
			zones, _ := newTestZonesWithCanada(&zonesMapLayer{layer: loadSampleMapLayer(t)}, canada)
			m, err := zones.GetZones()
			if err != nil {
				t.Fatal(err)
			}
			if len(m.Zones) != 93 || len(canadaOnly(m)) != 0 || m.Stale {
				t.Errorf("got %d zones, %d Canadian, stale %v; want the 93 US zones, fresh", len(m.Zones), len(canadaOnly(m)), m.Stale)
			}
			ca, us := sourceOf(t, m, ZoneSourceAvalancheCanada), sourceOf(t, m, ZoneSourceAvalancheOrg)
			if !ca.Failed || ca.Stale || !ca.FetchedAt.IsZero() {
				t.Errorf("Canadian source = %+v, want failed", ca)
			}
			if us.Failed || us.Stale || !us.FetchedAt.Equal(canadaSampleTime) || !m.FetchedAt.Equal(canadaSampleTime) {
				t.Errorf("US source = %+v, map fetched at %v", us, m.FetchedAt)
			}
		})
	}
}

func TestGetZones_GivenAvalancheOrgFails_ThenCanadianZonesComeBackAndBothFailingIsUnavailable(t *testing.T) {
	us := &zonesMapLayer{err: errors.New("503")}
	canada := loadSampleCanadaZones(t)
	zones, clock := newTestZonesWithCanada(us, canada)
	m, err := zones.GetZones()
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Zones) != 25 || !sourceOf(t, m, ZoneSourceAvalancheOrg).Failed || sourceOf(t, m, ZoneSourceAvalancheCanada).Failed {
		t.Errorf("got %d zones, sources %+v", len(m.Zones), m.Sources)
	}

	// A day later Avalanche Canada fails too and its copy is too old to serve.
	canada.areasErr = errors.New("503")
	clock.t = clock.t.Add(zonesMaxStale)
	if _, err := zones.GetZones(); !errors.Is(err, ErrZonesUnavailable) {
		t.Errorf("err = %v, want ErrZonesUnavailable", err)
	}
}

func TestGetZones_GivenAvalancheCanadaFailsWithARecentCopy_ThenServesItStale(t *testing.T) {
	us, canada := &zonesMapLayer{layer: loadSampleMapLayer(t)}, loadSampleCanadaZones(t)
	zones, clock := newTestZonesWithCanada(us, canada)
	if _, err := zones.GetZones(); err != nil {
		t.Fatal(err)
	}
	canada.productsErr = errors.New("timeout")
	clock.t = clock.t.Add(zonesRefresh)
	m, err := zones.GetZones()
	if err != nil {
		t.Fatal(err)
	}
	ca, usSource := sourceOf(t, m, ZoneSourceAvalancheCanada), sourceOf(t, m, ZoneSourceAvalancheOrg)
	if len(canadaOnly(m)) != 25 || !ca.Stale || ca.Failed || !ca.FetchedAt.Equal(canadaSampleTime) {
		t.Errorf("%d Canadian zones, source %+v; want 25 from the stale copy", len(canadaOnly(m)), ca)
	}
	if usSource.Stale || !usSource.FetchedAt.Equal(clock.t) {
		t.Errorf("US source = %+v, want fresh", usSource)
	}
	// The map as a whole is stale, and as old as its oldest copy.
	if !m.Stale || !m.FetchedAt.Equal(canadaSampleTime) {
		t.Errorf("map stale %v, fetched at %v", m.Stale, m.FetchedAt)
	}
}

func TestGetZones_GivenEachSourcesCopyIsFresh_ThenNoNewCallToIt(t *testing.T) {
	us, canada := &zonesMapLayer{layer: loadSampleMapLayer(t)}, loadSampleCanadaZones(t)
	zones, clock := newTestZonesWithCanada(us, canada)
	for i := 0; i < 3; i++ {
		if _, err := zones.GetZones(); err != nil {
			t.Fatal(err)
		}
		clock.t = clock.t.Add(9 * time.Minute)
	}
	if us.calls != 1 || canada.areaCalls != 1 || canada.prodCalls != 1 {
		t.Errorf("calls: avalanche.org %d, areas %d, products %d; want 1 each", us.calls, canada.areaCalls, canada.prodCalls)
	}
	clock.t = canadaSampleTime.Add(zonesRefresh)
	if _, err := zones.GetZones(); err != nil {
		t.Fatal(err)
	}
	if us.calls != 2 || canada.areaCalls != 2 || canada.prodCalls != 2 {
		t.Errorf("calls after 30 minutes: avalanche.org %d, areas %d, products %d; want 2 each", us.calls, canada.areaCalls, canada.prodCalls)
	}

	// While Avalanche Canada fails it is tried at most once a minute, and avalanche.org's fresh copy is
	// not asked for again.
	canada.areasErr = errors.New("503")
	clock.t = clock.t.Add(zonesRefresh)
	for i := 0; i < 3; i++ {
		if _, err := zones.GetZones(); err != nil {
			t.Fatal(err)
		}
		clock.t = clock.t.Add(10 * time.Second)
	}
	if us.calls != 3 || canada.areaCalls != 3 {
		t.Errorf("calls while failing: avalanche.org %d, areas %d; want 3 each", us.calls, canada.areaCalls)
	}
}

func TestBuildCanadaZoneRecords_GivenAnAreaWithNoForecast_ThenItIsSkipped(t *testing.T) {
	sample := loadSampleCanadaZones(t)
	records := buildCanadaZoneRecords(sample.areas, sample.products[1:])
	if len(records) != 24 {
		t.Errorf("got %d zones, want 24", len(records))
	}
	// A forecast with no owner or link still carries Avalanche Canada's name and site.
	one := sample.products[0]
	one.Owner, one.URL = avcan.Value{}, "javascript:alert(1)"
	for _, r := range buildCanadaZoneRecords(sample.areas, []avcan.PointForecastResponse{one}) {
		if r.outline.Center != AvalancheCanadaName || r.outline.CenterID != ZoneSourceAvalancheCanada || r.outline.Link != AvalancheCanadaURL {
			t.Errorf("zone = %+v", r.outline)
		}
	}
}
