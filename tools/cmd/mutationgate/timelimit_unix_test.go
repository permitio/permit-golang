//go:build unix

package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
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
		// slow is the package whose mutants take longer than the limit, and slowCopy the one
		// whose tests do in the copy of its module.
		slow, slowCopy string
		wantRuns       int
		want           []string
	}{
		{
			name: "in the first module", slow: "m/cmd/tool", wantRuns: 2,
			want: []string{notDone + "1 of the 2 packages", notDone + "0 of the 1 packages"},
		},
		{
			name: "in the last module", slow: "m/tools/x", wantRuns: 3,
			want: []string{
				"**PASS**: The tests detected 2 of the 2 mutants that ran",
				notDone + "0 of the 1 packages",
			},
		},
		{
			name: "in the tests without a mutant", slowCopy: "m/cmd/tool", wantRuns: 2,
			want: []string{notDone + "1 of the 2 packages", notDone + "0 of the 1 packages"},
		},
		{
			name: "while it looks for the mutants to sample", args: []string{"-max-mutants", "9"},
			slow: "m/cmd/tool", wantRuns: 2,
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
					if tt.slow != "" && args[len(args)-1] == filepath.Join(g.root,
						filepath.FromSlash(strings.TrimPrefix(tt.slow, "m/"))) {
						<-ctx.Done()
					}
					if ctx.Err() != nil {
						return 0, ctx.Err()
					}
					return g.fake.run(ctx, bin, dir, args, env)
				}
				copyTest := g.tools.goTest
				g.tools.goTest = func(ctx context.Context, dir string, args, env []string) (
					string, error,
				) {
					if tt.slowCopy != "" && args[len(args)-1] == tt.slowCopy {
						<-ctx.Done()
						return "", ctx.Err()
					}
					return copyTest(ctx, dir, args, env)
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

// runGremlins asks gremlins to end with SIGTERM when its context is done, so that
// gremlins stops the go commands it started and removes its copies of the module, and
// returns the context's error, also when gremlins then exits 0, as it does.
func TestRunGremlinsStopsWithItsContext(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeExecutable(t, dir, "gremlins", "#!/bin/sh\ntrap 'kill $!; : >cleaned; exit 0' TERM\n"+
		"sleep 60 &\n: >started\nwait\n")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		defer cancel()
		waitUntil(time.Minute, func() bool { return exists(filepath.Join(dir, "started")) })
	}()
	code, err := runGremlins(ctx, filepath.Join(dir, "gremlins"), dir, nil, os.Environ())
	if !errors.Is(err, context.Canceled) {
		t.Errorf("exit %d, %v; want %v", code, err, context.Canceled)
	}
	if !exists(filepath.Join(dir, "cleaned")) {
		t.Error("gremlins did not get SIGTERM")
	}
}

// A command that does not end at SIGTERM is killed when its grace is over.
func TestTerminateOnDoneKillsAfterTheGrace(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", "trap '' TERM; echo ready; exec sleep 60")
	terminateOnDone(cmd, 50*time.Millisecond)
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
