package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// outsideAddress is a web address in a string: its host ends at a slash, a quote or a space.
var outsideAddress = regexp.MustCompile(`https?://[^\s"'<>]*`)

// addressesIn returns every web address in the string literals of the Go files under dir, tests left out, as
// "file:line" by host. A comment is not a string, so a link in one doesn't count.
func addressesIn(dir string) (map[string]string, error) {
	found := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		files := token.NewFileSet()
		file, err := parser.ParseFile(files, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			literal, ok := n.(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				return true
			}
			text, err := strconv.Unquote(literal.Value)
			if err != nil {
				return true
			}
			for _, address := range outsideAddress.FindAllString(text, -1) {
				host := address
				if u, err := url.Parse(address); err == nil {
					host = u.Hostname()
				}
				found[host] = files.Position(literal.Pos()).String()
			}
			return true
		})
		return nil
	})
	return found, err
}

// withoutStandIn says, for each address whose host has no stand-in, what to do about it.
func withoutStandIn(dir string, hosts map[string]standIn) ([]string, error) {
	found, err := addressesIn(dir)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("no outside address under %s", dir)
	}
	var problems []string
	for host, where := range found {
		if hosts[host] == nil {
			problems = append(problems, fmt.Sprintf("%s: %s has no stand-in: add one to standIns in cmd/mockproviders/answers.go (docs/features/mock-data.md)", where, host))
		}
	}
	slices.Sort(problems)
	return problems, nil
}

func TestEveryProviderHost_GivenTheProviders_ThenEachHasAStandIn(t *testing.T) {
	problems, err := withoutStandIn("../../internal/providers", (&answers{}).standIns())
	if err != nil {
		t.Fatal(err)
	}
	for _, problem := range problems {
		t.Error(problem)
	}
}

func TestWithoutStandIn_GivenANewProvider_ThenItsHostIsNamed(t *testing.T) {
	dir := t.TempDir()
	source := "package newsource\n\n// Docs: https://docs.example.org/\nconst (\n\tbaseURL = \"https://api.newsource.example/v1\"\n\tknown = \"https://api.weather.gov/points\"\n)\n"
	if err := os.WriteFile(filepath.Join(dir, "client.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "client_test.go"), []byte("package newsource\n\nconst other = \"https://test.example\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	problems, err := withoutStandIn(dir, (&answers{}).standIns())
	if err != nil || len(problems) != 1 || !strings.Contains(problems[0], "api.newsource.example has no stand-in") {
		t.Errorf("got %q, %v; want one problem that names api.newsource.example", problems, err)
	}
}

func TestProductionImage_GivenItsDockerfile_ThenItHoldsNeitherTestTool(t *testing.T) {
	body, err := os.ReadFile("../../Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	// Every binary is built by name, and the last stage copies from the build stage by name.
	for i, line := range strings.Split(string(body), "\n") {
		line, _, _ = strings.Cut(line, "#")
		if strings.Contains(line, "mock") {
			t.Errorf("Dockerfile:%d names a test tool: %s", i+1, line)
		}
		if strings.Contains(line, "go build") && !regexp.MustCompile(`\./cmd/[a-z]+( \\)?\s*$`).MatchString(line) {
			t.Errorf("Dockerfile:%d builds more than one named command: %s", i+1, line)
		}
		if strings.Contains(line, "COPY --from") && !regexp.MustCompile(`^COPY --from=build /out/[a-z]+ /app/[a-z]+$`).MatchString(strings.TrimSpace(line)) {
			t.Errorf("Dockerfile:%d copies more than one named binary: %s", i+1, line)
		}
	}
}

func TestCompose_GivenTheMadeUpStack_ThenItsPortsStayOnThisMachineAndThePlainStackHasNoTestTool(t *testing.T) {
	plain, err := os.ReadFile("../../../../compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(plain), "mockproviders") || strings.Contains(string(plain), "mockseed") || strings.Contains(string(plain), "HTTPS_PROXY") {
		t.Error("compose.yaml uses the test tools; they belong in compose.mock.yaml only")
	}
	body, err := os.ReadFile("../../../../compose.mock.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, port := range regexp.MustCompile(`(?m)^\s+- "([^"]*:\d+)"`).FindAllStringSubmatch(string(body), -1) {
		if !strings.HasPrefix(port[1], "127.0.0.1:") {
			t.Errorf("compose.mock.yaml publishes %s beyond this machine", port[1])
		}
	}
	for _, key := range regexp.MustCompile(`(?m)_APIKEY: *(.*)$`).FindAllStringSubmatch(string(body), -1) {
		if key[1] != "mock" {
			t.Error("compose.mock.yaml has an API key that is not the word mock")
		}
	}
}

// TestProductCode_... keeps the test tools out of the product: no command or package imports or names them.
func TestProductCode_GivenEveryPackage_ThenNoneKnowsTheTestTools(t *testing.T) {
	for _, dir := range []string{"../../cmd", "../../internal"} {
		err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if entry.Name() == "mockproviders" || entry.Name() == "mockseed" || entry.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") {
				return nil
			}
			body, err := os.ReadFile(path)
			if err == nil && (strings.Contains(string(body), "mockproviders") || strings.Contains(string(body), "mockseed") || strings.Contains(string(body), "MEDI_MOCK")) {
				t.Errorf("%s names the test tools", path)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
