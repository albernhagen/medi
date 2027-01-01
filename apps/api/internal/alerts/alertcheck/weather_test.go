package alertcheck_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"medi/internal/alerts"
	"medi/internal/alerts/alertcheck"
	"medi/internal/avalanche"
	"medi/internal/weather"
)

// The snow and weather warning alerts (MEDI-589, ADR-0344).

var (
	once    = alertcheck.Report{Emails: 1, Notifications: 1}
	nothing = alertcheck.Report{}
)

// snowFrom is a snow alert by both routes from this many inches.
func snowFrom(inches int) on {
	return on{alerts.Snow: {Email: true, Phone: true, Inches: inches}}
}

// models is the range of models from lowest to highest, with the likely range in between.
func models(lowest, middle, highest float64) alertcheck.SnowRange {
	return alertcheck.SnowRange{LowIn: middle - 1, HighIn: middle + 1, LowestIn: lowest, MiddleIn: middle, HighestIn: highest}
}

func TestRun_GivenTheMiddleOfTheModelsReachesTheAmount_ThenOneSnowAlertWithTheFullRange(t *testing.T) {
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, snowFrom(6))}
	w.snow = map[string]alertcheck.SnowRange{"Alta": models(2.2, 6.0, 9.4)}
	if r := w.check(t); r != once {
		t.Fatalf("report %+v, log %s", r, w.log.String())
	}
	const want = "Snow in the next 24 hours: 2 to 9 in, most models near 6."
	if w.pushed[0].Body != want || w.pushed[0].Title != "Alta" {
		t.Errorf("notification %+v", w.pushed[0])
	}
	for _, part := range []string{w.mail[0].Body, w.mail[0].HTML} {
		if !strings.Contains(part, want) || !strings.Contains(part, "Weather data by Open-Meteo.com") || strings.Contains(part, "From ") {
			t.Errorf("email:\n%s", part)
		}
	}
	if w.reads != 0 {
		t.Errorf("%d avalanche forecasts read for an area with only the snow alert on", w.reads)
	}
}

func TestRun_GivenBothOfTwoModelsReachTheAmount_ThenTheAlertGivesOnlyTheRange(t *testing.T) {
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, snowFrom(6))}
	w.snow = map[string]alertcheck.SnowRange{"Alta": {LowestIn: 6, MiddleIn: 9, HighestIn: 12, Models: 2}}
	if r := w.check(t); r != once {
		t.Fatalf("report %+v, log %s", r, w.log.String())
	}
	const want = "Snow in the next 24 hours: 6 to 12 in."
	if w.pushed[0].Body != want || !strings.Contains(w.mail[0].Body, want) || strings.Contains(w.mail[0].Body, "most models") {
		t.Errorf("notification %q, email:\n%s", w.pushed[0].Body, w.mail[0].Body)
	}
}

func TestRun_GivenTheMiddleOfTheModelsIsUnderTheAmount_ThenNoSnowAlert(t *testing.T) {
	for name, snow := range map[string]map[string]alertcheck.SnowRange{
		"only the highest model reaches it":     {"Alta": models(1, 5.9, 14)},
		"only the higher of two models does":    {"Alta": {LowestIn: 2, MiddleIn: 7, HighestIn: 12, Models: 2}},
		"no saved forecast that is new enough":  nil,
		"the likely range's top end reaches it": {"Alta": {LowIn: 3, HighIn: 7, LowestIn: 1, MiddleIn: 5, HighestIn: 9}},
	} {
		w := newWorld()
		w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, snowFrom(6))}
		w.snow = snow
		if r := w.check(t); r != nothing || len(w.claims) != 0 {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

func TestRun_GivenASnowAlertToday_ThenAgainOnlyWhenTheMiddleGrowsByHalfOrTheNextDay(t *testing.T) {
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, snowFrom(4))}
	for _, step := range []struct {
		name   string
		now    time.Time
		middle float64
		want   alertcheck.Report
	}{
		{"first", at(6, 10), 4.2, once},
		{"the same", at(6, 40), 4.2, nothing},
		{"just under half more", at(9, 10), 6.2, nothing},
		{"exactly half more", at(10, 10), 6.3, once},
		{"half more than the first, not than the last", at(11, 10), 9.4, nothing},
		{"half more than the last", at(12, 10), 9.5, once},
		{"less again", at(13, 10), 5, nothing},
		{"back up", at(14, 10), 9.5, nothing},
		{"the next day", at(6, 10).AddDate(0, 0, 1), 5, once},
	} {
		w.now, w.snow = step.now, map[string]alertcheck.SnowRange{"Alta": models(1, step.middle, 20)}
		if r := w.check(t); r != step.want {
			t.Errorf("%s: %+v, want %+v", step.name, r, step.want)
		}
	}
}

func TestRun_GivenASnowAlertWhoseSendFails_ThenTheNextCheckSendsIt(t *testing.T) {
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, snowFrom(4))}
	w.snow = map[string]alertcheck.SnowRange{"Alta": models(4, 5, 6)}
	w.mailErr, w.pushErr = errors.New("Resend answered 500"), errors.New("no answer")
	if w.check(t); len(w.claims) != 0 {
		t.Fatalf("claims left: %v", w.claims)
	}
	w.mailErr, w.pushErr = nil, nil
	if r := w.check(t); r != once {
		t.Errorf("report %+v", r)
	}
}

// us is an NWS warning message.
func us(id, severity string, replaces ...string) weather.WeatherAlert {
	status := "issued"
	if len(replaces) > 0 {
		status = "continued"
	}
	return weather.WeatherAlert{ID: id, Replaces: replaces, Type: "warning", Name: "Winter Storm Warning", Severity: severity, Status: status,
		Issuer: "NWS Salt Lake City UT"}
}

// canada is Environment Canada's message about a snowfall warning, published at from.
func canada(status, colour string, from time.Time) weather.WeatherAlert {
	return weather.WeatherAlert{ID: "area-7", Type: "warning", Name: "snowfall warning", Event: "snowfall warning", RiskColour: colour,
		Status: status, PublishedAt: &from, Issuer: "Environment Canada"}
}

// warned runs one check for each step and says which told the person something.
type warned struct {
	name  string
	now   time.Time
	alert *weather.WeatherAlert
	want  alertcheck.Report
}

func runWarned(t *testing.T, steps []warned) *world {
	t.Helper()
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, on{alerts.WeatherWarning: both})}
	for _, step := range steps {
		w.now, w.warnings = step.now, map[float64][]weather.WeatherAlert{}
		if step.alert != nil {
			w.warnings[40.6] = []weather.WeatherAlert{*step.alert}
		}
		if r := w.check(t); r != step.want {
			t.Errorf("%s: %+v, want %+v", step.name, r, step.want)
		}
	}
	return w
}

func TestRun_GivenAUSWarning_ThenOnceUntilItsLevelRises(t *testing.T) {
	msg := func(id, severity string, replaces ...string) *weather.WeatherAlert {
		a := us(id, severity, replaces...)
		return &a
	}
	runWarned(t, []warned{
		{"new", at(9, 10), msg("A", "severe"), once},
		{"the same", at(9, 40), msg("A", "severe"), nothing},
		{"extended", at(12, 10), msg("B", "severe", "A"), nothing},
		{"extended twice overnight", at(6, 10).AddDate(0, 0, 1), msg("D", "severe", "A", "B", "C"), nothing},
		{"extended, naming only the message before", at(6, 40).AddDate(0, 0, 1), msg("E", "severe", "D"), nothing},
		{"a higher level", at(9, 10).AddDate(0, 0, 1), msg("F", "extreme", "D", "E"), once},
		{"a lower level", at(9, 40).AddDate(0, 0, 1), msg("G", "severe", "E", "F"), nothing},
		{"the higher level again", at(10, 10).AddDate(0, 0, 1), msg("H", "extreme", "E", "F", "G"), nothing},
		{"another warning of the same name", at(10, 40).AddDate(0, 0, 1), msg("Z", "severe"), once},
	})
	// An update is the first that is seen of a warning issued in quiet hours.
	runWarned(t, []warned{{"issued and updated overnight", at(6, 10), msg("B", "severe", "A"), once}})
}

func TestRun_GivenACanadianWarning_ThenOnceUntilItsLevelRises(t *testing.T) {
	msg := func(status, colour string, hour int, day int) *weather.WeatherAlert {
		a := canada(status, colour, at(hour, 0).AddDate(0, 0, day))
		return &a
	}
	next := func(day, hour int) time.Time { return at(hour, 10).AddDate(0, 0, day) }
	runWarned(t, []warned{
		{"new", at(9, 10), msg("issued", "yellow", 9, 0), once},
		{"the same", at(9, 40), msg("issued", "yellow", 9, 0), nothing},
		{"reworded", at(15, 10), msg("continued", "yellow", 15, 0), nothing},
		{"extended the next day", next(1, 6), msg("continued", "yellow", 4, 1), nothing},
		{"extended the day after", next(2, 6), msg("continued", "yellow", 4, 2), nothing},
		{"a higher level", next(2, 9), msg("continued", "orange", 9, 2), once},
		{"a lower level", next(2, 12), msg("continued", "yellow", 12, 2), nothing},
		{"a lower level the next day", next(3, 6), msg("continued", "yellow", 5, 3), nothing},
		{"ended", next(3, 9), nil, nothing},
		{"a new one the same day", next(3, 12), msg("issued", "yellow", 12, 3), once},
	})
	runWarned(t, []warned{{"issued and updated overnight", at(6, 10), msg("continued", "", 5, 0), once}})
}

func TestRun_GivenACanadianWarningWhoseSendFails_ThenAnUpdateOfItIsStillTold(t *testing.T) {
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Rogers Pass", 51.3, on{alerts.WeatherWarning: both})}
	w.warnings = map[float64][]weather.WeatherAlert{51.3: {canada("issued", "", at(8, 0))}}
	w.mailErr, w.pushErr = errors.New("Resend answered 500"), errors.New("no answer")
	if w.check(t); len(w.claims) != 0 {
		t.Fatalf("claims left: %v", w.claims)
	}
	w.mailErr, w.pushErr = nil, nil
	w.warnings[51.3][0] = canada("continued", "", at(9, 0))
	if r := w.check(t); r != once {
		t.Errorf("report %+v", r)
	}
}

func TestRun_GivenAWarning_ThenItsWordsSayWhenHowSeriousAndWhoIssuedIt(t *testing.T) {
	start, end := at(17, 0), at(5, 0).AddDate(0, 0, 2)
	storm := us("A", "severe")
	storm.StartsAt, storm.EventEndsAt = &start, &end
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, on{alerts.WeatherWarning: both, alerts.Danger: both}),
		area("Rogers Pass", 51.3, on{alerts.WeatherWarning: both})}
	w.forecasts[40.6] = rated(at(6, 0), 4, 4)
	w.warnings = map[float64][]weather.WeatherAlert{40.6: {storm}, 51.3: {canada("issued", "orange", at(8, 0))}}
	if r := w.check(t); r != (alertcheck.Report{Emails: 1, Notifications: 2}) {
		t.Fatalf("report %+v", r)
	}
	// The avalanche center is named after its own line only.
	if got, want := w.pushed[0].Body, "Avalanche danger today 4 High, tomorrow 4 High. From Colorado Avalanche Information Center. "+
		"Winter Storm Warning from Wed Dec 30, 5:00 PM MST until Fri Jan 1, 5:00 AM MST. Severity: severe. Issued by NWS Salt Lake City UT."; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got, want := w.pushed[1].Body, "Snowfall warning. Level: orange. Issued by Environment Canada."; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	for _, part := range []string{w.mail[0].Body, w.mail[0].HTML} {
		if !strings.Contains(part, "Winter Storm Warning from") || strings.Count(part, weather.ECCCCredit) != 1 || strings.Contains(part, "Open-Meteo") {
			t.Errorf("email:\n%s", part)
		}
	}
}

func TestRun_GivenMoreWarningsThanANotificationHolds_ThenTheAvalancheAlertStillGoesAndItSaysHowManyAreLeft(t *testing.T) {
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, on{alerts.Danger: both, alerts.WeatherWarning: both})}
	w.forecasts[40.6] = rated(at(6, 0), 4, 4)
	w.warnings = map[float64][]weather.WeatherAlert{}
	for i := range 40 {
		a := us(fmt.Sprint(i), "severe")
		a.Name = strings.Repeat("<", 200) + fmt.Sprint(i)
		a.Issuer = fmt.Sprintf("office %d", i)
		w.warnings[40.6] = append(w.warnings[40.6], a)
	}
	w.check(t)
	if body := w.pushed[0].Body; !strings.HasPrefix(body, "Avalanche danger") || !strings.HasSuffix(body, "more in Medi.") || len(body) > 3000 {
		t.Errorf("%d bytes: %s", len(body), body)
	}
	if strings.Contains(w.mail[0].HTML, "<<") {
		t.Error("a warning's name is not escaped in the email")
	}
}

func TestRun_GivenAWatchAnAvalancheWarningOrAnAlertThatIsOff_ThenNothing(t *testing.T) {
	watch, avalancheWarning := us("A", "severe"), us("B", "extreme")
	watch.Type, avalancheWarning.Avalanche = "watch", true
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, on{alerts.WeatherWarning: both}), area("Off", 41, on{alerts.Daily: {Email: true}})}
	w.warnings = map[float64][]weather.WeatherAlert{40.6: {watch, avalancheWarning}, 41: {us("C", "severe")}}
	w.snow = map[string]alertcheck.SnowRange{"Off": models(20, 20, 20)}
	if r := w.check(t); r != nothing {
		t.Errorf("report %+v: %+v", r, w.pushed)
	}
}

func TestRun_GivenOneSourceThatCantBeRead_ThenItIsLoggedAndTheOthersStillAlert(t *testing.T) {
	every := on{alerts.Danger: both, alerts.Snow: {Phone: true, Inches: 6}, alerts.WeatherWarning: phoneOnly}
	for name, c := range map[string]struct {
		breakIt func(w *world)
		log     string
		lacks   string
	}{
		"avalanche": {func(w *world) { w.readErr = avalanche.ErrSourceFailed }, "could not read an avalanche forecast", "Avalanche danger"},
		"snow":      {func(w *world) { w.snowErr = errors.New("firestore answered 503") }, "could not read a saved forecast", "Snow in"},
		"weather":   {func(w *world) { w.warnErr = errors.New("NWS answered 500") }, "could not read the weather warnings", "Winter Storm"},
	} {
		w := newWorld()
		w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, every)}
		w.forecasts[40.6] = rated(at(6, 0), 4, 4)
		w.snow = map[string]alertcheck.SnowRange{"Alta": models(6, 8, 9)}
		w.warnings = map[float64][]weather.WeatherAlert{40.6: {us("A", "severe")}}
		c.breakIt(w)
		if r := w.check(t); r.Failed != 1 || r.Notifications != 1 || !strings.Contains(w.log.String(), c.log) {
			t.Errorf("%s: %+v, log %s", name, r, w.log.String())
			continue
		}
		told := 0
		for _, text := range []string{"Avalanche danger", "Snow in", "Winter Storm"} {
			if strings.Contains(w.pushed[0].Body, text) {
				told++
			}
		}
		if told != 2 || strings.Contains(w.pushed[0].Body, c.lacks) {
			t.Errorf("%s: told %q", name, w.pushed[0].Body)
		}
	}
}

func TestRun_GivenQuietHours_ThenNoSnowOrWeatherAlertUntilSix(t *testing.T) {
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, on{alerts.Snow: {Email: true, Inches: 6}, alerts.WeatherWarning: {Email: true}})}
	w.snow = map[string]alertcheck.SnowRange{"Alta": models(6, 8, 9)}
	w.warnings = map[float64][]weather.WeatherAlert{40.6: {us("A", "severe")}}
	w.now = at(5, 59)
	if r := w.check(t); r != nothing || w.snowReads != 0 {
		t.Errorf("at 05:59: %+v", r)
	}
	w.now = at(6, 0)
	if r := w.check(t); r != (alertcheck.Report{Emails: 1}) {
		t.Errorf("at 06:00: %+v", r)
	}
}
