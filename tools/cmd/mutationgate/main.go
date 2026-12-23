// Command mutationgate runs gremlins mutation testing on the Go lines a change adds
// or edits, or on every Go file, of the packages in the directories it is given,
// with every test run it starts bounded in time, memory and output, and fails when
// the tests detect too few of the mutants.
//
// It is copied from the mutation gate of the Permit.io Terraform provider
// (internal/acctest/mutationgate at commit 379892f) and adapted to a repository
// with more than one module, whose programs are package main in subdirectories.
//
// gremlins alone cannot serve as the gate, so mutationgate wraps it, and runs it once
// per package, on the package's directory with its subdirectories left out:
//
//   - gremlins bounds a test run by a timeout, a multiple of the time the tests take
//     without a mutant (-timeout-coefficient, 1 to 5), and its memory only by polling,
//     when asked to. mutationgate runs every test process through its own exec
//     subcommand (go test -exec, set in GOFLAGS), which stops the process when it runs
//     longer than -cap, uses more than -memory-mib, writes more than 64 MiB of output,
//     or outlives the go command. On Linux the kernel enforces the memory limit
//     (RLIMIT_AS, as ulimit -v does); macOS does not, so there exec polls the
//     process's physical footprint every 100ms. Before gremlins starts, a probe
//     process that allocates without end must be stopped by the limit, or the run does
//     not start. GOFLAGS also sets go test -p to -workers, so gremlins' coverage run,
//     which tests the packages without a mutant, runs at most that many test processes
//     at a time too. A test process of that run may take half of -cap, so that a
//     mutant of its package has room before the cap counts it as killed.
//     On Unix, exec runs each test process in a process group of its own and
//     kills that group when it stops the test process, when the test process
//     exits, and when exec gets an interrupt, a hangup, SIGTERM or SIGQUIT that
//     would end it or finds its own output closed, so no process the test starts
//     in that group is left running. A process that leaves the group is not
//     covered. exec itself leaves the process group of a mutant's go command, which
//     gremlins kills at its timeout, so that it is there to stop the test process then.
//   - gremlins tests every mutant in the module itself, with the mutated file laid over
//     the original (go test -overlay). A mutant that writes to or removes a file of
//     the module would change the work tree, and what every later mutant, and the one
//     that another worker is testing, is tested with. mutationgate copies the
//     repository's files once, makes the copy read-only, and runs gremlins there, so
//     such a write fails, for a test as for a mutant. The copy is a git repository with
//     no commit, and has no symbolic link and no file that git ignores. gremlins first
//     runs the tests of the package without a mutant there, and tests no mutant when
//     one fails; the run then does not pass. Name a test that needs the repository's
//     history TestRepository... and skip it with -skip. A test that builds or reads the
//     source of its own package gets it without the mutant.
//   - gremlins counts a timed-out mutant as neither killed nor lived, also one whose
//     build did not end, and passes with a mutant that has no result, such as one whose
//     compiler ran out of memory. mutationgate counts killed and timed-out mutants as
//     detected, and fails when detected / (detected + lived) is below -threshold. The
//     run does not pass when a mutant has no result, or when more mutants have one than
//     exec started test processes. A mutant that did not build is not counted, but the
//     report lists it: gremlins does not tell one that does not compile from a build
//     that failed for another reason, such as a full disk.
//   - gremlins exits 0 when it finds no mutant at all. With -base, mutationgate
//     does not start gremlins when no Go line changed, passes with a notice then or
//     when the changed lines hold nothing to mutate, and otherwise fails with exit
//     code 2 when no mutant ran, as when none of them built. With -all, a module
//     that holds nothing to mutate passes with a notice, one whose mutants are all
//     on lines no test covers or did not build fails with exit code 2, and so does
//     a run in which no mutant ran in any module.
//   - gremlins reads which lines changed from git, with the user's git config, and
//     takes them all. mutationgate reads the changed lines itself, with git diff -U0
//     and without the user's and the system's git config, and chooses those with code
//     that Go's coverage counts, or a sample of them. Its git subcommand, first on
//     gremlins' PATH, answers gremlins' git commands with exactly those lines. Every
//     other git command runs the real git. The gate fails when gremlins skips a mutant
//     on a chosen line or tests one on another line.
//   - gremlins turns on more operators from one version to the next. mutationgate sets
//     them: conditionals, increments, arithmetic and negatives.
//
// With -max-mutants, at most that many mutants run in all the directories, or the
// mutants of the sample's first line when that line alone holds more. gremlins
// first finds the mutants on the lines in scope without testing them (--dry-run),
// and when more of them would run than the budget, the gate tests a sample: it
// goes round-robin over the files, each round taking the next line of every file,
// with the files and the lines of each in an order fixed by the commit HEAD names.
// While there are no more files than the budget, every file gets a line; with
// more, the order of the files decides which of them the sample covers. Each
// module's report states the share of the mutants, lines and files the sample
// covers.
//
// With -time-limit, the gate stops a run that takes longer, however many mutants are
// left: it ends gremlins, starts no other package, and reports each module with a
// package left as one that did not complete, with exit code 2. In CI a limit some
// minutes below the job's leaves time to report that and to upload the report, as a job
// that reaches its own limit is cancelled.
//
// Test runs skip the tests that -skip matches, by default the live tests
// (^TestLive), which need Permit, and do not use the test cache (-count=1). -tags
// passes build tags to go list, gremlins and go test.
//
// mutationgate runs on Linux and macOS, anywhere in a git repository. Give it the
// directories to mutate: a module's root mutates every package of the module, and
// another directory the packages at or under it. With -base, a changed Go file in
// a module that none of the directories is in fails the run. -gremlins names the
// gremlins executable: a path from the working directory, or a name on PATH.
// bin/mutationgate -h lists every flag with its default. Build it first, because
// go run reports every non-zero exit as 1:
//
//	go -C tools build -o ../bin/mutationgate ./cmd/mutationgate
//	bin/mutationgate -gremlins bin/gremlins -skip '^(TestLive|TestRepository)' \
//	  -base origin/master . tools
//	bin/mutationgate -gremlins bin/gremlins -skip '^(TestLive|TestRepository)' \
//	  -all tools/cmd/cicheck
//
// Locally, pass a -memory-mib below any memory watchdog on the machine, so that the
// gate's limit, not the watchdog, stops a runaway test process.
//
// An interrupt (Ctrl-C), a hangup, SIGTERM or SIGQUIT stops the run as -time-limit does,
// and the gate removes its work directory. SIGKILL leaves gremlins running, and the work
// directory, mutationgate-*, in the temporary directory. The copy of the repository in it
// is read-only: make it writable with chmod -R u+w to remove it.
//
// The report has a section for each module. It goes to stdout and, with -summary,
// to that file as Markdown. The last line mutationgate prints is its verdict:
// PASS, FAIL or DID NOT RUN.
//
// Exit codes:
//
//	0  in every module, the tests detect at least -threshold percent of the
//	   mutants that ran, no Go line changed, the changed lines hold nothing to
//	   mutate, the module holds nothing to mutate (with -all, while mutants ran in
//	   another module), or the sample holds none of the module's mutants that would
//	   run
//	1  in a module, the tests detect fewer than -threshold percent of the mutants
//	   that ran
//	2  the run did not complete: the command line is wrong, a directory is in no
//	   module, a changed Go file is in a module that none of the directories is in,
//	   a Go file to mutate does not parse, the memory limit is not enforced, the
//	   repository cannot be copied or its copy made read-only, gremlins failed, as it
//	   does when a package's tests fail without a mutant, the run reached -time-limit or a
//	   signal stopped it, a mutant was left unrun, without a result or on other lines than
//	   the gate chose, exec or the git shim could not do its part, Go lines changed and no
//	   mutant on them ran, or with -all a directory holds no code that Go's coverage counts
//	   to mutate, none of a module's mutants ran, or no mutant ran in any module; 2 wins
//	   over 1
package main

import (
	"fmt"
	"io"
	"os"
	"runtime"
)

const (
	exitPassed    = 0
	exitFailed    = 1
	exitDidNotRun = 2
)

const (
	commandExec     = "exec"
	commandAllocate = "allocate"
)

func main() {
	os.Exit(dispatch(os.Args[1:], os.Stdout, os.Stderr))
}

// dispatch runs the gate, or one of the subcommands the gate runs itself as: exec,
// which go test runs each test binary with, allocate, the memory limit probe, and
// git, which gremlins runs as the git command.
func dispatch(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case commandExec:
			return runExecCommand(args[1:], stderr)
		case commandAllocate:
			return runAllocate(args[1:], stdout, stderr)
		case commandGit:
			return runGitShim(args[1:], stdout, stderr)
		}
	}
	if runtime.GOOS == "windows" {
		_, _ = fmt.Fprintln(stderr, "mutationgate: runs on Linux and macOS only")
		_, _ = fmt.Fprintln(stdout, "mutationgate: DID NOT RUN")
		return exitDidNotRun
	}
	t, err := systemTools()
	if err != nil {
		return sink{stdout: stdout, stderr: stderr}.didNotRun(err)
	}
	ctx, stop := stopOnSignal()
	defer stop()
	return runGate(ctx, args, stdout, stderr, t)
}
