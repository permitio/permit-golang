package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	checkoutSHA = "3d3c42e5aac5ba805825da76410c181273ba90b1"
	setupGoSHA  = "b7ad1dad31e06c5925ef5d2fc7ad053ef454303e"
	ciYML       = ".github/workflows/ci.yml"
	otherYML    = ".github/workflows/other.yml"
	releaseYML  = ".github/workflows/release.yml"
	wrapScript  = ".github/scripts/wrap.sh"
)

// validWorkflow is a workflow that follows every rule. The tests break the rules by replacing
// parts of it.
//
//go:embed testdata/ci.yml
var validWorkflow string

// validScript wraps its output in stop-commands and writes a multi-line value with a random
// delimiter.
const validScript = `#!/usr/bin/env bash
# A version in a comment, such as 1.2.3, is allowed.
token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
echo "::stop-commands::$token"
delimiter=$token
echo "report<<$delimiter" >>"$GITHUB_OUTPUT"
curl --proxy http://127.0.0.1:9 https://example.com/
done <<<"$listed"
`

// Parts of validWorkflow that the tests replace.
const (
	// weeklyIf is the if: of the job weekly, and weeklyEnv the line that declares its cron.
	weeklyIf  = "(!inputs.mode && github.event.schedule == '0 1 * * 1') || inputs.mode == 'weekly'"
	weeklyEnv = "  WEEKLY_CRON: \"0 1 * * 1\"\n"
	// testGate is the if: of the job test, and testCommand the last line of the job.
	testGate = "    if: >-\n      (!inputs.mode && (github.event_name == 'pull_request' || " +
		"github.event_name == 'push'))\n      || inputs.mode == 'pr' || inputs.mode == 'release'\n"
	testCommand = "          go test ./...\n"
	// ciRun is the run: of the job ci.
	ciRun = "        run: .github/scripts/wrap.sh\n"
)

const validLock = `# The lock.
[fake-tool]
version = 1.2.3
url = https://example.com/fake-tool-{version}.tar.gz
`

// The three lines that start a run: block and stop workflow commands.
const (
	tokenLine = `token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')`
	stopLine  = `echo "::stop-commands::$token"`
	trapLine  = `trap 'echo "::$token::"' EXIT`
)

// specLock is the lock of the spec snapshots, and validSpecLock one whose pdp-cloud entry has the
// URL of the cloud PDP's spec.
const (
	specLock      = "tools/specs/lock.json"
	validSpecLock = `{"pdp-cloud": {"url": "https://cloudpdp.api.permit.io/openapi.json"}}` + "\n"
)

// thirdParty is a workflow that calls a reusable workflow of another repository, and uses a
// local action, an action in a subdirectory of its repository and two actions out of order, one
// without a version comment.
const thirdParty = "on: push\njobs:\n" +
	"  call:\n    uses: octo/repo/.github/workflows/w.yml@" + checkoutSHA + "  # v1.0.0\n" +
	"  build:\n    runs-on: ubuntu-24.04\n    timeout-minutes: 5\n    steps:\n" +
	"      - uses: ./.github/actions/x\n" +
	"      - uses: octo/tools/setup@" + setupGoSHA + "  # v2.0.0\n" +
	"      - uses: octo/b@" + setupGoSHA + "  # v1.1.0\n" +
	"      - uses: octo/a@" + checkoutSHA + "\n"

// acceptedFingerprint is a string shaped like a gitleaks fingerprint, which cicheck never prints.
var acceptedFingerprint = strings.Repeat("ab", 20) + ":internal/x_test.go:generic-api-key:87"

// validFiles returns the files of a repository that follows every rule.
func validFiles() map[string]string {
	return map[string]string{
		ciYML:                           validWorkflow,
		wrapScript:                      validScript,
		".github/scripts/no-version.sh": "echo 127.0.0.1\n",
		lockFile:                        validLock,
		specLock:                        validSpecLock,
		".github/workflows/README.md":   "not a workflow\n",
		"go.mod":                        "module example.com/sdk\n",
		"tools/go.mod":                  "module example.com/sdk/tools\n",
		dependabotFile:                  validDependabot,
		hooksFile:                       validHooks,
	}
}

// change is one change to the valid repository. It replaces from with to in file; when from is
// empty, it writes to as the whole file, and when remove is set, it removes the file.
type change struct {
	file, from, to string
	remove         bool
}

// inCI replaces from with to in ci.yml.
func inCI(from, to string) change {
	return change{file: ciYML, from: from, to: to}
}

// testSteps adds steps at the end of the job test of ci.yml.
func testSteps(steps ...string) change {
	return inCI(testCommand, testCommand+strings.Join(steps, ""))
}

// stopStep is a step that stops workflow commands and runs command. start is what comes before its
// run:, such as "      - ".
func stopStep(start, command string) string {
	return start + "run: |\n          " +
		strings.Join([]string{tokenLine, stopLine, trapLine, command}, "\n          ") + "\n"
}

// setupGo is a setup-go step with the input with and no cache.
func setupGo(with string) string {
	return "      - uses: actions/setup-go@" + setupGoSHA + "  # v7.0.0\n" +
		"        with:\n          cache: false\n          " + with + "\n"
}

// pushWorkflow writes file as a workflow that runs the jobs on a push.
func pushWorkflow(file, jobs string) change {
	return change{file: file, to: "on: push\npermissions: {}\njobs:\n" + jobs}
}

// withChanges returns the files of the valid repository with the changes made, and fails the
// test when a file does not have the text a change replaces.
func withChanges(t *testing.T, changes []change) map[string]string {
	t.Helper()
	files := validFiles()
	for _, c := range changes {
		switch {
		case c.remove:
			delete(files, c.file)
		case c.from == "":
			files[c.file] = c.to
		case !strings.Contains(files[c.file], c.from):
			t.Fatalf("%s has no %q", c.file, c.from)
		default:
			files[c.file] = strings.Replace(files[c.file], c.from, c.to, 1)
		}
	}
	return files
}

// writeRepository makes a new directory a git repository on branch main whose index tracks the
// files, which map a slash path relative to the root to its content. It returns the workflows
// directory.
func writeRepository(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	gitIn(t, root, "init", "--quiet", "--initial-branch=main")
	writeFiles(t, root, files)
	gitIn(t, root, "add", "--all")
	return filepath.Join(root, ".github", "workflows")
}

// writeFiles writes the files under root: files maps a slash path relative to root to its
// content.
func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// gitIn runs git in dir with a fixed author and no user or system configuration. A commit starts
// git maintenance, which can run git gc, in a process that outlives it, so gitIn turns both off;
// a process that keeps the output open after git exits fails the test after WaitDelay instead of
// hanging it.
func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=maintenance.auto", "GIT_CONFIG_VALUE_0=false",
		"GIT_CONFIG_KEY_1=gc.auto", "GIT_CONFIG_VALUE_1=0",
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com")
	cmd.WaitDelay = 30 * time.Second
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
}

// runCicheck runs cicheck with args and returns its exit code, stdout and stderr.
func runCicheck(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	exit := run(t.Context(), args, &stdout, &stderr)
	return exit, stdout.String(), stderr.String()
}

// checkCase is a repository to check: the valid one with changes made. cicheck prints exactly
// the findings, in their order; without one, the repository passes.
type checkCase struct {
	name     string
	changes  []change
	findings []wantFinding
}

// wantFinding is a finding that cicheck prints: at is a part of the line that it names, or of the
// path of its file when it names no line, and msg a part of its message.
type wantFinding struct{ at, msg string }

// printedFinding matches a printed finding, and captures its file, its line and its message.
var printedFinding = regexp.MustCompile(`^cicheck: ([^:]+):(?:([0-9]+):)? (.*)$`)

// checkRepositories runs cicheck on the repository of each case.
func checkRepositories(t *testing.T, tests []checkCase) {
	t.Helper()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			files := withChanges(t, tt.changes)
			wantExit, wantEnd := exitPassed, " scripts\ncicheck: PASS\n"
			if n := len(tt.findings); n > 0 {
				wantExit = exitFailed
				wantEnd = fmt.Sprintf("cicheck: rules that do not hold: %d\ncicheck: FAIL\n", n)
			}

			exit, stdout, stderr := runCicheck(t, "-workflows", writeRepository(t, files))

			if exit != wantExit || !strings.HasSuffix(stdout, wantEnd) || stderr != "" {
				t.Fatalf("exit = %d, want %d and stdout that ends with %q; stderr: %q; stdout:\n%s",
					exit, wantExit, wantEnd, stderr, stdout)
			}
			if strings.Contains(stdout, acceptedFingerprint) {
				t.Errorf("stdout prints the fingerprint:\n%s", stdout)
			}
			lines := strings.Split(stdout, "\n")
			for i, want := range tt.findings {
				m := printedFinding.FindStringSubmatch(lines[i])
				if m == nil {
					t.Fatalf("line %d of stdout is not a finding:\n%s", i+1, stdout)
				}
				at := m[1]
				if n, err := strconv.Atoi(m[2]); err == nil {
					at = strings.Split(files[m[1]], "\n")[n-1]
				}
				if !strings.Contains(at, want.at) || !strings.Contains(m[3], want.msg) {
					t.Errorf("finding %d, at %q, is\n%s\nwant one at %q with the message\n%s", i+1,
						at, lines[i], want.at, want.msg)
				}
			}
		})
	}
}

// TestCheckCounts checks all that cicheck prints for a repository that follows every rule.
func TestCheckCounts(t *testing.T) {
	t.Parallel()

	exit, stdout, stderr := runCicheck(t, "-workflows", writeRepository(t, validFiles()))

	want := "cicheck: checked 2 Go modules and 3 Dependabot entries\n" +
		"cicheck: checked 1 workflows, 4 jobs, 7 steps and 2 scripts\ncicheck: PASS\n"
	if exit != exitPassed || stdout != want || stderr != "" {
		t.Errorf("exit = %d, stderr = %q, stdout:\n%s\nwant exit 0, stdout:\n%s", exit, stderr,
			stdout, want)
	}
}

func TestCheck(t *testing.T) {
	t.Parallel()
	const (
		gate = "(!inputs.mode && (github.event_name == 'pull_request' || " +
			"github.event_name == 'push')) || inputs.mode == 'pr' || inputs.mode == 'release'"
		pullRequestGate = "!inputs.mode && github.event_name == 'pull_request'"
		cron            = "    - cron: \"0 1 * * 1\"\n"
		checkout        = "      - uses: actions/checkout@" + checkoutSHA + "  # v7.0.1\n"
		expected        = "EXPECTED_JOBS: "
		callCI          = "    uses: ./.github/workflows/ci.yml\n"
		target          = "runs on pull_request_target, which runs with the base repository's"
	)
	checkRepositories(t, []checkCase{
		{
			name: "jobs and files in other forms that the rules allow",
			changes: []change{
				inCI("if: always()", "if: ${{ always() }}"),
				inCI(testGate, "    if: ${{ "+gate+" }}\n"),
				inCI("  weekly:\n", "  weekly:\n    concurrency: ci-weekly\n"),
				{file: ".github/workflows/old.yml/README.md", to: "not a workflow\n"},
				{file: ".github/scripts/lib/helper.sh", to: "gitleaks git\n"},
				{file: ".github/scripts/package.json", to: "{\"typescript\": \"7.0.2\"}\n"},
			},
		},
		{
			name: "steps in other forms that the rules allow",
			changes: []change{
				inCI("        with:\n          persist-credentials: false\n",
					"        with: &no-credentials\n          persist-credentials: false\n"),
				inCI("        include:\n          - {go: GO_OLD}\n          - {go: GO_NEW}\n",
					"        go: [GO_OLD, GO_NEW]\n"),
				testSteps(checkout+"        with: *no-credentials\n",
					"      - uses: ./.github/actions/setup\n",
					setupGo("go-version: 1.27.1"),
					setupGo("go-version: ${{ env.GO_NEW }}"),
					setupGo("go-version-file: tools/go.mod\n          check-latest: false"),
					"      - if: always()\n        run: .github/scripts/pdp-up.sh down\n"),
				{file: ".github/scripts/pdp-up.sh", to: validScript},
			},
		},
		{
			name: "a job in PULL_REQUEST_JOBS",
			changes: []change{
				inCI(`PULL_REQUEST_JOBS: ""`, "PULL_REQUEST_JOBS: test"),
				inCI(testGate, "    if: \""+pullRequestGate+"\"\n"),
			},
		},
		{
			name: "a job that CI does not need",
			changes: []change{
				inCI("needs: [format, test, weekly]", "needs: [format, test]"),
			},
			findings: []wantFinding{
				{"  weekly:", "CI's needs does not list job weekly, so CI would pass whatever " +
					"it does"},
				{"  weekly:", "job weekly's if: depends on the schedule; list it in " +
					"SCHEDULED_JOBS as weekly:<mode>"},
				{expected, "EXPECTED_JOBS is \"3\", but CI needs 2 jobs"},
				{expected, "SCHEDULED_JOBS names weekly, which CI does not need"},
				{expected, "PULL_REQUEST_CHECKS names weekly, which is in neither"},
			},
		},
		{
			name: "CI's needs with a job twice, a job that does not exist and CI itself",
			changes: []change{
				inCI("needs: [format, test, weekly]",
					"needs: [format, test, weekly, test, lint, ci]"),
			},
			findings: []wantFinding{
				{"    needs: ", "CI's needs lists test twice"},
				{"    needs: ", "CI's needs lists lint, which is not another job of this workflow"},
				{"    needs: ", "CI's needs lists ci, which is not another job of this workflow"},
				{expected, "EXPECTED_JOBS is \"3\", but CI needs 5 jobs"},
			},
		},
		{
			name:    "no step that sets EXPECTED_JOBS",
			changes: []change{inCI(expected, "EXPECTED: ")},
			findings: []wantFinding{
				{"  ci:", "no step of job ci sets EXPECTED_JOBS"},
			},
		},
		{
			name: "two steps that set EXPECTED_JOBS",
			changes: []change{
				inCI(ciRun, ciRun+"      - env:\n          EXPECTED_JOBS: 2\n"+ciRun),
			},
			findings: []wantFinding{
				{"  ci:", "2 steps of job ci set EXPECTED_JOBS; keep one"},
			},
		},
		{
			name: "the CI job under another name and without always()",
			changes: []change{
				inCI("    name: CI\n", "    name: Aggregate\n"),
				inCI("if: always()", "if: success()"),
			},
			findings: []wantFinding{
				{"  ci:", "job ci is named \"Aggregate\"; name it CI: the ruleset requires the " +
					"checks CI and e2e / CI, and every pull request would wait for them forever"},
				{"  ci:", "job ci needs if: always()"},
			},
		},
		{
			name:    "no CI job",
			changes: []change{inCI("  ci:\n    name: CI\n", "  aggregate:\n    name: CI\n")},
			findings: []wantFinding{
				{".github/workflows", "no workflow has a job \"ci\" named \"CI\""},
				{ciYML, "runs on pull_request outside the CI workflow"},
				{"  aggregate:", "job aggregate runs under if: always()"},
			},
		},
		{
			name: "two workflows with a CI job",
			changes: []change{{
				file: otherYML,
				to:   strings.Replace(validWorkflow, "group: ci-", "group: other-", 1),
			}},
			findings: []wantFinding{
				{".github/workflows", "2 workflows have a job \"ci\" named \"CI\": " + ciYML +
					", " + otherYML + "; keep one"},
			},
		},
		{
			name: "steps and a job under always() that neither clean up nor post",
			changes: []change{
				{file: ".github/scripts/pdp-up.sh", to: validScript},
				testSteps("      - if: always()\n        run: .github/scripts/pdp-up.sh up\n",
					"      - if: always()\n        run: .github/scripts/wrap.sh down\n",
					stopStep("      - if: always()\n        ", "node .github/scripts/report.ts")),
				inCI("      - name: Test\n", "      - name: Test\n        if: always()\n"),
				inCI("    if: "+weeklyIf, "    if: always()"),
			},
			findings: []wantFinding{
				{"- name: Test", "a step under if: always() runs neither a cleanup nor a Slack " +
					"post, so a cancelled run would still run it; use if: !cancelled() instead"},
				{"- if: always()", "a step under if: always() runs neither a cleanup"},
				{"- if: always()", "a step under if: always() runs neither a cleanup"},
				{"- if: always()", "a step under if: always() runs neither a cleanup"},
				{"  weekly:", "job weekly runs under if: always(), which only the CI job, a " +
					"job that needs CI and a job that posts to Slack may use"},
				{"    if: always()", "job weekly is in SCHEDULED_JOBS, so its if: must be"},
			},
		},
		{
			// cicheck checks the runner of every job before the if: of any.
			name: "a pull request check without an if:, above a job on another runner",
			changes: []change{
				inCI(testGate, ""),
				inCI(weeklyIf+"\n    runs-on: ubuntu-24.04",
					weeklyIf+"\n    runs-on: ubuntu-latest"),
			},
			findings: []wantFinding{
				{"  test:", "job test is outside SCHEDULED_JOBS and PULL_REQUEST_JOBS, so its " +
					"if: must be " + gate},
				{"  weekly:", "job weekly runs on \"ubuntu-latest\"; use ubuntu-24.04"},
			},
		},
		{
			name:    "a pull request check that runs on the schedule",
			changes: []change{inCI(testGate, "    if: github.event_name == 'schedule'\n")},
			findings: []wantFinding{
				{"  test:", "job test's if: depends on the schedule; list it in SCHEDULED_JOBS " +
					"as test:<mode>"},
			},
		},
		{
			name:    "a job in PULL_REQUEST_JOBS with the if: of the pull request checks",
			changes: []change{inCI(`PULL_REQUEST_JOBS: ""`, "PULL_REQUEST_JOBS: test")},
			findings: []wantFinding{
				{"  test:", "job test is in PULL_REQUEST_JOBS, so its if: must be " +
					pullRequestGate},
			},
		},
		{
			name: "lists that name jobs CI does not need",
			changes: []change{
				inCI(`PULL_REQUEST_JOBS: ""`, "PULL_REQUEST_JOBS: lint"),
				inCI(`ADVISORY_JOBS: ""`, "ADVISORY_JOBS: live\n          E2E_JOBS: later"),
			},
			findings: []wantFinding{
				{expected, "PULL_REQUEST_JOBS names lint, which CI does not need"},
				{expected, "E2E_JOBS names later, which CI does not need"},
				{expected, "ADVISORY_JOBS names live, which CI does not need"},
			},
		},
		{
			name: "SCHEDULED_JOBS entries that are not job:mode",
			changes: []change{
				inCI("SCHEDULED_JOBS: weekly:weekly", `SCHEDULED_JOBS: "weekly :weekly weekly:"`),
			},
			findings: []wantFinding{
				{"  weekly:", "job weekly's if: depends on the schedule"},
				{expected, "SCHEDULED_JOBS entry \"weekly\" is not job:mode"},
				{expected, "SCHEDULED_JOBS entry \":weekly\" is not job:mode"},
				{expected, "SCHEDULED_JOBS entry \"weekly:\" is not job:mode"},
				{expected, "PULL_REQUEST_CHECKS names weekly, which is in neither"},
			},
		},
		{
			name: "a periodic job that a called run selects by its caller's cron",
			changes: []change{
				inCI(weeklyIf, "github.event.schedule == '0 1 * * 1' || inputs.mode == 'weekly'"),
			},
			findings: []wantFinding{
				{"    if: github.event.schedule", "job weekly is in SCHEDULED_JOBS, so its if: " +
					"must be (!inputs.mode && github.event.schedule == '<WEEKLY_CRON>') ||"},
			},
		},
		{
			name: "an advisory periodic job that runs on a push too",
			changes: []change{
				inCI(weeklyIf, weeklyIf+" || github.event_name == 'push'"),
				inCI(`ADVISORY_JOBS: ""`, "ADVISORY_JOBS: weekly"),
			},
			findings: []wantFinding{
				{"    if: (!inputs", "job weekly is in SCHEDULED_JOBS, so its if: must be"},
			},
		},
		{
			name:    "a periodic job that names another mode",
			changes: []change{inCI("inputs.mode == 'weekly'", "inputs.mode == 'pr'")},
			findings: []wantFinding{
				{"    if: (!inputs", "job weekly is in SCHEDULED_JOBS for mode weekly, but its " +
					"if: names mode pr"},
			},
		},
		{
			name: "a periodic job that names a cron its mode does not declare",
			changes: []change{
				inCI("event.schedule == '0 1 * * 1'", "event.schedule == '0 3 * * 1'"),
			},
			findings: []wantFinding{
				{"    if: (!inputs", "job weekly's if: names the cron \"0 3 * * 1\", but " +
					"WEEKLY_CRON is \"0 1 * * 1\""},
			},
		},
		{
			name: "a periodic job in a mode without a cron",
			changes: []change{
				inCI("SCHEDULED_JOBS: weekly:weekly", "SCHEDULED_JOBS: weekly:security"),
				inCI("inputs.mode == 'weekly'", "inputs.mode == 'security'"),
			},
			findings: []wantFinding{
				{"    if: (!inputs", "job weekly runs in mode security, but the workflow env " +
					"has no SECURITY_CRON"},
			},
		},
		{
			name: "crons that on.schedule and the env do not both have once",
			changes: []change{
				inCI(cron, cron+cron+"    - cron: \"0 0 * * *\"\n"),
				inCI(weeklyEnv, weeklyEnv+
					"  E2E_CRON: \"0 1 * * 1\"\n  DRIFT_CRON: \"0 2 * * 4\"\n"+
					"  DAILY_CRON_OLD: \"0 0 * * *\"\n"),
			},
			findings: []wantFinding{
				{"- cron: \"0 1", "on.schedule lists the cron \"0 1 * * 1\" twice"},
				{"- cron: \"0 0", "on.schedule has the cron \"0 0 * * *\", which no " +
					"<MODE>_CRON variable in the workflow env declares"},
				{"  WEEKLY_CRON", "declares the cron \"0 1 * * 1\" as both E2E_CRON and " +
					"WEEKLY_CRON"},
				{"  DRIFT_CRON", "DRIFT_CRON = \"0 2 * * 4\", which on.schedule does not list"},
			},
		},
		{
			name: "actions and a workflow that are not pinned to a commit",
			changes: []change{
				inCI("checkout@"+checkoutSHA+"  # v7.0.1", "checkout@v7"),
				inCI("setup-go@"+setupGoSHA, "setup-go@b7ad1da"),
				pushWorkflow(otherYML,
					"  call:\n    uses: octo/repo/.github/workflows/w.yml@main\n"+
						"  tag:\n    uses: octo/repo/.github/workflows/w.yml@"+checkoutSHA+"-v1\n"),
			},
			findings: []wantFinding{
				{"checkout@v7", "uses: actions/checkout@v7 is not pinned to a 40-character " +
					"commit SHA"},
				{"setup-go@b7ad1da", "uses: actions/setup-go@b7ad1da is not pinned"},
				{"w.yml@main", "uses: octo/repo/.github/workflows/w.yml@main is not pinned"},
				{checkoutSHA + "-v1", checkoutSHA + "-v1 is not pinned"},
			},
		},
		{
			name: "pins without a version",
			changes: []change{
				inCI(checkoutSHA+"  # v7.0.1", checkoutSHA),
				inCI(setupGoSHA+"  # v7.0.0", setupGoSHA+"  # v7.0.0-rc1"),
			},
			findings: []wantFinding{
				{"actions/checkout@", checkoutSHA + " has no version comment such as # v1.2.3"},
				{"actions/setup-go@", setupGoSHA + " has no version comment such as # v1.2.3"},
			},
		},
		{
			name: "checkouts that keep their token",
			changes: []change{
				inCI("persist-credentials: false", "persist-credentials: true"),
				testSteps(checkout),
			},
			findings: []wantFinding{
				{"actions/checkout@", "actions/checkout needs persist-credentials: false"},
				{"actions/checkout@", "actions/checkout needs persist-credentials: false"},
			},
		},
		{
			name: "jobs without a timeout",
			changes: []change{
				inCI("    timeout-minutes: 10\n", ""),
				inCI("timeout-minutes: 5", "timeout-minutes: 0"),
			},
			findings: []wantFinding{
				{"  test:", "job test has no timeout-minutes"},
				{"  ci:", "job ci has no timeout-minutes"},
			},
		},
		{
			name: "a scanner that reads an expression and does not stop workflow commands",
			changes: []change{
				testSteps("      - run: gitleaks git \"${{ github.event.pull_request.title }}\"\n"),
			},
			findings: []wantFinding{
				{"- run: gitleaks", "run: contains ${{; pass the value through env:"},
				{"- run: gitleaks", notStopped},
			},
		},
		{
			name: "no .github/scripts directory",
			changes: []change{
				{file: wrapScript, remove: true},
				{file: ".github/scripts/no-version.sh", remove: true},
			},
			findings: []wantFinding{
				{"- run: |", "run: runs .github/scripts/wrap.sh, which does not exist"},
				{"run: .github/scripts/wrap.sh", "runs .github/scripts/wrap.sh, which does not " +
					"exist"},
			},
		},
		{
			// The second value of the run: has the fixed delimiter.
			name: "fixed delimiters in a run: and in a script",
			changes: []change{
				inCI("go test ./...", `echo "a<<$token" >>"$GITHUB_ENV"; echo "b<<EOF" >>"$F"`),
				{file: wrapScript, from: "report<<$delimiter", to: "report<<'END'"},
			},
			findings: []wantFinding{
				{"report<<'END'", "the multi-line value report uses the fixed delimiter \"END\""},
				{"run: |", "the multi-line value b uses the fixed delimiter \"EOF\""},
			},
		},
		{
			name: "a setup-go step with a cache, check-latest and no Go version",
			changes: []change{testSteps(strings.Replace(
				setupGo("go-version-file: .go-version\n          check-latest: true"),
				"          cache: false\n", "", 1))},
			findings: []wantFinding{
				{"actions/setup-go@", "actions/setup-go needs cache: false"},
				{"actions/setup-go@", "actions/setup-go sets check-latest"},
				{"actions/setup-go@", "actions/setup-go needs a go-version, or a " +
					"go-version-file that names a go.mod"},
			},
		},
		{
			name: "Go versions that are not exact releases",
			changes: []change{
				inCI(`GO_NEW: "1.27.1"`, `GO_NEW: "1.27.1-rc1"`),
				inCI("- {go: GO_OLD}", "- {go: GO_NEXT}"),
				testSteps(setupGo("go-version: 1.27.x"),
					setupGo("go-version: ${{ env[matrix.v] }}")),
			},
			findings: []wantFinding{
				{"  GO_NEW:", "GO_NEW = \"1.27.1-rc1\" is not an exact Go release"},
				{"actions/setup-go@", "${{ env[matrix.go] }}: the workflow env has no GO_NEXT"},
				{"actions/setup-go@", "go-version \"1.27.x\" is not an exact Go release"},
				{"actions/setup-go@", "${{ env[matrix.v] }}: the job's matrix has no v"},
			},
		},
		{
			name: "a concurrency group that starts with an expression",
			changes: []change{inCI("  group: ci-${{ github.sha }}",
				"  cancel-in-progress: true\n  group: ${{ github.sha }}")},
			findings: []wantFinding{
				{"  group: ", "the concurrency group \"${{ github.sha }}\" does not start with " +
					"a literal prefix"},
			},
		},
		{
			name: "concurrency groups whose prefix is longer and shorter than the one of CI",
			changes: []change{{
				file: releaseYML,
				to: "on: push\nconcurrency:\n  group: ci-release-${{ github.sha }}\n" +
					"jobs:\n  tests:\n    concurrency: ci\n" + callCI,
			}},
			findings: []wantFinding{
				{"  group: ", "the concurrency group prefix \"ci-release-\" overlaps \"ci-\" in " +
					ciYML + "; give each workflow its own prefix"},
				{"    concurrency: ci", "the concurrency group prefix \"ci\" overlaps \"ci-\" in"},
			},
		},
		{
			name: "filters under pull_request",
			changes: []change{inCI("  pull_request:\n", "  pull_request:\n"+
				"    branches: [master]\n    branches-ignore: [wip/*]\n"+
				"    paths: ['**.go']\n    paths-ignore: ['**.md']\n")},
			findings: []wantFinding{
				{"    branches:", "pull_request has a branches filter; CI must run on every " +
					"pull request, into any branch"},
				{"    branches-ignore:", "pull_request has a branches-ignore filter"},
				{"    paths:", "pull_request has a paths filter"},
				{"    paths-ignore:", "pull_request has a paths-ignore filter"},
			},
		},
		{
			name: "pull_request_target as a key, in a list and alone",
			changes: []change{
				inCI("  pull_request:\n", "  pull_request_target:\n"),
				{file: otherYML, to: "on: [push, pull_request_target]\njobs:\n  x:\n" + callCI},
				{file: releaseYML, to: "on: pull_request_target\njobs:\n  x:\n" + callCI},
			},
			findings: []wantFinding{
				{"  pull_request_target:", target},
				{"on: [push", target},
				{"on: pull", target},
			},
		},
		{
			name: "a hard-coded version in a script",
			changes: []change{{
				file: ".github/scripts/fetch.sh",
				to:   "# Downloads prek.\ncurl https://example.com/prek/v0.5.5/prek.tar.gz\n",
			}},
			findings: []wantFinding{
				{"curl", "hard-codes the version v0.5.5; read versions from tools/binaries.lock"},
			},
		},
		{
			name: "a script that breaks a rule and a workflow without jobs",
			changes: []change{
				{file: ciYML, to: "on: push\n"},
				{file: wrapScript, from: "report<<$delimiter", to: "report<<EOF"},
			},
			findings: []wantFinding{
				{"report<<EOF", "uses the fixed delimiter \"EOF\""},
			},
		},
		{
			name: "a string shaped like a gitleaks fingerprint",
			changes: []change{
				{file: ".github/accept.txt", to: "# accepted\n" + acceptedFingerprint + "\n"},
			},
			findings: []wantFinding{
				{acceptedFingerprint, "holds a string shaped like a gitleaks fingerprint " +
					"(<commit>:<path>:<rule>:<line>); keep accepted findings out of the"},
			},
		},
		{
			name: "committed files of Trivy and previews of Slack messages",
			changes: []change{
				{file: "trivy.yaml", to: "severity: [CRITICAL]\n"},
				{file: "tools/.trivyignore.yaml", to: "vulnerabilities: []\n"},
				{file: "internal/x/.trivyignore", to: "CVE-2025-22868\n"},
				{file: ".github/scripts/slack-previews/a.json", to: "{}\n"},
				{file: ".github/scripts/testdata/slack-previews/b/c.json", to: "{}\n"},
			},
			findings: []wantFinding{
				{".github/scripts/slack-previews/a.json", "the previews of the Slack messages " +
					"are not committed"},
				{".github/scripts/testdata/slack-previews/b/c.json", "the previews of the Slack"},
				{"internal/x/.trivyignore", "Trivy reads its settings or ignored findings"},
				{"tools/.trivyignore.yaml", "Trivy reads its settings or ignored findings"},
				{"trivy.yaml", "Trivy reads its settings or ignored findings from a file of " +
					"this name; .github/scripts/trivy.sh gives Trivy every setting on its"},
			},
		},
		{
			name: "files named almost like those of Trivy and the previews",
			changes: []change{
				{file: "docs/trivy.yaml.md", to: "# Trivy\n"},
				{file: "docs/mytrivy.yaml", to: "severity: [CRITICAL]\n"},
				{file: "docs/my.trivyignore", to: "CVE-2025-22868\n"},
				{file: ".github/scripts/slack-previews.ts", to: "export {};\n"},
				{file: "docs/my-slack-previews/a.json", to: "{}\n"},
			},
		},
	})
}

// notStopped is the start of the finding for a run: that does not stop workflow commands.
const notStopped = "run: does not start with the three lines that stop workflow commands"

// TestCheckStopCommands checks which run: blocks stop workflow commands before they run anything,
// or only call scripts that do. Output of any other could issue workflow commands.
func TestCheckStopCommands(t *testing.T) {
	t.Parallel()
	scripts := map[string]string{
		"wrap.sh": validScript, "fixed.sh": "echo \"::stop-commands::fixed\"\n",
	}
	type testCase struct {
		name string
		run  []string
		want string
	}
	tests := []testCase{
		{name: "the three lines alone", run: []string{tokenLine, stopLine, trapLine}},
		{
			name: "the three lines with another variable, after a comment, and eight commands",
			run: append([]string{
				"# Stop workflow commands.", "", strings.Replace(tokenLine, "token", "t", 1),
				`echo "::stop-commands::$t"`, `trap 'echo "::$t::"' EXIT`,
			}, slices.Repeat([]string{"true"}, 8)...),
		},
		{
			name: "nine commands after the three lines",
			run: append([]string{tokenLine, stopLine, trapLine},
				slices.Repeat([]string{"true"}, 9)...),
			want: "run: has 9 command lines after its stop lines, more than 8",
		},
		{
			name: "a call with plain and quoted arguments",
			run:  []string{wrapScript + ` "$A" b 'c d' --e=f`},
		},
		{name: "a call over two lines", run: []string{wrapScript + ` \`, "  --flag"}},
		{name: "no command", run: []string{"# Nothing to run."}},
		{name: "a tool", run: []string{"gitleaks git --redact"}, want: notStopped},
		{
			name: "a tool, with a backslash at the end", run: []string{`gitleaks git \`},
			want: notStopped,
		},
		{name: "a call, then a tool", run: []string{wrapScript, "go vet ./..."}, want: notStopped},
		{name: "no trap", run: []string{tokenLine, stopLine}, want: notStopped},
		{
			name: "a token that is not random",
			run:  []string{strings.Replace(tokenLine, "urandom", "zero", 1), stopLine, trapLine},
			want: notStopped,
		},
		{
			name: "a tool before the stop-commands line",
			run:  []string{tokenLine, "go vet ./...", stopLine, trapLine}, want: notStopped,
		},
		{
			name: "the stop-commands line with another variable",
			run:  []string{tokenLine, `echo "::stop-commands::$other"`, trapLine}, want: notStopped,
		},
		{
			name: "a trap on another condition",
			run:  []string{tokenLine, stopLine, strings.Replace(trapLine, "EXIT", "ERR", 1)},
			want: notStopped,
		},
		{
			name: "a script that does not exist", run: []string{".github/scripts/missing.sh"},
			want: "run: runs .github/scripts/missing.sh, which does not exist",
		},
		{
			name: "a script that stops commands with a fixed token",
			run:  []string{".github/scripts/fixed.sh"},
			want: "run: runs .github/scripts/fixed.sh, which prints no ::stop-commands:: line",
		},
	}
	// What follows a call must be plain or quoted arguments.
	for _, after := range []string{
		"&& gitleaks git", "| tee out", "; gitleaks git", `"$(gitleaks git)"`, "`gitleaks git`",
		">out", "<in",
	} {
		tests = append(tests, testCase{
			name: "a call followed by " + after, run: []string{wrapScript + " " + after},
			want: notStopped,
		})
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := &checker{}

			c.checkStopCommands(ciYML, 1, strings.Join(tt.run, "\n"), scripts)

			if tt.want == "" && len(c.findings) == 0 {
				return
			}
			if tt.want == "" || len(c.findings) != 1 ||
				!strings.HasPrefix(c.findings[0].msg, tt.want) {
				t.Errorf("findings = %+v, want %q", c.findings, tt.want)
			}
		})
	}
}

func TestCheckDidNotRun(t *testing.T) {
	t.Parallel()
	const marker = ".github/go.mod"
	tests := []struct {
		name string
		// changes are the changes to the valid repository, and args the arguments after -workflows.
		changes []change
		args    []string
		want    string
	}{
		{
			name: "no workflows directory", want: ".github/workflows: no such file or directory\n",
			changes: []change{
				{file: ciYML, remove: true}, {file: ".github/workflows/README.md", remove: true},
			},
		},
		{
			name:    "no workflow in the directory",
			changes: []change{{file: ciYML, remove: true}},
			want:    "holds no .yml or .yaml workflow\n",
		},
		{
			name:    "a workflow that is not YAML",
			changes: []change{{file: ciYML, to: "jobs: [\n"}},
			want:    "cicheck: DID NOT RUN: .github/workflows/ci.yml: yaml: line ",
		},
		{
			name:    "a workflow whose top level is a list",
			changes: []change{{file: ciYML, to: "- on: push\n"}},
			want:    ".github/workflows/ci.yml is not a workflow: its top level is not a mapping\n",
		},
		{
			name:    "an empty workflow",
			changes: []change{{file: ciYML, to: ""}},
			want:    ".github/workflows/ci.yml is not a workflow: its top level is not a mapping\n",
		},
		{
			name:    "a workflow without jobs",
			changes: []change{{file: ciYML, to: "on: push\n"}},
			want: "cicheck: checked 1 workflows, 0 jobs, 0 steps and 2 scripts\n" +
				"cicheck: DID NOT RUN: the workflows have no jobs\n",
		},
		{
			name: "an unknown flag", args: []string{"-fix"},
			want: "cicheck: DID NOT RUN: flag provided but not defined: -fix\n",
		},
		{
			name: "an argument", args: []string{"ci.yml"},
			want: "cicheck: DID NOT RUN: unexpected arguments [\"ci.yml\"]\n",
		},
		{
			name: "both print flags", args: []string{"-print-pins", "-print-allowed-actions"},
			want: "-print-pins and -print-allowed-actions exclude each other\n",
		},
		{
			name: "-include-ref without -print-allowed-actions",
			args: []string{"-include-ref", "main"},
			want: "cicheck: DID NOT RUN: -include-ref needs -print-allowed-actions\n",
		},
		{
			name: "-print-pins without a binaries lock", args: []string{"-print-pins"},
			changes: []change{{file: lockFile, remove: true}},
			want:    "binaries.lock: no such file or directory\n",
		},
		{
			name: "-print-pins with a lock entry without a version", args: []string{"-print-pins"},
			changes: []change{{file: lockFile, from: "version = 1.2.3\n", to: ""}},
			want:    "tools/binaries.lock:2: [fake-tool] has no version\n",
		},
		{
			name: "-print-pins with a lock version outside an entry", args: []string{"-print-pins"},
			changes: []change{{file: lockFile, from: "[fake-tool]\n", to: "version = 9.9.9\n"}},
			want:    "cicheck: DID NOT RUN: tools/binaries.lock:2: version is set outside an entry",
		},
		{
			name: "-print-pins with an empty lock", args: []string{"-print-pins"},
			changes: []change{{file: lockFile, to: "# nothing\n"}},
			want:    "tools/binaries.lock has no entries\n",
		},
		{
			name:    "no lock of the spec snapshots",
			changes: []change{{file: specLock, remove: true}},
			want:    "lock.json: no such file or directory\n",
		},
		{
			name:    "a lock of the spec snapshots that is not JSON",
			changes: []change{{file: specLock, to: "{\n"}},
			want:    "cicheck: DID NOT RUN: tools/specs/lock.json: unexpected end of JSON input\n",
		},
		{
			name:    "a lock with a relative URL of the cloud PDP",
			changes: []change{{file: specLock, from: "https://", to: ""}},
			want: "cicheck: DID NOT RUN: tools/specs/lock.json: the url of pdp-cloud, " +
				"\"cloudpdp.api.permit.io/openapi.json\", is not an absolute URL",
		},
		{
			name:    "no go.mod at the repository root",
			changes: []change{{file: "go.mod", remove: true}},
			want:    "cicheck: DID NOT RUN: git tracks no go.mod at the repository root",
		},
		{
			name:    "a zip marker whose go.mod does not parse",
			changes: []change{{file: marker, to: "module example.com/a\nmodule example.com/b\n"}},
			want:    "cicheck: DID NOT RUN: .github/go.mod:2: repeated module statement\n",
		},
		{
			name:    "no Dependabot configuration",
			changes: []change{{file: dependabotFile, remove: true}},
			want:    "dependabot.yml: no such file or directory\n",
		},
		{
			name:    "a Dependabot configuration that is not YAML",
			changes: []change{{file: dependabotFile, to: "updates: [\n"}},
			want:    "cicheck: DID NOT RUN: .github/dependabot.yml: yaml: line ",
		},
		{
			name:    "an empty Dependabot configuration",
			changes: []change{{file: dependabotFile, to: ""}},
			want:    ".github/dependabot.yml: its top level is not a mapping\n",
		},
		{
			name:    "a hook configuration whose top level is a list",
			changes: []change{{file: hooksFile, to: "- repos: []\n"}},
			want:    ".pre-commit-config.yaml: its top level is not a mapping\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			workflows := writeRepository(t, withChanges(t, tt.changes))

			args := append([]string{"-workflows", workflows}, tt.args...)

			exit, stdout, _ := runCicheck(t, args...)

			if exit != exitDidNotRun || !strings.Contains(stdout, tt.want) ||
				!strings.HasSuffix(stdout, "cicheck: DID NOT RUN\n") {
				t.Errorf("exit = %d, want %d, %q and the verdict; stdout:\n%s", exit, exitDidNotRun,
					tt.want, stdout)
			}
		})
	}
}

// TestCheckUntrackedFiles checks that the rules about committed files and modules read the files
// git tracks, not the working tree: files that are not committed, such as those of another
// worktree, pass.
func TestCheckUntrackedFiles(t *testing.T) {
	t.Parallel()
	workflows := writeRepository(t, validFiles())
	writeFiles(t, filepath.Dir(filepath.Dir(workflows)), map[string]string{
		"trivy.yaml":                            "severity: [CRITICAL]\n",
		".github/scripts/slack-previews/a.json": "{}\n",
		"consumer/go.mod":                       "module example.com/consumer\n",
	})

	exit, stdout, _ := runCicheck(t, "-workflows", workflows)

	if exit != exitPassed || !strings.Contains(stdout, "checked 2 Go modules") {
		t.Errorf("exit = %d, stdout:\n%s\nwant exit 0 with 2 Go modules checked", exit, stdout)
	}
}

func TestCheckOutsideGitRepository(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, validFiles())
	// git must not find a repository above root.
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(root))

	exit, stdout, _ := runCicheck(t, "-workflows", filepath.Join(root, ".github", "workflows"))

	if exit != exitDidNotRun || !strings.HasPrefix(stdout,
		"cicheck: DID NOT RUN: listing the committed files: git ls-files -z:") ||
		!strings.Contains(stdout, "not a git repository") ||
		!strings.HasSuffix(stdout, "cicheck: DID NOT RUN\n") {
		t.Errorf("exit = %d, stdout:\n%s\nwant exit 2 because git cannot list the files", exit,
			stdout)
	}
}

func TestPrintPins(t *testing.T) {
	t.Parallel()
	workflows := writeRepository(t, withChanges(t, []change{{file: otherYML, to: thirdParty}}))

	exit, stdout, _ := runCicheck(t, "-workflows", workflows, "-print-pins")

	want := "action actions/checkout v7.0.1 " + checkoutSHA + " .github/workflows/ci.yml:34\n" +
		"action actions/setup-go v7.0.0 " + setupGoSHA + " .github/workflows/ci.yml:37\n" +
		"action actions/setup-go v7.0.0 " + setupGoSHA + " .github/workflows/ci.yml:54\n" +
		"action octo/repo/.github/workflows/w.yml v1.0.0 " + checkoutSHA +
		" .github/workflows/other.yml:4\n" +
		"action octo/tools/setup v2.0.0 " + setupGoSHA + " .github/workflows/other.yml:10\n" +
		"action octo/b v1.1.0 " + setupGoSHA + " .github/workflows/other.yml:11\n" +
		"action octo/a (no version comment) " + checkoutSHA + " .github/workflows/other.yml:12\n" +
		"binary fake-tool 1.2.3 tools/binaries.lock:2\n"
	if exit != exitPassed || stdout != want {
		t.Errorf("exit = %d, stdout:\n%s\nwant exit 0, stdout:\n%s", exit, stdout, want)
	}
}

func TestPrintAllowedActions(t *testing.T) {
	t.Parallel()
	// The valid repository, with a workflow that uses third-party actions, is a git repository
	// with one commit on main. A branch v1 adds a workflow with a third-party action, used
	// twice, and a GitHub-owned one; a branch empty removes every workflow.
	const scan = "on: push\njobs:\n  scan:\n    runs-on: ubuntu-24.04\n    steps:\n" +
		"      - uses: octo/scan@" + checkoutSHA + "  # v1.0.0\n" +
		"      - uses: octo/scan@" + setupGoSHA + "  # v1.1.0\n" +
		"      - uses: github/codeql-action/init@" + setupGoSHA + "  # v4.0.0\n"
	workflows := writeRepository(t, withChanges(t, []change{{file: otherYML, to: thirdParty}}))
	root := filepath.Dir(filepath.Dir(workflows))
	gitIn(t, root, "commit", "--quiet", "-m", "valid")
	gitIn(t, root, "checkout", "--quiet", "-b", "v1")
	writeFiles(t, workflows, map[string]string{"scan.yaml": scan})
	gitIn(t, root, "add", "--all")
	gitIn(t, root, "commit", "--quiet", "-m", "scan")
	gitIn(t, root, "checkout", "--quiet", "-b", "empty", "main")
	gitIn(t, root, "rm", "--quiet", ciYML, otherYML)
	gitIn(t, root, "commit", "--quiet", "-m", "no workflows")
	gitIn(t, root, "checkout", "--quiet", "main")
	// allowed is the request body that allows the actions and workflows patterns.
	allowed := func(patterns ...string) string {
		return "{\n  \"github_owned_allowed\": true,\n  \"verified_allowed\": false,\n" +
			"  \"patterns_allowed\": [\n    \"" + strings.Join(patterns, "\",\n    \"") +
			"\"\n  ]\n}\n"
	}

	tests := []struct {
		name string
		// args are the arguments after -print-allowed-actions, and want is a part of stdout.
		args     []string
		wantExit int
		want     string
	}{
		{
			name: "the working tree", wantExit: exitPassed,
			want: allowed("octo/a@*", "octo/b@*", "octo/repo/.github/workflows/w.yml@*",
				"octo/tools/setup@*"),
		},
		{
			name: "the working tree and a branch", args: []string{"-include-ref", "v1"},
			wantExit: exitPassed,
			want: allowed("octo/a@*", "octo/b@*", "octo/repo/.github/workflows/w.yml@*",
				"octo/scan@*", "octo/tools/setup@*"),
		},
		{
			name: "a ref that does not exist", args: []string{"-include-ref", "v9"},
			wantExit: exitDidNotRun, want: "cicheck: DID NOT RUN: git ls-tree",
		},
		{
			name: "a ref without workflows", args: []string{"-include-ref", "empty"},
			wantExit: exitDidNotRun,
			want: "cicheck: DID NOT RUN: empty holds no .yml or .yaml workflow in " +
				".github/workflows\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			args := append([]string{"-workflows", workflows, "-print-allowed-actions"}, tt.args...)

			exit, stdout, _ := runCicheck(t, args...)

			if exit != tt.wantExit || !strings.HasPrefix(stdout, tt.want) {
				t.Errorf("exit = %d, stdout:\n%s\nwant exit %d, stdout:\n%s", exit, stdout,
					tt.wantExit, tt.want)
			}
		})
	}
}

// TestRepository checks this repository's workflows and scripts, as the prek job in CI does.
func TestRepository(t *testing.T) {
	workflows := filepath.Join("..", "..", "..", ".github", "workflows")

	exit, stdout, _ := runCicheck(t, "-workflows", workflows)

	if exit != exitPassed {
		t.Errorf("exit = %d, want %d; stdout:\n%s", exit, exitPassed, stdout)
	}
}

// TestRepositoryMutationCheckName checks that the one job that calls mutation-range.sh passes
// it the job's id, ${{ github.job }}, as the name of the check run to look for. The job has no
// name:, so GitHub names its check run by that id, and it is in PULL_REQUEST_JOBS, because the
// script reads the commits of a pull request. A renamed job would otherwise start every range
// at the merge base without a word.
func TestRepositoryMutationCheckName(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	workflows, err := readWorkflows(filepath.Join(root, ".github", "workflows"), root)
	if err != nil {
		t.Fatal(err)
	}
	var callers []string
	for _, w := range workflows {
		jobs := pairs(field(w.doc, "jobs"))
		for _, job := range jobs {
			for _, step := range items(field(job.value, "steps")) {
				run, _ := scalar(field(step, "run"))
				if !strings.Contains(run, "mutation-range.sh") {
					continue
				}
				callers = append(callers, w.path+" "+job.key)
				if field(job.value, "name") != nil {
					t.Errorf("%s: job %s has a name:, so its check run is not named %s, the "+
						"name it passes mutation-range.sh", w.path, job.key, job.key)
				}
				if !slices.ContainsFunc(pairs(field(step, "env")), func(p pair) bool {
					value, _ := scalar(p.value)
					return value == "${{ github.job }}"
				}) {
					t.Errorf("%s: the step of job %s that calls mutation-range.sh has no env: "+
						"value ${{ github.job }} to pass as the check name", w.path, job.key)
				}
				if !slices.Contains(pullRequestJobs(jobs), job.key) {
					t.Errorf("%s: job %s calls mutation-range.sh but is not in PULL_REQUEST_JOBS",
						w.path, job.key)
				}
			}
		}
	}
	if len(callers) != 1 {
		t.Errorf("jobs that call mutation-range.sh: %q; want exactly one", callers)
	}
}

// pullRequestJobs returns the jobs that PULL_REQUEST_JOBS names in the env of a step of the ci
// job.
func pullRequestJobs(jobs []pair) []string {
	for _, job := range jobs {
		if job.key != ciJob {
			continue
		}
		for _, step := range items(field(job.value, "steps")) {
			if value, ok := scalar(field(field(step, "env"), "PULL_REQUEST_JOBS")); ok {
				return strings.Fields(value)
			}
		}
	}
	return nil
}
