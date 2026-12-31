// Package auth checks who is calling the API (ADR-0059). It verifies a Firebase ID token and
// checks the token's email against the invite list. It holds no network or framework code: the
// signing keys come through the KeySource port, which internal/auth/googlekeys implements, and the
// invite list through the InviteList port, which internal/auth/firestoreinvites implements.
package auth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"strings"
	"time"

	"medi/internal/ttlcache"
)

// ErrUnauthenticated means the token is missing, malformed, unsigned, expired, made for another
// project or carries an unverified email. The caller answers 401.
var ErrUnauthenticated = errors.New("not signed in")

// ErrNotInvited means the token is valid but its email is not on the invite list. The caller
// answers 403.
var ErrNotInvited = errors.New("not invited")

// ErrKeysUnavailable means the signing keys could not be fetched, so a token could not be checked.
// The caller answers 503: the token may be fine.
var ErrKeysUnavailable = errors.New("signing keys unavailable")

// ErrInvitesUnavailable means the invite list could not be read. The caller answers 503 and lets
// nobody in: the email may or may not be invited.
var ErrInvitesUnavailable = errors.New("invite list unavailable")

// MaxTokenBytes caps the token the verifier reads. Firebase ID tokens are about 1 KB.
const MaxTokenBytes = 4096

// clockSkew is how far in the future a token's issue time may be, for clocks that drift.
const clockSkew = 5 * time.Minute

// User is a signed-in, invited person.
type User struct {
	UID   string
	Email string
}

// KeySource returns the RSA public key Google signed Firebase ID tokens with, by key ID. It
// returns ErrKeysUnavailable when it could not fetch the keys and another error for an unknown ID.
type KeySource interface {
	PublicKey(ctx context.Context, keyID string) (*rsa.PublicKey, error)
}

// VerifierOptions configures a Verifier.
type VerifierOptions struct {
	// ProjectID is the Firebase project the token must be made for (its audience and issuer).
	ProjectID string
	// Keys checks RS256 signatures. Required unless AllowUnsigned is set.
	Keys KeySource
	// AllowUnsigned accepts the Auth emulator's unsigned tokens (alg "none") instead of signed
	// ones. Config allows it only on a developer machine with a demo- project.
	AllowUnsigned bool
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// Verifier checks Firebase ID tokens.
type Verifier struct {
	projectID     string
	issuer        string
	keys          KeySource
	allowUnsigned bool
	now           func() time.Time
}

// NewVerifier returns a Verifier, or an error when the options can't check any token.
func NewVerifier(opts VerifierOptions) (*Verifier, error) {
	if strings.TrimSpace(opts.ProjectID) == "" {
		return nil, errors.New("auth: a Firebase project ID is required")
	}
	if !opts.AllowUnsigned && opts.Keys == nil {
		return nil, errors.New("auth: a key source is required to check signed tokens")
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &Verifier{
		projectID:     opts.ProjectID,
		issuer:        "https://securetoken.google.com/" + opts.ProjectID,
		keys:          opts.Keys,
		allowUnsigned: opts.AllowUnsigned,
		now:           now,
	}, nil
}

type tokenHeader struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
}

type tokenClaims struct {
	Iss           string `json:"iss"`
	Aud           string `json:"aud"`
	Sub           string `json:"sub"`
	Exp           int64  `json:"exp"`
	Iat           int64  `json:"iat"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
}

// Verify checks the token's signature, issuer, audience, expiry, issue time, subject and verified
// email, and returns who it is for. Any failure but missing keys is ErrUnauthenticated.
func (v *Verifier) Verify(ctx context.Context, token string) (User, error) {
	if token == "" || len(token) > MaxTokenBytes {
		return User{}, ErrUnauthenticated
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return User{}, ErrUnauthenticated
	}
	var header tokenHeader
	if err := decodePart(parts[0], &header); err != nil {
		return User{}, ErrUnauthenticated
	}
	if err := v.checkSignature(ctx, header, parts); err != nil {
		return User{}, err
	}
	var claims tokenClaims
	if err := decodePart(parts[1], &claims); err != nil {
		return User{}, ErrUnauthenticated
	}
	if err := v.checkClaims(claims); err != nil {
		return User{}, err
	}
	return User{UID: claims.Sub, Email: claims.Email}, nil
}

func (v *Verifier) checkSignature(ctx context.Context, header tokenHeader, parts []string) error {
	if v.allowUnsigned {
		// The emulator signs nothing. Accept only that shape, so a forged RS256 header can't
		// pass without a key either.
		if header.Alg == "none" && parts[2] == "" {
			return nil
		}
		return ErrUnauthenticated
	}
	if header.Alg != "RS256" || header.Kid == "" || parts[2] == "" {
		return ErrUnauthenticated
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return ErrUnauthenticated
	}
	key, err := v.keys.PublicKey(ctx, header.Kid)
	if errors.Is(err, ErrKeysUnavailable) {
		return err
	}
	if err != nil {
		return ErrUnauthenticated
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature); err != nil {
		return ErrUnauthenticated
	}
	return nil
}

func (v *Verifier) checkClaims(c tokenClaims) error {
	now := v.now()
	switch {
	case c.Iss != v.issuer, c.Aud != v.projectID:
		return ErrUnauthenticated
	case c.Sub == "" || len(c.Sub) > 128:
		return ErrUnauthenticated
	case c.Exp == 0 || !now.Before(time.Unix(c.Exp, 0)):
		return ErrUnauthenticated
	case c.Iat == 0 || time.Unix(c.Iat, 0).After(now.Add(clockSkew)):
		return ErrUnauthenticated
	case c.Email == "" || !c.EmailVerified:
		return ErrUnauthenticated
	}
	return nil
}

func decodePart(part string, into any) error {
	raw, err := base64.RawURLEncoding.DecodeString(part)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("decode token part: %w", err)
	}
	return nil
}

// Invite is one person's entry on the invite list.
type Invite struct {
	Email string
	// LastUsedOn is the UTC day the person last used Medi, such as 2026-12-31. Empty when there is none.
	LastUsedOn string
	// NotUsedYet means the person was invited since Medi keeps that day and hasn't used it. With neither
	// this nor a day there is no record: they were invited earlier and haven't been back (ADR-0229).
	NotUsedYet bool
	// ReadsCAIC is the owner's stored choice that the person reads CAIC's full Regional Discussion
	// (ADR-0239). internal/invites decides who does read it: MEDI_CAIC_OWNEREMAIL and the limit count too.
	ReadsCAIC bool
}

// MaxCAICReaders is the most people who read CAIC's full Regional Discussion, those MEDI_CAIC_OWNEREMAIL
// names and those the owner chose on the Admin page together. The risk with CAIC's terms is accepted
// person by person, never for everyone invited (ADR-0144, ADR-0239).
const MaxCAICReaders = 3

// InviteList is the port for the invite list (MEDI-94). It gets the normalised email, and its errors
// never hold it; internal/auth/firestoreinvites implements it over Firestore.
type InviteList interface {
	// Find returns the email's entry and whether there is one, or an error when the list could not be read.
	Find(ctx context.Context, email string) (Invite, bool, error)
	// MarkUsed stores the day on the email's entry. It must never make an entry: when there is none, the
	// person was removed, and it returns an error. It has its own timeout.
	MarkUsed(ctx context.Context, email, day string) error
}

// InviteCacheTTL is the longest Service remembers that an email is invited, so a removed email is
// refused within this time.
const InviteCacheTTL = 60 * time.Second

// NotInvitedCacheTTL is how long Service remembers that an email is not invited: long enough that a
// stranger's requests can't each cost a read, short enough that a new invite works almost at once.
const NotInvitedCacheTTL = 5 * time.Second

// maxCachedAnswers caps how many emails Service remembers an answer for.
const maxCachedAnswers = 1000

// NormaliseEmail is the form the invite list stores and compares: trimmed and lower-cased.
func NormaliseEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// maxEmailLength is the longest address SMTP allows.
const maxEmailLength = 254

// ErrInvalidEmail means the text is not one plain email address. It never holds the text.
var ErrInvalidEmail = errors.New("not an email address, such as friend@example.com")

// CheckEmail returns the normalised email, or ErrInvalidEmail when raw is not one plain address.
func CheckEmail(raw string) (string, error) {
	email := NormaliseEmail(raw)
	if len(email) > maxEmailLength || strings.ContainsAny(email, " \t\r\n") {
		return "", ErrInvalidEmail
	}
	// "Friend <friend@example.com>" parses too, but is not what the invite list compares.
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email {
		return "", ErrInvalidEmail
	}
	return email, nil
}

// InviteID is the invite document ID for an email: the hex SHA-256 of its normalised form, so the
// ID never shows the email and the same email always has the same ID.
func InviteID(email string) string {
	sum := sha256.Sum256([]byte(NormaliseEmail(email)))
	return hex.EncodeToString(sum[:])
}

// TokenVerifier is what Service needs from a Verifier.
type TokenVerifier interface {
	Verify(ctx context.Context, token string) (User, error)
}

// Service answers who the caller is: a valid token for an invited email.
type Service struct {
	verifier TokenVerifier
	invites  InviteList
	now      func() time.Time
	logger   *slog.Logger
	answers  *ttlcache.Cache[bool] // by normalised email: whether it is invited
}

// NewService returns a Service over a verifier and the invite list. A nil now means time.Now. The logger
// is required.
func NewService(verifier TokenVerifier, invites InviteList, now func() time.Time, logger *slog.Logger) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{verifier: verifier, invites: invites, now: now, logger: logger, answers: ttlcache.New[bool](maxCachedAnswers)}
}

// Me returns the caller, ErrUnauthenticated for a bad token, ErrNotInvited for a valid token whose
// email is not on the list, ErrKeysUnavailable, or ErrInvitesUnavailable when the list could not
// be read.
func (s *Service) Me(ctx context.Context, token string) (User, error) {
	user, err := s.verifier.Verify(ctx, token)
	if err != nil {
		return User{}, err
	}
	if err := s.CheckInvited(ctx, user.Email); err != nil {
		return User{}, err
	}
	return user, nil
}

// CheckInvited returns nil when the email is on the invite list, ErrNotInvited when it is not, or
// ErrInvitesUnavailable. It shares Me's remembered answers. The caller must have checked that the email is
// the caller's own.
func (s *Service) CheckInvited(ctx context.Context, email string) error {
	ok, err := s.isInvited(ctx, email)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotInvited
	}
	return nil
}

// isInvited asks the invite list, unless it answered for this email less than InviteCacheTTL (a yes) or
// NotInvitedCacheTTL (a no) ago. Requests for the same email that arrive together share one lookup.
func (s *Service) isInvited(ctx context.Context, email string) (bool, error) {
	e := NormaliseEmail(email)
	if e == "" {
		return false, nil
	}
	return s.answers.Load(e, s.now(),
		func() (bool, error) {
			// The lookup is shared, so one caller hanging up must not fail the others. The adapter has
			// its own timeout.
			ctx := context.WithoutCancel(ctx)
			invite, invited, err := s.invites.Find(ctx, e)
			if err != nil && !errors.Is(err, ErrInvitesUnavailable) {
				err = fmt.Errorf("%w: %v", ErrInvitesUnavailable, err)
			}
			if err != nil || !invited {
				return false, err
			}
			if today := s.now().UTC().Format(time.DateOnly); invite.LastUsedOn < today {
				// Nobody waits for the write. There is at most one a lookup, so one a minute for each invited
				// person, and only until one succeeds.
				go s.markUsed(ctx, e, today)
			}
			return true, nil
		},
		func(invited bool, err error) time.Duration {
			switch {
			case err != nil:
				return 0
			case invited:
				return InviteCacheTTL
			default:
				return NotInvitedCacheTTL
			}
		})
}

// markUsed stores the day the person used Medi. A failure costs only the day: the next lookup tries again.
func (s *Service) markUsed(ctx context.Context, email, day string) {
	if err := s.invites.MarkUsed(ctx, email, day); err != nil {
		s.logger.Warn("could not store the day an invited person used Medi", "error", err)
	}
}

type userKey struct{}

// WithUser returns a copy of ctx that carries the signed-in, invited user, for the handlers after
// the API's sign-in check.
func WithUser(ctx context.Context, user User) context.Context {
	return context.WithValue(ctx, userKey{}, user)
}

// UserFrom returns the user the sign-in check put in ctx, and false when there is none.
func UserFrom(ctx context.Context) (User, bool) {
	user, ok := ctx.Value(userKey{}).(User)
	return user, ok
}
