package avcanlogtest_test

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
	tools := map[string]bool{"medi/cmd/mockproviders": true, "medi/cmd/mockseed": true}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		command, deps, _ := strings.Cut(line, " ")
		has := strings.Contains(" "+deps+" ", " medi/internal/avalanchelog/avcanlog/avcanlogtest ")
		if has != tools[command] {
			t.Errorf("%s uses the samples: %v, want %v", command, has, tools[command])
		}
		if caic := strings.Contains(" "+deps+" ", " medi/internal/avalanchelog/caiclog/caiclogtest "); caic && !tools[command] {
			t.Errorf("%s uses CAIC's samples", command)
		}
	}
}
