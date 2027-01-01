package main

import (
	"os"
	"strings"
	"testing"
)

// paragraph is the line of a runbook that has a text, from the repository's docs/runbooks.
func paragraph(t *testing.T, runbook, has string) string {
	t.Helper()
	raw, err := os.ReadFile("../../../../docs/runbooks/" + runbook)
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(raw)) {
		if strings.Contains(line, has) {
			return line
		}
	}
	t.Fatalf("%s has no line with %q", runbook, has)
	return ""
}

// The Terraform test names every setting of the job, so a PR that adds one has to change it too.
func TestRunbook_StoppingCAICForGoodNamesTheTerraformTest(t *testing.T) {
	step := paragraph(t, "caic-readers.md", "**Stop for good.**")
	for _, file := range []string{"infra/prod/alertcheck.tf", "infra/prod/tests/services.tftest.hcl"} {
		if !strings.Contains(step, file) {
			t.Errorf("the step doesn't name %s", file)
		}
	}
}

// The alerts job is the only one that collects the reports, so pausing it stops that too.
func TestRunbook_PausingTheAlertsJobSaysThatCollectionStops(t *testing.T) {
	for _, pause := range []string{"To stop all alerts, pause", "the job schedules pause"} {
		if line := paragraph(t, "alerts.md", pause); !strings.Contains(line, "collect") {
			t.Errorf("%q doesn't say that reports are no longer collected", pause)
		}
	}
}
