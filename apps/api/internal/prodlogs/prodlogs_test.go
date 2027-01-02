package prodlogs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC)

// pages is a Source that answers with its pages in turn, and keeps what it was asked.
type pages struct {
	pages  []Page
	err    error
	asked  []Search
	tokens []string
}

func (p *pages) Entries(ctx context.Context, search Search, token string) (Page, error) {
	if _, bounded := ctx.Deadline(); !bounded {
		return Page{}, errors.New("the search has no time limit")
	}
	p.asked, p.tokens = append(p.asked, search), append(p.tokens, token)
	if len(p.asked) > len(p.pages) {
		return Page{}, p.err
	}
	return p.pages[len(p.asked)-1], nil
}

func read(t *testing.T, source Source, query Query) Result {
	t.Helper()
	if query.Service == "" {
		query.Service, query.From = "medi-api", now.Add(-time.Hour)
	}
	result, err := NewReader(source, func() time.Time { return now }).Read(t.Context(), query)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// entries are n plain lines, newest first, a second apart.
func entries(n int) []Entry {
	out := make([]Entry, n)
	for i := range out {
		out[i] = Entry{Time: now.Add(-time.Duration(i) * time.Second), Severity: Info, Text: fmt.Sprintf("line %d", i)}
	}
	return out
}

func texts(result Result) []string {
	out := []string{}
	for _, line := range result.Lines {
		out = append(out, line.Text)
	}
	return out
}

func TestRead_GivenAServiceAndARange_ThenItsLinesNewestFirst(t *testing.T) {
	source := &pages{pages: []Page{{Entries: entries(2), Next: "more"}, {}}}
	result := read(t, source, Query{Service: " Digest", From: now.Add(-48 * time.Hour)})
	if got := texts(result); !slices.Equal(got, []string{"line 0", "line 1"}) || result.Cut || result.Incomplete {
		t.Errorf("got %+v", result)
	}
	if line := result.Lines[0]; !line.Time.Equal(now) || line.Severity != Info {
		t.Errorf("line %+v", line)
	}
	want := Search{Service: Service{Name: "medi-digest", Job: true}, From: now.Add(-48 * time.Hour), To: now}
	if source.asked[0] != want || !slices.Equal(source.tokens, []string{"", "more"}) {
		t.Errorf("asked %+v with the page tokens %q", source.asked, source.tokens)
	}
	if none := read(t, &pages{pages: []Page{{}}}, Query{}); none.Lines == nil || len(none.Lines) != 0 {
		t.Errorf("no lines: %+v, want an empty list", none)
	}
}

func TestRead_GivenMoreThan200Lines_ThenTheNewest200AndCut(t *testing.T) {
	for lines, cut := range map[int]bool{200: false, 201: true} {
		// The last line is on a page of its own.
		source := &pages{pages: []Page{{Entries: entries(lines)[:lines-1], Next: "2"}, {Entries: entries(lines)[lines-1:]}}}
		result := read(t, source, Query{})
		if len(result.Lines) != 200 || result.Lines[199].Text != "line 199" || result.Cut != cut || result.Incomplete {
			t.Errorf("%d lines: %d returned, cut %v, incomplete %v", lines, len(result.Lines), result.Cut, result.Incomplete)
		}
	}
}

func TestRead_GivenASearchThatNeverEnds_ThenItStopsAndSaysItIsIncomplete(t *testing.T) {
	endless := make([]Page, 100)
	for i := range endless {
		endless[i].Next = "more"
	}
	endless[1].Entries = entries(1)
	source := &pages{pages: endless}
	if result := read(t, source, Query{}); !result.Incomplete || result.Cut || len(result.Lines) != 1 || len(source.asked) != maxPages {
		t.Errorf("%+v after %d requests, want incomplete after %d", result, len(source.asked), maxPages)
	}
}

func TestRead_GivenASeverityOrAText_ThenOnlyMatchingLines(t *testing.T) {
	source := func() Source {
		return &pages{pages: []Page{{Entries: []Entry{
			{Severity: Error, Text: "Google says error"},
			{Severity: Info, Text: "level=ERROR but Google says info"},
			{Text: "time=2026-12-31T19:39:00Z level=WARN msg=late"},
			{Fields: map[string]any{"level": "INFO", "msg": "fine"}},
			{Fields: map[string]any{"level": "ERROR+2", "msg": "No Answer", "host": "nws"}},
			{Text: "no level here"},
			{Severity: Warning, Request: &Request{Method: "GET", URL: "https://medi.example.com/areas?secret=late", Status: 404}},
		}}}}
	}
	for _, c := range []struct {
		query Query
		want  []string
	}{
		{Query{MinSeverity: "warning"}, []string{"ERROR", "WARNING", "ERROR", "UNKNOWN", "WARNING"}},
		{Query{MinSeverity: "ERROR"}, []string{"ERROR", "ERROR", "UNKNOWN"}},
		{Query{Text: " no answer "}, []string{"ERROR"}},
		{Query{Text: "NWS"}, []string{"ERROR"}},
		{Query{Text: "late"}, []string{"WARNING"}}, // not the request: its query is hidden
		{Query{Text: "/areas", MinSeverity: "info"}, []string{"WARNING"}},
		{Query{Text: "level", MinSeverity: "error"}, []string{"UNKNOWN"}},
		{Query{Text: "GET /areas?[hidden] 404"}, []string{}},
		{Query{Text: "get /areas 404"}, []string{"WARNING"}}, // as the line is shown
		{Query{Text: `No Answer host="nws"`}, []string{"ERROR"}},
		{Query{Text: "nothing has this"}, []string{}},
	} {
		got := []string{}
		for _, line := range read(t, source(), c.query).Lines {
			got = append(got, line.Severity.String())
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%+v: %q, want %q", c.query, got, c.want)
		}
	}
}

// Cloud Logging looks for the words in a line as it was written, so each must be there too.
func TestWords_GivenTextFromAShownLine_ThenOnlyWordsTheWrittenLineHas(t *testing.T) {
	for text, want := range map[string][]string{
		"no account for [email]": {"no", "account", "for"},
		`late error="Get \"https://api.example.com/v1?[hidden]\": EOF" ok=false status_code=503`: {"late", "Get", "//api.example.com/v1?", "EOF"},
		"GET /areas 500 1.500s":             {"GET", "/areas"},
		`request={"path":"/areas","n":1}`:   {"/areas"},
		`x" OR resource.type="k8s" AND (a)`: {"x", "OR", "k8s", "AND", "a"},
		`stack="one\ntwo"`:                  {"one", "two"},
		"503":                               nil,
		"[ip] station:":                     nil,
	} {
		if got := (Search{Text: text}).Words(); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}
}

func TestLevelWritten_GivenALine_ThenTheLevelItNames(t *testing.T) {
	for text, want := range map[string]Severity{
		`2026/12/31 19:39:00 ERROR no answer`:                Error,
		"\x1b[31m[warn]\x1b[0m slow":                         Warning,
		"Error: no answer":                                   Error,
		" ⨯ Error: no answer":                                Error,
		"panic: runtime error":                               Critical,
		`level="DEBUG" msg="level=ERROR"`:                    Debug,
		"INFO ready":                                         Info,
		"Alert check finished":                               Unknown,
		"Errors: 0":                                          Unknown,
		"the word ERROR in the middle":                       Unknown,
		"2026/12/31 19:39:00 Failed to load config: no file": Unknown,
		"": Unknown,
	} {
		if got := levelWritten(Entry{Text: text}); got != want {
			t.Errorf("%q is %s, want %s", text, got, want)
		}
	}
	if got := levelWritten(Entry{Fields: map[string]any{"message": "WARN late", "level": 30}}); got != Warning {
		t.Errorf("a level in the message of a JSON line is %s", got)
	}
}

func TestRead_GivenAQueryItCantRun_ThenRefusedWithWhatIsAllowedAndNothingAsked(t *testing.T) {
	hour := now.Add(-time.Hour)
	for want, query := range map[string]Query{
		"medi-api, medi-web, medi-digest, medi-alerts, medi-video-forecast, medi-forecast-check, medi-benchmark": {Service: "cloudsql", From: hour},
		"one of medi-api": {Service: `medi-api" OR "x`, From: hour},
		"service must":    {From: hour},
		"from is":         {Service: "api"},
		"at most 48":      {Service: "api", From: now.Add(-48*time.Hour - time.Second)},
		"before it":       {Service: "api", From: now, To: hour},
		"ends before":     {Service: "api", From: now.Add(time.Hour)},
		"DEBUG, INFO":     {Service: "api", From: hour, MinSeverity: "loud"},
		"at most 200":     {Service: "api", From: hour, Text: strings.Repeat("é", 201)},
		"one line":        {Service: "api", From: hour, Text: "a\nb"},
	} {
		source := &pages{}
		_, err := NewReader(source, func() time.Time { return now }).Read(t.Context(), query)
		var refused *QueryError
		if !errors.As(err, &refused) || !strings.Contains(err.Error(), want) || len(source.asked) != 0 {
			t.Errorf("%+v: %v after %d requests, want a refusal with %q and none", query, err, len(source.asked), want)
		}
	}
}

func TestRead_GivenTheSourceFailsLater_ThenItsErrorAndNoHalfAnswer(t *testing.T) {
	source := &pages{pages: []Page{{Entries: entries(3), Next: "2"}}, err: ErrNoAccess}
	result, err := NewReader(source, func() time.Time { return now }).Read(t.Context(), Query{Service: "web", From: now})
	if !errors.Is(err, ErrNoAccess) || result.Lines != nil {
		t.Errorf("%+v, %v", result, err)
	}
}

func TestRead_GivenALongLine_ThenCutAndStillFoundByItsEnd(t *testing.T) {
	source := &pages{pages: []Page{{Entries: []Entry{{Text: strings.Repeat("é ", 3000) + "end"}}}}}
	if got := texts(read(t, source, Query{Text: "end"})); len(got) != 1 || len([]rune(got[0])) != maxLine+len(" [line cut]") || !strings.HasSuffix(got[0], " [line cut]") {
		t.Errorf("got %d lines", len(got))
	}
}

// A service or job added to infra/prod must be added to Services too.
func TestServices_GivenInfraProd_ThenEveryCloudRunServiceAndJobIsThere(t *testing.T) {
	files, err := filepath.Glob("../../../../infra/prod/*.tf")
	if err != nil || len(files) == 0 {
		t.Fatalf("no Terraform files: %v", err)
	}
	resource := regexp.MustCompile(`(?m)^resource "google_cloud_run_v2_(service|job)" "\w+" \{\n(?:[^}\n].*\n)*?\s*name\s*=\s*"([^"]+)"`)
	var found []Service
	for _, file := range files {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range resource.FindAllStringSubmatch(string(text), -1) {
			found = append(found, Service{Name: m[2], Job: m[1] == "job"})
		}
	}
	byName := func(a, b Service) int { return strings.Compare(a.Name, b.Name) }
	slices.SortFunc(found, byName)
	if want := slices.SortedFunc(slices.Values(Services), byName); !slices.Equal(found, want) {
		t.Errorf("infra/prod has %+v, Services has %+v", found, want)
	}
}
