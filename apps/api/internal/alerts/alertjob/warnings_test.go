package alertjob

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"reflect"
	"testing"
	"time"

	"medi/internal/alerts/alertcheck"
	"medi/internal/providers/eccc"
	"medi/internal/providers/nws"
	"medi/internal/weather"
)

// weatherAlerts is one country's weather service.
type weatherAlerts struct {
	list []weather.WeatherAlert
	err  error
}

func (a weatherAlerts) GetAlerts(float64, float64) ([]weather.WeatherAlert, error) {
	return a.list, a.err
}

// recordedNWS and recordedECCC answer with the weather package's sample answers.
type recordedNWS struct{ t *testing.T }

func (r recordedNWS) GetActiveAlerts(float64, float64) (*nws.AlertsAPIResponse, error) {
	return sample[nws.AlertsAPIResponse](r.t, "nws_alerts_response.json"), nil
}

type recordedECCC struct {
	weather.TownForecastProvider
	t *testing.T
}

func (r recordedECCC) GetAlerts(_, _, _, _ float64) (*eccc.AlertResponse, error) {
	return sample[eccc.AlertResponse](r.t, "eccc_alerts_response.json"), nil
}

func sample[T any](t *testing.T, name string) *T {
	t.Helper()
	raw, err := os.ReadFile("../../weather/testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return &out
}

type fixedZone string

func (z fixedZone) GetTimezone(float64, float64) (string, error) { return string(z), nil }

func at(t *testing.T, s string) *time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return &v
}

// The sample answers also hold a watch, an advisory, a statement and an avalanche warning: none is told.
func TestWarnings_GivenEachCountrysAnswer_ThenItsWarningsAlone(t *testing.T) {
	now := func() time.Time { return time.Date(2026, 12, 25, 20, 0, 0, 0, time.UTC) }
	quiet := slog.New(slog.DiscardHandler)
	read := func(zone fixedZone, lat, lon float64) []alertcheck.WeatherWarning {
		got, err := warnings{us: weather.NewUSAlertServiceWithProvider(recordedNWS{t}, zone, quiet, now),
			canada: weather.NewCanadianAlertServiceWithProvider(recordedECCC{t: t}, zone, quiet, now)}.Warnings(lat, lon)
		if err != nil {
			t.Fatal(err)
		}
		for i := range got {
			for _, v := range []**time.Time{&got[i].NewAt, &got[i].EventSince, &got[i].StartsAt, &got[i].EndsAt} {
				if *v != nil {
					*v = at(t, (*v).UTC().Format(time.RFC3339))
				}
			}
		}
		return got
	}
	const oid = "urn:oid:2.49.0.1.840.0."
	if got, want := read("America/Denver", 37.9, -107.7), []alertcheck.WeatherWarning{{
		ID: oid + "storm2.001.1", Replaces: []string{oid + "storm0.001.1", oid + "storm1.001.1"}, Event: "KGJT.WS.W.0012", EventSince: at(t, "2026-12-24T20:00:00Z"), Kind: "Winter Storm Warning", Level: 3,
		Name: "Winter Storm Warning", Source: "the National Weather Service", StartsAt: at(t, "2026-12-26T00:00:00Z"), EndsAt: at(t, "2026-12-27T12:00:00Z"),
	}}; !reflect.DeepEqual(got, want) {
		t.Errorf("US: got  %+v\nwant %+v", got, want)
	}
	if got, want := read("America/Vancouver", 51.3, -117.52), []alertcheck.WeatherWarning{{
		Kind: "sfw", Level: 2, NewAt: at(t, "2026-12-25T16:00:00Z"), Name: "snowfall warning (orange)", Source: "Environment Canada",
		EndsAt: at(t, "2026-12-26T16:00:00Z"), Credit: alertcheck.Credit{Text: weather.ECCCCredit, URL: weather.ECCCLicenceURL},
	}}; !reflect.DeepEqual(got, want) {
		t.Errorf("Canada: got  %+v\nwant %+v", got, want)
	}
	if got := read("Europe/Paris", 45.9, 6.9); got != nil {
		t.Errorf("a point no service covers: %+v", got)
	}
}

func TestWarnings_GivenAnUpdateOrAFailure_ThenNotNewAndNeverAnEmptyList(t *testing.T) {
	published := time.Date(2026, 12, 25, 16, 0, 0, 0, time.UTC)
	update := weather.WeatherAlert{Type: "warning", Name: "yellow warning - snowfall", Kind: "warning - snowfall", Colour: "yellow", Status: "continued", PublishedAt: &published}
	got, err := warnings{us: weatherAlerts{err: weather.ErrNotCovered}, canada: weatherAlerts{list: []weather.WeatherAlert{update}}}.Warnings(51.3, -117.5)
	if err != nil || len(got) != 1 || got[0].NewAt != nil || got[0].Name != update.Name || got[0].Level != 1 {
		t.Errorf("an update: %+v, %v", got, err)
	}
	failed := errors.New("503")
	for name, w := range map[string]warnings{
		"US":     {us: weatherAlerts{err: failed}},
		"Canada": {us: weatherAlerts{err: weather.ErrNotCovered}, canada: weatherAlerts{err: failed}},
	} {
		if got, err := w.Warnings(51.3, -117.5); !errors.Is(err, failed) || got != nil {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
}

// Until the event's end time NWS can list a message that only cancels the warning or says it runs out. Told, it
// would read as a new warning.
func TestWarnings_GivenAMessageThatOnlyEndsTheWarning_ThenItIsLeftOut(t *testing.T) {
	sent := time.Date(2026, 12, 25, 16, 0, 0, 0, time.UTC)
	for action, want := range map[string]*alertcheck.WeatherWarning{
		"NEW": {NewAt: &sent}, "CON": {}, "CAN": nil, "EXP": nil, "UPG": nil,
	} {
		answer := &nws.AlertsAPIResponse{Features: []nws.AlertFeature{{Properties: nws.AlertProperties{
			ID: "B", Event: "Winter Storm Warning", MessageType: "Update", Sent: sent.Format(time.RFC3339), Ends: "2026-12-26T00:00:00Z",
			References: []nws.AlertReference{{Identifier: "A"}},
			Parameters: nws.AlertParameters{VTEC: []string{"/O." + action + ".KGJT.WS.W.0012.000000T0000Z-261226T0000Z/"}},
		}}}}
		us := weather.NewUSAlertServiceWithProvider(nwsAnswer{answer}, fixedZone("America/Denver"), slog.New(slog.DiscardHandler), func() time.Time { return sent })
		got, err := warnings{us: us}.Warnings(37.9, -107.7)
		if err != nil || len(got) != 0 && want == nil {
			t.Errorf("%s: %+v, %v", action, got, err)
		} else if want != nil && (len(got) != 1 || got[0].Event != "KGJT.WS.W.0012" || !reflect.DeepEqual(got[0].NewAt, want.NewAt)) {
			t.Errorf("%s: %+v", action, got)
		}
	}
}

type nwsAnswer struct{ resp *nws.AlertsAPIResponse }

func (a nwsAnswer) GetActiveAlerts(float64, float64) (*nws.AlertsAPIResponse, error) {
	return a.resp, nil
}
