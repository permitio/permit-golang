//go:build unix

package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// gitShimResult is the git shim's exit code, its output and the event log.
type gitShimResult struct {
	exit        int
	output, log string
}

// The git shim needs the absolute paths of the real git, of the diff and of the package
// directory, and leaves the arguments after -- to git.
func TestParseGitShimArgs(t *testing.T) {
	t.Parallel()
	const realGit, diff, dir = "-real-git=/bin/git", "-diff=/w/scope.diff", "-dir=/repo/p"
	opts, err := parseGitShimArgs(
		[]string{realGit, "-log=/w/events.log", diff, dir, "--", "status", "-s"}, t.Output())
	want := gitShimOptions{
		realGit: "/bin/git", logPath: "/w/events.log", diffPath: "/w/scope.diff",
		pkgDir: "/repo/p", args: []string{"status", "-s"},
	}
	if err != nil || !reflect.DeepEqual(opts, want) {
		t.Errorf("got %+v, %v; want %+v", opts, err, want)
	}
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{diff, dir}, `-real-git "": need an absolute path`},
		{[]string{"-real-git=git", diff, dir}, `-real-git "git": need an absolute path`},
		{[]string{realGit, dir}, `-diff "": need an absolute path`},
		{[]string{realGit, "-diff=x", dir}, `-diff "x": need an absolute path`},
		{[]string{realGit, diff}, `-dir "": need an absolute path`},
		{[]string{realGit, diff, "-dir=p"}, `-dir "p": need an absolute path`},
		{[]string{"-nope"}, "flag provided but not defined: -nope"},
	} {
		if _, err := parseGitShimArgs(tt.args, t.Output()); err == nil || err.Error() != tt.want {
			t.Errorf("%q: got %v, want %s", tt.args, err, tt.want)
		}
	}
}

// runGit runs git in dir without the user's and the system's git config.
func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := gitOutput(dir, args...); err != nil {
		t.Fatal(err)
	}
}

// gitShimRun runs the git shim that the gate writes for the package directory pkgDir, with
// this test binary as mutationgate, in pkgDir with args, as gremlins does through its
// PATH. The shim's diff file holds diff, and does not exist when diff is empty.
func gitShimRun(t *testing.T, pkgDir, diff string, args ...string) gitShimResult {
	t.Helper()
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatalf("the shim tests need git on PATH: %v", err)
	}
	dir := t.TempDir()
	opts := gitShimOptions{
		realGit: realGit, pkgDir: pkgDir, logPath: filepath.Join(dir, "events.log"),
		diffPath: filepath.Join(dir, "scope.diff"),
	}
	if diff != "" {
		writeFile(t, dir, "scope.diff", diff)
	}
	if err = writeGitShim(dir, testExecutable(t), opts); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), filepath.Join(dir, commandGit), args...)
	cmd.Dir = pkgDir
	cmd.Env = append(isolateGit(os.Environ()), testMainEnv+"=main")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err = cmd.Run()
	if _, ok := errors.AsType[*exec.ExitError](err); err != nil && !ok {
		t.Fatal(err)
	}
	log, err := os.ReadFile(opts.logPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return gitShimResult{cmd.ProcessState.ExitCode(), out.String(), string(log)}
}

// The git shim answers the git commands that gremlins runs in the package directory with
// the diff in scope and no untracked file, and runs git for every other command, such as
// one that a test runs.
func TestGitShim(t *testing.T) {
	t.Parallel()
	dir, other := t.TempDir(), t.TempDir()
	for _, repo := range []string{dir, other} {
		runGit(t, repo, "init", "--quiet")
		writeFile(t, repo, "new.go", "package x\n")
	}
	diff := string(scopeDiff(map[string][]lineRange{"main.go": {{3, 4}}}))
	untracked := func(dir string) []string {
		return []string{"-C", dir, "ls-files", "-z", "--others", "--exclude-standard"}
	}
	gremlinsDiff := []string{"-C", dir, "diff", "--relative", "--merge-base", scopeRef}
	for _, tt := range []struct {
		name, diff string
		args       []string
		wantExit   int
		// wantOutput and wantLog are the start of the output and of the event log, which
		// are empty when they are "".
		wantOutput, wantLog string
	}{
		{name: "gremlins' diff", diff: diff, args: gremlinsDiff, wantOutput: diff},
		{name: "gremlins' untracked files", diff: diff, args: untracked(dir)},
		{
			name: "untracked files of another directory", diff: diff, args: untracked(other),
			wantOutput: "new.go\x00",
		},
		{
			name: "another command", diff: diff, args: []string{"--version"},
			wantOutput: "git version ",
		},
		{
			name: "a diff from another ref", diff: diff,
			args: []string{"diff", "--merge-base", "main"}, wantExit: 128, wantOutput: "fatal: ",
		},
		{
			name: "no diff file", args: gremlinsDiff, wantExit: exitFailed,
			wantOutput: "mutationgate git: the diff in scope: open ",
			wantLog:    "error\tgit\tthe diff in scope: open ",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := gitShimRun(t, dir, tt.diff, tt.args...)
			if r.exit != tt.wantExit || !strings.HasPrefix(r.output, tt.wantOutput) ||
				!strings.HasPrefix(r.log, tt.wantLog) ||
				(r.output == "") != (tt.wantOutput == "") || (r.log == "") != (tt.wantLog == "") {
				t.Errorf("exit %d, want %d; log %q, output:\n%s", r.exit, tt.wantExit, r.log,
					r.output)
			}
		})
	}
}
