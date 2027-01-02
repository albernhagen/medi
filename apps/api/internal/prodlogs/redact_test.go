package prodlogs

import (
	"encoding/json"
	"strings"
	"testing"
)

// Made up: the form of Medi's own codes and tokens.
const madeUpToken = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"

func TestClean_GivenSomethingPrivate_ThenHiddenAndTheRestStays(t *testing.T) {
	for _, c := range []struct{ name, text, want string }{
		{"email", "sent to bob.o'neil+snow@mail.example.co.uk, done", "sent to [email], done"},
		{"email in quotes", `no account for \"bob@example.com\"`, `no account for \"[email]\"`},
		{"email with a name in quotes", `to "Bob Smith"@example.com`, "to [email]"},
		{"email as a field", "level=INFO to=bob@example.com n=1", "level=INFO to=[email] n=1"},
		{"email in a path", "/invites/bob%40example.com failed", "/invites/[email] failed"},
		{"email with letters that aren't English", "jörg@bücher.example wrote", "[email] wrote"},
		{"email with an invisible character", "bob\u200b@exam\u200bple.com", "[email]"},
		{"email in color", "bob\x1b[31m@example.com", "[email]"},

		{"query of an address", "GET https://medi.example.com/sign-in/callback?code=4/0Ab&state=xyz failed", "GET https://medi.example.com/sign-in/callback?[hidden] failed"},
		{"query inside quotes", `error="Get \"https://api.example.com/v1?q=a\": EOF"`, `error="Get \"https://api.example.com/v1?[hidden] EOF"`},
		{"query with quotes in it", `GET /x?q=\"a\"&name=b done`, "GET /x?[hidden] done"},
		{"query without an address", "redirect ?code=abc1 now", "redirect ?[hidden] now"},
		{"form", "body grant_type=refresh&refresh_token=abc", "body [hidden]"},

		{"header", "Cookie: medi_session=abc; medi_refresh=def", "[request header]"},
		{"header in the middle", "got User-Agent: Mozilla/5.0 (X11)", "got [request header]"},
		{"header that is a word", "Host: medi.example.com", "[request header]"},
		{"header as Node prints it", "  'x-forwarded-for': '203.0.113.7',", "  [request header]"},
		{"headers of Go", "request map[Accept:[*/*] Host:[medi.example.com]] failed", "request map[[request header]"},
		{"headers of JSON", `{"headers":{"host":"medi.example.com"}}`, `{"[request header]`},
		{"headers of JSON in quotes", `body={\"headers\":{\"user-agent\":\"Mozilla/5.0\",\"authorization\":\"ApiKey abc123\"}}`, `body={\"[request header]`},
		{"headers of JSON in quotes twice", `body={\\\"headers\\\":{\\\"host\\\":\\\"medi.example.com\\\"}}`, `body={\\\"[request header]`},
		{"a header of JSON in quotes", `sent {\"authorization\":\"ApiKey abc123\"}`, `sent {\[request header]`},
		{"a header that is a word, of Go in quotes", `sent {\"Host\":[\"medi.example.com\"]}`, `sent {\[request header]`},
		{"a header that is a word, in quotes", `\"host\": \"medi.example.com\"`, "[request header]"},
		{"dump of a request", "GET / HTTP/1.1\r\nHost: medi.example.com\r\nAuthorization: Bearer abc\r\n\r\nend", "GET / HTTP/1.1 \n[request header]\n[request header]\n \nend"},

		{"IPv4", "from 203.0.113.7:443", "from [ip]:443"},
		{"IPv6", "from [2001:db8::1]:443 and 2001:db8:0:0:0:0:0:1: refused", "from [[ip]]:443 and [ip]: refused"},
		{"IPv6 of an IPv4", "ip:::ffff:203.0.113.7.", "ip:[ip]."},

		{"Medi's token", "token lookup of " + madeUpToken + " failed", "token lookup of [hidden] failed"},
		{"web token", "got eyJhbGciOi.eyJzdWIi.c2ln here", "got [hidden] here"},
		{"bearer", "sent bearer abc123 on", "sent bearer [hidden] on"},
		{"named secret", `refresh_token="a b" apiKey: k1 password='p w'`, "refresh_token=[hidden] apiKey: [hidden] password=[hidden]"},
		{"secret in JSON", `{"idToken":"abcdef","n":1}`, `{"idToken":[hidden],"n":1}`},
		{"secret in JSON in quotes", `body="{\"access_token\":\"abcdef\",\"n\":1}"`, `body="{\"access_token\":[hidden],\"n\":1}"`},
		{"sign-in code", "code=x7Yq2 auth_code: 123456 code: 4/0AbC", "code=[hidden] auth_code: [hidden] code: [hidden]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := clean(c.text); got != c.want {
				t.Errorf("clean(%q)\n got %q\nwant %q", c.text, got, c.want)
			}
		})
	}
}

// What hides too much is no use either: these are the kinds of lines Medi writes.
func TestClean_GivenAnOrdinaryLine_ThenUnchanged(t *testing.T) {
	for _, text := range []string{
		`time=2026-12-31T19:39:00.000-07:00 level=INFO msg="open-meteo weighted calls used today" used=812.5 cap=8000`,
		"could not read the token: connection refused",
		"get access token: context deadline exceeded",
		"[session] could not renew a session: fetch failed",
		"sign-in answered with code=not_invited and status code: 503",
		"rpc error: code = DeadlineExceeded desc = late",
		"  code: 'ECONNREFUSED',",
		"  code: 'UND_ERR_CONNECT_TIMEOUT'",
		"code=ERR_HTTP2_STREAM_CANCEL",
		`{"code":"PERMISSION_DENIED"}`,
		"input_tokens=1000 output_tokens=200 state=Colorado",
		"lost connection: timeout",
		"why? and/or? either way",
		"goroutine 12 [running]: medi/internal/weather.NewProbabilityServiceWithProvider(...)",
		"/app/internal/weather/service.go:412 +0x1f",
		"github.com/gin-gonic/gin@v1.10.0/recovery.go:102",
		"station 713:CO:SNTL at 19:39:00",
	} {
		if got := clean(text); got != text {
			t.Errorf("clean(%q) = %q", text, got)
		}
	}
}

func TestShow_GivenARequestLine_ThenOnlyMethodPathStatusAndDuration(t *testing.T) {
	text := show(Entry{Request: &Request{Method: "GET", URL: "https://medi.example.com/places/bob%40example.com/a%3Fcode=1?latitude=39.1&token=abc#top", Status: 200, Duration: 123456789}})
	if want := "GET /places/[email]/a?[hidden] 200 0.123s"; text != want {
		t.Errorf("got %q, want %q", text, want)
	}
	if text := show(Entry{Request: &Request{Method: "GET", URL: "https://medi.example.com/%zz?code=1", Status: 400}}); text != "GET [hidden] 400" {
		t.Errorf("an address that can't be read: %q", text)
	}
}

func TestShow_GivenAJSONLineWithAnErrorName_ThenShown(t *testing.T) {
	for _, name := range []string{"ECONNREFUSED", "PERMISSION_DENIED"} {
		if got, want := show(Entry{Fields: map[string]any{"code": name}}), "code="+name; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestShow_GivenAJSONLine_ThenTheMessageThenItsFieldsWithoutWhatIsPrivate(t *testing.T) {
	decoder := json.NewDecoder(strings.NewReader(`{
		"time": "2026-12-31T19:39:00Z", "level": "ERROR", "msg": "no answer for bob@example.com",
		"error": "Get \"https://api.example.com/v1?key=abc\": EOF", "status_code": 503, "cost": 12.5, "ok": false, "none": null,
		"remoteIp": "203.0.113.7", "user_agent": "Mozilla", "x-trace": "abc", "session": "abc", "idToken": 123456, "input_tokens": 1000,
		"code": "x7Yq2", "query": "bob's house", "bob@example.com": 1,
		"request": {"headers": {"Host": "medi.example.com"}, "path": "/areas", "to": ["bob@example.com", "all"]}
	}`))
	decoder.UseNumber()
	var fields map[string]any
	if err := decoder.Decode(&fields); err != nil {
		t.Fatal(err)
	}
	text := show(Entry{Fields: fields})
	want := `no answer for [email] [email]=1 code=[hidden] cost=12.5 error="Get \"https://api.example.com/v1?[hidden]\": EOF" ` +
		`idToken=[hidden] input_tokens=1000 none=null ok=false query=[hidden] remoteIp=[ip] ` +
		`request={"headers":"[hidden]","path":"/areas","to":["[email]","all"]} session=[hidden] status_code=503 user_agent=[hidden] x-trace=[hidden]`
	if text != want {
		t.Errorf("got\n%s\nwant\n%s", text, want)
	}
}
