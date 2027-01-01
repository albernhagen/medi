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

var logsNow = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

// pages is a Source that answers with the given pages in turn, and then with the last one again.
type pages struct {
	pages []Page
	err   error
	asked []Search
	// then runs after each request.
	then func()
}

func (p *pages) Page(_ context.Context, search Search) (Page, error) {
	p.asked = append(p.asked, search)
	if p.then != nil {
		p.then()
	}
	if p.err != nil {
		return Page{}, p.err
	}
	return p.pages[min(len(p.asked), len(p.pages))-1], nil
}

// texts is n plain entries a minute apart, newest first, the first of them from minutes ago.
func texts(from, n int, text string) []Entry {
	var out []Entry
	for i := range n {
		out = append(out, Entry{Time: logsNow.Add(-time.Duration(from+i) * time.Minute), Text: fmt.Sprintf("%s %d", text, from+i)})
	}
	return out
}

func day() Query {
	return Query{Service: "medi-api", Start: logsNow.Add(-24 * time.Hour), End: logsNow}
}

func read(t *testing.T, source Source, q Query) Result {
	t.Helper()
	got, err := NewReader(source, func() time.Time { return logsNow }).Read(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestRead_GivenMoreThan200Matches_ThenTheNewest200AndCut(t *testing.T) {
	source := &pages{pages: []Page{{Entries: texts(0, 150, "a"), Next: "2"}, {Entries: texts(150, 51, "a"), Next: "3"}}}
	got := read(t, source, day())
	if len(got.Lines) != MaxLines || !got.Cut || got.Incomplete || got.Lines[0].Text != "a 0" || got.Lines[199].Text != "a 199" {
		t.Errorf("%d lines, cut %v, incomplete %v", len(got.Lines), got.Cut, got.Incomplete)
	}
	if len(source.asked) != 2 || source.asked[1].PageToken != "2" || source.asked[1].Start != day().Start || source.asked[1].Service != source.asked[0].Service {
		t.Errorf("asked %+v", source.asked)
	}
	got = read(t, &pages{pages: []Page{{Entries: texts(0, 200, "a")}}}, day())
	if len(got.Lines) != 200 || got.Cut || got.Incomplete {
		t.Errorf("exactly 200: %d lines, cut %v, incomplete %v", len(got.Lines), got.Cut, got.Incomplete)
	}
}

func TestRead_GivenTheSearchStopsEarly_ThenIncomplete(t *testing.T) {
	// An empty page with a token is Google saying that it isn't done.
	source := &pages{pages: []Page{{Next: "2"}, {Entries: texts(3, 1, "a")}}}
	if got := read(t, source, day()); len(got.Lines) != 1 || got.Incomplete {
		t.Errorf("an empty first page: %+v", got)
	}
	source = &pages{pages: []Page{{Entries: texts(5, 1, "a"), Next: "more"}, {Next: "more"}}}
	got := read(t, source, day())
	if !got.Incomplete || got.Cut || len(source.asked) != maxPages || !got.SearchedBackTo.Equal(logsNow.Add(-5*time.Minute)) {
		t.Errorf("out of pages: %+v after %d requests", got, len(source.asked))
	}
	now := logsNow
	source = &pages{pages: []Page{{Next: "more"}}, then: func() { now = now.Add(pagingTime/2 + time.Second) }}
	got, err := NewReader(source, func() time.Time { return now }).Read(t.Context(), day())
	if err != nil || !got.Incomplete || len(source.asked) != 2 || !got.SearchedBackTo.IsZero() {
		t.Errorf("out of time: %+v, %v after %d requests", got, err, len(source.asked))
	}
}

func TestRead_GivenATextFilter_ThenItIsPlainTextAndNeverAsked(t *testing.T) {
	entries := []Entry{
		{Text: `Say "hi" OR severity>=ERROR`}, {Text: "nothing here"}, {Text: "Zone A* failed (twice)"}, {Text: "sent to friend@example.com"},
		{Request: &Request{Method: "GET", URL: "https://medi.example.com/forecast?secret=1", Status: 503, Duration: 35 * time.Millisecond}},
	}
	for filter, want := range map[string]string{
		`"HI" or severity>=error`:   entries[0].Text,
		"a* FAILED (":               entries[2].Text,
		" GET /forecast 503 35 ms ": "GET /forecast 503 35 ms",
		`" OR resource.type:"`:      "",
		".*":                        "",
		"friend@example.com":        "",
		"secret":                    "",
	} {
		source := &pages{pages: []Page{{Entries: entries}}}
		q := day()
		q.Text = filter
		var got []string
		for _, line := range read(t, source, q).Lines {
			got = append(got, line.Text)
		}
		if strings.Join(got, "|") != want {
			t.Errorf("%q found %q, want %q", filter, got, want)
		}
		if asked := fmt.Sprintf("%+v", source.asked); strings.Contains(asked, strings.TrimSpace(filter)) {
			t.Errorf("%q was sent on: %s", filter, asked)
		}
	}
}

func TestRead_GivenASeverity_ThenCloudLoggingsFirstThenTheLinesOwn(t *testing.T) {
	entries := []Entry{
		{Severity: Error, Text: "level=DEBUG msg=a"},
		{Text: `time=2026-12-31T12:00:00.000Z level=WARN msg=b`},
		{Text: `time=2026-12-31T12:00:00.000Z level=INFO msg="c level=ERROR"`},
		{Text: "[ERROR] d"}, {Text: "FATAL: e"}, {Text: "Errors are words: f"},
		{Fields: map[string]any{"level": "ERROR+2", "msg": "g"}}, {Fields: map[string]any{"level": "DEBUG", "msg": "h"}},
		{Fields: map[string]any{"level": 30.0, "msg": "i"}},
		{Severity: Info, Request: &Request{Method: "GET", URL: "/"}},
	}
	all := []Severity{Error, Warning, Info, Error, Critical, Unknown, Error, Debug, Unknown, Info}
	for lowest, want := range map[string][]Severity{
		"": all, "Warn": {Error, Warning, Error, Critical, Unknown, Error, Unknown}, "ERROR": {Error, Error, Critical, Unknown, Error, Unknown},
	} {
		source := &pages{pages: []Page{{Entries: entries}}}
		q := day()
		q.MinSeverity = lowest
		var got []Severity
		for _, line := range read(t, source, q).Lines {
			got = append(got, line.Severity)
		}
		if !slices.Equal(got, want) || source.asked[0].MinSeverity != ParseSeverity(lowest) {
			t.Errorf("%q: %v, want %v; asked %v", lowest, got, want, source.asked[0].MinSeverity)
		}
	}
}

func TestRead_GivenAWrongQuery_ThenWhatIsAllowedAndNoRequest(t *testing.T) {
	for want, change := range map[string]func(*Query){
		"service must be one of medi-api, medi-web": func(q *Query) { q.Service = `medi-api" OR resource.type="gce_instance` },
		"medi-video-forecast":                       func(q *Query) { q.Service = "" },
		"at most 48 hours apart":                    func(q *Query) { q.Start = q.End.Add(-MaxRange - time.Second) },
		"end must not be before start":              func(q *Query) { q.End = q.Start.Add(-time.Second) },
		"text must be at most 200 characters":       func(q *Query) { q.Text = strings.Repeat("a", 201) },
		"debug, info, notice, warning, error":       func(q *Query) { q.MinSeverity = "loud" },
	} {
		source, q := &pages{}, day()
		change(&q)
		_, err := NewReader(source, time.Now).Read(t.Context(), q)
		var invalid *InvalidQueryError
		if !errors.As(err, &invalid) || !strings.Contains(err.Error(), want) || len(source.asked) != 0 {
			t.Errorf("%v after %d requests, want %q", err, len(source.asked), want)
		}
	}
	q := day()
	q.Start = q.End.Add(-MaxRange)
	read(t, &pages{pages: []Page{{}}}, q)
}

func TestRead_GivenTheSourceFailsOnAnyPage_ThenItsErrorAndNoLines(t *testing.T) {
	source := &pages{pages: []Page{{Entries: texts(0, 1, "a"), Next: "2"}}}
	source.then = func() {
		if len(source.asked) == 2 {
			source.err = ErrUnavailable
		}
	}
	got, err := NewReader(source, time.Now).Read(t.Context(), day())
	if !errors.Is(err, ErrUnavailable) || got.Lines != nil {
		t.Errorf("%+v, %v", got, err)
	}
}

func TestRead_GivenASearchThatIsRunning_ThenTheNextOneWaitsItsTurn(t *testing.T) {
	reader := NewReader(&pages{pages: []Page{{}}}, time.Now)
	reader.turn <- struct{}{}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := reader.Read(ctx, day()); !errors.Is(err, ErrUnavailable) {
		t.Errorf("%v, want ErrUnavailable", err)
	}
	<-reader.turn
	for range 2 {
		if _, err := reader.Read(t.Context(), day()); err != nil {
			t.Errorf("after it: %v", err)
		}
	}
}

func TestRead_GivenALongLine_ThenItIsCutAfterTheAddressIsTakenOut(t *testing.T) {
	line := strings.Repeat("é", maxLineRunes-3) + " friend@example.com"
	got := read(t, &pages{pages: []Page{{Entries: []Entry{{Text: line}}}}}, day()).Lines[0].Text
	if want := strings.Repeat("é", maxLineRunes-3) + " [e" + lineCutMark; got != want {
		t.Errorf("ends with %q", got[len(got)-60:])
	}
}

// A service or job added to infra/prod must be added here too, or its logs can't be read.
func TestServices_AreTheOnesInInfraProd(t *testing.T) {
	files, err := filepath.Glob("../../../../infra/prod/*.tf")
	if err != nil || len(files) == 0 {
		t.Fatalf("no Terraform files: %v", err)
	}
	block := regexp.MustCompile(`resource "google_cloud_run_v2_(service|job)" "\w+" \{\n\s+name\s+= "([^"]+)"`)
	var found []Service
	blocks := 0
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		blocks += strings.Count(string(raw), `resource "google_cloud_run_v2_service" `) + strings.Count(string(raw), `resource "google_cloud_run_v2_job" `)
		for _, m := range block.FindAllStringSubmatch(string(raw), -1) {
			found = append(found, Service{Name: m[2], Job: m[1] == "job"})
		}
	}
	byName := func(a, b Service) int { return strings.Compare(a.Name, b.Name) }
	slices.SortFunc(found, byName)
	known := slices.SortedFunc(slices.Values(services), byName)
	if len(found) != blocks || !slices.Equal(found, known) {
		t.Errorf("infra/prod has %v (%d blocks), prodlogs knows %v", found, blocks, known)
	}
}
