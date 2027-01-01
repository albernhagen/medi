package digest

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

// MEDI-783: the alert check follows up an email that went out without the day's avalanche forecast, so the run
// records what each email carried, once it was sent.
func TestRun_GivenASentEmail_ThenItRecordsForEachAreaWhetherItHadTodaysForecast(t *testing.T) {
	now := time.Date(2026, 12, 27, 14, 30, 0, 0, time.UTC) // 07:30 in Denver, the cutoff
	area := func(name string) Area { return Area{ID: "id-" + name, Name: name, Latitude: 40, Longitude: -107} }
	with := func(published, expires time.Time, danger int) Forecast {
		return Forecast{DangerToday: danger, Avalanche: Avalanche{PublishedAt: published, ExpiresAt: expires}}
	}
	cond := fakeConditions{byName: map[string]Forecast{
		"today":     with(now.Add(-time.Hour), now.Add(23*time.Hour), 3),
		"evening":   with(now.Add(-15*time.Hour), now.Add(9*time.Hour), 4),
		"yesterday": with(now.Add(-23*time.Hour), now.Add(time.Hour), 2),
		"none":      {},
	}, errs: map[string]error{"failed": errors.New("timeout")}}
	areas := fakeAreas{byUser: map[string][]Area{"uid-a": {area("today"), area("evening"), area("yesterday"), area("none"), area("failed")}}}
	invites, accounts := fakeInvites{emails: []string{"a@example.com"}}, fakeAccounts{ids: map[string][]string{"a@example.com": {"uid-a"}}}
	want := map[string]SentArea{"id-today": {Forecast: true, Danger: 3}, "id-evening": {Forecast: true, Danger: 4},
		"id-yesterday": {Danger: 2}, "id-none": {}, "id-failed": {}}

	run := func(mailer *fakeMailer, sent *fakeSentLog) (Report, string) {
		t.Helper()
		s, logs := newTestServiceCond(invites, accounts, areas, cond, mailer, sent)
		s.now = func() time.Time { return now }
		report, err := s.Run(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return report, logs.String()
	}
	sent := newSentLog()
	if report, _ := run(&fakeMailer{}, sent); report.Sent != 1 || !reflect.DeepEqual(sent.areas["a@example.com"], want) {
		t.Errorf("sent %d, recorded %+v, want %+v", report.Sent, sent.areas, want)
	}
	// Another run's send got through though its answer was lost.
	sent = newSentLog()
	if run(&fakeMailer{have: map[string]bool{"a@example.com": true}}, sent); !reflect.DeepEqual(sent.areas["a@example.com"], want) {
		t.Errorf("an email the provider has already: recorded %+v", sent.areas)
	}
	sent = newSentLog()
	if run(&fakeMailer{fails: map[string]bool{"a@example.com": true}}, sent); sent.areas != nil {
		t.Errorf("an email that was not sent: recorded %+v", sent.areas)
	}
	sent = newSentLog()
	sent.recordErr = errors.New("firestore answered 503")
	if report, log := run(&fakeMailer{}, sent); report.Sent != 1 || report.Failed != 0 || !strings.Contains(log, "could not record") {
		t.Errorf("a record that can't be made: %+v, log %s", report, log)
	}
}
