package summary

import (
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanche"
	"medi/internal/types"
	"medi/internal/weather"
)

func build(t *testing.T, sources Sources, point types.ForecastPoint, now time.Time) *Bundle {
	t.Helper()
	b, err := NewBuilder(sources, clock(now)).Build(point)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return b
}

func TestBuild_GivenAUSPoint_ThenTheBundleCoversTodayPlusTwoDaysFromEverySource(t *testing.T) {
	sources, _ := usSources(t)
	b := build(t, sources, aspen, usNow)

	if b.Region != RegionUS || b.TimeZone != "America/Denver" {
		t.Errorf("region=%q tz=%q", b.Region, b.TimeZone)
	}
	if want := []string{"2026-02-20", "2026-02-21", "2026-02-22"}; strings.Join(b.Days, ",") != strings.Join(want, ",") {
		t.Fatalf("Days = %v, want %v", b.Days, want)
	}

	// Weather: each model's day totals and 6-hour blocks of snow, gust and wind direction.
	if b.Weather.Missing != "" || len(b.Weather.Days) != Days {
		t.Fatalf("weather missing=%q days=%d", b.Weather.Missing, len(b.Weather.Days))
	}
	for _, d := range b.Weather.Days {
		if d.Missing != "" || len(d.Models) != len(weather.AllModels) {
			t.Fatalf("day %s missing=%q models=%d", d.Date, d.Missing, len(d.Models))
		}
		withData := 0
		for _, m := range d.Models {
			if m.Missing != "" {
				continue
			}
			withData++
			if len(m.Blocks) != 24/BlockHours {
				t.Errorf("%s %s: %d blocks, want 4", d.Date, m.Model, len(m.Blocks))
			}
			if m.Blocks[0].Start != "00:00" || m.Blocks[3].Start != "18:00" {
				t.Errorf("%s %s: block starts %q..%q", d.Date, m.Model, m.Blocks[0].Start, m.Blocks[3].Start)
			}
		}
		if withData < 3 {
			t.Errorf("day %s: only %d models have data", d.Date, withData)
		}
	}
	gfs := modelDay(t, b.Weather.Days[0], "GFS")
	if gfs.SnowIn == nil || gfs.MaxGustMph == nil || gfs.WindDirection == nil {
		t.Errorf("GFS day totals missing: %+v", gfs)
	}
	block := gfs.Blocks[2]
	if block.SnowIn == nil || block.MaxGustMph == nil || block.WindDirection == nil {
		t.Errorf("GFS 12:00 block missing values: %+v", block)
	}
	if *block.MaxGustMph > *gfs.MaxGustMph {
		t.Errorf("block gust %v above the day's %v", *block.MaxGustMph, *gfs.MaxGustMph)
	}

	// Avalanche: ratings with their day, publish and expiry times, problems and forecast text.
	av := b.Avalanche
	if av.Missing != "" || av.CenterID != "CAIC" || av.Zone == "" || av.ZoneID == "" {
		t.Fatalf("avalanche = missing %q center %q zone %q/%q", av.Missing, av.CenterID, av.ZoneID, av.Zone)
	}
	if av.PublishedAt == nil || !av.PublishedAt.Equal(time.Date(2026, 2, 19, 23, 30, 0, 0, time.UTC)) {
		t.Errorf("PublishedAt = %v", av.PublishedAt)
	}
	if av.ExpiresAt == nil || !av.ExpiresAt.Equal(time.Date(2026, 2, 20, 23, 30, 0, 0, time.UTC)) {
		t.Errorf("ExpiresAt = %v", av.ExpiresAt)
	}
	if len(av.DangerRatings) == 0 || av.DangerRatings[0].ValidDay != "current" {
		t.Fatalf("DangerRatings = %+v", av.DangerRatings)
	}
	for _, r := range av.DangerRatings {
		if r.ValidDay == "" || r.Upper.State == "" {
			t.Errorf("rating without its day or state: %+v", r)
		}
	}
	if len(av.Problems) == 0 || av.Problems[0].Name == "" {
		t.Errorf("Problems = %+v", av.Problems)
	}
	if av.BottomLine == nil || !av.BottomLine.Untrusted || strings.Contains(av.BottomLine.Text, "<") {
		t.Errorf("BottomLine = %+v, want untrusted plain text", av.BottomLine)
	}

	// Discussion text, and nothing from the Canadian sources.
	if b.Discussion.Missing != "" || b.Discussion.OfficeID != "GJT" || b.Discussion.Text == nil || !b.Discussion.Text.Untrusted {
		t.Errorf("Discussion = %+v", b.Discussion)
	}
	if b.Discussion.IssuedAt == nil || !b.Discussion.IssuedAt.Equal(time.Date(2026, 2, 19, 23, 57, 0, 0, time.UTC)) {
		t.Errorf("Discussion.IssuedAt = %v", b.Discussion.IssuedAt)
	}
	if b.TownForecast.Missing != MissingNotCovered || b.Alerts.Missing != MissingNotCovered {
		t.Errorf("town=%q alerts=%q, want not covered", b.TownForecast.Missing, b.Alerts.Missing)
	}
	if b.Observations.Missing != MissingNoSource {
		t.Errorf("Observations.Missing = %q", b.Observations.Missing)
	}
	if b.ShareKey == "" || !strings.HasPrefix(b.Hash, "sha256:") {
		t.Errorf("ShareKey=%q Hash=%q", b.ShareKey, b.Hash)
	}
}

func TestBuild_GivenACanadianPoint_ThenItUsesAvalancheCanadaAndEnvironmentCanada(t *testing.T) {
	sources, nwsSource := canadaSources(t)
	b := build(t, sources, rogersPass, canadaNow)

	if b.Region != RegionCanada {
		t.Fatalf("Region = %q", b.Region)
	}
	if b.Avalanche.Source != "Avalanche Canada" || b.Avalanche.Zone != "Glacier National Park" {
		t.Errorf("avalanche source=%q zone=%q", b.Avalanche.Source, b.Avalanche.Zone)
	}
	if len(b.Avalanche.DangerRatings) == 0 || b.Avalanche.DangerRatings[0].Date == "" {
		t.Errorf("DangerRatings = %+v", b.Avalanche.DangerRatings)
	}
	if b.TownForecast.Missing != "" || b.TownForecast.Town != "Golden" || len(b.TownForecast.Periods) == 0 {
		t.Errorf("TownForecast = %+v", b.TownForecast)
	}
	if p := b.TownForecast.Periods[len(b.TownForecast.Periods)-1]; p.Text == nil || !p.Text.Untrusted {
		t.Errorf("town period text = %+v, want untrusted", p.Text)
	}
	if b.Alerts.Missing != "" || len(b.Alerts.Alerts) == 0 || b.Alerts.Alerts[0].Text == nil {
		t.Errorf("Alerts = %+v", b.Alerts)
	}
	if b.Observations.Missing != "" || len(b.Observations.Reports) == 0 {
		t.Errorf("Observations = %+v", b.Observations)
	}
	// NWS doesn't cover Canada and is never asked.
	if b.Discussion.Missing != MissingNotCovered || nwsSource.calls != 0 {
		t.Errorf("discussion missing=%q, NWS asked %d times", b.Discussion.Missing, nwsSource.calls)
	}
	// The Open-Meteo snapshot is from February, so these December days are marked missing.
	for _, d := range b.Weather.Days {
		if d.Missing != MissingNoData {
			t.Errorf("day %s missing=%q, want %q", d.Date, d.Missing, MissingNoData)
		}
	}
}

type failingForecast struct{}

func (failingForecast) GetForecast(types.ForecastPoint) (*weather.Forecast, error) {
	return nil, errors.New("open-meteo answered 500")
}

type failingDiscussion struct{ err error }

func (f failingDiscussion) GetForecastDiscussion(_, _ float64) (*weather.ForecastDiscussion, error) {
	return nil, f.err
}

type failingAvalanche struct{ err error }

func (f failingAvalanche) GetForecast(_, _ float64) (*avalanche.AvalancheForecast, error) {
	return nil, f.err
}

func TestBuild_GivenEverySourceFails_ThenEachSectionIsMarkedMissing(t *testing.T) {
	b := build(t, Sources{
		Forecast:   failingForecast{},
		Discussion: failingDiscussion{err: weather.ErrNotCovered},
		Avalanche:  failingAvalanche{err: avalanche.ErrOffSeason},
	}, aspen, usNow)

	if b.Weather.Missing != MissingSourceFailed {
		t.Errorf("Weather.Missing = %q", b.Weather.Missing)
	}
	if b.Discussion.Missing != MissingNotCovered {
		t.Errorf("Discussion.Missing = %q", b.Discussion.Missing)
	}
	if b.Avalanche.Missing != MissingOffSeason {
		t.Errorf("Avalanche.Missing = %q", b.Avalanche.Missing)
	}
	if len(b.Days) != Days {
		t.Errorf("Days = %v", b.Days)
	}
	// A source's own error text never reaches the bundle.
	data, _ := json.Marshal(b)
	if strings.Contains(string(data), "500") {
		t.Errorf("bundle holds the error text: %s", data)
	}
}

func TestBuild_GivenNoSources_ThenItStillReturnsABundle(t *testing.T) {
	b := build(t, Sources{}, aspen, usNow)
	if b.Weather.Missing != MissingNoSource || b.Avalanche.Missing != MissingNoSource || b.Discussion.Missing != MissingNoSource {
		t.Errorf("weather=%q avalanche=%q discussion=%q", b.Weather.Missing, b.Avalanche.Missing, b.Discussion.Missing)
	}
}

func TestBuild_RejectsCoordinatesOutOfRange(t *testing.T) {
	p := aspen
	p.Coordinates.Latitude = 91
	if _, err := NewBuilder(Sources{}, clock(usNow)).Build(p); !errors.Is(err, avalanche.ErrInvalidLatitude) {
		t.Errorf("err = %v", err)
	}
}

type fixedForecast struct{ f *weather.Forecast }

func (s fixedForecast) GetForecast(types.ForecastPoint) (*weather.Forecast, error) { return s.f, nil }

func TestBuild_GivenAModelWithNoGusts_ThenItsGustIsMissingNeverZero(t *testing.T) {
	denver, _ := time.LoadLocation("America/Denver")
	day := time.Date(2026, 2, 20, 0, 0, 0, 0, denver)
	hours := make([]weather.HourlyForecast, 0, 24)
	for h := range 24 {
		start := day.Add(time.Duration(h) * time.Hour)
		hours = append(hours, weather.HourlyForecast{
			Start:    start,
			Snowfall: weather.ModelValues[types.Precipitation]{weather.ModelGfsSeamless: types.NewPrecipitationFromInches(0.1)},
			// The model sent speed and direction but no gust: the weather service marks that -1.
			Wind: weather.ModelValues[types.Wind]{weather.ModelGfsSeamless: types.NewWind(10, -1, 270)},
		})
	}
	f := &weather.Forecast{
		Timezone: "America/Denver",
		DailyForecasts: []weather.DailyForecast{{
			Timestamp:             day,
			HourlyForecasts:       hours,
			TotalSnowfall:         weather.ModelValues[types.Precipitation]{weather.ModelGfsSeamless: types.NewPrecipitationFromInches(2.4)},
			WindDominantDirection: weather.ModelValues[types.WindDirection]{weather.ModelGfsSeamless: types.NewWindDirection(270)},
			MaxWindGusts:          weather.ModelValues[types.WindSpeed]{},
		}},
	}
	b := build(t, Sources{Forecast: fixedForecast{f: f}}, aspen, usNow)

	gfs := modelDay(t, b.Weather.Days[0], "GFS")
	if gfs.MaxGustMph != nil {
		t.Errorf("day gust = %v, want missing", *gfs.MaxGustMph)
	}
	if gfs.SnowIn == nil || *gfs.SnowIn != 2.4 || gfs.WindDirection == nil || *gfs.WindDirection != "W" {
		t.Errorf("GFS day = %+v", gfs)
	}
	for _, blk := range gfs.Blocks {
		if blk.MaxGustMph != nil {
			t.Errorf("block %s gust = %v, want missing", blk.Start, *blk.MaxGustMph)
		}
		// Every hour has snow, so the block's total is whole even with no gusts.
		if blk.SnowIn == nil || *blk.SnowIn != 0.6 || blk.Partial {
			t.Errorf("block %s = %+v, want 0.6 in and not partial", blk.Start, blk)
		}
	}
	data, err := json.Marshal(gfs)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"maxGustMph":null`) {
		t.Errorf("JSON = %s, want maxGustMph null", data)
	}
	// A model with nothing that day is marked missing; its values are null, not 0.
	nbm := modelDay(t, b.Weather.Days[0], "NBM")
	if nbm.Missing != MissingNoData || nbm.SnowIn != nil || nbm.MaxGustMph != nil {
		t.Errorf("NBM = %+v", nbm)
	}
	// Days the forecast doesn't have are marked missing.
	if b.Weather.Days[1].Missing != MissingNoData || b.Weather.Days[2].Missing != MissingNoData {
		t.Errorf("later days = %+v", b.Weather.Days[1:])
	}
}

func TestBuild_GivenACAICZone_ThenTheRegionalDiscussionIsNeverIncluded(t *testing.T) {
	sources, _ := usSources(t)
	b := build(t, sources, aspen, usNow)
	if b.Avalanche.CenterID != "CAIC" {
		t.Fatalf("CenterID = %q, want the CAIC fixture", b.Avalanche.CenterID)
	}
	data, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	lower := strings.ToLower(string(data))
	for _, s := range []string{"regional discussion", "regionaldiscussion", "avalanche.state.co.us/avid"} {
		if strings.Contains(lower, s) {
			t.Errorf("bundle contains %q", s)
		}
	}

	// The package can't fetch it: no file imports the CAIC adapter or names its service.
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			if strings.Contains(imp.Path.Value, "providers/caic") {
				t.Errorf("%s imports %s", name, imp.Path.Value)
			}
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(src), "RegionalDiscussion") {
			t.Errorf("%s names the Regional Discussion", name)
		}
	}
}

func TestBuild_GivenTwoPointsWithTheSameForecastPointAndZone_ThenTheyShareAKeyAndHash(t *testing.T) {
	sources, _ := usSources(t)
	a := build(t, sources, aspen, usNow)
	again := build(t, sources, aspen, usNow)

	near := aspen
	// Rounds to the same 0.01 degree point and meter of elevation.
	near.Coordinates.Latitude += 0.003
	near.Elevation.Meters += 0.3
	b := build(t, sources, near, usNow)

	if a.ShareKey != b.ShareKey {
		t.Errorf("share keys differ: %q and %q", a.ShareKey, b.ShareKey)
	}
	if a.Hash != again.Hash || a.Hash != b.Hash {
		t.Errorf("hashes differ for the same inputs: %q %q %q", a.Hash, again.Hash, b.Hash)
	}

	far := aspen
	far.Coordinates.Latitude += 0.02
	if c := build(t, sources, far, usNow); c.ShareKey == a.ShareKey || c.Hash == a.Hash {
		t.Errorf("a different forecast point got the same key or hash")
	}

	otherZone := a.Avalanche
	otherZone.ZoneID = "another-zone"
	if ShareKey(aspen, otherZone) == a.ShareKey {
		t.Errorf("a different zone got the same share key")
	}

	// A day later the inputs differ, so the hash does too; the key stays.
	later := build(t, sources, aspen, usNow.Add(24*time.Hour))
	if later.ShareKey != a.ShareKey || later.Hash == a.Hash {
		t.Errorf("later: key %q (want %q), hash unchanged=%v", later.ShareKey, a.ShareKey, later.Hash == a.Hash)
	}
}

func TestContentHash_LeavesOutTheKeyAndHash(t *testing.T) {
	sources, _ := usSources(t)
	b := build(t, sources, aspen, usNow)
	c := *b
	c.ShareKey, c.Hash = "other", "other"
	got, err := ContentHash(&c)
	if err != nil || got != b.Hash {
		t.Errorf("ContentHash = %q, %v; want %q", got, err, b.Hash)
	}
}

func modelDay(t *testing.T, d WeatherDay, name string) ModelDay {
	t.Helper()
	for _, m := range d.Models {
		if m.Model == name {
			return m
		}
	}
	t.Fatalf("no %s model on %s", name, d.Date)
	return ModelDay{}
}

func TestBuild_TheBundleStaysBounded(t *testing.T) {
	sources, _ := usSources(t)
	data, err := json.Marshal(build(t, sources, aspen, usNow))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("bundle is %d bytes", len(data))
	if len(data) > maxBundleBytesForTest {
		t.Errorf("bundle is %d bytes, want at most %d", len(data), maxBundleBytesForTest)
	}
}

// maxBundleBytesForTest is a loose cap: every text and list has its own limit, so the whole stays small.
const maxBundleBytesForTest = 64 * 1024
