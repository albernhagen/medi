package googlekeys

import (
	"context"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"medi/internal/auth"
	"medi/internal/auth/authtest"
)

func certPEM(t *testing.T) string {
	t.Helper()
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "securetoken.system.gserviceaccount.com"},
		NotBefore:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:     time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	key := authtest.Key()
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func server(t *testing.T, calls *atomic.Int32, handler func(w http.ResponseWriter)) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		handler(w)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestPublicKey_GivenGooglesCertificates_ThenReturnsTheKeyAndCachesUntilMaxAge(t *testing.T) {
	body, _ := json.Marshal(map[string]string{authtest.KeyID: certPEM(t)})
	var calls atomic.Int32
	srv := server(t, &calls, func(w http.ResponseWriter) {
		w.Header().Set("Cache-Control", "public, max-age=600, must-revalidate")
		_, _ = w.Write(body)
	})
	clock := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	src := New(srv.Client(), srv.URL, func() time.Time { return clock })

	key, err := src.PublicKey(context.Background(), authtest.KeyID)
	if err != nil {
		t.Fatal(err)
	}
	if !key.Equal(&authtest.Key().PublicKey) {
		t.Error("returned a different key")
	}
	if _, err := src.PublicKey(context.Background(), "unknown"); err == nil || errors.Is(err, auth.ErrKeysUnavailable) {
		t.Errorf("unknown ID: err = %v, want a plain error", err)
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d before max-age, want 1 (an unknown ID must not refetch)", calls.Load())
	}
	clock = clock.Add(10 * time.Minute)
	if _, err := src.PublicKey(context.Background(), authtest.KeyID); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Errorf("calls = %d after max-age, want 2", calls.Load())
	}
}

func TestPublicKey_GivenABadAnswer_ThenKeysUnavailable(t *testing.T) {
	for name, handler := range map[string]func(w http.ResponseWriter){
		"500":       func(w http.ResponseWriter) { w.WriteHeader(http.StatusInternalServerError) },
		"not JSON":  func(w http.ResponseWriter) { _, _ = w.Write([]byte("<html>")) },
		"no keys":   func(w http.ResponseWriter) { _, _ = w.Write([]byte("{}")) },
		"not a PEM": func(w http.ResponseWriter) { _, _ = w.Write([]byte(`{"k":"nope"}`)) },
		"too large": func(w http.ResponseWriter) {
			_, _ = w.Write([]byte(`{"k":"` + strings.Repeat("a", maxBodyBytes) + `"}`))
		},
	} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			srv := server(t, &calls, handler)
			if _, err := New(srv.Client(), srv.URL, nil).PublicKey(context.Background(), "k"); !errors.Is(err, auth.ErrKeysUnavailable) {
				t.Errorf("err = %v, want ErrKeysUnavailable", err)
			}
		})
	}
}

func TestPublicKey_GivenAnOutage_ThenAsksGoogleOncePerTenSeconds(t *testing.T) {
	var calls atomic.Int32
	srv := server(t, &calls, func(w http.ResponseWriter) { w.WriteHeader(http.StatusInternalServerError) })
	clock := time.Unix(1_800_000_000, 0)
	src := New(srv.Client(), srv.URL, func() time.Time { return clock })
	ask := func() {
		t.Helper()
		if _, err := src.PublicKey(context.Background(), "k"); !errors.Is(err, auth.ErrKeysUnavailable) {
			t.Fatalf("err = %v, want ErrKeysUnavailable", err)
		}
	}
	ask()
	ask()
	if calls.Load() != 1 {
		t.Errorf("calls = %d within 10 seconds, want 1", calls.Load())
	}
	clock = clock.Add(failureTTL)
	ask()
	if calls.Load() != 2 {
		t.Errorf("calls = %d after 10 seconds, want 2", calls.Load())
	}
}

func TestPublicKey_GivenASlowFetch_ThenCallersShareItAndMayGiveUp(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	started := make(chan struct{})
	srv := server(t, &calls, func(w http.ResponseWriter) {
		close(started) // a second fetch would panic here
		<-release
		w.WriteHeader(http.StatusInternalServerError)
	})
	src := New(srv.Client(), srv.URL, nil)

	first := make(chan error, 1)
	go func() {
		_, err := src.PublicKey(context.Background(), "k")
		first <- err
	}()
	<-started

	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := src.PublicKey(gone, "k"); !errors.Is(err, auth.ErrKeysUnavailable) {
		t.Errorf("caller that gave up: err = %v, want ErrKeysUnavailable", err)
	}
	select {
	case err := <-first:
		t.Fatalf("the shared fetch ended early: %v", err)
	default:
	}

	close(release)
	if err := <-first; !errors.Is(err, auth.ErrKeysUnavailable) {
		t.Errorf("first caller: err = %v, want ErrKeysUnavailable", err)
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d, want 1 shared fetch", calls.Load())
	}
}

func TestCacheTTL_GivenHeaders_ThenBoundedMaxAge(t *testing.T) {
	for header, want := range map[string]time.Duration{
		"":                     defaultTTL,
		"public, max-age=3600": time.Hour,
		"max-age=5":            minTTL,
		"max-age=999999":       maxTTL,
		"max-age=abc":          defaultTTL,
	} {
		if got := cacheTTL(header); got != want {
			t.Errorf("cacheTTL(%q) = %v, want %v", header, got, want)
		}
	}
}
