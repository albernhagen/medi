package livetest

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const apiRoot = "../.."

type workflow struct {
	Jobs map[string]struct {
		Env   map[string]string `yaml:"env"`
		Steps []struct {
			ID  string `yaml:"id"`
			Run string `yaml:"run"`
		} `yaml:"steps"`
	} `yaml:"jobs"`
}

func readWorkflow(t *testing.T) workflow {
	t.Helper()
	data, err := os.ReadFile(apiRoot + "/../../.github/workflows/live-sources.yml")
	if err != nil {
		t.Fatal(err)
	}
	var w workflow
	if err := yaml.Unmarshal(data, &w); err != nil {
		t.Fatal(err)
	}
	return w
}

// testName finds a file's test functions.
var testName = regexp.MustCompile(`(?m)^func (Test\w+)\(t `)

// TestWorkflow_RunsEveryLiveTest fails when a package gets a live test the weekly run would miss, or one
// that isn't counted against the caps.
func TestWorkflow_RunsEveryLiveTest(t *testing.T) {
	run := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(readWorkflow(t).Jobs["check"].Env["SOURCES"]), "\n") {
		for _, pkg := range strings.Fields(line)[1:] {
			run[pkg] = true
		}
	}

	live := map[string]bool{}
	counted := map[string]bool{}
	err := filepath.WalkDir(filepath.Join(apiRoot, "internal"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, "_test.go") {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := string(data)
		// The emulator's tests call nothing outside, and Claude's needs a key and costs money.
		if !strings.HasPrefix(text, "//go:build integration") ||
			strings.Contains(text, "FIRESTORE_EMULATOR_HOST") || strings.Contains(text, "MEDI_ANTHROPIC_APIKEY") {
			return nil
		}
		dir, err := filepath.Rel(apiRoot, filepath.Dir(path))
		if err != nil {
			return err
		}
		pkg := "./" + filepath.ToSlash(dir)
		live[pkg] = true
		counted[pkg] = counted[pkg] || strings.Contains(text, "livetest.Main(m)")
		for _, m := range testName.FindAllStringSubmatch(text, -1) {
			if !strings.Contains(m[1], "Integration") {
				t.Errorf("%s: %s has no Integration in its name, so the workflow's -run leaves it out", path, m[1])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for pkg := range live {
		if !run[pkg] {
			t.Errorf("%s has live tests but isn't in SOURCES in live-sources.yml", pkg)
		}
		if !counted[pkg] {
			t.Errorf("%s has live tests but no TestMain that calls livetest.Main, so its requests aren't capped", pkg)
		}
	}
	for pkg := range run {
		if !live[pkg] {
			t.Errorf("SOURCES in live-sources.yml names %s, which has no live test", pkg)
		}
	}
}

func TestWorkflow_CapsEverySourceInBothJobs(t *testing.T) {
	w := readWorkflow(t)
	for _, job := range []string{"check", "refresh"} {
		caps, err := ParseCaps(w.Jobs[job].Env[CapsEnv])
		if err != nil {
			t.Errorf("%s: %v", job, err)
		}
		hosts := []string{"open-meteo.com", "api.avalanche.org", "api.avalanche.ca", "api.weather.gov",
			"epqs.nationalmap.gov", "nominatim.openstreetmap.org", "photon.komoot.io"}
		if job == "check" {
			hosts = append(hosts, "api.weather.gc.ca", "wcc.sc.egov.usda.gov", "gov.bc.ca", "mapservices.weather.noaa.gov")
		}
		for _, host := range hosts {
			if caps[host] == 0 {
				t.Errorf("%s: no cap for %s", job, host)
			}
		}
		for host := range caps {
			if within(host, caicDomain) {
				t.Errorf("%s: a cap for CAIC's %s", job, host)
			}
		}
	}
	// The costliest live test's request counts as 8 of Open-Meteo's calls (openmeteo.RequestCost).
	caps, _ := ParseCaps(w.Jobs["check"].Env[CapsEnv])
	if calls := caps["open-meteo.com"] * 8; calls >= 50 {
		t.Errorf("the weekly run can cost %d Open-Meteo calls, want under 50", calls)
	}
}

// TestWorkflow_CapsLeaveRoomForARetry fails when a cap could refuse a source's second attempt, which the run
// would report as the source failing twice.
func TestWorkflow_CapsLeaveRoomForARetry(t *testing.T) {
	// The most requests one attempt at a source's live tests sends, every client retry and fallback included.
	most := map[string]int{
		"open-meteo.com":    3,
		"api.avalanche.org": 9, // the map again for an empty forecast, and a warning's text
		"api.avalanche.ca":  3, // the zones' two, and the point forecast when avalanche.org's map fails
		"api.weather.gov":   4, // the point can be redirected to four decimals
		"api.weather.gc.ca": 7, // the towns, five boxes of alerts and one box again
		// 3 from the client's tests, then three services that each read the list and up to 3 stations.
		"wcc.sc.egov.usda.gov":         15,
		"gov.bc.ca":                    14,
		"mapservices.weather.noaa.gov": 12, // 6 calls, each sent again when it fails
		"epqs.nationalmap.gov":         1,
		"nominatim.openstreetmap.org":  1,
		"photon.komoot.io":             2,
	}
	caps, err := ParseCaps(readWorkflow(t).Jobs["check"].Env[CapsEnv])
	if err != nil {
		t.Fatal(err)
	}
	for host, limit := range caps {
		if most[host] == 0 {
			t.Errorf("%s: say here the most requests one attempt sends it", host)
		}
		if limit < 2*most[host] {
			t.Errorf("%s: cap %d, want at least %d for two attempts", host, limit, 2*most[host])
		}
	}
}

// fakeCommands replaces the commands the PR step runs, so nothing is committed, pushed or sent. gh saves the
// description it is given.
const fakeCommands = `
git() { :; }
gh() {
  [ "$1 $2" = "pr create" ] || return 0
  while [ "$#" -gt 1 ]; do
    if [ "$1" = --body ]; then printf '%s' "$2" > body.md; fi
    shift
  done
  echo https://github.com/example/medi/pull/1
}
`

// samplesPRDescription runs the refresh job's own PR script and returns the description it gives gh.
func samplesPRDescription(t *testing.T, recordFailed string) string {
	t.Helper()
	script := ""
	for _, step := range readWorkflow(t).Jobs["refresh"].Steps {
		if step.ID == "pr" {
			script = step.Run
		}
	}
	if script == "" {
		t.Fatal("the refresh job has no step with the id pr")
	}
	if strings.Contains(script, "${{") {
		t.Fatal("the PR script has a workflow expression in it; pass the value as an env var")
	}
	dir := t.TempDir()
	cmd := exec.Command("bash", "-c", fakeCommands+script)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "RECORD_FAILED=" + recordFailed,
		"GITHUB_SERVER_URL=https://github.com", "GITHUB_REPOSITORY=example/medi", "GITHUB_RUN_ID=123",
		"GITHUB_RUN_ATTEMPT=1", "GITHUB_OUTPUT=output", "GITHUB_STEP_SUMMARY=summary"}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the PR script failed: %v\n%s", err, out)
	}
	body, err := os.ReadFile(filepath.Join(dir, "body.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// TestWorkflow_SamplesPRPassesTheReleaseNoteCheck holds the rules .github/pull_request_template.md states: the
// required `release-note` check fails a PR whose description breaks them, and its code is in another repo.
// scripts/data-pr-description.test.mjs does the same for the two data workflows.
func TestWorkflow_SamplesPRPassesTheReleaseNoteCheck(t *testing.T) {
	template, err := os.ReadFile(apiRoot + "/../../.github/pull_request_template.md")
	if err != nil {
		t.Fatal(err)
	}
	heading := regexp.MustCompile(`(?m)^## .+$`)
	wantHeadings := heading.FindAllString(string(template), -1)
	for _, h := range []string{"## Summary", "## Risks", "## How verified"} {
		if !slices.Contains(wantHeadings, h) {
			t.Fatalf("the PR template has no %q: %q", h, wantHeadings)
		}
	}

	const failedNote = "Some sources failed, so their samples are unchanged"
	for _, recordFailed := range []string{"false", "true"} {
		t.Run("a source failed: "+recordFailed, func(t *testing.T) {
			body := samplesPRDescription(t, recordFailed)
			if first, _, _ := strings.Cut(body, "\n"); first != "Ticket: MEDI-893" {
				t.Errorf("first line = %q, want the ticket", first)
			}
			for field, limit := range map[string]int{"What changed": 25, "How it works": 45} {
				lines := regexp.MustCompile(`(?m)^`+field+`:(.*)$`).FindAllStringSubmatch(body, -1)
				if len(lines) != 1 {
					t.Errorf("%d %q lines, want 1", len(lines), field)
					continue
				}
				if n := len(strings.Fields(lines[0][1])); n == 0 || n > limit {
					t.Errorf("%q has %d words, want 1 to %d", field, n, limit)
				}
			}
			if got := heading.FindAllString(body, -1); !slices.Equal(got, wantHeadings) {
				t.Errorf("headings = %q, want the template's %q", got, wantHeadings)
			}
			for i, section := range heading.Split(body, -1) {
				if strings.TrimSpace(section) == "" {
					t.Errorf("section %d has no text", i)
				}
			}
			for _, want := range []string{"https://github.com/example/medi/actions/runs/123", "docs/runbooks/live-source-checks.md"} {
				if !strings.Contains(body, want) {
					t.Errorf("the description doesn't name %s", want)
				}
			}
			if got := strings.Contains(body, failedNote); got != (recordFailed == "true") {
				t.Errorf("says a source failed = %t with RECORD_FAILED=%s", got, recordFailed)
			}
		})
	}
}
