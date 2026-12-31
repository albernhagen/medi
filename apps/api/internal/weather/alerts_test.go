package weather

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"medi/internal/providers/nws"
)

const redMountainLat, redMountainLon = 37.8986, -107.7123

type fakeAlertProvider struct {
	resp  *nws.AlertsAPIResponse
	err   error
	calls int
}

func (f *fakeAlertProvider) GetActiveAlerts(_, _ float64) (*nws.AlertsAPIResponse, error) {
	f.calls++
	return f.resp, f.err
}

func newUSAlerts(p AlertProvider, zone string, now *time.Time) USAlertService {
	return NewUSAlertServiceWithProvider(p, fakeTimezoneService{tz: zone}, testLogger(), func() time.Time { return *now })
}

func alertNames(alerts []WeatherAlert) []string {
	names := make([]string, len(alerts))
	for i, a := range alerts {
		names[i] = a.Name
	}
	return names
}

func TestGetAlerts_GivenAnUpdatedWarningAndOthers_ThenEachInForceComesOnce(t *testing.T) {
	now := townTestNow
	p := &fakeAlertProvider{resp: loadJSON[nws.AlertsAPIResponse](t, "testdata/nws_alerts_response.json")}
	alerts, err := newUSAlerts(p, "America/Denver", &now).GetAlerts(redMountainLat, redMountainLon)
	if err != nil {
		t.Fatal(err)
	}
	// Warnings before the watch, the most severe first. The replaced, repeated, cancelled, ended and test
	// messages and the advisory are gone.
	if got, want := alertNames(alerts), []string{"Avalanche Warning", "Winter Storm Warning", "High Wind Watch"}; !slices.Equal(got, want) {
		t.Fatalf("alerts = %q, want %q", got, want)
	}

	at := func(s string) *time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return &v
	}
	storm := alerts[1]
	for _, f := range []struct {
		name      string
		got, want *time.Time
	}{
		{"PublishedAt", storm.PublishedAt, at("2026-12-25T10:15:00-07:00")},
		{"StartsAt", storm.StartsAt, at("2026-12-25T17:00:00-07:00")},
		{"ExpiresAt", storm.ExpiresAt, at("2026-12-25T18:00:00-07:00")},
		{"EventEndsAt", storm.EventEndsAt, at("2026-12-27T05:00:00-07:00")},
	} {
		if f.got == nil || !f.got.Equal(*f.want) {
			t.Errorf("%s = %v, want %v", f.name, f.got, f.want)
		}
	}
	storm.PublishedAt, storm.StartsAt, storm.ExpiresAt, storm.EventEndsAt = nil, nil, nil, nil
	want := WeatherAlert{
		ID:       "urn:oid:2.49.0.1.840.0.storm2.001.1",
		Replaces: []string{"urn:oid:2.49.0.1.840.0.storm0.001.1", "urn:oid:2.49.0.1.840.0.storm1.001.1"},
		Event:    NWSEvent{Number: "KGJT.WS.W.0012", Since: at("2026-12-24T13:00:00-07:00")},
		Type:     "warning", Name: "Winter Storm Warning", Status: "continued", Severity: "severe",
		Text: "* WHAT...Heavy snow. Total accumulations 12 to 24 inches.\n\n* WHEN...From 5 PM this afternoon to 5 AM MST Sunday." +
			"\n\nIf you must travel, keep an extra flashlight, food, and water in your vehicle.",
		Areas:  []string{"Northwest San Juan Mountains", "Southwest San Juan Mountains"},
		Issuer: "NWS Grand Junction CO",
		URL:    "https://forecast.weather.gov/MapClick.php?lat=37.8986&lon=-107.7123",
	}
	if !reflect.DeepEqual(storm, want) {
		t.Errorf("storm = %+v\nwant    %+v", storm, want)
	}

	if av := alerts[0]; !av.Avalanche || av.EventEndsAt != nil || av.Status != "issued" || len(av.Replaces) != 0 {
		t.Errorf("avalanche warning = %+v, want it marked, with no event end", av)
	}
	if w := alerts[2]; w.Type != "watch" || w.Avalanche {
		t.Errorf("watch = %+v", w)
	}
}

func TestNWSEvent_GivenTheEventCodes_ThenTheWarningThatGoesOnFirst(t *testing.T) {
	const when = ".000000T0000Z-261227T1200Z/"
	for name, c := range map[string]struct {
		codes []string
		want  NWSEvent
	}{
		"none":                       {nil, NWSEvent{}},
		"unreadable":                 {[]string{"", "WS.W.0012", "/00000.0.ER.000000T0000Z/"}, NWSEvent{}},
		"new":                        {[]string{"/O.NEW.KGJT.WS.W.0012" + when}, NWSEvent{Number: "KGJT.WS.W.0012", New: true}},
		"extended, the same number":  {[]string{"/O.EXT.KGJT.WS.W.0012" + when}, NWSEvent{Number: "KGJT.WS.W.0012"}},
		"in place of a watch":        {[]string{"/O.UPG.KGJT.WS.A.0007" + when, "/O.NEW.KGJT.WS.W.0012" + when}, NWSEvent{Number: "KGJT.WS.W.0012", New: true}},
		"in place of a lower kind":   {[]string{"/O.CAN.KGJT.WS.W.0012" + when, "/O.NEW.KGJT.BZ.W.0002" + when}, NWSEvent{Number: "KGJT.BZ.W.0002", New: true}},
		"goes on, another cancelled": {[]string{"/O.CON.KGJT.WS.W.0012" + when, "/O.CAN.KGJT.BZ.W.0002" + when}, NWSEvent{Number: "KGJT.WS.W.0012"}},
		"only cancelled":             {[]string{"/O.CAN.KGJT.WS.W.0012" + when}, NWSEvent{Number: "KGJT.WS.W.0012", Over: true}},
		"only expired":               {[]string{"/O.EXP.KGJT.WS.W.0012" + when}, NWSEvent{Number: "KGJT.WS.W.0012", Over: true}},
		"only replaced":              {[]string{"/O.UPG.KGJT.WS.W.0012" + when}, NWSEvent{Number: "KGJT.WS.W.0012", Over: true}},
		"a watch has no use for one": {[]string{"/O.CON.KGJT.WS.A.0007" + when}, NWSEvent{}},
	} {
		if got := nwsEvent(nws.AlertProperties{Parameters: nws.AlertParameters{VTEC: c.codes}}); got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

func TestNWSEvent_GivenTheMessagesItReplaces_ThenSinceTheEarliestOfTheEvent(t *testing.T) {
	const sent, before, first = "2027-01-01T04:00:00-07:00", "2026-12-31T04:00:00-07:00", "2026-12-30T04:00:00-07:00"
	for name, c := range map[string]struct{ action, sent, want string }{
		"an update":                          {"CON", sent, first},
		"an update with no time":             {"CON", "", first},
		"a new one in place of an old watch": {"NEW", sent, sent},
	} {
		p := nws.AlertProperties{Sent: c.sent, References: []nws.AlertReference{{Sent: before}, {Sent: first}, {Sent: "?"}, {}},
			Parameters: nws.AlertParameters{VTEC: []string{"/O." + c.action + ".KGJT.WS.W.0012.000000T0000Z-270102T1200Z/"}}}
		if got := nwsEvent(p); got.Since == nil || got.Since.Format(time.RFC3339) != c.want {
			t.Errorf("%s: since %v, want %s", name, got.Since, c.want)
		}
	}
}

// The watch and the storm warning expire as messages at 18:00 but their events go on. A cached alert goes
// when its event ends, or when its message expires if it has no end.
func TestGetAlerts_GivenACachedAnswer_ThenAnAlertGoesWhenItEnds(t *testing.T) {
	end := townTestNow.Add(2 * time.Minute)
	alert := func(id, expires, ends string) nws.AlertFeature {
		return nws.AlertFeature{Properties: nws.AlertProperties{ID: id, Event: id + " Warning", Expires: expires, Ends: ends}}
	}
	soon, later := end.Format(time.RFC3339), end.Add(time.Hour).Format(time.RFC3339)
	p := &fakeAlertProvider{resp: &nws.AlertsAPIResponse{Features: []nws.AlertFeature{
		alert("A", soon, later), alert("B", later, soon), alert("C", soon, ""), alert("D", "", ""),
	}}}
	now := townTestNow
	svc := newUSAlerts(p, "America/Denver", &now)
	for _, step := range []struct {
		now  time.Time
		want []string
	}{
		{townTestNow, []string{"A Warning", "B Warning", "C Warning", "D Warning"}},
		{end, []string{"A Warning", "D Warning"}},
	} {
		now = step.now
		alerts, err := svc.GetAlerts(redMountainLat, redMountainLon)
		if err != nil || !slices.Equal(alertNames(alerts), step.want) {
			t.Errorf("at %v: alerts = %q, err %v, want %q", step.now, alertNames(alerts), err, step.want)
		}
	}
	if p.calls != 1 {
		t.Errorf("%d calls, want 1", p.calls)
	}
	now = townTestNow.Add(AlertCacheTTL)
	if _, _ = svc.GetAlerts(redMountainLat, redMountainLon); p.calls != 2 {
		t.Errorf("%d calls after the cache time, want 2", p.calls)
	}
}

func TestGetAlerts_GivenAWarningLoweredToAnAdvisory_ThenTheWarningIsGone(t *testing.T) {
	now := townTestNow
	p := &fakeAlertProvider{resp: &nws.AlertsAPIResponse{Features: []nws.AlertFeature{
		{Properties: nws.AlertProperties{ID: "1", Event: "Winter Storm Warning"}},
		{Properties: nws.AlertProperties{ID: "2", Event: "Winter Weather Advisory", MessageType: "Update", References: []nws.AlertReference{{Identifier: "1"}}}},
	}}}
	alerts, err := newUSAlerts(p, "America/Denver", &now).GetAlerts(redMountainLat, redMountainLon)
	if err != nil || alerts == nil || len(alerts) != 0 {
		t.Errorf("alerts = %+v, err %v, want an empty list", alerts, err)
	}
}

func TestGetAlerts_GivenNWSFails_ThenAnErrorNeverAnEmptyList(t *testing.T) {
	for name, p := range map[string]*fakeAlertProvider{
		"an error":  {err: errors.New("timeout")},
		"no answer": {},
	} {
		now := townTestNow
		svc := newUSAlerts(p, "America/Denver", &now)
		for range 2 {
			alerts, err := svc.GetAlerts(redMountainLat, redMountainLon)
			if err == nil || errors.Is(err, ErrNotCovered) || alerts != nil {
				t.Errorf("%s: alerts = %v, err = %v, want a failure", name, alerts, err)
			}
		}
		if p.calls != 1 {
			t.Errorf("%s: %d calls, want 1 (a failure is kept a minute)", name, p.calls)
		}
		now = now.Add(retryTTL)
		if _, _ = svc.GetAlerts(redMountainLat, redMountainLon); p.calls != 2 {
			t.Errorf("%s: %d calls after the retry time, want 2", name, p.calls)
		}
	}
}

func TestGetAlerts_GivenAPointOutsideTheUS_ThenNotCoveredAndNoCall(t *testing.T) {
	now := townTestNow
	for _, zone := range []string{"America/Vancouver", "America/Tijuana", "Etc/GMT+8", ""} {
		p := &fakeAlertProvider{resp: &nws.AlertsAPIResponse{}}
		if _, err := newUSAlerts(p, zone, &now).GetAlerts(rogersLat, rogersLon); !errors.Is(err, ErrNotCovered) || p.calls != 0 {
			t.Errorf("%q: err = %v, %d calls, want ErrNotCovered and none", zone, err, p.calls)
		}
	}
	p := &fakeAlertProvider{}
	if _, err := newUSAlerts(p, "America/Denver", &now).GetAlerts(91, 0); !errors.Is(err, ErrInvalidLatitude) || p.calls != 0 {
		t.Errorf("err = %v, %d calls, want ErrInvalidLatitude and none", err, p.calls)
	}
}

func TestWeatherAlertLevel_GivenASeverityOrColour_ThenHigherIsWorse(t *testing.T) {
	for want, alerts := range [][]WeatherAlert{{{}, {Severity: "unknown"}}, {{Severity: "minor"}, {Colour: "yellow"}},
		{{Severity: "moderate"}, {Colour: "orange"}}, {{Severity: "severe"}, {Colour: "red"}}, {{Severity: "extreme"}}} {
		for _, a := range alerts {
			if got := a.Level(); got != want {
				t.Errorf("%+v: level %d, want %d", a, got, want)
			}
		}
	}
}

// A Canadian alert fills the same fields as far as Environment Canada has them.
func TestGetTownForecast_GivenAnAlert_ThenItHasAnIDIssuerAndLink(t *testing.T) {
	now := townTestNow
	r, err := newTownService(newFakeTownProvider(t), "America/Vancouver", &now).GetTownForecast(rogersLat, rogersLon)
	if err != nil || len(r.Alerts) == 0 {
		t.Fatalf("report = %+v, err %v", r, err)
	}
	if a := r.Alerts[0]; a.ID != "alert-a-1" || a.Issuer != "Environment Canada" ||
		a.URL != "https://weather.gc.ca/en/location/index.html?coords=51.300,-117.520" || a.Severity != "" {
		t.Errorf("alert = %+v", a)
	}
}
