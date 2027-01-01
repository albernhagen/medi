package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
)

const (
	// coverageFile says for every signed-in route, and for every host a page names, which of Claude's tools has
	// its data, or why none has. apps/web/lib/mcp-coverage.test.ts checks the hosts.
	coverageFile = "testdata/mcp-coverage.json"
	// toolListDoc lists every tool for people.
	toolListDoc = "../../../../docs/features/claude-tools.md"
	// toolListMaxBytes is about 8,000 tokens, at 3 bytes a token to be careful.
	toolListMaxBytes = 24_000
)

// coverage has either tools or a reason.
type coverage struct {
	Tools  []string `json:"tools"`
	Reason string   `json:"reason"`
}

type coverageTable struct {
	Routes map[string]coverage `json:"routes"`
	Hosts  map[string]coverage `json:"hosts"`
}

func readCoverage(t *testing.T) coverageTable {
	t.Helper()
	body, err := os.ReadFile(coverageFile)
	if err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.DisallowUnknownFields()
	var table coverageTable
	if err := decoder.Decode(&table); err != nil {
		t.Fatalf("%s: %v", coverageFile, err)
	}
	return table
}

// coverageProblems says what is wrong with the table, one sentence each: a route without an entry, an entry
// without a route, one with no tool and no reason or with both, and a tool that doesn't exist.
func coverageProblems(table coverageTable, routes, tools []string) []string {
	var problems []string
	for _, route := range routes {
		if _, ok := table.Routes[route]; !ok {
			problems = append(problems, fmt.Sprintf("%s has no entry in %s. Add it under routes with the tool that gives Claude its data, "+
				`{"tools": ["get_forecast"]}, or with a short reason why Claude doesn't get it, {"reason": "changes a setting"}`, route, coverageFile))
		}
	}
	for route := range table.Routes {
		if !slices.Contains(routes, route) {
			problems = append(problems, fmt.Sprintf("%s is in %s but is not a signed-in route: take it out", route, coverageFile))
		}
	}
	for _, entries := range []map[string]coverage{table.Routes, table.Hosts} {
		for name, entry := range entries {
			if (len(entry.Tools) > 0) == (strings.TrimSpace(entry.Reason) != "") {
				problems = append(problems, fmt.Sprintf("%s must have either tools or a reason in %s", name, coverageFile))
			}
			for _, tool := range entry.Tools {
				if !slices.Contains(tools, tool) {
					problems = append(problems, fmt.Sprintf("%s names the tool %q in %s, and there is no such tool", name, tool, coverageFile))
				}
			}
		}
	}
	slices.Sort(problems)
	return problems
}

// signedInRoutes are the routes of a router behind the site's sign-in check.
// TestRoutes_GivenNoToken_ThenEveryRouteButTheOpenOnesAnswers401 makes sure that openRoutes are the only others.
func (f *mcpFixture) signedInRoutes() []string {
	var out []string
	for _, route := range f.app.router.Routes() {
		if key := route.Method + " " + route.Path; !openRoutes[key] && route.Path != "/mcp" {
			out = append(out, key)
		}
	}
	return out
}

// listedTool is what tells Claude which tool to call and how. The list also has a schema of each tool's answer,
// about 80,000 bytes in all, which says what comes back and isn't counted here.
type listedTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

func (f *mcpFixture) listTools(t *testing.T, email string) []listedTool {
	t.Helper()
	w := f.send(http.MethodPost, "/mcp", f.connect(t, email).AccessToken, "application/json", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	var answer struct {
		Result struct{ Tools []listedTool }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil || len(answer.Result.Tools) == 0 {
		t.Fatalf("tools/list: %d %s", w.Code, w.Body)
	}
	return answer.Result.Tools
}

func toolNames(tools []listedTool) []string {
	out := make([]string, len(tools))
	for i, tool := range tools {
		out[i] = tool.Name
	}
	return out
}

func TestMCPCoverage_GivenEverySignedInRoute_ThenItHasAToolOrAReason(t *testing.T) {
	f := newMCPFixture(t, mcpTestIssuer)
	routes := f.signedInRoutes()
	if len(routes) < 40 {
		t.Fatalf("only %d signed-in routes", len(routes))
	}
	for _, problem := range coverageProblems(readCoverage(t), routes, toolNames(f.listTools(t, "owner@example.com"))) {
		t.Error(problem)
	}
}

func TestCoverageProblems_GivenATableWithAMistake_ThenTheRouteIsNamed(t *testing.T) {
	routes, tools := []string{"GET /snow"}, []string{"get_snow"}
	good := map[string]coverage{"GET /snow": {Tools: []string{"get_snow"}}}
	for name, c := range map[string]struct {
		table  coverageTable
		routes []string
		want   string
	}{
		"a new route":           {coverageTable{Routes: good}, []string{"GET /snow", "GET /new"}, "GET /new has no entry"},
		"a route that is gone":  {coverageTable{Routes: good}, nil, "GET /snow is in testdata/mcp-coverage.json but is not a signed-in route"},
		"no tool and no reason": {coverageTable{Routes: map[string]coverage{"GET /snow": {Reason: " "}}}, routes, "GET /snow must have either"},
		"a tool and a reason":   {coverageTable{Routes: map[string]coverage{"GET /snow": {Tools: tools, Reason: "x"}}}, routes, "GET /snow must have either"},
		"a route's wrong tool":  {coverageTable{Routes: map[string]coverage{"GET /snow": {Tools: []string{"get_snwo"}}}}, routes, `GET /snow names the tool "get_snwo"`},
		"a host's wrong tool":   {coverageTable{Routes: good, Hosts: map[string]coverage{"noaa.gov": {Tools: []string{"get_snwo"}}}}, routes, `noaa.gov names the tool "get_snwo"`},
	} {
		if got := coverageProblems(c.table, c.routes, tools); len(got) != 1 || !strings.HasPrefix(got[0], c.want) {
			t.Errorf("%s: %q, want one that starts with %q", name, got, c.want)
		}
	}
	if got := coverageProblems(coverageTable{Routes: good, Hosts: map[string]coverage{"noaa.gov": {Reason: "a credit"}}}, routes, tools); len(got) != 0 {
		t.Errorf("a good table: %q", got)
	}
}

func TestMCPTools_GivenTheWholeList_ThenItStaysShortAndTheDocHasEveryTool(t *testing.T) {
	f := newMCPFixture(t, mcpTestIssuer)
	tools := f.listTools(t, "owner@example.com")
	body, err := json.Marshal(tools)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) > toolListMaxBytes {
		t.Errorf("Claude's tools take %d bytes, over %d (about 8,000 tokens). Shorten the descriptions: every chat with Medi reads them all", len(body), toolListMaxBytes)
	}

	doc, err := os.ReadFile(toolListDoc)
	if err != nil {
		t.Fatal(err)
	}
	// Each tool is the first cell of a row, with who gets it in the next one.
	documented := map[string]string{}
	for line := range strings.Lines(string(doc)) {
		if cells := strings.Split(line, "|"); len(cells) > 3 && strings.HasPrefix(strings.TrimSpace(cells[1]), "`") {
			documented[strings.Trim(cells[1], " `")] = strings.TrimSpace(cells[2])
		}
	}
	want := map[string]string{}
	for _, tool := range tools {
		want[tool.Name] = "Medi's owner"
	}
	for _, tool := range f.listTools(t, "friend@example.com") {
		want[tool.Name] = "everyone"
	}
	if !maps.Equal(documented, want) {
		t.Errorf("%s lists %v, want %v", toolListDoc, documented, want)
	}
}
