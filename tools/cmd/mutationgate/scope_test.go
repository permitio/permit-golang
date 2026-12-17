package main

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fixtureFiles is a repository with two modules the tests give, m at the root and
// m/tools, and one they do not, m/extra. Each Go file has five lines.
var fixtureFiles = []string{
	"go.mod", "a.go", "a_test.go", "other_windows.go", "testdata/fix.go", "cmd/tool/main.go",
	"tools/go.mod", "tools/x/x.go", "extra/go.mod", "extra/e.go", "README.md",
}

// fixturePackages are the packages go list reports, by module root.
var fixturePackages = map[string][]goPackage{
	".": {
		{importPath: "m", files: []string{"a.go"}},
		{importPath: "m/cmd/tool", files: []string{"main.go"}},
	},
	"tools": {{importPath: "m/tools/x", files: []string{"x.go"}}},
	"extra": {{importPath: "m/extra", files: []string{"e.go"}}},
}

// fixtureModFiles are the go.mod files of the fixture's modules. The tools module
// replaces the root module with ../, as the repository's tools module does.
var fixtureModFiles = map[string]string{
	"go.mod":       "module m\n\ngo 1.21\n",
	"tools/go.mod": "module m/tools\n\ngo 1.21\n\nrequire m v0.0.0\n\nreplace m => ../\n",
	"extra/go.mod": "module m/extra\n\ngo 1.21\n",
}

// fiveLines is a Go file each of whose five lines holds code in a function body,
// which the gate mutates when it changes.
const fiveLines = "package x; func f() int { n := 1\n\tn += 2\n\tn *= 3\n\tn -= 4\n\treturn n }\n"

// writeRepository writes the files under root, Go files with five lines.
func writeRepository(t *testing.T, root string, files []string) {
	t.Helper()
	for _, name := range files {
		writeFile(t, root, name, fiveLines)
	}
}

// writeFiles writes files, by name relative to root.
func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		writeFile(t, root, name, content)
	}
}

// writeFile writes or replaces the file name, relative to root, and makes its
// directory.
func writeFile(t *testing.T, root, name, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// fixtureRepository writes the fixture files to a new repository root and returns
// it, with tools whose module lists fixturePackages.
func fixtureRepository(t *testing.T, diff string) (string, tools) {
	t.Helper()
	root := t.TempDir()
	writeRepository(t, root, fixtureFiles)
	writeFiles(t, root, fixtureModFiles)
	return root, fixtureTools(root, diff)
}

func fixtureTools(root, diff string) tools {
	return tools{
		diff: func(string, string) ([]byte, error) { return []byte(diff), nil },
		module: func(dir, _ string) (goModule, error) {
			rel, err := filepath.Rel(root, dir)
			if err != nil {
				return goModule{}, err
			}
			rel = filepath.ToSlash(rel)
			m := goModule{path: "m", dir: dir}
			if rel != "." {
				m.path = "m/" + rel
			}
			for _, pkg := range fixturePackages[rel] {
				pkgRel := strings.TrimPrefix(strings.TrimPrefix(pkg.importPath, "m"), "/")
				pkg.dir = filepath.Join(root, filepath.FromSlash(pkgRel))
				m.pkgs = append(m.pkgs, pkg)
			}
			return m, nil
		},
	}
}

// changedDiff returns git diff -U0 output that changes lines of each file.
func changedDiff(lines map[string]string) string {
	var b strings.Builder
	for _, file := range slices.Sorted(maps.Keys(lines)) {
		b.WriteString("--- a/" + file + "\n+++ b/" + file + "\n" + lines[file])
	}
	return b.String()
}

func unitSummary(p plan) []string {
	var out []string
	for _, u := range p.units {
		files := slices.Sorted(maps.Keys(u.lines))
		out = append(out, u.pkg.importPath+" "+strings.Join(files, ","))
	}
	return out
}

func TestPlanRunChangedLines(t *testing.T) {
	diff := changedDiff(map[string]string{
		"a.go":             "@@ -2 +2,2 @@\n-x\n+y\n+z\n",
		"a_test.go":        "@@ -1 +1 @@\n-x\n+y\n",
		"other_windows.go": "@@ -1 +1 @@\n-x\n+y\n",
		"testdata/fix.go":  "@@ -1 +1 @@\n-x\n+y\n",
		"cmd/tool/main.go": "@@ -4 +4 @@\n-x\n+y\n",
		"tools/x/x.go":     "@@ -0,0 +1,5 @@\n+a\n+b\n+c\n+d\n+e\n",
		"README.md":        "@@ -1 +1 @@\n-x\n+y\n",
	})
	root, tl := fixtureRepository(t, diff)
	t.Chdir(root)
	p, err := planRun(tl, gateOptions{base: "main", dirs: []string{".", "tools"}}, root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"m a.go", "m/cmd/tool main.go", "m/tools/x x.go"}
	if got := unitSummary(p); !slices.Equal(got, want) {
		t.Errorf("units %q, want %q", got, want)
	}
	if got := p.units[0].lines["a.go"]; !slices.Equal(got, []lineRange{{2, 3}}) {
		t.Errorf("a.go lines %v", got)
	}
	if !slices.Equal(p.units[1].exclude, []string{"/"}) ||
		!slices.Equal(p.units[0].exclude, []string{"/", `^other_windows\.go$`}) {
		t.Errorf("excluded %q and %q", p.units[0].exclude, p.units[1].exclude)
	}
	root0 := p.modules[0]
	wantNot := []notMutated{
		{"other_windows.go", "go does not build it here (another platform, a build tag or an " +
			"ignored name)"},
		{"testdata/fix.go", "test data"},
	}
	if root0.rel != "." || root0.changedFiles != 4 || !slices.Equal(root0.notMutated, wantNot) {
		t.Errorf("root module %q: %d changed files, not mutated %q", root0.rel,
			root0.changedFiles, root0.notMutated)
	}
	if tools0 := p.modules[1]; tools0.rel != "tools" || tools0.changedFiles != 1 ||
		tools0.module.path != "m/tools" {
		t.Errorf("tools module %+v", tools0)
	}
}

// A directory inside a module mutates the packages at or under it only.
func TestPlanRunInADirectory(t *testing.T) {
	diff := changedDiff(map[string]string{
		"a.go": "@@ -2 +2 @@\n-x\n+y\n", "cmd/tool/main.go": "@@ -4 +4 @@\n-x\n+y\n",
	})
	root, tl := fixtureRepository(t, diff)
	t.Chdir(filepath.Join(root, "cmd"))
	p, err := planRun(tl, gateOptions{base: "main", dirs: []string{"tool"}}, root)
	if err != nil {
		t.Fatal(err)
	}
	if got := unitSummary(p); !slices.Equal(got, []string{"m/cmd/tool main.go"}) {
		t.Errorf("units %q", got)
	}
	want := []notMutated{{"a.go", "outside the directories given"}}
	if got := p.modules[0].notMutated; !slices.Equal(got, want) || p.modules[0].rel != "." ||
		!slices.Equal(p.modules[0].dirs, []string{"cmd/tool"}) {
		t.Errorf("module %+v", p.modules[0])
	}
}

func TestPlanRunAll(t *testing.T) {
	root, tl := fixtureRepository(t, "")
	t.Chdir(root)
	p, err := planRun(tl, gateOptions{all: true, dirs: []string{"."}}, root)
	if err != nil {
		t.Fatal(err)
	}
	if got := unitSummary(p); !slices.Equal(got, []string{"m a.go", "m/cmd/tool main.go"}) {
		t.Errorf("units %q", got)
	}
	if got := p.units[1].lines["main.go"]; !slices.Equal(got, []lineRange{{1, 5}}) {
		t.Errorf("main.go lines %v", got)
	}
	if p.modules[0].changedFiles != 2 || len(p.modules) != 1 {
		t.Errorf("modules %+v", p.modules)
	}

	// Only the lines that hold code in a function body are mutated.
	src, _ := unmark(codeFile)
	writeFile(t, root, "a.go", src)
	p, err = planRun(tl, gateOptions{all: true, dirs: []string{"."}}, root)
	if err != nil {
		t.Fatal(err)
	}
	want := []lineRange{{9, 9}, {12, 14}}
	if got := p.units[0].lines["a.go"]; !slices.Equal(got, want) {
		t.Errorf("a.go lines %v, want %v", got, want)
	}

	// A package whose Go files hold no code, such as one of only a doc.go, has no
	// line to mutate and is not a unit; the packages beside it still are.
	writeFile(t, root, "cmd/tool/main.go", "// Command tool is a fixture.\npackage main\n")
	p, err = planRun(tl, gateOptions{all: true, dirs: []string{"."}}, root)
	if got := unitSummary(p); err != nil || !slices.Equal(got, []string{"m a.go"}) ||
		p.modules[0].changedFiles != 2 {
		t.Errorf("with a file of no code: units %q, %v", got, err)
	}

	// A Go file that does not parse stops the run.
	writeFile(t, root, "cmd/tool/main.go", "package main\n\nfunc {\n")
	_, err = planRun(tl, gateOptions{all: true, dirs: []string{"."}}, root)
	wantErr := "cannot tell the code lines of a Go file that does not parse: " +
		"cmd/tool/main.go:3:6: "
	if err == nil || !strings.HasPrefix(err.Error(), wantErr) {
		t.Errorf("with a file that does not parse: got %v, want an error that starts with %q",
			err, wantErr)
	}
}

// The marked files are Go files whose lines start with a mark and a |. The mark is the
// first of the sets of lines that codeLines returns that holds the line: b for code in
// a function body that Go's coverage counts, which the gate mutates, u for code in a
// body that coverage does not count, o for code outside those bodies, and . for a line
// in none of them.

// codeFile holds comments, imports and a raw string.
const codeFile = ".|// Package x is a fixture.\n" +
	".|package x\n" +
	".|\n" +
	".|import (\n" +
	".|\t\"fmt\"\n" +
	".|)\n" +
	".|\n" +
	".|//line other.go:100\n" + // a comment that changes the lines go reports
	"b|func f() { fmt.Print(1)\n" +
	".|\t// a comment in a function\n" +
	".|\n" +
	"b|\tfmt.Println(`a raw string\n" +
	"b|over\n" +
	"b|three lines`)\n" +
	"o|} /* a comment\n" +
	".|on two lines */\n" +
	".|// v is one.\n" +
	"o|var v = 1\n"

// bodiesFile holds code inside and outside function bodies. Go's coverage counts only
// the code between the braces of a function's body, so gremlins reports every mutant
// outside them as on a line no test covers.
const bodiesFile = `
.|package x
.|
o|type pair struct{ a, b int }
.|
o|var limits = struct{ reason string }{
o|	reason: "strings joined " +
o|		"over two lines",
o|}
.|
o|var dec = func(n int) int { // a function literal in a package-level variable
b|	return n - 1
o|}(2) * 3
.|
o|func (p pair) sum() int {
b|	return p.a + p.b
o|}
.|
o|func grow(a [2 + 1]int) [2 * 3]int { // a signature with mutants
b|	return [2 * 3]int{a[0] - 1} }
.|
.|// one is one.
b|func one() int { return 2 - 1 }
.|
o|func _() { _ = func() int { return 2 - 1 }() } // coverage leaves out func _
.|
o|const limit = 1 << 10
`

// uncountedFile holds code in function bodies that Go's coverage counts in no block,
// so gremlins reports every mutant there as on a line no test covers: a switch, type
// switch or select clause up to its colon, and the rest of a statement after the body
// of a function literal in it, up to the { of the statement's own body. Around such
// code it holds code that coverage counts.
const uncountedFile = `
.|package x
.|
b|func apply(f func() int, n int) int { return f() + n }
.|
o|func clauses(a, b int, ch chan int, x any) int {
b|	switch {
u|	case a+1 > b:
b|		return 1
u|	case a*2 < b,
u|		a-3 == b:
b|		return 2
b|	case a > 9: return 3
b|	case a > 8:break // counted code right after the colon
u|	default:
b|	}
b|	select {
u|	case ch <- a + 1:
u|	default:
b|	}
b|	switch x.(type) {
u|	case [2 + 1]int:
b|	}
b|	switch {
u|	case apply(func() int { // a function literal in a case clause
b|		return a + 1
u|	}, 0) > 2:
b|	}
b|	return 0
o|}
.|
o|func tails(n int) (r int) {
b|	x := apply(func() int { // counted up to the function literal's {
b|		return n * 2
u|	}, n) * 3
b|	x = apply(func() int { return n - 1 }, n) * 3
b|	if v := apply(func() int {
b|		return n
u|	}, n); v > 2 { // the rest of an if statement's head
b|		x++
b|	} else if apply(func() int {
b|		return n
u|	}, 0) > 0 {
b|	}
b|	for i := apply(func() int {
b|		return 0
u|	}, 0); i < n; i++ {
b|	}
b|	for range apply(func() int {
b|		return n
u|	}, 0) + 1 {
b|	}
b|	switch apply(func() int {
b|		return n
u|	}, 1) % 2 {
b|	}
b|	switch y := apply(func() int {
b|		return n
u|	}, 0) - 1; any(y).(type) {
b|	}
b|	switch any(apply(func() int { // in x.(type), where coverage looks at the init only
b|		return n
b|	}, n-1)).(type) {
b|	}
b|L:
b|	x = apply(func() int {
b|		return n
u|	}, 0) + 1 // the rest of a labeled statement
b|	if x < 0 {
b|		goto L
b|	}
b|	defer func() {
b|		r += x
u|	}()
b|	return apply(func() int {
b|		return n
u|	}, apply(func() int { // between two function literals
b|		return n + 2
u|	}, n-1)) / 2
o|}
.|
o|func more(n int, ch chan int) (r int) {
b|	switch {
u|	case n > 1:
b|		r = apply(func() int { // in a case clause's body
b|			return n + 1
u|		}, 0) * 2
b|		r -= n
b|	}
b|	select {
u|	case ch <- apply(func() int { // in a select clause's send
b|		return n - 1
u|	}, 0) + 1:
b|		r = apply(func() int { // in a select clause's body
b|			return n % 3
u|		}, 0) / 2
b|		r += n
u|	default:
b|	}
b|	{
b|		r = apply(func() int { // in a block
b|			return n
u|		}, 0) << 1
b|		r |= n
b|	}
b|L:
b|	for i := 0; i < apply(func() int { // in the condition of a labeled for statement
b|		return n & 1
u|	}, 0)+n; i++ {
b|		r ^= i
b|		continue L
b|	}
b|	for i := 0; i < n; i = apply(func() int { // in a post statement
b|		return i + 1
u|	}, 0) + i {
b|		r--
b|	}
b|	switch y := apply(func() int { // in a switch statement's init
b|		return n
u|	}, 0) * 2; y {
b|	}
b|	switch y := apply(func() int { // in a type switch's init
b|		return n
u|	}, 0) - 1; any(apply(func() int { // and in its x.(type)
b|		return y + 2
u|	}, 0)).(type) {
b|	}
b|	r = apply(func() int {
b|		v := apply(func() int { // in another function literal
b|			return n
u|		}, 0)
b|		return v + 3
u|	}, 0) - 1
b|	return r
o|}
`

// unmark returns the Go source of a marked file, and the marks of its lines.
func unmark(marked string) (string, string) {
	var src, marks strings.Builder
	for line := range strings.Lines(strings.TrimPrefix(marked, "\n")) {
		mark, code, _ := strings.Cut(line, "|")
		marks.WriteString(mark)
		src.WriteString(code)
	}
	return src.String(), marks.String()
}

// The gate mutates only the lines with code that Go's coverage counts, and says of a
// file without one among its changed lines why it is not mutated.
func TestCodeLines(t *testing.T) {
	for name, marked := range map[string]string{
		"comments, imports and a raw string": codeFile,
		"function bodies":                    bodiesFile,
		"code that coverage does not count":  uncountedFile,
	} {
		src, marks := unmark(marked)
		inBody, uncounted, outside, err := codeLines("a.go", []byte(src))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for i, code := range strings.Split(strings.TrimSuffix(src, "\n"), "\n") {
			got := byte('.')
			switch line := i + 1; {
			case inBody[line]:
				got = 'b'
			case uncounted[line]:
				got = 'u'
			case outside[line]:
				got = 'o'
			}
			if got != marks[i] {
				t.Errorf("%s: line %d is %c, want %c: %s", name, i+1, got, marks[i], code)
			}
		}
	}
}

// Directories of one module make one module, which lists each directory once.
func TestPlanRunDirectoriesOfOneModule(t *testing.T) {
	root, tl := fixtureRepository(t, "")
	t.Chdir(root)
	p, err := planRun(tl, gateOptions{all: true, dirs: []string{"cmd/tool", ".", "cmd/tool"}},
		root)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.modules) != 1 || !slices.Equal(p.modules[0].dirs, []string{"cmd/tool", "."}) {
		t.Errorf("modules %+v", p.modules)
	}
	if got := unitSummary(p); !slices.Equal(got, []string{"m a.go", "m/cmd/tool main.go"}) {
		t.Errorf("units %q", got)
	}
}

// Only a regular go.mod outside test data makes a module root; files below another
// one belong to the module above it.
func TestPlanRunModuleRoot(t *testing.T) {
	t.Run("a go.mod in test data", func(t *testing.T) {
		root, tl := fixtureRepository(t, changedDiff(map[string]string{
			"testdata/mod/fix.go": "@@ -1 +1 @@\n-a\n+b\n",
		}))
		writeRepository(t, root, []string{"testdata/mod/go.mod", "testdata/mod/fix.go"})
		t.Chdir(root)
		p, err := planRun(tl, gateOptions{base: "main", dirs: []string{"."}}, root)
		want := []notMutated{{"testdata/mod/fix.go", "test data"}}
		if err != nil || len(p.modules) != 1 || !slices.Equal(p.modules[0].notMutated, want) {
			t.Errorf("modules %+v, %v", p.modules, err)
		}
	})
	t.Run("a directory named go.mod", func(t *testing.T) {
		root, tl := fixtureRepository(t, "")
		if err := os.Mkdir(filepath.Join(root, "cmd", "go.mod"), 0o700); err != nil {
			t.Fatal(err)
		}
		t.Chdir(root)
		p, err := planRun(tl, gateOptions{all: true, dirs: []string{"cmd/tool"}}, root)
		if err != nil || len(p.modules) != 1 || p.modules[0].rel != "." {
			t.Errorf("modules %+v, %v", p.modules, err)
		}
	})
}

func TestPlanRunErrors(t *testing.T) {
	tests := []struct {
		name string
		diff string
		dirs []string
		// edit changes the repository or the tools before the run.
		edit func(t *testing.T, root string, tl *tools)
		want string
	}{
		{
			name: "a change in a module not given",
			diff: changedDiff(map[string]string{
				"a.go": "@@ -2 +2 @@\n-x\n+y\n", "extra/e.go": "@@ -2 +2 @@\n-x\n+y\n",
			}),
			dirs: []string{".", "tools"},
			want: "go lines changed in extra/e.go, in no module of the directories given; give " +
				"the directory of its module too",
		},
		{
			name: "a directory that does not exist",
			dirs: []string{"nope"},
			want: "nope is not a directory",
		},
		{name: "a file", dirs: []string{"a.go"}, want: "a.go is not a directory"},
		{
			name: "a directory outside the repository", dirs: []string{".."},
			want: "is outside the repository",
		},
		{
			name: "a directory beside the repository", dirs: []string{"../sibling"},
			edit: func(t *testing.T, root string, _ *tools) {
				t.Helper()
				writeFile(t, filepath.Dir(root), "sibling/x.go", fiveLines)
			},
			want: "is outside the repository",
		},
		{
			name: "a directory in no module", dirs: []string{"."},
			edit: func(t *testing.T, root string, _ *tools) {
				t.Helper()
				if err := os.Remove(filepath.Join(root, "go.mod")); err != nil {
					t.Fatal(err)
				}
			},
			want: "directory . is in no Go module of the repository",
		},
		{
			name: "go list fails", dirs: []string{"."},
			edit: func(_ *testing.T, _ string, tl *tools) {
				tl.module = func(string, string) (goModule, error) {
					return goModule{}, errors.New("go list: broken")
				}
			},
			want: "go list: broken",
		},
		{
			name: "go list reports another module root", dirs: []string{"tools"},
			edit: func(_ *testing.T, root string, tl *tools) {
				tl.module = func(string, string) (goModule, error) {
					return goModule{path: "m", dir: root}, nil
				}
			},
			want: "reports the module root",
		},
		{
			name: "git diff fails", dirs: []string{"."},
			edit: func(_ *testing.T, _ string, tl *tools) {
				tl.diff = func(string, string) ([]byte, error) {
					return nil, errors.New("git diff: unknown revision")
				}
			},
			want: "unknown revision",
		},
		{
			name: "a diff the gate cannot read", dirs: []string{"."},
			diff: "--- a/a.go\n+++ b/a.go\n@@ bad @@\n", want: "cannot read the hunk header",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root, tl := fixtureRepository(t, tt.diff)
			if tt.edit != nil {
				tt.edit(t, root, &tl)
			}
			t.Chdir(root)
			_, err := planRun(tl, gateOptions{base: "main", dirs: tt.dirs}, root)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want an error with %q", err, tt.want)
			}
		})
	}
}

func TestExcludedFiles(t *testing.T) {
	dir := t.TempDir()
	writeRepository(t, dir, []string{
		"a.go", "a_test.go", "b_windows.go", "c.go", "README.md", "sub/d.go", "e.go.txt",
	})
	got, err := excludedFiles(goPackage{dir: dir, files: []string{"a.go", "c.go"}})
	want := []string{"/", `^b_windows\.go$`}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %q, %v; want %q", got, err, want)
	}
	if _, err := excludedFiles(goPackage{dir: filepath.Join(dir, "missing")}); err == nil {
		t.Error("no error for a directory that does not exist")
	}
}

// The diff the git shim gives gremlins adds exactly the lines in scope, and reads
// back as them.
func TestScopeDiff(t *testing.T) {
	lines := map[string][]lineRange{"main.go": {{9, 9}, {3, 4}}, "a.go": {{1, 2}}}
	want := "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -0,0 +1,2 @@\n+\n+\n" +
		"diff --git a/main.go b/main.go\n--- a/main.go\n+++ b/main.go\n" +
		"@@ -2,0 +3,2 @@\n+\n+\n@@ -6,0 +9,1 @@\n+\n"
	diff := scopeDiff(lines)
	if string(diff) != want {
		t.Errorf("got\n%s\nwant\n%s", diff, want)
	}
	got, err := parseAddedLines(diff)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got["a.go"], []lineRange{{1, 2}}) ||
		!slices.Equal(got["main.go"], []lineRange{{3, 4}, {9, 9}}) || len(got) != 2 {
		t.Errorf("reads back as %v", got)
	}
	if len(scopeDiff(nil)) != 0 {
		t.Error("no lines give a diff")
	}
}

func TestWithoutLines(t *testing.T) {
	lines := map[string][]lineRange{"a.go": {{1, 5}, {8, 8}}, "b.go": {{2, 3}}}
	got := withoutLines(lines, map[string][]int{"a.go": {1, 3, 8}, "b.go": {2, 3}})
	want := map[string][]lineRange{"a.go": {{2, 2}, {4, 5}}}
	if !maps.EqualFunc(got, want, func(a, b []lineRange) bool { return slices.Equal(a, b) }) {
		t.Errorf("got %v, want %v", got, want)
	}
	got = withoutLines(lines, nil)
	if !maps.EqualFunc(got, lines, func(a, b []lineRange) bool { return slices.Equal(a, b) }) {
		t.Errorf("dropping nothing: got %v", got)
	}
}

func TestIsChanged(t *testing.T) {
	lines := map[string][]lineRange{"a.go": {{2, 4}}}
	for line, want := range map[int]bool{1: false, 2: true, 4: true, 5: false} {
		if got := isChanged(lines, "a.go", line); got != want {
			t.Errorf("line %d: %v", line, got)
		}
	}
	if isChanged(lines, "b.go", 2) {
		t.Error("b.go:2 is changed")
	}
}

func TestLineCount(t *testing.T) {
	for text, want := range map[string]int{"": 0, "a": 1, "a\n": 1, "a\nb": 2, "\n\n": 2} {
		if got := lineCount([]byte(text)); got != want {
			t.Errorf("%q: %d lines, want %d", text, got, want)
		}
	}
}
