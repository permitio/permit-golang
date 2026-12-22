package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func m(file string, line int, status string) mutation {
	return mutation{
		file: file, line: line, column: 1, kind: "CONDITIONALS_BOUNDARY", status: status,
	}
}

func TestEvaluate(t *testing.T) {
	const (
		killed, lived, timedOut = statusKilled, statusLived, statusRunTimedOut
		notCovered, notViable   = statusNotCovered, statusNotViable
		skipped                 = statusSkipped
	)
	tests := []struct {
		name string
		// all is a run over whole modules, not over the lines changed.
		all       bool
		threshold float64
		// statuses are those of the mutants that gremlins reports.
		statuses []string
		// edit changes the report further.
		edit       func(r *report)
		wantExit   int
		wantNotice string
	}{
		{
			name: "efficacy equal to the threshold passes", threshold: 75,
			statuses: []string{killed, killed, killed, lived, skipped, skipped},
			wantExit: exitPassed, wantNotice: "detected 3 of the 4 mutants that ran: 75.00%",
		},
		{
			name: "efficacy below the threshold fails", threshold: 75.01,
			statuses: []string{killed, killed, killed, lived},
			wantExit: exitFailed, wantNotice: "75.00%, threshold 75.01%",
		},
		{
			name:     "timed-out mutants count as detected, those that did not build not at all",
			statuses: []string{timedOut, statusTimedOut, notCovered, notViable}, threshold: 90,
			wantExit: exitPassed, wantNotice: "detected 2 of the 2 mutants that ran: 100.00%, " +
				"threshold 90%. 1 mutants that did not build (listed below) are not counted.",
		},
		{
			name: "a weak test fails once mutants that did not build are left out", threshold: 50,
			statuses: []string{killed, lived, lived, notViable},
			wantExit: exitFailed, wantNotice: "detected 1 of the 3 mutants that ran: 33.33%",
		},
		{
			name: "changed lines with nothing to mutate pass", statuses: []string{skipped, skipped},
			wantExit:   exitPassed,
			wantNotice: "since the merge base with main hold nothing gremlins",
		},
		{
			name:     "changed lines whose mutants did not build",
			statuses: []string{notViable, notViable, skipped},
			wantExit: exitDidNotRun, wantNotice: "of the 2 mutants in scope, 0 are on lines no " +
				"test covers and 2 did not build (listed below). The cause can be the machine",
		},
		{
			name:     "a whole module whose mutants did not build",
			statuses: []string{notViable}, all: true,
			wantExit: exitDidNotRun, wantNotice: "No mutant ran",
		},
		{
			name:     "no mutant ran, and some are on lines no test covers",
			statuses: []string{notViable, notCovered}, wantExit: exitDidNotRun,
			wantNotice: "No mutant ran: of the 2 mutants in scope, 1 are on lines no test covers " +
				"and 1 did not build",
		},
		{
			name: "a whole module with no Go file", all: true,
			edit: func(r *report) { r.runs = 0 }, wantExit: exitDidNotRun,
			wantNotice: "`.` holds no code that Go's coverage counts to mutate",
		},
		{
			name: "gremlins skipped or tested other lines", statuses: []string{killed, skipped},
			edit:     func(r *report) { r.mismatched = r.mutations[1:] },
			wantExit: exitDidNotRun, wantNotice: "other lines than the gate chose for 1 mutants",
		},
		{
			name: "a mutant was left unrun", statuses: []string{killed, statusRunnable},
			wantExit: exitDidNotRun, wantNotice: "left 1 mutants unrun",
		},
		{
			name: "a mutant has no result", statuses: []string{killed, statusErrored},
			wantExit: exitDidNotRun, wantNotice: "go test failed for 1 mutants",
		},
		{
			name: "gremlins failed on a package", statuses: []string{killed},
			edit:     func(r *report) { r.failure = errors.New("gremlins exited 1 on m/pkg") },
			wantExit: exitDidNotRun, wantNotice: "gremlins exited 1 on m/pkg",
		},
		{
			name: "exec could not apply a limit", statuses: []string{killed},
			edit: func(r *report) {
				r.events = []event{
					{eventCap, "a.test", "ran long"}, {eventError, "a.test", "EPERM"},
				}
			},
			wantExit: exitDidNotRun, wantNotice: "could not do its part: a.test: EPERM",
		},
		{
			name: "stopped test processes do not fail a run", statuses: []string{killed},
			edit: func(r *report) {
				r.events = []event{{eventMemory, "a.test", "used 1700 MiB"}}
			},
			wantExit: exitPassed, wantNotice: "100.00%",
		},
		{
			name:     "every mutant that would run was left out of the sample",
			statuses: []string{skipped}, edit: func(r *report) { r.sampledOut = 3 },
			wantExit: exitPassed, wantNotice: "the 3 that would were left out",
		},
		{
			name:     "only uncovered lines are left after the sample",
			statuses: []string{notCovered}, edit: func(r *report) { r.sampledOut = 2 },
			wantExit: exitPassed, wantNotice: "the 2 that would were left out",
		},
		{
			name: "a sample that ran is measured", threshold: 90,
			statuses: []string{lived}, edit: func(r *report) { r.sampledOut = 5 },
			wantExit: exitFailed, wantNotice: "detected 0 of the 1 mutants that ran",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := report{
				opts: gateOptions{base: "main", all: tt.all, threshold: tt.threshold}, runs: 1,
				scope: moduleScope{rel: ".", dirs: []string{"."}},
			}
			for i, status := range tt.statuses {
				r.mutations = append(r.mutations, m("a.go", i+1, status))
			}
			if tt.edit != nil {
				tt.edit(&r)
			}
			o := r.evaluate()
			if o.exit != tt.wantExit || !strings.Contains(o.notice, tt.wantNotice) {
				t.Errorf("got exit %d %q, want exit %d and %q", o.exit, o.notice, tt.wantExit,
					tt.wantNotice)
			}
		})
	}
}

func TestReadResults(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		writeFile(t, dir, name, content)
		return filepath.Join(dir, name)
	}
	good := write("good.json", `{"files":[{"file_name":"b.go","mutations":[`+
		`{"type":"INVERT_NEGATIVES","status":"LIVED","line":2,"column":1}]},`+
		`{"file_name":"a.go","mutations":[`+
		`{"type":"INCREMENT_DECREMENT","status":"TIMED OUT","line":9,"column":4},`+
		`{"type":"ARITHMETIC_BASE","status":"KILLED","line":3,"column":7}]}]}`)
	got, err := readResults(good)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, mu := range got {
		order = append(order, mu.String()+" "+mu.status)
	}
	want := "a.go:3:7 KILLED, a.go:9:4 TIMED OUT, b.go:2:1 LIVED"
	if strings.Join(order, ", ") != want {
		t.Errorf("got %s, want %s", strings.Join(order, ", "), want)
	}
	if got, err := readResults(write("none.json", `{"files":[]}`)); got != nil || err != nil {
		t.Errorf("no mutant: got %v, %v", got, err)
	}

	oneMutation := func(file, mutation string) string {
		return `{"files":[{` + file + `"mutations":[` + mutation + `]}]}`
	}
	bad := map[string]string{
		"no results file": filepath.Join(dir, "missing.json"),
		"not JSON":        write("bad.json", `{"files":`),
		"unknown status": write("status.json", oneMutation(`"file_name":"a.go",`,
			`{"type":"ARITHMETIC_BASE","status":"DEAD","line":1}`)),
		"unknown type": write("type.json", oneMutation(`"file_name":"a.go",`,
			`{"type":"INVERT_LOGICAL","status":"KILLED","line":1}`)),
		"no line": write("line.json", oneMutation(`"file_name":"a.go",`,
			`{"type":"ARITHMETIC_BASE","status":"KILLED"}`)),
		"no file name": write("name.json", oneMutation("",
			`{"type":"ARITHMETIC_BASE","status":"KILLED","line":1}`)),
	}
	for name, p := range bad {
		if got, err := readResults(p); err == nil {
			t.Errorf("%s: got %v and no error", name, got)
		}
	}
}

// The report lists the limits, the slowest unmutated test process and the files not
// mutated only when there are such things to report.
func TestMarkdown(t *testing.T) {
	quiet := report{
		opts: gateOptions{base: "main"}, limits: "2 workers",
		scope: moduleScope{rel: "tools", dirs: []string{"tools"}, module: goModule{path: "m"}},
	}
	text := quiet.markdown(quiet.evaluate())
	for _, absent := range []string{"Limits:", "Slowest", "not mutated", "gremlins ran"} {
		if strings.Contains(text, absent) {
			t.Errorf("a module with nothing to mutate reports %q:\n%s", absent, text)
		}
	}
	busy := quiet
	busy.runs, busy.packages = 2, 1
	busy.mutations = []mutation{
		m("tools/a.go", 1, statusKilled), m("tools/b.go", 2, statusNotViable),
	}
	busy.events = []event{
		{kind: eventBaseline, binary: "a.test", detail: "4s"},
		{kind: eventCap, binary: "b.test", detail: "9s"},
		{kind: eventBaseline, binary: "c.test", detail: "2s"},
	}
	busy.scope.notMutated = []notMutated{{"tools/x_windows.go", "go does not build it here"}}
	text = busy.markdown(busy.evaluate())
	for _, want := range []string{
		"Limits: 2 workers.\n", "gremlins ran 2 times on 1 packages",
		"Slowest test process without a mutant: `a.test`, 4s.\n",
		"- `b.test` (cap): 9s\n",
		"#### Mutants that did not build (1)\n\n| Mutant | Type | Status |\n|---|---|---|\n" +
			"| `tools/b.go:2:1` | CONDITIONALS_BOUNDARY | NOT VIABLE |\n",
		"#### Changed Go files not mutated (1)\n\n- `tools/x_windows.go`: go does not build",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("report lacks %q:\n%s", want, text)
		}
	}
	if got := percent(2, 4); got != "50%" {
		t.Errorf("percent(2, 4) = %s", got)
	}
}

func TestReadEvents(t *testing.T) {
	dir := t.TempDir()
	events, started, err := readEvents(filepath.Join(dir, "none.log"))
	if events != nil || started != 0 || err != nil {
		t.Errorf("no log: %v, %d, %v", events, started, err)
	}
	writeFile(t, dir, "events.log",
		"start\ta.test\t\ncap\ta.test\tran long\tstill detail\nstart\tb.test\t\n")
	events, started, err = readEvents(filepath.Join(dir, "events.log"))
	if want := []event{{eventCap, "a.test", "ran long\tstill detail"}}; err != nil ||
		!slices.Equal(events, want) || started != 2 {
		t.Errorf("got %v, %d, %v", events, started, err)
	}
	if events, _, err := readEvents(dir); err == nil {
		t.Errorf("a directory: got %v and no error", events)
	}
}

// finishAll reports every module, and exits 2 when one did not run, also when another
// one failed.
func TestFinishAll(t *testing.T) {
	passed := report{opts: gateOptions{base: "main"}, scope: moduleScope{rel: "."}}
	failed := report{
		opts: gateOptions{base: "main", threshold: 90}, runs: 1,
		mutations: []mutation{m("a.go", 1, statusLived)}, scope: moduleScope{rel: "tools"},
	}
	notRun := report{
		opts: gateOptions{base: "main"}, runs: 1, failure: errors.New("gremlins exited 1"),
		scope: moduleScope{rel: "x"},
	}
	summary := filepath.Join(t.TempDir(), "summary.md")
	var stdout, stderr bytes.Buffer
	exit := finishAll(sink{stdout: &stdout, stderr: &stderr, summary: summary},
		[]report{failed, notRun, passed})
	written, err := os.ReadFile(summary)
	if exit != exitDidNotRun || err != nil ||
		strings.Count(string(written), "### Mutation tests: ") != 3 ||
		stdout.String() != string(written)+"mutationgate: DID NOT RUN\n" || stderr.Len() != 0 {
		t.Errorf("exit %d, summary %q (%v), stderr %q, output:\n%s", exit, written, err,
			stderr.String(), stdout.String())
	}

	exit = finishAll(sink{stdout: &stdout, stderr: &stderr, summary: t.TempDir()},
		[]report{passed})
	if exit != exitDidNotRun || !strings.Contains(stderr.String(), "job summary") {
		t.Errorf("a summary that cannot be written: exit %d, stderr %q", exit, stderr.String())
	}
}
