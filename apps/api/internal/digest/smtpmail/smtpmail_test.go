package smtpmail

import (
	"bufio"
	"context"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strings"
	"testing"
	"time"

	"medi/internal/digest"
)

// fakeSMTP is a tiny SMTP server on 127.0.0.1 that keeps the last message. When rejectRcpt is set it
// refuses every recipient with 550.
type fakeSMTP struct {
	addr       string
	rejectRcpt bool
	got        chan received
}

type received struct {
	from, to string
	data     string
}

func startFakeSMTP(t *testing.T, rejectRcpt bool) *fakeSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	f := &fakeSMTP{addr: ln.Addr().String(), rejectRcpt: rejectRcpt, got: make(chan received, 4)}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(conn)
		}
	}()
	return f
}

func (f *fakeSMTP) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	r := bufio.NewReader(conn)
	reply := func(s string) { _, _ = io.WriteString(conn, s+"\r\n") }
	reply("220 fake ESMTP")
	var msg received
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.TrimRight(line, "\r\n")
		upper := strings.ToUpper(cmd)
		switch {
		case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
			reply("250 fake")
		case strings.HasPrefix(upper, "MAIL FROM:"):
			msg.from = cmd[len("MAIL FROM:"):]
			reply("250 OK")
		case strings.HasPrefix(upper, "RCPT TO:"):
			if f.rejectRcpt {
				reply("550 no such user")
				continue
			}
			msg.to = cmd[len("RCPT TO:"):]
			reply("250 OK")
		case upper == "DATA":
			reply("354 go ahead")
			var data strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				data.WriteString(l)
			}
			msg.data = data.String()
			f.got <- msg
			reply("250 queued")
		case upper == "QUIT":
			reply("221 bye")
			return
		default:
			reply("502 not here")
		}
	}
}

var fixed = func() time.Time { return time.Date(2026, 12, 27, 6, 0, 0, 0, time.UTC) }

func TestSendDeliversAPlainTextMessage(t *testing.T) {
	server := startFakeSMTP(t, false)
	m, err := New(server.addr, "Medi <digest@medi.local>", fixed)
	if err != nil {
		t.Fatal(err)
	}
	body := "Hello,\n\n- Pointe Fée: 1.0000, 2.0000\n.\n"
	if err := m.Send(context.Background(), digest.Message{To: "friend@example.com", Subject: digest.Subject, Body: body}); err != nil {
		t.Fatal(err)
	}
	got := <-server.got
	if got.from != "<digest@medi.local>" || got.to != "<friend@example.com>" {
		t.Fatalf("envelope from %q to %q", got.from, got.to)
	}
	parsed, err := mail.ReadMessage(strings.NewReader(got.data))
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Header.Get("To") != "<friend@example.com>" || parsed.Header.Get("Subject") != digest.Subject {
		t.Fatalf("headers %v", parsed.Header)
	}
	if parsed.Header.Get("Date") != "Sun, 27 Dec 2026 06:00:00 +0000" {
		t.Fatalf("date %q", parsed.Header.Get("Date"))
	}
	decoded, err := io.ReadAll(quotedprintable.NewReader(parsed.Body))
	if err != nil {
		t.Fatal(err)
	}
	// SMTP doubles a dot that starts a line; a real server removes the extra one, this fake keeps it,
	// which shows the client added it.
	want := strings.ReplaceAll(strings.Replace(body, "\n.\n", "\n..\n", 1), "\n", "\r\n")
	if string(decoded) != want {
		t.Fatalf("body %q, want %q", decoded, want)
	}
}

func TestSendDeliversTextAndHTMLAsAlternatives(t *testing.T) {
	server := startFakeSMTP(t, false)
	m, err := New(server.addr, "Medi <digest@medi.local>", fixed)
	if err != nil {
		t.Fatal(err)
	}
	msg := digest.Message{To: "friend@example.com", Subject: digest.Subject,
		Body: "Red Mountain Pass\n3 Considerable, above treeline\n",
		HTML: "<p>Red Mountain Pass</p><p><strong>3 Considerable</strong>, above treeline</p>"}
	if err := m.Send(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	parsed, err := mail.ReadMessage(strings.NewReader((<-server.got).data))
	if err != nil {
		t.Fatal(err)
	}
	kind, params, err := mime.ParseMediaType(parsed.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/alternative" {
		t.Fatalf("content type %q, %v", parsed.Header.Get("Content-Type"), err)
	}
	r := multipart.NewReader(parsed.Body, params["boundary"])
	for _, want := range []struct{ kind, body string }{{"text/plain", msg.Body}, {"text/html", msg.HTML}} {
		p, err := r.NextRawPart()
		if err != nil {
			t.Fatal(err)
		}
		if ct := p.Header.Get("Content-Type"); ct != want.kind+`; charset="utf-8"` {
			t.Errorf("part content type %q, want %s", ct, want.kind)
		}
		got, err := io.ReadAll(quotedprintable.NewReader(p))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != strings.ReplaceAll(want.body, "\n", "\r\n") {
			t.Errorf("%s part %q", want.kind, got)
		}
	}
	if _, err := r.NextPart(); err != io.EOF {
		t.Fatalf("after two parts: %v, want EOF", err)
	}
}

func TestSendReturnsTheServersRefusal(t *testing.T) {
	server := startFakeSMTP(t, true)
	m, err := New(server.addr, "digest@medi.local", fixed)
	if err != nil {
		t.Fatal(err)
	}
	err = m.Send(context.Background(), digest.Message{To: "friend@example.com", Subject: "s", Body: "b"})
	if err == nil || !strings.Contains(err.Error(), "550") {
		t.Fatalf("err = %v, want the 550", err)
	}
}

func TestSendFailsWhenNothingListens(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	m, err := New(addr, "digest@medi.local", fixed)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Send(context.Background(), digest.Message{To: "friend@example.com", Subject: "s", Body: "b"}); err == nil {
		t.Fatal("want a connect error")
	}
}

func TestSendRefusesHeaderInjection(t *testing.T) {
	m, err := New("127.0.0.1:1025", "digest@medi.local", fixed)
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range []digest.Message{
		{To: "friend@example.com\r\nBcc: x@evil.example", Subject: "s", Body: "b"},
		{To: "friend@example.com", Subject: "s\r\nBcc: x@evil.example", Body: "b"},
		{To: "not an address", Subject: "s", Body: "b"},
		{To: "friend@example.com", Subject: "s", Body: strings.Repeat("x", MaxBodyBytes+1)},
		{To: "friend@example.com", Subject: "s", Body: "b", HTML: strings.Repeat("x", MaxBodyBytes)},
	} {
		if err := m.Send(context.Background(), msg); err == nil {
			t.Fatalf("sent %q / %q", msg.To, msg.Subject)
		}
	}
}

func TestNewAcceptsOnlyALocalMailpit(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:1025", "localhost:1025", "[::1]:1025", "mailpit:1025"} {
		if _, err := New(addr, "digest@medi.local", nil); err != nil {
			t.Errorf("New(%q) = %v, want ok", addr, err)
		}
	}
	for _, addr := range []string{"smtp.gmail.com:587", "10.0.0.5:25", "127.0.0.1", ""} {
		if _, err := New(addr, "digest@medi.local", nil); err == nil {
			t.Errorf("New(%q) accepted a non-local server", addr)
		}
	}
	if _, err := New("127.0.0.1:1025", "x\r\nBcc: y@evil.example", nil); err == nil {
		t.Error("accepted a sender with a line break")
	}
}

// The largest digest a user can get, 25 areas with key messages at their cap, fits MaxBodyBytes.
func TestTheLargestDigestFitsTheBodyCap(t *testing.T) {
	gust := 40.0
	list := make([]digest.AreaForecast, 25)
	for i := range list {
		list[i] = digest.AreaForecast{
			Area: digest.Area{Name: strings.Repeat("Red Mountain Pass ", 5), PlaceName: "Ouray County, Colorado"},
			Forecast: digest.Forecast{
				Avalanche: digest.Avalanche{Center: "Colorado Avalanche Information Center", Zone: "Northern San Juan",
					URL: "https://avalanche.state.co.us/", KeyMessages: strings.Repeat("Wind slabs ", 200),
					Bands: []digest.Band{{Name: "Above treeline", Level: 4}, {Name: "Near treeline", Level: 3}, {Name: "Below treeline", Level: 2}}},
				Summary: strings.Repeat("Snow tonight. ", 50),
				Weather: []digest.WeatherDay{{Date: "2026-12-27", SnowLowIn: &gust, SnowHighIn: &gust, GustLowMph: &gust, GustHighMph: &gust, WindFrom: "NW"},
					{Date: "2026-12-28"}, {Date: "2026-12-29"}},
			},
		}
	}
	msg, err := digest.Compose("friend@example.com", list, time.Date(2026, 12, 27, 13, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	n := len(msg.Body) + len(msg.HTML)
	t.Logf("largest digest: %d bytes", n)
	if n > MaxBodyBytes {
		t.Fatalf("largest digest is %d bytes, over the %d cap", n, MaxBodyBytes)
	}
}
