//go:build unix

package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/permitio/permit-golang/v2/tools/internal/execfile"
)

// testMainEnv makes the test binary act as mutationgate, so tests can run its
// subcommands as processes of their own. "unlimited" runs exec with no memory
// limit, a planted defect the memory limit probe must catch, and "orphaned" runs it
// with no memory limit and stops the test process as an orphan once it has written
// something. In "orphaned" mode the probe allocates nothing: it reports one chunk and
// waits to be stopped. "leave-group" makes the test binary a test process that leaves
// its process group (leaveGroupAndWait).
const testMainEnv = "MUTATIONGATE_TEST_MAIN"

func TestMain(m *testing.M) {
	//nolint:forbidigo // The tests start this binary as mutationgate with this variable set.
	mode := os.Getenv(testMainEnv)
	switch mode {
	case "main":
		os.Exit(dispatch(os.Args[1:], os.Stdout, os.Stderr))
	case "unlimited", "orphaned":
		if len(os.Args) > 1 && os.Args[1] == commandExec {
			os.Exit(execWithoutLimit(mode == "orphaned", os.Args[2:]))
		}
		if mode == "orphaned" {
			_, _ = fmt.Fprintf(os.Stdout, "allocated %d MiB\n", allocateChunkMiB)
			time.Sleep(time.Minute)
		}
		os.Exit(dispatch(os.Args[1:], os.Stdout, os.Stderr))
	case "leave-group":
		os.Exit(leaveGroupAndWait(os.Args[1:]))
	}
	code := m.Run()
	if gateDir != "" {
		_ = os.RemoveAll(gateDir)
	}
	os.Exit(code)
}

func notOrphaned() bool { return false }

// firstWrite passes what it is given on to w and then notes that there was a write.
type firstWrite struct {
	w     io.Writer
	wrote atomic.Bool
}

func (f *firstWrite) Write(p []byte) (int, error) {
	n, err := f.w.Write(p)
	f.wrote.Store(true)
	return n, err
}

// execWithoutLimit is the exec subcommand with no memory limit. With stop, it stops
// the test process as an orphan once the process has written something.
func execWithoutLimit(stop bool, args []string) int {
	opts, err := parseExecArgs(args, os.Stderr)
	if err != nil {
		return exitDidNotRun
	}
	stdout := &firstWrite{w: os.Stdout}
	mon := monitor{interval: pollInterval, orphaned: notOrphaned}
	if stop {
		mon.orphaned = stdout.wrote.Load
	}
	return superviseTest(opts, mon, stdout, os.Stderr)
}

// leaveGroupAndWait moves this process from the process group exec started it in to
// the group whose ID is args[0], writes its PID to the file args[1], whole, as
// childScript does, and sleeps for a minute.
func leaveGroupAndWait(args []string) int {
	if len(args) != 2 {
		_, _ = fmt.Fprintln(os.Stderr, "leave-group: need a process group ID and the PID file")
		return exitDidNotRun
	}
	pgid, err := strconv.Atoi(args[0])
	if err == nil {
		err = syscall.Setpgid(0, pgid)
	}
	if err == nil {
		err = os.WriteFile(args[1]+".tmp", []byte(strconv.Itoa(os.Getpid())), 0o600)
	}
	if err == nil {
		err = os.Rename(args[1]+".tmp", args[1])
	}
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "leave-group: %v\n", err)
		return exitDidNotRun
	}
	time.Sleep(time.Minute)
	return exitPassed
}

// supervise runs command under superviseTest with m and returns its exit code, what
// it printed and the event log.
func supervise(
	t *testing.T, limit time.Duration, mon monitor, command ...string,
) (int, string, string) {
	t.Helper()
	logPath := filepath.Join(t.TempDir(), "events.log")
	mon.interval = 10 * time.Millisecond
	if mon.orphaned == nil {
		mon.orphaned = notOrphaned
	}
	var stderr bytes.Buffer
	opts := execOptions{cap: limit, memoryMiB: 4096, logPath: logPath, command: command}
	exit := superviseTest(opts, mon, io.Discard, &stderr)
	log, err := os.ReadFile(logPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return exit, stderr.String(), string(log)
}

// usesMiB returns a memory reader that reports mib for every process.
func usesMiB(mib int64) func(int) (int64, error) {
	return func(int) (int64, error) { return mib << 10, nil }
}

func unreadable(int) (int64, error) { return 0, errors.New("no such process") }

// A test process that ends by itself, or that exec stops while it has no child, gives
// exec its exit code or a failure, and the event log says which.
func TestSuperviseTest(t *testing.T) {
	t.Parallel()
	missing := filepath.Join(t.TempDir(), "missing.test")
	baseline := func(script string) []string {
		return []string{"sh", "-c", script, "sh", "-test.coverprofile=/tmp/c.out"}
	}
	tests := []struct {
		name      string
		cap       time.Duration // a minute when it is 0
		memoryKiB func(int) (int64, error)
		command   []string
		wantExit  int
		wantLog   string // a pattern for the whole event log
	}{
		{
			// A process that has exited but is not yet reaped cannot be measured.
			name: "exits while its memory cannot be read", memoryKiB: unreadable,
			command: []string{"sh", "-c", "sleep 0.2; exit 3"}, wantExit: 3,
		},
		{
			name: "uses exactly the memory limit", memoryKiB: usesMiB(4096),
			command: []string{"sh", "-c", "sleep 0.2"}, wantExit: exitPassed,
		},
		{
			name: "runs without a mutant", command: baseline("exit 0"), wantExit: exitPassed,
			wantLog: `baseline\tsh\t\d+s\n`,
		},
		{
			name: "runs past half the cap without a mutant", cap: 600 * time.Millisecond,
			command: baseline("sleep 30"), wantExit: exitFailed,
			wantLog: `cap\tsh\tran longer than 300ms without a mutant, half the 600ms cap.*\n`,
		},
		{
			// On Linux the kernel stops a test process at the memory limit: the Go runtime
			// reports it and exits 2.
			name: "runs out of memory",
			command: []string{
				"sh", "-c", `echo "fatal error: runtime: out of memory" >&2; exit 2`,
			},
			wantExit: 2,
			wantLog:  `memory\tsh\tran out of memory under the 4096 MiB limit and exited 2\n`,
		},
		{
			name:    "prints out of memory",
			command: []string{"sh", "-c", "echo out of memory >&2; exit 1"}, wantExit: 1,
		},
		{
			name: "is killed by a signal", command: []string{"sh", "-c", "kill -KILL $$"},
			wantExit: exitFailed, wantLog: `signal\tsh\tkilled by a signal: killed\n`,
		},
		{
			name: "cannot start", command: []string{missing}, wantExit: exitFailed,
			wantLog: `error\tmissing\.test\tcannot start: .*\n`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			exit, stderr, log := supervise(t, cmp.Or(tt.cap, time.Minute),
				monitor{memoryKiB: tt.memoryKiB}, tt.command...)
			if exit != tt.wantExit || !regexp.MustCompile("^"+tt.wantLog+"$").MatchString(log) {
				t.Errorf("exit %d, log %q, stderr %q; want exit %d, log %s", exit, log, stderr,
					tt.wantExit, tt.wantLog)
			}
		})
	}
}

// childScript is a shell script, run as sh -c childScript sh FILE, that starts a
// child which sleeps for a minute, writes the child's PID to FILE, and then runs
// rest. The PID file appears whole, so it holds the PID once it exists. The shell's
// own messages are dropped: when the group is killed, the child or mv can die first,
// and the shell may say so before it is killed too.
func childScript(rest string) string {
	return `sleep 60 & exec 2>/dev/null; echo $! > "$1.tmp" && mv "$1.tmp" "$1"; ` + rest
}

// exists reports whether the file at path exists.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// readPID returns the PID that childScript wrote to path.
func readPID(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the child did not start: %v", err)
	}
	var pid int
	if _, err := fmt.Sscan(string(data), &pid); err != nil || pid <= 1 {
		t.Fatalf("PID file %q: %v", data, err)
	}
	return pid
}

// waitUntil polls done until it returns true, for at most limit.
func waitUntil(limit time.Duration, done func() bool) bool {
	for deadline := time.Now().Add(limit); time.Now().Before(deadline); {
		if done() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return done()
}

// requireGone fails the test unless the process pid is gone within ten seconds: a
// killed process whose parent has exited lasts until init reaps it. A process that
// is still running is killed, so that a failing test leaves nothing behind.
func requireGone(t *testing.T, pid int) {
	t.Helper()
	gone := func() bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }
	if !waitUntil(10*time.Second, gone) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Errorf("process %d, which the test process started, outlived exec", pid)
	}
}

// Whatever makes exec stop a test process, the process fails, exec prints and logs
// why, and the processes that the test process started are killed too.
func TestSuperviseTestStopsTheWholeGroup(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		cap  time.Duration // a minute when it is 0
		// watch sets what stops the test process, once started reports that its child
		// runs.
		watch func(mon *monitor, started func() bool)
		rest  string // "wait" when it is empty
		// kind and detail are the event that exec logs and prints.
		kind, detail string
	}{
		{
			// The cap leaves sh room to start the child on a busy machine.
			name: "past the cap", cap: 5 * time.Second,
			kind: eventCap, detail: "ran longer than the 5s cap",
		},
		{
			name: "over the memory limit",
			watch: func(mon *monitor, started func() bool) {
				mon.memoryKiB = func(int) (int64, error) {
					if started() {
						return 5000 << 10, nil
					}
					return 0, nil
				}
			},
			kind: eventMemory, detail: "used 5000 MiB, over the 4096 MiB limit",
		},
		{
			name:  "when its memory cannot be read",
			watch: func(mon *monitor, _ func() bool) { mon.memoryKiB = unreadable },
			kind:  eventError, detail: "cannot read its memory use: no such process",
		},
		{
			name: "past the output budget", rest: "exec yes",
			kind: eventOutput, detail: "wrote more than 64 MiB of output",
		},
		{
			name:   "when the go command exits",
			watch:  func(mon *monitor, started func() bool) { mon.orphaned = started },
			kind:   eventOrphan,
			detail: "outlived the go command that started it (gremlins' timeout)",
		},
		{
			name: "when exec gets a signal",
			watch: func(mon *monitor, started func() bool) {
				signals := make(chan os.Signal, 1)
				go func() {
					if waitUntil(10*time.Second, started) {
						signals <- syscall.SIGTERM
					}
				}()
				mon.signals = signals
			},
			kind: eventSignal, detail: "stopped when exec got a signal: terminated",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			pidFile := filepath.Join(t.TempDir(), "child.pid")
			var mon monitor
			if tt.watch != nil {
				tt.watch(&mon, func() bool { return exists(pidFile) })
			}
			start := time.Now()
			exit, stderr, log := supervise(t, cmp.Or(tt.cap, time.Minute), mon, "sh", "-c",
				childScript(cmp.Or(tt.rest, "wait")), "sh", pidFile)
			wantLog := tt.kind + "\tsh\t" + tt.detail + "\n"
			wantStderr := "mutationgate exec: sh: " + tt.detail + "\n"
			if exit != exitFailed || log != wantLog || stderr != wantStderr {
				t.Errorf("exit %d, log %q, stderr %q; want log %q, stderr %q", exit, log, stderr,
					wantLog, wantStderr)
			}
			// The test process and its child would end by themselves after a minute.
			if elapsed := time.Since(start); elapsed > 30*time.Second {
				t.Errorf("took %s", elapsed)
			}
			requireGone(t, readPID(t, pidFile))
		})
	}
}

// A test process that exits leaves none of the processes it started behind: exec
// kills them once Wait has waited waitDelay for those that hold its output open.
// Where exec polls memory use, which it cannot read once Wait has reaped the test
// process, it waits for Wait too.
func TestSuperviseTestKillsWhatATestProcessLeft(t *testing.T) {
	t.Parallel()
	reaped := func(pid int) (int64, error) {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return unreadable(pid)
		}
		return 1, nil
	}
	for name, script := range map[string]string{
		"a child":                       "exec >/dev/null 2>&1; " + childScript("exit 0"),
		"a child that holds the output": childScript("exit 0"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pidFile := filepath.Join(t.TempDir(), "child.pid")
			exit, stderr, log := supervise(t, time.Minute, monitor{memoryKiB: reaped}, "sh", "-c",
				script, "sh", pidFile)
			if exit != exitPassed || log != "" || stderr != "" {
				t.Errorf("exit %d, log %q, stderr %q", exit, log, stderr)
			}
			requireGone(t, readPID(t, pidFile))
		})
	}
}

// A test process that leaves the process group exec started it in is stopped too:
// killGroup kills it by its PID as well as its group.
func TestSuperviseTestStopsATestProcessThatLeftItsGroup(t *testing.T) {
	t.Parallel()
	// The test process moves to the group of this process, which waits meanwhile.
	other := exec.CommandContext(t.Context(), "sleep", "60")
	startInGroup(other)
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = killGroup(other)
		_ = other.Wait()
	})
	pidFile := filepath.Join(t.TempDir(), "test.pid")
	start := time.Now()
	exit, stderr, log := supervise(t, time.Minute,
		monitor{orphaned: func() bool { return exists(pidFile) }}, "env",
		testMainEnv+"=leave-group", testExecutable(t), strconv.Itoa(other.Process.Pid), pidFile)
	// The test process would end by itself after a minute.
	if elapsed := time.Since(start); exit != exitFailed ||
		!strings.HasPrefix(log, "orphan\tenv\t") || elapsed > 30*time.Second {
		t.Errorf("exit %d after %s, log %q, stderr %q", exit, elapsed, log, stderr)
	}
	requireGone(t, readPID(t, pidFile))
}

// execCommand returns the exec subcommand of mutationgate, which runs command and logs
// to logPath.
func execCommand(t *testing.T, logPath string, command ...string) *exec.Cmd {
	t.Helper()
	args := []string{commandExec, "-cap=1m", "-memory-mib=4096", "-log=" + logPath}
	return exec.CommandContext(t.Context(), gateBinary(t), append(args, command...)...)
}

// startAndWait starts cmd and waits until its test process has written the file
// started.
func startAndWait(t *testing.T, cmd *exec.Cmd, started string) {
	t.Helper()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// A binary just built can take seconds to start on a busy machine.
	if !waitUntil(time.Minute, func() bool { return exists(started) }) {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("the test process did not start; output %q", cmd.Stderr)
	}
}

// The exec subcommand stops the test process with its group when it gets a signal
// that would end it, which the group, in a process group of its own, does not get.
func TestExecStopsTheGroupOnASignal(t *testing.T) {
	t.Parallel()
	for _, sig := range []syscall.Signal{
		syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT,
	} {
		t.Run(sig.String(), func(t *testing.T) {
			t.Parallel()
			// exec inherits this process's signals and leaves one that it started with
			// ignored as it is.
			if signal.Ignored(sig) {
				t.Skipf("this process started with %s ignored", sig)
			}
			dir := t.TempDir()
			pidFile := filepath.Join(dir, "child.pid")
			logPath := filepath.Join(dir, "events.log")
			cmd := execCommand(t, logPath, "sh", "-c", childScript("wait"), "sh", pidFile)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			startAndWait(t, cmd, pidFile)
			pid := readPID(t, pidFile)
			if err := cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			err := cmd.Wait()
			detail := "stopped when exec got a signal: " + sig.String()
			if exitErr, ok := errors.AsType[*exec.ExitError](err); !ok ||
				exitErr.ExitCode() != exitFailed ||
				stderr.String() != "mutationgate exec: sh: "+detail+"\n" {
				t.Errorf("exec: %v, stderr %q; want exit %d", err, stderr.String(), exitFailed)
			}
			log, err := os.ReadFile(logPath)
			if want := "start\tsh\t\nsignal\tsh\t" + detail + "\n"; err != nil ||
				string(log) != want {
				t.Errorf("log %q, %v, want %q", log, err, want)
			}
			requireGone(t, pid)
		})
	}
}

// A signal that exec started with ignored, as nohup leaves a hangup, stays ignored:
// the test process inherits it as ignored, as it did before exec ran it in a process
// group of its own, so it does not stop a test that passes.
func TestExecKeepsAnIgnoredSignalIgnored(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	started, finish := filepath.Join(dir, "started"), filepath.Join(dir, "finish")
	logPath := filepath.Join(dir, "events.log")
	inner := execCommand(t, logPath, "sh", "-c",
		`: >"$1"; while [ ! -e "$2" ]; do sleep 0.05; done`, "sh", started, finish)
	cmd := exec.CommandContext(t.Context(), "sh",
		append([]string{"-c", `trap "" HUP; exec "$0" "$@"`}, inner.Args...)...)
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	startAndWait(t, cmd, started)
	if err := cmd.Process.Signal(syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	// Give a hangup that is not ignored time to stop the test process.
	time.Sleep(300 * time.Millisecond)
	if err := os.WriteFile(finish, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	err := cmd.Wait()
	log, readErr := os.ReadFile(logPath)
	if err != nil || output.Len() != 0 || string(log) != "start\tsh\t\n" {
		t.Errorf("exec: %v, output %q, log %q (%v); want exit 0, no output and only the start",
			err, output.String(), log, readErr)
	}
}

// When the go command that reads exec's output exits, as it does when gremlins'
// timeout kills it, exec's next write finds the pipe closed. exec must not die of
// SIGPIPE, which would leave the test process's group running, but stop the group
// as an orphan.
func TestExecStopsTheGroupWhenItsOutputCloses(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	logPath := filepath.Join(dir, "events.log")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	cmd := execCommand(t, logPath, "sh", "-c",
		childScript("while :; do echo x; sleep 0.01; done"), "sh", pidFile)
	cmd.Stdout = w
	cmd.Stderr = w
	if err = errors.Join(cmd.Start(), w.Close()); err != nil {
		t.Fatal(err)
	}
	// The test process writes once its child runs.
	if _, err = bufio.NewReader(r).ReadString('\n'); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("no output: %v", err)
	}
	pid := readPID(t, pidFile)
	if err = r.Close(); err != nil {
		t.Fatal(err)
	}
	err = cmd.Wait()
	if exitErr, ok := errors.AsType[*exec.ExitError](err); !ok || exitErr.ExitCode() != exitFailed {
		t.Errorf("exec: %v, want exit %d", err, exitFailed)
	}
	log, err := os.ReadFile(logPath)
	want := "start\tsh\t\norphan\tsh\toutlived the go command that started it, which closed " +
		"exec's output (gremlins' timeout)\n"
	if err != nil || string(log) != want {
		t.Errorf("log %q, %v, want %q", log, err, want)
	}
	requireGone(t, pid)
}

// At its timeout, gremlins kills the process group of the go command that started exec.
// exec has left that group, so it is there to stop the test process's group as an orphan.
func TestExecOutlivesTheGoCommandsGroup(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pidFile, logPath := filepath.Join(dir, "child.pid"), filepath.Join(dir, "events.log")
	inner := execCommand(t, logPath, "sh", "-c", childScript("wait"), "sh", pidFile)
	goCommand := exec.CommandContext(t.Context(), "sh",
		append([]string{"-c", `"$0" "$@" & wait`}, inner.Args...)...)
	startInGroup(goCommand)
	startAndWait(t, goCommand, pidFile)
	pid := readPID(t, pidFile)
	if err := killGroup(goCommand); err != nil {
		t.Fatal(err)
	}
	if err := goCommand.Wait(); err == nil {
		t.Error("the go command ended by itself")
	}
	requireGone(t, pid)
	const want = "start\tsh\t\norphan\tsh\toutlived the go command that started it"
	var log []byte
	if !waitUntil(10*time.Second, func() bool {
		log, _ = os.ReadFile(logPath)
		return strings.HasPrefix(string(log), want)
	}) {
		t.Errorf("log %q, want %q", log, want)
	}
}

// gremlins starts the go command of its coverage run in its own process group. exec stays
// in that group, so an interrupt of the group, for which the go command waits for its test
// to end, reaches exec too. exec logs no start, which the gate would count as the test of
// a mutant.
func TestExecStopsTheCoverageRunWithTheGoCommandsGroup(t *testing.T) {
	t.Parallel()
	if signal.Ignored(syscall.SIGINT) {
		t.Skip("this process started with an interrupt ignored")
	}
	dir := t.TempDir()
	pidFile, logPath := filepath.Join(dir, "child.pid"), filepath.Join(dir, "events.log")
	inner := execCommand(t, logPath, "sh", "-c", childScript("wait"), "sh", pidFile,
		"-test.coverprofile="+filepath.Join(dir, "c.out"))
	goCommand := exec.CommandContext(t.Context(), "sh",
		append([]string{"-c", `trap : INT; "$0" "$@"; exit 1`}, inner.Args...)...)
	startInGroup(goCommand)
	startAndWait(t, goCommand, pidFile)
	pid := readPID(t, pidFile)
	if err := syscall.Kill(-goCommand.Process.Pid, syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	requireGone(t, pid)
	if err := goCommand.Wait(); err == nil {
		t.Error("the go command passed")
	}
	log, err := os.ReadFile(logPath)
	const want = "signal\tsh\tstopped when exec got a signal: interrupt\n"
	if err != nil || string(log) != want {
		t.Errorf("log %q, %v, want %q", log, err, want)
	}
}

// killGroup reports nothing for a process that has exited, while its group holds
// only it, not yet reaped (which macOS reports as EPERM), and once Wait has reaped
// it and the group is gone.
func TestKillGroupOfAnExitedProcess(t *testing.T) {
	t.Parallel()
	cmd := exec.CommandContext(t.Context(), "sh", "-c", "exit 0")
	startInGroup(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := strconv.Itoa(cmd.Process.Pid)
	exited := func() bool {
		out, err := exec.CommandContext(t.Context(), "ps", "-o", "stat=", "-p", pid).Output()
		return err == nil && strings.HasPrefix(strings.TrimSpace(string(out)), "Z")
	}
	if !waitUntil(10*time.Second, exited) {
		_ = cmd.Wait()
		t.Fatal("the process did not exit")
	}
	if err := killGroup(cmd); err != nil {
		t.Errorf("before Wait: %v", err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if err := killGroup(cmd); err != nil {
		t.Errorf("after Wait: %v", err)
	}
}

// A test process may write exactly the output budget; only more stops it.
func TestWatchedWriterPassesTheWholeBudget(t *testing.T) {
	watch := &outputWatch{exceeded: make(chan struct{})}
	watch.left.Store(5)
	var out bytes.Buffer
	w := &watchedWriter{w: &out, watch: watch}
	if _, err := w.Write([]byte("12345")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-watch.exceeded:
		t.Fatal("writing the whole budget exceeded it")
	default:
	}
	if _, err := w.Write([]byte("6")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-watch.exceeded:
	default:
		t.Error("writing past the budget did not exceed it")
	}
	if out.String() != "12345" {
		t.Errorf("passed on %q", out.String())
	}
}

// logEvent appends an event as one line, and reports a log it cannot write.
func TestLogEvent(t *testing.T) {
	t.Parallel()
	logPath := filepath.Join(t.TempDir(), "events.log")
	var stderr bytes.Buffer
	logEvent(logPath, &stderr, event{kind: eventCap, binary: "a.test", detail: "ran\nlong"})
	logEvent(logPath, &stderr, event{kind: eventError, binary: "go", detail: "broke"})
	got, err := os.ReadFile(logPath)
	if err != nil || string(got) != "cap\ta.test\tran long\nerror\tgo\tbroke\n" ||
		stderr.Len() != 0 {
		t.Errorf("log %q, %v, stderr %q", got, err, stderr.String())
	}
	logEvent(t.TempDir(), &stderr, event{kind: eventCap, binary: "a.test", detail: "x"})
	if !strings.Contains(stderr.String(), "mutationgate: cannot log the event: ") {
		t.Errorf("a log that cannot be written: stderr %q", stderr.String())
	}
}

func TestWatchedWriterFindsASplitReport(t *testing.T) {
	watch := &outputWatch{exceeded: make(chan struct{})}
	watch.left.Store(outputBudget)
	var out bytes.Buffer
	w := &watchedWriter{w: &out, watch: watch, scan: true}
	for _, part := range []string{"goroutine 1\nfatal error: runt", "ime: out of mem", "ory\n"} {
		if _, err := w.Write([]byte(part)); err != nil {
			t.Fatal(err)
		}
	}
	if !watch.oom.Load() || out.String() != "goroutine 1\nfatal error: runtime: out of memory\n" {
		t.Errorf("oom %v, output %q", watch.oom.Load(), out.String())
	}
}

func TestRunExecCommandRejectsBadArguments(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{},
		{"-cap=1m", "-memory-mib=1"},
		{"-memory-mib=1", "x.test"},
		{"-cap=1m", "x.test"},
		{"-cap=0s", "-memory-mib=1", "x.test"},
	} {
		if exit := runExecCommand(args, &bytes.Buffer{}); exit != exitDidNotRun {
			t.Errorf("%v: exit %d", args, exit)
		}
	}
}

func TestRunAllocate(t *testing.T) {
	t.Parallel()
	var stdout bytes.Buffer
	exit := runAllocate([]string{"-up-to-mib", "64"}, &stdout, &bytes.Buffer{})
	if exit != exitPassed {
		t.Errorf("exit %d", exit)
	}
	if got := stdout.String(); got != "allocated 32 MiB\nallocated 64 MiB\n" {
		t.Errorf("output %q", got)
	}
	stdout.Reset()
	exit = runAllocate([]string{"-up-to-mib", "1"}, &stdout, &bytes.Buffer{})
	if exit != exitPassed || stdout.String() != "allocated 32 MiB\n" {
		t.Errorf("the smallest ceiling: exit %d, output %q", exit, stdout.String())
	}
	for _, args := range [][]string{{}, {"-up-to-mib", "0"}, {"-up-to-mib", "1", "x"}, {"-nope"}} {
		if exit := runAllocate(args, &bytes.Buffer{}, &bytes.Buffer{}); exit != exitDidNotRun {
			t.Errorf("%v: exit %d", args, exit)
		}
	}
}

// probeLimitMiB is small enough to allocate in a test, large enough on Linux for
// the Go runtime's address space reservations, which count against RLIMIT_AS, and
// elsewhere far enough below twice itself that the probe cannot pass both between
// two of exec's memory checks.
func probeLimitMiB() int64 {
	if runtime.GOOS == "linux" {
		return 2048
	}
	return 512
}

func testExecutable(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return self
}

// gateDir is the directory of the mutationgate that makeGate made, which TestMain
// removes.
var gateDir string

// makeGate makes the mutationgate that tests run as a program, once for all tests: a
// script that runs this test binary as mutationgate, which has the mutant when gremlins
// tests one, as a mutationgate that go build makes does not. But the race detector's
// address space reservations cannot start under RLIMIT_AS on Linux, and the gate never
// runs with it, so when the tests run with -race, makeGate builds mutationgate without it.
var makeGate = sync.OnceValues(func() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	if gateDir, err = os.MkdirTemp("", "mutationgate-test-"); err != nil {
		return "", err
	}
	bin := filepath.Join(gateDir, "mutationgate")
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "", errors.New("this test binary has no build information")
	}
	if !slices.Contains(info.Settings, debug.BuildSetting{Key: "-race", Value: "true"}) {
		return bin, execfile.WriteFile(bin, gateScript("main", self), 0o700)
	}
	build := exec.CommandContext(context.Background(), "go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		return "", fmt.Errorf("go build: %w\n%s", err, out)
	}
	return bin, nil
})

// gateScript is a script that runs the test binary self as mutationgate in mode.
func gateScript(mode, self string) []byte {
	return fmt.Appendf(nil, "#!/bin/sh\nexec env %s=%s '%s' \"$@\"\n", testMainEnv, mode, self)
}

func gateBinary(t *testing.T) string {
	t.Helper()
	bin, err := makeGate()
	if err != nil {
		t.Fatal(err)
	}
	return bin
}

func TestProbeMemoryLimit(t *testing.T) {
	t.Parallel()
	limit := probeLimitMiB()
	stoppedAt, err := probeMemoryLimit(gateBinary(t), gateOptions{memoryMiB: limit})
	if err != nil {
		t.Fatal(err)
	}
	if stoppedAt <= 0 || stoppedAt > limit+probeMarginMiB {
		t.Errorf("stopped after %d MiB under a %d MiB limit", stoppedAt, limit)
	}
}

// A probe shows that the limit holds only when the memory limit is what stopped it.
func TestProbeMemoryLimitFails(t *testing.T) {
	t.Parallel()
	// gateAs returns a program that runs this test binary as mutationgate in mode.
	gateAs := func(mode string) string {
		dir := t.TempDir()
		writeExecutable(t, dir, mode, string(gateScript(mode, testExecutable(t))))
		return filepath.Join(dir, mode)
	}
	late := filepath.Join(t.TempDir(), "late")
	writeExecutable(t, filepath.Dir(late), "late", `#!/bin/sh
for arg; do
	case $arg in -log=*) printf 'memory\ttest\tover the limit\n' > "${arg#-log=}" ;; esac
done
echo "allocated 1024 MiB"
exit 1
`)
	for _, tt := range []struct {
		name, self string
		memoryMiB  int64
		want       string
	}{
		{
			"without a limit", gateAs("unlimited"), 64,
			"allocated 128 MiB under a 64 MiB limit and was not stopped",
		},
		{
			"when something else stops it", gateAs("orphaned"), 1024,
			"but not at the 1024 MiB limit (exit status 1; orphan: ",
		},
		{
			"when the limit stops it late", late, 64,
			"allocated 1024 MiB before the 64 MiB limit stopped it",
		},
		{"when it cannot run", "false", 64, "failed before it allocated anything"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := probeMemoryLimit(tt.self, gateOptions{memoryMiB: tt.memoryMiB})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want an error with %q", err, tt.want)
			}
		})
	}
}
