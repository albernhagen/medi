package livetest

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const apiRoot = "../.."

type workflow struct {
	Jobs map[string]struct {
		Env map[string]string `yaml:"env"`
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
