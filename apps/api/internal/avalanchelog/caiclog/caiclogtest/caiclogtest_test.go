package caiclogtest_test

import (
	"os/exec"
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

// Whoever collects from CAIC must know nothing about who may read it (MEDI-691).
func TestOnlyTheAPICollectsFromCAICAndTheCollectorHasNoReaders(t *testing.T) {
	out, err := exec.Command("go", "list", "-f", `{{.ImportPath}} {{join .Deps " "}}`, "medi/cmd/...", "medi/internal/avalanchelog/...").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		path, deps, _ := strings.Cut(line, " ")
		deps = " " + deps + " "
		if strings.HasPrefix(path, "medi/cmd/") {
			if has := strings.Contains(deps, " medi/internal/avalanchelog/caiclog "); has != (path == "medi/cmd/api") {
				t.Errorf("%s holds the CAIC collector: %v", path, has)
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
