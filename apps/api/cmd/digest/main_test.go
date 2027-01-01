package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/api/option"

	"medi/internal/auth/firestoreinvites/invitestest"
	"medi/internal/digest"
	"medi/internal/firestorerest"
)

type fakeRunner struct {
	report digest.Report
	err    error
	ran    bool
}

func (f *fakeRunner) Run(context.Context) (digest.Report, error) {
	f.ran = true
	return f.report, f.err
}

func env(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

const testUserAgent = "medi-test (+https://example.com)"

var localEnv = env(map[string]string{"FIRESTORE_EMULATOR_HOST": "127.0.0.1:8081", "FIREBASE_AUTH_EMULATOR_HOST": "127.0.0.1:9099", "MEDI_APP_USERAGENT": testUserAgent})

// zoneless finds no avalanche zone anywhere, so no digest waits for a forecast.
type zoneless struct{}

func (zoneless) Forecast(context.Context, float64, float64) (digest.AvalancheForecast, error) {
	return digest.AvalancheForecast{}, digest.ErrNoAvalanche
}

func TestRunRefusesBadSettingsBeforeSending(t *testing.T) {
	cases := map[string]struct {
		args   []string
		getenv func(string) string
		want   string
	}{
		"no project":                    {nil, localEnv, "-project is required"},
		"real project on the emulators": {[]string{"-project", "medi-prod"}, localEnv, "FIRESTORE_EMULATOR_HOST is set, but the project is a real one"},
		"demo with a Resend key": {[]string{"-project", "demo-medi"}, env(map[string]string{"FIRESTORE_EMULATOR_HOST": "x:1", "FIREBASE_AUTH_EMULATOR_HOST": "x:2",
			"MEDI_APP_USERAGENT": testUserAgent, "MEDI_RESEND_APIKEY": "re_secret"}), "MEDI_RESEND_APIKEY is set"},
		"no emulators":  {[]string{"-project", "demo-medi"}, env(nil), "FIRESTORE_EMULATOR_HOST"},
		"no auth emu":   {[]string{"-project", "demo-medi"}, env(map[string]string{"FIRESTORE_EMULATOR_HOST": "x:1"}), "FIREBASE_AUTH_EMULATOR_HOST"},
		"stray command": {[]string{"-project", "demo-medi", "send"}, localEnv, "usage"},
		"zero cap":      {[]string{"-project", "demo-medi", "-send-cap", "0"}, localEnv, "-send-cap must be 1 to 100"},
		"bad address": {[]string{"-project", "demo-medi"}, env(map[string]string{"FIRESTORE_EMULATOR_HOST": "x:1", "FIREBASE_AUTH_EMULATOR_HOST": "x:2",
			"MEDI_APP_USERAGENT": testUserAgent, "MEDI_PUBLIC_URL": "medi.example"}), "MEDI_PUBLIC_URL"},
		"cap too big":   {[]string{"-project", "demo-medi", "-send-cap", "101"}, localEnv, "-send-cap must be 1 to 100"},
		"no user agent": {[]string{"-project", "demo-medi"}, env(map[string]string{"FIRESTORE_EMULATOR_HOST": "x:1", "FIREBASE_AUTH_EMULATOR_HOST": "x:2"}), "MEDI_APP_USERAGENT"},
		"midnight cutoff": {[]string{"-project", "demo-medi"}, env(map[string]string{"FIRESTORE_EMULATOR_HOST": "x:1", "FIREBASE_AUTH_EMULATOR_HOST": "x:2",
			"MEDI_APP_USERAGENT": testUserAgent, "MEDI_DIGEST_SCHEDULE_END": "00:00"}), "can't be 00:00"},
		"other zone": {[]string{"-project", "demo-medi"}, env(map[string]string{"FIRESTORE_EMULATOR_HOST": "x:1", "FIREBASE_AUTH_EMULATOR_HOST": "x:2",
			"MEDI_APP_USERAGENT": testUserAgent, "MEDI_DIGEST_SCHEDULE_TIMEZONE": "UTC"}), "MEDI_DIGEST_SCHEDULE_TIMEZONE"},
		"bad cutoff": {[]string{"-project", "demo-medi"}, env(map[string]string{"FIRESTORE_EMULATOR_HOST": "x:1", "FIREBASE_AUTH_EMULATOR_HOST": "x:2",
			"MEDI_APP_USERAGENT": testUserAgent, "MEDI_DIGEST_SCHEDULE_END": "7:30am"}), "MEDI_DIGEST_SCHEDULE_END"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var stderr bytes.Buffer
			opened := false
			code := run(c.args, c.getenv, io.Discard, &stderr, func(settings) (runner, error) {
				opened = true
				return &fakeRunner{}, nil
			})
			if code != 2 || opened || !strings.Contains(stderr.String(), c.want) {
				t.Fatalf("code %d, opened %v, stderr %q", code, opened, stderr.String())
			}
		})
	}
}

func TestRunRefusesANonLocalSMTPServer(t *testing.T) {
	var stderr bytes.Buffer
	code := run([]string{"-project", "demo-medi", "-smtp", "smtp.gmail.com:587"}, localEnv, io.Discard, &stderr, newService)
	if code != 2 || !strings.Contains(stderr.String(), "not a local Mailpit") {
		t.Fatalf("code %d, stderr %q", code, stderr.String())
	}
}

func TestRunReportsAndExitsOneWhenAnyFailed(t *testing.T) {
	for name, c := range map[string]struct {
		r    *fakeRunner
		code int
	}{
		"all off":    {&fakeRunner{report: digest.Report{Invited: 2, Sent: 1, AllOff: 1}}, 0},
		"all sent":   {&fakeRunner{report: digest.Report{Invited: 2, Sent: 2}}, 0},
		"one failed": {&fakeRunner{report: digest.Report{Invited: 2, Sent: 1, Failed: 1}}, 1},
		"no start":   {&fakeRunner{err: errors.New("read the invite list: firestore answered 500")}, 1},
		"cap hit":    {&fakeRunner{report: digest.Report{Invited: 3, Sent: 2, CapReached: true}}, 1},
		"waiting":    {&fakeRunner{report: digest.Report{Invited: 2, Sent: 1, Waiting: 1}}, 0},
		"late":       {&fakeRunner{report: digest.Report{Invited: 1, Sent: 1, Late: 1}}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run([]string{"-project", "demo-medi"}, localEnv, &stdout, &stderr, func(settings) (runner, error) { return c.r, nil })
			if code != c.code || !c.r.ran || !strings.Contains(stdout.String(), "invited in project demo-medi") {
				t.Fatalf("code %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
			}
		})
	}
}

func TestRunReadsTheCutoff(t *testing.T) {
	for name, c := range map[string]struct {
		end  string
		want time.Duration
	}{
		"default": {"", 7*time.Hour + 30*time.Minute},
		"set":     {"08:15", 8*time.Hour + 15*time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			var got settings
			getenv := env(map[string]string{"FIRESTORE_EMULATOR_HOST": "x:1", "FIREBASE_AUTH_EMULATOR_HOST": "x:2",
				"MEDI_APP_USERAGENT": testUserAgent, "MEDI_DIGEST_SCHEDULE_END": c.end})
			code := run([]string{"-project", "demo-medi"}, getenv, io.Discard, io.Discard, func(s settings) (runner, error) {
				got = s
				return &fakeRunner{}, nil
			})
			if code != 0 || got.cutoff != c.want {
				t.Fatalf("code %d, cutoff %v, want %v", code, got.cutoff, c.want)
			}
		})
	}
}

func TestRunPrintsLateSends(t *testing.T) {
	var stdout bytes.Buffer
	r := &fakeRunner{report: digest.Report{Invited: 2, Sent: 2, Late: 1}}
	run([]string{"-project", "demo-medi"}, localEnv, &stdout, io.Discard, func(settings) (runner, error) { return r, nil })
	if !strings.Contains(stdout.String(), "1 sent without an avalanche forecast, with a note.") {
		t.Fatalf("stdout %q", stdout.String())
	}
}

func TestRunPrintsUnreadAreas(t *testing.T) {
	var stdout bytes.Buffer
	r := &fakeRunner{report: digest.Report{Invited: 1, Sent: 1, AreasUnread: 2}}
	run([]string{"-project", "demo-medi"}, localEnv, &stdout, io.Discard, func(settings) (runner, error) { return r, nil })
	if !strings.Contains(stdout.String(), "2 areas could not be read and were sent with a note.") {
		t.Fatalf("stdout %q", stdout.String())
	}
}

// realEnv is every setting a real project needs, as the Cloud Run job sets them.
func realEnv(change map[string]string) func(string) string {
	vars := map[string]string{
		"MEDI_AUTH_PROJECTID": "medi-prod", "MEDI_RESEND_APIKEY": "re_secret_key", "MEDI_DIGEST_FROM": "Medi <digest@medi.example>",
		"MEDI_PUBLIC_URL": "https://medi.example", "MEDI_APP_USERAGENT": testUserAgent,
	}
	for k, v := range change {
		vars[k] = v
	}
	return env(vars)
}

func TestRunRefusesABadSettingForARealProjectAndNeverPrintsItsValue(t *testing.T) {
	prod := []string{"-project", "medi-prod"}
	cases := map[string]struct {
		args   []string
		getenv func(string) string
		want   string
		value  string // must not appear in the output
	}{
		"firestore emulator": {prod, realEnv(map[string]string{"FIRESTORE_EMULATOR_HOST": "10.0.0.9:8081"}), "FIRESTORE_EMULATOR_HOST", "10.0.0.9"},
		"auth emulator":      {prod, realEnv(map[string]string{"FIREBASE_AUTH_EMULATOR_HOST": "10.0.0.9:9099"}), "FIREBASE_AUTH_EMULATOR_HOST", "10.0.0.9"},
		"smtp flag":          {[]string{"-project", "medi-prod", "-smtp", "127.0.0.1:1025"}, realEnv(nil), "-smtp", ""},
		"from flag":          {[]string{"-project", "medi-prod", "-from", "x@example.com"}, realEnv(nil), "-from", ""},
		"avalanche samples":  {[]string{"-project", "medi-prod", "-avalanche-samples"}, realEnv(nil), "-avalanche-samples", ""},
		"no project id":      {prod, realEnv(map[string]string{"MEDI_AUTH_PROJECTID": ""}), "set MEDI_AUTH_PROJECTID", ""},
		"other project id":   {prod, realEnv(map[string]string{"MEDI_AUTH_PROJECTID": "medi-other"}), "MEDI_AUTH_PROJECTID is not the same", "medi-other"},
		"no resend key":      {prod, realEnv(map[string]string{"MEDI_RESEND_APIKEY": ""}), "set MEDI_RESEND_APIKEY", ""},
		"bad resend key":     {prod, realEnv(map[string]string{"MEDI_RESEND_APIKEY": "re_a b"}), "MEDI_RESEND_APIKEY has", "re_a b"},
		"no sender":          {prod, realEnv(map[string]string{"MEDI_DIGEST_FROM": ""}), "set MEDI_DIGEST_FROM", ""},
		"bad sender":         {prod, realEnv(map[string]string{"MEDI_DIGEST_FROM": "not-an-address"}), "MEDI_DIGEST_FROM is not", "not-an-address"},
		"no public url":      {prod, realEnv(map[string]string{"MEDI_PUBLIC_URL": ""}), "set MEDI_PUBLIC_URL", ""},
		"http public url":    {prod, realEnv(map[string]string{"MEDI_PUBLIC_URL": "http://medi.example"}), "MEDI_PUBLIC_URL must be an https", "medi.example"},
		"no user agent":      {prod, realEnv(map[string]string{"MEDI_APP_USERAGENT": ""}), "MEDI_APP_USERAGENT", ""},
		"bad project":        {[]string{"-project", "Medi_Prod"}, realEnv(nil), "-project is neither", ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			opened := false
			code := run(c.args, c.getenv, &stdout, &stderr, func(settings) (runner, error) {
				opened = true
				return &fakeRunner{}, nil
			})
			out := stdout.String() + stderr.String()
			if code != 2 || opened || !strings.Contains(out, c.want) || !strings.Contains(out, "Nothing was sent") {
				t.Fatalf("code %d, opened %v, output %q", code, opened, out)
			}
			if c.value != "" && strings.Contains(out, c.value) {
				t.Fatalf("the output shows the value %q: %q", c.value, out)
			}
			if strings.Contains(out, "re_secret_key") {
				t.Fatalf("the output shows the Resend key: %q", out)
			}
		})
	}
}

func TestRunReadsWhetherAnotherJobRunsTheAlertCheck(t *testing.T) {
	for value, want := range map[string]struct {
		code int
		off  bool
	}{
		"": {0, false}, "off": {0, true}, " off ": {0, true}, "on": {2, false}, "false": {2, false},
	} {
		var got settings
		var errOut strings.Builder
		opened := false
		code := run([]string{"-project", "medi-prod"}, realEnv(map[string]string{"MEDI_DIGEST_ALERTS": value}), io.Discard, &errOut,
			func(s settings) (runner, error) {
				got, opened = s, true
				return &fakeRunner{}, nil
			})
		if code != want.code || opened != (code == 0) || got.alertsOff != want.off {
			t.Errorf("%q: code %d, opened %v, alertsOff %v", value, code, opened, got.alertsOff)
		}
		if code != 0 && !strings.Contains(errOut.String(), "MEDI_DIGEST_ALERTS") {
			t.Errorf("%q: the message doesn't name the setting: %q", value, errOut.String())
		}
	}
}

func TestRunGivenARealProject_ThenItReadsTheSettingsFromTheEnvironment(t *testing.T) {
	var got settings
	code := run([]string{"-project", "medi-prod"}, realEnv(nil), io.Discard, io.Discard, func(s settings) (runner, error) {
		got = s
		return &fakeRunner{}, nil
	})
	if code != 0 || !got.real || got.from != "Medi <digest@medi.example>" || got.resendKey != "re_secret_key" || got.portal != "https://medi.example" || got.smtp != "" {
		t.Fatalf("code %d, settings %+v", code, got)
	}
}

func TestRunPrintsAStopAfterFailedSends(t *testing.T) {
	var stdout bytes.Buffer
	r := &fakeRunner{report: digest.Report{Invited: 4, Failed: 4, SendsStopped: true}}
	code := run([]string{"-project", "medi-prod"}, realEnv(nil), &stdout, io.Discard, func(settings) (runner, error) { return r, nil })
	if code != 1 || !strings.Contains(stdout.String(), "through Resend") || !strings.Contains(stdout.String(), "Stopped after 3 failed sends in a row") {
		t.Fatalf("code %d, stdout %q", code, stdout.String())
	}
}

// fakeForecasts gives every area the same forecast, so the end-to-end test makes no forecast calls.
type fakeForecasts struct{}

func (fakeForecasts) Ready(context.Context, digest.Area) error { return nil }

func (fakeForecasts) For(context.Context, digest.Area) (digest.Forecast, error) {
	low, high := 2.0, 9.0
	return digest.Forecast{Weather: []digest.WeatherDay{{Today: true, SnowLowIn: &low, SnowHighIn: &high}}}, nil
}

func (fakeForecasts) Summary(context.Context, digest.Area) (string, time.Time) {
	return "Snow arrives tonight.", time.Time{}
}

// sevenInDenver is 07:00 in Denver on 2026-12-27, an hour after the default send time.
func sevenInDenver() time.Time { return time.Date(2026, 12, 27, 14, 0, 0, 0, time.UTC) }

// withFakeForecasts is newService with fakeForecasts in place of the live sources, e in place of
// the outside addresses and sevenInDenver as the clock.
func withFakeForecasts(e endpoints) func(settings) (runner, error) {
	return func(s settings) (runner, error) {
		a, err := connect(s, e)
		if err != nil {
			return nil, err
		}
		return wire(s, a, fakeForecasts{}, zoneless{}, denver{}, sevenInDenver), nil
	}
}

// TestRunEndToEnd wires the real adapters to a fake Firestore and Auth emulator and a fake SMTP
// server: two invited users with areas get one email each, in the units each account chose; an invited user without areas, one with the
// daily email off for every area and a user with areas who is no longer invited get none. A second run finds the sent records and sends
// nothing.
func TestRunEndToEnd(t *testing.T) {
	var mu sync.Mutex
	claimed := map[string]bool{}
	invited := &invitestest.Server{Authorization: "Bearer owner",
		Invited: func() []string {
			return []string{"a@example.com", "b@example.com", "noareas@example.com", "off@example.com"}
		}}
	host := invitestest.Start(t, invited, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const docs = "/v1/projects/demo-medi/databases/(default)/documents/"
		switch {
		case r.Method == http.MethodPost && r.URL.Path == docs+"digestSent":
			mu.Lock()
			defer mu.Unlock()
			id := r.URL.Query().Get("documentId")
			if claimed[id] {
				w.WriteHeader(http.StatusConflict)
				_, _ = io.WriteString(w, `{"error":{"code":409,"status":"ALREADY_EXISTS"}}`)
				return
			}
			claimed[id] = true
			_, _ = io.WriteString(w, `{}`)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, docs+"digestSent/"):
			mu.Lock()
			defer mu.Unlock()
			if !claimed[strings.TrimPrefix(r.URL.Path, docs+"digestSent/")] {
				w.WriteHeader(http.StatusNotFound)
			}
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/accounts:lookup"):
			var body struct{ Email []string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			uid := map[string]string{"a@example.com": "uid-a", "b@example.com": "uid-b", "noareas@example.com": "uid-n", "off@example.com": "uid-off"}[body.Email[0]]
			_, _ = io.WriteString(w, `{"users":[{"localId":"`+uid+`","email":"`+body.Email[0]+`"}]}`)
		case r.Method == http.MethodPost && r.URL.Path == strings.TrimSuffix(docs, "/")+":batchGet":
			// The choice of units, a field on the account's document: uid-a's is metric, uid-b has none.
			var ask struct{ Documents []string }
			_ = json.NewDecoder(r.Body).Decode(&ask)
			if name := ask.Documents[0]; strings.HasSuffix(name, "/users/uid-a") {
				_, _ = io.WriteString(w, `[{"found":{"name":"`+name+`","fields":{"units":{"stringValue":"metric"}}}}]`)
			} else {
				_, _ = io.WriteString(w, `[{"missing":"`+name+`"}]`)
			}
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, docs+"users/"):
			uid := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, docs+"users/"), "/areas")
			area := map[string]string{"uid-a": "Alta", "uid-b": "Berthoud Pass", "uid-gone": "Gone Peak", "uid-off": "Off Peak"}[uid]
			if area == "" {
				_, _ = io.WriteString(w, `{}`)
				return
			}
			choices := ""
			if uid == "uid-off" {
				choices = `,"alertChoices":{"mapValue":{"fields":{"daily":{"mapValue":{"fields":{"email":{"booleanValue":false}}}}}}}`
			}
			_, _ = io.WriteString(w, `{"documents":[{"name":"x/users/`+uid+`/areas/A1","fields":{
				"name":{"stringValue":"`+area+`"},"latitude":{"doubleValue":40.5},"longitude":{"doubleValue":-111.6},
				"placeName":{"stringValue":"Somewhere"},"createdAt":{"timestampValue":"2026-12-01T00:00:00Z"}`+choices+`}}]}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	smtp := startSMTP(t)

	emulators := env(map[string]string{"FIRESTORE_EMULATOR_HOST": host, "FIREBASE_AUTH_EMULATOR_HOST": host, "MEDI_APP_USERAGENT": testUserAgent})
	var stdout, stderr bytes.Buffer
	code := run([]string{"-project", "demo-medi", "-smtp", smtp.addr}, emulators, &stdout, &stderr, withFakeForecasts(endpoints{}))
	if code != 0 {
		t.Fatalf("code %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	got := smtp.recipients()
	if len(got) != 2 || got[0] != "<a@example.com>" || got[1] != "<b@example.com>" {
		t.Fatalf("recipients %v, want a and b once each", got)
	}
	if a, b := smtp.data[0], smtp.data[1]; !strings.Contains(a, "5=E2=80=9323 cm of snow") || !strings.Contains(b, `2.0=E2=80=939.0" of snow`) {
		t.Fatalf("want a's email in metric and b's in inches:\n%s\n%s", a, b)
	}
	if !strings.Contains(stdout.String(), "Sent 2 of 4 invited in project demo-medi through ") || !strings.Contains(stdout.String(), "1 had no saved areas, 0 not due now, 1 had every area's daily email off, 0 already had today's, 0 waiting for a forecast, 0 failed") {
		t.Fatalf("stdout %q", stdout.String())
	}

	stdout.Reset()
	code = run([]string{"-project", "demo-medi", "-smtp", smtp.addr}, emulators, &stdout, &stderr, withFakeForecasts(endpoints{}))
	if code != 0 || len(smtp.recipients()) != 2 {
		t.Fatalf("second run: code %d, recipients %v, stdout %q", code, smtp.recipients(), stdout.String())
	}
	if !strings.Contains(stdout.String(), "Sent 0 of 4 invited") || !strings.Contains(stdout.String(), "2 already had today's") {
		t.Fatalf("second run stdout %q", stdout.String())
	}
}

// TestRunGivenSavedSendTimes_ThenEachPersonIsSentAtTheirOwn runs the command with the send times in Firestore:
// at 07:00 in Denver one person's is later, one's has come in their zone, and one's can't be read.
func TestRunGivenSavedSendTimes_ThenEachPersonIsSentAtTheirOwn(t *testing.T) {
	google, e := startFakeGoogle(t)
	google.invited = []string{"later@example.com", "pacific@example.com", "broken@example.com"}
	google.sendTimes = map[string]string{
		"later@example.com":   `{"sendAt":{"stringValue":"07:15"},"timeZone":{"stringValue":"America/Denver"},"waitUntil":{"stringValue":"07:15"}}`,
		"pacific@example.com": `{"sendAt":{"stringValue":"06:00"},"timeZone":{"stringValue":"America/Los_Angeles"},"waitUntil":{"stringValue":"06:00"}}`,
		"broken@example.com":  `{"sendAt":{"stringValue":"noon"},"timeZone":{"stringValue":"America/Denver"},"waitUntil":{"stringValue":"noon"}}`,
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{"-project", "medi-prod"}, realEnv(nil), &stdout, &stderr, withFakeForecasts(e))
	if code != 0 || len(google.mail) != 2 || !strings.Contains(stdout.String(), "1 not due now") {
		t.Fatalf("code %d, %d emails, stdout %q, stderr %q", code, len(google.mail), stdout.String(), stderr.String())
	}
	if log := stderr.String(); strings.Count(log, "could not read the send time; using the default") != 1 || strings.Contains(log, "broken@example.com") {
		t.Errorf("want one line about the unreadable send time, with no email address:\n%s", log)
	}
}

// TestRecordRun_GivenFirestoreTakesOrRefusesIt_ThenTheExitCodeIsTheSame runs the command with only the
// record going to Firestore.
func TestRecordRun_GivenFirestoreTakesOrRefusesIt_ThenTheExitCodeIsTheSame(t *testing.T) {
	for name, tc := range map[string]struct {
		status, code int
		report       digest.Report
		worked       string
	}{
		"worked, record taken":   {200, 0, digest.Report{Invited: 1, Sent: 1}, `"worked":{"booleanValue":true}`},
		"worked, record refused": {503, 0, digest.Report{Invited: 1, Sent: 1}, `"worked":{"booleanValue":true}`},
		"failed, record taken":   {200, 1, digest.Report{Invited: 1, Failed: 1}, `"worked":{"booleanValue":false}`},
		"failed, record refused": {503, 1, digest.Report{Invited: 1, Failed: 1}, `"worked":{"booleanValue":false}`},
	} {
		t.Run(name, func(t *testing.T) {
			var written []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				written = append(written, r.Method+" "+r.URL.Path+" "+string(body))
				w.WriteHeader(tc.status)
			}))
			defer server.Close()
			var stdout, stderr bytes.Buffer
			code := run([]string{"-project", "demo-medi"}, localEnv, &stdout, &stderr, func(s settings) (runner, error) {
				client, err := firestorerest.New(firestorerest.Options{ProjectID: s.project, EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
				return nightly{digest: &fakeRunner{report: tc.report}, record: recordRun(s, adapters{client: client}), logger: s.logger}, err
			})
			if code != tc.code || len(written) != 1 || !strings.HasPrefix(written[0], "PATCH /v1/projects/demo-medi/databases/(default)/documents/jobRuns/morning_email ") ||
				!strings.Contains(written[0], tc.worked) {
				t.Errorf("code %d, want %d; written %v", code, tc.code, written)
			}
		})
	}
}

type smtpServer struct {
	addr string
	mu   sync.Mutex
	to   []string
	data []string // each message as sent, quoted-printable; read it once the run is over
}

func (s *smtpServer) recipients() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.to...)
}

// startSMTP runs a minimal SMTP server on 127.0.0.1 that accepts everything and records each
// delivered message's recipient.
func startSMTP(t *testing.T) *smtpServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	s := &smtpServer{addr: ln.Addr().String()}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				r := bufio.NewReader(conn)
				say := func(l string) { _, _ = io.WriteString(conn, l+"\r\n") }
				say("220 fake")
				var to string
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					cmd := strings.TrimRight(line, "\r\n")
					switch {
					case strings.HasPrefix(cmd, "RCPT TO:"):
						to = strings.TrimPrefix(cmd, "RCPT TO:")
						say("250 OK")
					case cmd == "DATA":
						say("354 go")
						var data strings.Builder
						for {
							l, err := r.ReadString('\n')
							if err != nil || l == ".\r\n" {
								break
							}
							data.WriteString(l)
						}
						s.mu.Lock()
						s.to, s.data = append(s.to, to), append(s.data, data.String())
						s.mu.Unlock()
						say("250 queued")
					case cmd == "QUIT":
						say("221 bye")
						return
					default:
						say("250 OK")
					}
				}
			}()
		}
	}()
	return s
}

// fakeGoogle stands in for the metadata server, Google's Firestore and Identity Toolkit, and Resend,
// for a real project. Every Google call must carry the service account's token, and every Resend
// call the API key.
type fakeGoogle struct {
	t            *testing.T
	mu           sync.Mutex
	claimed      map[string]bool
	sends        int // digestSends count
	resendStatus int // 0 answers 200
	resendCalls  int
	mail         []map[string]any
	tokenCalls   int
	// invited lists the invite list; uid-<email> is each one's account, and noareas@ has no areas.
	invited []string
	// sendTimes is the fields of the morningEmail map each email's account has stored, as Firestore's JSON.
	sendTimes map[string]string
}

func (f *fakeGoogle) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	const docs = "/v1/projects/medi-prod/databases/(default)/documents"
	switch {
	case r.URL.Path == "/token":
		if r.Header.Get("Metadata-Flavor") != "Google" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		f.tokenCalls++
		_, _ = io.WriteString(w, `{"access_token":"sa-token","expires_in":3600,"token_type":"Bearer"}`)
		return
	case r.URL.Path == "/emails":
		f.resendCalls++
		if r.Header.Get("Authorization") != "Bearer re_secret_key" {
			f.t.Errorf("resend authorization %q", r.Header.Get("Authorization"))
		}
		if f.resendStatus != 0 {
			w.WriteHeader(f.resendStatus)
			return
		}
		var msg map[string]any
		_ = json.NewDecoder(r.Body).Decode(&msg)
		f.mail = append(f.mail, msg)
		_, _ = io.WriteString(w, `{"id":"email-1"}`)
		return
	}
	if r.Header.Get("Authorization") != "Bearer sa-token" {
		f.t.Errorf("%s %s: authorization %q, want the service account's token", r.Method, r.URL.Path, r.Header.Get("Authorization"))
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == docs+":beginTransaction":
		_, _ = io.WriteString(w, `{"transaction":"tx"}`)
	case r.Method == http.MethodPost && r.URL.Path == docs+":batchGet":
		var ask struct {
			Documents []string
			Mask      struct{ FieldPaths []string }
		}
		_ = json.NewDecoder(r.Body).Decode(&ask)
		name := ask.Documents[0]
		_, email, _ := strings.Cut(name, "/users/uid-")
		if fields, ok := f.sendTimes[email]; ok && slices.Equal(ask.Mask.FieldPaths, []string{"morningEmail"}) {
			_, _ = io.WriteString(w, `[{"found":{"name":"`+name+`","fields":{"morningEmail":{"mapValue":{"fields":`+fields+`}}}}}]`)
			return
		}
		if email != "" { // an account with no choice of units and no send time
			_, _ = io.WriteString(w, `[{"missing":"`+name+`"}]`)
			return
		}
		_, _ = io.WriteString(w, `[{"found":{"name":"x","fields":{"count":{"integerValue":"`+strconv.Itoa(f.sends)+`"}}}}]`)
	case r.Method == http.MethodPost && r.URL.Path == docs+":commit":
		f.sends++
		_, _ = io.WriteString(w, `{}`)
	case r.Method == http.MethodPost && r.URL.Path == docs+":rollback":
		_, _ = io.WriteString(w, `{}`)
	case r.Method == http.MethodPost && r.URL.Path == docs+"/digestSent":
		id := r.URL.Query().Get("documentId")
		if f.claimed[id] {
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"error":{"code":409,"status":"ALREADY_EXISTS"}}`)
			return
		}
		f.claimed[id] = true
		_, _ = io.WriteString(w, `{}`)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, docs+"/digestSent/"):
		if !f.claimed[strings.TrimPrefix(r.URL.Path, docs+"/digestSent/")] {
			w.WriteHeader(http.StatusNotFound)
		}
	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, docs+"/digestSent/"):
		delete(f.claimed, strings.TrimPrefix(r.URL.Path, docs+"/digestSent/"))
		_, _ = io.WriteString(w, `{}`)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/projects/medi-prod/accounts:lookup":
		var body struct{ Email []string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = io.WriteString(w, `{"users":[{"localId":"uid-`+body.Email[0]+`","email":"`+body.Email[0]+`"}]}`)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, docs+"/users/"):
		uid := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, docs+"/users/"), "/areas")
		if uid == "uid-noareas@example.com" {
			_, _ = io.WriteString(w, `{}`)
			return
		}
		area := "Area of " + strings.TrimPrefix(uid, "uid-")
		_, _ = io.WriteString(w, `{"documents":[{"name":"x/users/`+uid+`/areas/A1","fields":{
			"name":{"stringValue":"`+area+`"},"latitude":{"doubleValue":40.5},"longitude":{"doubleValue":-111.6},
			"placeName":{"stringValue":"Somewhere"},"createdAt":{"timestampValue":"2026-12-01T00:00:00Z"}}}]}`)
	default:
		f.t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}
}

func startFakeGoogle(t *testing.T) (*fakeGoogle, endpoints) {
	t.Helper()
	f := &fakeGoogle{t: t, claimed: map[string]bool{}, invited: []string{"a@example.com", "b@example.com", "noareas@example.com"}}
	host := invitestest.Start(t, &invitestest.Server{Invited: func() []string { return f.invited }}, f)
	url := "http://" + host
	return f, endpoints{metadata: url + "/token", firestore: url + "/v1/", identity: url, resend: url + "/emails",
		invites: []option.ClientOption{invitestest.Client(t, host)}}
}

// TestRunGivenARealProject_ThenItUsesTheServiceAccountAndResendAndSendsOnceADay runs the command as
// the Cloud Run job does, against fakes: it reads Firestore and Auth with the metadata server's token,
// sends through Resend with links that start with MEDI_PUBLIC_URL, and a second run the same day
// sends nothing.
func TestRunGivenARealProject_ThenItUsesTheServiceAccountAndResendAndSendsOnceADay(t *testing.T) {
	google, e := startFakeGoogle(t)
	var stdout, stderr bytes.Buffer
	code := run([]string{"-project", "medi-prod"}, realEnv(nil), &stdout, &stderr, withFakeForecasts(e))
	if code != 0 {
		t.Fatalf("code %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "Sent 2 of 3 invited in project medi-prod through Resend; 1 had no saved areas") {
		t.Fatalf("stdout %q", stdout.String())
	}
	if len(google.mail) != 2 || google.sends != 2 {
		t.Fatalf("%d emails, %d counted; want 2 and 2", len(google.mail), google.sends)
	}
	if google.tokenCalls != 1 {
		t.Errorf("%d token fetches, want 1 reused for the run", google.tokenCalls)
	}
	for _, m := range google.mail {
		if m["from"] != "Medi <digest@medi.example>" {
			t.Errorf("from %v", m["from"])
		}
		for _, part := range []string{"text", "html"} {
			body, _ := m[part].(string)
			if !strings.Contains(body, "https://medi.example/forecast?latitude=40.5") || strings.Contains(body, "localhost") {
				t.Errorf("%s part: links should start with MEDI_PUBLIC_URL:\n%s", part, body)
			}
		}
	}

	stdout.Reset()
	code = run([]string{"-project", "medi-prod"}, realEnv(nil), &stdout, &stderr, withFakeForecasts(e))
	if code != 0 || len(google.mail) != 2 || !strings.Contains(stdout.String(), "Sent 0 of 3 invited") || !strings.Contains(stdout.String(), "2 already had today's") {
		t.Fatalf("second run: code %d, %d emails, stdout %q", code, len(google.mail), stdout.String())
	}
	if strings.Contains(stderr.String(), "could not read the units") {
		t.Errorf("the units were not read with the service account:\n%s", stderr.String())
	}
	if strings.Contains(stdout.String()+stderr.String(), "re_secret_key") || strings.Contains(stdout.String()+stderr.String(), "sa-token") {
		t.Fatalf("a secret reached the output")
	}
}

func TestRunGivenARealProjectAndResendFailing_ThenItStopsAfterThreeSendsInARow(t *testing.T) {
	google, e := startFakeGoogle(t)
	google.invited = []string{"a@example.com", "b@example.com", "c@example.com", "d@example.com", "e@example.com"}
	google.resendStatus = http.StatusInternalServerError
	var stdout bytes.Buffer
	code := run([]string{"-project", "medi-prod"}, realEnv(nil), &stdout, io.Discard, withFakeForecasts(e))
	if code != 1 || google.resendCalls != 3 || len(google.claimed) != 0 {
		t.Fatalf("code %d, %d Resend calls, claims %v; want 3 calls and every claim given back", code, google.resendCalls, google.claimed)
	}
	if !strings.Contains(stdout.String(), "5 failed") || !strings.Contains(stdout.String(), "Stopped after 3 failed sends in a row") {
		t.Fatalf("stdout %q", stdout.String())
	}
}
