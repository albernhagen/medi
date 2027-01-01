package digest

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// The email in the reader's own units (MEDI-900). Every other test in the package covers inches.

var metric = units{metric: true}

func composeMetric(t *testing.T, list ...AreaForecast) Message {
	t.Helper()
	msg, err := writeEmail("andy@example.com", list, sentAt, denver, false, metric)
	if err != nil {
		t.Fatal(err)
	}
	return msg
}

// metricAreas is threeAreas and a quiet one, with the good-snow sentence's numbers and no AI summary, which
// keeps its own wording.
func metricAreas() []AreaForecast {
	list := append(threeAreas(), AreaForecast{alta, quietForecast()})
	list[1].Forecast.Outlook.GoodSnowIn, list[1].Forecast.Outlook.GoodSnowDay = 6.2, "Friday"
	for i := range list {
		list[i].Forecast.Summary = ""
	}
	return list
}

// inInches is anything an inches email writes its snow or wind with.
var inInches = regexp.MustCompile(`″|(?i)\binch|\bmph\b|\d"`)

func TestComposeGivenMetricThenBothPartsWriteCentimetresAndKilometresAnHour(t *testing.T) {
	msg := composeMetric(t, metricAreas()...)
	want := [][]string{
		{"Red Mountain Pass Today 2 Moderate Tomorrow 3 Considerable", "0.9 cm 0–2 cm", "14 cm 10–21 cm", "30 cm 15–46 cm", "46 cm",
			"23 km/h, gusts 51 W at 2 PM Good snow: 16 cm of dry snow by Friday, light wind"},
		{"Vail Pass Today – Tomorrow –", "–", "–", "–", "–", "–"},
		{"Wolf Creek Pass Today 4 High Tomorrow – Warning", "0.9 cm 0–2 cm", "14 cm 10–21 cm", "51 cm 25–76 cm", "76 cm",
			"23 km/h, gusts 51 W at 2 PM Rain possible Thu afternoon"},
	}
	for i, row := range tableRows(t, msg.HTML)[2:] {
		if !slices.Equal(row, want[i]) {
			t.Errorf("row %d: %q, want %q", i, row, want[i])
		}
	}
	inOrder(t, "text", msg.Body, "7 days 30 cm (likely 15–46 cm), 14 days 46 cm. Wind 23 km/h, gusts 51 W at 2 PM. Good snow: 16 cm of dry snow by Friday, light wind.\n",
		"Snow 24 h 0.9 cm (likely 0–2 cm), 3 days 14 cm (likely 10–21 cm), 7 days 51 cm (likely 25–76 cm), 14 days 76 cm. Wind 23 km/h, gusts 51 W at 2 PM. Warning.")
	html, _ := visibleText(t, msg.HTML)
	for name, part := range map[string]string{"text": msg.Body, "html": html} {
		inOrder(t, name, part, overviewTitle, "Snow in centimetres for the next 24 hours, 3 days, 7 days and 14 days",
			"Today: no snow, gusts 29 to 50 km/h from SW", "Mon Dec 28: 5–23 cm of snow (Light), gusts 57 to 84 km/h from W", "Tue Dec 29: 1–3 cm of snow",
			"Quiet today: Alta.", "under 2.5 cm of snow in the next 3 days.")
	}
	// Screen readers hear the unit in words.
	for _, want := range []string{`aria-label="14 centimetres">14 cm</b>`, `aria-label="likely 10 to 21 centimetres" style="display:none">10–21 cm</span>`} {
		if !strings.Contains(msg.HTML, want) {
			t.Errorf("the overview table has no %q", want)
		}
	}
	for name, part := range map[string]string{"text": msg.Body, "html": html, "labels": strings.Join(regexp.MustCompile(`aria-label="[^"]*`).FindAllString(msg.HTML, -1), "\n")} {
		if got := inInches.FindAllString(strings.ReplaceAll(part, `aria-label="`, ""), -1); got != nil {
			t.Errorf("%s has inches or mph: %q\n%s", name, got, part)
		}
	}
}

// The same line decides in both units: under 1 inch at the highest model, which the metric email writes as 2.5 cm.
func TestComposeGivenSnowAroundTheQuietLineThenBothUnitsAgree(t *testing.T) {
	for highest, quiet := range map[float64]bool{0.99: true, 1: false} {
		for name, u := range map[string]units{"inches": {}, "metric": metric} {
			fc := quietForecast()
			fc.Outlook.Snow3d = snowSpan(0.4, 0.2, 0.6, highest)
			msg, err := writeEmail("andy@example.com", []AreaForecast{{alta, fc}}, sentAt, denver, false, u)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(msg.Body, "Quiet today: Alta."); got != quiet {
				t.Errorf("%s, highest model %v inches: quiet is %v, want %v", name, highest, got, quiet)
			}
		}
	}
}

func TestMetricSnowAndWind(t *testing.T) {
	for _, c := range []struct {
		avg, low, high float64
		want           snowView
	}{
		// 0.019 inches is under half a millimetre. 0.37 inches is 0.94 cm and 0.38 is 0.97, which rounds to 1.
		{0, 0, 0.019, snowView{"0 cm", "0 cm"}}, {0.37, 0.02, 0.38, snowView{"0.9 cm", "0.1–1 cm"}}, {0.4, 0.4, 0.4, snowView{"1 cm", "1 cm"}},
		{5.5, 2.04, 8.96, snowView{"14 cm", "5–23 cm"}}, {50, 0.2, 104.4, snowView{"127 cm", "0.5–265 cm"}},
	} {
		if got := snowCell(snowSpan(c.avg, c.low, c.high, 200), metric); got != c.want {
			t.Errorf("snowCell(%v, %v, %v) = %q, want %q", c.avg, c.low, c.high, got, c.want)
		}
	}
	day := func(low, high, gustLow, gustHigh float64) string {
		return weatherLine(WeatherDay{Today: true, SnowLowIn: f(low), SnowHighIn: f(high), GustLowMph: f(gustLow), GustHighMph: f(gustHigh)}, time.UTC, metric)
	}
	for got, want := range map[string]string{
		day(0, 0.049, 10, 10):   "Today: no snow, gusts 16 km/h", // "no snow" below the same amount as in inches
		day(0, 0.05, 0, 20):     "Today: 0–0.1 cm of snow, gusts 0 to 32 km/h",
		day(0.7, 7.9, 20.4, 35): "Today: 2–20 cm of snow, gusts 33 to 56 km/h",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	for in, want := range map[string]string{"5–23 cm": "5 to 23 centimetres", "1 cm": "1 centimetre", "0.1 cm": "0.1 centimetres"} {
		if got := spokenSnow(in); got != want {
			t.Errorf("spokenSnow(%q) = %q, want %q", in, got, want)
		}
	}
}

// fakeUnits answers by the first user ID, and keeps what it was asked.
type fakeUnits struct {
	metric map[string]bool
	errs   map[string]error
	ids    [][]string
	areas  [][]Area
}

func (u *fakeUnits) Metric(_ context.Context, ids []string, list []Area) (bool, error) {
	u.ids, u.areas = append(u.ids, ids), append(u.areas, list)
	return u.metric[ids[0]], u.errs[ids[0]]
}

// unitsRun sends to a@, b@ and c@example.com, who share Berthoud Pass, at 07:30.
func unitsRun(t *testing.T, u *fakeUnits) (map[string]Message, string) {
	t.Helper()
	fc := redMountainForecast()
	fc.Summary, fc.Outlook = "", outlook(12)
	mailer := &fakeMailer{}
	s, logs := newTestServiceWith(fakeInvites{emails: []string{"a@example.com", "b@example.com", "c@example.com"}},
		fakeAccounts{ids: map[string][]string{"a@example.com": {"uid-a", "uid-a2"}, "b@example.com": {"uid-b"}, "c@example.com": {"uid-c"}}},
		fakeAreas{byUser: map[string][]Area{"uid-a": {off(alta), berthoud}, "uid-b": {berthoud}, "uid-c": {berthoud}}},
		mailer, newSentLog(), Options{Now: denverAt(7, 30), Units: u})
	s.cond = fakeConditions{byName: map[string]Forecast{"Berthoud Pass": fc}}
	report, err := s.Run(context.Background())
	if err != nil || report.Sent != 3 || report.Failed != 0 {
		t.Fatalf("report %+v, %v; want 3 sent", report, err)
	}
	got := map[string]Message{}
	for _, m := range mailer.sent {
		got[m.To] = m
	}
	return got, logs.String()
}

func TestRunGivenAMetricAndAnInchesPersonWithOneArea_ThenEachGetsTheirOwnUnits(t *testing.T) {
	u := &fakeUnits{metric: map[string]bool{"uid-a": true, "uid-c": true}}
	got, _ := unitsRun(t, u)
	for to, want := range map[string][2]string{"a@example.com": {"5–23 cm of snow", "57 to 84 km/h"}, "b@example.com": {"2.0–9.0″ of snow", "35 to 52 mph"}, "c@example.com": {"5–23 cm of snow", "57 to 84 km/h"}} {
		for _, s := range want {
			if !strings.Contains(got[to].HTML, s) || !strings.Contains(got[to].Body, straightQuote(s)) {
				t.Errorf("%s: a part lacks %q:\n%s", to, s, got[to].Body)
			}
		}
		if both := got[to].HTML + got[to].Body; strings.Contains(both, " km/h") == strings.Contains(both, " mph") {
			t.Errorf("%s: the email mixes units", to)
		}
	}
	// Asked once for each email, with every account in order and only the areas in the email.
	if len(u.ids) != 3 || !slices.Equal(u.ids[0], []string{"uid-a", "uid-a2"}) || len(u.areas[0]) != 1 || u.areas[0][0].Name != "Berthoud Pass" {
		t.Errorf("asked for %q with %+v", u.ids, u.areas)
	}
}

func TestRunGivenUnitsThatCannotBeRead_ThenTheEmailGoesInInchesAndItIsLogged(t *testing.T) {
	// The port may answer true beside its error: the error wins.
	got, logs := unitsRun(t, &fakeUnits{metric: map[string]bool{"uid-a": true, "uid-c": true}, errs: map[string]error{"uid-a": errors.New("firestore answered 503")}})
	if a := got["a@example.com"]; inInches.FindString(a.HTML) == "" || strings.Contains(a.HTML+a.Body, " km/h") || !strings.Contains(a.Body, `2.0–9.0" of snow`) {
		t.Errorf("want the email in inches:\n%s", a.Body)
	}
	if !strings.Contains(got["c@example.com"].Body, "km/h") {
		t.Error("one person's failure changed another's units")
	}
	if !strings.Contains(logs, "could not read the units") || !strings.Contains(logs, "503") || !strings.Contains(logs, RecipientID("a@example.com")) || strings.Contains(logs, "@example.com") {
		t.Errorf("want the failure with the hashed recipient and no email address:\n%s", logs)
	}
}
