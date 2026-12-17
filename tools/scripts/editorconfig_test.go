package scripts

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// editorconfigChecker is the tool that tools/go.mod pins and the prek hook runs.
const editorconfigChecker = "github.com/editorconfig-checker/editorconfig-checker/v4/cmd/" +
	"editorconfig-checker"

// TestEditorconfig checks what .editorconfig accepts and what it refuses, by a run of the pinned
// checker on a file for each rule. The go command needs the checker's module in the module cache,
// or access to the Go module proxy.
func TestEditorconfig(t *testing.T) {
	t.Parallel()
	checker := filepath.Join(t.TempDir(), "editorconfig-checker")
	build := runScript(t, ".", nil, "go", "build", "-o", checker, editorconfigChecker)
	build.check(t, 0)
	line := func(n int) string { return "// " + strings.Repeat("x", n-3) + "\n" }
	// files has the content of each file and, for one that breaks a rule, what the checker
	// reports for it.
	files := map[string]struct{ content, want string }{
		"function.go": {content: "package a\n\nfunc F() int {\n\treturn 1\n}\n"},
		"go.mod":      {content: "module example.com/a\n\ngo 1.26.0\n"},
		"README.md":   {content: "# Title\n\n- a list\n  - in a list\n"},
		"x.yml":       {content: "a:\n  b: 1\n"},
		"x.yaml":      {content: "a:\n  - 1\n"},
		"run.sh":      {content: "#!/bin/sh\nif true; then\n  echo hi\nfi\n"},
		"notes.txt":   {content: "\u00e9t\u00e9\n    indented\n"},
		"100.go":      {content: line(100)},
		"120.md":      {content: line(120)},
		// Lines that cannot be wrapped: fixtures, spec snapshots and the binary lock.
		"testdata/a.json":          {content: line(300)},
		"pkg/testdata/a.json":      {content: line(300)},
		"tools/specs/openapi.json": {content: line(300)},
		"tools/binaries.lock":      {content: line(130)},

		"crlf.go":        {"package a\r\n", "wrong line endings or no final newline"},
		"no-newline.txt": {"text", "wrong line endings or no final newline"},
		"trailing.go":    {"package a \n", "1: trailing whitespace"},
		"trailing.md":    {"text  \n", "1: trailing whitespace"},
		"spaces.go": {
			"package a\n\nfunc F() {\n    return\n}\n",
			"4: wrong indentation type (spaces instead of tabs)",
		},
		"101.go":  {line(101), "1: line too long (101 instead of 100)"},
		"101.txt": {line(101), "1: line too long (101 instead of 100)"},
		"tab.yml": {"a:\n\tb: 1\n", "2: wrong indent style found (tabs instead of spaces)"},
		"three.yaml": {
			"a:\n   b: 1\n", "2: wrong amount of left-padding spaces(want multiple of 2)",
		},
		"tab.sh": {"if x; then\n\ty\nfi\n", "2: wrong indent style found (tabs instead of spaces)"},
		"latin1.txt": {
			strings.Repeat("Le th\xe9 est fran\xe7ais et tr\xe8s bon.\n", 5),
			`wrong character encoding ("ISO-8859-1" instead of "utf-8")`,
		},
	}
	parent := t.TempDir()
	// The .editorconfig above the repository asks for tabs, which the repository's leaves unset
	// for Markdown and text: the indented ones pass only while that file says root = true.
	contents := map[string]string{
		"../.editorconfig": "root = true\n\n[*]\nindent_style = tab\n",
		".editorconfig":    readFile(t, repositoryFile(".editorconfig")),
	}
	for name, file := range files {
		contents[name] = file.content
	}
	root := filepath.Join(parent, "repo")
	writeFiles(t, root, contents)

	// Without -format, the checker prints annotations in a job of GitHub Actions.
	result := runScript(t, root, nil, checker, append([]string{"-no-color", "-format", "default"},
		slices.Sorted(maps.Keys(files))...)...)

	result.check(t, 1)
	// The report has a line "<file>:" for each file that breaks a rule, and an indented line for
	// each rule that it breaks.
	reported := map[string][]string{}
	var name string
	for line := range strings.Lines(result.stdout + result.stderr) {
		line = strings.TrimSuffix(line, "\n")
		if text, ok := strings.CutPrefix(line, "\t"); ok {
			reported[name] = append(reported[name], text)
			continue
		}
		name = strings.TrimSuffix(line, ":")
	}
	for name, file := range files {
		switch got := reported[name]; {
		case file.want == "" && got != nil:
			t.Errorf("%s: reported %q, want nothing", name, got)
		case file.want != "" && !slices.Contains(got, file.want):
			t.Errorf("%s: reported %q, want %q", name, got, file.want)
		}
	}
}
