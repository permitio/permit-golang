package permit_test

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/doc"
	"go/doc/comment"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/rest"
)

// The SDK's API reference is its documentation on pkg.go.dev. golangci-lint checks that each
// package, declaration and method has a doc comment, and that each Example has an output comment.
// The tests in this file check what no linter does: the doc links, the comments of struct fields
// and interface methods, the Examples that must exist, and that the doc comment of a method says
// what the operation registry holds of its operations. CONTRIBUTING.md ("API reference") says how
// to run them.

// decisionMethods are the methods and functions that make an authorization decision. Each needs
// an Example, like each service.
var decisionMethods = []string{
	"Client.AllTenantsCheck", "Client.AuthorizedUsers", "Client.BulkCheck", "Client.Check",
	"Client.CheckURL", "Client.UserPermissions", "Client.UserTenants", "FilterObjects",
}

// docRules are the phrases that the doc comment of a method says when applies is true of one of
// the operations it calls, and only then. The create of a user, for example, is sent again only
// after a 429, as WithRetry describes.
var docRules = []struct {
	phrase  string
	applies func(rest.Op) bool
}{
	{"container PDP only", func(op rest.Op) bool { return op.ContainerOnly }},
	{"waits for sync", func(op rest.Op) bool { return op.WaitsForSync }},
	{"sent again only after a 429", func(op rest.Op) bool { return !op.Idempotent && !op.NoRetry }},
	{"sent once", func(op rest.Op) bool { return op.NoRetry }},
}

// keyLevelPhrases name the level of API key that an operation needs, as the doc comments of the
// methods that call it say it.
var keyLevelPhrases = map[rest.KeyLevel]string{
	rest.EnvironmentLevel:  "environment-level API key",
	rest.ProjectLevel:      "project-level API key",
	rest.OrganizationLevel: "organization-level API key",
}

// docRuleProblems returns what text, the doc comment of a method that calls ops, gets wrong: the
// phrases of docRules, and the widest level of API key that ops need.
func docRuleProblems(text string, ops []rest.Op) []string {
	var problems []string
	text = normalizePhrase(text)
	for _, rule := range docRules {
		says := strings.Contains(text, normalizePhrase(rule.phrase))
		switch want := slices.ContainsFunc(ops, rule.applies); {
		case want && !says:
			problems = append(problems, fmt.Sprintf("does not say %q", rule.phrase))
		case says && !want:
			problems = append(problems, fmt.Sprintf("says %q, which is not so", rule.phrase))
		}
	}
	var level rest.KeyLevel
	for _, op := range ops {
		level = max(level, op.KeyLevel)
	}
	if phrase := keyLevelPhrases[level]; !strings.Contains(text, normalizePhrase(phrase)) {
		problems = append(problems, fmt.Sprintf("does not say %q", phrase))
	}
	return problems
}

// normalizePhrase returns s in lower case, with each run of white space, a line break too, as one
// space, and without white space at either end.
func normalizePhrase(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// docPackage is the source of a public package of the SDK, as pkg.go.dev reads it.
type docPackage struct {
	path string
	fset *token.FileSet

	// files build the package, and examples hold its Examples.
	files, examples []*ast.File

	// doc is go/doc's reading of the package, with the methods that each type promotes.
	doc *doc.Package
}

// readDocs reads the SDK's public packages, the root package first.
func readDocs(t *testing.T) []*docPackage {
	t.Helper()
	var pkgs []*docPackage
	for _, dir := range surfaceDirs {
		bp, err := build.Default.ImportDir(dir, 0)
		if err != nil {
			t.Fatal(err)
		}
		p := &docPackage{path: filepath.ToSlash(filepath.Join(sdkPath, dir))}
		p.fset = token.NewFileSet()
		parse := func(names []string) []*ast.File {
			var files []*ast.File
			for _, name := range names {
				f, parseErr := parser.ParseFile(p.fset, filepath.Join(dir, name), nil,
					parser.ParseComments)
				if parseErr != nil {
					t.Fatal(parseErr)
				}
				files = append(files, f)
			}
			return files
		}
		p.files = parse(bp.GoFiles)
		p.examples = parse(slices.DeleteFunc(slices.Clone(bp.XTestGoFiles), func(n string) bool {
			return !strings.HasPrefix(n, "example_")
		}))
		// go/doc removes the unexported declarations from the files it reads: give it a copy.
		p.doc, err = doc.NewFromFiles(p.fset, parse(bp.GoFiles), p.path, doc.AllMethods)
		if err != nil {
			t.Fatal(err)
		}
		pkgs = append(pkgs, p)
	}
	return pkgs
}

// funcDocs returns the doc comments of the functions and methods of p, by their names, such as
// FilterObjects and UsersService.Create.
func (p *docPackage) funcDocs() map[string]string {
	docs := map[string]string{}
	funcs := slices.Clone(p.doc.Funcs)
	for _, typ := range p.doc.Types {
		funcs = append(funcs, typ.Funcs...)
		for _, method := range typ.Methods {
			docs[typ.Name+"."+method.Name] = method.Doc
		}
	}
	for _, f := range funcs {
		docs[f.Name] = f.Doc
	}
	return docs
}

// brokenLinks returns the doc links of text, a doc comment of p, that name no package, exported
// declaration, field or method. go/doc prints such a link as plain text, or links a name that
// another package does not have. imp finds the packages.
func (p *docPackage) brokenLinks(imp types.Importer, text string) []string {
	// The parser takes all text in brackets that has the form of a doc link as one.
	everyLink := &comment.Parser{
		LookupPackage: func(name string) (string, bool) { return name, token.IsIdentifier(name) },
		LookupSym:     func(string, string) bool { return true },
	}
	var broken []string
	printer := comment.Printer{DocLinkURL: func(link *comment.DocLink) string {
		if !p.resolves(imp, link) {
			parts := []string{link.ImportPath, link.Recv, link.Name}
			broken = append(broken, strings.Join(slices.DeleteFunc(parts, func(s string) bool {
				return s == ""
			}), "."))
		}
		return ""
	}}
	printer.HTML(everyLink.Parse(text))
	return broken
}

// resolves reports whether link, in a doc comment of p, names something, as brokenLinks says.
func (p *docPackage) resolves(imp types.Importer, link *comment.DocLink) bool {
	path := link.ImportPath
	if path == "" || path == p.doc.Name {
		path = p.path
	} else if imported, ok := p.doc.Parser().LookupPackage(path); ok {
		path = imported
	}
	pkg, err := imp.Import(path)
	if err != nil || link.Name == "" {
		return err == nil
	}
	if link.Recv == "" {
		return pkg.Scope().Lookup(link.Name) != nil
	}
	recv := pkg.Scope().Lookup(link.Recv)
	if recv == nil {
		return false
	}
	member, _, _ := types.LookupFieldOrMethod(recv.Type(), true, pkg, link.Name)
	return member != nil
}

// docComments returns the comments of f that are documentation: the package comment, and those of
// declarations, struct fields and interface methods.
func docComments(f *ast.File) []*ast.CommentGroup {
	groups := []*ast.CommentGroup{f.Doc}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.GenDecl:
			groups = append(groups, n.Doc)
		case *ast.FuncDecl:
			groups = append(groups, n.Doc)
			return false
		case *ast.TypeSpec:
			groups = append(groups, n.Doc, n.Comment)
		case *ast.ValueSpec:
			groups = append(groups, n.Doc, n.Comment)
		case *ast.Field:
			groups = append(groups, n.Doc, n.Comment)
		}
		return true
	})
	return slices.DeleteFunc(groups, func(g *ast.CommentGroup) bool { return g == nil })
}

// undocumentedMembers returns the exported fields of structs and methods of interfaces that f
// declares without a comment, such as Client.Users, and the embedded types, such as
// "ListOptions in UsersListOptions".
func undocumentedMembers(f *ast.File) []string {
	var missing []string
	ast.Inspect(f, func(n ast.Node) bool {
		spec, ok := n.(*ast.TypeSpec)
		if !ok || !spec.Name.IsExported() {
			return true
		}
		var members []*ast.Field
		switch typ := spec.Type.(type) {
		case *ast.StructType:
			members = typ.Fields.List
		case *ast.InterfaceType:
			members = typ.Methods.List
		}
		for _, member := range members {
			if member.Doc != nil || member.Comment != nil {
				continue
			}
			if member.Names == nil {
				missing = append(missing, types.ExprString(member.Type)+" in "+spec.Name.Name)
			}
			for _, name := range member.Names {
				if name.IsExported() {
					missing = append(missing, spec.Name.Name+"."+name.Name)
				}
			}
		}
		return true
	})
	return missing
}

func TestDocLinks(t *testing.T) {
	imp := sdkImporter(t)
	for _, p := range readDocs(t) {
		for _, f := range slices.Concat(p.files, p.examples) {
			for _, group := range docComments(f) {
				for _, link := range p.brokenLinks(imp, group.Text()) {
					t.Errorf("%s: the doc link [%s] does not resolve; link a package that the "+
						"SDK does not import with a URL", p.fset.Position(group.Pos()), link)
				}
			}
		}
	}
}

// TestDocComments checks that each member of a public type has a doc comment, and that no comment
// deprecates anything: editors and linters then warn each application that uses it. Let the test
// allow the first deprecation that is meant.
func TestDocComments(t *testing.T) {
	for _, p := range readDocs(t) {
		for _, f := range p.files {
			for _, group := range docComments(f) {
				if strings.Contains("\n"+group.Text(), "\nDeprecated: ") {
					t.Errorf("%s: the comment deprecates what it documents",
						p.fset.Position(group.Pos()))
				}
			}
			for _, member := range undocumentedMembers(f) {
				t.Errorf("%s: %s has no doc comment", p.fset.Position(f.Pos()).Filename, member)
			}
		}
	}
}

// TestDocExamples checks that each service and each decision method has an Example named after
// it.
func TestDocExamples(t *testing.T) {
	examples := map[string]bool{}
	for _, f := range readDocs(t)[0].examples {
		for _, decl := range f.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok {
				examples[fn.Name.Name] = true
			}
		}
	}
	services := slices.Sorted(maps.Keys(clientServices()))
	for _, name := range slices.Concat(decisionMethods, services) {
		if want := "Example" + strings.Replace(name, ".", "_", 1); !examples[want] {
			t.Errorf("%s has no Example; add %s", name, want)
		}
	}
}

// TestDocRules checks the doc comment of every public method that a wire case binds to an
// operation against the operation registry.
func TestDocRules(t *testing.T) {
	docs := readDocs(t)[0].funcDocs()
	for method, ids := range buildOperationMap(wireCases(t)).Methods {
		var ops []rest.Op
		for _, id := range ids {
			op, ok := rest.Default().Op(id)
			if !ok {
				t.Errorf("%s calls %s, which the operation registry does not hold", method, id)
			}
			ops = append(ops, op)
		}
		for _, problem := range docRuleProblems(docs[method], ops) {
			t.Errorf("the doc comment of %s %s", method, problem)
		}
	}
}

// TestDocChecksFindProblems gives each check above documentation with problems, as the SDK's own
// has none.
func TestDocChecksFindProblems(t *testing.T) {
	links := readDocs(t)[0].brokenLinks(sdkImporter(t), `
[Client] [Client.Check] [*Error] [permit.New] [models.User] [models.UserRead] [context] [errors.Is]
[Client.Users] [github.com/permitio/permit-golang/v2/models.Optional.Get] [Nothing]
[Client.Nothing] [Nothing.Get] [models.Optional.Nothing] [errors.Nothing] [nowhere.Thing]

	- [Listed] is in a list, and [text] names no package.
`)
	if diff := cmp.Diff([]string{
		"models.User", "Nothing", "Client.Nothing", "Nothing.Get",
		"models.Optional.Nothing", "errors.Nothing", "nowhere.Thing", "Listed", "text",
	}, links); diff != "" {
		t.Errorf("the broken links differ (-want +got):\n%s", diff)
	}

	f, err := parser.ParseFile(token.NewFileSet(), "sdk.go", `package sdk
type Options struct {
	Base
	// Doc is documented.
	Doc string
	Line string // Line is documented.
	Bare, hidden string
}
type Getter interface{ Get() }
type internal struct{ Field int }
`, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{"Base in Options", "Options.Bare", "Getter.Get"},
		undocumentedMembers(f)); diff != "" {
		t.Errorf("the members without a comment differ (-want +got):\n%s", diff)
	}

	list := rest.Op{Idempotent: true, KeyLevel: rest.EnvironmentLevel}
	for _, tc := range []struct {
		name, text string
		op         rest.Op
		want       []string
	}{
		{name: "a list", text: "It needs an environment-level\nAPI key.", op: list},
		{
			name: "the phrases of other operations", op: list,
			text: "Container PDP only. It waits for sync, is sent again only after a 429, or is " +
				"sent once. It needs a project-level API key.",
			want: []string{
				`says "container PDP only", which is not so`,
				`says "waits for sync", which is not so`,
				`says "sent again only after a 429", which is not so`,
				`says "sent once", which is not so`,
				`does not say "environment-level API key"`,
			},
		},
		{
			name: "a create that waits, of the container", text: "A create.",
			op: rest.Op{ContainerOnly: true, WaitsForSync: true, KeyLevel: rest.ProjectLevel},
			want: []string{
				`does not say "container PDP only"`,
				`does not say "waits for sync"`,
				`does not say "sent again only after a 429"`,
				`does not say "project-level API key"`,
			},
		},
		{
			name: "an operation that is not retried", text: "A rotation.",
			op: rest.Op{NoRetry: true, KeyLevel: rest.OrganizationLevel},
			want: []string{
				`does not say "sent once"`, `does not say "organization-level API key"`,
			},
		},
	} {
		// What holds of one operation of a method holds of the method, whatever comes after it.
		for _, ops := range [][]rest.Op{{tc.op}, {tc.op, list}} {
			if diff := cmp.Diff(tc.want, docRuleProblems(tc.text, ops)); diff != "" {
				t.Errorf("%s: the problems differ (-want +got):\n%s", tc.name, diff)
			}
		}
	}
}
