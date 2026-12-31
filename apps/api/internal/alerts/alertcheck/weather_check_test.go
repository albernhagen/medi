package alertcheck_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"medi/internal/alerts"
	"medi/internal/alerts/alertcheck"
	"medi/internal/avalanche"
	"medi/internal/push"
)

const (
	snowCredit = "Weather data by Open-Meteo.com, CC BY 4.0"
	nwsName    = "the National Weather Service"
)

var (
	once = alertcheck.Report{Emails: 1, Notifications: 1}
	none = alertcheck.Report{}
)

// forecastSnow is 8 models from low to high around the middle.
func forecastSnow(low, middle, high float64) map[string]alertcheck.SnowRange {
	return map[string]alertcheck.SnowRange{"Alta": {LowIn: middle - 1, HighIn: middle + 1, LowestIn: low, MiddleIn: middle, HighestIn: high, Models: 8}}
}

// snowWorld has one area that asks for 6 inches by both routes.
func snowWorld() *world {
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, on{alerts.Snow: {Email: true, Phone: true, Inches: 6}})}
	return w
}

func TestRun_GivenTheMiddleModelReachesTheAmount_ThenOneAlertWithTheFullRange(t *testing.T) {
	w := snowWorld()
	w.snow = forecastSnow(2, 6, 9)
	if r := w.check(t); r != once {
		t.Fatalf("report %+v, log %s", r, w.log.String())
	}
	const want = "Snow in the next 24 hours: 2 to 9 in, most models near 6."
	if m := w.pushed[0]; m.Title != "Alta" || m.Body != want || m.Urgency != push.UrgencyHigh {
		t.Errorf("notification %+v", m)
	}
	for _, part := range []string{w.mail[0].Body, w.mail[0].HTML} {
		if !strings.Contains(part, want) || strings.Count(part, snowCredit) != 1 || !strings.Contains(part, "https://open-meteo.com/") || strings.Contains(part, "From ") {
			t.Errorf("email:\n%s", part)
		}
	}
	if w.reads != 0 {
		t.Error("an avalanche forecast was read for a snow alert")
	}
}

func TestRun_GivenSnowToldToday_ThenAgainOnlyOnceItHasGrownByHalf(t *testing.T) {
	w := snowWorld()
	for _, step := range []struct {
		name   string
		now    time.Time
		middle float64
		want   alertcheck.Report
	}{
		{"under the amount", at(7, 0), 5.9, none},
		{"quiet hours", at(5, 0), 7, none},
		{"reached", at(8, 0), 6.4, once},
		{"the same", at(9, 0), 6.4, none},
		{"a little more", at(10, 0), 9.5, none},
		{"half again", at(11, 0), 9.6, once},
		{"half again of the first only", at(12, 0), 14, none},
		{"half again once more", at(13, 0), 14.4, once},
		{"less", at(14, 0), 7, none},
		{"the next day", at(8, 0).AddDate(0, 0, 1), 7, once},
	} {
		w.now, w.snow = step.now, forecastSnow(1, step.middle, 30)
		if r := w.check(t); r != step.want {
			t.Errorf("%s: %+v, want %+v", step.name, r, step.want)
		}
	}
}

func TestRun_GivenASnowAlertThatFails_ThenTheNextCheckSendsIt(t *testing.T) {
	w := snowWorld()
	w.snow = forecastSnow(2, 6, 9)
	w.mailErr, w.pushErr = errors.New("Resend answered 500"), push.ErrSendFailed
	if w.check(t); len(w.claims) != 0 {
		t.Fatalf("claims left: %v", w.claims)
	}
	w.mailErr, w.pushErr = nil, nil
	if r := w.check(t); r != once {
		t.Errorf("report %+v", r)
	}
}

func TestRun_GivenOneSourceFails_ThenItsAlertsAreLoggedAndTheOthersGo(t *testing.T) {
	setup := func() *world {
		w := newWorld()
		w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, on{alerts.Danger: both, alerts.WeatherWarning: both, alerts.Snow: {Email: true, Phone: true, Inches: 6}})}
		w.forecasts[40.6] = rated(at(6, 0), 4, 4)
		w.snow = forecastSnow(2, 6, 9)
		w.warnings[40.6] = []alertcheck.WeatherWarning{usWarning("A", 3)}
		return w
	}
	const danger, snow, warning = "Avalanche danger", "Snow in the next", "Weather warning"
	for name, c := range map[string]struct {
		fail    func(*world)
		log     string
		missing string
		failed  int
	}{
		"nothing":     {func(*world) {}, "", "", 0},
		"avalanche":   {func(w *world) { w.readErr = avalanche.ErrSourceFailed }, "could not read an avalanche forecast", danger, 1},
		"no zone":     {func(w *world) { w.readErr = avalanche.ErrNoZone }, "", danger, 0},
		"snow":        {func(w *world) { w.snowErr = errors.New("firestore answered 503") }, "could not read an area's saved forecast", snow, 1},
		"none recent": {func(w *world) { w.snow = nil }, "", snow, 0},
		"warnings":    {func(w *world) { w.warnErr, w.warnings = errors.New("NWS answered 503"), nil }, "could not read the weather warnings", warning, 1},
	} {
		w := setup()
		c.fail(w)
		if r := w.check(t); r != (alertcheck.Report{Emails: 1, Notifications: 1, Failed: c.failed}) || !strings.Contains(w.log.String(), c.log) {
			t.Errorf("%s: %+v, log %s", name, r, w.log.String())
			continue
		}
		for _, text := range []string{danger, snow, warning} {
			for _, told := range []string{w.pushed[0].Body, w.mail[0].Body, w.mail[0].HTML} {
				if strings.Contains(told, text) == (text == c.missing) {
					t.Errorf("%s: %q in the message is wrong:\n%s", name, text, told)
				}
			}
		}
		// The center is named for its own words only.
		if from := strings.Contains(w.pushed[0].Body, "From Colorado Avalanche Information Center."); from == (c.missing == danger) {
			t.Errorf("%s: %s", name, w.pushed[0].Body)
		}
	}
}

func TestRun_GivenTwoPeopleAtOnePoint_ThenItsSourcesAreReadOnce(t *testing.T) {
	w := snowWorld()
	w.invited = []string{friend, "other@example.com"}
	w.accounts["other@example.com"] = []string{"uid-2"}
	w.areas["uid-1"][0].Choices[alerts.WeatherWarning] = both
	w.areas["uid-2"] = w.areas["uid-1"]
	w.snow = forecastSnow(2, 6, 9)
	if r := w.check(t); r != (alertcheck.Report{Emails: 2, Notifications: 2}) || w.snowReads != 1 || w.warnReads != 1 {
		t.Errorf("%+v, %d snow reads, %d warning reads", r, w.snowReads, w.warnReads)
	}
}

func TestRun_GivenAWeatherServiceThatHangs_ThenItIsNotAskedAgainAndAvalancheAlertsGo(t *testing.T) {
	w := newWorld()
	for i, name := range []string{"Alta", "Brighton", "Snowbird"} {
		lat := 40 + float64(i)
		w.areas["uid-1"] = append(w.areas["uid-1"], area(name, lat, on{alerts.Danger: both, alerts.WeatherWarning: both}))
		w.forecasts[lat] = rated(at(6, 0), 4, 4)
	}
	w.warnErr, w.warnTakes = errors.New("timeout"), 30*time.Second
	if r := w.check(t); r != (alertcheck.Report{Emails: 1, Notifications: 3, Failed: 3}) || w.warnReads != 1 {
		t.Errorf("%+v after %d reads", r, w.warnReads)
	}
	if !strings.Contains(w.log.String(), "took too long") {
		t.Errorf("log %s", w.log.String())
	}
}

func TestRun_GivenManyPointsAndASlowButHealthyService_ThenEveryAreaGetsItsWarning(t *testing.T) {
	w := newWorld()
	const points = 100
	for i := range points {
		lat := 30 + float64(i)/10
		w.areas["uid-1"] = append(w.areas["uid-1"], area(fmt.Sprintf("Area %d", i), lat, on{alerts.WeatherWarning: phoneOnly}))
		w.warnings[lat] = []alertcheck.WeatherWarning{usWarning("A", 3)}
	}
	w.warnTakes = 450 * time.Millisecond // 45 seconds in all
	if r := w.check(t); r != (alertcheck.Report{Notifications: points}) {
		t.Errorf("%+v after %d reads", r, w.warnReads)
	}
}

func TestRun_GivenAWeatherServiceThatAnswersVerySlowly_ThenItIsNotAskedForLong(t *testing.T) {
	w := newWorld()
	for i := range 10 {
		w.areas["uid-1"] = append(w.areas["uid-1"], area(fmt.Sprintf("Area %d", i), 30+float64(i), on{alerts.WeatherWarning: phoneOnly}))
	}
	w.warnTakes = 10 * time.Second
	if r := w.check(t); r != (alertcheck.Report{Failed: 8}) || w.warnReads != 2 {
		t.Errorf("%+v after %d reads", r, w.warnReads)
	}
}

// usWarning is an NWS message at a level, replacing the earlier ones.
func usWarning(id string, level int, replaces ...string) alertcheck.WeatherWarning {
	return alertcheck.WeatherWarning{ID: id, Replaces: replaces, Kind: "Winter Storm Warning", Name: "Winter Storm Warning", Level: level, Source: nwsName}
}

// canadian is one of Environment Canada's, which have no link to each other.
func canadian(kind string, level int, newAt *time.Time) alertcheck.WeatherWarning {
	return alertcheck.WeatherWarning{Kind: kind, Name: kind + " warning", Level: level, NewAt: newAt, Source: "Environment Canada"}
}

type warningStep struct {
	name string
	now  time.Time
	list []alertcheck.WeatherWarning
	want alertcheck.Report
}

func checkWarnings(t *testing.T, steps []warningStep) {
	t.Helper()
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, on{alerts.WeatherWarning: both})}
	for _, step := range steps {
		w.now, w.warnings[40.6] = step.now, step.list
		if r := w.check(t); r != step.want {
			t.Errorf("%s: %+v, want %+v", step.name, r, step.want)
		}
	}
}

func TestRun_GivenANationalWeatherServiceWarning_ThenOnceUntilItIsWorse(t *testing.T) {
	one := func(w alertcheck.WeatherWarning) []alertcheck.WeatherWarning { return []alertcheck.WeatherWarning{w} }
	blizzard := usWarning("G", 3, "F")
	blizzard.Kind, blizzard.Name = "Blizzard Warning", "Blizzard Warning"
	next := func(day, hour int) time.Time { return at(hour, 0).AddDate(0, 0, day) }
	checkWarnings(t, []warningStep{
		{"quiet hours", at(5, 0), one(usWarning("A", 2)), none},
		{"new", at(6, 0), one(usWarning("A", 2)), once},
		{"the same", at(7, 0), one(usWarning("A", 2)), none},
		{"extended", at(8, 0), one(usWarning("B", 2, "A")), none},
		{"extended again, naming only the last", at(9, 0), one(usWarning("C", 2, "B")), none},
		{"days later, naming a message never seen first", next(3, 9), one(usWarning("E", 2, "D", "C")), none},
		{"worse", next(3, 10), one(usWarning("F", 3, "E", "D")), once},
		{"lowered", next(3, 11), one(usWarning("F2", 2, "F", "E")), none},
		{"another kind in its place", next(3, 12), one(blizzard), once},
		{"a second storm", next(3, 13), []alertcheck.WeatherWarning{blizzard, usWarning("X", 3)}, once},
	})
}

// Between two mornings' checks a warning can be replaced more than once, and the message told may no longer be
// among those the newest one names.
func TestRun_GivenANumberedEventWhoseMessagesAreNoLongerLinked_ThenOnceUntilItIsWorse(t *testing.T) {
	event := func(number, id string, level int, replaces ...string) []alertcheck.WeatherWarning {
		w := usWarning(id, level, replaces...)
		w.Event = number
		return []alertcheck.WeatherWarning{w}
	}
	const storm, next = "KGJT.WS.W.0012", "KGJT.WS.W.0013"
	morning := func(day int) time.Time { return at(7, 0).AddDate(0, 0, day) }
	checkWarnings(t, []warningStep{
		{"new", morning(0), event(storm, "A", 2), once},
		{"extended twice since, naming only the unseen message", morning(1), event(storm, "C", 2, "B"), none},
		{"in the new year", morning(2), event(storm, "E", 2, "D"), none},
		{"worse", morning(3), event(storm, "G", 3, "F"), once},
		{"lowered", morning(4), event(storm, "I", 2, "H"), none},
		{"a second storm", morning(5), event(next, "J", 2), once},
		{"the same number a year later", morning(5).AddDate(1, 0, 0), event(next, "K", 2), once},
	})
}

// The numbers start again each year, so January's first blizzard warning can have the number of December's.
func TestRun_GivenLastYearsEventNumberAgain_ThenTheNewWarningIsTold(t *testing.T) {
	morning := func(day int) time.Time { return at(7, 0).AddDate(0, 0, day) } // 0 is 30 December
	event := func(since time.Time, isNew bool) []alertcheck.WeatherWarning {
		w := usWarning(since.Format(time.RFC3339), 3)
		w.Event, w.EventSince = "KGJT.BZ.W.0001", &since
		if isNew {
			w.NewAt = &since
		}
		return []alertcheck.WeatherWarning{w}
	}
	december, january := morning(-2).Add(-time.Hour), morning(10).Add(-time.Hour)
	checkWarnings(t, []warningStep{
		{"28 December", morning(-2), event(december, true), once},
		{"9 January, new", morning(10), event(january, true), once},
		{"the same", morning(10).Add(time.Hour), event(january, true), none},
		{"updated", morning(11), event(january, false), none},
		{"updated after days without a check", morning(20), event(morning(18), false), none},
	})
	checkWarnings(t, []warningStep{
		{"28 December", morning(-2), event(december, true), once},
		{"9 January, first seen as an update", morning(10), event(january, false), once},
	})
	newYear := morning(2).Add(-time.Hour) // 1 January
	checkWarnings(t, []warningStep{
		{"30 December", morning(0), event(december, false), once},
		{"31 December", morning(1), event(december, false), none},
		{"1 January, the start no longer known", morning(2), event(newYear, false), none},
		{"2 January, the same", morning(3), event(newYear, false), none},
		{"3 January, this year's first", morning(4), event(morning(4), true), once},
	})
	checkWarnings(t, []warningStep{
		{"30 December", morning(0), event(december, true), once},
		{"1 January, after a day without a check", morning(2), event(december, false), none},
	})
}

func TestRun_GivenAnEnvironmentCanadaWarning_ThenOnceUntilItIsWorseOrNew(t *testing.T) {
	first, second, third := at(6, 30), at(8, 0).AddDate(0, 0, 3), at(8, 0).AddDate(0, 0, 4)
	one := func(level int, newAt *time.Time) []alertcheck.WeatherWarning {
		return []alertcheck.WeatherWarning{canadian("snowfall", level, newAt)}
	}
	next := func(day, hour int) time.Time { return at(hour, 0).AddDate(0, 0, day) }
	checkWarnings(t, []warningStep{
		{"new", at(7, 0), one(1, &first), once},
		{"the same", at(8, 0), one(1, &first), none},
		{"extended", at(9, 0), one(1, nil), none},
		{"holds the next day", next(1, 9), one(1, nil), none},
		{"and the day after", next(2, 9), one(1, nil), none},
		{"worse", next(2, 10), one(2, nil), once},
		{"lowered", next(2, 11), one(1, nil), none},
		{"a second storm", next(3, 9), one(2, &second), once},
		{"another kind", next(3, 10), []alertcheck.WeatherWarning{canadian("snowfall", 2, nil), canadian("wind", 1, nil)}, once},
		{"a third storm, at a lower colour", next(4, 9), one(1, &third), once},
		{"the same, still marked new", next(4, 10), one(1, &third), none},
		{"extended", next(5, 9), one(1, nil), none},
		{"first seen as an update, days later", next(9, 9), one(1, nil), once},
	})
}

func TestRun_GivenAWeatherWarning_ThenItsNameTimesAndSourceButNotItsText(t *testing.T) {
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, on{alerts.WeatherWarning: both})}
	from, until := at(17, 0), at(5, 0).AddDate(0, 0, 2)
	warning := usWarning("A", 3)
	warning.StartsAt, warning.EndsAt, warning.Name = &from, &until, "Winter Storm\n<b>Warning</b>"
	ca := canadian("snowfall", 2, nil)
	ca.Credit = alertcheck.Credit{Text: "Data Source: Environment and Climate Change Canada", URL: "https://eccc.example/licence"}
	w.warnings[40.6] = []alertcheck.WeatherWarning{warning, ca}
	w.check(t)
	want := "Weather warning: Winter Storm<b>Warning</b>, from Wed Dec 30, 5:00 PM MST until Fri Jan 1, 5:00 AM MST. From the National Weather Service." +
		" Weather warning: snowfall warning. From Environment Canada."
	if w.pushed[0].Body != want {
		t.Errorf("got  %s\nwant %s", w.pushed[0].Body, want)
	}
	if m := w.mail[0]; strings.Contains(m.HTML, "<b>") || !strings.Contains(m.HTML, `href="https://eccc.example/licence"`) || !strings.Contains(m.Body, ca.Credit.Text) {
		t.Errorf("email:\n%s", m.HTML)
	}
}

func TestRun_GivenMoreWarningsThanFit_ThenTheNotificationSaysHowManyAreLeft(t *testing.T) {
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, on{alerts.WeatherWarning: phoneOnly})}
	for i := range 60 {
		w.warnings[40.6] = append(w.warnings[40.6], canadian(strings.Repeat("x", i+1), 1, nil))
	}
	w.check(t)
	if len(w.pushed) != 1 || !strings.HasSuffix(w.pushed[0].Body, " more in Medi.") || len(w.pushed[0].Body) > 3050 {
		t.Errorf("%d notifications: %+v", len(w.pushed), w.pushed)
	}
}

func TestDueSnow_GivenTheModels_ThenOnlyTheMiddleCounts(t *testing.T) {
	zone := at(9, 0).Location()
	choices := area("Alta", 40.6, on{alerts.Snow: {Phone: true, Inches: 6}}).Choices
	for name, c := range map[string]struct {
		snow *alertcheck.SnowRange
		want []string
	}{
		"no recent forecast":                {nil, nil},
		"only the highest model reaches it": {&alertcheck.SnowRange{HighIn: 8, MiddleIn: 3, HighestIn: 20, Models: 8}, nil},
		"just under":                        {&alertcheck.SnowRange{MiddleIn: 5.94, HighestIn: 9, Models: 8}, nil},
		"to the tenth":                      {&alertcheck.SnowRange{LowestIn: 0.2, MiddleIn: 5.96, HighestIn: 9, Models: 3}, []string{"Snow in the next 24 hours: 0 to 9 in, most models near 6."}},
		"models agree":                      {&alertcheck.SnowRange{LowestIn: 7.8, MiddleIn: 8, HighestIn: 8.2, Models: 8}, []string{"Snow in the next 24 hours: 8 in, most models near 8."}},
		"two models have no middle":         {&alertcheck.SnowRange{LowestIn: 1, MiddleIn: 10.5, HighestIn: 20, Models: 2}, nil},
	} {
		var got []string
		for _, e := range alertcheck.DueSnow(choices, c.snow, at(9, 0), zone) {
			got = append(got, e.Text)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	off := area("Alta", 40.6, nil).Choices
	if got := alertcheck.DueSnow(off, &alertcheck.SnowRange{MiddleIn: 20, Models: 8}, at(9, 0), zone); got != nil {
		t.Errorf("with the alert off: %+v", got)
	}
}
