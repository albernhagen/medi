// Package digest builds and sends the daily email (MEDI-170, ADR-0081): one email per invited
// email address with at least one saved area. Each area shows its avalanche danger and key
// messages, the stored AI summary and key weather, as an HTML part and a plain-text part with the
// same content (MEDI-174, template.go).
//
// It walks the invite list, not the users: for each invited email it finds the sign-in accounts
// with that email, reads their saved areas and sends one email. A user who has areas but whose
// email is no longer invited is never visited, so gets nothing. A failure for one person (account
// lookup, areas read or send) is logged and the run goes on to the next.
//
// A job that runs every 15 minutes must never email anyone twice (MEDI-172, ADR-0090). Before each
// send the run claims a sent record for the person and the digest's date in America/Denver. The
// claim is atomic: when two runs overlap, one gets it and the other skips that person. When the
// send fails, the run releases the claim so a later run tries again. A per-run send cap stops a
// run that would send more than expected.
//
// The package owns its ports and imports no other Medi package; cmd/digest adapts the invite list,
// the saved areas store, the Firebase Auth lookup, the forecast sources and the sent records to them.
package digest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	_ "time/tzdata" // the America/Denver zone, also where the system has no zone files
	"unicode"
)

// MaxRecipients caps the emails one run sends. Medi is for about 10 friends; a longer invite list
// means something is wrong, so the run stops instead of mailing everyone on it.
const MaxRecipients = 100

// DefaultSendCap is the most emails one run sends when Options.SendCap is 0. Medi has about 10
// invited friends; a run that would send more stops and logs it.
const DefaultSendCap = 25

// Zone is the time zone that decides the digest's date.
const Zone = "America/Denver"

var denver = mustLoad(Zone)

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err) // time/tzdata is embedded, so this can't happen
	}
	return loc
}

// Day is the digest's date for a moment: its calendar date in America/Denver, as YYYY-MM-DD.
func Day(now time.Time) string {
	return now.In(denver).Format(time.DateOnly)
}

// Subject is the subject line of every digest.
const Subject = "Your Medi areas"

// Area is the part of a saved area the digest shows.
type Area struct {
	Name      string
	PlaceName string
	Latitude  float64
	Longitude float64
	// PortalURL is the area's page in the Medi portal. Empty leaves the link out.
	PortalURL string
}

// Message is one email with a plain-text part and an HTML part that carry the same content.
type Message struct {
	To      string
	Subject string
	// Body is the plain-text part.
	Body string
	// HTML is the HTML part; empty means a plain-text email.
	HTML string
}

// Invites lists every invited email, normalised (trimmed, lower-case).
type Invites interface {
	List(ctx context.Context) ([]string, error)
}

// Accounts finds the user IDs of the sign-in accounts whose email is the given one. No account is
// an empty list, not an error.
type Accounts interface {
	UserIDs(ctx context.Context, email string) ([]string, error)
}

// Areas lists one user's saved areas.
type Areas interface {
	List(ctx context.Context, userID string) ([]Area, error)
}

// Conditions gives what the digest shows for one area: avalanche danger, key messages, the stored
// summary and key weather. An error leaves the area in the email with a sentence saying its
// forecast could not be read.
type Conditions interface {
	For(ctx context.Context, area Area) (Forecast, error)
}

// Mailer sends one email.
type Mailer interface {
	Send(ctx context.Context, msg Message) error
}

// SendCounter counts the emails sent in a UTC day, across every process, so a mail provider's free
// limit is never passed.
type SendCounter interface {
	// Take records one send on day (YYYY-MM-DD, UTC) if fewer than limit are recorded and returns
	// the new count. At the limit it returns an error wrapping ErrDailyLimit. Any other error
	// means the count could not be read or written.
	Take(ctx context.Context, day string, limit int) (int, error)
}

// ErrDailyLimit means the day's send cap is used up.
var ErrDailyLimit = errors.New("daily email cap reached")

// ErrAlreadySent means the mail provider already has an email for this recipient today, sent or being
// sent, so this one was not. One digest per person per day is the rule, not a failure to retry.
var ErrAlreadySent = errors.New("the recipient already has today's email")

// SentLog holds one sent record per person and day, so each person gets at most one digest a day.
type SentLog interface {
	// Claim creates the record for this email on this day, atomically. It returns true when this
	// call created it, and false, with no error, when the record already exists.
	Claim(ctx context.Context, email, day string) (bool, error)
	// Release deletes the record, so a later run sends again. Releasing a missing record is not an
	// error.
	Release(ctx context.Context, email, day string) error
}

// Options tunes a Service. The zero value is valid.
type Options struct {
	// SendCap is the most emails one run tries to send; 0 means DefaultSendCap.
	SendCap int
	// Now gives the time that decides the digest's date; nil means time.Now.
	Now func() time.Time
}

// ErrTooManyRecipients means the invite list is longer than MaxRecipients; nothing was sent.
var ErrTooManyRecipients = fmt.Errorf("more than %d invited emails: refusing to send", MaxRecipients)

// Report says what one run did.
type Report struct {
	// Invited is how many emails the invite list holds.
	Invited int
	// Sent is how many emails the mailer accepted.
	Sent int
	// NoAreas is how many invited emails had no account or no saved area, so got no email.
	NoAreas int
	// AlreadySent is how many invited emails already had today's digest (another run claimed it).
	AlreadySent int
	// Failed is how many invited emails got no email because a step failed.
	Failed int
	// CapReached is true when the run stopped at the send cap with invited people left to visit. They
	// have no claim, so the next run sends to them.
	CapReached bool
}

// Service runs the digest.
type Service struct {
	invites  Invites
	accounts Accounts
	areas    Areas
	cond     Conditions
	sent     SentLog
	mailer   Mailer
	logger   *slog.Logger
	sendCap  int
	now      func() time.Time
}

// NewService returns a Service over its ports.
func NewService(invites Invites, accounts Accounts, areas Areas, cond Conditions, sent SentLog, mailer Mailer, logger *slog.Logger, opts Options) *Service {
	if opts.SendCap <= 0 {
		opts.SendCap = DefaultSendCap
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Service{invites: invites, accounts: accounts, areas: areas, cond: cond, sent: sent, mailer: mailer, logger: logger,
		sendCap: opts.SendCap, now: opts.Now}
}

// Run sends one digest to each invited email with at least one saved area that has no sent record
// for today. It returns an error only when it can't start: the invite list can't be read or is over
// MaxRecipients. A failure for one email is logged, counted in Report.Failed, and the run goes on.
// At the send cap it logs that and stops.
func (s *Service) Run(ctx context.Context) (Report, error) {
	day := Day(s.now())
	emails, err := s.invites.List(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("read the invite list: %w", err)
	}
	emails = unique(emails)
	report := Report{Invited: len(emails)}
	if len(emails) > MaxRecipients {
		return report, ErrTooManyRecipients
	}
	attempts := 0
	for _, email := range emails {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		// Logs name the person by a short hash, not the email, so they can go to shared logs later.
		who := slog.String("recipient", RecipientID(email))
		list, err := s.areasFor(ctx, email)
		if err != nil {
			report.Failed++
			s.logger.Error("digest: could not read the saved areas; skipping", who, "error", err)
			continue
		}
		if len(list) == 0 {
			report.NoAreas++
			continue
		}
		if attempts >= s.sendCap {
			report.CapReached = true
			s.logger.Warn("digest: send cap reached; stopping this run", "cap", s.sendCap, "sent", report.Sent)
			break
		}
		claimed, err := s.sent.Claim(ctx, email, day)
		if err != nil {
			// No claim, no send: a record we can't check could mean a second email.
			report.Failed++
			s.logger.Error("digest: could not claim the sent record; skipping", who, "day", day, "error", err)
			continue
		}
		if !claimed {
			report.AlreadySent++
			continue
		}
		attempts++
		// After the claim, so a later run asks no forecast source for someone who has today's email.
		msg, err := s.compose(ctx, email, list, who)
		if err != nil {
			report.Failed++
			s.logger.Error("digest: could not write the email; releasing the claim so a later run retries", who, "error", err)
			s.release(ctx, email, day, who)
			continue
		}
		// A stopped run finishes the send it is in, so its result is known; the mailer has its own timeout.
		err = s.mailer.Send(context.WithoutCancel(ctx), msg)
		if errors.Is(err, ErrAlreadySent) {
			// The provider already has today's email for this person, so the claim stays.
			report.AlreadySent++
			s.logger.Info("digest: the provider already has today's email", who)
			continue
		}
		if err != nil {
			report.Failed++
			s.logger.Error("digest: could not send the email; releasing the claim so a later run retries", who, "error", err)
			s.release(ctx, email, day, who)
			continue
		}
		report.Sent++
		s.logger.Info("digest: sent", who, "areas", len(list))
	}
	return report, nil
}

// compose reads the forecasts and writes the email. A run stopped meanwhile gets an error, not an
// email whose areas all say their forecast could not be read.
func (s *Service) compose(ctx context.Context, email string, list []Area, who slog.Attr) (Message, error) {
	reports := s.reports(ctx, list, who)
	if err := ctx.Err(); err != nil {
		return Message{}, err
	}
	return Compose(email, reports)
}

// release gives the claim back, even when the run's time is up, so the person isn't skipped for the
// day.
func (s *Service) release(ctx context.Context, email, day string, who slog.Attr) {
	if err := s.sent.Release(context.WithoutCancel(ctx), email, day); err != nil {
		s.logger.Error("digest: could not release the claim; this person gets no digest today", who, "day", day, "error", err)
	}
}

// reports reads each area's conditions. A failure for one area is logged and that area shows a
// sentence instead; it never stops the email.
func (s *Service) reports(ctx context.Context, list []Area, who slog.Attr) []AreaForecast {
	out := make([]AreaForecast, len(list))
	for i, a := range list {
		out[i].Area = a
		r, err := s.cond.For(ctx, a)
		if err != nil {
			s.logger.Warn("digest: could not read an area's forecast; sending without it", who, "error", err)
			r = Forecast{Failed: true}
		}
		out[i].Forecast = r
	}
	return out
}

// areasFor gathers the areas of every account with this email. Two accounts with one email (a
// Firebase setting allows it) still get one email.
func (s *Service) areasFor(ctx context.Context, email string) ([]Area, error) {
	ids, err := s.accounts.UserIDs(ctx, email)
	if err != nil {
		return nil, fmt.Errorf("look up the account: %w", err)
	}
	var all []Area
	for _, id := range ids {
		list, err := s.areas.List(ctx, id)
		if err != nil {
			return nil, err
		}
		all = append(all, list...)
	}
	return all, nil
}

// unique drops empty and repeated emails, keeping the first of each.
func unique(emails []string) []string {
	seen := make(map[string]bool, len(emails))
	out := make([]string, 0, len(emails))
	for _, e := range emails {
		if e == "" || seen[e] {
			continue
		}
		seen[e] = true
		out = append(out, e)
	}
	return out
}

// RecipientID is a short, stable stand-in for an email in logs: the first 12 hex digits of its
// SHA-256.
func RecipientID(email string) string {
	sum := sha256.Sum256([]byte(email))
	return hex.EncodeToString(sum[:6])
}

// clean drops control characters and trims spaces.
func clean(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
}
