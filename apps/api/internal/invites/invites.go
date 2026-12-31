// Package invites is what the owner's invites page does (MEDI-362, ADR-0149): list who may sign in,
// invite someone and send them a welcome email, take someone off the list, and choose who reads CAIC's
// full Regional Discussion (caic.go). The check that the caller is the owner is the API's (cmd/api,
// requireOwner); sign-in itself reads the list through auth.InviteList.
//
// No error or log line here holds an email address.
package invites

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"medi/internal/auth"
	"medi/internal/digest"
	"medi/internal/ttlcache"
)

// MaxInvites is the most emails the page puts on the list. The digest refuses to run past it, so one
// more invite would stop everyone's daily email.
const MaxInvites = digest.MaxRecipients

// MaxWelcomesPerDay is the most welcome emails in a UTC day. They also count in the 50 a day they share
// with the digest, so at least 30 are always left for people's daily email.
const MaxWelcomesPerDay = 20

var (
	// ErrNotInvited means the email is not on the list, so there is no invite to send again.
	ErrNotInvited = errors.New("this person is no longer invited")
	// ErrOwnInvite means the owner asked to remove their own invite, which would lock them out.
	ErrOwnInvite = errors.New("you can't remove your own invite")
	// ErrLimitReached means MaxInvites people are invited already.
	ErrLimitReached = errors.New("the invite list is full")
)

// Store is the invite list (auth/firestoreinvites).
type Store interface {
	Add(ctx context.Context, email string) error
	Remove(ctx context.Context, email string) (bool, error)
	People(ctx context.Context) ([]auth.Invite, error)
	// SetReadsCAIC stores the owner's CAIC choice on the email's entry. It must never make an entry.
	SetReadsCAIC(ctx context.Context, email string, on bool) error
}

// Mailer sends one email, once.
type Mailer interface {
	Send(ctx context.Context, msg digest.Message) error
}

// Welcome is what came of the welcome email.
type Welcome string

const (
	// WelcomeSent means the mail provider took the email.
	WelcomeSent Welcome = "sent"
	// WelcomeFailed means it was not sent, or no clear answer came back.
	WelcomeFailed Welcome = "failed"
	// WelcomeDailyLimit means the day's cap, its own or the one shared with the digest, is used up.
	WelcomeDailyLimit Welcome = "daily_limit"
	// WelcomeOff means this API has no mail settings.
	WelcomeOff Welcome = "off"
)

// sendCounter counts a welcome email in its own daily count, then in the one shared with the digest.
type sendCounter struct{ own, shared digest.SendCounter }

// NewSendCounter returns the counter for the welcome mailer: at most MaxWelcomesPerDay in own, and the
// mailer's own cap in shared. A send the shared count refuses still uses one of its own.
func NewSendCounter(own, shared digest.SendCounter) digest.SendCounter {
	return sendCounter{own: own, shared: shared}
}

func (c sendCounter) Take(ctx context.Context, day string, limit int) (int, error) {
	if _, err := c.own.Take(ctx, day, MaxWelcomesPerDay); err != nil {
		return 0, err
	}
	return c.shared.Take(ctx, day, limit)
}

// Options configures a Service.
type Options struct {
	// Store is required.
	Store Store
	// Mailer sends the welcome email. Nil means none is sent and the outcome is WelcomeOff.
	Mailer Mailer
	// PublicURL is the site's address in the email; empty is the local site.
	PublicURL string
	// CAICReaders is MEDI_CAIC_OWNEREMAIL's emails, normalised: they read CAIC's full Regional Discussion
	// whatever the page says. Never log them.
	CAICReaders []string
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// Logger is required.
	Logger *slog.Logger
}

// Service manages the invite list.
type Service struct {
	store     Store
	mailer    Mailer
	publicURL string
	logger    *slog.Logger
	now       func() time.Time
	// caicSetting is Options.CAICReaders, each once.
	caicSetting map[string]bool
	// caicChosen remembers, under one key, who reads CAIC's text by the owner's choice.
	caicChosen *ttlcache.Cache[map[string]bool]
}

// NewService returns a Service.
func NewService(opts Options) *Service {
	if opts.PublicURL == "" {
		opts.PublicURL = "http://localhost:3000"
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	setting := map[string]bool{}
	for _, email := range opts.CAICReaders {
		setting[email] = true
	}
	return &Service{store: opts.Store, mailer: opts.Mailer, publicURL: opts.PublicURL, logger: opts.Logger, now: opts.Now,
		caicSetting: setting, caicChosen: ttlcache.New[map[string]bool](1)}
}

// List returns every invited person in the emails' alphabetical order.
func (s *Service) List(ctx context.Context) ([]Person, error) {
	people, err := s.store.People(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", auth.ErrInvitesUnavailable, err)
	}
	slices.SortFunc(people, func(a, b auth.Invite) int { return strings.Compare(a.Email, b.Email) })
	return s.withCAIC(people), nil
}

func find(people []Person, email string) (Person, bool) {
	i := slices.IndexFunc(people, func(p Person) bool { return p.Email == email })
	if i < 0 {
		return Person{}, false
	}
	return people[i], true
}

// Invite puts the email on the list and sends the welcome email. For someone already invited it only
// sends the email again. The invite stands when the email fails: the outcome says so, and the owner
// can send it again.
func (s *Service) Invite(ctx context.Context, raw string) (string, Welcome, error) {
	email, err := auth.CheckEmail(raw)
	if err != nil {
		return "", "", err
	}
	people, err := s.List(ctx)
	if err != nil {
		return "", "", err
	}
	if _, invited := find(people, email); !invited {
		if len(people) >= MaxInvites {
			return "", "", ErrLimitReached
		}
		if err := s.store.Add(ctx, email); err != nil {
			return "", "", fmt.Errorf("%w: %v", auth.ErrInvitesUnavailable, err)
		}
	}
	return email, s.welcome(ctx, email), nil
}

// SendWelcome sends the welcome email again to someone on the list. It never adds anyone: a page left
// open may still show a person who was removed since.
func (s *Service) SendWelcome(ctx context.Context, raw string) (string, Welcome, error) {
	email, err := auth.CheckEmail(raw)
	if err != nil {
		return "", "", err
	}
	people, err := s.List(ctx)
	if err != nil {
		return "", "", err
	}
	if _, invited := find(people, email); !invited {
		return "", "", ErrNotInvited
	}
	return email, s.welcome(ctx, email), nil
}

func (s *Service) welcome(ctx context.Context, email string) Welcome {
	if s.mailer == nil {
		return WelcomeOff
	}
	msg, err := welcomeMessage(email, s.publicURL)
	if err == nil {
		err = s.mailer.Send(ctx, msg)
	}
	switch {
	case err == nil, errors.Is(err, digest.ErrAlreadySent):
		return WelcomeSent
	case errors.Is(err, digest.ErrDailyLimit):
		return WelcomeDailyLimit
	default:
		// The Resend adapter's errors never hold the address; Mailpit's could, but it is local only.
		s.logger.Error("could not send a welcome email", "error", err)
		return WelcomeFailed
	}
}

// Remove takes the email off the list; sign-in refuses it within auth.InviteCacheTTL. An email that
// isn't on the list is no error. The owner can't remove themselves.
func (s *Service) Remove(ctx context.Context, owner, raw string) error {
	email, err := auth.CheckEmail(raw)
	if err != nil {
		return err
	}
	if email == auth.NormaliseEmail(owner) {
		return ErrOwnInvite
	}
	if _, err := s.store.Remove(ctx, email); err != nil {
		return fmt.Errorf("%w: %v", auth.ErrInvitesUnavailable, err)
	}
	return nil
}
