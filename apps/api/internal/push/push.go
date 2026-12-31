// Package push signs a person's devices up for Medi's notifications and sends them one (MEDI-583,
// ADR-0251). It holds the rules: which addresses may be called, how many devices and notifications a
// person may have, and that only an invited person gets any. Devices are kept behind the Store port
// (internal/push/firestoredevices) and sending is behind the Pusher port (internal/push/webpush).
//
// A device's endpoint and keys let anyone who has them reach that device, so no error or log line here
// holds one.
package push

import (
	"context"
	"crypto/ecdh"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"medi/internal/auth"
)

const (
	// MaxDevices is how many devices one person may sign up.
	MaxDevices = 10
	// DailyLimit is how many notifications one person may be sent in a UTC day, all devices together.
	DailyLimit = 200
	// MaxLabelRunes is the longest device label, in characters.
	MaxLabelRunes = 40

	maxEndpointBytes = 2048
	authSecretBytes  = 16
	deviceIDLength   = 2 * sha256.Size // hex
	testTTL          = 5 * time.Minute
)

// Errors the service returns. None holds an endpoint or a key.
var (
	ErrInvalidUser     = errors.New("this account can't have devices")
	ErrInvalidEndpoint = errors.New("the endpoint is not an https address of a known push server")
	ErrInvalidKeys     = errors.New("the device's keys are not a P-256 public key and a 16-byte secret in base64url")
	ErrInvalidLabel    = errors.New("the label must be 1 to 40 characters")
	ErrLimitReached    = errors.New("you have the most devices allowed; remove one first")
	ErrNotFound        = errors.New("no such device")
	ErrNotInvited      = errors.New("this person is not invited")
	ErrNoDevices       = errors.New("this person has no device that takes notifications")
	ErrDailyLimit      = errors.New("the day's notifications are used up")
	// ErrGone means the push server says the device no longer takes notifications (404 or 410).
	ErrGone = errors.New("the device no longer accepts notifications")
	// ErrSendFailed means the push server refused the notification or could not be reached.
	ErrSendFailed = errors.New("the notification could not be sent")
)

// Subscription is what a browser gives to reach it: an address at its maker's push server, the
// device's public key (P-256) and a shared secret, the last two in base64url.
type Subscription struct {
	Endpoint string
	P256DH   string
	Auth     string
}

// Device is one signed-up phone or computer. LastSuccessAt is zero until a push server has taken a
// notification for it.
type Device struct {
	ID string
	Subscription
	Label         string
	CreatedAt     time.Time
	LastSuccessAt time.Time
}

// Urgency tells the push server whether the notification may wait to save the device's battery.
type Urgency string

const (
	// UrgencyHigh is for a notification someone is waiting for, or a warning.
	UrgencyHigh Urgency = "high"
	// UrgencyNormal is for one that can wait a little.
	UrgencyNormal Urgency = "normal"
)

// Message is one notification. Navigate is the full address it opens. TTL is how long the push server
// keeps it for a device that is offline.
type Message struct {
	Title    string
	Body     string
	Navigate string
	TTL      time.Duration
	Urgency  Urgency
}

// Store keeps each person's devices. Every method returns ErrInvalidUser for a user ID it can't store
// under. Its errors never hold an endpoint or a key.
type Store interface {
	List(ctx context.Context, userID string) ([]Device, error)
	// Get returns ErrNotFound for a missing device or another person's.
	Get(ctx context.Context, userID, deviceID string) (Device, error)
	// Save adds the device, or ErrLimitReached when the person has max others. One saved before under
	// the same ID keeps its CreatedAt and LastSuccessAt, and is returned with them.
	Save(ctx context.Context, userID string, device Device, max int) (Device, error)
	// Delete returns ErrNotFound for a missing device.
	Delete(ctx context.Context, userID, deviceID string) error
	// MarkSuccess stores the time on an existing device; it never makes one.
	MarkSuccess(ctx context.Context, userID, deviceID string, at time.Time) error
	// CountSend counts one notification on the UTC day, or returns ErrDailyLimit when limit are counted.
	CountSend(ctx context.Context, userID, day string, limit int) error
}

// Pusher sends one encrypted, signed notification. It must refuse an endpoint CheckEndpoint refuses,
// return ErrGone when the push server says the device is gone, and wrap ErrSendFailed when it refuses the
// notification or can't be reached. Its errors never hold the endpoint or a key.
type Pusher interface {
	// PublicKey is the server's public key in base64url, which a browser needs to sign up.
	PublicKey() string
	Push(ctx context.Context, to Subscription, message Message) error
}

// InviteList is the part of auth.InviteList the sender needs.
type InviteList interface {
	Find(ctx context.Context, email string) (auth.Invite, bool, error)
}

// Options configures a Service. Every field is required.
type Options struct {
	Store   Store
	Pusher  Pusher
	Invites InviteList
	// PublicURL is Medi's own https address, which a notification opens.
	PublicURL string
	Now       func() time.Time
	Logger    *slog.Logger
}

// Service signs devices up and sends to them.
type Service struct {
	opts Options
}

// NewService returns a Service.
func NewService(opts Options) *Service {
	opts.PublicURL = strings.TrimRight(opts.PublicURL, "/")
	return &Service{opts: opts}
}

// PublicKey is the server's public key in base64url.
func (s *Service) PublicKey() string { return s.opts.Pusher.PublicKey() }

// pushHosts are the browser makers' push servers: Safari, Chrome and Edge on Android, and Firefox.
var pushHosts = []string{"web.push.apple.com", "fcm.googleapis.com", "updates.push.services.mozilla.com"}

// windowsPushSuffix ends every push server of Edge on Windows.
const windowsPushSuffix = ".notify.windows.com"

// CheckEndpoint returns ErrInvalidEndpoint unless the address, which a browser sent and anyone could
// have made up, is https with no port, at a known push server, with no user name.
func CheckEndpoint(endpoint string) error {
	if len(endpoint) > maxEndpointBytes {
		return ErrInvalidEndpoint
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return ErrInvalidEndpoint
	}
	// u.Host, not u.Hostname(), refuses an address with a port.
	if !slices.Contains(pushHosts, u.Host) && !isWindowsPushHost(u.Host) {
		return ErrInvalidEndpoint
	}
	return nil
}

// isWindowsPushHost reports whether host is one or more plain labels before windowsPushSuffix.
func isWindowsPushHost(host string) bool {
	labels, ok := strings.CutSuffix(host, windowsPushSuffix)
	if !ok {
		return false
	}
	for label := range strings.SplitSeq(labels, ".") {
		if label == "" || strings.Trim(label, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
			return false
		}
	}
	return true
}

// DeviceID is a device's ID: the hex SHA-256 of its endpoint, so signing up again gives the same
// device and the ID never shows the endpoint.
func DeviceID(endpoint string) string {
	sum := sha256.Sum256([]byte(endpoint))
	return hex.EncodeToString(sum[:])
}

func validDeviceID(id string) bool {
	return len(id) == deviceIDLength && strings.Trim(id, "0123456789abcdef") == ""
}

// DecodeKeys returns the device's public key and secret, or ErrInvalidKeys. Base64 padding is allowed.
func (s Subscription) DecodeKeys() (*ecdh.PublicKey, []byte, error) {
	point, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(s.P256DH, "="))
	if err != nil {
		return nil, nil, ErrInvalidKeys
	}
	key, err := ecdh.P256().NewPublicKey(point)
	if err != nil {
		return nil, nil, ErrInvalidKeys
	}
	secret, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(s.Auth, "="))
	if err != nil || len(secret) != authSecretBytes {
		return nil, nil, ErrInvalidKeys
	}
	return key, secret, nil
}

func normaliseLabel(label string) (string, error) {
	label = strings.TrimSpace(label)
	if label == "" || !utf8.ValidString(label) || utf8.RuneCountInString(label) > MaxLabelRunes ||
		strings.ContainsFunc(label, unicode.IsControl) {
		return "", ErrInvalidLabel
	}
	return label, nil
}

// Add signs a device up for the person's notifications. Signing the same one up again replaces its keys
// and label.
func (s *Service) Add(ctx context.Context, userID string, sub Subscription, label string) (Device, error) {
	if err := CheckEndpoint(sub.Endpoint); err != nil {
		return Device{}, err
	}
	if _, _, err := sub.DecodeKeys(); err != nil {
		return Device{}, err
	}
	label, err := normaliseLabel(label)
	if err != nil {
		return Device{}, err
	}
	return s.opts.Store.Save(ctx, userID, Device{
		ID: DeviceID(sub.Endpoint), Subscription: sub, Label: label, CreatedAt: s.opts.Now(),
	}, MaxDevices)
}

// List returns the person's devices, oldest first.
func (s *Service) List(ctx context.Context, userID string) ([]Device, error) {
	list, err := s.opts.Store.List(ctx, userID)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(list, func(a, b Device) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return list, nil
}

// Remove deletes one of the person's devices.
func (s *Service) Remove(ctx context.Context, userID, deviceID string) error {
	if !validDeviceID(deviceID) {
		return ErrNotFound
	}
	return s.opts.Store.Delete(ctx, userID, deviceID)
}

// SendTest sends a fixed test notification to one of the person's devices. It opens Areas and not "/",
// which would show someone signed out the marketing page and no way back.
func (s *Service) SendTest(ctx context.Context, user auth.User, deviceID string) error {
	return s.send(ctx, user, deviceID, Message{
		Title:    "Medi",
		Body:     "Notifications work on this device.",
		Navigate: s.opts.PublicURL + "/areas",
		TTL:      testTTL,
		Urgency:  UrgencyHigh,
	})
}

// HasDevices reports whether the person has any device signed up.
func (s *Service) HasDevices(ctx context.Context, userID string) (bool, error) {
	list, err := s.opts.Store.List(ctx, userID)
	return len(list) > 0, err
}

// Notify sends the message to every device the person has (MEDI-587). It worked when at least one push
// server took it: sending again would repeat it there. Otherwise nothing went out, and the error is
// ErrNoDevices when no device is left, or wraps what stopped the sends, such as ErrNotInvited or
// ErrDailyLimit.
func (s *Service) Notify(ctx context.Context, user auth.User, message Message) error {
	devices, err := s.List(ctx, user.UID)
	if err != nil {
		return err
	}
	took := 0
	var failed []error
	for _, d := range devices {
		err := s.send(ctx, user, d.ID, message)
		switch {
		case err == nil:
			took++
		case !errors.Is(err, ErrGone) && !errors.Is(err, ErrNotFound):
			failed = append(failed, err)
		}
		if errors.Is(err, ErrNotInvited) || errors.Is(err, ErrDailyLimit) {
			break // the same for every other device
		}
	}
	switch {
	case took > 0:
		if len(failed) > 0 {
			s.opts.Logger.Warn("some of a person's devices did not get a notification", "took", took, "failed", len(failed), "error", errors.Join(failed...))
		}
		return nil
	case len(failed) > 0:
		return errors.Join(failed...)
	}
	return ErrNoDevices
}

// send is the one way out to a push server. It asks the invite list itself, with no remembered answer,
// and counts the notification before it sends, so nothing goes out when either can't be read. It deletes
// a device its push server says is gone.
func (s *Service) send(ctx context.Context, user auth.User, deviceID string, message Message) error {
	if !validDeviceID(deviceID) {
		return ErrNotFound
	}
	_, invited, err := s.opts.Invites.Find(ctx, auth.NormaliseEmail(user.Email))
	if err != nil {
		if !errors.Is(err, auth.ErrInvitesUnavailable) {
			err = fmt.Errorf("%w: %v", auth.ErrInvitesUnavailable, err)
		}
		return err
	}
	if !invited {
		return ErrNotInvited
	}
	device, err := s.opts.Store.Get(ctx, user.UID, deviceID)
	if err != nil {
		return err
	}
	if err := s.opts.Store.CountSend(ctx, user.UID, s.opts.Now().UTC().Format(time.DateOnly), DailyLimit); err != nil {
		return err
	}
	err = s.opts.Pusher.Push(ctx, device.Subscription, message)

	// What the push server said is worth keeping even when the caller has hung up. The store has its own
	// timeout.
	ctx = context.WithoutCancel(ctx)
	switch {
	case errors.Is(err, ErrGone):
		if derr := s.opts.Store.Delete(ctx, user.UID, device.ID); derr != nil && !errors.Is(derr, ErrNotFound) {
			s.opts.Logger.Error("could not delete a device that no longer accepts notifications", "error", derr)
		}
	case err == nil:
		if merr := s.opts.Store.MarkSuccess(ctx, user.UID, device.ID, s.opts.Now()); merr != nil && !errors.Is(merr, ErrNotFound) {
			s.opts.Logger.Warn("could not store a device's last success", "error", merr)
		}
	}
	return err
}
