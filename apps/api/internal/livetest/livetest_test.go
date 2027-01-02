package livetest

import (
	"errors"
	"net/http"
	"path/filepath"
	"testing"
)

// countingTransport answers every request with 200 and no network.
type countingTransport struct{ sent int }

func (c *countingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	c.sent++
	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Request: req}, nil
}

func get(t *testing.T, g *guard, url string) error {
	t.Helper()
	resp, err := (&http.Client{Transport: g}).Get(url)
	if err == nil {
		_ = resp.Body.Close()
	}
	return err
}

func mustGuard(t *testing.T, caps, log string, next http.RoundTripper) *guard {
	t.Helper()
	g, err := newGuard(caps, log, next)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestGuard_GivenTwoProcessesOfOneRun_ThenTheyShareTheCap(t *testing.T) {
	log := filepath.Join(t.TempDir(), "requests.log")
	next := &countingTransport{}
	first := mustGuard(t, "example.org=2 example.com=1", log, next)
	second := mustGuard(t, "example.org=2 example.com=1", log, next)

	if err := get(t, first, "https://api.example.org/a"); err != nil {
		t.Fatal(err)
	}
	if err := get(t, second, "https://example.org/b"); err != nil {
		t.Fatal(err)
	}
	for _, g := range []*guard{first, second} {
		if err := get(t, g, "https://other.example.org/c"); !errors.Is(err, errCapped) {
			t.Errorf("third request: err = %v, want errCapped", err)
		}
	}
	if err := get(t, first, "https://example.com/"); err != nil {
		t.Errorf("another source has its own cap: %v", err)
	}
	if next.sent != 3 {
		t.Errorf("sent %d requests, want 3", next.sent)
	}
}

func TestGuard_GivenAHostWithNoCap_ThenItIsRefused(t *testing.T) {
	next := &countingTransport{}
	g := mustGuard(t, "example.org=2", filepath.Join(t.TempDir(), "requests.log"), next)
	for _, url := range []string{"https://example.net/", "https://notexample.org/", "https://example.org.evil.test/"} {
		if err := get(t, g, url); !errors.Is(err, errUnlisted) {
			t.Errorf("%s: err = %v, want errUnlisted", url, err)
		}
	}
	if next.sent != 0 {
		t.Errorf("sent %d requests, want none", next.sent)
	}
}

func TestGuard_GivenCAIC_ThenItIsRefusedWithAndWithoutCaps(t *testing.T) {
	next := &countingTransport{}
	for _, caps := range []string{"", "avalanche.state.co.us=5"} {
		g := mustGuard(t, caps, filepath.Join(t.TempDir(), "requests.log"), next)
		for _, url := range []string{"https://avalanche.state.co.us/", "https://API.avalanche.state.co.us./x"} {
			if err := get(t, g, url); !errors.Is(err, errCAIC) {
				t.Errorf("caps %q, %s: err = %v, want errCAIC", caps, url, err)
			}
		}
	}
	if next.sent != 0 {
		t.Errorf("sent %d requests, want none", next.sent)
	}
}

func TestGuard_GivenARunByHand_ThenNothingIsCapped(t *testing.T) {
	next := &countingTransport{}
	g := mustGuard(t, "", "", next)
	for range 3 {
		if err := get(t, g, "https://example.org/"); err != nil {
			t.Fatal(err)
		}
	}
	if next.sent != 3 {
		t.Errorf("sent %d requests, want 3", next.sent)
	}
}

func TestNewGuard_GivenSettingsItCantHold_ThenItFails(t *testing.T) {
	for name, settings := range map[string][2]string{
		"caps with no log": {"example.org=2", ""},
		"no number":        {"example.org", "log"},
		"zero":             {"example.org=0", "log"},
		"no host":          {"=3", "log"},
	} {
		if _, err := newGuard(settings[0], settings[1], nil); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}
