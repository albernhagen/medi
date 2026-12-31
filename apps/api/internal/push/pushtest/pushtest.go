// Package pushtest has fakes for tests of phone notifications: an in-memory push.Store, a browser that
// signs up and reads what it is sent, and a push server. RunStoreContract is what every push.Store must
// do.
package pushtest

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/push"
)

// Store is an in-memory push.Store. Set Err to make every call fail.
type Store struct {
	Err error

	mu      sync.Mutex
	devices map[string]map[string]push.Device // by user ID, then device ID
	sends   map[string]int                    // by user ID and day
}

var _ push.Store = (*Store)(nil)

// NewStore returns an empty Store.
func NewStore() *Store {
	return &Store{devices: map[string]map[string]push.Device{}, sends: map[string]int{}}
}

// check locks the store and returns its unlock, and the error every method gives for this user ID.
func (s *Store) check(userID string) (func(), error) {
	s.mu.Lock()
	if s.Err != nil {
		return s.mu.Unlock, s.Err
	}
	if userID == "" || strings.Contains(userID, "/") {
		return s.mu.Unlock, push.ErrInvalidUser
	}
	return s.mu.Unlock, nil
}

// List returns the person's devices, in map order.
func (s *Store) List(_ context.Context, userID string) ([]push.Device, error) {
	unlock, err := s.check(userID)
	defer unlock()
	if err != nil {
		return nil, err
	}
	list := make([]push.Device, 0, len(s.devices[userID]))
	for _, d := range s.devices[userID] {
		list = append(list, d)
	}
	return list, nil
}

// Get returns one device.
func (s *Store) Get(_ context.Context, userID, deviceID string) (push.Device, error) {
	unlock, err := s.check(userID)
	defer unlock()
	if err != nil {
		return push.Device{}, err
	}
	d, ok := s.devices[userID][deviceID]
	if !ok {
		return push.Device{}, push.ErrNotFound
	}
	return d, nil
}

// Save adds or replaces the device.
func (s *Store) Save(_ context.Context, userID string, device push.Device, max int) (push.Device, error) {
	unlock, err := s.check(userID)
	defer unlock()
	if err != nil {
		return push.Device{}, err
	}
	if old, ok := s.devices[userID][device.ID]; ok {
		device.CreatedAt, device.LastSuccessAt = old.CreatedAt, old.LastSuccessAt
	} else if len(s.devices[userID]) >= max {
		return push.Device{}, push.ErrLimitReached
	}
	if s.devices[userID] == nil {
		s.devices[userID] = map[string]push.Device{}
	}
	s.devices[userID][device.ID] = device
	return device, nil
}

// Delete removes the device.
func (s *Store) Delete(_ context.Context, userID, deviceID string) error {
	unlock, err := s.check(userID)
	defer unlock()
	if err != nil {
		return err
	}
	if _, ok := s.devices[userID][deviceID]; !ok {
		return push.ErrNotFound
	}
	delete(s.devices[userID], deviceID)
	return nil
}

// MarkSuccess stores the time on the device.
func (s *Store) MarkSuccess(_ context.Context, userID, deviceID string, at time.Time) error {
	unlock, err := s.check(userID)
	defer unlock()
	if err != nil {
		return err
	}
	d, ok := s.devices[userID][deviceID]
	if !ok {
		return push.ErrNotFound
	}
	d.LastSuccessAt = at
	s.devices[userID][deviceID] = d
	return nil
}

// CountSend counts one notification.
func (s *Store) CountSend(_ context.Context, userID, day string, limit int) error {
	unlock, err := s.check(userID)
	defer unlock()
	if err != nil {
		return err
	}
	key := userID + "/" + day
	if s.sends[key] >= limit {
		return push.ErrDailyLimit
	}
	s.sends[key]++
	return nil
}

// Browser is one signed-up browser: it holds the private half of the keys in its Subscription.
type Browser struct {
	push.Subscription
	key    *ecdh.PrivateKey
	secret []byte
}

// NewBrowser makes a browser's keys for the endpoint.
func NewBrowser(t *testing.T, endpoint string) *Browser {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	secret := make([]byte, 16)
	_, _ = rand.Read(secret)
	return &Browser{key: key, secret: secret, Subscription: push.Subscription{
		Endpoint: endpoint,
		P256DH:   base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		Auth:     base64.RawURLEncoding.EncodeToString(secret),
	}}
}

// Decrypt reads an encrypted notification as the browser does (RFC 8291), or fails the test.
func (b *Browser) Decrypt(t *testing.T, body []byte) string {
	t.Helper()
	if len(body) < 86 || body[20] != 65 || binary.BigEndian.Uint32(body[16:20]) != 4096 {
		t.Fatalf("body of %d bytes has no aes128gcm header for a 65-byte key and 4096-byte records", len(body))
	}
	salt, sender, ciphertext := body[:16], body[21:86], body[86:]
	public, err := ecdh.P256().NewPublicKey(sender)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := b.key.ECDH(public)
	if err != nil {
		t.Fatal(err)
	}
	derive := func(secret, salt []byte, info string, n int) []byte {
		out, err := hkdf.Key(sha256.New, secret, salt, info, n)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	input := derive(shared, b.secret, "WebPush: info\x00"+string(b.key.PublicKey().Bytes())+string(sender), 32)
	block, err := aes.NewCipher(derive(input, salt, "Content-Encoding: aes128gcm\x00", 16))
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := gcm.Open(nil, derive(input, salt, "Content-Encoding: nonce\x00", 12), ciphertext, nil)
	if err != nil || len(plain) == 0 || plain[len(plain)-1] != 2 {
		t.Fatalf("the browser can't read the notification: %v", err)
	}
	return string(plain[:len(plain)-1])
}

// Request is one call the push server got.
type Request struct {
	Method string
	URL    string // with the host the caller asked for
	Header http.Header
	Body   []byte
}

// Token checks the request's VAPID signature with the server's public key and returns the claims.
func (r Request) Token(t *testing.T, publicKey string) map[string]any {
	t.Helper()
	params, ok := strings.CutPrefix(r.Header.Get("Authorization"), "vapid t=")
	token, key, ok2 := strings.Cut(params, ", k=")
	if !ok || !ok2 || key != publicKey {
		t.Fatalf("Authorization is not VAPID with the server's public key")
	}
	point, err := base64.RawURLEncoding.DecodeString(key)
	if err != nil {
		t.Fatal(err)
	}
	public, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), point)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token has %d parts", len(parts))
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(signature) != 64 {
		t.Fatalf("signature: %d bytes, %v", len(signature), err)
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(public, digest[:], new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])) {
		t.Fatal("the signature does not match the token")
	}
	var header, claims map[string]any
	for i, into := range []*map[string]any{&header, &claims} {
		raw, err := base64.RawURLEncoding.DecodeString(parts[i])
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, into); err != nil {
			t.Fatal(err)
		}
	}
	if header["alg"] != "ES256" || header["typ"] != "JWT" {
		t.Errorf("token header = %v", header)
	}
	return claims
}

// Server is a push server that answers for every host over real HTTPS. Set Status and Location before a
// call; the status is 201 until then.
type Server struct {
	Status   int
	Location string

	server   *httptest.Server
	mu       sync.Mutex
	requests []Request
}

// NewServer starts a push server for one test.
func NewServer(t *testing.T) *Server {
	t.Helper()
	s := &Server{Status: http.StatusCreated}
	s.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.requests = append(s.requests, Request{Method: r.Method, URL: "https://" + r.Host + r.URL.RequestURI(), Header: r.Header.Clone(), Body: body})
		s.mu.Unlock()
		if s.Location != "" {
			w.Header().Set("Location", s.Location)
		}
		w.WriteHeader(s.Status)
	}))
	t.Cleanup(s.server.Close)
	return s
}

// Transport connects every address to this server.
func (s *Server) Transport() http.RoundTripper {
	transport := s.server.Client().Transport.(*http.Transport).Clone()
	transport.TLSClientConfig.ServerName = "example.com" // the name on httptest's certificate
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, s.server.Listener.Addr().String())
	}
	return transport
}

// Requests returns the calls so far.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

// NewKeyPEM makes a P-256 private key in PEM (PKCS#8), as MEDI_PUSH_PRIVATEKEY holds it.
func NewKeyPEM(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}
