package resendmail_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/digest"
	"medi/internal/digest/resendmail"
)

const key = "re_secret_key"
const addr = "friend@example.com"

type fakeCounter struct {
	mu    sync.Mutex
	count map[string]int
	err   error
}

func (f *fakeCounter) Take(_ context.Context, day string, limit int) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return 0, f.err
	}
	if f.count[day] >= limit {
		return f.count[day], digest.ErrDailyLimit
	}
	f.count[day]++
	return f.count[day], nil
}

type request struct {
	header http.Header
	body   map[string]any
}

type fixture struct {
	mailer   *resendmail.Mailer
	counter  *fakeCounter
	requests []request
	status   int
	answer   string
	logs     *bytes.Buffer
	clock    time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{counter: &fakeCounter{count: map[string]int{}}, status: 200, answer: `{"id":"x"}`, logs: &bytes.Buffer{},
		clock: time.Date(2026, 12, 27, 23, 59, 0, 0, time.UTC)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.requests = append(f.requests, request{header: r.Header.Clone(), body: body})
		w.WriteHeader(f.status)
		_, _ = io.WriteString(w, f.answer)
	}))
	t.Cleanup(server.Close)
	m, err := resendmail.New(resendmail.Options{
		APIKey: key, From: "Medi <digest@example.com>", Counter: f.counter, URL: server.URL,
		Logger: slog.New(slog.NewTextHandler(f.logs, nil)), Now: func() time.Time { return f.clock },
	})
	if err != nil {
		t.Fatal(err)
	}
	f.mailer = m
	return f
}

func TestSend_GivenAMessage_ThenOnePostWithSenderKeyAndIdempotencyKey(t *testing.T) {
	f := newFixture(t)
	err := f.mailer.Send(context.Background(), digest.Message{To: addr, Subject: "Hi", Body: "text", HTML: "<p>html</p>"})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(f.requests))
	}
	r := f.requests[0]
	if r.header.Get("Authorization") != "Bearer "+key {
		t.Errorf("Authorization = %q", r.header.Get("Authorization"))
	}
	want := resendmail.IdempotencyKey(addr, "2026-12-27")
	if got := r.header.Get("Idempotency-Key"); got != want || strings.Contains(got, "example") {
		t.Errorf("Idempotency-Key = %q, want %q", got, want)
	}
	if want == resendmail.IdempotencyKey(addr, "2026-12-28") || want == resendmail.IdempotencyKey("other@example.com", "2026-12-27") {
		t.Error("the key must differ by day and by recipient")
	}
	if r.body["from"] != "Medi <digest@example.com>" || r.body["subject"] != "Hi" || r.body["text"] != "text" || r.body["html"] != "<p>html</p>" {
		t.Errorf("body = %v", r.body)
	}
	if to, _ := r.body["to"].([]any); len(to) != 1 || to[0] != addr {
		t.Errorf("to = %v", r.body["to"])
	}
}

func TestSend_GivenOnlyText_ThenNoHTMLPart(t *testing.T) {
	f := newFixture(t)
	if err := f.mailer.Send(context.Background(), digest.Message{To: addr, Subject: "Hi", Body: "text"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.requests[0].body["html"]; ok {
		t.Error("html sent for a text-only message")
	}
}

func TestSend_GivenTheCapIsUsed_ThenNoRequestAndALogWithoutTheAddress(t *testing.T) {
	f := newFixture(t)
	f.counter.count["2026-12-27"] = resendmail.DailyCap
	err := f.mailer.Send(context.Background(), digest.Message{To: addr, Subject: "Hi", Body: "text"})
	if !errors.Is(err, digest.ErrDailyLimit) {
		t.Fatalf("err = %v, want ErrDailyLimit", err)
	}
	if len(f.requests) != 0 {
		t.Errorf("requests = %d, want 0", len(f.requests))
	}
	if f.logs.Len() == 0 || strings.Contains(f.logs.String(), "example.com") || strings.Contains(err.Error(), "example.com") {
		t.Errorf("log = %q, err = %v", f.logs.String(), err)
	}
}

func TestSend_Given50Sends_ThenThe51stIsRefused(t *testing.T) {
	f := newFixture(t)
	for i := range resendmail.DailyCap {
		if err := f.mailer.Send(context.Background(), digest.Message{To: addr, Subject: "Hi", Body: "t"}); err != nil {
			t.Fatalf("send %d: %v", i+1, err)
		}
	}
	if err := f.mailer.Send(context.Background(), digest.Message{To: addr, Subject: "Hi", Body: "t"}); !errors.Is(err, digest.ErrDailyLimit) {
		t.Errorf("51st: err = %v", err)
	}
	if len(f.requests) != resendmail.DailyCap {
		t.Errorf("requests = %d, want %d", len(f.requests), resendmail.DailyCap)
	}
	f.clock = f.clock.Add(2 * time.Minute) // past midnight UTC
	if err := f.mailer.Send(context.Background(), digest.Message{To: addr, Subject: "Hi", Body: "t"}); err != nil {
		t.Errorf("next UTC day: %v", err)
	}
}

func TestSend_GivenTheCountFails_ThenNoRequest(t *testing.T) {
	f := newFixture(t)
	f.counter.err = errors.New("firestore down for " + addr)
	err := f.mailer.Send(context.Background(), digest.Message{To: addr, Subject: "Hi", Body: "text"})
	if err == nil || errors.Is(err, digest.ErrDailyLimit) {
		t.Fatalf("err = %v, want a refusal that is not the cap", err)
	}
	if len(f.requests) != 0 {
		t.Errorf("requests = %d, want 0", len(f.requests))
	}
	if strings.Contains(err.Error(), "example.com") {
		t.Errorf("err quotes the address: %v", err)
	}
}

func TestSend_GivenResendAnswersAnError_ThenAnErrorWithoutKeyOrAddress(t *testing.T) {
	f := newFixture(t)
	f.status = 422
	f.answer = `{"message":"invalid to ` + addr + ` key ` + key + `"}`
	err := f.mailer.Send(context.Background(), digest.Message{To: addr, Subject: "Hi", Body: "text"})
	if err == nil {
		t.Fatal("err = nil")
	}
	if s := err.Error(); strings.Contains(s, key) || strings.Contains(s, "example.com") || !strings.Contains(s, "422") {
		t.Errorf("err = %q", s)
	}
}

func TestSend_GivenResendRefuses_ThenTheErrorSaysWhyInOurOwnWords(t *testing.T) {
	for name, tc := range map[string]struct {
		status       int
		answer, want string
	}{
		"unverified domain": {403, `{"statusCode":403,"name":"validation_error","message":"The mail.example.com domain is not verified. Please, add and verify your domain."}`,
			"resendmail: Resend answered 403 (validation_error: the sender's domain is not verified in Resend; check MEDI_DIGEST_FROM)"},
		"testing only": {403, `{"name":"validation_error","message":"You can only send testing emails to your own email address (` + addr + `)."}`,
			"resendmail: Resend answered 403 (validation_error: without a verified domain, Resend only mails the account's owner)"},
		"name only": {429, `{"name":"daily_quota_exceeded","message":"You have exceeded your daily email sending quota."}`,
			"resendmail: Resend answered 429 (daily_quota_exceeded)"},
		"unknown name and message": {400, `{"name":"` + addr + `","message":"no ` + key + ` for ` + addr + `"}`, "resendmail: Resend answered 400"},
		"not JSON":                 {502, `<html>` + addr + `</html>`, "resendmail: Resend answered 502"},
		"empty":                    {500, ``, "resendmail: Resend answered 500"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.status, f.answer = tc.status, tc.answer
			err := f.mailer.Send(context.Background(), digest.Message{To: addr, Subject: "Hi", Body: "text"})
			if err == nil || err.Error() != tc.want {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

// Resend answers 409 when a key is used again with another body.
func TestSend_GivenAnotherBodyForTheSamePersonAndDay_ThenAlreadySent(t *testing.T) {
	f := newFixture(t)
	if err := f.mailer.Send(context.Background(), digest.Message{To: addr, Subject: "Hi", Body: "first"}); err != nil {
		t.Fatal(err)
	}
	f.status = http.StatusConflict
	f.answer = `{"name":"invalid_idempotent_request","message":"` + addr + `"}`
	err := f.mailer.Send(context.Background(), digest.Message{To: addr, Subject: "Hi", Body: "second"})
	if !errors.Is(err, digest.ErrAlreadySent) || strings.Contains(err.Error(), "example.com") {
		t.Fatalf("err = %v, want ErrAlreadySent without the address", err)
	}
	first, second := f.requests[0].header.Get("Idempotency-Key"), f.requests[1].header.Get("Idempotency-Key")
	if first != second {
		t.Errorf("keys %q and %q differ: the content must not change the key", first, second)
	}
}

// 17:01 in Denver is already the next UTC day; the key must still be the evening's, or the next
// morning's digest would get a 409.
func TestSend_GivenADenverEvening_ThenTheKeyIsForThatDay(t *testing.T) {
	f := newFixture(t)
	f.clock = time.Date(2026, 12, 28, 0, 1, 0, 0, time.UTC)
	if err := f.mailer.Send(context.Background(), digest.Message{To: addr, Subject: "Hi", Body: "t"}); err != nil {
		t.Fatal(err)
	}
	if got := f.requests[0].header.Get("Idempotency-Key"); got != resendmail.IdempotencyKey(addr, "2026-12-27") {
		t.Errorf("Idempotency-Key = %q, want the key for 2026-12-27", got)
	}
}

func TestSend_GivenARedirect_ThenItIsNotFollowed(t *testing.T) {
	var hits int
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer other.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	m, err := resendmail.New(resendmail.Options{APIKey: key, From: "digest@example.com", Counter: &fakeCounter{count: map[string]int{}}, URL: redirect.URL})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Send(context.Background(), digest.Message{To: addr, Subject: "Hi", Body: "t"}); err == nil {
		t.Error("err = nil for a 307")
	}
	if hits != 0 {
		t.Errorf("the redirect was followed %d times", hits)
	}
}

func TestSend_GivenABadMessage_ThenAnErrorWithNoCountTaken(t *testing.T) {
	f := newFixture(t)
	for name, msg := range map[string]digest.Message{
		"bad recipient":   {To: "nope", Subject: "s", Body: "b"},
		"line in subject": {To: addr, Subject: "a\nb", Body: "b"},
		"no body":         {To: addr, Subject: "s"},
		"huge body":       {To: addr, Subject: "s", Body: strings.Repeat("x", resendmail.MaxBodyBytes+1)},
	} {
		if err := f.mailer.Send(context.Background(), msg); err == nil {
			t.Errorf("%s: err = nil", name)
		}
	}
	if len(f.requests) != 0 || len(f.counter.count) != 0 {
		t.Errorf("requests = %d, counts = %v", len(f.requests), f.counter.count)
	}
}

func TestNew_GivenBadOptions_ThenAnError(t *testing.T) {
	c := &fakeCounter{}
	for name, o := range map[string]resendmail.Options{
		"no key":     {From: "a@example.com", Counter: c},
		"key spaces": {APIKey: "a b", From: "a@example.com", Counter: c},
		"no counter": {APIKey: key, From: "a@example.com"},
		"bad from":   {APIKey: key, From: "nope", Counter: c},
		"from break": {APIKey: key, From: "a@example.com\nBcc: x@y.z", Counter: c},
	} {
		if _, err := resendmail.New(o); err == nil {
			t.Errorf("%s: err = nil", name)
		}
	}
}

func TestWelcomeKey_GivenTheSameMinute_ThenOneKeyThatIsNeverTheDigests(t *testing.T) {
	now := time.Date(2026, 12, 27, 14, 0, 10, 0, time.UTC)
	k := resendmail.WelcomeKey(digest.Message{To: addr}, now)
	if k != resendmail.WelcomeKey(digest.Message{To: " Friend@Example.com"}, now.Add(40*time.Second)) {
		t.Error("two sends in one minute got two keys")
	}
	if k == resendmail.WelcomeKey(digest.Message{To: addr}, now.Add(time.Minute)) || k == resendmail.WelcomeKey(digest.Message{To: "other@example.com"}, now) ||
		k == resendmail.IdempotencyKey(addr, digest.Day(now)) || strings.Contains(k, "friend") {
		t.Errorf("key %q is not its own", k)
	}
}

func TestAlertKey_GivenTheSameContentOnOneDay_ThenOneKeyThatIsNeverAnotherEmails(t *testing.T) {
	now := time.Date(2026, 12, 27, 14, 0, 10, 0, time.UTC)
	msg := digest.Message{To: addr, Subject: "Medi alert: Alta", Body: "Avalanche danger today 4 High."}
	k := resendmail.AlertKey(msg, now)
	if k != resendmail.AlertKey(msg, now.Add(2*time.Hour)) {
		t.Error("the same alert sent again the same day got another key, so it could arrive twice")
	}
	other, person := msg, msg
	other.Body, person.To = "Avalanche danger today 5 Extreme.", "other@example.com"
	for name, different := range map[string]string{
		"other content": resendmail.AlertKey(other, now), "another person": resendmail.AlertKey(person, now),
		"the next day": resendmail.AlertKey(msg, now.AddDate(0, 0, 1)), "the welcome": resendmail.WelcomeKey(msg, now),
		"the digest": resendmail.IdempotencyKey(addr, digest.Day(now)),
	} {
		if k == different {
			t.Errorf("%s has the same key", name)
		}
	}
	if strings.Contains(k, "friend") {
		t.Errorf("key %q holds the address", k)
	}
}

func TestSend_GivenItsOwnKey_ThenSendsThatKey(t *testing.T) {
	f := newFixture(t)
	var got string
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.Header.Get("Idempotency-Key") }))
	t.Cleanup(server.Close)
	m, err := resendmail.New(resendmail.Options{APIKey: key, From: "Medi <digest@example.com>", Counter: f.counter, URL: server.URL,
		Now: func() time.Time { return f.clock }, Key: resendmail.WelcomeKey})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Send(context.Background(), digest.Message{To: addr, Subject: "s", Body: "b"}); err != nil {
		t.Fatal(err)
	}
	if got != resendmail.WelcomeKey(digest.Message{To: addr}, f.clock) {
		t.Errorf("Idempotency-Key = %q", got)
	}
}

// Two mornings in Auckland can be one day in Denver or in UTC, so the key goes by the message's own day.
func TestSend_GivenTheDigestsDay_ThenTheKeyIsForThatDay(t *testing.T) {
	f := newFixture(t)
	var got []string
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = append(got, r.Header.Get("Idempotency-Key")) }))
	t.Cleanup(server.Close)
	m, err := resendmail.New(resendmail.Options{APIKey: key, From: "Medi <digest@example.com>", Counter: f.counter, URL: server.URL,
		Now: func() time.Time { return f.clock }})
	if err != nil {
		t.Fatal(err)
	}
	for _, day := range []string{"2026-12-28", "2026-12-29"} {
		if err := m.Send(context.Background(), digest.Message{To: addr, Subject: "s", Body: "b", Day: day}); err != nil {
			t.Fatal(err)
		}
	}
	if len(got) != 2 || got[0] != resendmail.IdempotencyKey(addr, "2026-12-28") || got[1] != resendmail.IdempotencyKey(addr, "2026-12-29") {
		t.Errorf("keys = %q", got)
	}
}
