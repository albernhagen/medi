package invites

import (
	"context"
	"errors"
	"fmt"
	"time"

	"medi/internal/auth"
)

// CAICCacheTTL is the longest ReadsCAIC remembers the owner's choices, so one that changed works within
// this time without a deploy.
const CAICCacheTTL = 60 * time.Second

var (
	// ErrCAICLimit means auth.MaxCAICReaders people read CAIC's text already.
	ErrCAICLimit = fmt.Errorf("at most %d people can read CAIC's full Regional Discussion", auth.MaxCAICReaders)
	// ErrCAICSetting means MEDI_CAIC_OWNEREMAIL names the person, so the page can't change it.
	ErrCAICSetting = errors.New("the server's settings decide this for this person")
)

// CAICAccess says whether a person reads CAIC's full Regional Discussion, and why (ADR-0239).
type CAICAccess string

const (
	// CAICOff means they get the link to CAIC's site.
	CAICOff CAICAccess = "off"
	// CAICOn means they read the text because the owner chose them.
	CAICOn CAICAccess = "on"
	// CAICSetting means they read the text because MEDI_CAIC_OWNEREMAIL names them.
	CAICSetting CAICAccess = "setting"
	// CAICOverLimit means the owner chose them, but auth.MaxCAICReaders others read the text, so they get
	// the link. It takes a setting that grew after the choice, or two choices at the same moment.
	CAICOverLimit CAICAccess = "over_limit"
)

// Person is someone on the invite list.
type Person struct {
	auth.Invite
	CAIC CAICAccess
}

// withCAIC says who reads CAIC's text: everyone the setting names, invited or not, then the people the
// owner chose, in the order given, until auth.MaxCAICReaders do.
func (s *Service) withCAIC(invites []auth.Invite) []Person {
	readers := len(s.caicSetting)
	people := make([]Person, len(invites))
	for i, invite := range invites {
		access := CAICOff
		switch {
		case s.caicSetting[invite.Email]:
			access = CAICSetting
		case invite.ReadsCAIC && readers < auth.MaxCAICReaders:
			access = CAICOn
			readers++
		case invite.ReadsCAIC:
			access = CAICOverLimit
		}
		people[i] = Person{Invite: invite, CAIC: access}
	}
	return people
}

// ReadsCAIC reports whether the person reads CAIC's full Regional Discussion. For someone the setting names
// it reads no store. For anyone else an error means the choices could not be read: show them the link.
func (s *Service) ReadsCAIC(ctx context.Context, email string) (bool, error) {
	email = auth.NormaliseEmail(email)
	if email == "" {
		return false, nil
	}
	if s.caicSetting[email] {
		return true, nil
	}
	chosen, err := s.caicChosen.Load("", s.now(),
		func() (map[string]bool, error) {
			// The read is shared, so one caller hanging up must not fail the others. The store has its own timeout.
			people, err := s.List(context.WithoutCancel(ctx))
			chosen := map[string]bool{}
			for _, person := range people {
				chosen[person.Email] = person.CAIC == CAICOn
			}
			return chosen, err
		},
		func(_ map[string]bool, err error) time.Duration {
			if err != nil {
				return 0
			}
			return CAICCacheTTL
		})
	return err == nil && chosen[email], err
}

// SetCAIC stores whether an invited person reads CAIC's full Regional Discussion. It works within
// CAICCacheTTL. Turning on one more than auth.MaxCAICReaders is ErrCAICLimit. Should two choices at the
// same moment both get past that, withCAIC still holds the limit.
func (s *Service) SetCAIC(ctx context.Context, raw string, on bool) error {
	email, err := auth.CheckEmail(raw)
	if err != nil {
		return err
	}
	people, err := s.List(ctx)
	if err != nil {
		return err
	}
	person, invited := find(people, email)
	switch {
	case !invited:
		return ErrNotInvited
	case person.CAIC == CAICSetting:
		return ErrCAICSetting
	case on && person.CAIC != CAICOn && s.caicReaders(people) >= auth.MaxCAICReaders:
		return ErrCAICLimit
	}
	if err := s.store.SetReadsCAIC(ctx, email, on); err != nil {
		return fmt.Errorf("%w: %v", auth.ErrInvitesUnavailable, err)
	}
	return nil
}

// caicReaders counts who reads the text now, those the setting names and hasn't invited included.
func (s *Service) caicReaders(people []Person) int {
	readers := len(s.caicSetting)
	for _, person := range people {
		if person.CAIC == CAICOn {
			readers++
		}
	}
	return readers
}
