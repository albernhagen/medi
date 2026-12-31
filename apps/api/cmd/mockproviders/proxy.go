package main

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math/big"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The control paths, on the proxy's own address.
const (
	logPath  = "/_mock/log"
	failPath = "/_mock/fail"
	setPath  = "/_mock/set"
)

const (
	// maxUnmocked and maxPushes bound what the log keeps, so a tool left running can't fill memory.
	maxUnmocked = 500
	maxPushes   = 100
	// certLife is how long the CA and the host certificates last: longer than the tool runs.
	certLife = 365 * 24 * time.Hour
	// handshakeTimeout bounds the TLS handshake and one request's headers.
	handshakeTimeout = 10 * time.Second
)

// standIn answers one host. It returns false, having written nothing, for a request it has no answer for.
type standIn func(w http.ResponseWriter, r *http.Request) bool

// server is the proxy, its stand-ins, and what tests can set and read.
type server struct {
	hosts  map[string]standIn
	ca     *authority
	logger *slog.Logger
	data   *answers

	mu       sync.Mutex
	calls    map[string]int
	unmocked map[missing]int
	fail     map[string]int
}

// missing is a request with no stand-in.
type missing struct {
	Method, Host, Path string
}

func newServer(recorded string, now func() time.Time, logger *slog.Logger) (*server, error) {
	data, err := newAnswers(recorded, now)
	if err != nil {
		return nil, err
	}
	s := &server{hosts: data.standIns(), data: data, logger: logger,
		calls: map[string]int{}, unmocked: map[missing]int{}, fail: map[string]int{}}
	// The certificates are dated by the real clock, which is the one that checks them.
	s.ca, err = newAuthority(slices.Sorted(maps.Keys(s.hosts)), time.Now())
	return s, err
}

// serve runs until ctx ends. The decrypted connections go to a second http.Server, through tunnels.
func (s *server) serve(ctx context.Context, listener net.Listener) error {
	tunnels := &tunnelListener{conns: make(chan net.Conn), closed: make(chan struct{}), addr: listener.Addr()}
	inner := &http.Server{
		Handler:           http.HandlerFunc(s.answer),
		ReadHeaderTimeout: handshakeTimeout,
		ErrorLog:          slog.NewLogLogger(s.logger.Handler(), slog.LevelDebug),
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			if t, ok := c.(*tunnel); ok {
				return context.WithValue(ctx, hostKey{}, t.host)
			}
			return ctx
		},
	}
	outer := &http.Server{ReadHeaderTimeout: handshakeTimeout, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.serveProxy(w, r, tunnels)
	})}
	failed := make(chan error, 2)
	go func() { failed <- inner.Serve(tunnels) }()
	go func() { failed <- outer.Serve(listener) }()
	var err error
	select {
	case <-ctx.Done():
	case err = <-failed:
	}
	_ = outer.Close()
	_ = inner.Close()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// serveProxy handles the plain port: CONNECT for https, an absolute URL for http, and the control paths.
func (s *server) serveProxy(w http.ResponseWriter, r *http.Request, tunnels *tunnelListener) {
	switch {
	case r.Method == http.MethodConnect:
		s.connect(w, r, tunnels)
	case r.URL.IsAbs():
		// A plain http call. No provider uses one, so there is no stand-in for it, even on a known host.
		s.noStandIn(w, r.Method, hostOf(r.URL.Host), "http:"+r.URL.Path)
	default:
		s.control(w, r)
	}
}

// connect finishes TLS itself, as the asked-for host, and hands the connection to the inner server. A host
// with no stand-in is refused here. No connection is ever made to the host.
func (s *server) connect(w http.ResponseWriter, r *http.Request, tunnels *tunnelListener) {
	host := hostOf(r.Host)
	if _, known := s.hosts[host]; !known {
		s.noStandIn(w, r.Method, host, "")
		return
	}
	cert, err := s.ca.certificate(host)
	if err != nil {
		s.logger.Error("could not make a certificate", "host", host, "error", err)
		http.Error(w, "could not make a certificate", http.StatusInternalServerError)
		return
	}
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "CONNECT needs HTTP/1.1", http.StatusHTTPVersionNotSupported)
		return
	}
	conn, buffered, err := hijacker.Hijack()
	if err != nil {
		s.logger.Error("could not take over a connection", "host", host, "error", err)
		return
	}
	if _, err := conn.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n")); err != nil {
		_ = conn.Close()
		return
	}
	// The client may have sent its first TLS bytes already: read through the buffer that holds them.
	secure := tls.Server(bufferedConn{Conn: conn, r: buffered.Reader}, &tls.Config{
		Certificates: []tls.Certificate{*cert},
		NextProtos:   []string{"http/1.1"},
		MinVersion:   tls.VersionTLS12,
	})
	ctx, cancel := context.WithTimeout(context.Background(), handshakeTimeout)
	defer cancel()
	if err := secure.HandshakeContext(ctx); err != nil {
		s.logger.Warn("a client did not finish TLS: is SSL_CERT_FILE the CA certificate of this run?", "host", host, "error", err)
		_ = conn.Close()
		return
	}
	tunnels.add(&tunnel{Conn: secure, host: host})
}

type hostKey struct{}

// answer serves one decrypted request with its host's stand-in.
func (s *server) answer(w http.ResponseWriter, r *http.Request) {
	host, _ := r.Context().Value(hostKey{}).(string)
	s.mu.Lock()
	s.calls[host]++
	status := s.fail[host]
	s.mu.Unlock()
	if status != 0 {
		http.Error(w, "made to fail by "+failPath, status)
		return
	}
	if !s.hosts[host](w, r) {
		s.noStandIn(w, r.Method, host, r.URL.Path)
	}
}

// noStandIn answers 502 and lists the request.
func (s *server) noStandIn(w http.ResponseWriter, method, host, path string) {
	key := missing{Method: method, Host: host, Path: path}
	s.mu.Lock()
	if _, listed := s.unmocked[key]; listed || len(s.unmocked) < maxUnmocked {
		s.unmocked[key]++
	}
	s.mu.Unlock()
	s.logger.Warn("no stand-in", "method", method, "host", host, "path", path)
	http.Error(w, "mockproviders has no stand-in for "+host+path, http.StatusBadGateway)
}

// control serves the control paths.
func (s *server) control(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != "" {
		// A web page the developer has open may not change what the services answer.
		http.Error(w, "not from a web page", http.StatusForbidden)
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == logPath:
		writeJSON(w, s.log())
	case r.Method == http.MethodPost && r.URL.Path == failPath:
		s.setFail(w, r)
	case r.Method == http.MethodPost && r.URL.Path == setPath:
		key, value := r.URL.Query().Get("key"), r.URL.Query().Get("value")
		if err := s.data.set(key, value); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]string{key: value})
	default:
		http.Error(w, "GET "+logPath+", POST "+failPath+"?host=...&status=503, POST "+setPath+"?key=...&value=...", http.StatusNotFound)
	}
}

func (s *server) setFail(w http.ResponseWriter, r *http.Request) {
	host := r.URL.Query().Get("host")
	if _, known := s.hosts[host]; !known {
		http.Error(w, "host has no stand-in; the known ones are "+strings.Join(slices.Sorted(maps.Keys(s.hosts)), ", "), http.StatusBadRequest)
		return
	}
	status, err := strconv.Atoi(r.URL.Query().Get("status"))
	if err != nil || status != 0 && (status < 400 || status > 599) {
		http.Error(w, "status must be 400 to 599, or 0 to clear it", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	if status == 0 {
		delete(s.fail, host)
	} else {
		s.fail[host] = status
	}
	failing := maps.Clone(s.fail)
	s.mu.Unlock()
	writeJSON(w, map[string]any{"failing": failing})
}

// unmockedCall is one entry of the log's unmocked list.
type unmockedCall struct {
	Method string `json:"method"`
	Host   string `json:"host"`
	Path   string `json:"path"`
	Count  int    `json:"count"`
}

// callLog is the answer of GET /_mock/log.
type callLog struct {
	Calls    map[string]int    `json:"calls"`
	Unmocked []unmockedCall    `json:"unmocked"`
	Failing  map[string]int    `json:"failing"`
	Settings map[string]string `json:"settings"`
	Pushes   []push            `json:"pushes"`
}

func (s *server) log() callLog {
	settings, pushes := s.data.state()
	s.mu.Lock()
	defer s.mu.Unlock()
	out := callLog{Calls: maps.Clone(s.calls), Unmocked: []unmockedCall{}, Failing: maps.Clone(s.fail), Settings: settings, Pushes: pushes}
	for m, n := range s.unmocked {
		out.Unmocked = append(out.Unmocked, unmockedCall{Method: m.Method, Host: m.Host, Path: m.Path, Count: n})
	}
	slices.SortFunc(out.Unmocked, func(a, b unmockedCall) int {
		return strings.Compare(a.Host+a.Path+a.Method, b.Host+b.Path+b.Method)
	})
	return out
}

// writeJSON answers 200 with v.
func writeJSON(w http.ResponseWriter, v any) {
	raw, err := json.Marshal(v)
	if err != nil {
		http.Error(w, "mockproviders: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}

// hostOf is a host:port's host, in lower case.
func hostOf(hostport string) string {
	if host, _, err := net.SplitHostPort(hostport); err == nil {
		hostport = host
	}
	return strings.ToLower(hostport)
}

// bufferedConn reads through the buffer an http.Server had filled before the connection was taken over.
type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c bufferedConn) Read(p []byte) (int, error) { return c.r.Read(p) }

// tunnel is a decrypted connection and the host its client asked for.
type tunnel struct {
	net.Conn
	host string
}

// tunnelListener gives the inner server the decrypted connections.
type tunnelListener struct {
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
	addr   net.Addr
}

func (l *tunnelListener) add(c net.Conn) {
	select {
	case l.conns <- c:
	case <-l.closed:
		_ = c.Close()
	}
}

func (l *tunnelListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *tunnelListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *tunnelListener) Addr() net.Addr { return l.addr }

// authority is a certificate authority made at start. Its key is only ever here, in memory.
type authority struct {
	cert    *x509.Certificate
	certPEM []byte
	key     *ecdsa.PrivateKey

	mu    sync.Mutex
	certs map[string]*tls.Certificate
}

// newAuthority makes the CA. It can sign only for hosts, so a machine that trusts its certificate by
// mistake trusts it for nothing else.
func newAuthority(hosts []string, now time.Time) (*authority, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := serialNumber()
	if err != nil {
		return nil, err
	}
	template := &x509.Certificate{
		SerialNumber:                serial,
		Subject:                     pkix.Name{CommonName: "Medi made-up data (local tests only)"},
		NotBefore:                   now.Add(-time.Hour),
		NotAfter:                    now.Add(certLife),
		IsCA:                        true,
		BasicConstraintsValid:       true,
		MaxPathLenZero:              true,
		KeyUsage:                    x509.KeyUsageCertSign,
		PermittedDNSDomainsCritical: true,
		PermittedDNSDomains:         hosts,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		return nil, fmt.Errorf("make the CA: %w", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, fmt.Errorf("make the CA: %w", err)
	}
	return &authority{cert: cert, key: key, certs: map[string]*tls.Certificate{},
		certPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})}, nil
}

// certificate returns host's certificate, made on first use.
func (a *authority) certificate(host string) (*tls.Certificate, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if c := a.certs[host]; c != nil {
		return c, nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := serialNumber()
	if err != nil {
		return nil, err
	}
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: host},
		DNSNames:     []string{host},
		NotBefore:    a.cert.NotBefore,
		NotAfter:     a.cert.NotAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}, a.cert, key.Public(), a.key)
	if err != nil {
		return nil, err
	}
	c := &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	a.certs[host] = c
	return c, nil
}

func serialNumber() (*big.Int, error) {
	return rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
}
