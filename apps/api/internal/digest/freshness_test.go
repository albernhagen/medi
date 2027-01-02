package digest

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"
)

const (
	stillInForce = "Yesterday's avalanche forecast, still in force."
	denverZone   = "America/Denver"
)

// at is a moment in December 2026 in Denver.
func at(day, hour, minute int) time.Time {
	return time.Date(2026, 12, day, hour, minute, 0, 0, denver)
}

// The cases for which day a forecast is for are also in the area page's test ("forecastDay" in
// apps/web/app/forecast/avalanche-forecast.test.ts), so the two can't disagree.
func TestAvalancheFreshnessSaysWhichDayTheForecastIsForAndWhenItWasIssued(t *testing.T) {
	for name, c := range map[string]struct {
		published, expires, now time.Time
		zone, want              string
	}{
		"issued yesterday afternoon": {at(26, 16, 30), at(27, 16, 30), at(27, 5, 30), denverZone,
			"Avalanche forecast for today, issued yesterday 4:30 PM."},
		"issued this morning": {at(27, 6, 55), at(28, 6, 55), at(27, 7, 15), denverZone,
			"Avalanche forecast for today, issued today 6:55 AM."},
		"the area's zone, an hour behind Denver": {at(26, 17, 0), at(27, 17, 0), at(27, 5, 30), "America/Los_Angeles",
			"Avalanche forecast for today, issued yesterday 4:00 PM."},
		"a forecast for several days": {at(24, 16, 0), at(29, 16, 0), at(27, 5, 30), denverZone,
			"Avalanche forecast for today, issued Thu, Dec 24, 4:00 PM."},
		"this morning's, over before noon": {at(27, 5, 0), at(27, 11, 0), at(27, 5, 30), denverZone,
			"Avalanche forecast for today, issued today 5:00 AM."},
		"yesterday morning's, still in force":               {at(26, 7, 0), at(27, 7, 0), at(27, 5, 30), denverZone, stillInForce},
		"a day and a half, from the afternoon two days ago": {at(25, 12, 1), at(27, 7, 0), at(27, 5, 30), denverZone, stillInForce},
		"for two days, from noon two days ago": {at(25, 12, 0), at(27, 7, 0), at(27, 5, 30), denverZone,
			"Avalanche forecast still in force, issued Fri, Dec 25, 12:00 PM."},
		"for several days, ending this morning": {at(24, 16, 0), at(27, 7, 0), at(27, 5, 30), denverZone,
			"Avalanche forecast still in force, issued Thu, Dec 24, 4:00 PM."},
		"for several days, ending just after noon": {at(24, 16, 0), at(27, 12, 1), at(27, 5, 30), denverZone,
			"Avalanche forecast for today, issued Thu, Dec 24, 4:00 PM."},
		"no noon, from the evening before, mostly today": {at(26, 20, 0), at(27, 8, 0), at(27, 5, 30), denverZone,
			"Avalanche forecast for today, issued yesterday 8:00 PM."},
		"no noon, mostly yesterday": {at(26, 13, 0), at(27, 7, 0), at(27, 5, 30), denverZone, stillInForce},
		"no noon, issued today at 1 PM until dawn": {at(27, 13, 0), at(28, 7, 0), at(27, 14, 0), denverZone,
			"Avalanche forecast for today, issued today 1:00 PM."},
		"over after Denver's noon but before the area's": {at(26, 7, 0), at(27, 12, 30), at(27, 5, 30), "America/Los_Angeles", stillInForce},
		"tomorrow's, in a run after it came out": {at(27, 16, 30), at(28, 16, 30), at(27, 17, 0), denverZone,
			"Avalanche forecast for tomorrow, issued today 4:30 PM."},
		"an unknown zone": {at(27, 6, 55), at(28, 6, 55), at(27, 7, 15), "Mars/Olympus",
			"Avalanche forecast for today, issued today 1:55 PM UTC."},
		"no publish time":    {time.Time{}, at(27, 16, 30), at(27, 5, 30), denverZone, ""},
		"no longer in force": {at(25, 16, 30), at(26, 16, 30), at(27, 5, 30), denverZone, ""},
	} {
		if got, _ := avalancheFreshness(Avalanche{PublishedAt: c.published, ExpiresAt: c.expires, TimeZone: c.zone}, c.now, denver); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// The day the clocks go forward has 23 hours, so 24 hours before 00:30 the next day is the day before it.
func TestDayAndTimeGivenAClockChangeThenYesterdayIsTheCalendarDay(t *testing.T) {
	now := time.Date(2027, 3, 15, 0, 30, 0, 0, denver)
	for want, when := range map[string]time.Time{
		"yesterday 12:10 AM":    time.Date(2027, 3, 14, 0, 10, 0, 0, denver),
		"Sat, Mar 13, 11:50 PM": time.Date(2027, 3, 13, 23, 50, 0, 0, denver),
	} {
		if got := dayAndTime(when, now, denver); got != want {
			t.Errorf("%v: %q, want %q", when, got, want)
		}
	}
}

func TestComposeGivesBothPartsTheSameFreshnessLines(t *testing.T) {
	fc := redMountainForecast()
	fc.SummaryMadeAt = at(27, 5, 31)
	fc.Video = &Video{Takeaway: "Invented snow.", PublishedAt: at(26, 9, 8), TimeZone: denverZone}
	msg := compose(t, AreaForecast{redMountain, fc})
	html, _ := visibleText(t, msg.HTML)
	for name, part := range map[string]string{"text": msg.Body, "html": html} {
		inOrder(t, name, part, "Avalanche danger today", "Avalanche forecast for today, issued yesterday 5:30 PM.", "3 Considerable",
			summaryNote+" Made today 5:31 AM.", "Chris Tomer, yesterday 9:08 AM. Summarized by AI from his video.")
		if strings.Contains(part, " ago") {
			t.Errorf("%s part has an age, which goes wrong when the email is opened later:\n%s", name, part)
		}
	}
}

func TestComposeGivenNoPublishedTimesThenNoFreshnessLines(t *testing.T) {
	fc := redMountainForecast()
	fc.Avalanche.PublishedAt = time.Time{}
	fc.Video = &Video{Takeaway: "Invented snow.", TimeZone: denverZone}
	msg := compose(t, AreaForecast{redMountain, fc})
	html, _ := visibleText(t, msg.HTML)
	for name, part := range map[string]string{"text": msg.Body, "html": html} {
		inOrder(t, name, part, "3 Considerable", summaryNote, "Invented snow.", "Summarized by AI from his video.")
		for _, line := range []string{"issued", "still in force", "Made ", "Chris Tomer,"} {
			if strings.Contains(part, line) {
				t.Errorf("%s part has %q with no published time:\n%s", name, line, part)
			}
		}
	}
}

// Past the cutoff Alta still has yesterday morning's forecast, valid to 08:00, and Berthoud's has run out.
func TestRunGivenYesterdaysForecastStillInForceThenItsBlockSaysSoAndTheNoteLeavesItOut(t *testing.T) {
	yesterdays := AvalancheForecast{Published: at(26, 8, 0), Expires: at(27, 8, 0)}
	inForce := Avalanche{Bands: []Band{{Name: "Above treeline", Level: 1}}, PublishedAt: yesterdays.Published, ExpiresAt: yesterdays.Expires, TimeZone: denverZone}
	mailer := &fakeMailer{}
	s := NewService(
		fakeInvites{emails: []string{"a@example.com"}},
		fakeAccounts{ids: map[string][]string{"a@example.com": {"uid-a"}}},
		fakeAreas{byUser: map[string][]Area{"uid-a": {alta, berthoud}}},
		fakeConditions{byName: map[string]Forecast{
			alta.Name:     {Avalanche: inForce, Outlook: &Outlook{Snow3d: &SnowSpan{}}}, // calm, but never quiet
			berthoud.Name: {Avalanche: Avalanche{Note: "No new avalanche forecast since Fri, Dec 25."}},
		}}, newSentLog(), mailer, slog.New(slog.DiscardHandler),
		Options{Now: func() time.Time { return at(27, 7, 30) },
			Avalanche: &fakeAvalanche{byLat: map[float64]AvalancheForecast{alta.Latitude: yesterdays, berthoud.Latitude: caicYesterday}}},
	)
	if report, err := s.Run(context.Background()); err != nil || len(mailer.sent) != 1 {
		t.Fatalf("report %+v, err %v; want one email", report, err)
	}
	html, _ := visibleText(t, mailer.sent[0].HTML)
	for name, part := range map[string]string{"text": mailer.sent[0].Body, "html": html} {
		inOrder(t, name, part, notOutLine+" for Berthoud Pass. Check", stillInForce, "No new avalanche forecast since Fri, Dec 25.")
		if strings.Count(part, "still in force") != 1 {
			t.Errorf("%s part labels the wrong areas:\n%s", name, part)
		}
	}
}

// Past the cutoff the center's newest forecast began last evening and ends at 08:00: its line says "for today",
// so only the note says that a newer one was expected.
func TestRunGivenAForTodayForecastThatEndsThisMorningThenTheNoteStillNamesTheArea(t *testing.T) {
	overnight := AvalancheForecast{Published: at(26, 20, 0), Expires: at(27, 8, 0)}
	mailer := &fakeMailer{}
	s := NewService(
		fakeInvites{emails: []string{"a@example.com"}},
		fakeAccounts{ids: map[string][]string{"a@example.com": {"uid-a"}}},
		fakeAreas{byUser: map[string][]Area{"uid-a": {alta}}},
		fakeConditions{byName: map[string]Forecast{alta.Name: {Avalanche: Avalanche{
			Bands: []Band{{Name: "Above treeline", Level: 1}}, PublishedAt: overnight.Published, ExpiresAt: overnight.Expires, TimeZone: denverZone,
		}}}}, newSentLog(), mailer, slog.New(slog.DiscardHandler),
		Options{Now: func() time.Time { return at(27, 7, 30) },
			Avalanche: &fakeAvalanche{byLat: map[float64]AvalancheForecast{alta.Latitude: overnight}}},
	)
	if report, err := s.Run(context.Background()); err != nil || len(mailer.sent) != 1 {
		t.Fatalf("report %+v, err %v; want one email", report, err)
	}
	html, _ := visibleText(t, mailer.sent[0].HTML)
	for name, part := range map[string]string{"text": mailer.sent[0].Body, "html": html} {
		inOrder(t, name, part, notOutLine+" for "+alta.Name+". Check", "Avalanche forecast for today, issued yesterday 8:00 PM.")
	}
}

// NotOut is also set when the run's lookup failed. The note goes by what the block says.
func TestRenderGivenANotOutAreaThenTheNoteNamesItOnlyWhenItsBlockHidesThatANewerForecastIsDue(t *testing.T) {
	for name, c := range map[string]struct {
		published, expires time.Time
		zone               string
		want               bool
	}{
		"for today, ends before noon":                      {at(26, 20, 0), at(27, 8, 0), denverZone, true},
		"for today, ends at noon in Denver":                {at(26, 20, 0), at(27, 12, 0), denverZone, true},
		"for today, ends between the area's noon and ours": {at(26, 7, 0), at(27, 11, 0), "America/New_York", true},
		"for today, in force at noon":                      {at(26, 16, 30), at(27, 16, 30), denverZone, false},
		"yesterday's":                                      {at(26, 7, 0), at(27, 7, 0), denverZone, false},
		"older, still in force":                            {at(24, 16, 0), at(27, 7, 0), denverZone, false},
		"no publish time":                                  {time.Time{}, at(27, 16, 30), denverZone, true},
	} {
		fc := redMountainForecast()
		fc.NotOut = true
		fc.Avalanche.PublishedAt, fc.Avalanche.ExpiresAt, fc.Avalanche.TimeZone = c.published, c.expires, c.zone
		msg := compose(t, AreaForecast{redMountain, fc})
		if got := strings.Contains(msg.Body, notOutLine+" for Red Mountain Pass."); got != c.want {
			t.Errorf("%s: note = %v, want %v:\n%s", name, got, c.want, msg.Body)
		}
	}
}

func TestRenderGivenNoRoomForTheLabelledBlockThenTheNoteNamesTheArea(t *testing.T) {
	fc := redMountainForecast()
	fc.NotOut = true
	fc.Avalanche.PublishedAt, fc.Avalanche.ExpiresAt = at(26, 7, 0), at(27, 7, 0)
	list := []AreaForecast{{redMountain, fc}}
	for blocks, want := range map[int]bool{0: true, 1: false} {
		msg, err := render("a@example.com", list, sentAt, denver, blocks, false, units{})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(msg.Body, notOutLine+" for Red Mountain Pass."); got != want {
			t.Errorf("%d blocks: note = %v, want %v:\n%s", blocks, got, want, msg.Body)
		}
	}
}
