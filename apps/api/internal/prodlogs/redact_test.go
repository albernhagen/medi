package prodlogs

import (
	"strings"
	"testing"
)

// A made-up code of the length Medi's own have: 43 characters.
const code = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"

func TestRedact_GivenSomethingPrivate_ThenItIsReplaced(t *testing.T) {
	for in, want := range map[string]string{
		// Email addresses.
		"sent to friend@example.com.":                "sent to [email].",
		"email=First.Last+ski@mail.example.co.uk ok": "email=[email] ok",
		`{"email":"o'brien@example.com"}`:            `{"email":"[email]"}`,
		"<friend@example.com>, mailto:b@example.org": "<[email]>, mailto:[email]",
		"GET /people/friend%40example.com/areas":     "GET /people/[email]/areas",
		"GET /people/friend%2540example.com":         "GET /people/[email]",
		"josé@exämple.com and a@b.xn--p1ai":          "[email] and [email]",
		"friend\u200b@exam\u00adple.com":             "[email]",
		// URLs lose the query and fragment.
		`Get "https://api.example.com/v1?lat=39.8&key=abc": timeout`: `Get "https://api.example.com/v1?[removed]": timeout`,
		`msg="Get \"https://api.example.com/v1?key=abc\": timeout"`:  `msg="Get \"https://api.example.com/v1?[removed]\": timeout"`,
		`{"u":"/connect?a=b\u0026code=xyz","n":1}`:                   `{"u":"/connect?[removed]","n":1}`,
		"/connect?next=https://a.example/x?code=1 done":              "/connect?[removed] done",
		"/sign-in%3Fcode%3Dabc%3Fx":                                  "/sign-in?[removed]",
		"/callback#access_token=abc":                                 "/callback?[removed]",
		"query ?code=abc&state=def end":                              "query ?[removed] end",
		// Headers lose the rest of the line, and only of that line.
		"Authorization: Basic abc def\nnext":              "Authorization: [removed]\nnext",
		`{"cookie":"medi_session=abc; b=c","status":500}`: `{"cookie": [removed]`,
		"headers=map[Accept:[a] Cookie:[b c]]":            "headers= [removed]",
		"X-Forwarded-For: 203.0.113.7, 10.0.0.1":          "X-Forwarded-For: [removed]",
		"user-agent=Mozilla/5.0 (X11)":                    "user-agent= [removed]",
		// Tokens, keys and codes.
		"got bearer abc.def-ghi, then":                                "got Bearer [removed], then",
		"token eyJhbGciOi.eyJzdWIi.c2ln- refused":                     "token [removed] refused",
		"access_token=abc&refresh_token=def medi_session=abc":         "access_token=[removed]&refresh_token=[removed] medi_session=[removed]",
		`{"idToken":"abc","clientSecret": "def","n":1}`:               `{"idToken":"[removed]","clientSecret": "[removed]","n":1}`,
		"x_goog_api_key=abc password: hunter2":                        "x_goog_api_key=[removed] password: [removed]",
		"code=4f0AbCdEfGh12 code_verifier=abc":                        "code=[removed] code_verifier=[removed]",
		"refused " + code + " today":                                  "refused [removed] today",
		"key sk-ant-api03-abcdefgh AIzaSyAbcdefghij 1//0gabcdefghijk": "key [removed] [removed] [removed]",
		// IP addresses.
		"from 203.0.113.7:443 and [2001:db8::1]:443":    "from [ip]:443 and [[ip]]:443",
		"addr:2001:db8::1: refused; ::ffff:203.0.113.7": "addr:[ip]: refused; [ip]",
		"peer 2001:db8:0:0:0:0:0:1:443 gone":            "peer [ip]:443 gone",
		"from 10.10.10.11,10.10.10.12":                  "from [ip],[ip]",
		// Coordinates of a place.
		`msg="failed to get snow depth" latitude=39.6403 longitude=-105.8719 error=timeout`: `msg="failed to get snow depth" latitude=[removed] longitude=[removed] error=timeout`,
		`{"Latitude":40,"longitude": "-1.05e+02","n":1}`:                                    `{"Latitude":[removed],"longitude": "[removed]","n":1}`,
		"no time zone for coordinates lat=39.640300, lon=-105.871900":                       "no time zone for coordinates lat=[removed], lon=[removed]",
		"could not store the history point=3964_-10587 error=timeout":                       "could not store the history point=[removed] error=timeout",
		`Get "https://api.example.com/points/39.640300,-105.871900": timeout`:               `Get "https://api.example.com/points/[removed]": timeout`,
		"GET /summaries/39.6403_-105.8719 and /points/39.6403%2C-105.8719":                  "GET /summaries/[removed] and /points/[removed]",
	} {
		if got := Redact(in); got != want {
			t.Errorf("%q\n got %q\nwant %q", in, got, want)
		}
	}
}

func TestRedact_GivenWhatTheLogsAreReadFor_ThenItStays(t *testing.T) {
	for _, line := range []string{
		"firestore access token: metadata server answered 403",
		"could not check a sign-in for Claude error=firestore answered 503",
		"status_code=404 code=not_invited exit code: 1 code: DEADLINE_EXCEEDED",
		"Claude call model=claude-haiku-5-5 input_tokens=1234 output_tokens=200",
		"time=2026-12-31T12:30:45.123-07:00 level=WARN msg=late",
		"medi-api-00042-abc started on :8080 in 12:30:45",
		"/home/app/gin@v1.10.0/context.go:185 +0x2c",
		"Container called exit(1). What went wrong?",
		"water history backfill: ran points=12 took 1.25s, 2.5 a point; too long: 30s, flat=3",
		"no_station_within_fifty_miles_of_the_place_that_was_asked_for",
	} {
		if got := Redact(line); got != line {
			t.Errorf("%q became %q", line, got)
		}
	}
}

// The API writes the point of a failed lookup as two numbers (MEDI-904).
func TestEntryLine_GivenTheCoordinatesOfALookup_ThenTheyAreReplacedAtAnyDepth(t *testing.T) {
	line := Entry{Fields: map[string]any{
		"msg": "nothing at a point for Claude could be read", "latitude": 39.6403, "longitude": -105.8719, "error": "timeout",
		"place": map[string]any{"latitude": 39.6403, "longitude": -105.8719, "elevation_ft": 11990.0},
	}}.line()
	want := `nothing at a point for Claude could be read error=timeout latitude=[removed] longitude=[removed] ` +
		`place={"elevation_ft":11990,"latitude":[removed],"longitude":[removed]}`
	if line.Text != want {
		t.Errorf("\n got %q\nwant %q", line.Text, want)
	}
}

func TestEntryLine_GivenAStructuredLine_ThenPrivateFieldsAreReplacedAtAnyDepth(t *testing.T) {
	line := Entry{Fields: map[string]any{
		"time": "2026-12-31T12:00:00Z", "level": "WARN", "msg": "could not reach friend@example.com", "attempt": 2.0, "input_tokens": 7.0,
		"url":    "https://api.example.com/v1?a=1&code=secret-1",
		"token":  "secret-2",
		"client": map[string]any{"remoteIp": "secret-3", "headers": []any{map[string]any{"name": "secret-4"}, "secret-5"}, "ok": true, "sessionToken": "secret-6"},
	}}.line()
	want := `could not reach [email] attempt=2 client={"headers": [removed]`
	if !strings.HasPrefix(line.Text, want) || strings.Contains(line.Text, "secret-") || line.Severity != Warning {
		t.Errorf("%s %q, want it to start with %q", line.Severity, line.Text, want)
	}
	line = Entry{Fields: map[string]any{"message": map[string]any{"password": "secret-1", "a": "b"}, "z": "?q=1&r=<2>", "n": 1.0}}.line()
	if line.Text != `{"a":"b","password":"[removed]"} n=1 z=?[removed]` || line.Severity != Unknown {
		t.Errorf("%s %q", line.Severity, line.Text)
	}
}
