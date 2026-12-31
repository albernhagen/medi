package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// outsideHosts finds the host of every web address written as a string in the Go files under dir, tests left
// out, with a file that has it. Comments don't count.
func outsideHosts(dir string) (map[string]string, error) {
	found := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			literal, ok := n.(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				return true
			}
			text, err := strconv.Unquote(literal.Value)
			if err != nil || !strings.HasPrefix(text, "http://") && !strings.HasPrefix(text, "https://") {
				return true
			}
			if u, err := url.Parse(text); err == nil && u.Host != "" {
				found[u.Host] = path
			}
			return true
		})
		return nil
	})
	return found, err
}

// missingStandIns returns a message for each host a provider client under dir has and the tool does not.
func missingStandIns(dir string, p *proxy) ([]string, error) {
	hosts, err := outsideHosts(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for host, file := range hosts {
		if p.hosts[host] == nil {
			out = append(out, fmt.Sprintf("%s calls %s, which has no stand-in: add one to standIns in cmd/mockproviders/hosts.go "+
				"(docs/features/mock-data.md, Add a stand-in)", file, host))
		}
	}
	return out, nil
}

func TestEveryProviderHostHasAStandIn(t *testing.T) {
	const providers = "../../internal/providers"
	hosts, err := outsideHosts(providers)
	if err != nil {
		t.Fatal(err)
	}
	// There were 18 when this was written. Far fewer means the search broke, not that Medi calls less.
	if len(hosts) < 15 {
		t.Fatalf("found only %d hosts: %v", len(hosts), hosts)
	}
	missing, err := missingStandIns(providers, theProxy)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range missing {
		t.Error(m)
	}
}

func TestGivenANewProviderWithNoStandIn_ThenItsHostIsNamed(t *testing.T) {
	dir := t.TempDir()
	source := `package newsource

// Docs: https://docs.example
const baseURL = "https://api.new-source.example/v1"
`
	if err := os.WriteFile(filepath.Join(dir, "client.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	missing, err := missingStandIns(dir, theProxy)
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 || !strings.Contains(missing[0], "api.new-source.example") {
		t.Errorf("got %q, want one message that names api.new-source.example", missing)
	}
}
