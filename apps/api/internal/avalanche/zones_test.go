package avalanche

import (
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"medi/internal/providers/nac"
	"os"
	"testing"
	"time"
)

// zonesClock is a clock tests move by hand.
type zonesClock struct{ t time.Time }

func (c *zonesClock) now() time.Time { return c.t }

// zonesMapLayer serves a map layer, or err, and counts calls.
type zonesMapLayer struct {
	layer *nac.MapLayerResponse
	err   error
	calls int
}

func (p *zonesMapLayer) GetMapLayer() (*nac.MapLayerResponse, error) {
	p.calls++
	return p.layer, p.err
}

func loadSampleMapLayer(t *testing.T) *nac.MapLayerResponse {
	t.Helper()
	data, err := os.ReadFile("testdata/nac_map_layer_response.json")
	if err != nil {
		t.Fatal(err)
	}
	var layer nac.MapLayerResponse
	if err := json.Unmarshal(data, &layer); err != nil {
		t.Fatal(err)
	}
	return &layer
}

// sampleTime is before every end_date in the recorded sample (2026-02-19, Mountain time).
var sampleTime = time.Date(2026, 2, 19, 18, 0, 0, 0, time.UTC)

func newTestZones(t *testing.T, provider MapLayerProvider) (ZonesService, *zonesClock) {
	t.Helper()
	clock := &zonesClock{t: sampleTime}
	return NewZonesServiceWithProvider(slog.New(slog.DiscardHandler), provider, clock.now), clock
}

func TestGetZones_GivenSample_ThenEveryZoneHasNamesLinkAndOutline(t *testing.T) {
	zones, _ := newTestZones(t, &zonesMapLayer{layer: loadSampleMapLayer(t)})
	m, err := zones.GetZones()
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Zones) != 93 || m.Stale {
		t.Fatalf("got %d zones, stale %v; want 93 fresh", len(m.Zones), m.Stale)
	}
	rated := 0
	for _, z := range m.Zones {
		if z.Center == "" || z.Zone == "" || z.Link == "" || len(z.Polygons) == 0 {
			t.Errorf("zone %s is missing a field: %+v", z.ID, z)
		}
		if z.Danger.Rated() {
			rated++
		}
	}
	// The sample rates 71 of 93 zones (22 have "no rating", -1).
	if rated != 71 {
		t.Errorf("%d zones rated, want 71", rated)
	}
}

func TestGetZones_GivenBridgeport_ThenValidUntilIsReadInTheZonesTimeZone(t *testing.T) {
	zones, _ := newTestZones(t, &zonesMapLayer{layer: loadSampleMapLayer(t)})
	m, err := zones.GetZones()
	if err != nil {
		t.Fatal(err)
	}
	// Bridgeport (id 3004) ends 2026-02-20T14:30:00 America/Los_Angeles, which is 22:30 UTC.
	want := time.Date(2026, 2, 20, 22, 30, 0, 0, time.UTC)
	for _, z := range m.Zones {
		if z.ID == "3004" {
			if !z.ValidUntil.Equal(want) {
				t.Errorf("ValidUntil = %v, want %v", z.ValidUntil, want)
			}
			return
		}
	}
	t.Fatal("zone 3004 not found")
}

func TestZoneRecord_DangerAt(t *testing.T) {
	until := sampleTime.Add(time.Hour)
	tests := []struct {
		name   string
		record zoneRecord
		want   DangerLevel
	}{
		{"current rating", zoneRecord{outline: ZoneOutline{ValidUntil: until}, level: DangerHigh}, DangerHigh},
		{"off-season", zoneRecord{outline: ZoneOutline{ValidUntil: until}, level: DangerHigh, offSeason: true}, DangerNone},
		{"no rating", zoneRecord{outline: ZoneOutline{ValidUntil: until}, level: DangerNone}, DangerNone},
		{"expired", zoneRecord{outline: ZoneOutline{ValidUntil: sampleTime}, level: DangerHigh}, DangerNone},
		{"no expiry time", zoneRecord{level: DangerHigh}, DangerNone},
	}
	for _, tt := range tests {
		if got := tt.record.dangerAt(sampleTime); got != tt.want {
			t.Errorf("%s: danger = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestBuildZoneRecords_GivenOffSeasonOrNoRating_ThenDangerIsNone(t *testing.T) {
	layer := loadSampleMapLayer(t)
	layer.Features[0].Properties.DangerLevel = 3
	layer.Features[0].Properties.OffSeason = true
	layer.Features[1].Properties.DangerLevel = -1
	layer.Features[2].Properties.EndDate = ""
	zones, _ := newTestZones(t, &zonesMapLayer{layer: layer})
	m, err := zones.GetZones()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if m.Zones[i].Danger != DangerNone {
			t.Errorf("zone %d: danger = %v, want none", i, m.Zones[i].Danger)
		}
	}
}

func TestGetZones_GivenRatingsExpiredInAStaleCopy_ThenDangerIsNone(t *testing.T) {
	provider := &zonesMapLayer{layer: loadSampleMapLayer(t)}
	zones, clock := newTestZones(t, provider)
	clock.t = time.Date(2026, 2, 20, 18, 0, 0, 0, time.UTC)
	m, err := zones.GetZones()
	if err != nil {
		t.Fatal(err)
	}
	rated := 0
	for _, z := range m.Zones {
		if z.Danger.Rated() {
			rated++
		}
	}
	if rated == 0 {
		t.Fatal("no zone is rated at first")
	}
	// The sample's last end_date is 2026-02-21T05:00 local (Alaska, 14:00 UTC). Twenty hours after
	// the fetch every rating has expired, and the stale copy must not show any.
	provider.err = errors.New("down")
	clock.t = time.Date(2026, 2, 21, 14, 0, 0, 0, time.UTC)
	m, err = zones.GetZones()
	if err != nil {
		t.Fatal(err)
	}
	if !m.Stale {
		t.Error("want the copy marked stale")
	}
	for _, z := range m.Zones {
		if z.Danger != DangerNone {
			t.Fatalf("zone %s still rated %v after its expiry", z.ID, z.Danger)
		}
	}
}

func TestGetZones_GivenTwoRequestsWithin30Minutes_ThenOneCallToAvalancheOrg(t *testing.T) {
	provider := &zonesMapLayer{layer: loadSampleMapLayer(t)}
	zones, clock := newTestZones(t, provider)
	if _, err := zones.GetZones(); err != nil {
		t.Fatal(err)
	}
	clock.t = clock.t.Add(29 * time.Minute)
	if _, err := zones.GetZones(); err != nil {
		t.Fatal(err)
	}
	if provider.calls != 1 {
		t.Fatalf("calls = %d, want 1", provider.calls)
	}
	clock.t = clock.t.Add(2 * time.Minute)
	if _, err := zones.GetZones(); err != nil {
		t.Fatal(err)
	}
	if provider.calls != 2 {
		t.Errorf("calls after 31 minutes = %d, want 2", provider.calls)
	}
}

func TestGetZones_GivenSourceFailsWithCopyUnder24Hours_ThenServesItStale(t *testing.T) {
	provider := &zonesMapLayer{layer: loadSampleMapLayer(t)}
	zones, clock := newTestZones(t, provider)
	if _, err := zones.GetZones(); err != nil {
		t.Fatal(err)
	}
	provider.err = errors.New("avalanche.org is down")
	clock.t = clock.t.Add(23 * time.Hour)
	m, err := zones.GetZones()
	if err != nil {
		t.Fatalf("err = %v, want the stale copy", err)
	}
	if !m.Stale || len(m.Zones) != 93 || !m.FetchedAt.Equal(sampleTime) {
		t.Errorf("stale = %v, zones = %d, fetchedAt = %v", m.Stale, len(m.Zones), m.FetchedAt)
	}
}

func TestGetZones_GivenSourceFailsWithCopyOver24Hours_ThenUnavailable(t *testing.T) {
	provider := &zonesMapLayer{layer: loadSampleMapLayer(t)}
	zones, clock := newTestZones(t, provider)
	if _, err := zones.GetZones(); err != nil {
		t.Fatal(err)
	}
	provider.err = errors.New("avalanche.org is down")
	clock.t = clock.t.Add(24 * time.Hour)
	if _, err := zones.GetZones(); !errors.Is(err, ErrZonesUnavailable) {
		t.Fatalf("err = %v, want ErrZonesUnavailable", err)
	}
}

func TestGetZones_GivenSourceFailsWithNoCopy_ThenUnavailable(t *testing.T) {
	for name, provider := range map[string]*zonesMapLayer{
		"error":       {err: errors.New("down")},
		"nil answer":  {},
		"no features": {layer: &nac.MapLayerResponse{}},
	} {
		zones, _ := newTestZones(t, provider)
		if _, err := zones.GetZones(); !errors.Is(err, ErrZonesUnavailable) {
			t.Errorf("%s: err = %v, want ErrZonesUnavailable", name, err)
		}
	}
}

func TestGetZones_GivenSourceFails_ThenRetriesAtMostOnceAMinute(t *testing.T) {
	provider := &zonesMapLayer{err: errors.New("down")}
	zones, clock := newTestZones(t, provider)
	for i := 0; i < 5; i++ {
		_, _ = zones.GetZones()
		clock.t = clock.t.Add(10 * time.Second)
	}
	if provider.calls != 1 {
		t.Fatalf("calls in 50 seconds = %d, want 1", provider.calls)
	}
	clock.t = clock.t.Add(20 * time.Second)
	_, _ = zones.GetZones()
	if provider.calls != 2 {
		t.Errorf("calls after a minute = %d, want 2", provider.calls)
	}
}

func TestParseLocalTime(t *testing.T) {
	denver, _ := time.LoadLocation("America/Denver")
	tests := []struct {
		value, zone string
		want        time.Time
	}{
		{"2026-02-20T07:00:00", "America/Denver", time.Date(2026, 2, 20, 7, 0, 0, 0, denver)},
		{"2026-02-20T07:00:00Z", "", time.Date(2026, 2, 20, 7, 0, 0, 0, time.UTC)},
		{"2026-02-20T07:00:00", "", time.Time{}},
		{"2026-02-20T07:00:00", "Not/AZone", time.Time{}},
		{"", "America/Denver", time.Time{}},
		{"tomorrow", "America/Denver", time.Time{}},
	}
	for _, tt := range tests {
		if got := parseLocalTime(tt.value, tt.zone); !got.Equal(tt.want) {
			t.Errorf("parseLocalTime(%q, %q) = %v, want %v", tt.value, tt.zone, got, tt.want)
		}
	}
}

// metersToSegment is the flat-earth distance from p to the segment a-b, projected at p's latitude.
func metersToSegment(p, a, b [2]float64) float64 {
	lonScale := metersPerDegreeLat * math.Cos(p[1]*math.Pi/180)
	proj := func(q [2]float64) [2]float64 { return [2]float64{q[0] * lonScale, q[1] * metersPerDegreeLat} }
	return segmentDistance(proj(p), proj(a), proj(b))
}

func TestSimplifyPolygons_GivenSample_ThenNoVertexIsMoreThan200MetresFromTheNewOutline(t *testing.T) {
	layer := loadSampleMapLayer(t)
	var before, after int
	worst := 0.0
	for _, f := range layer.Features {
		original := f.Geometry.Polygons()
		simplified := simplifyPolygons(original)
		if len(simplified) != len(original) {
			t.Fatalf("zone %d: %d polygons became %d", f.Id, len(original), len(simplified))
		}
		for pi, poly := range original {
			if len(simplified[pi]) != len(poly) {
				t.Fatalf("zone %d polygon %d: %d rings became %d", f.Id, pi, len(poly), len(simplified[pi]))
			}
			for ri, ring := range poly {
				newRing := simplified[pi][ri]
				before += len(ring)
				after += len(newRing)
				if len(newRing) < 4 || newRing[0] != newRing[len(newRing)-1] {
					t.Fatalf("zone %d: ring is not closed or has under 4 points: %v", f.Id, newRing)
				}
				for _, p := range ring {
					best := math.Inf(1)
					for i := 1; i < len(newRing); i++ {
						best = min(best, metersToSegment(p, newRing[i-1], newRing[i]))
					}
					worst = max(worst, best)
				}
			}
		}
	}
	if worst > 200 {
		t.Errorf("a vertex is %.0f m from the simplified outline, want at most 200", worst)
	}
	if after >= before {
		t.Errorf("simplification kept %d of %d vertices", after, before)
	}
	t.Logf("kept %d of %d vertices; farthest original vertex is %.0f m away", after, before, worst)
}

func TestSimplifyRing_GivenTinyRing_ThenKeepsItWhole(t *testing.T) {
	ring := [][2]float64{{-105, 40}, {-105.0001, 40}, {-105.0001, 40.0001}, {-105, 40}}
	got := simplifyRing(ring)
	if len(got) != 4 {
		t.Fatalf("tiny ring = %v, want its 4 points", got)
	}
	if simplifyRing(ring[:3]) != nil {
		t.Error("a ring of 3 points should be dropped")
	}
}

func TestZoneRecord_LaterDate_GivenAForecastPublishedInTheAfternoon_ThenTheDayItIsFor(t *testing.T) {
	records := buildZoneRecords(loadSampleMapLayer(t))
	r := records[0]
	r.offSeason, r.level, r.loc = false, DangerModerate, denverZone(t)
	r.firstDate, r.outline.ValidUntil = "2027-01-01", utc(1, 1, 23, 30)
	if got := r.laterDate(utc(1, 1, 1, 15)); got != "2027-01-01" {
		t.Errorf("at 18:15 the evening before = %q, want 2027-01-01", got)
	}
	if got := r.laterDate(utc(1, 1, 7, 0)); got != "" {
		t.Errorf("after midnight = %q, want none", got)
	}
	r.level = DangerNone
	if got := r.laterDate(utc(1, 1, 1, 15)); got != "" {
		t.Errorf("without a rating = %q, want none", got)
	}
	canada := zoneRecord{loc: denverZone(t), outline: ZoneOutline{ValidUntil: utc(1, 1, 23, 30)}, days: []zoneDay{{"2026-12-31", DangerHigh}, {"2027-01-01", DangerLow}}}
	if got := canada.laterDate(utc(1, 1, 1, 15)); got != "" {
		t.Errorf("a Canadian zone rated today = %q, want none", got)
	}
	canada.days = canada.days[1:]
	if got := canada.laterDate(utc(1, 1, 1, 15)); got != "2027-01-01" {
		t.Errorf("a Canadian zone rated from tomorrow = %q", got)
	}
}

func TestBuildZoneRecords_GivenColoradosAndWyomingsTimes_ThenTheDayEachRatingIsFor(t *testing.T) {
	layer := loadSampleMapLayer(t)
	layer.Features = layer.Features[:2]
	for i, times := range [][2]string{{"2026-12-31T16:30:00", "2027-01-01T16:30:00"}, {"2026-12-31T06:51:00", "2027-01-01T00:00:00"}} {
		p := &layer.Features[i].Properties
		p.StartDate, p.EndDate, p.Timezone = times[0], times[1], "America/Denver"
	}
	records := buildZoneRecords(layer)
	if records[0].firstDate != "2027-01-01" || records[1].firstDate != "2026-12-31" {
		t.Errorf("first days = %q and %q", records[0].firstDate, records[1].firstDate)
	}
}

func denverZone(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}
