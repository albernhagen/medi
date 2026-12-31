// Package webpush is the adapter for push.Pusher over Web Push (MEDI-583, ADR-0251), the browsers' own
// standard: a POST to the device's endpoint (RFC 8030) whose body only that device can read (RFC 8291,
// in RFC 8188's aes128gcm coding), signed with the server's key pair (VAPID, RFC 8292). It uses only
// Go's standard library.
//
// The body, before encryption, is Declarative Web Push JSON, which Safari on iOS 18.4 and later shows by
// itself and a service worker reads in other browsers.
package webpush

import (
	"bytes"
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
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"medi/internal/push"
)

const (
	// timeout bounds one call to a push server.
	timeout = 10 * time.Second
	// tokenLife is how long a signed token is good for; RFC 8292 allows at most 24 hours.
	tokenLife = 12 * time.Hour
	// declarativeWebPush marks the JSON as Declarative Web Push. The number is RFC 8030's.
	declarativeWebPush = 8030

	saltBytes   = 16
	recordBytes = 4096 // the one record's size, and the longest body every push server takes
	headerBytes = saltBytes + 4 + 1 + 65
	// maxPlaintextBytes leaves room for the header, the padding delimiter and the 16-byte GCM tag.
	maxPlaintextBytes = recordBytes - headerBytes - 1 - 16
)

// ErrKey means the text is not a P-256 private key in PEM. It never holds the text.
var ErrKey = errors.New("not a P-256 private key in PEM (PKCS#8 or SEC 1)")

// ParseKey reads the server's private key: PEM, as PKCS#8 ("PRIVATE KEY") or SEC 1 ("EC PRIVATE KEY",
// with or without the "EC PARAMETERS" block openssl writes before it).
func ParseKey(text string) (*ecdsa.PrivateKey, error) {
	block, rest := pem.Decode([]byte(text))
	if block != nil && block.Type == "EC PARAMETERS" {
		block, _ = pem.Decode(rest)
	}
	if block == nil {
		return nil, ErrKey
	}
	var parsed any
	var err error
	switch block.Type {
	case "PRIVATE KEY":
		parsed, err = x509.ParsePKCS8PrivateKey(block.Bytes)
	case "EC PRIVATE KEY":
		parsed, err = x509.ParseECPrivateKey(block.Bytes)
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	// The parser's own error is left out: nothing about the key belongs in a log.
	if err != nil || !ok || key.Curve != elliptic.P256() {
		return nil, ErrKey
	}
	return key, nil
}

// Options configures a Client.
type Options struct {
	// Key signs every request. Required.
	Key *ecdsa.PrivateKey
	// Contact is Medi's public https address, which push servers are told to reach Medi at.
	Contact string
	// UserAgent is sent on every request.
	UserAgent string
	Now       func() time.Time
	// Transport replaces http.DefaultTransport, for tests.
	Transport http.RoundTripper
}

// Client sends notifications to browser makers' push servers.
type Client struct {
	opts      Options
	publicKey string // base64url
	http      *http.Client
}

var _ push.Pusher = (*Client)(nil)

// New returns a Client, or an error when the key or the contact can't be used.
func New(opts Options) (*Client, error) {
	public, err := opts.Key.PublicKey.ECDH()
	if err != nil {
		return nil, ErrKey
	}
	if u, err := url.Parse(opts.Contact); err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil, errors.New("webpush: the contact must be an https address")
	}
	return &Client{
		opts:      opts,
		publicKey: base64.RawURLEncoding.EncodeToString(public.Bytes()),
		http: &http.Client{
			Transport: opts.Transport,
			Timeout:   timeout,
			// A redirect could lead off the list of push servers, so it is an answer like any other.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// PublicKey is the server's public key, uncompressed and in base64url, as a browser wants it.
func (c *Client) PublicKey() string { return c.publicKey }

// Push encrypts the message for the device, signs the request and sends it.
func (c *Client) Push(ctx context.Context, to push.Subscription, message push.Message) error {
	if err := push.CheckEndpoint(to.Endpoint); err != nil {
		return err
	}
	deviceKey, secret, err := to.DecodeKeys()
	if err != nil {
		return err
	}
	plaintext, err := payload(message)
	if err != nil {
		return err
	}
	// A new key pair and salt for every notification.
	ephemeral, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return fmt.Errorf("webpush: message key: %w", err)
	}
	salt := make([]byte, saltBytes)
	if _, err := rand.Read(salt); err != nil {
		return fmt.Errorf("webpush: salt: %w", err)
	}
	body, err := encrypt(plaintext, deviceKey, secret, ephemeral, salt)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, to.Endpoint, bytes.NewReader(body))
	if err != nil {
		return push.ErrInvalidEndpoint
	}
	token, err := c.token(req.URL)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "vapid t="+token+", k="+c.publicKey)
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", strconv.Itoa(int(message.TTL/time.Second)))
	req.Header.Set("Urgency", string(message.Urgency))
	req.Header.Set("User-Agent", c.opts.UserAgent)
	return c.do(req)
}

// do sends the request and reads only the answer's status. Go's own errors name the address, so none is
// passed on.
func (c *Client) do(req *http.Request) error {
	resp, err := c.http.Do(req)
	var netErr net.Error
	switch {
	case errors.As(err, &netErr) && netErr.Timeout():
		return fmt.Errorf("%w: the push server did not answer in time", push.ErrSendFailed)
	case err != nil:
		return fmt.Errorf("%w: the push server could not be reached", push.ErrSendFailed)
	}
	_ = resp.Body.Close()
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return nil
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return push.ErrGone
	default:
		return fmt.Errorf("%w: the push server answered %d", push.ErrSendFailed, resp.StatusCode)
	}
}

// payload is the message as Declarative Web Push JSON.
func payload(m push.Message) ([]byte, error) {
	raw, err := json.Marshal(map[string]any{
		"web_push":     declarativeWebPush,
		"notification": map[string]string{"title": m.Title, "body": m.Body, "navigate": m.Navigate},
	})
	if err != nil {
		return nil, fmt.Errorf("webpush: payload: %w", err)
	}
	if len(raw) > maxPlaintextBytes {
		return nil, fmt.Errorf("webpush: the payload is %d bytes, over %d", len(raw), maxPlaintextBytes)
	}
	return raw, nil
}

// encrypt is RFC 8291: it agrees a key with the device from its public key and secret and our one-time
// key, and returns the message as one aes128gcm record behind its header.
func encrypt(plaintext []byte, device *ecdh.PublicKey, secret []byte, ephemeral *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	shared, err := ephemeral.ECDH(device)
	if err != nil {
		return nil, push.ErrInvalidKeys
	}
	ourPublic := ephemeral.PublicKey().Bytes()
	info := "WebPush: info\x00" + string(device.Bytes()) + string(ourPublic)
	input, err := hkdf.Key(sha256.New, shared, secret, info, 32)
	if err != nil {
		return nil, fmt.Errorf("webpush: key: %w", err)
	}
	contentKey, err := hkdf.Key(sha256.New, input, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, fmt.Errorf("webpush: key: %w", err)
	}
	nonce, err := hkdf.Key(sha256.New, input, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, fmt.Errorf("webpush: nonce: %w", err)
	}
	block, err := aes.NewCipher(contentKey)
	if err != nil {
		return nil, fmt.Errorf("webpush: cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("webpush: cipher: %w", err)
	}
	out := make([]byte, 0, recordBytes)
	out = append(out, salt...)
	out = binary.BigEndian.AppendUint32(out, recordBytes)
	out = append(out, byte(len(ourPublic)))
	out = append(out, ourPublic...)
	// 2 marks the last record, with no padding after it.
	return gcm.Seal(out, nonce, append(bytes.Clone(plaintext), 2), nil), nil
}

// token is the signed proof of who sends: a JWT for this push server only.
func (c *Client) token(endpoint *url.URL) (string, error) {
	claims, err := json.Marshal(map[string]any{
		"aud": endpoint.Scheme + "://" + endpoint.Host,
		"exp": c.opts.Now().Add(tokenLife).Unix(),
		"sub": c.opts.Contact,
	})
	if err != nil {
		return "", fmt.Errorf("webpush: token: %w", err)
	}
	unsigned := base64.RawURLEncoding.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." +
		base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(unsigned))
	r, s, err := ecdsa.Sign(rand.Reader, c.opts.Key, digest[:])
	if err != nil {
		return "", fmt.Errorf("webpush: signature: %w", err)
	}
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}
