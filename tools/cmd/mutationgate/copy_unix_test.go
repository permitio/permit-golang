//go:build unix

package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// copyRepository copies the regular files that git tracks or does not ignore, with their
// content in the work tree and their modes less the write permission, to a git repository
// of its own, in which nothing can be written, created or removed. GIT_DIR names the
// repository, as git sets it for a hook.
func TestCopyRepository(t *testing.T) {
	root := t.TempDir()
	runGit(t, root, "init", "--quiet")
	writeFiles(t, root, map[string]string{
		".gitignore": "/bin/\n", "go.mod": "module m\n", "gone.go": "package m\n",
		"tools/go.mod": "module m/tools\n", "tools/run.sh": "old\n",
		"was-dir/x.go": "package x\n",
	})
	runGit(t, root, "add", ".")
	if err := os.RemoveAll(filepath.Join(root, "was-dir")); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, root, map[string]string{
		"bin/tool": "ignored\n", "tools/new.go": "package tools\n", "tools/run.sh": "new\n",
		"was-dir": "a file now\n",
	})
	if err := errors.Join(os.Remove(filepath.Join(root, "gone.go")),
		os.Chmod(filepath.Join(root, "tools", "run.sh"), 0o755),
		os.Symlink("go.mod", filepath.Join(root, "link"))); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_DIR", filepath.Join(root, ".git"))
	dst := filepath.Join(t.TempDir(), "repo")
	t.Cleanup(func() { removeWorkDir(dst, t.Output()) })
	if err := copyRepository(root, dst); err != nil {
		t.Fatal(err)
	}
	var got []string
	err := filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() == ".git" {
			return fs.SkipDir
		}
		rel, relErr := filepath.Rel(dst, p)
		info, statErr := d.Info()
		if err = errors.Join(relErr, statErr); err == nil {
			got = append(got, info.Mode().String()+" "+filepath.ToSlash(rel))
		}
		return err
	})
	want := "dr-x------ .,-r-------- .gitignore,-r-------- go.mod,dr-x------ tools," +
		"-r-------- tools/go.mod,-r-------- tools/new.go,-r-xr-xr-x tools/run.sh," +
		"-r-------- was-dir"
	if err != nil || strings.Join(got, ",") != want {
		t.Errorf("the copy holds %q, %v; want %q", got, err, want)
	}
	data, err := os.ReadFile(filepath.Join(dst, "tools", "run.sh"))
	if err != nil || string(data) != "new\n" {
		t.Errorf("tools/run.sh holds %q, %v", data, err)
	}
	top, err := gitOutput(filepath.Join(dst, "tools"), "rev-parse", "--show-toplevel")
	if err != nil || !sameDir(strings.TrimSpace(string(top)), dst) {
		t.Errorf("the copy is in the git repository %q, %v", top, err)
	}
	for what, err := range map[string]error{
		"write to a file":  os.WriteFile(filepath.Join(dst, "go.mod"), nil, 0o600),
		"create a file":    os.WriteFile(filepath.Join(dst, "tools", "x"), nil, 0o600),
		"remove a file":    os.Remove(filepath.Join(dst, "tools", "new.go")),
		"write to its git": os.WriteFile(filepath.Join(dst, ".git", "HEAD"), nil, 0o600),
	} {
		if !errors.Is(err, fs.ErrPermission) {
			t.Errorf("a mutant can %s: %v", what, err)
		}
	}
}

// A file that cannot be read is an error, not a copy without it.
func TestCopyRepositoryNeedsEveryFile(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	runGit(t, root, "init", "--quiet")
	writeFile(t, root, "x.go", "package x\n")
	if err := os.Chmod(filepath.Join(root, "x.go"), 0); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "repo")
	if err := copyRepository(root, dst); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("got %v, want %v", err, fs.ErrPermission)
	}
}

// A copy that this process can write to, as root can to a read-only one, is an error, and
// the check leaves nothing in it.
func TestCheckReadOnly(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := checkReadOnly(dir); err == nil || !strings.Contains(err.Error(), "as root") {
		t.Errorf("got %v", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Errorf("the check left %v, %v", entries, err)
	}
	if err := checkReadOnly(filepath.Join(dir, "missing")); err == nil {
		t.Error("no error for a directory that does not exist")
	}
}
