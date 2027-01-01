package digest

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

// What the email carried decides whether the alert check follows up on it (MEDI-783).
func TestRunGivenAnEmailThatWentOut_ThenItRecordsWhatEachAreaCarried(t *testing.T) {
	issued := func(published, expires time.Time, danger int) Forecast {
		return Forecast{Avalanche: Avalanche{PublishedAt: published, ExpiresAt: expires}, DangerToday: danger}
	}
	areas := []Area{{ID: "A1", Name: "out"}, {ID: "A2", Name: "yesterday's"}, {ID: "A3", Name: "none"}, {ID: "A4", Name: "unread"}}
	now := denverAt(7, 30)
	day := now()
	cond := fakeConditions{byName: map[string]Forecast{
		"out":         issued(day.Add(-15*time.Hour), day.Add(9*time.Hour), 3),
		"yesterday's": issued(day.Add(-23*time.Hour), day.Add(time.Hour), 2),
	}, errs: map[string]error{"unread": errors.New("timeout")}}
	sent, mailer := newSentLog(), &fakeMailer{}
	run := func() (Report, string) {
		s, logs := newTestServiceCond(fakeInvites{emails: []string{"a@example.com"}}, fakeAccounts{ids: map[string][]string{"a@example.com": {"uid-a"}}},
			fakeAreas{byUser: map[string][]Area{"uid-a": areas}}, cond, mailer, sent)
		s.now = now
		report, err := s.Run(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return report, logs.String()
	}
	if report, _ := run(); report.Sent != 1 {
		t.Fatalf("report %+v", report)
	}
	want := []SentArea{{ID: "A1", Today: true, Danger: 3}, {ID: "A2", Danger: 2}, {ID: "A3"}, {ID: "A4"}}
	if got := sent.carried[Day(day)+" a@example.com"]; !reflect.DeepEqual(got, want) {
		t.Errorf("recorded %+v, want %+v", got, want)
	}

	sent, mailer = newSentLog(), &fakeMailer{}
	sent.carriedErr = errors.New("firestore answered 503")
	if report, logs := run(); report.Sent != 1 || report.Failed != 0 || sent.releases != 0 || !strings.Contains(logs, "could not record what the email carried") {
		t.Errorf("a record that fails: %+v, %d releases, log:\n%s", report, sent.releases, logs)
	}
	sent, mailer = newSentLog(), &fakeMailer{fails: map[string]bool{"a@example.com": true}}
	if report, _ := run(); report.Sent != 0 || len(sent.carried) != 0 {
		t.Errorf("an email that did not go: %+v, recorded %v", report, sent.carried)
	}
}

func TestPublishedFor(t *testing.T) {
	at := func(d, hour, minute int) time.Time { return time.Date(2026, 12, d, hour, minute, 0, 0, denver) }
	for name, c := range map[string]struct {
		published, expires time.Time
		want               bool
	}{
		"this morning":                         {at(27, 7, 0), at(28, 7, 0), true},
		"the evening before":                   {at(26, 16, 30), at(27, 16, 30), true},
		"yesterday morning":                    {at(26, 7, 0), at(27, 7, 0), false},
		"just after noon, until dawn":          {at(27, 12, 20), at(28, 7, 0), true},
		"this evening, for tomorrow":           {at(27, 16, 30), at(28, 16, 30), false},
		"tonight, for the early hours":         {at(27, 23, 0), at(28, 11, 0), false},
		"yesterday just after noon until dawn": {at(26, 12, 20), at(27, 7, 0), false},
		"no expiry":                            {at(27, 7, 0), time.Time{}, false},
		"no publish time":                      {time.Time{}, at(28, 7, 0), true},
	} {
		if got := PublishedFor("2026-12-27", AvalancheForecast{Published: c.published, Expires: c.expires}); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	if PublishedFor("today", AvalancheForecast{Published: at(27, 7, 0), Expires: at(28, 7, 0)}) {
		t.Error("a bad day is never right")
	}
}
