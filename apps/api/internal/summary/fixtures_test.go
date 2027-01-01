package summary

import (
	"encoding/json"
	"log/slog"
	"os"
	"testing"
	"time"

	"medi/internal/avalanche"
	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avcanlog"
	"medi/internal/avalanchelog/memorylog"
	"medi/internal/config"
	"medi/internal/providers/avcan"
	"medi/internal/providers/eccc"
	"medi/internal/providers/nac"
	"medi/internal/providers/nws"
	"medi/internal/providers/openmeteo"
	"medi/internal/types"
	"medi/internal/weather"
)

// The fixtures are the existing provider snapshots in the weather and avalanche packages. Every service
// is built on fakes over them with a fixed clock, so no test reaches the network or reads the real clock.
const (
	weatherTestdata   = "../weather/testdata/"
	avalancheTestdata = "../avalanche/testdata/"
)

var (
	// usNow is 2026-02-20 05:00 in Denver: the Open-Meteo snapshot starts 2026-02-19, and the CAIC
	// forecast was published 2026-02-19T23:30Z and expires a day later.
	usNow = time.Date(2026, 2, 20, 12, 0, 0, 0, time.UTC)
	// canadaNow is 2026-12-26 12:00 in Vancouver, inside the Avalanche Canada snapshot.
	canadaNow = time.Date(2026, 12, 26, 20, 0, 0, 0, time.UTC)
	// townNow is when the alerts in the Environment Canada and NWS fixtures are still in effect.
	townNow = time.Date(2026, 12, 25, 20, 0, 0, 0, time.UTC)
	// reportsNow keeps the Avalanche Canada public reports snapshot in range.
	reportsNow = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
)

var (
	aspen = types.ForecastPoint{
		Coordinates: types.Coords{Latitude: 39.11539, Longitude: -107.6584},
		Elevation:   types.Elevation{Meters: 2743.5},
		TimeZone:    "America/Denver",
	}
	rogersPass = types.ForecastPoint{
		Coordinates: types.Coords{Latitude: 51.3014, Longitude: -117.52},
		Elevation:   types.Elevation{Meters: 1330},
		TimeZone:    "America/Vancouver",
	}
)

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

func clock(t time.Time) func() time.Time { return func() time.Time { return t } }

func discard() *slog.Logger { return slog.New(slog.DiscardHandler) }

type fixedZone string

func (z fixedZone) GetTimezone(_, _ float64) (string, error) { return string(z), nil }

type openMeteoFixture struct {
	resp *openmeteo.ForecastAPIResponse
}

func (f openMeteoFixture) GetForecast(_, _, _ float64, _ int, _ string) (*openmeteo.ForecastAPIResponse, error) {
	return f.resp, nil
}

type nwsFixture struct {
	point *nws.PointAPIResponse
	afd   *nws.AFDAPIResponse
	calls int
}

func (f *nwsFixture) GetPoint(_, _ float64) (*nws.PointAPIResponse, error) {
	f.calls++
	return f.point, nil
}

func (f *nwsFixture) GetAreaForecastDiscussion(_ string) (*nws.AFDAPIResponse, error) {
	return f.afd, nil
}

type nacFixture struct {
	layer    *nac.MapLayerResponse
	forecast *nac.ForecastResponse
}

func (f nacFixture) GetMapLayer() (*nac.MapLayerResponse, error) { return f.layer, nil }

func (f nacFixture) GetForecast(_ string, _ int) (*nac.ForecastResponse, error) {
	return f.forecast, nil
}

func (f nacFixture) GetWarning(string, int, string) (*nac.WarningResponse, error) { return nil, nil }

type avcanFixture struct{ resp *avcan.PointForecastResponse }

func (f avcanFixture) GetPointForecast(_, _ float64) (*avcan.PointForecastResponse, error) {
	return f.resp, nil
}

type ecccFixture struct {
	towns  *eccc.CityPageResponse
	alerts *eccc.AlertResponse
}

func (f ecccFixture) GetCityPages(_, _, _, _ float64) (*eccc.CityPageResponse, error) {
	return f.towns, nil
}

func (f ecccFixture) GetAlerts(_, _, _, _ float64) (*eccc.AlertResponse, error) { return f.alerts, nil }

type nwsAlertsFixture struct{ resp *nws.AlertsAPIResponse }

func (f nwsAlertsFixture) GetActiveAlerts(_, _ float64) (*nws.AlertsAPIResponse, error) {
	return f.resp, nil
}

type reportsFixture struct{ list []avcan.Submission }

func (f reportsFixture) GetSubmissions(_, _ string) (avcan.SubmissionList, error) {
	return avcan.SubmissionList{Items: f.list}, nil
}

// weatherService is the real weather service on the Open-Meteo and NWS snapshots.
func weatherService(t *testing.T, zone string, nwsSource *nwsFixture) weather.Service {
	t.Helper()
	cfg := &config.Config{App: config.AppConfig{ForecastDays: 16}}
	forecast := openMeteoFixture{resp: loadJSON[openmeteo.ForecastAPIResponse](t, weatherTestdata+"openmeteo_forecast_response.json")}
	return weather.NewWeatherServiceWithClock(forecast, nwsSource, fixedZone(zone), cfg, discard(), clock(usNow))
}

func newNWSFixture(t *testing.T) *nwsFixture {
	return &nwsFixture{
		point: loadJSON[nws.PointAPIResponse](t, weatherTestdata+"nws_point_response.json"),
		afd:   loadJSON[nws.AFDAPIResponse](t, weatherTestdata+"nws_afd_response.json"),
	}
}

// usSources are the real services on the Aspen (CAIC zone) snapshots.
func usSources(t *testing.T) (Sources, *nwsFixture) {
	t.Helper()
	nwsSource := newNWSFixture(t)
	w := weatherService(t, "America/Denver", nwsSource)
	nacSource := nacFixture{
		layer:    loadJSON[nac.MapLayerResponse](t, avalancheTestdata+"nac_map_layer_response.json"),
		forecast: loadJSON[nac.ForecastResponse](t, avalancheTestdata+"nac_forecast_response.json"),
	}
	av := avalanche.NewAvalancheServiceWithClock(discard(), nacSource, nacSource, nil, fixedZone("America/Denver"), clock(usNow))
	alerts := weather.NewUSAlertServiceWithProvider(
		nwsAlertsFixture{resp: loadJSON[nws.AlertsAPIResponse](t, weatherTestdata+"nws_alerts_response.json")},
		fixedZone("America/Denver"), discard(), clock(townNow))
	return Sources{Forecast: w, Discussion: w, Avalanche: av, USAlerts: alerts}, nwsSource
}

// canadaSources are the real services on the Rogers Pass snapshots.
func canadaSources(t *testing.T) (Sources, *nwsFixture) {
	t.Helper()
	nwsSource := newNWSFixture(t)
	w := weatherService(t, "America/Vancouver", nwsSource)
	zone := fixedZone("America/Vancouver")
	av := avalanche.NewAvalancheServiceWithClock(discard(),
		nacFixture{layer: &nac.MapLayerResponse{}}, nacFixture{},
		avcanFixture{resp: loadJSON[avcan.PointForecastResponse](t, avalancheTestdata+"avcan_point_response.json")},
		zone, clock(canadaNow))
	town := weather.NewTownForecastServiceWithClock(ecccFixture{
		towns:  loadJSON[eccc.CityPageResponse](t, weatherTestdata+"eccc_citypages_response.json"),
		alerts: loadJSON[eccc.AlertResponse](t, weatherTestdata+"eccc_alerts_response.json"),
	}, zone, discard(), clock(townNow))
	store := memorylog.New()
	avalanchelog.NewCollector(store, avalanchelog.CollectorOptions{Now: clock(reportsNow), Logger: discard(),
		Sources: []avalanchelog.Source{avcanlog.New(reportsFixture{list: loadSubmissions(t)}, clock(reportsNow))}}).CollectNow(t.Context())
	log := avalanchelog.NewService(store, []avalanchelog.Publisher{avcanlog.Publisher()}, avalanchelog.Options{Now: clock(reportsNow), Logger: discard()})
	reports := avalanche.NewReportsService(discard(), log, zone, clock(reportsNow))
	return Sources{Forecast: w, Discussion: w, Avalanche: av, TownForecast: town, Observations: reports}, nwsSource
}

// loadSubmissions decodes the public reports snapshot item by item and skips one that doesn't decode,
// as the Avalanche Canada client does.
func loadSubmissions(t *testing.T) []avcan.Submission {
	t.Helper()
	raw := loadJSON[struct {
		Items []json.RawMessage `json:"items"`
	}](t, avalancheTestdata+"avcan_submissions_response.json")
	out := make([]avcan.Submission, 0, len(raw.Items))
	for _, item := range raw.Items {
		var s avcan.Submission
		if err := json.Unmarshal(item, &s); err == nil {
			out = append(out, s)
		}
	}
	return out
}
