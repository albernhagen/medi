package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Since MEDI-472 the email quotes no full text, so the digest job must not read CAIC's Regional
// Discussion: a read would be an external call whose answer nobody sees.
func TestDigestJobNeverReadsCAICsRegionalDiscussion(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, banned := range []string{"RegionalDiscussionService", "GetRegionalDiscussion", "cfg.CAIC"} {
			if strings.Contains(string(src), banned) {
				t.Errorf("%s uses %s", f, banned)
			}
		}
	}
}
