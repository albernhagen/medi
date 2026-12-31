package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"sync"
	"time"
)

const (
	// maxListed bounds the unmocked and pushed lists, so a long run can't fill the memory.
	maxListed = 1000
	// maxRequestBytes bounds a request body: the longest real one is a Claude prompt, under 100 KB.
	maxRequestBytes = 4 << 20
)

// hostName is a DNS name the proxy makes a certificate for.
var hostName = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)

// scenarios are the values POST /_mock/set takes. The first of each is the one the tool starts with.
var scenarios = map[string][]string{
	"video": {videoNew, videoNone, videoOld, videoBad},
}

// proxy is an http.Handler for the plain port: CONNECT for the unchanged Medi binaries, and the control paths
// under /_mock/ for the person or test that runs them.
type proxy struct {
	ca *authority
	// hosts is every outside host with a stand-in. A path its mux doesn't have is unmocked.
	hosts    map[string]*http.ServeMux
	recorded *recorded
	now      func() time.Time
	control  *http.ServeMux

	// tunnels hands each decrypted connection to inner, the server that answers for the outside hosts.
	tunnels chan net.Conn
	inner   *http.Server
	done    chan struct{}

	mu       sync.Mutex
	calls    map[string]int
	unmocked map[string]int
	fails    map[string]int
	settings map[string]string
	pushed   []pushed
}

// pushed is one notification sent to the push server's stand-in. Its body is encrypted for the device.
type pushed struct {
	At    time.Time `json:"at"`
	Path  string    `json:"path"`
	Bytes int       `json:"bytes"`
}

// newProxy returns a proxy that answers from the recorded files and the clock.
func newProxy(files *recorded, now func() time.Time) (*proxy, error) {
	ca, err := newAuthority(now)
	if err != nil {
		return nil, fmt.Errorf("make the certificate authority: %w", err)
	}
	p := &proxy{
		ca: ca, recorded: files, now: now,
		tunnels: make(chan net.Conn), done: make(chan struct{}),
		calls: map[string]int{}, unmocked: map[string]int{}, fails: map[string]int{}, settings: map[string]string{},
	}
	for key, values := range scenarios {
		p.settings[key] = values[0]
	}
	p.hosts = p.standIns()
	p.control = http.NewServeMux()
	p.control.HandleFunc("GET /_mock/log", p.showLog)
	p.control.HandleFunc("POST /_mock/fail", p.setFail)
	p.control.HandleFunc("POST /_mock/set", p.setScenario)
	p.inner = &http.Server{
		Handler:           http.HandlerFunc(p.answer),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			return context.WithValue(ctx, hostKey{}, c.(*tunnel).host)
		},
	}
	go func() { _ = p.inner.Serve(tunnelListener{p}) }()
	return p, nil
}

func (p *proxy) close() {
	close(p.done)
	_ = p.inner.Close()
}

// ServeHTTP answers on the plain port. A proxied plain-HTTP request has an absolute address.
func (p *proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodConnect:
		p.connect(w, r)
	case r.URL.IsAbs():
		p.refuse(w, r.Method+" "+r.URL.Scheme+"://"+r.URL.Host+r.URL.Path)
	default:
		p.control.ServeHTTP(w, r)
	}
}

// connect answers CONNECT by itself: it finishes TLS with a certificate for the host and serves HTTP on the
// connection. It never dials the host.
func (p *proxy) connect(w http.ResponseWriter, r *http.Request) {
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil || port != "443" || !hostName.MatchString(host) {
		p.refuse(w, "CONNECT "+r.Host)
		return
	}
	cert, err := p.ca.certificate(host)
	if err != nil {
		http.Error(w, "mockproviders: could not make a certificate", http.StatusInternalServerError)
		return
	}
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "mockproviders: the connection can't be taken over", http.StatusInternalServerError)
		return
	}
	conn, _, err := hijacker.Hijack()
	if err != nil {
		return
	}
	if _, err := conn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n")); err != nil {
		_ = conn.Close()
		return
	}
	// http/1.1 only: the inner server speaks nothing else.
	secure := tls.Server(conn, &tls.Config{
		Certificates: []tls.Certificate{*cert}, NextProtos: []string{"http/1.1"}, MinVersion: tls.VersionTLS12,
	})
	select {
	case p.tunnels <- &tunnel{Conn: secure, host: host}:
	case <-p.done:
		_ = conn.Close()
	}
}

// tunnel is one decrypted connection and the host its CONNECT named.
type tunnel struct {
	net.Conn
	host string
}

type hostKey struct{}

// tunnelListener gives the inner server the decrypted connections.
type tunnelListener struct{ p *proxy }

func (l tunnelListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.p.tunnels:
		return c, nil
	case <-l.p.done:
		return nil, net.ErrClosed
	}
}

func (l tunnelListener) Close() error   { return nil }
func (l tunnelListener) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)} }

// answer serves one request sent to an outside host.
func (p *proxy) answer(w http.ResponseWriter, r *http.Request) {
	host := r.Context().Value(hostKey{}).(string)
	r.URL.Host = host
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	p.mu.Lock()
	p.calls[host]++
	status := p.fails[host]
	p.mu.Unlock()
	if status != 0 {
		http.Error(w, "made-up failure, set with /_mock/fail", status)
		return
	}
	mux := p.hosts[host]
	if mux == nil {
		p.unmockedRequest(w, r)
		return
	}
	if _, pattern := mux.Handler(r); pattern == "" {
		p.unmockedRequest(w, r)
		return
	}
	mux.ServeHTTP(w, r)
}

// unmockedRequest answers 502 for a request no stand-in covers. The list leaves the query out: it can be long.
func (p *proxy) unmockedRequest(w http.ResponseWriter, r *http.Request) {
	p.refuse(w, r.Method+" https://"+r.URL.Host+r.URL.Path)
}

// unknown answers 502 for a request whose path has a stand-in but which asks for something it can't make up,
// such as a new weather variable. The list says what.
func (p *proxy) unknown(w http.ResponseWriter, r *http.Request, what string) {
	p.refuse(w, r.Method+" https://"+r.URL.Host+r.URL.Path+" ("+what+")")
}

func (p *proxy) refuse(w http.ResponseWriter, what string) {
	p.mu.Lock()
	if _, known := p.unmocked[what]; known || len(p.unmocked) < maxListed {
		p.unmocked[what]++
	}
	p.mu.Unlock()
	http.Error(w, "mockproviders: no stand-in for "+strconv.Quote(what)+"; no outside connection was made", http.StatusBadGateway)
}

// showLog lists the calls by host, what had no stand-in, the failures and scenarios set, and the notifications.
func (p *proxy) showLog(w http.ResponseWriter, _ *http.Request) {
	p.mu.Lock()
	body, err := json.MarshalIndent(map[string]any{
		"calls": p.calls, "unmocked": p.unmocked, "failing": p.fails, "settings": p.settings,
		"pushed": append([]pushed{}, p.pushed...),
	}, "", "  ")
	p.mu.Unlock()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(append(body, '\n'))
}

// setFail makes one host answer with an error status until it is set to 0.
func (p *proxy) setFail(w http.ResponseWriter, r *http.Request) {
	host := r.URL.Query().Get("host")
	status, err := strconv.Atoi(r.URL.Query().Get("status"))
	if p.hosts[host] == nil {
		http.Error(w, "no stand-in for host "+strconv.Quote(host), http.StatusBadRequest)
		return
	}
	if err != nil || (status != 0 && (status < 400 || status > 599)) {
		http.Error(w, "status must be 400 to 599, or 0 to clear it", http.StatusBadRequest)
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if status == 0 {
		delete(p.fails, host)
		_, _ = fmt.Fprintf(w, "%s answers again\n", host)
		return
	}
	p.fails[host] = status
	_, _ = fmt.Fprintf(w, "%s answers %d until status=0\n", host, status)
}

// setScenario sets one scenario value.
func (p *proxy) setScenario(w http.ResponseWriter, r *http.Request) {
	key, value := r.URL.Query().Get("key"), r.URL.Query().Get("value")
	for _, allowed := range scenarios[key] {
		if value == allowed {
			p.mu.Lock()
			p.settings[key] = value
			p.mu.Unlock()
			_, _ = fmt.Fprintf(w, "%s is %s\n", key, value)
			return
		}
	}
	http.Error(w, fmt.Sprintf("the keys and values are %v", scenarios), http.StatusBadRequest)
}

func (p *proxy) scenario(key string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.settings[key]
}

// writeJSON answers with v as JSON.
func writeJSON(w http.ResponseWriter, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}
