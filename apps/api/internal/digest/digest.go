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
// The package owns its ports and imports no other Medi package; cmd/digest adapts the invite list,
// the saved areas store, the Firebase Auth lookup and the forecast sources to them.
package digest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strings"
	"unicode"
)

// MaxRecipients caps the emails one run sends. Medi is for about 10 friends; a longer invite list
// means something is wrong, so the run stops instead of mailing everyone on it.
const MaxRecipients = 100

// Subject is the subject line of every digest.
const Subject = "Your Medi areas"

// Area is the part of a saved area the digest shows.
type Area struct {
	Name      string
	PlaceName string
	Latitude  float64
	Longitude float64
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
	// Failed is how many invited emails got no email because a step failed.
	Failed int
}

// Service runs the digest.
type Service struct {
	invites  Invites
	accounts Accounts
	areas    Areas
	cond     Conditions
	mailer   Mailer
	logger   *slog.Logger
}

// NewService returns a Service over its ports.
func NewService(invites Invites, accounts Accounts, areas Areas, cond Conditions, mailer Mailer, logger *slog.Logger) *Service {
	return &Service{invites: invites, accounts: accounts, areas: areas, cond: cond, mailer: mailer, logger: logger}
}

// Run sends one digest to each invited email with at least one saved area. It returns an error
// only when it can't start: the invite list can't be read or is over MaxRecipients. A failure for
// one email is logged, counted in Report.Failed, and the run goes on.
func (s *Service) Run(ctx context.Context) (Report, error) {
	emails, err := s.invites.List(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("read the invite list: %w", err)
	}
	emails = unique(emails)
	report := Report{Invited: len(emails)}
	if len(emails) > MaxRecipients {
		return report, ErrTooManyRecipients
	}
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
		msg, err := Compose(email, s.reports(ctx, list, who))
		if err != nil {
			report.Failed++
			s.logger.Error("digest: could not write the email; skipping", who, "error", err)
			continue
		}
		if err := s.mailer.Send(ctx, msg); err != nil {
			report.Failed++
			s.logger.Error("digest: could not send the email; going on with the rest", who, "error", err)
			continue
		}
		report.Sent++
		s.logger.Info("digest: sent", who, "areas", len(list))
	}
	return report, nil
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
