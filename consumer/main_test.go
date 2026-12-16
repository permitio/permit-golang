// Package consumer builds against the SDK the way an application does: it is a module of its own
// whose path is outside the SDK's, and go.mod replaces the SDK with the repository root. The
// tests check what an application gets from the SDK: its module graph, and code that must not
// compile. golangci-all.sh lints this module with the repository's .golangci.yml, whose
// staticcheck reports a use of a deprecated identifier (SA1019).
package consumer

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/permitio/permit-golang/v2"
)

// The SDK is imported above and used here, so go mod tidy keeps its requirement in go.mod.
var _ = permit.Version

// wantModules is the module graph of an application that requires only the SDK, sorted: the
// application, the SDK and the SDK's own requirements. go-cmp is a requirement of the SDK's
// tests only, and module graph pruning still lists it. Every requirement of the SDK's go.mod,
// a tool or a test helper too, reaches the graph of every application, so add one here only on
// purpose; tools belong in tools/go.mod.
var wantModules = []string{
	"example.com/consumer",
	"github.com/google/go-cmp",
	"github.com/permitio/permit-golang/v2",
}

// goCommand runs the go command in this module, without changing its go.mod or go.sum, and
// returns what it printed. GOWORK=off keeps a go.work file out of the build, as an application
// has none.
func goCommand(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "go", args...)
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=readonly")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestModuleGraph(t *testing.T) {
	out, err := goCommand(t, "list", "-m", "-f", "{{.Path}}", "all")
	if err != nil {
		t.Fatalf("go list -m all: %v\n%s", err, out)
	}
	got := strings.Fields(out)
	slices.Sort(got)
	if !slices.Equal(got, wantModules) {
		t.Errorf("go list -m all lists the modules\n\t%s\nwant\n\t%s\nA requirement of the "+
			"SDK's go.mod reaches every application's module graph; keep tools and their "+
			"requirements in tools/go.mod", strings.Join(got, "\n\t"),
			strings.Join(wantModules, "\n\t"))
	}
}

// TestMustFail compiles each fixture in mustfail/, a program that an application must not be able
// to write. Its first line is "// want: " and a part of the message that the compiler must give.
// Every file in mustfail/ must be a fixture, so that none with a wrong name is left out unseen.
func TestMustFail(t *testing.T) {
	fixtures, globErr := filepath.Glob("mustfail/*")
	if globErr != nil || len(fixtures) == 0 {
		t.Fatalf("mustfail/ holds the fixtures %v, want one or more: %v", fixtures, globErr)
	}
	for _, fixture := range fixtures {
		if !strings.HasSuffix(fixture, ".go.txt") {
			t.Errorf("%s is not a fixture; name it <name>.go.txt", fixture)
			continue
		}
		t.Run(filepath.Base(fixture), func(t *testing.T) {
			source, err := os.ReadFile(fixture)
			if err != nil {
				t.Fatal(err)
			}
			first, _, _ := strings.Cut(string(source), "\n")
			want, ok := strings.CutPrefix(first, "// want: ")
			if !ok || strings.TrimSpace(want) == "" {
				t.Fatalf("%s starts with %q, want \"// want: \" and a part of the compiler's "+
					"message", fixture, first)
			}
			program := filepath.Join(t.TempDir(), "main.go")
			if err = os.WriteFile(program, source, 0o600); err != nil {
				t.Fatal(err)
			}
			out, err := goCommand(t, "build", "-o", os.DevNull, program)
			if err == nil {
				t.Errorf("%s compiles; it must fail with %q", fixture, want)
			} else if !strings.Contains(out, want) {
				t.Errorf("%s fails without %q in its message:\n%s", fixture, want, out)
			}
		})
	}
}
