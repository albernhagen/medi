package main

import (
	"os"
	"strings"
	"testing"
)

// paragraph is the line of a document that has a text. The document's path starts in the repository's docs.
func paragraph(t *testing.T, doc, has string) string {
	t.Helper()
	raw, err := os.ReadFile("../../../../docs/" + doc)
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(raw)) {
		if strings.Contains(line, has) {
			return line
		}
	}
	t.Fatalf("%s has no line with %q", doc, has)
	return ""
}

// The Terraform test names every setting of the job, so a PR that adds one has to change it too.
// Taking it out again is the same.
func TestRunbook_StoppingAndRestartingCAICNameTheTerraformTest(t *testing.T) {
	for _, has := range []string{"**Stop for good.**", "To collect again later"} {
		step := paragraph(t, "runbooks/caic-readers.md", has)
		for _, file := range []string{"infra/prod/alertcheck.tf", "infra/prod/tests/services.tftest.hcl"} {
			if !strings.Contains(step, file) {
				t.Errorf("%q doesn't name %s", has, file)
			}
		}
	}
}

// The alerts job is the only one that collects the reports, so pausing it stops that too.
func TestRunbook_PausingTheAlertsJobSaysThatCollectionStops(t *testing.T) {
	for _, pause := range []string{"To stop all alerts, pause", "the job schedules pause"} {
		if line := paragraph(t, "runbooks/alerts.md", pause); !strings.Contains(line, "collect") {
			t.Errorf("%q doesn't say that reports are no longer collected", pause)
		}
	}
}

// Someone who traces a wrong record starts from this list. Only this command builds a Collector.
func TestDataDoc_NamesTheAlertsJobAsTheWriterOfTheReports(t *testing.T) {
	for _, collection := range []string{"avalancheReports", "avalancheSeasons", "avalancheSources"} {
		line := paragraph(t, "architecture/data.md", "- `"+collection+"/{")
		if !strings.Contains(line, "Written by the alerts job") {
			t.Errorf("%s doesn't name the alerts job as its writer", collection)
		}
		for _, old := range []string{"ritten by the API", "by the API and the digest job"} {
			if strings.Contains(line, old) {
				t.Errorf("%s still says %q", collection, old)
			}
		}
	}
	sources := paragraph(t, "architecture/data.md", "- `avalancheSources/{")
	for _, field := range []string{"`triedAt`", "`tries`"} {
		if !strings.Contains(sources, field) {
			t.Errorf("avalancheSources doesn't list %s", field)
		}
	}
}
