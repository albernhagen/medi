// Package digest builds and sends the daily email (MEDI-170, ADR-0081): one email per invited
// email address with at least one saved area whose daily email is on. Each area shows its avalanche danger and key
// messages, the AI summary and key weather, as an HTML part and a plain-text part with the
// same content (MEDI-174, template.go).
//
// It walks the invite list, not the users: for each invited email it finds the sign-in accounts
// with that email, reads their saved areas and sends one email. A user who has areas but whose
// email is no longer invited is never visited, so gets nothing. A failure for one person (account
// lookup, areas read or send) is logged and the run goes on to the next.
//
// An area whose daily email the person turned off (MEDI-586) is dropped before any forecast is asked for,
// so nothing waits for it and the email never names it. When a person's choices can't be read, every area
// stays in: a full email beats a missing one.
//
// A job that runs every 15 minutes must never email anyone twice (MEDI-172, ADR-0090). Before each
// send the run claims a sent record for the person and the date in their time zone. The
// claim is atomic: when two runs overlap, one gets it and the other skips that person. When the
// send fails, the run releases the claim so a later run tries again. A per-run send cap stops a
// run that would send more than expected.
//
// Each person gets it at their own time (MEDI-780, ADR-0965), 06:00 in Denver unless they chose another
// (internal/morningemail). A run passes over everyone whose send time has not come, or was more than 6 hours
// ago, before it asks for any forecast.
//
// The digest carries the avalanche forecast for the day it describes, so it can wait for one (MEDI-173).
// A forecast is ready when it is in force at noon on the person's day, in their time zone, whenever it
// was published: CAIC publishes about 16:30 the day before. A person whose zones are not all ready
// gets nothing until their wait-until time, which is the send time itself unless they chose a later one; from
// then on, the run sends with a note that the avalanche forecast was not out yet. A point with no zone, or a
// zone that is off-season, needs no forecast: no wait, no note. A center whose newest forecast is older than the day before, or that has
// none, is not likely to publish this morning, so it is not waited for or named either (MEDI-774).
//
// Each email is in its reader's units, inches or metric (MEDI-900). When they can't be read, it goes in inches.
//
// The package owns its ports. Of Medi's packages it imports only morningemail, which holds rules alone;
// cmd/digest adapts the invite list, the saved areas store, the Firebase Auth lookup, the forecast sources, the
// units, the send times and the sent records to them.
package digest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the America/Denver zone, also where the system has no zone files
	"unicode"

	"medi/internal/morningemail"
)

// MaxRecipients caps the emails one run sends. Medi is for about 10 friends; a longer invite list
// means something is wrong, so the run stops instead of mailing everyone on it.
const MaxRecipients = 100

// DefaultSendCap is the most emails one run sends when Options.SendCap is 0. Medi has about 10
// invited friends; a run that would send more stops and logs it.
const DefaultSendCap = 25

// Zone is the time zone of Day and of the phone's morning summary. The email's date is in its reader's own.
const Zone = "America/Denver"

var denver = mustLoad(Zone)

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err) // time/tzdata is embedded, so this can't happen
	}
	return loc
}

// Day is the calendar date of a moment in America/Denver, as YYYY-MM-DD: the date of the work that is not one
// person's. An email's date is morningemail.Settings.Day.
func Day(now time.Time) string {
	return now.In(denver).Format(time.DateOnly)
}

// DefaultCutoff is the time of day, in America/Denver, after which the phone's morning summary goes out
// without the avalanche forecast, unless a setting says otherwise. The email goes by each person's own time.
const DefaultCutoff = 7*time.Hour + 30*time.Minute

// Subject is the subject line of every digest.
const Subject = "Your Medi areas"

// Area is the part of a saved area the digest shows.
type Area struct {
	Name      string
	PlaceName string
	Latitude  float64
	Longitude float64
	// DefaultElevationFeet is the elevation the user picked for the area's weather (MEDI-652); nil means the
	// point's own.
	DefaultElevationFeet *float64
	// PortalURL is the area's page in the Medi portal. Empty leaves the link out.
	PortalURL string
	// EmailOff is true when the user turned the area's daily email off.
	EmailOff bool
	// ChoiceUnread is true when that choice is stored but could not be read.
	ChoiceUnread bool
}

// Message is one email with a plain-text part and an HTML part that carry the same content.
type Message struct {
	To      string
	Subject string
	// Body is the plain-text part.
	Body string
	// HTML is the HTML part; empty means a plain-text email.
	HTML string
	// Day is the digest's date in its reader's time zone, as YYYY-MM-DD, which a mail provider's one-a-day key
	// is made from. Empty for other kinds of email.
	Day string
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

// Areas lists one user's saved areas, those with the daily email off included.
type Areas interface {
	List(ctx context.Context, userID string) ([]Area, error)
}

// Conditions gives what the digest shows for one area.
type Conditions interface {
	// For is the avalanche danger, key messages and key weather, the weather at the area's default elevation.
	// It has no AI summary. An error leaves the area in the email with a sentence saying its forecast could not
	// be read.
	For(ctx context.Context, area Area) (Forecast, error)
	// Summary is the area's AI summary and when it was made (zero when unknown), or "" when there is none to
	// show, which leaves that section out. It may make a new one, which costs money, so a run asks it after
	// For, and only for an email that is about to be sent (MEDI-782). A failure is its own to log: it never
	// stops the email.
	Summary(ctx context.Context, area Area) (text string, madeAt time.Time)
	// Ready is the cheap first half of For: it looks up the area's point and reads no forecast. An
	// error means For would fail too. A run asks it while it may still wait, so waiting for a failing source
	// costs no forecast calls (MEDI-237).
	Ready(ctx context.Context, area Area) error
}

// Units says which units to write one person's email in.
type Units interface {
	// Metric is true for centimetres and km/h, false for inches and mph. userIDs are the accounts behind the
	// email address, in the order Accounts gave them; list is the areas in the email. With an error the email
	// goes in inches.
	Metric(ctx context.Context, userIDs []string, list []Area) (bool, error)
}

// SendTimes reads when each account gets the daily email.
type SendTimes interface {
	// Get returns what the account saved; saved is false when that is nothing.
	Get(ctx context.Context, userID string) (settings morningemail.Settings, saved bool, err error)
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

// CappedCounter is a SendCounter for one kind of email that shares the provider's daily limit: at most
// ownCap a day in own, and the mailer's own limit in shared. A send the shared count refuses still uses
// one of its own.
func CappedCounter(own SendCounter, ownCap int, shared SendCounter) SendCounter {
	return cappedCounter{own: own, ownCap: ownCap, shared: shared}
}

type cappedCounter struct {
	own    SendCounter
	ownCap int
	shared SendCounter
}

func (c cappedCounter) Take(ctx context.Context, day string, limit int) (int, error) {
	if _, err := c.own.Take(ctx, day, c.ownCap); err != nil {
		return 0, err
	}
	return c.shared.Take(ctx, day, limit)
}

// ErrDailyLimit means the day's send cap is used up.
var ErrDailyLimit = errors.New("daily email cap reached")

// ErrAlreadySent means the mail provider already has an email for this recipient today, sent or being
// sent, so this one was not. One digest per person per day is the rule, not a failure to retry.
var ErrAlreadySent = errors.New("the recipient already has today's email")

// SentLog holds one sent record per person and day, so each person gets at most one digest a day.
type SentLog interface {
	// Sent reports whether the record for this email on this day exists. It only saves work: Claim
	// decides who sends.
	Sent(ctx context.Context, email, day string) (bool, error)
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

// AvalancheSource looks up the avalanche forecast for a point.
type AvalancheSource interface {
	// Forecast returns the newest forecast the center has for the point, also one that has expired. It
	// returns ErrNoAvalanche when no forecast is expected (no zone covers the point, or its center is
	// off-season) and ErrAvalancheNone when a zone covers the point but the center has no forecast.
	// Any other error means the lookup failed.
	Forecast(ctx context.Context, latitude, longitude float64) (AvalancheForecast, error)
}

// ErrNoAvalanche means no avalanche forecast is expected for the point: the digest is weather only.
var ErrNoAvalanche = errors.New("no avalanche forecast is expected for this point")

// ErrAvalancheNone means a zone covers the point but the center has no forecast for it, not even an
// old one.
var ErrAvalancheNone = errors.New("the avalanche center has no forecast")

// ValidFor reports whether a forecast is the one for day (YYYY-MM-DD, America/Denver): it was
// published by noon that day and expires after it. A forecast published the evening
// before counts; yesterday's morning forecast, still in force at dawn, does not. A zero publish
// time is taken as published in time; a zero expiry is never valid. The noon rule fits a digest sent
// in the morning: a forecast published in the afternoon is the next day's.
func ValidFor(day string, f AvalancheForecast) bool {
	noon, ok := noonOn(day)
	return ok && validAt(noon, f)
}

// validAt is ValidFor for the day whose noon is given.
func validAt(noon time.Time, f AvalancheForecast) bool {
	return !f.Expires.IsZero() && f.Expires.After(noon) && !f.Published.After(noon)
}

// LikelyThisMorning reports whether a center that has not published day's forecast is still likely
// to: its newest one is for the day before. As in ValidFor, a forecast published after noon is the
// next day's, so that means published after noon two days before day. With no publish time the expiry
// decides: after noon the day before.
func LikelyThisMorning(day string, newest AvalancheForecast) bool {
	noon, ok := noonOn(day)
	return ok && likelyBy(noon, newest)
}

// likelyBy is LikelyThisMorning for the day whose noon is given.
func likelyBy(noon time.Time, newest AvalancheForecast) bool {
	if newest.Published.IsZero() {
		return newest.Expires.After(noon.AddDate(0, 0, -1))
	}
	return newest.Published.After(noon.AddDate(0, 0, -2))
}

// noonOn is noon in Denver on day (YYYY-MM-DD); false when day is not a date.
func noonOn(day string) (time.Time, bool) {
	d, err := time.ParseInLocation(time.DateOnly, day, denver)
	if err != nil {
		return time.Time{}, false
	}
	return time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, denver), true
}

// Options tunes a Service. The zero value is valid.
type Options struct {
	// SendCap is the most emails one run tries to send; 0 means DefaultSendCap.
	SendCap int
	// Now gives the time that decides who is due and each digest's date; nil means time.Now.
	Now func() time.Time
	// Avalanche checks that each area's avalanche forecast is out before a send. Nil means no check:
	// every digest goes out at once.
	Avalanche AvalancheSource
	// Units gives each person's units. Nil means every email is in inches.
	Units Units
	// SendTimes gives each account's own send time. Nil means everyone has morningemail.Default.
	SendTimes SendTimes
	// MaxFailedSends stops the run after this many sends in a row fail, so a failing mail provider
	// can't use up the day's send cap (MEDI-204). ErrAlreadySent is not a failure. 0 means no limit.
	MaxFailedSends int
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
	// NotDue is how many invited emails were passed over because their send time has not come today, or was
	// more than morningemail.CatchUp ago.
	NotDue int
	// AllOff is how many invited emails have saved areas but the daily email off for every one, so got no
	// email.
	AllOff int
	// AlreadySent is how many invited emails already had today's digest (another run claimed it).
	AlreadySent int
	// Waiting is how many invited emails got no email because, before the person's wait-until time, an
	// avalanche forecast was not out or an area could not be read. A later run sends to them.
	Waiting int
	// Late is how many of the sent emails went out at or after the wait-until time without an avalanche
	// forecast, with a note saying so.
	Late int
	// AreasUnread is how many areas in the sent emails had a forecast Medi could not read, so the
	// email says so for them. Before the wait-until time such a person waits instead; this counts only sends
	// at or after it.
	AreasUnread int
	// Failed is how many invited emails got no email because a step failed, or because the run
	// stopped (its time ran out, or too many sends failed in a row) before it reached them.
	Failed int
	// SendsStopped is true when the run stopped after Options.MaxFailedSends sends in a row failed.
	SendsStopped bool
	// CapReached is true when the run stopped at the send cap with invited people left to visit. They
	// have no claim, so the next run sends to them.
	CapReached bool
}

// NobodyDue reports whether the run found no one it could send to now: everyone is outside their sending
// hours, or has no account or no area. A person who already has today's email is still inside them.
func (r Report) NobodyDue() bool { return r.NotDue+r.NoAreas == r.Invited }

// CollectionHour reports whether now is from 07:00 to 08:00 in Denver. A run then takes the steps after the
// emails (the measured water and avalanche history among them) also with nobody due. Those collect for every
// day, whenever people get their email, so they must not depend on anyone's send time (MEDI-780, ADR-0965).
// The schedule's runs at 07:00, 07:15 and 07:30 fall in it.
func CollectionHour(now time.Time) bool {
	return PastCutoff(now, 7*time.Hour) && !PastCutoff(now, 8*time.Hour)
}

// Service runs the digest.
type Service struct {
	invites   Invites
	accounts  Accounts
	areas     Areas
	cond      Conditions
	sent      SentLog
	mailer    Mailer
	logger    *slog.Logger
	sendCap   int
	now       func() time.Time
	avalanche AvalancheSource
	units     Units
	sendTimes SendTimes
	maxFailed int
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
		sendCap: opts.SendCap, now: opts.Now, avalanche: opts.Avalanche, units: opts.Units, sendTimes: opts.SendTimes, maxFailed: opts.MaxFailedSends}
}

// Run sends one digest to each invited email that is due, with at least one saved area whose daily email is on
// and with no sent record for today, once every avalanche forecast it waits for is out or the person's
// wait-until time has passed. It returns an error when it can't start (the invite list can't be read or is over MaxRecipients) or when ctx
// ends; then the people it had not reached count as failed, so the report's counts add up to Invited.
// A failure for one email is logged, counted in Report.Failed, and the run goes on. At the send cap,
// or after Options.MaxFailedSends failed sends in a row, it logs that and stops.
func (s *Service) Run(ctx context.Context) (Report, error) {
	now := s.now()
	emails, err := s.invites.List(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("read the invite list: %w", err)
	}
	emails = unique(emails)
	report := Report{Invited: len(emails)}
	if len(emails) > MaxRecipients {
		return report, ErrTooManyRecipients
	}
	attempts, failedInARow := 0, 0
	for i, email := range emails {
		if err := ctx.Err(); err != nil {
			report.Failed += len(emails) - i
			s.logger.Error("digest: the run's time is up; counting the people not reached as failed", "not_reached", len(emails)-i)
			return report, err
		}
		if s.maxFailed > 0 && failedInARow >= s.maxFailed {
			report.SendsStopped = true
			report.Failed += len(emails) - i
			s.logger.Error("digest: sends failed in a row; stopping this run", "failed_in_a_row", failedInARow, "not_reached", len(emails)-i)
			break
		}
		// Logs name the person by a short hash, not the email, so they can go to shared logs later.
		who := slog.String("recipient", RecipientID(email))
		ids, err := s.accounts.UserIDs(ctx, email)
		if err != nil {
			report.Failed++
			s.logger.Error("digest: could not look up the account; skipping", who, "error", err)
			continue
		}
		if len(ids) == 0 {
			report.NoAreas++
			continue
		}
		times := s.sendTimesFor(ctx, ids, now, who)
		if !times.Due(now) {
			report.NotDue++
			continue
		}
		day, waitOver := times.Day(now), times.WaitOver(now)
		// Before the areas, so a person who has today's email costs no forecast lookup and never counts as waiting.
		sent, err := s.sent.Sent(ctx, email, day)
		if err != nil {
			report.Failed++
			s.logger.Error("digest: could not read the sent record; skipping", who, "day", day, "error", err)
			continue
		}
		if sent {
			report.AlreadySent++
			continue
		}
		list, leftOut, err := s.areasFor(ctx, ids, who)
		if err != nil {
			report.Failed++
			s.logger.Error("digest: could not read the saved areas; skipping", who, "error", err)
			continue
		}
		if len(list) == 0 {
			if leftOut > 0 {
				report.AllOff++
			} else {
				report.NoAreas++
			}
			continue
		}
		missing, stopped := s.missingAvalanche(ctx, list, times.Noon(now), who)
		if len(missing) > 0 && !waitOver {
			report.Waiting++
			s.logger.Info("digest: waiting for the avalanche forecast", who, "areas_missing", len(missing))
			continue
		}
		if !waitOver {
			// Before the claim, so nothing has to be given back and the other areas are not read for nothing.
			if unready := s.unready(ctx, list, who); unready > 0 {
				report.Waiting++
				s.logger.Warn("digest: some areas could not be looked up; waiting for a later run", who, "areas", len(list), "areas_unread", unready)
				continue
			}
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
		msg, unread, err := s.compose(ctx, email, ids, list, now, times, leftOut > 0, missing, stopped, who)
		if err != nil {
			report.Failed++
			s.logger.Error("digest: could not write the email; releasing the claim so a later run retries", who, "error", err)
			s.release(ctx, email, day, who)
			continue
		}
		if unread > 0 && !waitOver {
			// The lookups worked but a forecast failed. Give the claim back, or it would stop every later
			// run. Nothing was sent, so the send cap doesn't count it; the forecast reads have their own
			// limit, Conditions' cap on points a run.
			s.logger.Warn("digest: some areas could not be read; releasing the claim and waiting for a later run", who, "areas", len(list), "areas_unread", unread)
			if s.release(ctx, email, day, who) {
				report.Waiting++
				attempts--
			} else {
				report.Failed++ // the claim stays, so no later run sends today's email
			}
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
			failedInARow++
			s.logger.Error("digest: could not send the email; releasing the claim so a later run retries", who, "error", err)
			s.release(ctx, email, day, who)
			continue
		}
		failedInARow = 0
		report.Sent++
		if unread > 0 {
			report.AreasUnread += unread
			s.logger.Warn("digest: sent after the wait with areas that could not be read", who, "areas", len(list), "areas_unread", unread)
		}
		if len(missing) > 0 {
			report.Late++
			s.logger.Info("digest: sent without the avalanche forecast, after the wait", who, "areas", len(list), "areas_missing", len(missing))
			continue
		}
		s.logger.Info("digest: sent", who, "areas", len(list))
	}
	return report, nil
}

// sendTimesFor is when the person gets their email. Accounts that share the address share the earliest send
// time any of them saved, with its zone and its wait; when none saved one, it is the default. It is also the
// default when one can't be read, which it logs.
func (s *Service) sendTimesFor(ctx context.Context, ids []string, now time.Time, who slog.Attr) morningemail.Settings {
	if s.sendTimes == nil {
		return morningemail.Default()
	}
	var chosen []morningemail.Settings
	for _, id := range ids {
		settings, saved, err := s.sendTimes.Get(ctx, id)
		if err != nil {
			s.logger.Warn("digest: could not read the send time; using the default", who, "error", err)
			return morningemail.Default()
		}
		if saved {
			chosen = append(chosen, settings)
		}
	}
	if len(chosen) == 0 {
		return morningemail.Default()
	}
	return morningemail.Earliest(chosen, now)
}

// PastCutoff reports whether now is at or after cutoff, a time of day in America/Denver, on that
// day there. The phone's morning summary and CollectionHour go by it. It is a wall-clock time, so it stays 07:30 on the
// days daylight saving starts or ends.
func PastCutoff(now time.Time, cutoff time.Duration) bool {
	local := now.In(denver)
	h, m := int(cutoff/time.Hour), int(cutoff%time.Hour/time.Minute)
	return !now.Before(time.Date(local.Year(), local.Month(), local.Day(), h, m, 0, 0, denver))
}

// missingAvalanche returns the indexes in list of the areas without an avalanche forecast for the day with this
// noon, in two sets: missing, which the run waits for and names, and stopped, whose center is not likely to
// publish this morning. An area with no zone or an off-season center needs no forecast and is in
// neither. A failed lookup counts as missing, so the run waits and, after the wait, says so instead
// of sending as if all were well.
func (s *Service) missingAvalanche(ctx context.Context, list []Area, noon time.Time, who slog.Attr) (missing, stopped map[int]bool) {
	if s.avalanche == nil {
		return nil, nil
	}
	missing, stopped = map[int]bool{}, map[int]bool{}
	for i, a := range list {
		f, err := s.avalanche.Forecast(ctx, a.Latitude, a.Longitude)
		switch {
		case errors.Is(err, ErrNoAvalanche):
		case errors.Is(err, ErrAvalancheNone):
			stopped[i] = true
		case err != nil:
			s.logger.Warn("digest: could not look up the avalanche forecast; counting it as not out", who, "error", err)
			missing[i] = true
		case validAt(noon, f):
		case likelyBy(noon, f):
			missing[i] = true
		default:
			stopped[i] = true
		}
	}
	return missing, stopped
}

// unready counts the areas whose point can't be looked up now, so their forecast could not be read.
func (s *Service) unready(ctx context.Context, list []Area, who slog.Attr) int {
	n := 0
	for _, a := range list {
		if err := s.cond.Ready(ctx, a); err != nil {
			n++
			s.logger.Warn("digest: could not look up an area", who, "error", err)
		}
	}
	return n
}

// compose reads the forecasts and writes the email, and says how many areas could not be read. Before
// the person's wait is over, with any unread, it writes nothing: the caller waits. A run stopped meanwhile gets an
// error, not an email whose areas all say their forecast could not be read. The units and the summaries come
// last, once the email is sure to go. A run stopped while it asks for them still writes the email, without the rest.
func (s *Service) compose(ctx context.Context, email string, ids []string, list []Area, now time.Time, times morningemail.Settings, someLeftOut bool, missing, stopped map[int]bool, who slog.Attr) (Message, int, error) {
	reports := s.reports(ctx, list, who)
	unread := 0
	for i := range reports {
		reports[i].Forecast.NotOut = missing[i]
		reports[i].Forecast.Stopped = stopped[i]
		if reports[i].Forecast.Failed {
			unread++
		}
	}
	if err := ctx.Err(); err != nil {
		return Message{}, unread, err
	}
	if unread > 0 && !times.WaitOver(now) {
		return Message{}, unread, nil // the caller waits; no email is written
	}
	u := s.unitsFor(ctx, ids, list, who)
	for i := range reports {
		if !reports[i].Forecast.Failed {
			reports[i].Forecast.Summary, reports[i].Forecast.SummaryMadeAt = s.cond.Summary(ctx, reports[i].Area)
		}
	}
	msg, err := writeEmail(email, reports, now, times.Zone, someLeftOut, u)
	msg.Day = times.Day(now)
	return msg, unread, err
}

// unitsFor is the units of one person's email: inches when they can't be read, which it logs.
func (s *Service) unitsFor(ctx context.Context, ids []string, list []Area, who slog.Attr) units {
	if s.units == nil {
		return units{}
	}
	metric, err := s.units.Metric(ctx, ids, list)
	if err != nil {
		s.logger.Warn("digest: could not read the units; writing the email in inches", who, "error", err)
		return units{}
	}
	return units{metric: metric}
}

// release gives the claim back, even when the run's time is up, so the person isn't skipped for the
// day. False means the claim is still there.
func (s *Service) release(ctx context.Context, email, day string, who slog.Attr) bool {
	if err := s.sent.Release(context.WithoutCancel(ctx), email, day); err != nil {
		s.logger.Error("digest: could not release the claim; this person gets no digest today", who, "day", day, "error", err)
		return false
	}
	return true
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

// areasFor gathers the areas for one email, from the accounts with its address (a Firebase setting allows two):
// those of every account but the ones whose daily email is off, and how many it left out. An area saved in two
// accounts stays in when either has it on. When a choice can't be read, it logs that and leaves none out.
func (s *Service) areasFor(ctx context.Context, ids []string, who slog.Attr) (list []Area, leftOut int, err error) {
	var all []Area
	for _, id := range ids {
		list, err := s.areas.List(ctx, id)
		if err != nil {
			return nil, 0, err
		}
		all = append(all, list...)
	}
	if slices.ContainsFunc(all, func(a Area) bool { return a.ChoiceUnread }) {
		s.logger.Warn("digest: could not read the daily email choices; keeping every area", who, "areas", len(all))
		return all, 0, nil
	}
	for _, a := range all {
		if a.EmailOff {
			leftOut++
			continue
		}
		list = append(list, a)
	}
	return list, leftOut, nil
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

// AreaURL is the portal's forecast page for a point, with origin the portal's address; "" when there is no
// origin. It keeps every digit: the page matches a saved area to within about a metre, and shows the AI
// summary only on a match.
func AreaURL(origin string, latitude, longitude float64) string {
	origin = strings.TrimRight(strings.TrimSpace(origin), "/")
	if origin == "" {
		return ""
	}
	degrees := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	return origin + "/forecast?latitude=" + degrees(latitude) + "&longitude=" + degrees(longitude)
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
