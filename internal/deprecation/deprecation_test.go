// Package deprecation_test checks that v1 says everywhere that v2 replaces it: in go.mod, in the
// doc comment of each public package, and in the doc comment of each exported identifier of the
// packages that are written by hand.
package deprecation_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const pkgDir = "../../pkg"

// handWritten are the packages whose every exported identifier has a marker. The generated ones,
// models and openapi, have one for the package only.
var handWritten = []string{"api", "config", "enforcement", "errors", "permit"}

// marker matches the last paragraph of a doc comment: it ends with a link to an entry of the
// migration guide.
var marker = regexp.MustCompile(`^Deprecated: (?s:.+)\sSee\s` +
	`https://github\.com/permitio/permit-golang/blob/master/MIGRATION\.md#M-[a-z-]+-[0-9]+\.$`)

func TestModuleIsDeprecated(t *testing.T) {
	goMod, err := os.ReadFile("../../go.mod")
	require.NoError(t, err)

	// go get prints the first line only, so it names v2. A blank line above the module line
	// would end the notice.
	assert.Regexp(t, `^// Deprecated: use github\.com/permitio/permit-golang/v2 .+\n(// .+\n)*`+
		`module github\.com/permitio/permit-golang\n`, string(goMod))
}

func TestEveryPackageIsDeprecated(t *testing.T) {
	entries, err := os.ReadDir(pkgDir)
	require.NoError(t, err)
	packages := 0
	for _, entry := range entries {
		// pkg/tests holds tests and their cleanup command, which nothing can import.
		if entry.Name() == "tests" {
			continue
		}
		packages++
		var docs []*ast.CommentGroup
		for _, file := range parsePackage(t, token.NewFileSet(), entry.Name()) {
			if file.Doc != nil {
				docs = append(docs, file.Doc)
			}
		}
		if assert.Len(t, docs, 1, "package comments of pkg/%s", entry.Name()) {
			assert.Regexp(t, marker, lastParagraph(docs[0]), "package %s", entry.Name())
		}
	}
	assert.Greater(t, packages, len(handWritten))
}

func TestEveryExportedIdentifierIsDeprecated(t *testing.T) {
	for _, name := range handWritten {
		t.Run(name, func(t *testing.T) {
			fset := token.NewFileSet()
			checked := 0
			for _, file := range parsePackage(t, fset, name) {
				for _, id := range exported(file) {
					checked++
					assert.Regexp(t, marker, lastParagraph(id.doc),
						"%s: %s.%s needs a Deprecated paragraph, the last one of its doc comment, "+
							"that links to its entry in MIGRATION.md",
						fset.Position(id.pos), name, id.name)
				}
			}
			assert.NotZero(t, checked, "no exported identifier found")
		})
	}
}

func parsePackage(t *testing.T, fset *token.FileSet, name string) []*ast.File {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(pkgDir, name, "*.go"))
	require.NoError(t, err)
	var files []*ast.File
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		require.NoError(t, err)
		files = append(files, file)
	}
	require.NotEmpty(t, files, "no Go files in pkg/%s", name)
	return files
}

// lastParagraph returns the text of the last paragraph of doc, or "" for a nil doc.
func lastParagraph(doc *ast.CommentGroup) string {
	paragraphs := strings.Split(strings.TrimSpace(doc.Text()), "\n\n")
	return paragraphs[len(paragraphs)-1]
}

type identifier struct {
	name string
	pos  token.Pos
	doc  *ast.CommentGroup
}

// exported returns the functions, the types, the variables and the constants that file exports,
// with the methods of its exported types and interfaces. The fields of a struct are not among
// them: the marker of the type covers them.
func exported(file *ast.File) []identifier {
	var found []identifier
	add := func(prefix string, name *ast.Ident, doc *ast.CommentGroup) {
		if name.IsExported() {
			found = append(found, identifier{name: prefix + name.Name, pos: name.Pos(), doc: doc})
		}
	}
	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			if decl.Recv == nil {
				add("", decl.Name, decl.Doc)
			} else if receiver := receiverType(decl); receiver.IsExported() {
				add(receiver.Name+".", decl.Name, decl.Doc)
			}
		case *ast.GenDecl:
			for _, spec := range decl.Specs {
				switch spec := spec.(type) {
				case *ast.TypeSpec:
					add("", spec.Name, specDoc(decl, spec.Doc))
					if iface, ok := spec.Type.(*ast.InterfaceType); ok && spec.Name.IsExported() {
						for _, method := range iface.Methods.List {
							for _, name := range method.Names {
								add(spec.Name.Name+".", name, method.Doc)
							}
						}
					}
				case *ast.ValueSpec:
					for _, name := range spec.Names {
						add("", name, specDoc(decl, spec.Doc))
					}
				}
			}
		}
	}
	return found
}

// specDoc returns the doc comment of a spec of decl: its own in a group in parentheses, where the
// comment of the group is not enough, and the comment of decl without parentheses.
func specDoc(decl *ast.GenDecl, own *ast.CommentGroup) *ast.CommentGroup {
	if decl.Lparen.IsValid() {
		return own
	}
	return decl.Doc
}

func receiverType(decl *ast.FuncDecl) *ast.Ident {
	expr := decl.Recv.List[0].Type
	if pointer, ok := expr.(*ast.StarExpr); ok {
		expr = pointer.X
	}
	return expr.(*ast.Ident)
}
