package scripts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// checkResult is the JSON report of a check that a script writes for a Slack message.
type checkResult struct {
	Result string   `json:"result"`
	Reason string   `json:"reason"`
	Lines  []string `json:"lines"`
}

// readCheckResult reads the report of a check at path.
func readCheckResult(t *testing.T, path string) checkResult {
	t.Helper()
	data := readFile(t, path)
	var result checkResult
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		t.Fatalf("%s is not JSON: %v\n%s", filepath.Base(path), err, data)
	}
	return result
}

// checkQuiet fails the test unless a script exited 0, printed nothing between its stop-commands
// lines, and nothing after them.
func checkQuiet(t *testing.T, got scriptResult) {
	t.Helper()
	got.check(t, 0)
	if stopped, after := splitStopped(t, got.stdout); stopped+after+got.stderr != "" {
		t.Errorf("stdout:\n%s\nstderr:\n%s\nwant nothing", got.stdout, got.stderr)
	}
}

// moduleReport is what mutationgate prints of a module.
func moduleReport(module, verdict, notice string) string {
	return "### Mutation tests: `" + module + "` (example.com/m)\n\n**" + verdict + "**: " +
		notice + "\n\nScope: every Go file of the packages in `.`; files: 3.\n\n"
}

// TestMutationResult checks the result that mutation-result.sh writes for the message of the weekly
// mutation tests: it passes only when mutationgate passed every module that the jobs test and
// measured one, and it has a line for each module, one whose report is missing included.
func TestMutationResult(t *testing.T) {
	t.Parallel()
	const (
		rootLine  = "the root module: 91.96%, 36 of 448 mutants lived"
		toolsLine = "`tools`: 100.00%, 0 of 12 mutants lived"
		nothing   = "No non-test Go line changed."
		timeLimit = "the run reached its time limit of 2h10m0s"
	)
	root := moduleReport(".", "PASS",
		"The tests detected 412 of the 448 mutants that ran: 91.96%, threshold 0%.")
	tools := moduleReport("tools", "PASS",
		"The tests detected 12 of the 12 mutants that ran: 100.00%, threshold 0%.")
	for _, tt := range []struct {
		name string
		// reports are the files of the directory of reports, and modules those that the jobs test,
		// the root and tools unless they are set.
		reports map[string]string
		modules []string
		want    checkResult
	}{
		{
			name:    "every module measured, in the order of the modules",
			reports: map[string]string{"1/mutation-0.txt": tools, "2/mutation-1.txt": root},
			want:    checkResult{"passed", "", []string{rootLine, toolsLine}},
		},
		{
			name: "a module with nothing to mutate, and one that the jobs do not name",
			reports: map[string]string{
				"a.txt": root, "b.txt": moduleReport("tools", "PASS", nothing),
				"c.txt": moduleReport("other", "PASS", nothing),
			},
			want: checkResult{
				"passed", "", []string{rootLine, "`tools`: " + nothing, "`other`: " + nothing},
			},
		},
		{
			name:    "a module without a report",
			reports: map[string]string{"a.txt": root},
			want: checkResult{"did-not-run", "1 of the 2 modules did not pass", []string{
				rootLine, "`tools`: no result: its job reported none; the job's log says why",
			}},
		},
		{
			name: "no report at all",
			want: checkResult{"did-not-run", "2 of the 2 modules did not pass", []string{
				"the root module: no result: its job reported none; the job's log says why",
				"`tools`: no result: its job reported none; the job's log says why",
			}},
		},
		{
			name: "a module that failed, and one that did not complete",
			reports: map[string]string{
				"a.txt": strings.Replace(root, "PASS", "FAIL", 1),
				"b.txt": moduleReport("tools", "DID NOT RUN", timeLimit),
			},
			want: checkResult{"did-not-run", "2 of the 2 modules did not pass", []string{
				"the root module: failed: 91.96%, 36 of 448 mutants lived",
				"`tools`: no result: " + timeLimit,
			}},
		},
		{
			// The report of the root module was cut after its heading, before a newline.
			name: "a report without a verdict before another report",
			reports: map[string]string{
				"a.txt": "### Mutation tests: `.` (example.com/m)", "b.txt": tools,
			},
			want: checkResult{"did-not-run", "1 of the 2 modules did not pass", []string{
				"the root module: no result: its job reported none; the job's log says why",
				toolsLine,
			}},
		},
		{
			name: "text that only looks like a verdict", modules: []string{"."},
			reports: map[string]string{
				"a.txt": "**PASS**: before a heading\n" + root + "**FAIL**: after the verdict\n",
			},
			want: checkResult{"passed", "", []string{rootLine}},
		},
		{
			name: "no efficacy at all", modules: []string{"tools"},
			reports: map[string]string{"a.txt": moduleReport("tools", "PASS", nothing)},
			want: checkResult{
				"did-not-run",
				"mutationgate printed no efficacy; the job summaries have its reports",
				[]string{"`tools`: " + nothing},
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			linkScripts(t, root, "mutation-result.sh")
			writeFiles(t, filepath.Join(root, "reports"), tt.reports)
			modules := tt.modules
			if modules == nil {
				modules = []string{".", "tools"}
			}

			got := runLinked(t, root, nil, "mutation-result.sh",
				append([]string{"reports", "result.json"}, modules...)...)

			checkQuiet(t, got)
			result := readCheckResult(t, filepath.Join(root, "result.json"))
			if !reflect.DeepEqual(result, tt.want) {
				t.Errorf("result = %+v\nwant %+v", result, tt.want)
			}
		})
	}
}

// TestSpecDriftResult checks the results that spec-drift-result.sh writes for the message of the
// weekly spec drift check, from the outcomes of the two steps and what they printed: a difference
// is found, and a check without a result says why.
func TestSpecDriftResult(t *testing.T) {
	t.Parallel()
	const (
		specsPass     = "pdp-cloud: PASS: it matches\nPASS: every published spec matches\n"
		specsDiffer   = "pdp-cloud: FAIL: it changed\nFAIL: drift in pdp-cloud\n"
		specsNotRun   = "DID NOT RUN: did not complete for control-plane"
		modelsPass    = "ok  \texample.com/m/drift\t2.5s\n"
		modelsDiffer  = "--- FAIL: TestModels (0.04s)\n    drift_test.go:131: DRIFT: model User\n"
		modelsFail    = "--- FAIL: TestAllowlist (0.00s)\n    drift_test.go:9: a stale entry\n"
		modelsNotRun  = "--- FAIL: TestModels (0.00s)\n    drift_test.go:65: DID NOT RUN: no spec\n"
		modelsNoBuild = "FAIL\texample.com/m/drift [build failed]\n"
	)
	passed := checkResult{Result: "passed", Lines: []string{"every published spec matches"}}
	modelsPassed := checkResult{Result: "passed", Lines: []string{}}
	partly := checkResult{Result: "passed", Lines: []string{
		"They match the specs that specsnap wrote, and `tools/specs` for the rest",
	}}
	notRun := func(reason string) checkResult {
		return checkResult{Result: "did-not-run", Reason: reason}
	}
	for _, tt := range []struct {
		name string
		// specs and models are what the steps printed, "" for no file, and specsOutcome and
		// modelsOutcome their outcomes.
		specs, specsOutcome, models, modelsOutcome string
		wantSpecs, wantModels                      checkResult
	}{
		{
			name: "both passed", specs: specsPass, specsOutcome: "success", models: modelsPass,
			modelsOutcome: "success", wantSpecs: passed, wantModels: modelsPassed,
		},
		{
			name: "both differ", specs: specsDiffer, specsOutcome: "failure", models: modelsDiffer,
			modelsOutcome: "failure",
			wantSpecs:     checkResult{Result: "found", Lines: []string{"drift in pdp-cloud"}},
			wantModels:    checkResult{Result: "found"},
		},
		{
			name:  "a spec that did not complete, and models that passed with the others",
			specs: specsNotRun + "\n", specsOutcome: "failure", models: modelsPass,
			modelsOutcome: "success", wantSpecs: notRun("did not complete for control-plane"),
			wantModels: partly,
		},
		{
			name:  "a spec that did not complete, and one that differs",
			specs: specsNotRun + "; drift in pdp-cloud\n", specsOutcome: "failure",
			models: modelsFail, modelsOutcome: "failure",
			wantSpecs: checkResult{
				Result: "found", Reason: "did not complete for control-plane; drift in pdp-cloud",
			},
			wantModels: checkResult{Result: "found"},
		},
		{
			name:  "models that passed after a spec that did not complete and one that differs",
			specs: specsNotRun + "; drift in pdp-cloud\n", specsOutcome: "failure",
			models: modelsPass, modelsOutcome: "success",
			wantSpecs: checkResult{
				Result: "found", Reason: "did not complete for control-plane; drift in pdp-cloud",
			},
			wantModels: partly,
		},
		{
			name: "a test that did not run", specs: specsPass, specsOutcome: "success",
			models: modelsNotRun, modelsOutcome: "failure", wantSpecs: passed,
			wantModels: notRun("a test did not run: no spec"),
		},
		{
			name: "a model that differs and a test that did not run", specs: specsPass,
			specsOutcome: "success", models: modelsDiffer + modelsNotRun, modelsOutcome: "failure",
			wantSpecs:  passed,
			wantModels: checkResult{Result: "found", Reason: "a test did not run: no spec"},
		},
		{
			name: "tests that do not build", specs: specsPass, specsOutcome: "success",
			models: modelsNoBuild, modelsOutcome: "failure", wantSpecs: passed,
			wantModels: notRun("the step that runs the drift tests failed"),
		},
		{
			name: "outputs that were not uploaded", specsOutcome: "success",
			modelsOutcome: "cancelled",
			wantSpecs:     notRun("the job uploaded no output of the step that runs specsnap"),
			wantModels:    notRun("the step that runs the drift tests was cancelled"),
		},
		{
			name: "a job that did not reach the steps", modelsOutcome: "skipped",
			wantSpecs:  notRun("the step that runs specsnap did not run"),
			wantModels: notRun("the step that runs the drift tests did not run"),
		},
		{
			name: "verdicts that do not agree with the outcomes", specs: specsDiffer,
			specsOutcome: "success", models: modelsDiffer, modelsOutcome: "unknown",
			wantSpecs:  notRun("the step that runs specsnap passed"),
			wantModels: notRun("the step that runs the drift tests has no result"),
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			linkScripts(t, root, "spec-drift-result.sh")
			for name, content := range map[string]string{
				"report/spec-drift.txt": tt.specs, "report/models.txt": tt.models,
			} {
				if content != "" {
					writeFiles(t, root, map[string]string{name: content})
				}
			}

			got := runLinked(t, root, environ(map[string]string{
				"SPECS_OUTCOME": tt.specsOutcome, "MODELS_OUTCOME": tt.modelsOutcome,
			}), "spec-drift-result.sh", "report")

			checkQuiet(t, got)
			for name, want := range map[string]checkResult{
				"specs.json": tt.wantSpecs, "models.json": tt.wantModels,
			} {
				result := readCheckResult(t, filepath.Join(root, "report", name))
				if !reflect.DeepEqual(result, want) {
					t.Errorf("%s = %+v\nwant %+v", name, result, want)
				}
			}
		})
	}
}

// TestMessageResultsDidNotRun checks that the two scripts fail when their arguments are wrong or
// their result cannot be written, so that the message says that the check has no report.
func TestMessageResultsDidNotRun(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, script string
		args         []string
		want         string
	}{
		{
			"no module", "mutation-result.sh",
			[]string{"reports", "result.json"},
			"mutation-result: usage: mutation-result.sh <reports> <result> <module>...\n",
		},
		{
			"a result that cannot be written", "mutation-result.sh",
			[]string{"reports", "none/result.json", "."},
			"mutation-result: writing the result to none/result.json failed\n",
		},
		{
			"no directory", "spec-drift-result.sh", nil,
			"spec-drift-result: usage: spec-drift-result.sh <directory>\n",
		},
		{
			"a directory that cannot be made", "spec-drift-result.sh",
			[]string{os.DevNull + "/report"},
			"spec-drift-result: making the directory " + os.DevNull + "/report failed\n",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			linkScripts(t, root, tt.script)

			runLinked(t, root, nil, tt.script, tt.args...).check(t, 2, tt.want)
		})
	}
}
