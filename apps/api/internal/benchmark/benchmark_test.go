package benchmark

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// Several of Medi's domain packages import a provider, so importing one of those would bring it in too: the
// package may import nothing of Medi's at all.
func TestPackage_ImportsNoMediPackage(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("files = %v, err = %v", files, err)
	}
	for _, name := range files {
		parsed, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range parsed.Imports {
			if strings.HasPrefix(strings.Trim(i.Path.Value, `"`), "medi/") {
				t.Errorf("%s imports %s", name, i.Path.Value)
			}
		}
	}
}
