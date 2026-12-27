package digest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

type fakeInvites struct {
	emails []string
	err    error
}

func (f fakeInvites) List(context.Context) ([]string, error) { return f.emails, f.err }

type fakeAccounts struct {
	ids  map[string][]string
	errs map[string]error
}

func (f fakeAccounts) UserIDs(_ context.Context, email string) ([]string, error) {
	return f.ids[email], f.errs[email]
}

type fakeAreas struct {
	byUser map[string][]Area
	errs   map[string]error
}

func (f fakeAreas) List(_ context.Context, userID string) ([]Area, error) {
	return f.byUser[userID], f.errs[userID]
}

type fakeMailer struct {
	sent  []Message
	fails map[string]bool
}

func (f *fakeMailer) Send(_ context.Context, msg Message) error {
	if f.fails[msg.To] {
		return errors.New("smtp: 451 try later")
	}
	f.sent = append(f.sent, msg)
	return nil
}

// fakeConditions returns forecasts by area name; an area in errs fails.
type fakeConditions struct {
	byName map[string]Forecast
	errs   map[string]error
}

func (f fakeConditions) For(_ context.Context, a Area) (Forecast, error) {
	return f.byName[a.Name], f.errs[a.Name]
}

func newTestService(inv Invites, acc Accounts, ar Areas, m Mailer) (*Service, *bytes.Buffer) {
	return newTestServiceWith(inv, acc, ar, fakeConditions{}, m)
}

func newTestServiceWith(inv Invites, acc Accounts, ar Areas, c Conditions, m Mailer) (*Service, *bytes.Buffer) {
	var logs bytes.Buffer
	return NewService(inv, acc, ar, c, m, slog.New(slog.NewTextHandler(&logs, nil))), &logs
}

var alta = Area{Name: "Alta", PlaceName: "Alta, Utah", Latitude: 40.5884, Longitude: -111.6386}
var berthoud = Area{Name: "Berthoud Pass", Latitude: 39.798, Longitude: -105.777}

func TestRunSendsOneEmailPerInvitedUserWithAreas(t *testing.T) {
	mailer := &fakeMailer{}
	s, _ := newTestService(
		fakeInvites{emails: []string{"a@example.com", "b@example.com", "c@example.com"}},
		fakeAccounts{ids: map[string][]string{"a@example.com": {"uid-a"}, "b@example.com": {"uid-b"}}},
		fakeAreas{byUser: map[string][]Area{"uid-a": {alta, berthoud}}},
		mailer,
	)
	report, err := s.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(mailer.sent) != 1 || mailer.sent[0].To != "a@example.com" {
		t.Fatalf("sent %+v, want one email to a@example.com", mailer.sent)
	}
	want := Report{Invited: 3, Sent: 1, NoAreas: 2}
	if report != want {
		t.Fatalf("report %+v, want %+v", report, want)
	}
}

func TestRunMergesAccountsThatShareAnEmail(t *testing.T) {
	mailer := &fakeMailer{}
	s, _ := newTestService(
		fakeInvites{emails: []string{"a@example.com", "a@example.com"}},
		fakeAccounts{ids: map[string][]string{"a@example.com": {"uid-1", "uid-2"}}},
		fakeAreas{byUser: map[string][]Area{"uid-1": {alta}, "uid-2": {berthoud}}},
		mailer,
	)
	report, err := s.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(mailer.sent) != 1 {
		t.Fatalf("sent %d emails, want 1", len(mailer.sent))
	}
	if !strings.Contains(mailer.sent[0].Body, "Alta") || !strings.Contains(mailer.sent[0].Body, "Berthoud Pass") {
		t.Fatalf("body misses an area:\n%s", mailer.sent[0].Body)
	}
	if report.Invited != 1 {
		t.Fatalf("invited %d, want the repeat dropped", report.Invited)
	}
}

func TestRunSendsNothingToAUserNoLongerInvited(t *testing.T) {
	mailer := &fakeMailer{}
	// uid-gone still has areas, but its email is not on the invite list.
	s, _ := newTestService(
		fakeInvites{emails: []string{"a@example.com"}},
		fakeAccounts{ids: map[string][]string{"a@example.com": {"uid-a"}, "gone@example.com": {"uid-gone"}}},
		fakeAreas{byUser: map[string][]Area{"uid-a": {alta}, "uid-gone": {berthoud}}},
		mailer,
	)
	if _, err := s.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, m := range mailer.sent {
		if m.To == "gone@example.com" || strings.Contains(m.Body, "Berthoud") {
			t.Fatalf("sent to a user who is no longer invited: %+v", m)
		}
	}
	if len(mailer.sent) != 1 {
		t.Fatalf("sent %d emails, want 1", len(mailer.sent))
	}
}

func TestRunKeepsGoingWhenTheMailerFailsForOneUser(t *testing.T) {
	mailer := &fakeMailer{fails: map[string]bool{"a@example.com": true}}
	s, logs := newTestService(
		fakeInvites{emails: []string{"a@example.com", "b@example.com", "c@example.com"}},
		fakeAccounts{ids: map[string][]string{"a@example.com": {"uid-a"}, "b@example.com": {"uid-b"}, "c@example.com": {"uid-c"}}},
		fakeAreas{byUser: map[string][]Area{"uid-a": {alta}, "uid-b": {alta}, "uid-c": {berthoud}}},
		mailer,
	)
	report, err := s.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(mailer.sent) != 2 || mailer.sent[0].To != "b@example.com" || mailer.sent[1].To != "c@example.com" {
		t.Fatalf("sent %+v, want b and c", mailer.sent)
	}
	if report.Failed != 1 || report.Sent != 2 {
		t.Fatalf("report %+v, want 1 failed and 2 sent", report)
	}
	log := logs.String()
	if !strings.Contains(log, "could not send the email") || !strings.Contains(log, "451 try later") {
		t.Fatalf("the failure was not logged:\n%s", log)
	}
	if !strings.Contains(log, RecipientID("a@example.com")) || strings.Contains(log, "a@example.com") {
		t.Fatalf("the log should name the recipient by hash, not email:\n%s", log)
	}
}

func TestRunKeepsGoingWhenOneUsersLookupOrAreasFail(t *testing.T) {
	mailer := &fakeMailer{}
	s, logs := newTestService(
		fakeInvites{emails: []string{"a@example.com", "b@example.com", "c@example.com"}},
		fakeAccounts{
			ids:  map[string][]string{"b@example.com": {"uid-b"}, "c@example.com": {"uid-c"}},
			errs: map[string]error{"a@example.com": errors.New("auth down")},
		},
		fakeAreas{byUser: map[string][]Area{"uid-c": {alta}}, errs: map[string]error{"uid-b": errors.New("firestore answered 503")}},
		mailer,
	)
	report, err := s.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(mailer.sent) != 1 || mailer.sent[0].To != "c@example.com" {
		t.Fatalf("sent %+v, want c only", mailer.sent)
	}
	if report.Failed != 2 {
		t.Fatalf("report %+v, want 2 failed", report)
	}
	if !strings.Contains(logs.String(), "auth down") || !strings.Contains(logs.String(), "503") {
		t.Fatalf("failures not logged:\n%s", logs.String())
	}
}

func TestRunStopsWhenTheInviteListCannotBeRead(t *testing.T) {
	mailer := &fakeMailer{}
	s, _ := newTestService(fakeInvites{err: errors.New("firestore answered 500")}, fakeAccounts{}, fakeAreas{}, mailer)
	if _, err := s.Run(context.Background()); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("err = %v, want the invite list error", err)
	}
	if len(mailer.sent) != 0 {
		t.Fatal("sent mail without an invite list")
	}
}

func TestRunRefusesMoreThanMaxRecipients(t *testing.T) {
	emails := make([]string, MaxRecipients+1)
	ids := map[string][]string{}
	for i := range emails {
		emails[i] = fmt.Sprintf("u%d@example.com", i)
		ids[emails[i]] = []string{emails[i]}
	}
	mailer := &fakeMailer{}
	s, _ := newTestService(fakeInvites{emails: emails}, fakeAccounts{ids: ids}, fakeAreas{}, mailer)
	if _, err := s.Run(context.Background()); !errors.Is(err, ErrTooManyRecipients) {
		t.Fatalf("err = %v, want ErrTooManyRecipients", err)
	}
	if len(mailer.sent) != 0 {
		t.Fatal("sent mail over the cap")
	}
}

func TestRunSendsTheEmailWhenOneAreasForecastFails(t *testing.T) {
	mailer := &fakeMailer{}
	cond := fakeConditions{
		byName: map[string]Forecast{"Berthoud Pass": {Summary: "Snow tonight, windy above treeline."}},
		errs:   map[string]error{"Alta": errors.New("nac: 503")},
	}
	s, logs := newTestServiceWith(
		fakeInvites{emails: []string{"a@example.com"}},
		fakeAccounts{ids: map[string][]string{"a@example.com": {"uid-a"}}},
		fakeAreas{byUser: map[string][]Area{"uid-a": {alta, berthoud}}},
		cond, mailer,
	)
	report, err := s.Run(context.Background())
	if err != nil || report.Sent != 1 || report.Failed != 0 {
		t.Fatalf("report %+v, err %v; want one sent", report, err)
	}
	body := mailer.sent[0].Body
	if !strings.Contains(body, failedLine) || !strings.Contains(body, "Snow tonight, windy above treeline.") {
		t.Fatalf("body misses the failed note or the other area's summary:\n%s", body)
	}
	if !strings.Contains(logs.String(), "could not read an area's forecast") {
		t.Fatalf("logs %q, want the failure logged", logs.String())
	}
}
