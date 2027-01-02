package digest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/morningemail"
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
	mu    sync.Mutex
	sent  []Message
	fails map[string]bool
	have  map[string]bool // the provider already sent this person today's email
	hook  func()          // runs at the start of a send
}

func (f *fakeMailer) Send(ctx context.Context, msg Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.hook != nil {
		f.hook()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if f.have[msg.To] {
		return fmt.Errorf("provider: 409: %w", ErrAlreadySent)
	}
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
	hook   func() // runs at each read
	// notReady fails an area's lookup, before any read.
	notReady map[string]error
	// asked runs at each request for a summary, with the area's name.
	asked func(string)
}

func (f fakeConditions) Ready(_ context.Context, a Area) error { return f.notReady[a.Name] }

func (f fakeConditions) For(_ context.Context, a Area) (Forecast, error) {
	if f.hook != nil {
		f.hook()
	}
	fc := f.byName[a.Name]
	fc.Summary = "" // Summary gives it
	return fc, f.errs[a.Name]
}

func (f fakeConditions) Summary(_ context.Context, a Area) (string, time.Time) {
	if f.asked != nil {
		f.asked(a.Name)
	}
	return f.byName[a.Name].Summary, f.byName[a.Name].SummaryMadeAt
}

// fakeSentLog keeps sent records in memory. Claim is atomic under its lock, as Firestore's create
// is, so runs sharing one log behave like runs sharing one database.
type fakeSentLog struct {
	sentErr    error
	mu         sync.Mutex
	records    map[string]bool // day + " " + email
	claimErr   error
	releaseErr error
	releases   int
}

func newSentLog() *fakeSentLog { return &fakeSentLog{records: map[string]bool{}} }

func (f *fakeSentLog) Sent(_ context.Context, email, day string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sentErr != nil {
		return false, f.sentErr
	}
	return f.records[day+" "+email], nil
}

func (f *fakeSentLog) Claim(_ context.Context, email, day string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.claimErr != nil {
		return false, f.claimErr
	}
	key := day + " " + email
	if f.records[key] {
		return false, nil
	}
	f.records[key] = true
	return true, nil
}

func (f *fakeSentLog) Release(_ context.Context, email, day string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.releases++
	if f.releaseErr != nil {
		return f.releaseErr
	}
	delete(f.records, day+" "+email)
	return nil
}

// fixedNow is 2026-12-27 10:00 in Denver.
func fixedNow() time.Time { return time.Date(2026, 12, 27, 17, 0, 0, 0, time.UTC) }

func newTestServiceCond(inv Invites, acc Accounts, ar Areas, c Conditions, m Mailer, sent SentLog) (*Service, *bytes.Buffer) {
	var logs bytes.Buffer
	return NewService(inv, acc, ar, c, sent, m, slog.New(slog.NewTextHandler(&logs, nil)), Options{Now: fixedNow}), &logs
}

// hours is a send time and the time the wait ends, in one zone.
func hours(t *testing.T, sendAt, zone, waitUntil string) morningemail.Settings {
	t.Helper()
	s, err := morningemail.Parse(sendAt, zone, waitUntil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// allHave gives every account the same send time.
type allHave morningemail.Settings

func (a allHave) Get(context.Context, string) (morningemail.Settings, bool, error) {
	return morningemail.Settings(a), true, nil
}

// waits is a person who gets the email from 05:30 and waits until 07:30, both in Denver, the hours everyone had
// before MEDI-780. Most tests of the wait use it.
func waits(t *testing.T) SendTimes { return allHave(hours(t, "05:30", Zone, "07:30")) }

func newTestService(inv Invites, acc Accounts, ar Areas, m Mailer) (*Service, *bytes.Buffer) {
	return newTestServiceWith(inv, acc, ar, m, newSentLog(), Options{Now: fixedNow})
}

func newTestServiceWith(inv Invites, acc Accounts, ar Areas, m Mailer, sent SentLog, opts Options) (*Service, *bytes.Buffer) {
	var logs bytes.Buffer
	return NewService(inv, acc, ar, fakeConditions{}, sent, m, slog.New(slog.NewTextHandler(&logs, nil)), opts), &logs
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

// threeUsers is three invited users, each with one area.
func threeUsers() (fakeInvites, fakeAccounts, fakeAreas) {
	return fakeInvites{emails: []string{"a@example.com", "b@example.com", "c@example.com"}},
		fakeAccounts{ids: map[string][]string{"a@example.com": {"uid-a"}, "b@example.com": {"uid-b"}, "c@example.com": {"uid-c"}}},
		fakeAreas{byUser: map[string][]Area{"uid-a": {alta}, "uid-b": {alta}, "uid-c": {berthoud}}}
}

func TestRunGivenTwoRunsAtOnce_ThenEachUserGetsExactlyOneDigest(t *testing.T) {
	inv, acc, ar := threeUsers()
	sent := newSentLog()
	mailer := &fakeMailer{}
	reports := make([]Report, 8)
	var wg sync.WaitGroup
	for i := range reports {
		s, _ := newTestServiceWith(inv, acc, ar, mailer, sent, Options{Now: fixedNow})
		wg.Go(func() {
			r, err := s.Run(context.Background())
			if err != nil {
				t.Error(err)
			}
			reports[i] = r
		})
	}
	wg.Wait()
	count := map[string]int{}
	for _, m := range mailer.sent {
		count[m.To]++
	}
	if len(count) != 3 || count["a@example.com"] != 1 || count["b@example.com"] != 1 || count["c@example.com"] != 1 {
		t.Fatalf("emails per user %v, want exactly one each", count)
	}
	var totalSent, totalSkipped int
	for _, r := range reports {
		totalSent += r.Sent
		totalSkipped += r.AlreadySent
	}
	if totalSent != 3 || totalSkipped != 3*(len(reports)-1) {
		t.Fatalf("sent %d and skipped %d over all runs, want 3 and %d", totalSent, totalSkipped, 3*(len(reports)-1))
	}
}

func TestRunGivenTodaysDigestAlreadySent_ThenALaterRunSendsNothing(t *testing.T) {
	inv, acc, ar := threeUsers()
	sent := newSentLog()
	first := &fakeMailer{}
	s, _ := newTestServiceWith(inv, acc, ar, first, sent, Options{Now: fixedNow})
	if _, err := s.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	second := &fakeMailer{}
	s, _ = newTestServiceWith(inv, acc, ar, second, sent, Options{Now: func() time.Time { return fixedNow().Add(15 * time.Minute) }})
	report, err := s.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(second.sent) != 0 || report.AlreadySent != 3 || report.Sent != 0 {
		t.Fatalf("second run sent %d, report %+v; want nothing sent and 3 already sent", len(second.sent), report)
	}
	// The next Denver day is a new digest.
	third := &fakeMailer{}
	s, _ = newTestServiceWith(inv, acc, ar, third, sent, Options{Now: func() time.Time { return fixedNow().Add(24 * time.Hour) }})
	if _, err := s.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(third.sent) != 3 {
		t.Fatalf("next day sent %d, want 3", len(third.sent))
	}
}

func TestRunGivenASendFails_ThenTheClaimIsReleasedAndTheNextRunSends(t *testing.T) {
	inv, acc, ar := threeUsers()
	sent := newSentLog()
	failing := &fakeMailer{fails: map[string]bool{"b@example.com": true}}
	s, logs := newTestServiceWith(inv, acc, ar, failing, sent, Options{Now: fixedNow})
	report, err := s.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if report.Failed != 1 || report.Sent != 2 || sent.releases != 1 {
		t.Fatalf("report %+v, releases %d; want 1 failed, 2 sent, 1 release", report, sent.releases)
	}
	if !strings.Contains(logs.String(), "releasing the claim") {
		t.Fatalf("the release was not logged:\n%s", logs.String())
	}
	next := &fakeMailer{}
	s, _ = newTestServiceWith(inv, acc, ar, next, sent, Options{Now: func() time.Time { return fixedNow().Add(15 * time.Minute) }})
	report, err = s.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(next.sent) != 1 || next.sent[0].To != "b@example.com" || report.AlreadySent != 2 {
		t.Fatalf("next run sent %+v, report %+v; want only b", next.sent, report)
	}
}

func TestRunGivenTheProviderAlreadySentIt_ThenTheClaimStaysAndNothingFailed(t *testing.T) {
	inv, acc, ar := threeUsers()
	sent := newSentLog()
	s, _ := newTestServiceWith(inv, acc, ar, &fakeMailer{have: map[string]bool{"b@example.com": true}}, sent, Options{Now: fixedNow})
	report, err := s.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if report.Failed != 0 || report.Sent != 2 || report.AlreadySent != 1 || sent.releases != 0 {
		t.Fatalf("report %+v, releases %d; want 2 sent, 1 already sent, no release", report, sent.releases)
	}
}

func TestRunGivenAStopDuringASend_ThenThatSendFinishesAndNoOtherStarts(t *testing.T) {
	inv, acc, ar := threeUsers()
	sent := newSentLog()
	ctx, stop := context.WithCancel(context.Background())
	mailer := &fakeMailer{hook: stop}
	s, _ := newTestServiceWith(inv, acc, ar, mailer, sent, Options{Now: fixedNow})
	report, err := s.Run(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if report.Sent != 1 || len(mailer.sent) != 1 || sent.releases != 0 {
		t.Fatalf("report %+v, %d sent, %d releases; want one finished send", report, len(mailer.sent), sent.releases)
	}
	// The two people the run never reached count as failed, so the totals add up to Invited.
	if report.Failed != 2 || report.Sent+report.Failed != report.Invited {
		t.Fatalf("report %+v, want the 2 not reached counted as failed", report)
	}
}

func TestRunGivenThreeSendsFailInARow_ThenItStopsAndCountsTheRestAsFailed(t *testing.T) {
	emails := []string{"a@example.com", "b@example.com", "c@example.com", "d@example.com", "e@example.com"}
	ids, byUser := map[string][]string{}, map[string][]Area{}
	for _, e := range emails {
		ids[e] = []string{"uid-" + e}
		byUser["uid-"+e] = []Area{alta}
	}
	fails := map[string]bool{"a@example.com": true, "b@example.com": true, "c@example.com": true, "d@example.com": true}
	mailer := &fakeMailer{fails: fails}
	sent := newSentLog()
	s, logs := newTestServiceWith(fakeInvites{emails: emails}, fakeAccounts{ids: ids}, fakeAreas{byUser: byUser}, mailer, sent, Options{Now: fixedNow, MaxFailedSends: 3})
	report, err := s.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !report.SendsStopped || report.Failed != 5 || report.Sent != 0 || len(mailer.sent) != 0 {
		t.Fatalf("report %+v, %d sent; want a stop after 3 failures with all 5 counted failed", report, len(mailer.sent))
	}
	if sent.releases != 3 || len(sent.records) != 0 {
		t.Fatalf("%d releases, records %v; want the 3 claims given back and none taken after", sent.releases, sent.records)
	}
	if !strings.Contains(logs.String(), "sends failed in a row") {
		t.Fatalf("the stop was not logged:\n%s", logs.String())
	}
}

func TestRunGivenASendSucceedsBetweenFailures_ThenTheCountInARowStartsAgain(t *testing.T) {
	emails := []string{"a@example.com", "b@example.com", "c@example.com", "d@example.com", "e@example.com"}
	ids, byUser := map[string][]string{}, map[string][]Area{}
	for _, e := range emails {
		ids[e] = []string{"uid-" + e}
		byUser["uid-"+e] = []Area{alta}
	}
	// a and b fail, c goes, d fails; the provider already has e's: never three in a row.
	mailer := &fakeMailer{fails: map[string]bool{"a@example.com": true, "b@example.com": true, "d@example.com": true}, have: map[string]bool{"e@example.com": true}}
	s, _ := newTestServiceWith(fakeInvites{emails: emails}, fakeAccounts{ids: ids}, fakeAreas{byUser: byUser}, mailer, newSentLog(), Options{Now: fixedNow, MaxFailedSends: 3})
	report, err := s.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if report.SendsStopped || report.Sent != 1 || report.Failed != 3 || report.AlreadySent != 1 {
		t.Fatalf("report %+v, want 1 sent, 3 failed, 1 already sent and no stop", report)
	}
}

func TestRunGivenAnAlreadySentAnswer_ThenItIsNotAFailureInARow(t *testing.T) {
	inv, acc, ar := threeUsers()
	mailer := &fakeMailer{have: map[string]bool{"a@example.com": true, "b@example.com": true, "c@example.com": true}}
	s, _ := newTestServiceWith(inv, acc, ar, mailer, newSentLog(), Options{Now: fixedNow, MaxFailedSends: 1})
	report, err := s.Run(context.Background())
	if err != nil || report.SendsStopped || report.AlreadySent != 3 || report.Failed != 0 {
		t.Fatalf("report %+v, err %v; want 3 already sent and no stop", report, err)
	}
}

func TestRunGivenTheReleaseFails_ThenItLogsAndGoesOn(t *testing.T) {
	inv, acc, ar := threeUsers()
	sent := newSentLog()
	sent.releaseErr = errors.New("firestore answered 503")
	mailer := &fakeMailer{fails: map[string]bool{"a@example.com": true}}
	s, logs := newTestServiceWith(inv, acc, ar, mailer, sent, Options{Now: fixedNow})
	report, err := s.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if report.Sent != 2 || report.Failed != 1 {
		t.Fatalf("report %+v, want 2 sent and 1 failed", report)
	}
	if !strings.Contains(logs.String(), "could not release the claim") {
		t.Fatalf("the release failure was not logged:\n%s", logs.String())
	}
}

func TestRunGivenTheClaimFails_ThenItSendsNothingToThatUser(t *testing.T) {
	inv, acc, ar := threeUsers()
	sent := newSentLog()
	sent.claimErr = errors.New("firestore answered 500")
	mailer := &fakeMailer{}
	s, logs := newTestServiceWith(inv, acc, ar, mailer, sent, Options{Now: fixedNow})
	report, err := s.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(mailer.sent) != 0 || report.Failed != 3 {
		t.Fatalf("sent %d, report %+v; want nothing sent and 3 failed", len(mailer.sent), report)
	}
	if !strings.Contains(logs.String(), "could not claim the sent record") {
		t.Fatalf("the claim failure was not logged:\n%s", logs.String())
	}
}

func TestRunGivenTheSendCap_ThenItStopsAndLogsThatTheCapWasHit(t *testing.T) {
	inv, acc, ar := threeUsers()
	sent := newSentLog()
	mailer := &fakeMailer{}
	s, logs := newTestServiceWith(inv, acc, ar, mailer, sent, Options{Now: fixedNow, SendCap: 2})
	report, err := s.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(mailer.sent) != 2 || report.Sent != 2 || !report.CapReached {
		t.Fatalf("sent %d, report %+v; want 2 sent and the cap reached", len(mailer.sent), report)
	}
	if !strings.Contains(logs.String(), "send cap reached") || !strings.Contains(logs.String(), "cap=2") {
		t.Fatalf("the cap was not logged:\n%s", logs.String())
	}
	// The person past the cap has no claim, so the next run sends to them.
	next := &fakeMailer{}
	s, _ = newTestServiceWith(inv, acc, ar, next, sent, Options{Now: fixedNow, SendCap: 2})
	report, err = s.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(next.sent) != 1 || next.sent[0].To != "c@example.com" || report.CapReached {
		t.Fatalf("next run sent %+v, report %+v; want only c", next.sent, report)
	}
}

func TestRunGivenAFailedSend_ThenItCountsTowardTheCap(t *testing.T) {
	inv, acc, ar := threeUsers()
	mailer := &fakeMailer{fails: map[string]bool{"a@example.com": true}}
	s, _ := newTestServiceWith(inv, acc, ar, mailer, newSentLog(), Options{Now: fixedNow, SendCap: 1})
	report, err := s.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(mailer.sent) != 0 || !report.CapReached {
		t.Fatalf("sent %d, report %+v; want the cap reached after one attempt", len(mailer.sent), report)
	}
}

func TestDayIsTheDateInDenver(t *testing.T) {
	cases := map[time.Time]string{
		time.Date(2026, 12, 28, 6, 59, 0, 0, time.UTC): "2026-12-27", // 23:59 MST
		time.Date(2026, 12, 28, 7, 0, 0, 0, time.UTC):  "2026-12-28", // 00:00 MST
		time.Date(2026, 7, 1, 5, 59, 0, 0, time.UTC):   "2026-06-30", // 23:59 MDT
		time.Date(2026, 7, 1, 6, 0, 0, 0, time.UTC):    "2026-07-01", // 00:00 MDT
	}
	for now, want := range cases {
		if got := Day(now); got != want {
			t.Errorf("Day(%s) = %s, want %s", now, got, want)
		}
	}
}

func TestRunGivenAStopWhileReadingForecasts_ThenNoEmailGoesAndTheClaimIsReleased(t *testing.T) {
	inv, acc, ar := threeUsers()
	sent := newSentLog()
	ctx, stop := context.WithCancel(context.Background())
	mailer := &fakeMailer{}
	s, _ := newTestServiceCond(inv, acc, ar, fakeConditions{hook: stop}, mailer, sent)
	report, err := s.Run(ctx)
	if !errors.Is(err, context.Canceled) || len(mailer.sent) != 0 || report.Sent != 0 {
		t.Fatalf("err = %v, report %+v, %d sent; want nothing sent", err, report, len(mailer.sent))
	}
	if sent.releases != 1 || len(sent.records) != 0 {
		t.Fatalf("%d releases, records %v; want the claim given back", sent.releases, sent.records)
	}
}

func TestRunSendsTheEmailWhenOneAreasForecastFails(t *testing.T) {
	mailer := &fakeMailer{}
	cond := fakeConditions{
		byName: map[string]Forecast{"Berthoud Pass": {Summary: "Snow tonight, windy above treeline."}},
		errs:   map[string]error{"Alta": errors.New("nac: 503")},
	}
	s, logs := newTestServiceCond(
		fakeInvites{emails: []string{"a@example.com"}},
		fakeAccounts{ids: map[string][]string{"a@example.com": {"uid-a"}}},
		fakeAreas{byUser: map[string][]Area{"uid-a": {alta, berthoud}}},
		cond, mailer, newSentLog(),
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

// notOutLine starts the note about areas whose avalanche forecast was not out.
const notOutLine = "The avalanche forecast was not out yet"

// fakeAvalanche answers by area latitude. A point it doesn't know has no zone.
type fakeAvalanche struct {
	calls int
	mu    sync.Mutex
	byLat map[float64]AvalancheForecast
	errs  map[float64]error
}

func (f *fakeAvalanche) Forecast(_ context.Context, lat, _ float64) (AvalancheForecast, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if err, ok := f.errs[lat]; ok {
		return AvalancheForecast{}, err
	}
	if fc, ok := f.byLat[lat]; ok {
		return fc, nil
	}
	return AvalancheForecast{}, ErrNoAvalanche
}

// denverAt is a moment on 2026-12-27 in Denver.
func denverAt(hour, minute int) func() time.Time {
	return func() time.Time { return time.Date(2026, 12, 27, hour, minute, 0, 0, denver) }
}

// caicToday is CAIC's forecast for 2026-12-27: published 16:30 the day before, expiring 16:30.
var caicToday = AvalancheForecast{
	Published: time.Date(2026, 12, 26, 16, 30, 0, 0, denver),
	Expires:   time.Date(2026, 12, 27, 16, 30, 0, 0, denver),
}

// caicYesterday is the forecast for 2026-12-26, already expired at dawn on the 27th but returned
// here to show the rule doesn't lean on the source's expired flag.
var caicYesterday = AvalancheForecast{
	Published: time.Date(2026, 12, 25, 16, 30, 0, 0, denver),
	Expires:   time.Date(2026, 12, 26, 16, 30, 0, 0, denver),
}

func avalancheRun(t *testing.T, av AvalancheSource, now func() time.Time, sent SentLog) (Report, *fakeMailer, string) {
	t.Helper()
	mailer := &fakeMailer{}
	s, logs := newTestServiceWith(
		fakeInvites{emails: []string{"a@example.com"}},
		fakeAccounts{ids: map[string][]string{"a@example.com": {"uid-a"}}},
		fakeAreas{byUser: map[string][]Area{"uid-a": {alta, berthoud}}},
		mailer, sent, Options{Now: now, Avalanche: av, SendTimes: waits(t)},
	)
	report, err := s.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return report, mailer, logs.String()
}

func TestRunGivenEveryZoneHasTodaysForecast_ThenItSendsWithoutANote(t *testing.T) {
	av := &fakeAvalanche{byLat: map[float64]AvalancheForecast{alta.Latitude: caicToday, berthoud.Latitude: caicToday}}
	report, mailer, _ := avalancheRun(t, av, denverAt(5, 30), newSentLog())
	if want := (Report{Invited: 1, Sent: 1}); report != want {
		t.Fatalf("report %+v, want %+v", report, want)
	}
	if len(mailer.sent) != 1 || strings.Contains(mailer.sent[0].Body, notOutLine) {
		t.Fatalf("sent %+v, want one email with no note", mailer.sent)
	}
}

func TestRunGivenAForecastMissingBeforeTheWaitEnds_ThenItSendsNothingAndClaimsNothing(t *testing.T) {
	for name, av := range map[string]*fakeAvalanche{
		"yesterday's": {byLat: map[float64]AvalancheForecast{alta.Latitude: caicToday, berthoud.Latitude: caicYesterday}},
		"lookup failed": {byLat: map[float64]AvalancheForecast{alta.Latitude: caicToday},
			errs: map[float64]error{berthoud.Latitude: errors.New("avalanche.org answered 503")}},
	} {
		t.Run(name, func(t *testing.T) {
			sent := newSentLog()
			report, mailer, logs := avalancheRun(t, av, denverAt(7, 29), sent)
			if want := (Report{Invited: 1, Waiting: 1}); report != want {
				t.Fatalf("report %+v, want %+v", report, want)
			}
			if len(mailer.sent) != 0 || len(sent.records) != 0 {
				t.Fatalf("sent %+v, records %v; want nothing", mailer.sent, sent.records)
			}
			if !strings.Contains(logs, "waiting for the avalanche forecast") {
				t.Fatalf("logs %q", logs)
			}
		})
	}
}

func TestRunGivenTheWaitOverWithAForecastMissing_ThenItSendsWithANote(t *testing.T) {
	av := &fakeAvalanche{byLat: map[float64]AvalancheForecast{alta.Latitude: caicToday, berthoud.Latitude: caicYesterday}}
	report, mailer, _ := avalancheRun(t, av, denverAt(7, 30), newSentLog())
	if want := (Report{Invited: 1, Sent: 1, Late: 1}); report != want {
		t.Fatalf("report %+v, want %+v", report, want)
	}
	if len(mailer.sent) != 1 || !strings.Contains(mailer.sent[0].Body, notOutLine+" for Berthoud Pass.") {
		t.Fatalf("sent %+v, want one email with a note naming Berthoud Pass", mailer.sent)
	}
}

func TestRunGivenALaterWaitUntilTime_ThenItWaitsUntilThen(t *testing.T) {
	av := &fakeAvalanche{byLat: map[float64]AvalancheForecast{alta.Latitude: caicYesterday}}
	run := func(now func() time.Time) Report {
		s, _ := newTestServiceWith(
			fakeInvites{emails: []string{"a@example.com"}},
			fakeAccounts{ids: map[string][]string{"a@example.com": {"uid-a"}}},
			fakeAreas{byUser: map[string][]Area{"uid-a": {alta}}},
			&fakeMailer{}, newSentLog(), Options{Now: now, Avalanche: av, SendTimes: allHave(hours(t, "07:00", Zone, "08:00"))},
		)
		report, err := s.Run(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return report
	}
	if r := run(denverAt(7, 45)); r.Waiting != 1 || r.Sent != 0 {
		t.Fatalf("at 07:45 waiting until 08:00: %+v, want waiting", r)
	}
	if r := run(denverAt(8, 0)); r.Sent != 1 || r.Late != 1 {
		t.Fatalf("at 08:00 waiting until 08:00: %+v, want sent late", r)
	}
}

func TestRunGivenTheDaylightSavingDay_ThenTheWaitStillEndsAt0730(t *testing.T) {
	// Clocks jump from 02:00 to 03:00 in Denver on 2027-03-14.
	at := func(hour, minute int) func() time.Time {
		return func() time.Time { return time.Date(2027, 3, 14, hour, minute, 0, 0, denver) }
	}
	// The forecast for 2027-03-13, published the afternoon before it.
	yesterdays := AvalancheForecast{
		Published: time.Date(2027, 3, 12, 16, 30, 0, 0, denver),
		Expires:   time.Date(2027, 3, 13, 16, 30, 0, 0, denver),
	}
	av := &fakeAvalanche{byLat: map[float64]AvalancheForecast{alta.Latitude: yesterdays, berthoud.Latitude: yesterdays}}
	if r, _, _ := avalancheRun(t, av, at(7, 29), newSentLog()); r.Waiting != 1 {
		t.Fatalf("at 07:29: %+v, want waiting", r)
	}
	if r, _, _ := avalancheRun(t, av, at(7, 30), newSentLog()); r.Late != 1 {
		t.Fatalf("at 07:30: %+v, want sent late", r)
	}
}

func TestRunGivenNoZoneOrOffSeason_ThenItSendsWeatherOnlyWithoutWaitingOrANote(t *testing.T) {
	av := &fakeAvalanche{errs: map[float64]error{
		alta.Latitude:     ErrNoAvalanche,
		berthoud.Latitude: fmt.Errorf("off-season: %w", ErrNoAvalanche),
	}}
	report, mailer, _ := avalancheRun(t, av, denverAt(5, 30), newSentLog())
	if want := (Report{Invited: 1, Sent: 1}); report != want {
		t.Fatalf("report %+v, want %+v", report, want)
	}
	if len(mailer.sent) != 1 || strings.Contains(mailer.sent[0].Body, notOutLine) {
		t.Fatalf("sent %+v, want one email with no note", mailer.sent)
	}
}

func TestRunGivenAWaitingRun_ThenTheNextRunSendsOnceTheForecastIsOut(t *testing.T) {
	sent := newSentLog()
	av := &fakeAvalanche{byLat: map[float64]AvalancheForecast{alta.Latitude: caicToday, berthoud.Latitude: caicYesterday}}
	if r, _, _ := avalancheRun(t, av, denverAt(5, 30), sent); r.Waiting != 1 {
		t.Fatalf("first run %+v, want waiting", r)
	}
	av.byLat[berthoud.Latitude] = caicToday
	r, mailer, _ := avalancheRun(t, av, denverAt(5, 45), sent)
	if r.Sent != 1 || r.Late != 0 || len(mailer.sent) != 1 {
		t.Fatalf("second run %+v, sent %d; want one send, not late", r, len(mailer.sent))
	}
}

// caicThreeDaysOld is the newest forecast of a center that last published for 2026-12-24.
var caicThreeDaysOld = AvalancheForecast{
	Published: time.Date(2026, 12, 23, 16, 30, 0, 0, denver),
	Expires:   time.Date(2026, 12, 24, 16, 30, 0, 0, denver),
}

func TestRunGivenACenterWhoseNewestForecastIsThreeDaysOld_ThenItSendsAtOnceWithoutNamingIt(t *testing.T) {
	av := &fakeAvalanche{byLat: map[float64]AvalancheForecast{alta.Latitude: caicToday, berthoud.Latitude: caicThreeDaysOld}}
	report, mailer, _ := avalancheRun(t, av, denverAt(5, 30), newSentLog())
	if want := (Report{Invited: 1, Sent: 1}); report != want {
		t.Fatalf("report %+v, want %+v", report, want)
	}
	if len(mailer.sent) != 1 || strings.Contains(mailer.sent[0].Body+mailer.sent[0].HTML, notOutLine) {
		t.Fatalf("sent %+v, want one email with no note", mailer.sent)
	}
}

func TestRunGivenACenterWithNoForecastAtAll_ThenItSendsAtOnceWithoutNamingIt(t *testing.T) {
	av := &fakeAvalanche{byLat: map[float64]AvalancheForecast{alta.Latitude: caicToday},
		errs: map[float64]error{berthoud.Latitude: fmt.Errorf("zone 12: %w", ErrAvalancheNone)}}
	report, mailer, _ := avalancheRun(t, av, denverAt(5, 30), newSentLog())
	if want := (Report{Invited: 1, Sent: 1}); report != want {
		t.Fatalf("report %+v, want %+v", report, want)
	}
	if len(mailer.sent) != 1 || strings.Contains(mailer.sent[0].Body+mailer.sent[0].HTML, notOutLine) {
		t.Fatalf("sent %+v, want one email with no note", mailer.sent)
	}
}

func TestRunAfterTheWait_ThenTheNoteLeavesOutACenterThatStoppedPublishing(t *testing.T) {
	av := &fakeAvalanche{byLat: map[float64]AvalancheForecast{alta.Latitude: caicYesterday, berthoud.Latitude: caicThreeDaysOld}}
	report, mailer, _ := avalancheRun(t, av, denverAt(7, 30), newSentLog())
	if want := (Report{Invited: 1, Sent: 1, Late: 1}); report != want {
		t.Fatalf("report %+v, want %+v", report, want)
	}
	if len(mailer.sent) != 1 || !strings.Contains(mailer.sent[0].Body, notOutLine+" for Alta.") {
		t.Fatalf("sent %+v, want one email with a note naming Alta only", mailer.sent)
	}
}

// Calm weather would make the area quiet and drop its block, and with it the only line saying the
// center stopped publishing.
func TestRunGivenAStoppedCenterAndCalmWeather_ThenTheAreaKeepsItsBlockAndItsLine(t *testing.T) {
	const since = "No new avalanche forecast since Thu, Dec 24."
	calm := Forecast{Avalanche: Avalanche{Note: since}, Outlook: &Outlook{Snow3d: &SnowSpan{}}}
	mailer := &fakeMailer{}
	s := NewService(
		fakeInvites{emails: []string{"a@example.com"}},
		fakeAccounts{ids: map[string][]string{"a@example.com": {"uid-a"}}},
		fakeAreas{byUser: map[string][]Area{"uid-a": {berthoud}}},
		fakeConditions{byName: map[string]Forecast{berthoud.Name: calm}}, newSentLog(), mailer,
		slog.New(slog.DiscardHandler),
		Options{Now: denverAt(5, 30), SendTimes: waits(t), Avalanche: &fakeAvalanche{byLat: map[float64]AvalancheForecast{berthoud.Latitude: caicThreeDaysOld}}},
	)
	if _, err := s.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(mailer.sent) != 1 {
		t.Fatalf("sent %d, want 1", len(mailer.sent))
	}
	for part, body := range map[string]string{"text": mailer.sent[0].Body, "html": mailer.sent[0].HTML} {
		if !strings.Contains(body, since) || strings.Contains(body, "Quiet today") || strings.Contains(body, notOutLine) {
			t.Errorf("%s: want the area's block with its line and no note:\n%s", part, body)
		}
	}
}

// The clock is 05:30 on 2026-12-27: the forecast for the 26th is waited for, one for the 25th is not.
func TestLikelyThisMorning(t *testing.T) {
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, denver) }
	cases := map[string]struct {
		newest AvalancheForecast
		want   bool
	}{
		"for yesterday, published the afternoon before it": {caicYesterday, true},
		"for yesterday, published that morning":            {AvalancheForecast{at(26, 7, 0), at(27, 7, 0)}, true},
		"for two days ago, published that morning":         {AvalancheForecast{at(25, 7, 0), at(26, 7, 0)}, false},
		"for two days ago, still in force":                 {AvalancheForecast{at(25, 7, 0), at(28, 7, 0)}, false},
		"published at noon two days ago":                   {AvalancheForecast{at(25, 12, 0), at(26, 12, 0)}, false},
		"three days old":                                   {caicThreeDaysOld, false},
		"no publish time, expired yesterday afternoon":     {AvalancheForecast{Expires: at(26, 16, 30)}, true},
		"no publish time, expired the day before that":     {AvalancheForecast{Expires: at(25, 16, 30)}, false},
		"no times": {AvalancheForecast{}, false},
	}
	for name, c := range cases {
		if got := LikelyThisMorning("2026-12-27", c.newest); got != c.want {
			t.Errorf("%s: LikelyThisMorning = %v, want %v", name, got, c.want)
		}
	}
}

func TestRunGivenAPersonAlreadySent_ThenNoLookupIsMadeAndTheyAreNotWaiting(t *testing.T) {
	sent := newSentLog()
	sent.records[Day(denverAt(6, 0)())+" a@example.com"] = true
	av := &fakeAvalanche{errs: map[float64]error{alta.Latitude: errors.New("avalanche.org answered 503")}}
	report, mailer, _ := avalancheRun(t, av, denverAt(6, 0), sent)
	if want := (Report{Invited: 1, AlreadySent: 1}); report != want || av.calls != 0 || len(mailer.sent) != 0 {
		t.Fatalf("report %+v, %d lookups, %d sent; want %+v, none, none", report, av.calls, len(mailer.sent), want)
	}
}

func TestRunGivenASentRecordItCantRead_ThenThePersonIsSkippedAndCountedFailed(t *testing.T) {
	sent := newSentLog()
	sent.sentErr = errors.New("firestore answered 503")
	report, mailer, _ := avalancheRun(t, &fakeAvalanche{}, denverAt(6, 0), sent)
	if want := (Report{Invited: 1, Failed: 1}); report != want || len(mailer.sent) != 0 {
		t.Fatalf("report %+v, %d sent; want %+v and none", report, len(mailer.sent), want)
	}
}

func TestValidFor(t *testing.T) {
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, denver) }
	cases := map[string]struct {
		f    AvalancheForecast
		want bool
	}{
		"published the evening before (fixed clock)": {caicToday, true},
		"yesterday's": {caicYesterday, false},
		"yesterday morning's, still in force at dawn": {AvalancheForecast{at(26, 7, 0), at(27, 7, 0)}, false},
		"this morning's":                       {AvalancheForecast{at(27, 7, 0), at(28, 7, 0)}, true},
		"tomorrow's, published this afternoon": {AvalancheForecast{at(27, 16, 30), at(28, 16, 30)}, false},
		"no publish time":                      {AvalancheForecast{Expires: at(27, 16, 30)}, true},
		"no expiry":                            {AvalancheForecast{Published: at(26, 16, 30)}, false},
		"UTC times, same instants":             {AvalancheForecast{caicToday.Published.UTC(), caicToday.Expires.UTC()}, true},
	}
	for name, c := range cases {
		if got := ValidFor("2026-12-27", c.f); got != c.want {
			t.Errorf("%s: ValidFor = %v, want %v", name, got, c.want)
		}
	}
	if ValidFor("not a day", caicToday) {
		t.Error("a bad day is valid")
	}
}

func TestComposeGivenAreasWhoseForecastIsNotOut_ThenBothPartsNameThemAtTheTop(t *testing.T) {
	msg, err := Compose("a@example.com", []AreaForecast{{Area: berthoud, Forecast: Forecast{NotOut: true}}, {Area: alta, Forecast: Forecast{NotOut: true}}}, sentAt)
	if err != nil {
		t.Fatal(err)
	}
	want := notOutLine + " for Alta, Berthoud Pass. Check your avalanche center before you go."
	for part, body := range map[string]string{"text": msg.Body, "html": msg.HTML} {
		note, first := strings.Index(body, want), strings.Index(body, "Avalanche danger today")
		if note < 0 || note > first {
			t.Errorf("%s: note at %d, first area at %d; want the note first:\n%s", part, note, first, body)
		}
	}
	plain, err := Compose("a@example.com", []AreaForecast{{Area: alta}}, sentAt)
	if err != nil || strings.Contains(plain.Body+plain.HTML, notOutLine) {
		t.Fatalf("err %v; a digest with every forecast has a note:\n%s", err, plain.Body)
	}
}

// unreadService builds a service for one person with Alta and Berthoud, whose forecasts fail for the
// names in errs, at the given time. The conditions' error map is shared, so a test can fix a source
// between runs.
func unreadService(t *testing.T, now func() time.Time, errs map[string]error, mailer *fakeMailer, sent SentLog) (*Service, *bytes.Buffer) {
	var logs bytes.Buffer
	cond := fakeConditions{byName: map[string]Forecast{"Alta": {Summary: "Snow."}, "Berthoud Pass": {Summary: "Wind."}}, errs: errs}
	return NewService(
		fakeInvites{emails: []string{"a@example.com"}},
		fakeAccounts{ids: map[string][]string{"a@example.com": {"uid-a"}}},
		fakeAreas{byUser: map[string][]Area{"uid-a": {alta, berthoud}}},
		cond, sent, mailer, slog.New(slog.NewTextHandler(&logs, nil)), Options{Now: now, SendTimes: waits(t)}), &logs
}

func TestRunGivenAnAreaUnreadBeforeTheWaitEnds_ThenNoEmailGoesTheClaimIsReleasedAndThePersonWaits(t *testing.T) {
	for name, errs := range map[string]map[string]error{
		"one area":  {"Alta": errors.New("osm: 503")},
		"all areas": {"Alta": errors.New("osm: 503"), "Berthoud Pass": errors.New("osm: 503")},
	} {
		t.Run(name, func(t *testing.T) {
			mailer, sent := &fakeMailer{}, newSentLog()
			s, _ := unreadService(t, denverAt(5, 30), errs, mailer, sent)
			report, err := s.Run(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if want := (Report{Invited: 1, Waiting: 1}); report != want {
				t.Fatalf("report %+v, want %+v", report, want)
			}
			if len(mailer.sent) != 0 || len(sent.records) != 0 {
				t.Fatalf("%d sent, records %v; want nothing sent and no claim kept", len(mailer.sent), sent.records)
			}
		})
	}
}

func TestRunGivenASourceRecovers_ThenALaterRunSendsOnce(t *testing.T) {
	errs := map[string]error{"Alta": errors.New("osm: 503")}
	mailer, sent := &fakeMailer{}, newSentLog()
	s, _ := unreadService(t, denverAt(5, 30), errs, mailer, sent)
	if r, _ := s.Run(context.Background()); r.Waiting != 1 || r.Sent != 0 {
		t.Fatalf("first run %+v, want waiting", r)
	}
	delete(errs, "Alta")
	for i := 0; i < 2; i++ {
		if _, err := s.Run(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if len(mailer.sent) != 1 || strings.Contains(mailer.sent[0].Body, failedLine) {
		t.Fatalf("%d sent; want one complete email", len(mailer.sent))
	}
}

func TestRunGivenAnAreaUnreadAfterTheWait_ThenItSendsTheRestAndSaysHowManyWereUnread(t *testing.T) {
	mailer, sent := &fakeMailer{}, newSentLog()
	s, logs := unreadService(t, denverAt(8, 0), map[string]error{"Alta": errors.New("osm: 503")}, mailer, sent)
	report, err := s.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if report.Sent != 1 || report.Waiting != 0 || report.AreasUnread != 1 || report.Failed != 0 {
		t.Fatalf("report %+v, want one sent with one area unread", report)
	}
	if len(mailer.sent) != 1 || !strings.Contains(mailer.sent[0].Body, "Wind.") || !strings.Contains(mailer.sent[0].Body, failedLine) {
		t.Fatalf("sent %+v, want the readable area and a note for the other", mailer.sent)
	}
	if !strings.Contains(logs.String(), "areas_unread=1") {
		t.Fatalf("logs %q, want the unread count", logs.String())
	}
}

func TestRunGivenAnAreaWhoseLookupFailsBeforeTheWaitEnds_ThenThePersonWaitsWithNoClaimAndNoForecastRead(t *testing.T) {
	reads := 0
	mailer, sent := &fakeMailer{}, newSentLog()
	now := denverAt(5, 30)
	cond := fakeConditions{
		byName:   map[string]Forecast{"Alta": {Summary: "Snow."}, "Berthoud Pass": {Summary: "Wind."}},
		notReady: map[string]error{"Alta": errors.New("osm: 503")},
		hook:     func() { reads++ },
	}
	s := NewService(
		fakeInvites{emails: []string{"a@example.com"}},
		fakeAccounts{ids: map[string][]string{"a@example.com": {"uid-a"}}},
		fakeAreas{byUser: map[string][]Area{"uid-a": {alta, berthoud}}},
		cond, sent, mailer, slog.New(slog.DiscardHandler), Options{Now: func() time.Time { return now() }, SendTimes: waits(t)})
	// A failure that lasts all morning: every run before the cutoff waits and reads no forecast.
	for range 3 {
		report, err := s.Run(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if want := (Report{Invited: 1, Waiting: 1}); report != want {
			t.Fatalf("report %+v, want %+v", report, want)
		}
	}
	if reads != 0 || sent.releases != 0 || len(sent.records) != 0 || len(mailer.sent) != 0 {
		t.Fatalf("%d reads, %d releases, records %v, %d sent; want none", reads, sent.releases, sent.records, len(mailer.sent))
	}
	// At the cutoff the email goes out.
	now = denverAt(7, 30)
	if report, err := s.Run(context.Background()); err != nil || report.Sent != 1 {
		t.Fatalf("report %+v, err %v; want one sent at the cutoff", report, err)
	}
}

func TestRunGivenAnUnreadAreaAndAFailedRelease_ThenThePersonCountsAsFailedNotWaiting(t *testing.T) {
	mailer, sent := &fakeMailer{}, newSentLog()
	sent.releaseErr = errors.New("firestore: 503")
	s, _ := unreadService(t, denverAt(5, 30), map[string]error{"Alta": errors.New("bad bundle")}, mailer, sent)
	report, err := s.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := (Report{Invited: 1, Failed: 1}); report != want {
		t.Fatalf("report %+v, want %+v", report, want)
	}
}

func TestRunGivenAPersonWhoseReadFailsAheadOfAHealthyOne_ThenTheSendCapStillReachesTheHealthyOne(t *testing.T) {
	mailer, sent := &fakeMailer{}, newSentLog()
	s := NewService(
		fakeInvites{emails: []string{"a@example.com", "b@example.com"}},
		fakeAccounts{ids: map[string][]string{"a@example.com": {"uid-a"}, "b@example.com": {"uid-b"}}},
		fakeAreas{byUser: map[string][]Area{"uid-a": {alta}, "uid-b": {berthoud}}},
		fakeConditions{byName: map[string]Forecast{"Berthoud Pass": {Summary: "Wind."}}, errs: map[string]error{"Alta": errors.New("bad bundle")}},
		sent, mailer, slog.New(slog.DiscardHandler), Options{Now: denverAt(5, 30), SendTimes: waits(t), SendCap: 1})
	report, err := s.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := (Report{Invited: 2, Sent: 1, Waiting: 1}); report != want {
		t.Fatalf("report %+v, want %+v", report, want)
	}
}

// A new summary costs money (MEDI-782), so it is asked for only once the email is sure to go.
func TestRunAsksForSummariesOnlyForAnEmailAboutToBeSent(t *testing.T) {
	past := map[float64]AvalancheForecast{alta.Latitude: caicToday, berthoud.Latitude: caicYesterday}
	unread := map[string]error{"Alta": errors.New("nac: 503")}
	for name, c := range map[string]struct {
		now       func() time.Time
		avalanche map[float64]AvalancheForecast
		errs      map[string]error
		sent      bool // today's email is already out
		want      []string
	}{
		"every forecast is out":                 {now: denverAt(5, 30), want: []string{"Alta", "Berthoud Pass"}},
		"waiting for an avalanche forecast":     {now: denverAt(5, 30), avalanche: past},
		"an unread area before the cutoff":      {now: denverAt(5, 30), errs: unread},
		"an unread area at the cutoff":          {now: denverAt(7, 30), errs: unread, want: []string{"Berthoud Pass"}},
		"an avalanche forecast late, at cutoff": {now: denverAt(7, 30), avalanche: past, want: []string{"Alta", "Berthoud Pass"}},
		"today's email already sent":            {now: denverAt(5, 30), sent: true},
	} {
		t.Run(name, func(t *testing.T) {
			var asked []string
			cond := fakeConditions{errs: c.errs, asked: func(area string) { asked = append(asked, area) }}
			sent := newSentLog()
			if c.sent {
				sent.records[Day(c.now())+" a@example.com"] = true
			}
			s := NewService(fakeInvites{emails: []string{"a@example.com"}},
				fakeAccounts{ids: map[string][]string{"a@example.com": {"uid-a"}}},
				fakeAreas{byUser: map[string][]Area{"uid-a": {alta, berthoud}}},
				cond, sent, &fakeMailer{}, slog.New(slog.DiscardHandler),
				Options{Now: c.now, SendTimes: waits(t), Avalanche: &fakeAvalanche{byLat: c.avalanche}})
			if _, err := s.Run(context.Background()); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(asked, c.want) {
				t.Errorf("asked for %q, want %q", asked, c.want)
			}
		})
	}
}

func TestRunGivenAStopWhileItAsksForASummary_ThenTheEmailStillGoes(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	inv, acc, ar := threeUsers()
	mailer, sent := &fakeMailer{}, newSentLog()
	s, _ := newTestServiceCond(inv, acc, ar, fakeConditions{asked: func(string) { stop() }}, mailer, sent)
	report, err := s.Run(ctx)
	if !errors.Is(err, context.Canceled) || report.Sent != 1 || len(mailer.sent) != 1 || sent.releases != 0 {
		t.Fatalf("err = %v, report %+v, %d sent; want the first person's email sent and no other", err, report, len(mailer.sent))
	}
}

// off is the area with its daily email turned off.
func off(a Area) Area {
	a.EmailOff = true
	return a
}

// askedConditions records the areas whose forecast, point or summary the run asks for.
type askedConditions struct{ asked map[string]bool }

func (c askedConditions) Ready(_ context.Context, a Area) error {
	c.asked[a.Name] = true
	return nil
}

func (c askedConditions) For(_ context.Context, a Area) (Forecast, error) {
	c.asked[a.Name] = true
	return quietForecast(), nil
}

func (c askedConditions) Summary(_ context.Context, a Area) (string, time.Time) {
	c.asked[a.Name] = true
	return "", time.Time{}
}

// choicesRun is one run at now for one person, whose accounts have the areas given. Only
// Berthoud Pass has an avalanche zone, and its newest forecast is yesterday's, so before the cutoff an
// email goes only when the run doesn't wait for it.
func choicesRun(t *testing.T, now func() time.Time, accounts ...[]Area) (Report, *fakeMailer, map[string]bool, *fakeAvalanche, string) {
	t.Helper()
	ids, byUser := []string{}, map[string][]Area{}
	for i, list := range accounts {
		id := fmt.Sprint("uid-", i)
		ids = append(ids, id)
		byUser[id] = list
	}
	mailer, asked, logs := &fakeMailer{}, map[string]bool{}, &bytes.Buffer{}
	av := &fakeAvalanche{byLat: map[float64]AvalancheForecast{berthoud.Latitude: caicYesterday}}
	s := NewService(fakeInvites{emails: []string{"a@example.com"}}, fakeAccounts{ids: map[string][]string{"a@example.com": ids}},
		fakeAreas{byUser: byUser}, askedConditions{asked}, newSentLog(), mailer, slog.New(slog.NewTextHandler(logs, nil)),
		Options{Now: now, Avalanche: av, SendTimes: waits(t)})
	report, err := s.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return report, mailer, asked, av, logs.String()
}

func TestRunGivenAnAreaWithItsEmailOff_ThenItIsNeitherMentionedNorFetchedNorWaitedFor(t *testing.T) {
	report, mailer, asked, av, _ := choicesRun(t, denverAt(5, 30), []Area{alta, off(berthoud)})
	if want := (Report{Invited: 1, Sent: 1}); report != want || len(mailer.sent) != 1 {
		t.Fatalf("report %+v, want %+v", report, want)
	}
	msg := mailer.sent[0]
	for name, part := range map[string]string{"subject": msg.Subject, "text": msg.Body, "html": msg.HTML} {
		if strings.Contains(part, "Berthoud") {
			t.Errorf("the %s names the area:\n%s", name, part)
		}
	}
	// The opening line must not say the person has only the areas shown.
	for name, part := range map[string]string{"text": msg.Body, "html": msg.HTML} {
		if !strings.Contains(part, "This email covers 1 of your saved areas.") || !strings.Contains(part, "Quiet today: Alta.") {
			t.Errorf("the %s part lacks the count or the quiet line:\n%s", name, part)
		}
	}
	if asked["Berthoud Pass"] || !asked["Alta"] || av.calls != 1 {
		t.Errorf("asked for %v with %d avalanche lookups, want Alta alone", asked, av.calls)
	}
}

func TestRunGivenEveryAreaWithItsEmailOff_ThenNothingGoesAndNothingFailed(t *testing.T) {
	report, mailer, asked, av, _ := choicesRun(t, denverAt(7, 30), []Area{off(alta)}, []Area{off(berthoud)})
	if want := (Report{Invited: 1, AllOff: 1}); report != want {
		t.Errorf("report %+v, want %+v", report, want)
	}
	if len(mailer.sent) != 0 || len(asked) != 0 || av.calls != 0 {
		t.Errorf("%d emails, asked for %v, %d avalanche lookups; want none", len(mailer.sent), asked, av.calls)
	}
}

func TestRunGivenTwoAccountsWithOneEmail_ThenAnAreaEitherHasOnIsInItOnce(t *testing.T) {
	report, mailer, _, _, _ := choicesRun(t, denverAt(7, 30), []Area{off(alta), off(berthoud)}, []Area{alta})
	if report.Sent != 1 || len(mailer.sent) != 1 {
		t.Fatalf("report %+v, want one email", report)
	}
	body := mailer.sent[0].Body
	if strings.Count(body, "\nAlta\n") != 1 || strings.Contains(body, "Berthoud") {
		t.Errorf("want Alta once and no Berthoud Pass:\n%s", body)
	}
}

func TestRunGivenAChoiceThatCannotBeRead_ThenEveryAreaIsInTheEmailAndItIsLogged(t *testing.T) {
	unread := alta
	unread.ChoiceUnread = true
	report, mailer, _, _, logs := choicesRun(t, denverAt(7, 30), []Area{unread}, []Area{off(berthoud)})
	if report.Sent != 1 || len(mailer.sent) != 1 {
		t.Fatalf("report %+v, want one email", report)
	}
	if body := mailer.sent[0].Body; !strings.Contains(body, "You have 2 saved areas in Medi.") || !strings.Contains(body, "Alta") || !strings.Contains(body, "Berthoud Pass") {
		t.Errorf("want every area:\n%s", body)
	}
	if !strings.Contains(logs, "could not read the daily email choices") || strings.Contains(logs, "a@example.com") {
		t.Errorf("logs %q, want the failure with no email address", logs)
	}
}

// sendTimes is what each account saved, by user ID; an account in errs can't be read.
type sendTimes struct {
	saved map[string]morningemail.Settings
	errs  map[string]error
}

func (s sendTimes) Get(_ context.Context, userID string) (morningemail.Settings, bool, error) {
	settings, ok := s.saved[userID]
	return settings, ok, s.errs[userID]
}

// undated is askedConditions for forecasts with no avalanche part, whose blocks say nothing of its day.
type undated struct{ askedConditions }

func (c undated) For(ctx context.Context, a Area) (Forecast, error) {
	_, err := c.askedConditions.For(ctx, a)
	return Forecast{}, err
}

// timesRun is one run at now for a@example.com, whose accounts are ids, with Alta and Berthoud Pass saved on
// each. Berthoud's newest avalanche forecast is yesterday's, so an email that waits doesn't go.
func timesRun(t *testing.T, now time.Time, times SendTimes, sent SentLog, ids ...string) (Report, *fakeMailer, map[string]bool, *fakeAvalanche, string) {
	t.Helper()
	byUser := map[string][]Area{}
	for _, id := range ids {
		byUser[id] = []Area{alta, berthoud}
	}
	mailer, asked, logs := &fakeMailer{}, map[string]bool{}, &bytes.Buffer{}
	av := &fakeAvalanche{byLat: map[float64]AvalancheForecast{berthoud.Latitude: caicYesterday}}
	s := NewService(fakeInvites{emails: []string{"a@example.com"}}, fakeAccounts{ids: map[string][]string{"a@example.com": ids}},
		fakeAreas{byUser: byUser}, undated{askedConditions{asked}}, sent, mailer, slog.New(slog.NewTextHandler(logs, nil)),
		Options{Now: func() time.Time { return now }, Avalanche: av, SendTimes: times})
	report, err := s.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return report, mailer, asked, av, logs.String()
}

func TestRunGivenNoSavedSendTime_ThenItSendsFrom0600InDenverWithoutWaiting(t *testing.T) {
	for clock, want := range map[string]Report{
		"05:59": {Invited: 1, NotDue: 1},
		"06:00": {Invited: 1, Sent: 1, Late: 1},
		"12:00": {Invited: 1, Sent: 1, Late: 1}, // six hours late
		"12:01": {Invited: 1, NotDue: 1},
	} {
		at, err := time.ParseInLocation("2006-01-02 15:04", "2026-12-27 "+clock, denver)
		if err != nil {
			t.Fatal(err)
		}
		for name, times := range map[string]SendTimes{"nothing saved": sendTimes{}, "no store": nil} {
			report, mailer, asked, av, _ := timesRun(t, at, times, newSentLog(), "uid-1")
			if report != want || len(mailer.sent) != want.Sent {
				t.Errorf("%s, %s: report %+v, want %+v", clock, name, report, want)
			}
			if want.Sent == 1 && !strings.Contains(mailer.sent[0].Body, notOutLine) {
				t.Errorf("%s, %s: the email has no note about the missing forecast", clock, name)
			}
			if report.NobodyDue() != (want.NotDue == 1) || want.NotDue == 1 && (len(asked) != 0 || av.calls != 0) {
				t.Errorf("%s, %s: nobody due %v, asked for %v, %d avalanche lookups", clock, name, report.NobodyDue(), asked, av.calls)
			}
		}
	}
}

func TestRunGivenOnePersonNotDue_ThenOnlyTheOthersForecastIsAskedFor(t *testing.T) {
	asked, mailer := map[string]bool{}, &fakeMailer{}
	times := sendTimes{saved: map[string]morningemail.Settings{"uid-b": hours(t, "08:00", Zone, "")}}
	s := NewService(fakeInvites{emails: []string{"a@example.com", "b@example.com"}},
		fakeAccounts{ids: map[string][]string{"a@example.com": {"uid-a"}, "b@example.com": {"uid-b"}}},
		fakeAreas{byUser: map[string][]Area{"uid-a": {alta}, "uid-b": {berthoud}}}, askedConditions{asked}, newSentLog(), mailer,
		slog.New(slog.DiscardHandler), Options{Now: denverAt(7, 0), SendTimes: times})
	report, err := s.Run(context.Background())
	if want := (Report{Invited: 2, Sent: 1, NotDue: 1}); err != nil || report != want || report.NobodyDue() {
		t.Fatalf("report %+v, err %v; want %+v", report, err, want)
	}
	if len(mailer.sent) != 1 || mailer.sent[0].To != "a@example.com" || !asked["Alta"] || asked["Berthoud Pass"] {
		t.Errorf("sent %+v, asked for %v; want a's email and Alta alone", mailer.sent, asked)
	}
}

func TestRunGivenAWaitUntilTime_ThenItWaitsInThatZoneAndThenSendsWithTheNote(t *testing.T) {
	// 06:30 to 07:15 in Los Angeles is 07:30 to 08:15 in Denver.
	times := sendTimes{saved: map[string]morningemail.Settings{"uid-1": hours(t, "06:30", "America/Los_Angeles", "07:15")}}
	for _, c := range []struct {
		now  func() time.Time
		want Report
	}{
		{denverAt(7, 29), Report{Invited: 1, NotDue: 1}},
		{denverAt(7, 30), Report{Invited: 1, Waiting: 1}},
		{denverAt(8, 14), Report{Invited: 1, Waiting: 1}},
		{denverAt(8, 15), Report{Invited: 1, Sent: 1, Late: 1}},
	} {
		if report, _, _, _, _ := timesRun(t, c.now(), times, newSentLog(), "uid-1"); report != c.want {
			t.Errorf("at %s: report %+v, want %+v", c.now().Format("15:04"), report, c.want)
		}
	}
}

// At 06:30 on the 28th in Auckland it is still the 27th in Denver, and its next morning begins on Denver's 28th.
func TestRunGivenAZoneAheadOfDenver_ThenTheRecordAndTheDayAreThePersonsOwn(t *testing.T) {
	zone, err := time.LoadLocation("Pacific/Auckland")
	if err != nil {
		t.Fatal(err)
	}
	times, sent := sendTimes{saved: map[string]morningemail.Settings{"uid-1": hours(t, "06:30", "Pacific/Auckland", "")}}, newSentLog()
	first := time.Date(2026, 12, 28, 6, 30, 0, 0, zone)
	for i, want := range []struct {
		now time.Time
		Report
	}{
		{first, Report{Invited: 1, Sent: 1, Late: 1}},
		{first.Add(5 * time.Hour), Report{Invited: 1, AlreadySent: 1}},
		{first.Add(24 * time.Hour), Report{Invited: 1, Sent: 1}},
	} {
		report, mailer, _, _, _ := timesRun(t, want.now, times, sent, "uid-1")
		if report != want.Report {
			t.Errorf("run %d: report %+v, want %+v", i, report, want.Report)
		}
		if day := want.now.Format(time.DateOnly); report.Sent == 1 && (mailer.sent[0].Day != day || !sent.records[day+" a@example.com"]) {
			t.Errorf("run %d: the email's day is %s and the records %v, want %s", i, mailer.sent[0].Day, sent.records, day)
		}
	}
}

func TestRunGivenTwoAccountsWithOneEmail_ThenTheEarlierSavedSendTimeCounts(t *testing.T) {
	late, early := hours(t, "08:00", Zone, ""), hours(t, "07:30", "America/New_York", "") // 05:30 in Denver
	for name, c := range map[string]struct {
		saved map[string]morningemail.Settings
		now   func() time.Time
		sent  int
	}{
		"before the earlier one":                 {map[string]morningemail.Settings{"uid-1": late, "uid-2": early}, denverAt(5, 29), 0},
		"at the earlier one":                     {map[string]morningemail.Settings{"uid-1": late, "uid-2": early}, denverAt(5, 30), 1},
		"in the other order":                     {map[string]morningemail.Settings{"uid-1": early, "uid-2": late}, denverAt(5, 30), 1},
		"one saved none, before the saved one's": {map[string]morningemail.Settings{"uid-2": late}, denverAt(7, 59), 0},
		"one saved none, at the saved one's":     {map[string]morningemail.Settings{"uid-2": late}, denverAt(8, 0), 1},
	} {
		if report, _, _, _, _ := timesRun(t, c.now(), sendTimes{saved: c.saved}, newSentLog(), "uid-1", "uid-2"); report.Sent != c.sent {
			t.Errorf("%s: report %+v, want %d sent", name, report, c.sent)
		}
	}
}

func TestRunGivenASendTimeThatCannotBeRead_ThenTheDefaultCountsAndItIsLogged(t *testing.T) {
	times := sendTimes{saved: map[string]morningemail.Settings{"uid-1": hours(t, "09:00", Zone, "")}, errs: map[string]error{"uid-2": errors.New("firestore answered 503")}}
	for _, c := range []struct {
		now  func() time.Time
		sent int
	}{{denverAt(5, 59), 0}, {denverAt(6, 0), 1}} {
		report, _, _, _, logs := timesRun(t, c.now(), times, newSentLog(), "uid-1", "uid-2")
		if report.Sent != c.sent || report.Failed != 0 {
			t.Errorf("at %s: report %+v, want %d sent and none failed", c.now().Format("15:04"), report, c.sent)
		}
		if !strings.Contains(logs, "could not read the send time") || !strings.Contains(logs, "firestore answered 503") || strings.Contains(logs, "a@example.com") {
			t.Errorf("logs %q, want the failure with no email address", logs)
		}
	}
}

func TestCollectionHour_ThenFrom0700To0800InDenver(t *testing.T) {
	denver, err := time.LoadLocation("America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	// A winter day and a summer one: it is the clock in Denver, not a UTC hour.
	for _, month := range []time.Month{time.January, time.July} {
		for clock, want := range map[string]bool{"06:59": false, "07:00": true, "07:59": true, "08:00": false, "14:00": false} {
			at, err := time.ParseInLocation("2006-01-02 15:04", time.Date(2027, month, 15, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)+" "+clock, denver)
			if err != nil {
				t.Fatal(err)
			}
			if got := CollectionHour(at.UTC()); got != want {
				t.Errorf("%s %s: %v, want %v", month, clock, got, want)
			}
		}
	}
}
