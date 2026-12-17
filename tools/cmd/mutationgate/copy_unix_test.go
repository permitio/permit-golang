//go:build unix

package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/mod/modfile"
)

// copyModule copies the directories, which it can always write to, and the regular
// files with their modes, and leaves out symbolic links.
func TestCopyModule(t *testing.T) {
	t.Parallel()
	src := filepath.Join(t.TempDir(), "module")
	writeRepository(t, src, []string{"go.mod", "a/b.go", "a/testdata/c.txt"})
	if err := os.Chmod(filepath.Join(src, "a", "b.go"), 0o755); err != nil {
		t.Fatal(err)
	}
	readOnly := filepath.Join(src, "a", "testdata")
	if err := os.Chmod(readOnly, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(readOnly, 0o700) })
	if err := os.Symlink("a/b.go", filepath.Join(src, "link.go")); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "copy")
	if err := copyModule(src, dst); err != nil {
		t.Fatal(err)
	}
	var got []string
	err := filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dst, p)
		if !d.IsDir() {
			data, readErr := os.ReadFile(p)
			info, statErr := d.Info()
			if err = errors.Join(err, readErr, statErr); err == nil {
				rel += " " + info.Mode().Perm().String()
				if string(data) != fiveLines {
					rel += " with other content"
				}
			}
		}
		got = append(got, filepath.ToSlash(rel))
		return err
	})
	want := ". a a/b.go -rwxr-xr-x a/testdata a/testdata/c.txt -rw------- go.mod -rw-------"
	if err != nil || strings.Join(got, " ") != want {
		t.Errorf("the copy holds %q, %v; want %q", got, err, want)
	}
	if err := copyModule(filepath.Join(src, "missing"), t.TempDir()); err == nil {
		t.Error("no error for a module that does not exist")
	}
}

// checkCopy runs a package's tests in a copy of its module and fails when they
// fail there, as one that reads a file above the module root does.
func TestCheckCopy(t *testing.T) {
	t.Parallel()
	parent := t.TempDir()
	root := filepath.Join(parent, "module")
	writeFiles(t, parent, map[string]string{
		"outside.txt":     "above the module\n",
		"module/go.mod":   "module example.com/m\n\ngo 1.21\n",
		"module/in/in.go": "package in\n\n// F returns 1.\nfunc F() int { return 1 }\n",
		"module/in/in_test.go": "package in\n\nimport \"testing\"\n\n" +
			"func TestF(t *testing.T) {\n\tif F() != 1 {\n\t\tt.Fatal(F())\n\t}\n}\n",
		"module/out/out_test.go": "package out\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\n" +
			"func TestRepositoryFile(t *testing.T) {\n" +
			"\tif _, err := os.ReadFile(\"../../outside.txt\"); err != nil {\n" +
			"\t\tt.Fatal(err)\n\t}\n}\n",
	})
	goPath := lookPath(t, "go")
	r := runner{dir: t.TempDir(), tools: tools{goTest: func(ctx context.Context, dir string,
		args, env []string,
	) (string, error) {
		return runGoTest(ctx, goPath, dir, args, env)
	}}}
	env := append(os.Environ(), "GOFLAGS=-count=1", "GOTOOLCHAIN=local", "GOWORK=off",
		"GOPROXY=off")
	m := goModule{path: "example.com/m", dir: root}
	modFile, err := r.moduleFile(m)
	if err != nil {
		t.Fatal(err)
	}
	in := goPackage{dir: filepath.Join(root, "in"), importPath: "example.com/m/in"}
	out := goPackage{dir: filepath.Join(root, "out"), importPath: "example.com/m/out"}
	if err = r.checkCopy(t.Context(), m, in, modFile, env); err != nil {
		t.Errorf("tests that pass in a copy: %v", err)
	}
	err = r.checkCopy(t.Context(), m, out, modFile, env)
	want := "the tests of example.com/m/out fail without a mutant in a copy of its module"
	if err == nil || !strings.Contains(err.Error(), want) ||
		!strings.Contains(err.Error(), "--- FAIL: TestRepositoryFile") {
		t.Errorf("a test that reads a file above the module: got %v", err)
	}
	if len(r.copies) != 1 {
		t.Errorf("the module was copied %d times", len(r.copies))
	}
}

// replacingModules writes two modules, as the SDK and the tools module are laid
// out: example.com/outer, and in its directory inner the module
// example.com/outer/inner, which replaces the outer module with ../ and whose
// package greet imports it. It returns the inner module.
func replacingModules(t *testing.T) goModule {
	t.Helper()
	outer := t.TempDir()
	writeFiles(t, outer, map[string]string{
		"go.mod": "module example.com/outer\n\ngo 1.21\n",
		"outer.go": "package outer\n\n// Greeting greets name.\n" +
			"func Greeting(name string) string { return \"hello, \" + name + \"!\" }\n",
		"inner/go.mod": "module example.com/outer/inner\n\ngo 1.21\n\n" +
			"require example.com/outer v0.0.0\n\nreplace example.com/outer => ../\n",
		"inner/greet/greet.go": "package greet\n\nimport \"example.com/outer\"\n\n" +
			"// Greet greets name, or the world when name is empty.\n" +
			"func Greet(name string) string {\n\tif name == \"\" {\n\t\tname = \"world\"\n\t}\n" +
			"\treturn outer.Greeting(name)\n}\n",
		"inner/greet/greet_test.go": "package greet\n\nimport \"testing\"\n\n" +
			"func TestGreet(t *testing.T) {\n" +
			"\tif got := Greet(\"x\"); got != \"hello, x!\" {\n\t\tt.Fatal(got)\n\t}\n}\n",
	})
	inner := filepath.Join(outer, "inner")
	return goModule{
		path: "example.com/outer/inner", dir: inner,
		pkgs: []goPackage{{
			dir: filepath.Join(inner, "greet"), importPath: "example.com/outer/inner/greet",
		}},
	}
}

// writeModuleFile makes each replacement by a relative directory absolute, from
// the module root, keeps the rest of go.mod, and copies go.sum beside the module
// file. A module without a go.sum gets none.
func TestWriteModuleFile(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "a repo", "tools")
	const sum = "example.com/c2 v1.2.0/go.mod h1:fake=\n"
	writeFile(t, dir, "go.mod", "module example.com/m/tools\n\ngo 1.21\n\n"+
		"require example.com/m v0.0.0\n\n"+
		"replace example.com/m => ../\n\n"+
		"replace (\n\texample.com/a v1.0.0 => ./fork/a\n\texample.com/b => /abs/b\n"+
		"\texample.com/c => example.com/c2 v1.2.0\n)\n")
	writeFile(t, dir, "go.sum", sum)
	dst := filepath.Join(t.TempDir(), "go.mod")
	if err := writeModuleFile(dir, dst); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	f, err := modfile.Parse(dst, data, nil)
	if err != nil {
		t.Fatalf("%v:\n%s", err, data)
	}
	var got []string
	for _, r := range f.Replace {
		got = append(got, r.Old.String()+" => "+r.New.String())
	}
	want := []string{
		"example.com/m => " + filepath.Dir(dir),
		"example.com/a@v1.0.0 => " + filepath.Join(dir, "fork", "a"),
		"example.com/b => /abs/b",
		"example.com/c => example.com/c2@v1.2.0",
	}
	if !slices.Equal(got, want) || f.Module.Mod.Path != "example.com/m/tools" ||
		len(f.Require) != 1 || f.Go.Version != "1.21" {
		t.Errorf("replacements %q, want %q, in:\n%s", got, want, data)
	}
	if copied, err := os.ReadFile(filepath.Join(filepath.Dir(dst), "go.sum")); err != nil ||
		string(copied) != sum {
		t.Errorf("go.sum beside the module file: %q, %v", copied, err)
	}

	// A module without a go.sum gets none, and a go.mod that is missing or does not
	// parse is an error.
	noSum := t.TempDir()
	writeFile(t, noSum, "go.mod", "module example.com/n\n\ngo 1.21\n")
	dst = filepath.Join(t.TempDir(), "go.mod")
	if err := writeModuleFile(noSum, dst); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dst), "go.sum")); !errors.Is(err,
		fs.ErrNotExist) {
		t.Errorf("a go.sum for a module without one: %v", err)
	}
	broken := t.TempDir()
	writeFile(t, broken, "go.mod", "module example.com/n\n\nreplace example.com/x =>\n")
	for _, dir := range []string{broken, t.TempDir()} {
		if err := writeModuleFile(dir, filepath.Join(t.TempDir(), "go.mod")); err == nil {
			t.Errorf("%s: no error", dir)
		}
	}
}
