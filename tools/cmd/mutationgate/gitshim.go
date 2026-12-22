package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/permitio/permit-golang/v2/tools/internal/execfile"
)

// commandGit is the subcommand the gate puts first on gremlins' PATH as git.
//
// gremlins asks git, in the directory it mutates, for the diff from the ref in --diff
// and for the files that git does not track, which it takes as changed from the first
// line to the last. The gate passes gremlins --diff scopeRef, and git answers with the
// diff the gate wrote, exactly the lines it chose by file name in the package directory,
// and with no untracked file: git tracks none in the copy of the repository that
// gremlins runs in. It runs the real git for every other command, which tests may run.
const commandGit = "git"

// The git commands that gremlins runs, after -C and the directory it mutates.
var (
	diffCommand      = []string{"diff", "--relative", "--merge-base", scopeRef}
	untrackedCommand = []string{"ls-files", "-z", "--others", "--exclude-standard"}
)

// gitShimOptions is the parsed command line of the git subcommand.
type gitShimOptions struct {
	realGit  string
	logPath  string
	diffPath string
	// pkgDir is the package directory that gremlins mutates.
	pkgDir string
	args   []string
}

func runGitShim(args []string, stdout, stderr io.Writer) int {
	opts, err := parseGitShimArgs(args, stderr)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "mutationgate git: %v\n", err)
		return exitFailed
	}
	inPkgDir := []string{"-C", opts.pkgDir}
	if slices.Equal(opts.args, slices.Concat(inPkgDir, untrackedCommand)) {
		return exitPassed
	}
	if slices.Equal(opts.args, slices.Concat(inPkgDir, diffCommand)) {
		diff, readErr := os.ReadFile(opts.diffPath)
		if readErr == nil {
			_, readErr = stdout.Write(diff)
		}
		if readErr != nil {
			shimError(opts.logPath, stderr, fmt.Sprintf("the diff in scope: %v", readErr))
			return exitFailed
		}
		return exitPassed
	}
	//nolint:gosec // G204: the git shim runs the git command the gate found, as a test asks.
	err = syscall.Exec(opts.realGit, append([]string{"git"}, opts.args...), os.Environ())
	shimError(opts.logPath, stderr, fmt.Sprintf("cannot run %s: %v", opts.realGit, err))
	return exitFailed
}

// shimError prints an error of the git subcommand and logs it, which fails the gate.
func shimError(logPath string, stderr io.Writer, detail string) {
	_, _ = fmt.Fprintf(stderr, "mutationgate git: %s\n", detail)
	logEvent(logPath, stderr, event{kind: eventError, binary: commandGit, detail: detail})
}

func parseGitShimArgs(args []string, stderr io.Writer) (gitShimOptions, error) {
	fs := flag.NewFlagSet("mutationgate git", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var opts gitShimOptions
	fs.StringVar(&opts.realGit, "real-git", "", "the git command to run")
	fs.StringVar(&opts.logPath, "log", "", "file to append events to")
	fs.StringVar(&opts.diffPath, "diff", "", "the diff to answer gremlins' git diff with")
	fs.StringVar(&opts.pkgDir, "dir", "", "the package directory that gremlins mutates")
	if err := fs.Parse(args); err != nil {
		return opts, err
	}
	opts.args = fs.Args()
	switch {
	case !filepath.IsAbs(opts.realGit):
		return opts, fmt.Errorf("-real-git %q: need an absolute path", opts.realGit)
	case !filepath.IsAbs(opts.diffPath):
		return opts, fmt.Errorf("-diff %q: need an absolute path", opts.diffPath)
	case !filepath.IsAbs(opts.pkgDir):
		return opts, fmt.Errorf("-dir %q: need an absolute path", opts.pkgDir)
	}
	return opts, nil
}

// writeGitShim writes dir/git, a script that runs the git subcommand of the
// executable self with the paths of opts. self and each path must pass checkPlainPath.
func writeGitShim(dir, self string, opts gitShimOptions) error {
	script := fmt.Sprintf(
		"#!/bin/sh\nexec '%s' %s -real-git='%s' -log='%s' -diff='%s' -dir='%s' -- \"$@\"\n",
		self, commandGit, opts.realGit, opts.logPath, opts.diffPath, opts.pkgDir)
	return execfile.WriteFile(filepath.Join(dir, commandGit), []byte(script), 0o700)
}
