package caiclogtest_test

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// ADR-0285: made-up data comes from the test tools, so that nothing in the product can be switched to it.
func TestNoProductCommandHoldsTheSamples(t *testing.T) {
	out, err := exec.Command("go", "list", "-f", `{{.ImportPath}} {{join .Deps " "}}`, "medi/cmd/...").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		command, deps, _ := strings.Cut(line, " ")
		if has := strings.Contains(deps, "caiclogtest"); has != (command == "medi/cmd/mockproviders") {
			t.Errorf("%s uses the samples: %v", command, has)
		}
	}
}

// A read never collects (MEDI-913): only the alerts job may build what asks a source for reports.
func TestOnlyTheAlertsJobCollects(t *testing.T) {
	found := 0
	err := filepath.WalkDir("../../../..", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		code, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(code), "avalanchelog.NewCollector(") {
			if found++; filepath.Base(filepath.Dir(path)) != "alerts" {
				t.Errorf("%s collects avalanche reports", path)
			}
		}
		return err
	})
	if err != nil || found != 1 {
		t.Errorf("%d collectors, %v; want the alerts job's", found, err)
	}
}

// Whoever collects from CAIC must know nothing about who may read it (MEDI-691).
func TestTheCollectorHasNoReaders(t *testing.T) {
	out, err := exec.Command("go", "list", "-f", `{{.ImportPath}} {{join .Deps " "}}`, "medi/cmd/...", "medi/internal/avalanchelog/...").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		path, deps, _ := strings.Cut(line, " ")
		deps = " " + deps + " "
		if strings.HasPrefix(path, "medi/cmd/") {
			if has := strings.Contains(deps, " medi/internal/avalanchelog/caiclog "); has != (path == "medi/cmd/api" || path == "medi/cmd/alerts") {
				t.Errorf("%s holds CAIC's adapter: %v", path, has)
			}
			continue
		}
		for _, banned := range []string{" medi/internal/config ", " medi/internal/invites "} {
			if strings.Contains(deps, banned) {
				t.Errorf("%s depends on%s: it could read who CAIC's readers are", path, banned)
			}
		}
	}
}
