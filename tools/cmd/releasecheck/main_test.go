package main

import (
	"bytes"
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The commits of the fixtures.
const (
	releaseSHA = "1111111111111111111111111111111111111111"
	otherSHA   = "2222222222222222222222222222222222222222"
	reportSum  = "3333333333333333333333333333333333333333333333333333333333333333"
)

// verdicts is the last line releasecheck prints for each exit code.
var verdicts = map[int]string{
	exitPassed:    "releasecheck: PASS\n",
	exitFailed:    "releasecheck: FAIL\n",
	exitDidNotRun: "releasecheck: DID NOT RUN\n",
}

// repoFiles are the files of a repository that is ready to release v2.1.0.
func repoFiles() map[string]string {
	return map[string]string{
		versionFile: "package permit\n\n// Version is the version.\nconst Version = \"2.1.0\"\n",
		changelogFile: "# Changelog\n\n## v2.1.0 (2026-11-02)\n\n### Client\n\n- A change.\n\n" +
			"## v2.0.0 (2026-10-30)\n\n- The first release.\n",
		ciFile: "name: CI\nenv:\n  GO_FLOOR: \"1.26.0\"\n  GO_126: \"1.26.9\"\n" +
			"  GO_127: \"1.27.2\"\n  EXPECTED_HOOKS: \"28\"\njobs: {}\n",
		pendingFile: "# Pending methods.\n\n",
		localOnlyFile: "# Local-only methods.\n\nProjectsService.List org-key api.projects\n" +
			"APIKeysService.Get org-key api.api_keys\n" +
			"ProjectsService.Create org-key api.projects\n",
		requiredFile: "# Required.\n\nexample.com/e2e TestCloud\nexample.com/e2e TestCloud/a\n" +
			"example.com/e2e TestCloud/b\nexample.com/e2e TestPDP/c\n",
	}
}

// runOf is a run of ci.yml in its attempt, as the GitHub API lists it.
func runOf(id, attempt int, sha, event, status, conclusion string) string {
	return fmt.Sprintf(`{"id": %d, "run_attempt": %d, "head_sha": %q, "event": %q, `+
		`"status": %q, "conclusion": %q}`, id, attempt, sha, event, status, conclusion)
}

// runsOf is the list of the runs of ci.yml, as the GitHub API returns it.
func runsOf(runs ...string) string {
	return fmt.Sprintf(`{"total_count": %d, "workflow_runs": [%s]}`, len(runs),
		strings.Join(runs, ",\n"))
}

// ciRuns are runs of ci.yml for a push of the release commit, the newest of which succeeded.
var ciRuns = runsOf(
	runOf(102, 2, releaseSHA, "push", "completed", "success"),
	runOf(101, 1, releaseSHA, "push", "completed", "failure"),
)

// validEvidence is harness evidence of the release commit that covers every lane and phase.
const validEvidence = `{"sdk_commit": "` + releaseSHA + `", "report_sha256": "` + reportSum +
	`", "lanes": ["go1.26.0", "go1.26.9", "go1.27.2"], ` +
	`"passed_phases": ["api.projects", "api.api_keys", "api.users"]}`

// writeTree writes files, a map from a slash path relative to dir to the content, under dir.
func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// runCheck runs releasecheck and returns its exit code and what it printed on stdout.
func runCheck(args ...string) (int, string) {
	var stdout, stderr bytes.Buffer
	exit := run(args, &stdout, &stderr)
	return exit, stdout.String()
}

// assertResult checks the exit code, that the output holds every part of want, and that it ends
// with the verdict of the exit code.
func assertResult(t *testing.T, exit, wantExit int, output string, want ...string) {
	t.Helper()
	if exit != wantExit {
		t.Errorf("exit = %d, want %d; output:\n%s", exit, wantExit, output)
	}
	for _, part := range want {
		if !strings.Contains(output, part) {
			t.Errorf("output does not hold %q:\n%s", part, output)
		}
	}
	if !strings.HasSuffix(output, verdicts[wantExit]) {
		t.Errorf("output does not end with %q:\n%s", verdicts[wantExit], output)
	}
}

// assertFailures checks the failures that the output reports, each as a whole and in their order.
func assertFailures(t *testing.T, output string, want ...string) {
	t.Helper()
	var got []string
	for line := range strings.Lines(output) {
		if failure, ok := strings.CutPrefix(line, "releasecheck: FAIL: "); ok {
			got = append(got, strings.TrimSuffix(failure, "\n"))
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("the failures are\n\t%s\nwant\n\t%s", strings.Join(got, "\n\t"),
			strings.Join(want, "\n\t"))
	}
}

// validateCase is a run of validate: changes to the repository and the inputs of the release
// workflow.
type validateCase struct {
	name string
	// files replace files of repoFiles; an empty content removes the file.
	files                              map[string]string
	tag, sha, master, ciRuns, evidence string
	// want are parts of the output, and fails are its failures.
	want, fails []string
}

// runValidateCase writes the repository and the inputs of tc, with those of a release of v2.1.0
// where tc sets none, and runs validate.
func runValidateCase(t *testing.T, tc validateCase) (int, string) {
	t.Helper()
	dir := t.TempDir()
	files := repoFiles()
	for name, content := range tc.files {
		files[name] = content
		if content == "" {
			delete(files, name)
		}
	}
	files["ci-runs.json"] = cmp.Or(tc.ciRuns, ciRuns)
	files["evidence.json"] = cmp.Or(tc.evidence, validEvidence)
	writeTree(t, dir, files)
	return runCheck("validate", "-root", dir, "-tag", cmp.Or(tc.tag, "v2.1.0"),
		"-sha", cmp.Or(tc.sha, releaseSHA), "-master", cmp.Or(tc.master, releaseSHA),
		"-ci-runs", filepath.Join(dir, "ci-runs.json"),
		"-evidence", filepath.Join(dir, "evidence.json"))
}

func TestTagPattern(t *testing.T) {
	for tag, want := range map[string]bool{
		"v2.0.0": true, "v2.10.3": true, "v2.1.0-rc.12": true,
		"v2.0": false, "v2.1.0-beta": false, "v2.01.0": false, "v2.1.0-rc.0": false,
		"v3.1.0": false, "xv2.1.0": false, "v2.1.0 ": false,
	} {
		if got := tagPattern.MatchString(tag); got != want {
			t.Errorf("tagPattern matches %q: %t, want %t", tag, got, want)
		}
	}
}

func TestValidate(t *testing.T) {
	unreleased := "# Changelog\n\n## v2.1.0 (unreleased)\n\n- A change.\n"
	tests := []validateCase{
		{
			name: "a release",
			want: []string{
				"releasecheck: ok: the tag v2.1.0 is a v2 release tag of the Version of " +
					"version.go, 2.1.0\n",
				"releasecheck: ok: " + releaseSHA + " is the head of master\n",
				"releasecheck: ok: CI succeeded for " + releaseSHA + " on its push to master, " +
					"in run 102, attempt 2\n",
				"releasecheck: ok: CHANGELOG.md has the section \"## v2.1.0 (2026-11-02)\"\n",
				"releasecheck: ok: tools/e2e/pending.txt has no method left\n",
				"releasecheck: harness evidence: commit " + releaseSHA + ", report sha256 " +
					reportSum + ", lanes go1.26.0 go1.26.9 go1.27.2, passed phases " +
					"api.projects api.api_keys api.users; the reviewer of the release " +
					"environment confirms the sha256 against the report\n",
				"releasecheck: ok: the harness evidence is of " + releaseSHA + ", on the lanes " +
					"go1.26.0, go1.26.9, go1.27.2\n",
			},
		},
		{
			name: "a release candidate of an unreleased version", tag: "v2.1.0-rc.12",
			files: map[string]string{changelogFile: unreleased},
			want:  []string{"has the section \"## v2.1.0 (unreleased)\"\n"},
		},
		{
			name: "lists with indented comments",
			files: map[string]string{
				pendingFile: "# Pending methods.\n  # Client.Check e2e-pending pdp\n\t#\n",
				localOnlyFile: repoFiles()[localOnlyFile] +
					"  # UsersService.Get org-key api.users\n",
			},
			want: []string{"releasecheck: ok: tools/e2e/pending.txt has no method left\n"},
		},
		{
			name: "a release that breaks every rule", tag: "v2.2.0-rc.1", master: otherSHA,
			ciRuns: runsOf(),
			files:  map[string]string{changelogFile: "# Changelog\n", pendingFile: "A.B x y\n"},
			evidence: strings.NewReplacer(releaseSHA, otherSHA, `"go1.26.9", `, "",
				`"api.projects", `, "").Replace(validEvidence),
			fails: []string{
				"the tag v2.2.0-rc.1 is not v2.1.0, the Version of version.go, or a release " +
					"candidate of it, v2.1.0-rc.<n>: change Version in a pull request, or " +
					"release that version",
				"the workflow runs on " + releaseSHA + ", which is not the head of master, " +
					otherSHA + ": dispatch the release on master, and again when master has moved",
				"CI did not succeed for " + releaseSHA + ": ci.yml has no run for a push of it " +
					"(its other runs: none); wait for CI of the push to master",
				"CHANGELOG.md has no section for the release, a heading \"## v2.1.0\"; write " +
					"its entry",
				"tools/e2e/pending.txt still lists 1 method, such as A.B: a release needs an " +
					"end-to-end scenario, or a local-only or advisory line, for each",
				"the harness evidence is of the commit " + otherSHA + ", not of the release " +
					"commit " + releaseSHA + ": run the local full-stack suite on the release " +
					"commit",
				"the harness evidence has no lane go1.26.9: the local full-stack suite runs on " +
					"the Go releases of CI's test legs, go1.26.0, go1.26.9, go1.27.2",
				"the phase api.projects, which proves ProjectsService.List, " +
					"ProjectsService.Create of tools/e2e/local-only.txt, is not in the harness " +
					"evidence's passed_phases",
			},
		},
		{
			name: "a tag without a patch, and an unreleased section", tag: "v2.0",
			files: map[string]string{changelogFile: unreleased},
			fails: []string{
				"the tag \"v2.0\" is not a v2 release tag as a whole string, " +
					"v2.<minor>.<patch> or v2.<minor>.<patch>-rc.<n>, such as v2.1.0 or " +
					"v2.1.0-rc.1",
			},
		},
		{
			name: "a tag of another version, and an unreleased section", tag: "v2.2.0",
			files: map[string]string{changelogFile: unreleased},
			fails: []string{
				"the tag v2.2.0 is not v2.1.0, the Version of version.go, or a release " +
					"candidate of it, v2.1.0-rc.<n>: change Version in a pull request, or " +
					"release that version",
			},
		},
		{
			name:  "a release whose section is unreleased",
			files: map[string]string{changelogFile: unreleased},
			fails: []string{
				"the heading \"## v2.1.0 (unreleased)\" of CHANGELOG.md still says " +
					"(unreleased); write the day of the release in its place, such as " +
					"## v2.1.0 (2026-11-02)",
			},
		},
		{
			name: "a re-run that failed, after an attempt and an older run that succeeded",
			ciRuns: runsOf(runOf(105, 1, releaseSHA, "push", "completed", "success"),
				runOf(105, 2, releaseSHA, "push", "completed", "failure"),
				runOf(101, 3, releaseSHA, "push", "completed", "success")),
			fails: []string{
				"CI did not succeed for " + releaseSHA + ": the latest run of ci.yml for a " +
					"push of it, run 105, attempt 2, is completed with the conclusion " +
					"\"failure\", not completed with success; wait for it, or fix it",
			},
		},
		{
			name:   "CI that is still running",
			ciRuns: runsOf(runOf(101, 1, releaseSHA, "push", "in_progress", "")),
			fails: []string{
				"CI did not succeed for " + releaseSHA + ": the latest run of ci.yml for a " +
					"push of it, run 101, attempt 1, is in_progress with the conclusion \"\", " +
					"not completed with success; wait for it, or fix it",
			},
		},
		{
			name: "only CI of other events and of another commit",
			ciRuns: runsOf(runOf(103, 1, releaseSHA, "schedule", "completed", "success"),
				runOf(104, 1, releaseSHA, "workflow_dispatch", "completed", "success"),
				runOf(105, 1, otherSHA, "push", "completed", "success")),
			fails: []string{
				"CI did not succeed for " + releaseSHA + ": ci.yml has no run for a push of it " +
					"(its other runs: schedule run 103 for " + releaseSHA + ", completed " +
					"success; workflow_dispatch run 104 for " + releaseSHA + ", completed " +
					"success; push run 105 for " + otherSHA + ", completed success); wait for " +
					"CI of the push to master",
			},
		},
		{
			name:  "two pending methods",
			files: map[string]string{pendingFile: "# Pending.\nB.C x y\nA.B x y\n"},
			fails: []string{
				"tools/e2e/pending.txt still lists 2 methods, such as B.C: a release needs an " +
					"end-to-end scenario, or a local-only or advisory line, for each",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			exit, stdout := runValidateCase(t, tt)

			wantExit := exitPassed
			if len(tt.fails) > 0 {
				wantExit = exitFailed
			}
			assertResult(t, exit, wantExit, stdout, tt.want...)
			assertFailures(t, stdout, tt.fails...)
		})
	}
}

func TestValidateDidNotRun(t *testing.T) {
	tests := []validateCase{
		{
			name: "blank harness evidence", evidence: " \n\t",
			want: []string{"releasecheck: DID NOT RUN: the harness evidence is empty: pass the " +
				"summary of the local suite report as harness_evidence, a JSON object with " +
				"sdk_commit, report_sha256, lanes and passed_phases\n"},
		},
		{
			name: "harness evidence that is not JSON", evidence: "passed",
			want: []string{"the harness evidence is not a JSON object with sdk_commit, " +
				"report_sha256, lanes and passed_phases: "},
		},
		{
			name:     "harness evidence with a field of its own",
			evidence: strings.Replace(validEvidence, `"lanes"`, `"lane": 1, "lanes"`, 1),
			want:     []string{`json: unknown field "lane"`},
		},
		{
			name: "harness evidence of two values", evidence: validEvidence + "\n{}",
			want: []string{"the harness evidence holds more than one JSON value\n"},
		},
		{
			name:     "harness evidence with a short commit",
			evidence: strings.Replace(validEvidence, releaseSHA, "1111111", 1),
			want: []string{"the harness evidence's sdk_commit \"1111111\" is not a full " +
				"commit hash\n"},
		},
		{
			name:     "harness evidence with a hash that is not SHA-256",
			evidence: strings.Replace(validEvidence, reportSum, "md5:abc", 1),
			want: []string{"the harness evidence's report_sha256 \"md5:abc\" is not a " +
				"SHA-256 hash in hex\n"},
		},
		{
			name: "a commit that is not a hash", sha: "HEAD",
			want: []string{"releasecheck: DID NOT RUN: -sha \"HEAD\" is not a full commit hash\n"},
		},
		{
			name: "CI runs that are not a list", ciRuns: `{"total_count": 0}`,
			want: []string{"ci-runs.json has no workflow_runs: it is not a list of workflow " +
				"runs\n"},
		},
		{
			name: "CI runs that are not JSON", ciRuns: "<html>",
			want: []string{"ci-runs.json: invalid character"},
		},
		{
			name: "a CI run without an id", ciRuns: runsOf(runOf(0, 1, releaseSHA, "push",
				"completed", "success")),
			want: []string{"ci-runs.json lists a run without an id or a run_attempt: it is not " +
				"a list of workflow runs\n"},
		},
		{
			name: "a CI run without an attempt", ciRuns: runsOf(runOf(101, 0, releaseSHA, "push",
				"completed", "success")),
			want: []string{"ci-runs.json lists a run without an id or a run_attempt"},
		},
		{
			name: "no version.go", files: map[string]string{versionFile: ""},
			want: []string{"version.go: no such file or directory"},
		},
		{
			name: "a version.go without a Version that has a string of its own",
			files: map[string]string{versionFile: "package permit\n\nconst Name = \"x\"\n" +
				"const Version, Other = 2, \"y\"\nconst (\n\tA = \"x\"\n\tVersion\n)\n"},
			want: []string{"version.go declares no constant Version with a string value\n"},
		},
		{
			name:  "a ci.yml without test legs",
			files: map[string]string{ciFile: "env:\n  EXPECTED_HOOKS: \"28\"\n"},
			want: []string{"its env has no GO_FLOOR or GO_<n> variable, the Go releases of " +
				"the test legs\n"},
		},
		{
			name:  "a test leg that is not an exact release",
			files: map[string]string{ciFile: "env:\n  GO_FLOOR: \"1.26\"\n"},
			want:  []string{"GO_FLOOR is \"1.26\", not an exact Go release such as 1.27.1\n"},
		},
		{
			name: "a ci.yml that is not YAML", files: map[string]string{ciFile: "env: [\n"},
			want: []string{".github/workflows/ci.yml: yaml: "},
		},
		{
			name:  "a local-only line without a phase",
			files: map[string]string{localOnlyFile: "ProjectsService.List org-key\n"},
			want: []string{"\"ProjectsService.List org-key\" is not <Method> <reason> " +
				"<phase>\n"},
		},
		{
			name: "no pending file", files: map[string]string{pendingFile: ""},
			want: []string{"pending.txt: no such file or directory"},
		},
		{
			name: "no changelog", files: map[string]string{changelogFile: ""},
			want: []string{"CHANGELOG.md: no such file or directory"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			exit, stdout := runValidateCase(t, tt)

			assertResult(t, exit, exitDidNotRun, stdout, tt.want...)
			if strings.Contains(stdout, "ok: ") {
				t.Errorf("a run that did not run reports checks:\n%s", stdout)
			}
		})
	}
}

func TestRunDidNotRun(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no subcommand", nil, "releasecheck: DID NOT RUN: usage: releasecheck " +
			"validate|e2e|notes|watchdog|lanes [flags];"},
		{"an unknown subcommand", []string{"publish"}, "unknown subcommand \"publish\"; usage:"},
		{"validate without flags", []string{"validate"}, "releasecheck: DID NOT RUN: " +
			"releasecheck validate needs -ci-runs, -evidence, -master, -sha, -tag\n"},
		{
			"e2e without -record",
			[]string{"e2e", "-jobs", "j", "-ci-job", "c", "-e2e-job", "e"},
			"releasecheck e2e needs -record\n",
		},
		{"notes without -tag", []string{"notes"}, "releasecheck notes needs -tag\n"},
		{"watchdog without flags", []string{"watchdog"}, "releasecheck watchdog needs " +
			"-attestations, -ci-runs, -release-runs, -releases, -repo, -tags\n"},
		{
			"lanes with an argument",
			[]string{"lanes", "ci.yml"},
			"unexpected arguments [\"ci.yml\"]\n",
		},
		{
			"lanes without ci.yml",
			[]string{"lanes", "-root", t.TempDir()},
			"ci.yml: no such file or directory\n",
		},
		{"an unknown flag", []string{"e2e", "-unknown"}, "flag provided but not defined: " +
			"-unknown\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			exit, stdout := runCheck(tt.args...)

			assertResult(t, exit, exitDidNotRun, stdout, tt.want)
		})
	}
}

// lanes prints the Go release of each test leg of ci.yml, the lanes that validate requires in
// the harness evidence, one per line and in order.
func TestLanes(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{ciFile: "name: CI\nenv:\n  GO_127: \"1.27.2\"\n" +
		"  GO_FLOOR: \"1.26.0\"\n  GO_126: \"1.26.9\"\n  EXPECTED_HOOKS: \"28\"\n" +
		"jobs:\n  test:\n    env:\n      GO_128: \"1.28.0\"\n"})

	exit, stdout := runCheck("lanes", "-root", dir)

	if want := "go1.26.0\ngo1.26.9\ngo1.27.2\n"; exit != exitPassed || stdout != want {
		t.Errorf("lanes exited %d and printed\n%s\nwant 0 and\n%s", exit, stdout, want)
	}
}

// requestLine is a line of a request record of mode.
func requestLine(mode string) string {
	return `{"type":"request","mode":"` + mode + `","target":"api","method":"GET",` +
		`"template":"/v2/projects","path":"/v2/projects","status":200,"test":"TestCloud/a"}`
}

// recordOf returns a request record with the requests, and a session trailer with the exit
// status when it is not empty.
func recordOf(exitStatus string, requests ...string) string {
	lines := append([]string{`{"type":"header","format":1}`}, requests...)
	if exitStatus != "" {
		lines = append(lines, `{"type":"session","exit_status":`+exitStatus+`,"tests":3}`)
	}
	return strings.Join(lines, "\n") + "\n"
}

// jobOf is a completed job of a run, as the GitHub API lists it, with its conclusion.
func jobOf(name, conclusion string) string {
	return `{"name": "` + name + `", "status": "completed", "conclusion": "` + conclusion + `"}`
}

// jobsPages returns the jobs of a run, which all succeeded, in two pages.
func jobsPages() string {
	return `{"total_count": 3, "jobs": [` + jobOf("validate", "success") + ", " +
		jobOf("gates / live tests (pinned PDP)", "success") + "]}\n" +
		`{"total_count": 3, "jobs": [` + jobOf("gates / CI", "success") + "]}\n"
}

func TestE2E(t *testing.T) {
	live := requestLine("live")
	three := recordOf("0", live, live, requestLine("dryrun"), live)
	tests := []struct {
		name string
		// files replace files of the repository and the inputs: jobs.json and record.jsonl.
		files    map[string]string
		wantExit int
		want     []string
	}{
		{
			name: "a run whose end-to-end job proved the release", wantExit: exitPassed,
			want: []string{
				"releasecheck: ok: the job \"gates / CI\" succeeded\n",
				"releasecheck: ok: the job \"gates / live tests (pinned PDP)\" succeeded\n",
				"releasecheck: ok: the e2e record holds 3 live requests, at least as many as " +
					"the 3 scenarios of tools/e2e/required.txt (a count sentinel)\n",
			},
		},
		{
			name: "a run that proved nothing", wantExit: exitFailed,
			files: map[string]string{
				"jobs.json": `{"jobs": [` +
					jobOf("gates / live tests (pinned PDP)", "failure") + `]}`,
				"record.jsonl": recordOf("1", live, live, requestLine("dryrun"),
					requestLine("wire")),
			},
			want: []string{
				"the run has no job \"gates / CI\", so the gate did not run",
				"the job \"gates / live tests (pinned PDP)\" is completed with the conclusion " +
					"\"failure\", not success: the release needs it to succeed in this run",
				"the e2e record is of a run that exited 1",
				"the e2e record holds 2 live requests, fewer than the 3 scenarios of " +
					"tools/e2e/required.txt: the scenarios did not run against Permit, or did " +
					"not record",
			},
		},
		{
			name: "a record without its session trailer", wantExit: exitFailed,
			files: map[string]string{"record.jsonl": recordOf("", live, live, live)},
			want:  []string{"the e2e record has no session trailer: its run did not finish"},
		},
		{
			name: "jobs that are not JSON", wantExit: exitDidNotRun,
			files: map[string]string{"jobs.json": "Not Found"},
			want:  []string{"releasecheck: DID NOT RUN: "},
		},
		{
			name:     "a page without jobs",
			wantExit: exitDidNotRun,
			files: map[string]string{
				"jobs.json": jobsPages() + `{"message": "Not Found"}`,
			},
			want: []string{"jobs.json: page 3 has no jobs: it is not a list of a run's jobs\n"},
		},
		{
			name: "no page", wantExit: exitDidNotRun,
			files: map[string]string{"jobs.json": "\n"},
			want:  []string{"jobs.json is empty: it is not a list of a run's jobs\n"},
		},
		{
			name: "a record with a line that is not JSON", wantExit: exitDidNotRun,
			files: map[string]string{"record.jsonl": three + "{\n"},
			want:  []string{"record.jsonl:7: unexpected end of JSON input\n"},
		},
		{
			name: "a record with a line of another type", wantExit: exitDidNotRun,
			files: map[string]string{"record.jsonl": three + `{"type": "test"}` + "\n"},
			want: []string{"record.jsonl:7: a line of type \"test\", which a request record " +
				"does not hold\n"},
		},
		{
			name: "a session trailer without its exit status", wantExit: exitDidNotRun,
			files: map[string]string{"record.jsonl": `{"type":"session","tests":1}` + "\n"},
			want:  []string{"record.jsonl:1: a session trailer without exit_status\n"},
		},
		{
			name: "no record", wantExit: exitDidNotRun,
			files: map[string]string{"record.jsonl": ""},
			want:  []string{"record.jsonl: no such file or directory\n"},
		},
		{
			name: "a list of required tests without a scenario", wantExit: exitDidNotRun,
			files: map[string]string{requiredFile: "example.com/e2e TestCloud\n"},
			want: []string{"tools/e2e/required.txt names no subtest, so the e2e record has no " +
				"count to reach\n"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			files := repoFiles()
			files["jobs.json"] = jobsPages()
			files["record.jsonl"] = three
			maps.Copy(files, tt.files)
			for name, content := range files {
				if content == "" {
					delete(files, name)
				}
			}
			writeTree(t, dir, files)

			exit, stdout := runCheck("e2e", "-root", dir,
				"-jobs", filepath.Join(dir, "jobs.json"), "-ci-job", "gates / CI",
				"-e2e-job", "gates / live tests (pinned PDP)",
				"-record", filepath.Join(dir, "record.jsonl"))

			assertResult(t, exit, tt.wantExit, stdout, tt.want...)
			if tt.wantExit == exitFailed {
				assertFailures(t, stdout, tt.want...)
			}
		})
	}
}

func TestNotes(t *testing.T) {
	changelog := "# Changelog\n\n## v2.1.0 (unreleased)\n\n### Client\n\n- A change.\n\n\n" +
		"## v2.0.0 (2026-10-30)\n\n- The first release.\n"
	surface := "apisurface: release\ngorelease -base=v2.1.0-rc.1\n" +
		"  incompatible: UsersService.Sync: removed\n" +
		"  incompatible: models.User.Email: changed from string to *string\n" +
		"  # summary\nPASS: v2.1.0: 2 incompatible changes since the prerelease v2.1.0-rc.1\n"
	tests := []struct {
		name, tag, changelog string
		// surface is the output of apisurface; "-" names a file that does not exist.
		surface string
		// want is the whole output, or wantErr the end of the reason why notes did not run.
		want, wantErr string
	}{
		{
			name: "a release candidate", tag: "v2.1.0-rc.2", changelog: changelog,
			want: "### Client\n\n- A change.\n",
		},
		{
			name: "a section that is the whole changelog", tag: "v2.1.0",
			changelog: "## v2.1.0\n- A change.\n", want: "- A change.\n",
		},
		{
			name: "incompatible changes after a release candidate", tag: "v2.1.0",
			changelog: changelog, surface: surface,
			want: "### Client\n\n- A change.\n\n### Incompatible changes since v2.1.0-rc.1\n\n" +
				"- UsersService.Sync: removed\n" +
				"- models.User.Email: changed from string to *string\n",
		},
		{
			name: "no incompatible change", tag: "v2.1.0", changelog: changelog,
			surface: "gorelease -base=none -version=v2.1.0\n# summary\n",
			want:    "### Client\n\n- A change.\n",
		},
		{
			name: "no section", tag: "v2.2.0", changelog: changelog,
			wantErr: "releasecheck: DID NOT RUN: CHANGELOG.md has no section \"## v2.2.0\"\n",
		},
		{
			name: "an empty section", tag: "v2.1.0", changelog: "## v2.1.0\n\n## v2.0.0\n",
			wantErr: "the section \"## v2.1.0\" of CHANGELOG.md is empty\n",
		},
		{
			name: "a tag that is not a release tag", tag: "2.1.0", changelog: changelog,
			wantErr: "the tag \"2.1.0\" is not a v2 release tag, such as v2.1.0\n",
		},
		{
			name: "no changelog", tag: "v2.1.0",
			wantErr: "CHANGELOG.md: no such file or directory\n",
		},
		{
			name: "no surface output", tag: "v2.1.0", changelog: changelog, surface: "-",
			wantErr: "surface.txt: no such file or directory\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			files := map[string]string{}
			if tt.changelog != "" {
				files[changelogFile] = tt.changelog
			}
			args := []string{"notes", "-root", dir, "-tag", tt.tag}
			if tt.surface != "" {
				args = append(args, "-surface", filepath.Join(dir, "surface.txt"))
				if tt.surface != "-" {
					files["surface.txt"] = tt.surface
				}
			}
			writeTree(t, dir, files)

			exit, stdout := runCheck(args...)

			if tt.wantErr != "" {
				assertResult(t, exit, exitDidNotRun, stdout, tt.wantErr)
				return
			}
			if exit != exitPassed || stdout != tt.want {
				t.Errorf("notes exited %d and printed\n%s\nwant %d and\n%s", exit, stdout,
					exitPassed, tt.want)
			}
		})
	}
}
