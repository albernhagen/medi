// Package smtpmail is the adapter for digest.Mailer over plain SMTP (MEDI-170, ADR-0081). Its only
// target today is Mailpit, the local test inbox in compose: no TLS and no login, so New refuses any
// host but the local machine or compose's mailpit service.
package smtpmail

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"

	"medi/internal/digest"
)

// Timeout bounds one send: connect, every SMTP command and the message.
const Timeout = 10 * time.Second

// MaxBodyBytes caps one message's parts together, plain text and HTML. A digest of 25 areas
// (the most one user can save) with every text at its cap is about 170 KB.
const MaxBodyBytes = 192 << 10

// localHosts are the only SMTP hosts New accepts: the machine itself, or compose's mailpit service.
var localHosts = map[string]bool{"127.0.0.1": true, "::1": true, "localhost": true, "mailpit": true}

// Mailer sends each message in its own SMTP session.
type Mailer struct {
	addr string
	from *mail.Address
	now  func() time.Time
}

// New returns a Mailer for the SMTP server at addr (host:port) that sends from the given address.
func New(addr, from string, now func() time.Time) (*Mailer, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		return nil, fmt.Errorf("smtpmail: %q is not host:port", addr)
	}
	if !localHosts[strings.ToLower(host)] {
		return nil, fmt.Errorf("smtpmail: %q is not a local Mailpit; only 127.0.0.1, localhost, ::1 or mailpit are allowed", host)
	}
	sender, err := parseAddress(from)
	if err != nil {
		return nil, fmt.Errorf("smtpmail: the sender: %w", err)
	}
	if now == nil {
		now = time.Now
	}
	return &Mailer{addr: addr, from: sender, now: now}, nil
}

// parseAddress accepts one address with no line breaks.
func parseAddress(s string) (*mail.Address, error) {
	if strings.ContainsAny(s, "\r\n") {
		return nil, errors.New("the address has a line break")
	}
	a, err := mail.ParseAddress(s)
	if err != nil {
		return nil, errors.New("not an email address")
	}
	return a, nil
}

// Send delivers one message.
func (m *Mailer) Send(ctx context.Context, msg digest.Message) error {
	to, err := parseAddress(msg.To)
	if err != nil {
		return fmt.Errorf("smtpmail: the recipient: %w", err)
	}
	data, err := m.build(to, msg)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", m.addr)
	if err != nil {
		return fmt.Errorf("smtpmail: connect: %w", err)
	}
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		_ = conn.Close()
		return fmt.Errorf("smtpmail: %w", err)
	}
	host, _, _ := net.SplitHostPort(m.addr)
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("smtpmail: greeting: %w", err)
	}
	defer func() { _ = client.Close() }()
	if err := client.Mail(m.from.Address); err != nil {
		return fmt.Errorf("smtpmail: MAIL FROM: %w", err)
	}
	if err := client.Rcpt(to.Address); err != nil {
		return fmt.Errorf("smtpmail: RCPT TO: %w", err)
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtpmail: DATA: %w", err)
	}
	if _, err := w.Write(data); err != nil {
		_ = w.Close()
		return fmt.Errorf("smtpmail: write: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtpmail: message refused: %w", err)
	}
	return client.Quit()
}

// build writes the headers and the body with CRLF line ends: one quoted-printable UTF-8 text part,
// or, when the message has HTML, a multipart/alternative with the text part first and the HTML part
// last, so clients that show HTML pick it and the rest show the text.
func (m *Mailer) build(to *mail.Address, msg digest.Message) ([]byte, error) {
	if len(msg.Body)+len(msg.HTML) > MaxBodyBytes {
		return nil, fmt.Errorf("smtpmail: the body is over %d bytes", MaxBodyBytes)
	}
	if strings.ContainsAny(msg.Subject, "\r\n") {
		return nil, errors.New("smtpmail: the subject has a line break")
	}
	var b bytes.Buffer
	header := func(name, value string) { fmt.Fprintf(&b, "%s: %s\r\n", name, value) }
	header("From", m.from.String())
	header("To", to.String())
	header("Subject", mime.QEncoding.Encode("utf-8", msg.Subject))
	header("Date", m.now().Format(time.RFC1123Z))
	header("MIME-Version", "1.0")
	if msg.HTML == "" {
		header("Content-Type", `text/plain; charset="utf-8"`)
		header("Content-Transfer-Encoding", "quoted-printable")
		b.WriteString("\r\n")
		if err := writeQP(&b, msg.Body); err != nil {
			return nil, err
		}
		return b.Bytes(), nil
	}
	parts := multipart.NewWriter(&b)
	header("Content-Type", mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": parts.Boundary()}))
	b.WriteString("\r\n")
	for _, p := range []struct{ kind, body string }{{"text/plain", msg.Body}, {"text/html", msg.HTML}} {
		w, err := parts.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {p.kind + `; charset="utf-8"`},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, fmt.Errorf("smtpmail: body: %w", err)
		}
		if err := writeQP(w, p.body); err != nil {
			return nil, err
		}
	}
	if err := parts.Close(); err != nil {
		return nil, fmt.Errorf("smtpmail: body: %w", err)
	}
	return b.Bytes(), nil
}

// writeQP writes s quoted-printable with CRLF line ends.
func writeQP(w io.Writer, s string) error {
	qp := quotedprintable.NewWriter(w)
	body := strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n")
	if _, err := qp.Write([]byte(body)); err != nil {
		return fmt.Errorf("smtpmail: body: %w", err)
	}
	if err := qp.Close(); err != nil {
		return fmt.Errorf("smtpmail: body: %w", err)
	}
	return nil
}
