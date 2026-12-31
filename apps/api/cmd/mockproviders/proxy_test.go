package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// startProxy runs the proxy on a free loopback port and returns its address and CA certificate file.
func startProxy(t *testing.T, now func() time.Time) (address, ca string) {
	t.Helper()
	server, err := newServer("../../internal", now, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.serve(ctx, listener) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("serve: %v", err)
		}
	})
	ca = filepath.Join(t.TempDir(), "ca.pem")
	if err := writeFile(ca, server.ca.certPEM); err != nil {
		t.Fatal(err)
	}
	return listener.Addr().String(), ca
}

// through is a client that uses the proxy and trusts only its CA.
func through(t *testing.T, address, ca string) *http.Client {
	t.Helper()
	pem, err := os.ReadFile(ca)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		t.Fatal("the CA file holds no certificate")
	}
	transport := &http.Transport{Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: address}), TLSClientConfig: &tls.Config{RootCAs: roots}}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport, Timeout: 30 * time.Second}
}

func fetch(t *testing.T, client *http.Client, address string) (int, string) {
	t.Helper()
	resp, err := client.Get(address)
	if err != nil {
		t.Fatalf("GET %s: %v", address, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(body)
}

func readLog(t *testing.T, address string) callLog {
	t.Helper()
	_, body := fetch(t, http.DefaultClient, "http://"+address+logPath)
	var log callLog
	if err := json.Unmarshal([]byte(body), &log); err != nil {
		t.Fatalf("the log: %v: %s", err, body)
	}
	return log
}

func post(t *testing.T, address, path string, want int) {
	t.Helper()
	resp, err := http.Post("http://"+address+path, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != want {
		t.Fatalf("POST %s answered %d, want %d", path, resp.StatusCode, want)
	}
}

const elevationURL = "https://api.open-meteo.com/v1/elevation?latitude=37.8986&longitude=-107.7123"

func TestFail_GivenAServiceSetToFail_ThenItAnswersThatStatusUntilCleared(t *testing.T) {
	address, ca := startProxy(t, time.Now)
	client := through(t, address, ca)
	post(t, address, failPath+"?host=api.open-meteo.com&status=503", http.StatusOK)
	for range 2 {
		if status, _ := fetch(t, client, elevationURL); status != http.StatusServiceUnavailable {
			t.Errorf("a failing service answered %d, want 503", status)
		}
	}
	if status, _ := fetch(t, client, "https://avalanche.state.co.us/robots.txt"); status != http.StatusOK {
		t.Errorf("another service answered %d while one fails", status)
	}
	post(t, address, failPath+"?host=api.open-meteo.com&status=0", http.StatusOK)
	if status, _ := fetch(t, client, elevationURL); status != http.StatusOK {
		t.Errorf("a cleared service answered %d", status)
	}
	if log := readLog(t, address); log.Calls["api.open-meteo.com"] != 3 || len(log.Failing) != 0 {
		t.Errorf("the log says %+v", log)
	}
}

func TestControl_GivenABadSetting_ThenItIsRefused(t *testing.T) {
	address, _ := startProxy(t, time.Now)
	for _, path := range []string{
		failPath + "?host=example.org&status=503", failPath + "?host=api.weather.gov&status=200", failPath + "?host=api.weather.gov&status=x",
		setPath + "?key=video&value=other", setPath + "?key=other&value=new",
	} {
		post(t, address, path, http.StatusBadRequest)
	}
	req, _ := http.NewRequest(http.MethodPost, "http://"+address+failPath+"?host=api.weather.gov&status=503", nil)
	req.Header.Set("Origin", "https://example.org")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || len(readLog(t, address).Failing) != 0 {
		t.Errorf("a web page could change a setting: %d", resp.StatusCode)
	}
}

func TestProxy_GivenNoStandIn_Then502ListedAsUnmockedAndNoOutsideConnection(t *testing.T) {
	// A real server the proxy could reach: it must never get a connection.
	outside, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = outside.Close() }()
	reached := make(chan struct{}, 1)
	go func() {
		if conn, err := outside.Accept(); err == nil {
			_ = conn.Close()
			reached <- struct{}{}
		}
	}()
	address, ca := startProxy(t, time.Now)
	client := through(t, address, ca)

	if status, _ := fetch(t, client, "https://api.weather.gov/nothing/here"); status != http.StatusBadGateway {
		t.Errorf("a path with no stand-in answered %d, want 502", status)
	}
	// net/http leaves the proxy out for a loopback address, so these two speak to the proxy by hand.
	for _, request := range []string{
		"CONNECT " + outside.Addr().String() + " HTTP/1.1\r\nHost: " + outside.Addr().String() + "\r\n\r\n",
		"GET http://" + outside.Addr().String() + "/plain HTTP/1.1\r\nHost: " + outside.Addr().String() + "\r\nConnection: close\r\n\r\n",
	} {
		conn, err := net.Dial("tcp", address)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(conn, request)
		head := make([]byte, len("HTTP/1.1 502"))
		_, _ = io.ReadFull(conn, head)
		_ = conn.Close()
		if string(head) != "HTTP/1.1 502" {
			t.Errorf("%.20q was answered %q, want 502", request, head)
		}
	}
	if _, err := client.Get("https://unknown.example.org/"); err == nil || !strings.Contains(err.Error(), "Bad Gateway") {
		t.Errorf("an unknown host gave %v, want the proxy's Bad Gateway", err)
	}
	listed := map[string]bool{}
	for _, u := range readLog(t, address).Unmocked {
		listed[u.Method+" "+u.Host+" "+u.Path] = true
	}
	for _, want := range []string{"GET api.weather.gov /nothing/here", "CONNECT 127.0.0.1 ", "GET 127.0.0.1 http:/plain", "CONNECT unknown.example.org "} {
		if !listed[want] {
			t.Errorf("%q is not listed as unmocked: %v", want, listed)
		}
	}
	select {
	case <-reached:
		t.Error("the proxy connected out")
	default:
	}
}

func TestClaude_GivenAPromptItDoesNotKnow_ThenUnmocked(t *testing.T) {
	address, ca := startProxy(t, time.Now)
	resp, err := through(t, address, ca).Post("https://api.anthropic.com/v1/messages", "application/json",
		strings.NewReader(`{"system":"something new","messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway || len(readLog(t, address).Unmocked) != 1 {
		t.Errorf("answered %d, want 502 and one unmocked request", resp.StatusCode)
	}
}

func TestWebPush_GivenAPush_ThenItIsTakenAndListedWithoutItsBody(t *testing.T) {
	address, ca := startProxy(t, time.Now)
	req, _ := http.NewRequest(http.MethodPost, "https://fcm.googleapis.com/fcm/send/phone-1", strings.NewReader("encrypted"))
	req.Header.Set("TTL", "60")
	req.Header.Set("Authorization", "vapid t=secret")
	resp, err := through(t, address, ca).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	log := readLog(t, address)
	if resp.StatusCode != http.StatusCreated || len(log.Pushes) != 1 {
		t.Fatalf("answered %d with %d pushes listed", resp.StatusCode, len(log.Pushes))
	}
	if p := log.Pushes[0]; p.Path != "/fcm/send/phone-1" || p.Bytes != 9 || len(p.Head) != 1 || p.Head["TTL"] != "60" {
		t.Errorf("listed %+v", p)
	}
}

func TestMap_GivenABrowser_ThenTheStyleFontsAndTerrainLoadFromAnotherPage(t *testing.T) {
	address, ca := startProxy(t, time.Now)
	client := through(t, address, ca)
	for address, kind := range map[string]string{
		"https://tiles.openfreemap.org/styles/liberty":                        "application/json",
		"https://tiles.openfreemap.org/fonts/Noto%20Sans%20Regular/0-255.pbf": "application/x-protobuf",
		"https://elevation-tiles-prod.s3.amazonaws.com/terrarium/6/12/24.png": "image/png",
	} {
		resp, err := client.Get(address)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != kind || resp.Header.Get("Access-Control-Allow-Origin") != "*" {
			t.Errorf("%s answered %d %v", address, resp.StatusCode, resp.Header)
		}
	}
}

func TestAuthority_GivenAHostWithNoStandIn_ThenItsCertificateIsNotTrusted(t *testing.T) {
	ca, err := newAuthority([]string{"api.weather.gov"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca.cert)
	for host, trusted := range map[string]bool{"api.weather.gov": true, "bank.example.org": false} {
		made, err := ca.certificate(host)
		if err != nil {
			t.Fatal(err)
		}
		leaf, err := x509.ParseCertificate(made.Certificate[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := leaf.Verify(x509.VerifyOptions{DNSName: host, Roots: roots}); (err == nil) != trusted {
			t.Errorf("%s: trusted %v, want %v (%v)", host, err == nil, trusted, err)
		}
	}
	if bytes.Contains(ca.certPEM, []byte("PRIVATE KEY")) {
		t.Error("the CA file holds the key")
	}
}

func TestRun_GivenAnAddressOthersCanReach_ThenItRefuses(t *testing.T) {
	ca := filepath.Join(t.TempDir(), "ca.pem")
	for _, listen := range []string{"0.0.0.0:0", ":8090", "192.168.1.5:8090", "example.org:80"} {
		var stderr strings.Builder
		if code := run(context.Background(), []string{"-ca-out", ca, "-listen", listen}, io.Discard, &stderr); code != 2 || !strings.Contains(stderr.String(), "loopback") {
			t.Errorf("-listen %s: exit %d, %q", listen, code, stderr.String())
		}
	}
	if _, err := os.Stat(ca); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a refused start wrote the CA file: %v", err)
	}
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	if code := run(stopped, []string{"-ca-out", ca, "-listen", "127.0.0.1:0", "-recorded", "../../internal"}, io.Discard, io.Discard); code != 0 {
		t.Errorf("a loopback address: exit %d", code)
	}
}
