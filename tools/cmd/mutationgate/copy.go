package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// copyRepository copies the regular files of the repository at root to dst: those that
// git tracks, as they are in the work tree, and those that it neither tracks nor
// ignores. Symbolic links, which could lead back to the repository, are left out. dst
// keeps the repository's layout, so a module that replaces another one by a relative
// directory, such as the tools module's replacement of the SDK with ../, builds there.
//
// dst is a git repository with no commit, as gremlins' --diff needs one, so a mutant that
// runs git does not reach the real one. All of it is read-only.
func copyRepository(root, dst string) error {
	names, err := gitOutput(root, "ls-files", "-z", "--cached", "--others", "--exclude-standard",
		"--deduplicate")
	if err != nil {
		return err
	}
	for name := range strings.SplitSeq(strings.TrimSuffix(string(names), "\x00"), "\x00") {
		if err = copyFile(filepath.Join(root, name), filepath.Join(dst, name)); err != nil {
			return err
		}
	}
	if _, err = gitOutput(root, "init", "--quiet", dst); err != nil {
		return err
	}
	readOnly := func(perm fs.FileMode) fs.FileMode { return perm &^ 0o222 }
	if err = chmodAll(dst, readOnly); err != nil {
		return err
	}
	return checkReadOnly(dst)
}

// copyFile copies the regular file src to dst, with its mode. It leaves out any other
// file, such as a symbolic link, and one that git tracks but the work tree does not have,
// also when a file is now where its directory was.
func copyFile(src, dst string) (err error) {
	info, err := os.Lstat(src)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) ||
		err == nil && !info.Mode().IsRegular() {
		return nil
	}
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, in.Close()) }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	_, err = io.Copy(out, in)
	return err
}

// chmodAll gives every file and directory at and under dir the permissions that change
// returns for those it has.
func chmodAll(dir string, change func(perm fs.FileMode) fs.FileMode) (err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	return fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return root.Chmod(p, change(info.Mode().Perm()))
	})
}

// checkReadOnly returns an error when a process of this user can create a file in dir
// although its mode is read-only, as root can.
func checkReadOnly(dir string) error {
	f, err := os.CreateTemp(dir, "mutationgate-")
	if errors.Is(err, fs.ErrPermission) {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.Join(fmt.Errorf("a mutant could write to %s, which every other mutant is tested "+
		"in, although it is read-only: do not run mutationgate as root", dir), f.Close(),
		os.Remove(f.Name()))
}

// removeWorkDir removes the work directory, with the read-only copy of the repository
// in it.
func removeWorkDir(dir string, stderr io.Writer) {
	err := chmodAll(dir, func(perm fs.FileMode) fs.FileMode { return perm | 0o700 })
	if err = errors.Join(err, os.RemoveAll(dir)); err != nil {
		_, _ = fmt.Fprintf(stderr, "mutationgate: could not remove %s: %v\n", dir, err)
	}
}
