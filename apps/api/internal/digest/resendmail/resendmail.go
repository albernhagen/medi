// Package resendmail is the adapter for digest.Mailer over Resend's REST API (MEDI-203, ADR-0088, ADR-0107).
// It posts to https://api.resend.com/emails with no SDK, a timeout, a bounded answer and no
// redirects (a redirect would carry the API key to another host).
//
// Before each request it takes one send from a digest.SendCounter, capped at DailyCap per UTC day.
// If the count can't be read or written, or the cap is used up, nothing is sent. A send that fails
// after the count was taken still uses its count; the cap errs on the side of fewer emails.
//
// Each digest request carries an Idempotency-Key made from a hash of the recipient and the date in their time zone, so one
// person gets at most one digest a day, whatever its content. Resend answers a second request with the
// same content as it answered the first, and one with other content with 409, which Send returns as
// digest.ErrAlreadySent. Errors carry the HTTP status, plus
// Resend's error name and a reason when this package knows them (see refusal): never the key, the
// address or Resend's answer text, which can quote the address.
package resendmail

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"medi/internal/digest"
)

// Endpoint is Resend's send URL.
const Endpoint = "https://api.resend.com/emails"

// DailyCap is the most emails sent per UTC day. Resend's free tier allows 100 a day, shared with
// another project that stops at about 20.
const DailyCap = 50

// Timeout bounds one request.
const Timeout = 10 * time.Second

// MaxBodyBytes caps the text and HTML parts together (25 areas at their caps are about 170 KB), and MaxAnswerBytes the answer read from Resend.
const (
	MaxBodyBytes   = 192 << 10
	MaxAnswerBytes = 64 << 10
)

// Options configures a Mailer.
type Options struct {
	// APIKey is the Resend key. Required; never logged.
	APIKey string
	// From is the sender, such as `Medi <digest@example.com>`. Required.
	From string
	// Counter holds the daily count. Required.
	Counter digest.SendCounter
	// Logger receives the refusal line. Nil discards.
	Logger *slog.Logger
	// Now gives the time; nil is time.Now.
	Now func() time.Time
	// Key makes each request's Idempotency-Key from the message and the time. Nil is the digest's
	// one email per person and day (IdempotencyKey). Another kind of email needs its own, or it would
	// use up the recipient's digest for that day (WelcomeKey, AlertKey).
	Key func(msg digest.Message, now time.Time) string
	// URL replaces Endpoint, for tests.
	URL string
	// HTTPClient makes the call; nil gets one with Timeout and no redirects.
	HTTPClient *http.Client
}

// Mailer sends each message with one Resend request.
type Mailer struct {
	key     string
	from    string
	counter digest.SendCounter
	logger  *slog.Logger
	now     func() time.Time
	idemKey func(msg digest.Message, now time.Time) string
	url     string
	http    *http.Client
}

var _ digest.Mailer = (*Mailer)(nil)

// New returns a Mailer, or an error when an option is missing or the sender is not one address.
func New(opts Options) (*Mailer, error) {
	if strings.TrimSpace(opts.APIKey) == "" {
		return nil, errors.New("resendmail: an API key is required")
	}
	if strings.ContainsAny(opts.APIKey, "\r\n \t") {
		return nil, errors.New("resendmail: the API key is not a valid header value")
	}
	if opts.Counter == nil {
		return nil, errors.New("resendmail: a send counter is required")
	}
	if err := checkAddress(opts.From); err != nil {
		return nil, fmt.Errorf("resendmail: the sender: %w", err)
	}
	m := &Mailer{key: opts.APIKey, from: opts.From, counter: opts.Counter, logger: opts.Logger, now: opts.Now, idemKey: opts.Key, url: opts.URL, http: opts.HTTPClient}
	if m.logger == nil {
		m.logger = slog.New(slog.DiscardHandler)
	}
	if m.now == nil {
		m.now = time.Now
	}
	if m.idemKey == nil {
		// The reader's own day, not the UTC one or Denver's: in another zone two mornings can be one day there,
		// and the first one's key would block the second's email.
		m.idemKey = func(msg digest.Message, now time.Time) string {
			if msg.Day == "" { // not written by a digest run
				return IdempotencyKey(msg.To, digest.Day(now))
			}
			return IdempotencyKey(msg.To, msg.Day)
		}
	}
	if m.url == "" {
		m.url = Endpoint
	}
	if m.http == nil {
		m.http = &http.Client{
			Timeout:       Timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	}
	return m, nil
}

func checkAddress(s string) error {
	if strings.ContainsAny(s, "\r\n") {
		return errors.New("the address has a line break")
	}
	if _, err := mail.ParseAddress(s); err != nil {
		return errors.New("not an email address")
	}
	return nil
}

type payload struct {
	From    string   `json:"from"`
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	Text    string   `json:"text,omitempty"`
	HTML    string   `json:"html,omitempty"`
}

// IdempotencyKey is the key for one recipient on one digest.Message.Day: a SHA-256 of the lower-cased address
// and the date, so it holds no address.
func IdempotencyKey(to, day string) string {
	sum := sha256.Sum256([]byte("medi-digest\n" + strings.ToLower(strings.TrimSpace(to)) + "\n" + day))
	return "medi-digest-" + hex.EncodeToString(sum[:16])
}

// WelcomeKey is the Options.Key for the invite welcome email (MEDI-362, ADR-0149): one email per
// recipient and minute, so a double press sends once and "Send again" a minute later still sends. Its
// prefix differs from the digest's, so a welcome never blocks that day's digest.
func WelcomeKey(msg digest.Message, now time.Time) string {
	sum := sha256.Sum256([]byte("medi-welcome\n" + strings.ToLower(strings.TrimSpace(msg.To)) + "\n" + now.UTC().Format("2006-01-02T15:04")))
	return "medi-welcome-" + hex.EncodeToString(sum[:16])
}

// AlertKey is the Options.Key for the alert email (MEDI-587, ADR-0323): one per recipient, content and
// digest.Day. A person can get several alert emails a day, and one that is sent again after its answer was
// lost has the same content, so Resend doesn't send it twice.
func AlertKey(msg digest.Message, now time.Time) string {
	sum := sha256.Sum256([]byte("medi-alert\n" + strings.ToLower(strings.TrimSpace(msg.To)) + "\n" + digest.Day(now) + "\n" + msg.Subject + "\n" + msg.Body))
	return "medi-alert-" + hex.EncodeToString(sum[:16])
}

// Send takes one send from the daily count, then posts the message once.
func (m *Mailer) Send(ctx context.Context, msg digest.Message) error {
	if err := checkAddress(msg.To); err != nil {
		return fmt.Errorf("resendmail: the recipient: %w", err)
	}
	if strings.ContainsAny(msg.Subject, "\r\n") {
		return errors.New("resendmail: the subject has a line break")
	}
	if msg.Body == "" && msg.HTML == "" {
		return errors.New("resendmail: the message has no body")
	}
	if len(msg.Body)+len(msg.HTML) > MaxBodyBytes {
		return fmt.Errorf("resendmail: the body is over %d bytes", MaxBodyBytes)
	}
	body, err := json.Marshal(payload{From: m.from, To: []string{msg.To}, Subject: msg.Subject, Text: msg.Body, HTML: msg.HTML})
	if err != nil {
		return fmt.Errorf("resendmail: encode: %w", err)
	}
	now := m.now()
	day := now.UTC().Format(time.DateOnly)
	if _, err := m.counter.Take(ctx, day, DailyCap); err != nil {
		if errors.Is(err, digest.ErrDailyLimit) {
			m.logger.Warn("daily email cap reached; not sending", "cap", DailyCap, "day", day)
			return fmt.Errorf("resendmail: the cap of %d emails a day is used up: %w", DailyCap, digest.ErrDailyLimit)
		}
		return errors.New("resendmail: not sending: the daily count could not be read or written")
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.url, bytes.NewReader(body))
	if err != nil {
		return errors.New("resendmail: build request")
	}
	req.Header.Set("Authorization", "Bearer "+m.key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", m.idemKey(msg, now))
	resp, err := m.http.Do(req)
	if err != nil {
		// A transport error can quote the URL and so on; say only what kind it was.
		if ctx.Err() != nil {
			return fmt.Errorf("resendmail: request: %w", ctx.Err())
		}
		return errors.New("resendmail: the request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	// A body that can't be read only loses the reason; the status still counts.
	answer, _ := io.ReadAll(io.LimitReader(resp.Body, MaxAnswerBytes))
	if resp.StatusCode == http.StatusConflict {
		return fmt.Errorf("resendmail: Resend answered 409: %w", digest.ErrAlreadySent)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("resendmail: Resend answered %d%s", resp.StatusCode, refusal(answer))
	}
	return nil
}

// knownNames are the error names Resend documents for a send
// (https://resend.com/docs/api-reference/errors). Any other name is left out of the error.
var knownNames = map[string]bool{
	"application_error": true, "daily_quota_exceeded": true, "invalid_idempotency_key": true,
	"invalid_parameter": true, "invalid_permission": true, "method_not_allowed": true,
	"missing_api_key": true, "missing_required_field": true, "monthly_quota_exceeded": true,
	"not_found": true, "rate_limit_exceeded": true, "restricted_api_key": true,
	"service_unavailable": true, "suspended_api_key": true, "validation_error": true,
}

// knownReasons turn a phrase in Resend's message into our own words. One name, validation_error, covers
// most refusals, so the name alone doesn't say what to fix. The phrases are from the same page.
var knownReasons = []struct{ phrase, reason string }{
	{"domain is not verified", "the sender's domain is not verified in Resend; check MEDI_DIGEST_FROM"},
	{"you can only send testing emails to your own email address", "without a verified domain, Resend only mails the account's owner"},
	{"api key is invalid", "the API key is not valid"},
	{"api key is not active", "the API key is not active"},
}

// refusal says why Resend refused, as " (name: reason)", or "" when the answer isn't one it knows. It
// is built only from the fixed text above, so nothing Resend quotes back can reach a log.
func refusal(answer []byte) string {
	var body struct {
		Name    string `json:"name"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(answer, &body); err != nil {
		return ""
	}
	var parts []string
	if knownNames[body.Name] {
		parts = append(parts, body.Name)
	}
	message := strings.ToLower(body.Message)
	for _, k := range knownReasons {
		if strings.Contains(message, k.phrase) {
			parts = append(parts, k.reason)
			break
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, ": ") + ")"
}
