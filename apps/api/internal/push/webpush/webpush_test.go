package webpush_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"medi/internal/push"
	"medi/internal/push/pushtest"
	"medi/internal/push/webpush"
)

var (
	now     = time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	message = push.Message{Title: "Medi", Body: "Snow & wind", Navigate: "https://medi.example.com/areas",
		TTL: 5 * time.Minute, Urgency: push.UrgencyHigh}
)

const endpoint = "https://web.push.apple.com/QSecretPath?t=1"

func newClient(t *testing.T, transport http.RoundTripper) *webpush.Client {
	t.Helper()
	key, err := webpush.ParseKey(pushtest.NewKeyPEM(t))
	if err != nil {
		t.Fatal(err)
	}
	client, err := webpush.New(webpush.Options{Key: key, Contact: "https://medi.example.com", UserAgent: "medi-test",
		Now: func() time.Time { return now }, Transport: transport})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestPush_GivenADevice_ThenOneRequestItCanReadSignedForThatServer(t *testing.T) {
	server, browser := pushtest.NewServer(t), pushtest.NewBrowser(t, endpoint)
	client := newClient(t, server.Transport())
	if err := client.Push(context.Background(), browser.Subscription, message); err != nil {
		t.Fatal(err)
	}
	requests := server.Requests()
	if len(requests) != 1 || requests[0].Method != http.MethodPost || requests[0].URL != endpoint {
		t.Fatalf("requests = %+v", requests)
	}
	for name, want := range map[string]string{
		"Content-Encoding": "aes128gcm", "TTL": "300", "Urgency": "high", "User-Agent": "medi-test",
	} {
		if got := requests[0].Header.Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	var got struct {
		WebPush      int `json:"web_push"`
		Notification struct{ Title, Body, Navigate string }
	}
	if err := json.Unmarshal([]byte(browser.Decrypt(t, requests[0].Body)), &got); err != nil {
		t.Fatal(err)
	}
	if got.WebPush != 8030 || got.Notification.Title != "Medi" || got.Notification.Body != "Snow & wind" ||
		got.Notification.Navigate != "https://medi.example.com/areas" {
		t.Errorf("payload = %+v", got)
	}
	claims := requests[0].Token(t, client.PublicKey())
	if claims["aud"] != "https://web.push.apple.com" || claims["sub"] != "https://medi.example.com" {
		t.Errorf("claims = %v", claims)
	}
	if exp := time.Unix(int64(claims["exp"].(float64)), 0); !exp.After(now) || exp.After(now.Add(24*time.Hour)) {
		t.Errorf("token expires at %v, want within 24 hours", exp)
	}
}

func TestPush_GivenTheSameMessageTwice_ThenTheBodiesDiffer(t *testing.T) {
	server, browser := pushtest.NewServer(t), pushtest.NewBrowser(t, endpoint)
	client := newClient(t, server.Transport())
	for range 2 {
		if err := client.Push(context.Background(), browser.Subscription, message); err != nil {
			t.Fatal(err)
		}
	}
	a, b := server.Requests()[0].Body, server.Requests()[1].Body
	if string(a[:16]) == string(b[:16]) || string(a[21:86]) == string(b[21:86]) {
		t.Error("a salt or one-time key was used twice")
	}
}

func TestPush_GivenAnEndpointOffTheList_ThenNoCall(t *testing.T) {
	server := pushtest.NewServer(t)
	for _, bad := range []string{"https://evil.example.com/x", "http://web.push.apple.com/x"} {
		err := newClient(t, server.Transport()).Push(context.Background(), pushtest.NewBrowser(t, bad).Subscription, message)
		if !errors.Is(err, push.ErrInvalidEndpoint) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	if n := len(server.Requests()); n != 0 {
		t.Errorf("%d requests sent", n)
	}
}

func TestPush_GivenThePushServersAnswer_ThenGoneOrFailedWithNoSecretInTheError(t *testing.T) {
	for status, want := range map[int]error{
		http.StatusOK: nil, http.StatusNotFound: push.ErrGone, http.StatusGone: push.ErrGone,
		http.StatusForbidden: push.ErrSendFailed, http.StatusTooManyRequests: push.ErrSendFailed,
		http.StatusInternalServerError: push.ErrSendFailed,
	} {
		server, browser := pushtest.NewServer(t), pushtest.NewBrowser(t, endpoint)
		server.Status = status
		err := newClient(t, server.Transport()).Push(context.Background(), browser.Subscription, message)
		if !errors.Is(err, want) {
			t.Errorf("%d: err = %v, want %v", status, err, want)
		}
		checkNoSecret(t, err, browser)
	}
}

func TestPush_GivenARedirect_ThenItIsNotFollowed(t *testing.T) {
	server, browser := pushtest.NewServer(t), pushtest.NewBrowser(t, endpoint)
	server.Status, server.Location = http.StatusTemporaryRedirect, "https://evil.example.com/x"
	err := newClient(t, server.Transport()).Push(context.Background(), browser.Subscription, message)
	if !errors.Is(err, push.ErrSendFailed) || len(server.Requests()) != 1 {
		t.Errorf("err = %v after %d requests", err, len(server.Requests()))
	}
}

type failingTransport struct{ err error }

func (f failingTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, f.err }

func TestPush_GivenNoAnswer_ThenFailedWithNoSecretInTheError(t *testing.T) {
	browser := pushtest.NewBrowser(t, endpoint)
	for name, cause := range map[string]error{"refused": errors.New("dial " + endpoint), "timeout": context.DeadlineExceeded} {
		err := newClient(t, failingTransport{cause}).Push(context.Background(), browser.Subscription, message)
		if !errors.Is(err, push.ErrSendFailed) {
			t.Errorf("%s: %v", name, err)
		}
		checkNoSecret(t, err, browser)
	}
}

func TestPush_GivenAPayloadOverOneRecord_ThenRefused(t *testing.T) {
	server := pushtest.NewServer(t)
	long := message
	long.Body = strings.Repeat("x", 4000)
	err := newClient(t, server.Transport()).Push(context.Background(), pushtest.NewBrowser(t, endpoint).Subscription, long)
	if err == nil || len(server.Requests()) != 0 {
		t.Errorf("err = %v, %d requests", err, len(server.Requests()))
	}
}

func checkNoSecret(t *testing.T, err error, b *pushtest.Browser) {
	t.Helper()
	if err == nil {
		return
	}
	for _, secret := range []string{"QSecretPath", "apple", b.P256DH, b.Auth} {
		if strings.Contains(err.Error(), secret) {
			t.Errorf("the error holds %q: %v", secret, err)
		}
	}
}

func pemOf(kind string, der []byte, err error) string {
	if err != nil {
		panic(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}))
}

func TestParseKey_GivenAP256KeyInEitherForm_ThenRead(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pkcs8, err8 := x509.MarshalPKCS8PrivateKey(key)
	sec1, err1 := x509.MarshalECPrivateKey(key)
	for name, text := range map[string]string{
		"PKCS#8":                pemOf("PRIVATE KEY", pkcs8, err8),
		"SEC 1":                 pemOf("EC PRIVATE KEY", sec1, err1),
		"openssl ecparam's two": pemOf("EC PARAMETERS", []byte{6, 8, 42, 134, 72, 206, 61, 3, 1, 7}, nil) + pemOf("EC PRIVATE KEY", sec1, err1),
	} {
		if got, err := webpush.ParseKey(text); err != nil || !got.Equal(key) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestParseKey_GivenAnythingElse_ThenErrKeyOnly(t *testing.T) {
	p384, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	p384DER, errP384 := x509.MarshalPKCS8PrivateKey(p384)
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	rsaDER, errRSA := x509.MarshalPKCS8PrivateKey(rsaKey)
	publicDER, errPub := x509.MarshalPKIXPublicKey(&p384.PublicKey)
	for name, text := range map[string]string{
		"not PEM":    "hunter2",
		"P-384":      pemOf("PRIVATE KEY", p384DER, errP384),
		"RSA":        pemOf("PRIVATE KEY", rsaDER, errRSA),
		"public key": pemOf("PUBLIC KEY", publicDER, errPub),
		"bad DER":    pemOf("PRIVATE KEY", []byte("hunter2"), nil),
	} {
		if _, err := webpush.ParseKey(text); err != webpush.ErrKey {
			t.Errorf("%s: %v, want exactly ErrKey", name, err)
		}
	}
}

func TestNew_GivenAContactThatIsNotHTTPS_ThenAnError(t *testing.T) {
	key, err := webpush.ParseKey(pushtest.NewKeyPEM(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, contact := range []string{"", "http://localhost:3000", "mailto:someone@example.com", "medi.example.com"} {
		if _, err := webpush.New(webpush.Options{Key: key, Contact: contact, Now: time.Now}); err == nil {
			t.Errorf("%q was accepted", contact)
		}
	}
}
