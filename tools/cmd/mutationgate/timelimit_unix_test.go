//go:build unix

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// At -time-limit the gate stops what runs, starts no other package and reports each
// module with an untested package as one that did not complete, with exit code 2. A
// module that was done before the limit keeps its result.
func TestRunGateStopsAtTheTimeLimit(t *testing.T) {
	const notDone = "**DID NOT RUN**: The run did not complete: it reached its time limit of " +
		"1h0m0s (-time-limit) with "
	killed := map[string][]fakeMutant{
		"a.go":             {{2, statusKilled}},
		"cmd/tool/main.go": {{4, statusKilled}},
		"tools/x/x.go":     {{2, statusKilled}},
	}
	tests := []struct {
		name string
		args []string
		// slow is the directory of the package whose mutants take longer than the limit.
		slow     string
		wantRuns int
		want     []string
	}{
		{
			name: "in the first module", slow: "cmd/tool", wantRuns: 2,
			want: []string{notDone + "1 of the 2 packages", notDone + "0 of the 1 packages"},
		},
		{
			name: "in the last module", slow: "tools/x", wantRuns: 3,
			want: []string{
				"**PASS**: The tests detected 2 of the 2 mutants that ran",
				notDone + "0 of the 1 packages",
			},
		},
		{
			name: "while it looks for the mutants to sample", args: []string{"-max-mutants", "9"},
			slow: "cmd/tool", wantRuns: 2,
			want: []string{notDone + "0 of the 2 packages", notDone + "0 of the 1 packages"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The clock of the bubble stands still while the gate works, and jumps to the limit
			// once the slow package is all that is left to wait for.
			synctest.Test(t, func(t *testing.T) {
				g := newGateFixture(t, "", killed)
				runs := 0
				g.tools.gremlins = func(ctx context.Context, bin, dir string, args, env []string) (
					int, error,
				) {
					if ctx.Err() == nil {
						runs++
					}
					if strings.HasSuffix(args[len(args)-1], "/repo/"+tt.slow) {
						<-ctx.Done()
					}
					if ctx.Err() != nil {
						return 0, ctx.Err()
					}
					return g.fake.run(ctx, bin, dir, args, env)
				}

				start := time.Now()
				exit, output, summary := g.run(t,
					append([]string{"-all", "-time-limit", "1h"}, tt.args...), ".", "tools")

				if took := time.Since(start); took != time.Hour {
					t.Errorf("the gate stopped after %s, want its limit of 1h", took)
				}
				if exit != exitDidNotRun ||
					!strings.HasSuffix(output, "\nmutationgate: DID NOT RUN\n") {
					t.Errorf("exit %d, want %d; output:\n%s", exit, exitDidNotRun, output)
				}
				if runs != tt.wantRuns {
					t.Errorf("gremlins started %d times, want %d", runs, tt.wantRuns)
				}
				for _, report := range []string{output, summary} {
					rest := report
					for _, want := range tt.want {
						_, after, found := strings.Cut(rest, want)
						if !found {
							t.Fatalf("no %q, in the order of the modules, in:\n%s", want, report)
						}
						rest = after
					}
				}
			})
		})
	}
}

// A run that ends before its limit has the result it would have without one.
func TestRunGateWithinTheTimeLimit(t *testing.T) {
	t.Parallel()
	g := newGateFixture(t, "", map[string][]fakeMutant{"a.go": {{2, statusKilled}}})
	exit, output, _ := g.run(t, []string{"-all", "-time-limit", "1h"}, ".")
	if exit != exitPassed || !strings.Contains(output, "**PASS**: The tests detected 1 of the 1 ") {
		t.Errorf("exit %d, output:\n%s", exit, output)
	}
}

// When its context is done, runGremlins interrupts gremlins and the go command of its
// coverage run, which gremlins 0.9.1 waits for and does not stop, so that gremlins ends and
// removes its work directory. runGremlins returns the context's error, also when gremlins
// then exits 0.
func TestRunGremlinsStopsWithItsContext(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	goCommand := filepath.Join(dir, "go.pid")
	writeExecutable(t, dir, "gremlins", `#!/bin/sh
trap : INT TERM
sh -c 'echo $$ >go.tmp && mv go.tmp go.pid; exec sleep 60'
: >cleaned
`)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		defer cancel()
		waitUntil(time.Minute, func() bool { return exists(goCommand) })
	}()
	code, err := runGremlins(ctx, filepath.Join(dir, "gremlins"), dir, nil, os.Environ())
	if !errors.Is(err, context.Canceled) {
		t.Errorf("exit %d, %v; want %v", code, err, context.Canceled)
	}
	if !exists(filepath.Join(dir, "cleaned")) {
		t.Error("gremlins was killed before it removed its work directory")
	}
	requireGone(t, readPID(t, goCommand))
}

// An interrupt, as Ctrl-C sends, ends a run as -time-limit does: the gate stops gremlins,
// reports that the run did not complete, and removes its work directory with the read-only
// copy of the repository.
func TestGateStopsOnAnInterrupt(t *testing.T) {
	t.Parallel()
	if signal.Ignored(os.Interrupt) {
		t.Skip("this process started with an interrupt ignored")
	}
	root, dir, tmp := t.TempDir(), t.TempDir(), t.TempDir()
	writeFiles(t, root, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.21\n",
		"a.go":   "package m\n\nfunc add(a, b int) int { return a + b }\n",
	})
	runGit(t, root, "init", "--quiet")
	runGit(t, root, "add", ".")
	runGit(t, root, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--quiet",
		"-m", "m")
	pidFile := filepath.Join(dir, "gremlins.pid")
	writeExecutable(t, dir, "gremlins", fmt.Sprintf(
		"#!/bin/sh\necho $$ >'%[1]s.tmp' && mv '%[1]s.tmp' '%[1]s'\nexec sleep 60\n", pidFile))
	cmd := exec.CommandContext(t.Context(), gateBinary(t), "-all", "-memory-mib",
		strconv.FormatInt(probeLimitMiB(), 10), "-gremlins", filepath.Join(dir, "gremlins"), ".")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "TMPDIR="+tmp)
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	startAndWait(t, cmd, pidFile)
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	err := cmd.Wait()
	const notDone = "\n**DID NOT RUN**: a signal stopped the run: interrupt\n"
	if exitErr, ok := errors.AsType[*exec.ExitError](err); !ok ||
		exitErr.ExitCode() != exitDidNotRun || !strings.Contains(output.String(), notDone) ||
		!strings.HasSuffix(output.String(), "\nmutationgate: DID NOT RUN\n") {
		t.Errorf("the gate: %v, want exit %d; output:\n%s", err, exitDidNotRun, output.String())
	}
	requireGone(t, readPID(t, pidFile))
	if left, err := os.ReadDir(tmp); err != nil || len(left) != 0 {
		t.Errorf("the gate left %v in its temporary directory, %v", left, err)
	}
}

// A command that does not end at an interrupt is killed when its grace is over.
func TestInterruptOnDoneKillsAfterTheGrace(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", "trap '' INT; echo ready; exec sleep 60")
	interruptOnDone(cmd, 50*time.Millisecond)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(stdout, make([]byte, len("ready\n"))); err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := cmd.Wait(); err == nil || time.Since(start) > 30*time.Second {
		t.Errorf("after %s: %v; want it killed long before its sleep ends", time.Since(start), err)
	}
}
