// Package authtest makes Firebase-shaped ID tokens for tests: signed with a throwaway RSA key, or
// unsigned like the Auth emulator's.
package authtest

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"medi/internal/auth"
)

// ProjectID is the project the test tokens are made for.
const ProjectID = "demo-medi"

// KeyID is the key ID signed tokens carry.
const KeyID = "test-key"

var (
	keyOnce sync.Once
	key     *rsa.PrivateKey
)

// Key returns one throwaway 2048-bit key per test binary.
func Key() *rsa.PrivateKey {
	keyOnce.Do(func() {
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			panic(err)
		}
		key = k
	})
	return key
}

// Keys is a fake auth.KeySource that knows KeyID only.
type Keys struct{}

// PublicKey returns the test key for KeyID.
func (Keys) PublicKey(_ context.Context, keyID string) (*rsa.PublicKey, error) {
	if keyID != KeyID {
		return nil, errors.New("unknown key ID")
	}
	return &Key().PublicKey, nil
}

// Claims returns valid claims for email at now, for ProjectID.
func Claims(email string, now time.Time) map[string]any {
	return map[string]any{
		"iss":            "https://securetoken.google.com/" + ProjectID,
		"aud":            ProjectID,
		"sub":            "uid-1",
		"iat":            now.Add(-time.Minute).Unix(),
		"exp":            now.Add(time.Hour).Unix(),
		"email":          email,
		"email_verified": true,
	}
}

// Signed returns an RS256 token over claims, signed with Key and carrying KeyID.
func Signed(claims map[string]any) string {
	unsigned := part(map[string]any{"alg": "RS256", "kid": KeyID, "typ": "JWT"}) + "." + part(claims)
	digest := sha256.Sum256([]byte(unsigned))
	sig, err := rsa.SignPKCS1v15(rand.Reader, Key(), crypto.SHA256, digest[:])
	if err != nil {
		panic(err)
	}
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(sig)
}

// Unsigned returns a token shaped like the Auth emulator's: alg "none" and no signature.
func Unsigned(claims map[string]any) string {
	return part(map[string]any{"alg": "none", "typ": "JWT"}) + "." + part(claims) + "."
}

func part(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

// Invites is a fake auth.InviteList, with emails compared as stored. Set Err to make every lookup fail and
// MarkErr every MarkUsed. Calls counts lookups. Safe for one goroutine at a time, but MarkUsed may run
// beside it, as auth.Service calls it.
type Invites struct {
	Err     error
	MarkErr error
	Calls   int

	mu    sync.Mutex
	days  map[string]string // by invited email: the day MarkUsed stored, or ""
	marks []string
}

// NewInvites returns a fake list of these emails, normalised the way auth.NewService asks.
func NewInvites(emails ...string) *Invites {
	list := &Invites{days: map[string]string{}}
	for _, e := range emails {
		list.Add(e)
	}
	return list
}

// Add invites the email. One already invited keeps its day.
func (f *Invites) Add(email string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.days[email]; !ok {
		f.days[email] = ""
	}
}

// Remove takes the email off the list, and its day with it.
func (f *Invites) Remove(email string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.days, email)
}

// Find returns the email's entry with the day MarkUsed stored, or Err.
func (f *Invites) Find(_ context.Context, email string) (auth.Invite, bool, error) {
	f.Calls++
	if f.Err != nil {
		return auth.Invite{}, false, f.Err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	day, ok := f.days[email]
	if !ok {
		return auth.Invite{}, false, nil
	}
	return auth.Invite{Email: email, LastUsedOn: day}, true, nil
}

// MarkUsed stores the day, or returns MarkErr. For an email not on the list it is an error and adds nothing.
func (f *Invites) MarkUsed(_ context.Context, email, day string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.marks = append(f.marks, email+" "+day)
	if f.MarkErr != nil {
		return f.MarkErr
	}
	if _, ok := f.days[email]; !ok {
		return errors.New("no such invite")
	}
	f.days[email] = day
	return nil
}

// Marks returns every MarkUsed call so far, as "email day".
func (f *Invites) Marks() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.marks)
}
