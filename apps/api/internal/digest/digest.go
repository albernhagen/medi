// Package digest builds and sends the daily email (MEDI-170, ADR-0081). This first version is a
// plain-text list of each invited user's saved areas, one email per invited email address with at
// least one area.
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
// The digest carries the avalanche forecast for the day it describes, so it waits for one (MEDI-173).
// A forecast is ready when it is in force at noon on the digest's day in America/Denver, whenever it
// was published: CAIC publishes about 16:30 the day before. A person whose zones are not all ready
// gets nothing until the cutoff (07:30 by default); from the cutoff on, the run sends with a note that
// the avalanche forecast was not out yet. A point with no zone, or a zone that is off-season, needs no
// forecast: no wait, no note.
//
// The package owns its ports and imports no other Medi package; cmd/digest adapts the invite list,
// the saved areas store, the Firebase Auth lookup and the sent records to them.
package digest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sort"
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

// DefaultCutoff is the time of day, in America/Denver, after which a digest goes out without the
// avalanche forecast when Options.Cutoff is 0.
const DefaultCutoff = 7*time.Hour + 30*time.Minute

// Subject is the subject line of every digest.
const Subject = "Your Medi areas"

// Area is the part of a saved area the digest shows.
type Area struct {
	Name      string
	PlaceName string
	Latitude  float64
	Longitude float64
}

// Message is one email. Body is the plain-text part. HTML, when set, is the HTML part; a mailer
// that can send only one part sends Body (smtpmail does).
type Message struct {
	To      string
	Subject string
	Body    string
	HTML    string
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

// AvalancheForecast is what the digest needs to know about the forecast for one point: when it was
// published and when it expires.
type AvalancheForecast struct {
	Published time.Time
	Expires   time.Time
}

// Avalanche looks up the avalanche forecast for a point.
type Avalanche interface {
	// Forecast returns the forecast in force for the point now. It returns ErrNoAvalanche when no
	// forecast is expected (no zone covers the point, or its center is off-season) and
	// ErrAvalancheNotOut when a zone covers the point but has no current forecast. Any other error
	// means the lookup failed.
	Forecast(ctx context.Context, latitude, longitude float64) (AvalancheForecast, error)
}

// ErrNoAvalanche means no avalanche forecast is expected for the point: the digest is weather only.
var ErrNoAvalanche = errors.New("no avalanche forecast is expected for this point")

// ErrAvalancheNotOut means a zone covers the point but its forecast is not out.
var ErrAvalancheNotOut = errors.New("the avalanche forecast is not out")

// ValidFor reports whether a forecast is the one for day (YYYY-MM-DD, America/Denver): it was
// published by noon that day, in Denver, and expires after it. A forecast published the evening
// before counts; yesterday's morning forecast, still in force at dawn, does not. A zero publish
// time is taken as published in time; a zero expiry is never valid.
func ValidFor(day string, f AvalancheForecast) bool {
	d, err := time.ParseInLocation(time.DateOnly, day, denver)
	if err != nil || f.Expires.IsZero() {
		return false
	}
	noon := time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, denver)
	return f.Expires.After(noon) && !f.Published.After(noon)
}

// Options tunes a Service. The zero value is valid.
type Options struct {
	// SendCap is the most emails one run tries to send; 0 means DefaultSendCap.
	SendCap int
	// Now gives the time that decides the digest's date; nil means time.Now.
	Now func() time.Time
	// Avalanche checks that each area's avalanche forecast is out before a send. Nil means no check:
	// every digest is weather only.
	Avalanche Avalanche
	// Cutoff is the time of day in America/Denver (time after midnight) from which a digest goes
	// out without a missing avalanche forecast, with a note. 0 means DefaultCutoff.
	Cutoff time.Duration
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
	// Waiting is how many invited emails got no email because an avalanche forecast was not out
	// before the cutoff. A later run sends to them.
	Waiting int
	// Late is how many of the sent emails went out at or after the cutoff without an avalanche
	// forecast, with a note saying so.
	Late int
	// Failed is how many invited emails got no email because a step failed.
	Failed int
	// CapReached is true when the run stopped at the send cap with invited people left to visit. They
	// have no claim, so the next run sends to them.
	CapReached bool
}

// Service runs the digest.
type Service struct {
	invites   Invites
	accounts  Accounts
	areas     Areas
	sent      SentLog
	mailer    Mailer
	logger    *slog.Logger
	sendCap   int
	now       func() time.Time
	avalanche Avalanche
	cutoff    time.Duration
}

// NewService returns a Service over its ports.
func NewService(invites Invites, accounts Accounts, areas Areas, sent SentLog, mailer Mailer, logger *slog.Logger, opts Options) *Service {
	if opts.SendCap <= 0 {
		opts.SendCap = DefaultSendCap
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Cutoff <= 0 {
		opts.Cutoff = DefaultCutoff
	}
	return &Service{invites: invites, accounts: accounts, areas: areas, sent: sent, mailer: mailer, logger: logger,
		sendCap: opts.SendCap, now: opts.Now, avalanche: opts.Avalanche, cutoff: opts.Cutoff}
}

// Run sends one digest to each invited email with at least one saved area that has no sent record
// for today, once every area's avalanche forecast for today is out or the cutoff has passed. It returns an error only when it can't start: the invite list can't be read or is over
// MaxRecipients. A failure for one email is logged, counted in Report.Failed, and the run goes on.
// At the send cap it logs that and stops.
func (s *Service) Run(ctx context.Context) (Report, error) {
	now := s.now()
	day := Day(now)
	pastCutoff := !now.Before(s.cutoffOn(now))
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
		missing := s.missingAvalanche(ctx, list, day, who)
		if len(missing) > 0 && !pastCutoff {
			report.Waiting++
			s.logger.Info("digest: waiting for the avalanche forecast", who, "areas_missing", len(missing))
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
		// A stopped run finishes the send it is in, so its result is known; the mailer has its own timeout.
		err = s.mailer.Send(context.WithoutCancel(ctx), Compose(email, list, missing))
		if errors.Is(err, ErrAlreadySent) {
			// The provider already has today's email for this person, so the claim stays.
			report.AlreadySent++
			s.logger.Info("digest: the provider already has today's email", who)
			continue
		}
		if err != nil {
			report.Failed++
			s.logger.Error("digest: could not send the email; releasing the claim so a later run retries", who, "error", err)
			// Release even when the run's time is up, so the person isn't skipped for the day.
			if rerr := s.sent.Release(context.WithoutCancel(ctx), email, day); rerr != nil {
				s.logger.Error("digest: could not release the claim; this person gets no digest today", who, "day", day, "error", rerr)
			}
			continue
		}
		report.Sent++
		if len(missing) > 0 {
			report.Late++
			s.logger.Info("digest: sent without the avalanche forecast, past the cutoff", who, "areas", len(list), "areas_missing", len(missing))
			continue
		}
		s.logger.Info("digest: sent", who, "areas", len(list))
	}
	return report, nil
}

// cutoffOn is the cutoff on the digest's day for the moment now, as a wall-clock time, so it stays
// 07:30 on the days daylight saving starts or ends.
func (s *Service) cutoffOn(now time.Time) time.Time {
	local := now.In(denver)
	h, m := int(s.cutoff/time.Hour), int(s.cutoff%time.Hour/time.Minute)
	return time.Date(local.Year(), local.Month(), local.Day(), h, m, 0, 0, denver)
}

// missingAvalanche returns the names of the areas whose avalanche forecast for day is not out. An
// area with no zone or an off-season center needs none. A failed lookup counts as not out, so the
// run waits and, past the cutoff, says so instead of sending as if all were well.
func (s *Service) missingAvalanche(ctx context.Context, list []Area, day string, who slog.Attr) []string {
	if s.avalanche == nil {
		return nil
	}
	var missing []string
	for _, a := range list {
		f, err := s.avalanche.Forecast(ctx, a.Latitude, a.Longitude)
		switch {
		case errors.Is(err, ErrNoAvalanche):
			continue
		case errors.Is(err, ErrAvalancheNotOut):
		case err != nil:
			s.logger.Warn("digest: could not look up the avalanche forecast; counting it as not out", who, "error", err)
		case ValidFor(day, f):
			continue
		}
		missing = append(missing, a.Name)
	}
	return missing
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

// Compose writes the digest for one person: their areas sorted by name, one per line, with the
// place name and the point. noAvalanche names the areas whose avalanche forecast was not out by
// the cutoff; when it has any, the email ends with a note saying so. Text from the store is
// stripped of control characters, so a stored name can't add lines or headers.
func Compose(to string, list []Area, noAvalanche []string) Message {
	sorted := append([]Area(nil), list...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return strings.ToLower(sorted[i].Name) < strings.ToLower(sorted[j].Name)
	})
	var b strings.Builder
	b.WriteString("Hello,\n\n")
	if len(sorted) == 1 {
		b.WriteString("You have 1 saved area in Medi:\n\n")
	} else {
		fmt.Fprintf(&b, "You have %d saved areas in Medi:\n\n", len(sorted))
	}
	for _, a := range sorted {
		fmt.Fprintf(&b, "- %s", clean(a.Name))
		if place := clean(a.PlaceName); place != "" {
			fmt.Fprintf(&b, " (%s)", place)
		}
		fmt.Fprintf(&b, ": %.4f, %.4f\n", a.Latitude, a.Longitude)
	}
	b.WriteString("\nForecasts and summaries for each area will come in a later version of this email.\n")
	if len(noAvalanche) > 0 {
		names := make([]string, len(noAvalanche))
		for i, n := range noAvalanche {
			names[i] = clean(n)
		}
		sort.SliceStable(names, func(i, j int) bool { return strings.ToLower(names[i]) < strings.ToLower(names[j]) })
		fmt.Fprintf(&b, "\nNote: the avalanche forecast was not out yet for %s. Check your avalanche center before you go.\n", strings.Join(names, ", "))
	}
	return Message{To: to, Subject: Subject, Body: b.String()}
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
