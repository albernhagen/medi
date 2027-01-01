// Package morningemail holds when each person gets the daily email (MEDI-780, ADR-0965): a send time, a time
// zone and how long to wait for an avalanche forecast that is not out. It owns the rules and the Store port;
// internal/morningemail/firestoremorningemail keeps the settings on the account's Firestore document. It
// imports no other Medi package, so internal/digest can use its rules.
package morningemail

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	_ "time/tzdata" // the zones, also where the system has no zone files
)

const (
	// Step is what every time is a multiple of.
	Step = 15 * time.Minute
	// MaxWait is the longest the email waits after the send time. It is under CatchUp, so a run after the wait
	// can still send.
	MaxWait = 4 * time.Hour
	// CatchUp is how long after the send time an email still goes out, when no run could send it before.
	CatchUp = 6 * time.Hour
	// maxZoneBytes is longer than any IANA name.
	maxZoneBytes = 64
)

// The send time's range, and what an account that saved nothing has.
const (
	EarliestSend Clock = 4 * 60
	LatestSend   Clock = 10 * 60
	DefaultSend  Clock = 6 * 60
	DefaultZone        = "America/Denver"
)

var (
	// ErrInvalid is what every refused setting wraps.
	ErrInvalid = errors.New("the morning email settings are not valid")
	// ErrInvalidUser means the signed-in user's ID can't be a Firestore document ID.
	ErrInvalidUser = errors.New("this user ID can't hold morning email settings")
	// ErrStored means there are settings, but not ones Parse accepts.
	ErrStored = errors.New("the stored morning email settings can't be read")

	errSendAt    = fmt.Errorf("%w: sendAt must be HH:MM from %s to %s, in 15 minute steps", ErrInvalid, EarliestSend, LatestSend)
	errTimeZone  = fmt.Errorf("%w: timeZone must be an IANA time zone, such as %s", ErrInvalid, DefaultZone)
	errWaitUntil = fmt.Errorf("%w: waitUntil must be HH:MM in 15 minute steps, from sendAt to 4 hours after it", ErrInvalid)
)

// Clock is a wall-clock time, in minutes after midnight.
type Clock int

// String is the time as HH:MM.
func (c Clock) String() string { return fmt.Sprintf("%02d:%02d", int(c)/60, int(c)%60) }

// parseClock reads exactly HH:MM on a Step.
func parseClock(s string) (Clock, bool) {
	t, err := time.Parse("15:04", s)
	c := Clock(t.Hour()*60 + t.Minute())
	return c, err == nil && c.String() == s && time.Duration(c)*time.Minute%Step == 0
}

// Settings is when one person gets the daily email. Make one with Parse or Default.
type Settings struct {
	SendAt Clock
	// WaitUntil is when the email stops waiting for a missing avalanche forecast. Equal to SendAt means it
	// doesn't wait.
	WaitUntil Clock
	Zone      *time.Location
}

// Default is the settings of an account that saved none: 06:00 in Denver, without waiting.
func Default() Settings {
	zone, err := time.LoadLocation(DefaultZone)
	if err != nil {
		panic(err) // time/tzdata is embedded, so this can't happen
	}
	return Settings{SendAt: DefaultSend, WaitUntil: DefaultSend, Zone: zone}
}

// Parse checks settings from outside. An empty waitUntil means don't wait. Its errors wrap ErrInvalid and
// don't repeat the value.
func Parse(sendAt, timeZone, waitUntil string) (Settings, error) {
	send, ok := parseClock(sendAt)
	if !ok || send < EarliestSend || send > LatestSend {
		return Settings{}, errSendAt
	}
	// LoadLocation takes "" and "Local" too, which mean UTC and the server's own zone.
	if timeZone == "" || timeZone == "Local" || len(timeZone) > maxZoneBytes || strings.ContainsFunc(timeZone, notInAZone) {
		return Settings{}, errTimeZone
	}
	zone, err := time.LoadLocation(timeZone)
	if err != nil {
		return Settings{}, errTimeZone
	}
	wait := send
	if waitUntil != "" {
		if wait, ok = parseClock(waitUntil); !ok || wait < send || time.Duration(wait-send)*time.Minute > MaxWait {
			return Settings{}, errWaitUntil
		}
	}
	return Settings{SendAt: send, WaitUntil: wait, Zone: zone}, nil
}

// notInAZone keeps anything that could be a path or a log line out of the zone lookup.
func notInAZone(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return false
	}
	return !strings.ContainsRune("/_+-", r)
}

// on is the moment the clock shows c on now's date in the person's zone. It is a wall-clock time, so it stays
// the same on the days daylight saving starts or ends.
func (s Settings) on(now time.Time, c Clock) time.Time {
	t := now.In(s.Zone)
	return time.Date(t.Year(), t.Month(), t.Day(), int(c)/60, int(c)%60, 0, 0, s.Zone)
}

// Day is the person's date at now, as YYYY-MM-DD.
func (s Settings) Day(now time.Time) string { return now.In(s.Zone).Format(time.DateOnly) }

// Noon is 12:00 on the person's date at now.
func (s Settings) Noon(now time.Time) time.Time { return s.on(now, 12*60) }

// Due reports whether now is a time to send the person's email: from the send time to CatchUp after it.
func (s Settings) Due(now time.Time) bool {
	send := s.on(now, s.SendAt)
	return !now.Before(send) && !now.After(send.Add(CatchUp))
}

// WaitOver reports whether the email goes out at now even when an avalanche forecast is missing.
func (s Settings) WaitOver(now time.Time) bool { return !now.Before(s.on(now, s.WaitUntil)) }

// Earliest is the settings with the earliest send time on one calendar date, for the accounts that share an
// email address; the first of those at the same moment. list must not be empty. It compares on the UTC date
// of now, so every run of a day picks the same one.
func Earliest(list []Settings, now time.Time) Settings {
	date := now.UTC()
	moment := func(s Settings) time.Time {
		return time.Date(date.Year(), date.Month(), date.Day(), 0, int(s.SendAt), 0, 0, s.Zone)
	}
	first := list[0]
	for _, s := range list[1:] {
		if moment(s).Before(moment(first)) {
			first = s
		}
	}
	return first
}

// Store is the port for the saved settings. Every method is scoped to one user.
type Store interface {
	// Get returns what the user saved; saved is false when that is nothing. Settings that are stored but not
	// valid are ErrStored.
	Get(ctx context.Context, userID string) (settings Settings, saved bool, err error)
	// Set saves the user's settings and changes nothing else the account holds.
	Set(ctx context.Context, userID string, settings Settings) error
}

// Service reads and saves accounts' settings.
type Service struct{ store Store }

// NewService returns a Service.
func NewService(store Store) *Service { return &Service{store: store} }

// For is the user's settings, or the defaults when they saved none. With ErrStored it returns the defaults
// too, which are what the email goes by, so the person can save new ones.
func (s *Service) For(ctx context.Context, userID string) (Settings, error) {
	settings, saved, err := s.store.Get(ctx, userID)
	if err != nil || !saved {
		return Default(), err
	}
	return settings, nil
}

// Set checks and saves the user's settings. An error that wraps ErrInvalid changed nothing.
func (s *Service) Set(ctx context.Context, userID, sendAt, timeZone, waitUntil string) (Settings, error) {
	settings, err := Parse(sendAt, timeZone, waitUntil)
	if err != nil {
		return Settings{}, err
	}
	if err := s.store.Set(ctx, userID, settings); err != nil {
		return Settings{}, err
	}
	return settings, nil
}
