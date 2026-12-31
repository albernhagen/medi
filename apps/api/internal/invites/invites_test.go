package invites

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"medi/internal/auth"
	"medi/internal/digest"
)

type fakeStore struct {
	emails []string
	days   map[string]string
	caic   map[string]bool
	adds   int
	lists  int
	err    error
	// setErr fails only SetReadsCAIC: the list still reads.
	setErr error
}

func (f *fakeStore) Add(_ context.Context, email string) error {
	if f.err != nil {
		return f.err
	}
	f.adds++
	f.emails = append(f.emails, email)
	return nil
}

func (f *fakeStore) Remove(_ context.Context, email string) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	at := slices.Index(f.emails, email)
	if at < 0 {
		return false, nil
	}
	f.emails = slices.Delete(f.emails, at, at+1)
	delete(f.caic, email)
	return true, nil
}

func (f *fakeStore) People(context.Context) ([]auth.Invite, error) {
	f.lists++
	var people []auth.Invite
	for _, email := range f.emails {
		people = append(people, auth.Invite{Email: email, LastUsedOn: f.days[email], ReadsCAIC: f.caic[email]})
	}
	return people, f.err
}

func (f *fakeStore) SetReadsCAIC(_ context.Context, email string, on bool) error {
	if f.setErr != nil {
		return f.setErr
	}
	if f.caic == nil {
		f.caic = map[string]bool{}
	}
	f.caic[email] = on
	return nil
}

type fakeMailer struct {
	sent []digest.Message
	err  error
}

func (f *fakeMailer) Send(_ context.Context, msg digest.Message) error {
	f.sent = append(f.sent, msg)
	return f.err
}

func newTestService(store *fakeStore, mailer Mailer) (*Service, *bytes.Buffer) {
	logs := &bytes.Buffer{}
	return NewService(Options{Store: store, Mailer: mailer, PublicURL: "https://medi.example", Logger: slog.New(slog.NewTextHandler(logs, nil))}), logs
}

func TestInvite_GivenANewEmail_ThenAddsItAndSendsOneWelcomeWithTheAddressAndLink(t *testing.T) {
	store, mailer := &fakeStore{}, &fakeMailer{}
	s, _ := newTestService(store, mailer)
	email, welcome, err := s.Invite(context.Background(), " Friend@Example.com ")
	if err != nil || email != "friend@example.com" || welcome != WelcomeSent {
		t.Fatalf("Invite = %q, %q, %v", email, welcome, err)
	}
	if !slices.Equal(store.emails, []string{"friend@example.com"}) || len(mailer.sent) != 1 {
		t.Fatalf("emails = %v, sent = %d", store.emails, len(mailer.sent))
	}
	msg := mailer.sent[0]
	if msg.To != "friend@example.com" || msg.Subject != "You're invited to Medi" {
		t.Errorf("message to %q, subject %q", msg.To, msg.Subject)
	}
	for part, body := range map[string]string{"text": msg.Body, "html": msg.HTML} {
		for _, want := range []string{"friend@example.com", "https://medi.example", "Sign in with Google"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s part has no %q:\n%s", part, want, body)
			}
		}
	}
}

func TestInvite_GivenSomeoneAlreadyInvited_ThenOnlySendsTheWelcomeAgain(t *testing.T) {
	store, mailer := &fakeStore{emails: []string{"friend@example.com"}}, &fakeMailer{}
	s, _ := newTestService(store, mailer)
	if _, welcome, err := s.Invite(context.Background(), "friend@example.com"); err != nil || welcome != WelcomeSent {
		t.Fatalf("welcome = %q, err = %v", welcome, err)
	}
	if store.adds != 0 || len(mailer.sent) != 1 {
		t.Errorf("adds = %d, sent = %d, want 0 and 1", store.adds, len(mailer.sent))
	}
}

func TestInvite_GivenTheEmailIsNotSent_ThenTheInviteStandsAndTheOutcomeSaysWhy(t *testing.T) {
	for name, tc := range map[string]struct {
		mailer Mailer
		want   Welcome
	}{
		"no mail settings":     {nil, WelcomeOff},
		"daily cap used up":    {&fakeMailer{err: fmt.Errorf("x: %w", digest.ErrDailyLimit)}, WelcomeDailyLimit},
		"provider refused":     {&fakeMailer{err: errors.New("resend answered 403")}, WelcomeFailed},
		"sent a moment before": {&fakeMailer{err: fmt.Errorf("x: %w", digest.ErrAlreadySent)}, WelcomeSent},
	} {
		t.Run(name, func(t *testing.T) {
			store := &fakeStore{}
			s, logs := newTestService(store, tc.mailer)
			_, welcome, err := s.Invite(context.Background(), "friend@example.com")
			if err != nil || welcome != tc.want {
				t.Errorf("welcome = %q, err = %v, want %q", welcome, err, tc.want)
			}
			if len(store.emails) != 1 {
				t.Error("the invite did not stand")
			}
			if strings.Contains(logs.String(), "example.com") {
				t.Errorf("the log holds the address: %s", logs)
			}
		})
	}
}

func TestInvite_GivenABadEmailAFullListOrNoStore_ThenNothingIsAddedOrSent(t *testing.T) {
	full := make([]string, MaxInvites)
	for i := range full {
		full[i] = fmt.Sprintf("p%d@example.com", i)
	}
	for name, tc := range map[string]struct {
		store *fakeStore
		email string
		want  error
	}{
		"not an address": {&fakeStore{}, "nobody", auth.ErrInvalidEmail},
		"with a name":    {&fakeStore{}, "Friend <friend@example.com>", auth.ErrInvalidEmail},
		"full list":      {&fakeStore{emails: full}, "friend@example.com", ErrLimitReached},
		"store down":     {&fakeStore{err: errors.New("firestore answered 503")}, "friend@example.com", auth.ErrInvitesUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			mailer := &fakeMailer{}
			s, _ := newTestService(tc.store, mailer)
			_, _, err := s.Invite(context.Background(), tc.email)
			if !errors.Is(err, tc.want) || strings.Contains(err.Error(), tc.email) {
				t.Errorf("err = %v, want %v without the address", err, tc.want)
			}
			if tc.store.adds != 0 || len(mailer.sent) != 0 {
				t.Errorf("adds = %d, sent = %d, want none", tc.store.adds, len(mailer.sent))
			}
		})
	}
}

func TestRemove_GivenTheOwnersOwnEmail_ThenRefusesAndChangesNothing(t *testing.T) {
	store := &fakeStore{emails: []string{"owner@example.com", "friend@example.com"}}
	s, _ := newTestService(store, nil)
	if err := s.Remove(context.Background(), "Owner@example.com", " OWNER@example.com"); !errors.Is(err, ErrOwnInvite) {
		t.Errorf("err = %v, want ErrOwnInvite", err)
	}
	if len(store.emails) != 2 {
		t.Errorf("emails = %v, want unchanged", store.emails)
	}
	for _, email := range []string{"friend@example.com", "friend@example.com"} { // the second is already gone
		if err := s.Remove(context.Background(), "owner@example.com", email); err != nil {
			t.Errorf("err = %v", err)
		}
	}
	if !slices.Equal(store.emails, []string{"owner@example.com"}) {
		t.Errorf("emails = %v", store.emails)
	}
}

func TestList_GivenInvites_ThenAlphabeticalEachWithTheirOwnDay(t *testing.T) {
	s, _ := newTestService(&fakeStore{emails: []string{"b@example.com", "a@example.com"}, days: map[string]string{"b@example.com": "2026-12-30"}}, nil)
	want := []Person{{auth.Invite{Email: "a@example.com"}, CAICOff}, {auth.Invite{Email: "b@example.com", LastUsedOn: "2026-12-30"}, CAICOff}}
	if people, err := s.List(context.Background()); err != nil || !slices.Equal(people, want) {
		t.Errorf("List = %v, %v, want %v", people, err, want)
	}
}

func TestSendWelcome_GivenSomeoneNoLongerInvited_ThenAddsAndSendsNothing(t *testing.T) {
	store, mailer := &fakeStore{emails: []string{"friend@example.com"}}, &fakeMailer{}
	s, _ := newTestService(store, mailer)
	if _, welcome, err := s.SendWelcome(context.Background(), "friend@example.com"); err != nil || welcome != WelcomeSent {
		t.Errorf("someone on the list: welcome = %q, err = %v", welcome, err)
	}
	if _, _, err := s.SendWelcome(context.Background(), "removed@example.com"); !errors.Is(err, ErrNotInvited) {
		t.Errorf("err = %v, want ErrNotInvited", err)
	}
	if store.adds != 0 || len(mailer.sent) != 1 {
		t.Errorf("adds = %d, sent = %d, want 0 and 1", store.adds, len(mailer.sent))
	}
}

type memoryCounter map[string]int

func (m memoryCounter) Take(_ context.Context, day string, limit int) (int, error) {
	if m[day] >= limit {
		return m[day], digest.ErrDailyLimit
	}
	m[day]++
	return m[day], nil
}

func TestSendCounter_GivenManyWelcomes_ThenTheDigestKeepsTheRestOfTheDaysEmails(t *testing.T) {
	const day, sharedCap = "2026-12-30", 50
	shared := memoryCounter{}
	welcomes := NewSendCounter(memoryCounter{}, shared)
	sent := 0
	for range sharedCap {
		if _, err := welcomes.Take(context.Background(), day, sharedCap); err == nil {
			sent++
		} else if !errors.Is(err, digest.ErrDailyLimit) {
			t.Fatal(err)
		}
	}
	if sent != MaxWelcomesPerDay || shared[day] != MaxWelcomesPerDay {
		t.Errorf("sent = %d, shared count = %d, want %d of each", sent, shared[day], MaxWelcomesPerDay)
	}
	shared[day] = sharedCap
	if _, err := NewSendCounter(memoryCounter{}, shared).Take(context.Background(), day, sharedCap); !errors.Is(err, digest.ErrDailyLimit) {
		t.Errorf("past the shared cap: err = %v", err)
	}
}
