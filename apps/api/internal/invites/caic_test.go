package invites

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"testing"
	"time"

	"medi/internal/auth"
)

const (
	owner  = "owner@example.com"
	friend = "friend@example.com"
)

// newCAICService returns a service whose clock is *now and whose setting names these readers.
func newCAICService(store Store, now *time.Time, setting ...string) *Service {
	return NewService(Options{Store: store, CAICReaders: setting, Now: func() time.Time { return *now }, Logger: slog.New(slog.DiscardHandler)})
}

func accessOf(t *testing.T, s *Service) map[string]CAICAccess {
	t.Helper()
	people, err := s.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	access := map[string]CAICAccess{}
	for _, p := range people {
		access[p.Email] = p.CAIC
	}
	return access
}

func TestReadsCAIC_GivenTheOwnersChoiceChanges_ThenItFollowsWithin60Seconds(t *testing.T) {
	ctx, now := context.Background(), time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	store := &fakeStore{emails: []string{owner, friend}}
	s := newCAICService(store, &now, owner)
	expect := func(when string, want bool) {
		t.Helper()
		if got, err := s.ReadsCAIC(ctx, " Friend@Example.com "); err != nil || got != want {
			t.Errorf("%s: ReadsCAIC = %v, %v, want %v", when, got, err, want)
		}
	}
	expect("before", false)
	for _, on := range []bool{true, false} {
		if err := s.SetCAIC(ctx, "Friend@example.com", on); err != nil {
			t.Fatal(err)
		}
		now = now.Add(60 * time.Second)
		expect(fmt.Sprintf("60 seconds after on = %v", on), on)
	}
	lists := store.lists
	expect("again at once", false)
	if store.lists != lists {
		t.Error("a second request within 60 seconds read the list again")
	}
}

func TestReadsCAIC_GivenTheSettingNamesThePerson_ThenYesWithoutReadingTheStore(t *testing.T) {
	now := time.Now()
	store := &fakeStore{err: errors.New("firestore answered Unavailable")}
	s := newCAICService(store, &now, owner)
	if got, err := s.ReadsCAIC(context.Background(), " Owner@example.com"); err != nil || !got || store.lists != 0 {
		t.Errorf("ReadsCAIC = %v, %v after %d reads, want yes after none", got, err, store.lists)
	}
	if got, err := s.ReadsCAIC(context.Background(), ""); err != nil || got {
		t.Errorf("no email: ReadsCAIC = %v, %v", got, err)
	}
}

func TestReadsCAIC_GivenTheChoicesCantBeRead_ThenNoWithAnErrorAndTheNextRequestTriesAgain(t *testing.T) {
	now := time.Now()
	store := &fakeStore{emails: []string{friend}, caic: map[string]bool{friend: true}, err: errors.New("firestore answered Unavailable")}
	s := newCAICService(store, &now)
	if got, err := s.ReadsCAIC(context.Background(), friend); got || !errors.Is(err, auth.ErrInvitesUnavailable) || strings.Contains(err.Error(), "@") {
		t.Errorf("ReadsCAIC = %v, %v, want no and an error without the address", got, err)
	}
	store.err = nil
	if got, err := s.ReadsCAIC(context.Background(), friend); err != nil || !got {
		t.Errorf("once it can be read: ReadsCAIC = %v, %v", got, err)
	}
}

func TestSetCAIC_GivenTheLimit_ThenRefusesOneMoreCountingTheSetting(t *testing.T) {
	ctx, now := context.Background(), time.Now()
	// The setting's second reader isn't invited, and still takes a place.
	for name, setting := range map[string][]string{
		"one named":                {owner},
		"two named, one uninvited": {owner, "elsewhere@example.com"},
		"one named twice":          {owner, owner},
	} {
		t.Run(name, func(t *testing.T) {
			places := map[string]int{"one named": 2, "two named, one uninvited": 1, "one named twice": 2}[name]
			store := &fakeStore{emails: []string{owner}}
			for i := range places + 1 {
				store.emails = append(store.emails, fmt.Sprintf("p%d@example.com", i))
			}
			s := newCAICService(store, &now, setting...)
			for i := range places {
				if err := s.SetCAIC(ctx, fmt.Sprintf("p%d@example.com", i), true); err != nil {
					t.Fatalf("reader %d: err = %v", i, err)
				}
			}
			last := fmt.Sprintf("p%d@example.com", places)
			if err := s.SetCAIC(ctx, last, true); !errors.Is(err, ErrCAICLimit) || store.caic[last] {
				t.Errorf("one too many: err = %v, stored = %v", err, store.caic[last])
			}
			if err := s.SetCAIC(ctx, "p0@example.com", true); err != nil {
				t.Errorf("someone already on, at the limit: err = %v", err)
			}
			if err := s.SetCAIC(ctx, "p0@example.com", false); err != nil {
				t.Fatal(err)
			}
			if err := s.SetCAIC(ctx, last, true); err != nil {
				t.Errorf("once there is a place: err = %v", err)
			}
		})
	}
}

// The setting can grow after the owner's choices, and two choices can race: the limit holds anyway.
func TestList_GivenMoreChosenThanTheLimit_ThenOnlyThreeReadAndTheRestSaySo(t *testing.T) {
	ctx, now := context.Background(), time.Now()
	store := &fakeStore{emails: []string{"c@example.com", "b@example.com", owner, "a@example.com"},
		caic: map[string]bool{"a@example.com": true, "b@example.com": true, "c@example.com": true, owner: true}}
	s := newCAICService(store, &now, owner)
	want := map[string]CAICAccess{owner: CAICSetting, "a@example.com": CAICOn, "b@example.com": CAICOn, "c@example.com": CAICOverLimit}
	if got := accessOf(t, s); !maps.Equal(got, want) {
		t.Errorf("access = %v, want %v", got, want)
	}
	for email, access := range want {
		if got, err := s.ReadsCAIC(ctx, email); err != nil || got != (access != CAICOverLimit) {
			t.Errorf("%s: ReadsCAIC = %v, %v with access %s", email, got, err, access)
		}
	}
	if err := s.SetCAIC(ctx, "c@example.com", true); !errors.Is(err, ErrCAICLimit) {
		t.Errorf("turning on someone over the limit: err = %v", err)
	}
	if err := s.SetCAIC(ctx, "c@example.com", false); err != nil || store.caic["c@example.com"] {
		t.Errorf("turning them off: err = %v, stored = %v", err, store.caic["c@example.com"])
	}
}

func TestSetCAIC_GivenSomeoneItCantChange_ThenSaysWhyAndStoresNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		email string
		down  error
		want  error
	}{
		"not an address":       {"nobody", nil, auth.ErrInvalidEmail},
		"not invited":          {"gone@example.com", nil, ErrNotInvited},
		"named by the setting": {owner, nil, ErrCAICSetting},
		"store down":           {friend, errors.New("firestore answered Unavailable"), auth.ErrInvitesUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			now := time.Now()
			store := &fakeStore{emails: []string{owner, friend}, err: tc.down}
			err := newCAICService(store, &now, owner).SetCAIC(context.Background(), tc.email, true)
			if !errors.Is(err, tc.want) || strings.Contains(err.Error(), tc.email) {
				t.Errorf("err = %v, want %v without the address", err, tc.want)
			}
			if len(store.caic) != 0 {
				t.Errorf("stored = %v, want nothing", store.caic)
			}
		})
	}
}

// The list reads, but the write is refused: saying it worked would leave someone reading after a turn-off.
func TestSetCAIC_GivenTheWriteFails_ThenSaysSoWithoutTheAddressAndTheChoiceStays(t *testing.T) {
	for _, on := range []bool{true, false} {
		t.Run(fmt.Sprintf("on = %v", on), func(t *testing.T) {
			now := time.Now()
			store := &fakeStore{emails: []string{friend}, caic: map[string]bool{friend: !on}, setErr: errors.New("firestore answered Unavailable")}
			s := newCAICService(store, &now)
			if err := s.SetCAIC(context.Background(), friend, on); !errors.Is(err, auth.ErrInvitesUnavailable) || strings.Contains(err.Error(), "@") {
				t.Errorf("err = %v, want %v without the address", err, auth.ErrInvitesUnavailable)
			}
			if got, err := s.ReadsCAIC(context.Background(), friend); err != nil || got == on {
				t.Errorf("ReadsCAIC = %v, %v, want the choice unchanged", got, err)
			}
		})
	}
}
