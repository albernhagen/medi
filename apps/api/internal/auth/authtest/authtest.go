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
	"sync"
	"time"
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

// Invites is a fake auth.InviteList: the emails in it are invited, compared as stored. Set Err to
// make every lookup fail. Calls counts lookups. Safe for one goroutine at a time.
type Invites struct {
	Emails map[string]bool
	Err    error
	Calls  int
}

// NewInvites returns a fake list of these emails, normalised the way auth.NewService asks.
func NewInvites(emails ...string) *Invites {
	list := &Invites{Emails: map[string]bool{}}
	for _, e := range emails {
		list.Emails[e] = true
	}
	return list
}

// IsInvited reports whether the email is in the list, or Err.
func (f *Invites) IsInvited(_ context.Context, email string) (bool, error) {
	f.Calls++
	if f.Err != nil {
		return false, f.Err
	}
	return f.Emails[email], nil
}
