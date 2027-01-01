package main

import (
	"os"
	"strings"
	"testing"
)

// Dependabot moves the swag library in go.mod but not a version typed anywhere else, so each place
// that runs the Swagger generator has to ask go.mod for it.
func TestSwaggerGenerator_GivenEachPlaceThatRunsIt_ThenItsVersionComesFromGoMod(t *testing.T) {
	const generator = "github.com/swaggo/swag/cmd/swag@"
	const fromGoMod = "(go list -m -f '{{.Version}}' github.com/swaggo/swag)"

	// Make needs $$ to hand the shell a $.
	for path, prefix := range map[string]string{
		"../../Makefile": "$$",
		"../../../../docs/features/weather-forecast-api.md": "$",
	} {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		runs := strings.Count(string(content), generator)
		if runs == 0 || runs != strings.Count(string(content), generator+prefix+fromGoMod) {
			t.Errorf("%s: want every %s to be followed by %s", path, generator, prefix+fromGoMod)
		}
	}
}
