package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/api/option"

	"medi/internal/alerts/alertcheck"
	"medi/internal/auth/firestoreinvites/invitestest"
)

type fakeChecker struct {
	report alertcheck.Report
	err    error
}

func (f fakeChecker) Run(context.Context) (alertcheck.Report, error) { return f.report, f.err }

// demoEnv and realEnv are every setting a project needs, with changes on top.
func demoEnv(change map[string]string) func(string) string {
	return env(map[string]string{"FIRESTORE_EMULATOR_HOST": "127.0.0.1:8081", "FIREBASE_AUTH_EMULATOR_HOST": "127.0.0.1:9099",
		"MEDI_APP_USERAGENT": "medi-test"}, change)
}

func realEnv(change map[string]string) func(string) string {
	return env(map[string]string{"MEDI_AUTH_PROJECTID": "medi-prod", "MEDI_RESEND_APIKEY": "re_secret_key", "MEDI_DIGEST_FROM": "Medi <digest@medi.example>",
		"MEDI_PUBLIC_URL": "https://medi.example/", "MEDI_APP_USERAGENT": "medi-test"}, change)
}

func env(vars, change map[string]string) func(string) string {
	return func(k string) string {
		if v, ok := change[k]; ok {
			return v
		}
		return vars[k]
	}
}

func TestRun_GivenABadSetting_ThenNothingRunsAndTheSettingIsNamedWithoutItsValue(t *testing.T) {
	demo, prod := []string{"-project", "demo-medi"}, []string{"-project", "medi-prod"}
	for name, c := range map[string]struct {
		args   []string
		getenv func(string) string
		want   string
		value  string
	}{
		"no project":              {nil, demoEnv(nil), "-project is required", ""},
		"a stray word":            {append(demo, "now"), demoEnv(nil), "usage", ""},
		"no user agent":           {demo, demoEnv(map[string]string{"MEDI_APP_USERAGENT": ""}), "MEDI_APP_USERAGENT", ""},
		"demo, no emulator":       {demo, demoEnv(map[string]string{"FIRESTORE_EMULATOR_HOST": ""}), "FIRESTORE_EMULATOR_HOST", ""},
		"demo with a Resend key":  {demo, demoEnv(map[string]string{"MEDI_RESEND_APIKEY": "re_x"}), "MEDI_RESEND_APIKEY is set", "re_x"},
		"bad cutoff":              {demo, demoEnv(map[string]string{"MEDI_DIGEST_SCHEDULE_END": "7:30am"}), "MEDI_DIGEST_SCHEDULE_END", "7:30am"},
		"midnight cutoff":         {demo, demoEnv(map[string]string{"MEDI_DIGEST_SCHEDULE_END": "00:00"}), "MEDI_DIGEST_SCHEDULE_END", ""},
		"demo, bad address":       {demo, demoEnv(map[string]string{"MEDI_PUBLIC_URL": "medi.example"}), "MEDI_PUBLIC_URL", "medi.example"},
		"real on the emulator":    {prod, realEnv(map[string]string{"FIRESTORE_EMULATOR_HOST": "10.0.0.9:1"}), "FIRESTORE_EMULATOR_HOST", "10.0.0.9"},
		"real with -smtp":         {append(prod, "-smtp", "127.0.0.1:1025"), realEnv(nil), "-smtp", ""},
		"real, other project":     {prod, realEnv(map[string]string{"MEDI_AUTH_PROJECTID": "medi-other"}), "MEDI_AUTH_PROJECTID", "medi-other"},
		"real, no Resend key":     {prod, realEnv(map[string]string{"MEDI_RESEND_APIKEY": ""}), "MEDI_RESEND_APIKEY", ""},
		"real, bad sender":        {prod, realEnv(map[string]string{"MEDI_DIGEST_FROM": "nobody"}), "MEDI_DIGEST_FROM", "nobody"},
		"real, http address":      {prod, realEnv(map[string]string{"MEDI_PUBLIC_URL": "http://medi.example"}), "MEDI_PUBLIC_URL", "http://medi.example"},
		"real, no address":        {prod, realEnv(map[string]string{"MEDI_PUBLIC_URL": ""}), "MEDI_PUBLIC_URL", ""},
		"not a project ID at all": {[]string{"-project", "Medi_Prod"}, realEnv(nil), "-project is neither", ""},
	} {
		var out bytes.Buffer
		opened := false
		code := run(c.args, c.getenv, &out, &out, func(settings) (checker, error) { opened = true; return fakeChecker{}, nil })
		if code != 2 || opened || !strings.Contains(out.String(), c.want) {
			t.Errorf("%s: code %d, opened %v, output %q", name, code, opened, out.String())
		}
		if c.value != "" && strings.Contains(out.String(), c.value) || strings.Contains(out.String(), "re_secret_key") {
			t.Errorf("%s: the output shows a value: %q", name, out.String())
		}
	}
}

func TestRun_GivenHowTheCheckWent_ThenItsExitCodeAndLine(t *testing.T) {
	for name, c := range map[string]struct {
		checker fakeChecker
		code    int
		line    string
	}{
		"sent":     {fakeChecker{report: alertcheck.Report{Emails: 1, Notifications: 2}}, 0, "1 emails, 2 notifications, 0 stopped by a daily cap, 0 failed."},
		"capped":   {fakeChecker{report: alertcheck.Report{Capped: 1}}, 0, "1 stopped by a daily cap"},
		"failed":   {fakeChecker{report: alertcheck.Report{Failed: 1}}, 1, "1 failed"},
		"no start": {fakeChecker{err: errors.New("read the invite list")}, 1, "0 emails"},
	} {
		var out bytes.Buffer
		var got settings
		code := run([]string{"-project", "medi-prod"}, realEnv(map[string]string{"MEDI_DIGEST_SCHEDULE_END": "08:15"}), &out, io.Discard,
			func(s settings) (checker, error) { got = s; return c.checker, nil })
		if code != c.code || !strings.Contains(out.String(), c.line) {
			t.Errorf("%s: code %d, output %q", name, code, out.String())
		}
		if got.portal != "https://medi.example" || got.from != "Medi <digest@medi.example>" || got.cutoff != 8*time.Hour+15*time.Minute {
			t.Errorf("settings %+v", got)
		}
	}
	code := run([]string{"-project", "demo-medi", "-smtp", "smtp.gmail.com:587"}, demoEnv(nil), io.Discard, io.Discard,
		func(s settings) (checker, error) { return open(s, endpoints{}) })
	if code != 2 {
		t.Errorf("a mail server that is not local: code %d, want 2", code)
	}
}

// refusing answers 503 to every host but one and notes which were called.
type refusing struct {
	next http.RoundTripper
	but  string
	mu   sync.Mutex
	seen map[string]bool
}

func (r *refusing) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host == r.but {
		return r.next.RoundTrip(req)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen[req.URL.Host] = true
	return &http.Response{StatusCode: http.StatusServiceUnavailable, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
}

// TestOpen_GivenARealProject_ThenItAsksOnlyTheCentersAndWeatherServices runs the real wiring against fakes of
// Google, with every other host refusing: neither the area's avalanche forecast nor its weather warnings can be
// read, so nothing is sent, and the only outside hosts called are avalanche.org's and, for the US area and the
// Canadian one, each country's weather service.
func TestOpen_GivenARealProject_ThenItAsksOnlyTheCentersAndWeatherServices(t *testing.T) {
	const docs = "/v1/projects/medi-prod/databases/(default)/documents"
	host := invitestest.Start(t, &invitestest.Server{Invited: func() []string { return []string{"friend@example.com"} }},
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/token":
				_, _ = io.WriteString(w, `{"access_token":"sa-token","expires_in":3600,"token_type":"Bearer"}`)
			case "/v1/projects/medi-prod/accounts:lookup":
				_, _ = io.WriteString(w, `{"users":[{"localId":"uid-1","email":"friend@example.com"}]}`)
			case docs + "/users/uid-1/areas":
				const warned = `"alertChoices":{"mapValue":{"fields":{"weatherWarning":{"mapValue":{"fields":{"email":{"booleanValue":true}}}}}}}`
				const warnedOnly = `"alertChoices":{"mapValue":{"fields":{"weatherWarning":{"mapValue":{"fields":{"email":{"booleanValue":true}}}},` +
					`"danger":{"mapValue":{"fields":{"phone":{"booleanValue":false}}}},"avalancheWarning":{"mapValue":{"fields":{"phone":{"booleanValue":false}}}}}}}`
				_, _ = io.WriteString(w, `{"documents":[{"name":"x/users/uid-1/areas/A1","fields":{"name":{"stringValue":"Red Mountain Pass"},
					"latitude":{"doubleValue":37.9},"longitude":{"doubleValue":-107.7},"createdAt":{"timestampValue":"2026-12-01T00:00:00Z"},`+warned+`}},
					{"name":"x/users/uid-1/areas/A2","fields":{"name":{"stringValue":"Rogers Pass"},
					"latitude":{"doubleValue":51.3},"longitude":{"doubleValue":-117.52},"createdAt":{"timestampValue":"2026-12-02T00:00:00Z"},`+warnedOnly+`}}]}`)
			default:
				t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
			}
		}))
	outside := &refusing{next: http.DefaultTransport, but: host, seen: map[string]bool{}}
	http.DefaultTransport = outside
	t.Cleanup(func() { http.DefaultTransport = outside.next })

	var out, log bytes.Buffer
	url := "http://" + host
	code := run([]string{"-project", "medi-prod"}, realEnv(nil), &out, &log, func(s settings) (checker, error) {
		s.now = func() time.Time { return time.Date(2026, 12, 30, 16, 0, 0, 0, time.UTC) } // 09:00 in Colorado
		return open(s, endpoints{metadata: url + "/token", firestore: url + "/v1/", identity: url, resend: url + "/emails",
			invites: []option.ClientOption{invitestest.Client(t, host)}})
	})
	if code != 1 || !strings.Contains(out.String(), "0 emails, 0 notifications, 0 stopped by a daily cap, 3 failed.") {
		t.Errorf("code %d, output %q, log:\n%s", code, out.String(), log.String())
	}
	centers := 0
	for called := range outside.seen {
		if strings.HasSuffix(called, "avalanche.org") {
			centers++
		} else if called != "api.weather.gov" && called != "api.weather.gc.ca" {
			t.Errorf("the check called %s", called)
		}
	}
	if centers == 0 || len(outside.seen) != centers+2 {
		t.Errorf("the check asked %v, want an avalanche center and both weather services", outside.seen)
	}
	if strings.Contains(log.String(), "re_secret_key") || strings.Contains(log.String(), "friend@") {
		t.Errorf("the log holds a secret or an address:\n%s", log.String())
	}
}
