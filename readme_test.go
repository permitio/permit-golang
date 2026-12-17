package permit_test

import (
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/internal/rest"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
)

// readmeFile is the Markdown file that the tests below read.
const readmeFile = "README.md"

// sdkPath is the import path of the SDK's root package.
const sdkPath = "github.com/permitio/permit-golang/v2"

// sdkExports returns the files with the export data of the SDK's public packages and of every
// package that they import, by import path, which go list builds.
var sdkExports = sync.OnceValues(func() (map[string]string, error) {
	cmd := exec.Command("go", "list", "-export", "-deps", "-f", "{{.ImportPath}} {{.Export}}",
		".", "./models")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list -export: %w\n%s", err, stderr.String())
	}
	exports := map[string]string{}
	for line := range strings.Lines(string(out)) {
		path, file, _ := strings.Cut(strings.TrimSpace(line), " ")
		exports[path] = file
	}
	return exports, nil
})

// sdkImporter returns an importer of the packages of sdkExports.
func sdkImporter(t *testing.T) types.Importer {
	t.Helper()
	exports, err := sdkExports()
	if err != nil {
		t.Fatal(err)
	}
	return importer.ForCompiler(token.NewFileSet(), "gc", func(path string) (io.ReadCloser, error) {
		if exports[path] == "" {
			return nil, fmt.Errorf("neither the SDK nor a package that it imports is %q", path)
		}
		return os.Open(exports[path])
	})
}

// goBlocks matches the Go blocks of a Markdown file and captures their code.
var goBlocks = regexp.MustCompile("(?ms)^```go\n(.*?)^```$")

// snippetStart comes before the code of a Go block that is not a whole program, with what such a
// block in MIGRATION.md takes as given.
const snippetStart = `package main

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/models"
)

type Document struct{ ID, Tenant string }

func snippet(
	ctx context.Context, client *permit.Client, apiKey string, documents []Document,
) error {
`

// blockProblems returns the errors of the compiler in the Go blocks of text, the content of the
// Markdown file name, each with its line in that file, and the number of blocks. A block that
// starts with a package clause is a whole program. Such a program is copied as it is, so
// blockProblems also returns the errors that it drops. Any other block is a part of a function,
// which need not use what it declares.
func blockProblems(imp types.Importer, name, text string) (problems []string, count int) {
	for _, block := range goBlocks.FindAllStringSubmatchIndex(text, -1) {
		count++
		code := text[block[2]:block[3]]
		program := strings.HasPrefix(code, "package ")
		src := fmt.Sprintf("//line %s:%d:1\n%s", name, strings.Count(text[:block[2]], "\n")+1, code)
		if !program {
			src = snippetStart + src + "return nil\n}\n"
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}}
		conf := types.Config{Importer: imp, Error: func(err error) {
			// A soft error is an import or a variable that the code does not use.
			typeErr, ok := errors.AsType[types.Error](err)
			if program || !ok || !typeErr.Soft {
				problems = append(problems, err.Error())
			}
		}}
		_, _ = conf.Check("main", fset, []*ast.File{file}, info) // Error has each error.
		if program {
			problems = append(problems, droppedErrors(fset, file, info)...)
		}
	}
	return problems, count
}

// droppedErrors returns a problem for each place where file, a program that readers copy, may
// drop an error: a blank identifier, a statement that calls a function which returns an error,
// other than fmt's Print functions, and a range over an iter.Seq2, such as that of an All method,
// without its second value.
func droppedErrors(fset *token.FileSet, file *ast.File, info *types.Info) []string {
	var problems []string
	report := func(n ast.Node, what string) {
		problems = append(problems, fmt.Sprintf("%s: %s may drop an error, which a reader copies",
			fset.Position(n.Pos()), what))
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			if n.Name == "_" {
				report(n, "the blank identifier")
			}
		case *ast.ExprStmt:
			call := types.ExprString(n.X)
			result := strings.TrimSuffix(fmt.Sprint(info.TypeOf(n.X)), ")")
			if strings.HasSuffix(result, "error") && !strings.HasPrefix(call, "fmt.Print") {
				report(n, "the call statement")
			}
		case *ast.RangeStmt:
			iterator := strings.HasPrefix(fmt.Sprint(info.TypeOf(n.X)), "iter.Seq2[")
			if iterator && n.Value == nil {
				report(n, "the range clause")
			}
		}
		return true
	})
	return problems
}

// TestReadmeBlocksCompile compiles the Go blocks of README.md and MIGRATION.md.
func TestReadmeBlocksCompile(t *testing.T) {
	imp := sdkImporter(t)
	for _, name := range []string{readmeFile, "MIGRATION.md"} {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		// The SDK does not require the module of zapslog, so the one block that uses it compiles
		// with another handler in its place.
		text := strings.ReplaceAll(string(data), "zapslog.NewHandler(zapLogger.Core())",
			"slog.DiscardHandler")
		problems, count := blockProblems(imp, name, text)
		for _, problem := range problems {
			t.Error(problem)
		}
		if want := strings.Count(text, "```go"); count != want || count == 0 {
			t.Errorf("%s: compiled %d Go blocks, want %d, and more than none", name, count, want)
		}
	}
}

func TestReadmeBlocksThatDoNotCompile(t *testing.T) {
	text := strings.ReplaceAll(`# The blocks of a guide

'''go
package main

import (
	"context"
	"fmt"

	"github.com/permitio/permit-golang/v2"
)

func main() {
	unused := 1
	client, _ := permit.New()
	client.Close()
	client.Users.Delete(context.Background(), "bob")
	for user := range client.Users.All(context.Background(), nil) {
		fmt.Println(user.Key)
	}
	_ = permit.Nothing
}
'''

A snippet, whose unused variable is no problem:

'''go
allowed, err := client.Check(ctx, permit.User{Key: "alice"}, "read", permit.Resource{})
'''

'''go
client.Nothing()
'''

'''go
client.Check(
'''
`, "'''", "```")
	problems, count := blockProblems(sdkImporter(t), "guide.md", text)
	want := []string{
		"guide.md:21:13: undefined: permit.Nothing",
		"guide.md:14:2: declared and not used: unused",
		"guide.md:15:10: the blank identifier may drop an error, which a reader copies",
		"guide.md:16:2: the call statement may drop an error, which a reader copies",
		"guide.md:17:2: the call statement may drop an error, which a reader copies",
		"guide.md:18:2: the range clause may drop an error, which a reader copies",
		"guide.md:21:2: the blank identifier may drop an error, which a reader copies",
		"guide.md:32:8: client.Nothing undefined (type *permit.Client has no field or method " +
			"Nothing)",
		"guide.md:37:1: expected operand, found 'return' (and 1 more errors)",
	}
	if diff := cmp.Diff(want, problems); diff != "" || count != 4 {
		t.Errorf("blockProblems found these problems in %d blocks, want 4 (-want +got):\n%s", count,
			diff)
	}
}

// clientServices returns the name of the field of Client that holds each service type, such as
// Users for UsersService.
func clientServices() map[string]string {
	services := map[string]string{}
	for field := range reflect.TypeFor[permit.Client]().Fields() {
		if field.IsExported() {
			services[field.Type.Elem().Name()] = field.Name
		}
	}
	return services
}

// The tables of README.md that the wire cases and the operation registry give are between a line
// <!-- table <name> --> and the next line <!-- end table -->. go test -run TestReadmeTables
// -update . rewrites them.

// serverURLs are the URLs of the servers table, in its order: the one of a call to the PDP, to the
// API, and of the facts API.
var serverURLs = []string{"PDP URL", "API URL", "API URL, or PDP URL with `WithFactsViaPDP`"}

// readmeTables returns the tables of README.md by name: servers, the URL that each call uses, with
// one row for a service, whose methods all use the same; container-only, the calls that only the
// PDP container serves; and waits-for-sync, the calls that can wait for sync, with their routes on
// the PDP container.
func readmeTables(t *testing.T) map[string]string {
	t.Helper()
	services := clientServices()
	servers := map[string]int{}
	var containerOnly, waits []string
	for _, c := range wireCases(t) {
		call := "`permit." + c.Method + "`"
		row := call
		if typ, name, isMethod := strings.Cut(c.Method, "."); isMethod && typ == "Client" {
			call = "`client." + name + "`"
			row = call
		} else if isMethod {
			call = "`client." + services[typ] + "." + name + "`"
			row = "`client." + services[typ] + ".*`"
		}
		server := slices.Index([]bool{
			slices.Contains(c.Modes, pdpMode), !slices.Contains(c.Modes, factsViaPDPMode), true,
		}, true)
		if known, ok := servers[row]; ok && known != server {
			t.Errorf("%s: %s uses the %s, and another method the %s; give the servers table a row "+
				"for each method", row, c.Method, serverURLs[server], serverURLs[known])
		}
		servers[row] = server
		op, ok := rest.Default().Op(c.Op)
		if !ok {
			t.Errorf("%s calls %s, which the operation registry does not hold", c.Method, c.Op)
		}
		if op.ContainerOnly {
			containerOnly = append(containerOnly, call+" | `"+op.Method+" "+op.Route+"`")
		}
		if op.WaitsForSync {
			waits = append(waits, call+" | `"+op.Method+" "+op.ViaPDP().Route+"`")
		}
	}
	byCall := func(a, b string) int {
		return strings.Compare(strings.ReplaceAll(a, "`", ""), strings.ReplaceAll(b, "`", ""))
	}
	var byServer []string
	for server, url := range serverURLs {
		var rows []string
		for row, uses := range servers {
			if uses == server {
				rows = append(rows, row+" | "+url)
			}
		}
		slices.SortFunc(rows, byCall)
		byServer = append(byServer, rows...)
	}
	table := func(header string, rows []string) string {
		return "\n| " + header + " |\n| --- | --- |\n| " + strings.Join(rows, " |\n| ") + " |\n\n"
	}
	slices.SortFunc(containerOnly, byCall)
	slices.SortFunc(waits, byCall)
	return map[string]string{
		"servers":        table("Call | URL", byServer),
		"container-only": table("Call | Route", slices.Compact(containerOnly)),
		"waits-for-sync": table("Call | Route", slices.Compact(waits)),
	}
}

func TestReadmeTables(t *testing.T) {
	data, err := os.ReadFile(readmeFile)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for name, want := range readmeTables(t) {
		start, rest, found := strings.Cut(text, "<!-- table "+name+" -->\n")
		got, end, ended := strings.Cut(rest, "<!-- end table -->\n")
		if !found || !ended {
			t.Fatalf("%s has no table %s between its two comment lines", readmeFile, name)
		}
		if *update {
			text = start + "<!-- table " + name + " -->\n" + want + "<!-- end table -->\n" + end
			continue
		}
		if diff := cmp.Diff(strings.Split(got, "\n"), strings.Split(want, "\n")); diff != "" {
			t.Errorf("the table %s of %s is stale (-file +source):\n%s\nWhen the change is "+
				"intended, rewrite the tables with go test -run TestReadmeTables -update . and "+
				"review the diff of the file.", name, readmeFile, diff)
		}
	}
	if *update {
		if err := os.WriteFile(readmeFile, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestReadmeQuotesTheScopeError checks that README.md quotes, on a line of its own, the error of
// a call whose scope lacks the environment that it acts on as the SDK returns it: that of
// client.Users.List with a project-level key, whose scope the client looks up from a local API.
func TestReadmeQuotesTheScopeError(t *testing.T) {
	api := mockpermit.NewAPI(t)
	api.Handle("GET /v2/api-key/scope",
		mockpermit.Reply{Body: replyFixture("get_api_key_scope.200.project.json")})
	client := wireTestClient(t, api, mockpermit.NewPDP(t))
	_, callErr := client.Users.List(t.Context(), nil)
	if !errors.Is(callErr, permit.ErrInvalidConfig) {
		t.Fatalf("client.Users.List with a project-level key returned %v, want an error that "+
			"matches ErrInvalidConfig", callErr)
	}
	data, err := os.ReadFile(readmeFile)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(strings.Split(string(data), "\n"), callErr.Error()) {
		t.Errorf("%s does not quote the error of client.Users.List with a project-level key on "+
			"a line of its own:\n%s", readmeFile, callErr)
	}
}

// TestReadmeVersions checks that README.md names the Go versions that go.mod requires and CI
// tests, and, in the example that verifies a release, a release that CHANGELOG.md lists.
func TestReadmeVersions(t *testing.T) {
	read := func(name, skip string) string {
		data, err := os.ReadFile(name)
		if skip != "" && errors.Is(err, os.ErrNotExist) {
			t.Skip(skip)
		}
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	find := func(name, text, pattern string) string {
		match := regexp.MustCompile("(?m)" + pattern).FindStringSubmatch(text)
		if match == nil {
			t.Fatalf("%s has no line that matches %s", name, pattern)
		}
		return match[1]
	}
	readme := read(readmeFile, "")
	release := find(readmeFile, readme, `^version=(\S+)$`)
	if !strings.Contains(read("CHANGELOG.md", ""), "\n## "+release+" ") {
		t.Errorf("%s verifies the release %s, which CHANGELOG.md has no section for", readmeFile,
			release)
	}

	const ciFile = ".github/workflows/ci.yml"
	goLine := find("go.mod", read("go.mod", ""), `^go (1\.\d+\.\d+)$`)
	ci := read(ciFile, "the module zip leaves .github out")
	pins := regexp.MustCompile(`(?m)^ +GO_1\d+: "(1\.\d+)\.\d+"$`).FindAllStringSubmatch(ci, -1)
	if len(pins) != 2 {
		t.Fatalf("%s pins %d Go releases by GO_1NN, want the newest two", ciFile, len(pins))
	}
	slices.SortFunc(pins, func(a, b []string) int { return strings.Compare(a[1], b[1]) })
	newest := "Go " + pins[0][1] + " and Go " + pins[1][1]
	floor := find(ciFile, ci, `^ +GO_FLOOR: "(1\.\d+\.\d+)"$`)
	for _, phrase := range []string{
		"You need Go " + goLine[:strings.LastIndex(goLine, ".")] + " or later",
		"the two newest major releases of Go, now " + newest + ".",
		"`go.mod`, `go " + goLine + "`, is the oldest Go",
		"CI tests Go " + floor + " and the newest patches of " + newest + ".",
	} {
		if !strings.Contains(strings.Join(strings.Fields(readme), " "), phrase) {
			t.Errorf("%s does not say %q, as go.mod and %s give it", readmeFile, phrase, ciFile)
		}
	}
}
