// Command cicheck checks the GitHub Actions workflows in .github/workflows and the scripts in
// .github/scripts against the rules this repository's CI depends on, beyond what actionlint and
// zizmor check, and that Dependabot and the git hooks cover every Go module.
//
// Usage:
//
//	cicheck [-workflows dir]
//	cicheck [-workflows dir] -print-pins
//	cicheck [-workflows dir] -print-allowed-actions [-include-ref ref]...
//
// -workflows names the workflows directory, .github/workflows by default; the repository root is
// the directory two levels above it, and the other paths below are relative to that root.
//
// Without a -print flag, cicheck checks these rules and prints each problem with its file and
// line:
//
//   - One workflow has a job with the id ci and the name CI, a check the ruleset requires. Its
//     if: is always(), its needs lists every other job of that workflow but the jobs that need
//     CI, and a step's env sets EXPECTED_JOBS to the number of jobs it needs. PULL_REQUEST_JOBS,
//     E2E_JOBS and ADVISORY_JOBS name only jobs CI needs, as does SCHEDULED_JOBS, whose entries
//     are job:mode. PULL_REQUEST_CHECKS has one entry, job:check, for each job in SCHEDULED_JOBS
//     and E2E_JOBS, which no pull request of this workflow runs, and for no other job: check is
//     a job that pull requests run, which checks the same, does a dry run of it or runs its
//     tests, so that a change that breaks the job shows before the merge.
//   - The jobs in FIRST_STAGE_JOBS, at least one, check formatting and linting before any other
//     job starts. Each has the if: (!inputs.mode && (github.event_name == 'pull_request' ||
//     github.event_name == 'push')) || inputs.mode == 'pr' || inputs.mode == 'release' ||
//     inputs.mode == 'e2e', so it runs in every run in which a job waits for it, needs no job,
//     and is not in ADVISORY_JOBS. Every other job that CI needs has each of them in its needs,
//     but two kinds. A job in SCHEDULED_JOBS needs none of them: its mode does not run them, and
//     GitHub skips a job when a job it needs was skipped. A job that posts to Slack with a
//     script posts whatever came before. As the rules below fix the if: of each job that waits,
//     none has a status function, such as !cancelled(), with which GitHub would run it after a
//     first stage that failed or was cancelled.
//   - A job that needs CI runs after it, to post when CI did not pass on a push, the run
//     cancelled included: its if: is always() && !inputs.mode && github.event_name == 'push' &&
//     needs.ci.result != 'success', and CI does not need it.
//   - A job in E2E_JOBS, an end-to-end job, has the if: (!inputs.mode && github.event_name ==
//     'push') || inputs.mode == 'e2e' || inputs.mode == 'release', which no pull request of the
//     CI workflow matches. Its env: sets LEG to its leg, one of pinned, latest and cloudpdp,
//     and no other end-to-end job sets the same leg, as e2e-env.sh names the job's
//     scratch environment by it; e2e, the job with the pinned PDP, sets pinned. A command line of
//     a step of it runs go test on ./e2e and passes, in its last -e2e.leg, "$LEG", ${LEG} or the
//     leg itself, and that step's PERMIT_PDP_URL, its own, its job's or its workflow's, is the
//     URL of the leg's PDP: on the leg cloudpdp, the cloud PDP's, the origin of the url of the
//     pdp-cloud entry of tools/specs/lock.json, and on any other leg http://127.0.0.1:7766, the
//     PDP container's. A command line of a step of it starts with checkgotest and passes
//     -require-file with the list of required tests of its leg: tools/e2e/required-cloudpdp.txt
//     for the leg cloudpdp and tools/e2e/required.txt for any other. When a step runs
//     .github/scripts/e2e-env.sh create, the job's last step runs the delete command of
//     scratchenvs, built from tools/cmd/scratchenvs, and passes, in its last -leg, "$LEG", ${LEG}
//     or the leg; each step that runs it has the if: always(), continue-on-error: true and a
//     timeout-minutes of at least 4, a whole number. ADVISORY_JOBS does not name e2e, and names
//     each job of the legs latest and cloudpdp, whose PDP is not the pinned one: the candidate
//     release that the pin moves to next, and the cloud PDP. Each step that runs
//     .github/scripts/pdp-up.sh up has a
//     PDP_IMAGE, its own, its job's or its workflow's, that is <image>:<tag>@sha256:<64 hex
//     digits> with a tag other than latest, a release by its tag pinned by digest, once each
//     ${{ env.NAME }} in it is replaced with the job's or the workflow's value. A job of the leg
//     cloudpdp runs no pdp-up.sh up, and uploads no artifact, so that its request record stays
//     out of the API coverage: its one request to POST /allowed_url gets a 404 from a PDP that
//     does not serve that route. When a job runs pdp-up.sh up, a step after the first such step
//     runs specsnap -check-pdp with the if: !cancelled() && steps.<id>.outcome == 'success',
//     where <id> is the id: of the step that starts the PDP, so the PDP's spec is checked
//     whatever the tests did.
//     On a leg other than latest, that command passes -image and has no shell operator, such as
//     ||, so that a difference from the snapshot fails the job. The leg latest may report a
//     difference and pass, as the snapshot is of the pinned image.
//   - A job or a step whose if: contains always() runs after a cancelled run too, so only these
//     may use it: the CI job, a job that needs CI, a job that posts to Slack with a script and
//     each of its steps, and a step that runs a cleanup command of cleanupCalls, a named list
//     beside the rule.
//   - A step of inJobPosts, a named list beside cleanupCalls, posts from inside the job that did
//     the work, as what it posts must not leave that job: where a secret is. A job whose Slack
//     steps are all such steps is not a job that posts to Slack, for the rules below: it does
//     not run under always() and has no "Post that the run failed" step, so a cancelled scan
//     stops at once. Instead each such step runs one Slack script, which exists, without
//     continue-on-error on it or its job; its if: is exactly ${{ failure() }}, so it runs when a
//     step before it failed and not after a cancel; its id is locations, and its job has an
//     output whose value is ${{ steps.locations.outcome }}; a job that posts to Slack with a
//     script needs its job, and reports a post that did not succeed; and its job runs no other
//     Slack script. An entry of inJobPosts that names a job of a workflow but no step of it that
//     runs a Slack script fails.
//   - Every Slack post is a script of .github/scripts that exists, run as
//     node .github/scripts/<name>-slack.ts, and no step uses slackapi/slack-github-action.
//     Neither such a step nor its job has continue-on-error, which would turn a post that Slack
//     refused into a pass. A job that runs one, a job that posts to Slack, runs it in one step,
//     with the id post; each of its steps has an if: that starts with always(), as
//     ${{ always() }} or ${{ always() && <condition> }} write it; when it needs other jobs, its
//     own if: starts with always(); and its last step is "Post that the run failed", with the
//     if: ${{ always() && steps.post.outcome != 'success' }}, no continue-on-error, no uses:
//     and no .github/ in its run:, whose bash is the same in every job that posts, and whose env
//     sets SECRET_NAME to one of the organization's two Slack webhooks and WEBHOOK, as the post
//     sets the variable of that name, to ${{ secrets.<SECRET_NAME> }}.
//   - Only a job that E2E_JOBS of the CI workflow names, an end-to-end job, and the job sweep of
//     scratch-env-sweep.yml read the organization secret
//     PERMITIO_SDK_CI_PROJECT_API_KEY, the project-level API key of the CI project, and only in
//     the env: of a step, so that only the steps that call the Permit API get it; such a job
//     reads no other secret: an organization secret reaches every job of the repository. The
//     only Slack and webhook secrets that a workflow reads are the organization's
//     PERMITIO_RND_SLACK_WEBHOOK_URL and PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL. No workflow
//     reads a setting of retiredSettings, as a secret or a variable. A workflow's top-level env
//     and on: read none of these and not the key, as every job of the workflow would see them.
//     GitHub matches the names of secrets and variables in any case, so these rules do too.
//   - A job that calls a workflow passes no secrets: inherit. A call of the CI workflow passes
//     only PERMITIO_SDK_CI_PROJECT_API_KEY: ${{ secrets.PERMITIO_SDK_CI_PROJECT_API_KEY }}, in the
//     modes e2e and release, which run the end-to-end jobs, and not in another mode: a called
//     workflow gets only the secrets that its caller passes. A call of another workflow does not
//     pass the key.
//   - A workflow other than the CI one runs on pull_request only when pullRequestLanes lists
//     it, as it is outside the check CI: e2e-pr.yml, the pull request lane of the end-to-end
//     tests. Once the CI workflow has end-to-end jobs, that lane has a job with the id e2e,
//     which a name: does not change: the ruleset requires the check e2e / CI, which GitHub
//     names after that job and the CI job that it calls. Each of the lane's jobs that calls a
//     workflow, runs in an environment or reads a secret has the if:
//     github.event.pull_request.head.repo.full_name == github.repository && github.actor !=
//     'dependabot[bot]', as GitHub gives a pull request from a fork, or a run that Dependabot
//     triggered, no secrets; and each that calls a workflow passes it mode: e2e.
//   - A job that calls a workflow of this repository, uses: ./.github/workflows/<file>, grants
//     every permission that a job of that workflow asks for, with its own permissions: or its
//     workflow's: GitHub refuses to start the call otherwise, whatever the called job's if:.
//   - A job in SCHEDULED_JOBS runs on exactly one cron and one mode: its if: is
//     (!inputs.mode && github.event.schedule == '<cron>') || inputs.mode == '<mode>', where the
//     workflow's env declares <cron> as <MODE>_CRON. A called run sees its caller's schedule;
//     !inputs.mode keeps the cron from selecting the job in a run that has a mode.
//   - Every other job of that workflow but CI and the first stage, those outside SCHEDULED_JOBS
//     and E2E_JOBS, has the if: of the pull request checks, exactly as
//     ci.yml writes it: (!inputs.mode && (github.event_name == 'pull_request' ||
//     github.event_name == 'push')) || inputs.mode == 'pr' || inputs.mode == 'release'. A job in
//     PULL_REQUEST_JOBS has !inputs.mode && github.event_name == 'pull_request' instead.
//   - A job of that workflow that posts to Slack with a script the result of the jobs it needs,
//     other than CI, has the if: always() && (<if>), where <if> is the if: of each job it needs:
//     it posts in the runs that select those jobs, a cancelled run included. The rules above for
//     the list that the job is in check <if>.
//   - The crons in on.schedule are exactly the values of the workflow env's <MODE>_CRON
//     variables, each declared once.
//   - .github/workflows/scratch-env-sweep.yml, when it exists, runs on a schedule and on
//     workflow_dispatch only, with one input, delete, a boolean that defaults to false. One
//     command line of it runs scratchenvs sweep, in its job sweep, with -older-than-hours of at
//     least 6 and -delete="$DELETE" as its only -delete, in a step whose env sets DELETE to
//     ${{ vars.SCRATCH_ENV_SWEEP == 'delete' && (github.event_name == 'schedule' ||
//     (github.event_name == 'workflow_dispatch' && inputs.delete)) }} and SCRATCH_ENV_SWEEP to
//     ${{ vars.SCRATCH_ENV_SWEEP }}: the sweep deletes only when an admin set that repository
//     variable to delete, and lists otherwise. One job of it posts to Slack with a script: the
//     sweep's result, so it needs sweep alone and has the if: always() &&
//     (github.event_name == 'workflow_dispatch' || (github.event_name == 'schedule' &&
//     (needs.sweep.result != 'success' || needs.sweep.outputs.found != '0'))), with or without
//     ${{ }} and over any lines: it posts after every manual run and after a scheduled run that
//     found a leftover or did not pass, a cancelled run included, and a clean scheduled run posts
//     nothing.
//   - pull_request has no branches, branches-ignore, paths or paths-ignore filter, so every pull
//     request runs CI, and no workflow runs on pull_request_target.
//   - Every uses: outside this repository is pinned to a 40-character commit SHA with a comment
//     that names its version, such as # v7.0.1.
//   - Every actions/checkout step sets persist-credentials: false.
//   - Every actions/setup-go step sets cache: false, and its Go version is an exact patch
//     release such as 1.27.1: a go-version-file that names a go.mod, a literal, or a reference
//     to the workflow env, ${{ env.NAME }} or ${{ env[matrix.KEY] }}, whose values are all
//     exact. check-latest is not set, or is false.
//   - Every job that runs steps runs on ubuntu-24.04 and has a timeout-minutes.
//   - No run: contains ${{; values reach a script through env: only.
//   - Every run: stops workflow commands before it runs anything, as described below, or only
//     calls scripts in .github/scripts that print a ::stop-commands:: line whose token is a
//     variable, so tool output cannot issue workflow commands. The one exception is the last
//     step of a job that posts to Slack, "Post that the run failed", which prints only its own
//     notices and errors, and no tool output.
//   - A run: that stops workflow commands has at most 8 command lines after its three stop
//     lines; longer logic moves into a script of .github/scripts with a test.
//   - Every multi-line GITHUB_OUTPUT or GITHUB_ENV value, written as name<<delimiter in a run:
//     or a script, takes its delimiter from a variable, so it can be random.
//   - Every concurrency group starts with a literal prefix, and no workflow's prefix starts
//     another workflow's prefix, so a called workflow and its caller never share a group.
//   - No shell script in .github/scripts, a *.sh file, hard-codes a version such as 1.2.3
//     outside a comment line; scripts read versions from tools/binaries.lock. The package.json
//     and lock of the Slack scripts pin exact versions.
//   - No file under .github holds a string shaped like a gitleaks fingerprint,
//     <commit>:<path>:<rule>:<line>.
//   - No committed file, one that git ls-files lists, is named trivy.yaml, .trivyignore or
//     .trivyignore.yaml anywhere in the repository: .github/scripts/trivy.sh gives Trivy every
//     setting on its command line, and such a file could weaken a scan that reads it. Files git
//     does not track, such as those of another worktree, are not checked.
//   - No committed file is in a directory named slack-previews: slack-format.test.ts checks
//     the Slack messages as it renders them, and a person writes the previews there to look
//     at them.
//   - Every Go module, a directory with a go.mod that git tracks outside testdata directories
//     and zipMarkerDirs, has a gomod entry in .github/dependabot.yml whose directory, or one of
//     whose directories, is / followed by the module's directory, such as /tools, and that has
//     no target-branch, so it updates master. It also has a hook in .pre-commit-config.yaml whose
//     entry is go mod tidy -diff for the root, or go -C <dir> mod tidy -diff. Every such gomod
//     entry names a module.
//   - A directory of zipMarkerDirs, .github, has a go.mod that names no Go module: it only
//     keeps the directory out of the SDK's module zip. The go.mod holds the module line alone,
//     no committed Go file is under the directory, and no gomod entry of
//     .github/dependabot.yml names it. zipMarkerDirs is a named list beside the rule.
//   - Every entry of .github/dependabot.yml has a cooldown.default-days of at least 7, and every
//     gomod entry a cooldown.semver-major-days of at least 14; a semver-minor-days or
//     semver-patch-days that is set is at least 7, a semver-major-days at least 14, and no
//     cooldown has an include or exclude list. So Dependabot proposes a release only once it is
//     that many days old.
//
// A run: stops workflow commands when its first three command lines, after any blank and
// comment lines, are these, with one variable name in all three:
//
//	token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
//	echo "::stop-commands::$token"
//	trap 'echo "::$token::"' EXIT
//
// A command line calls a script when it is the path of a script in .github/scripts followed by
// plain or quoted arguments only: a &, |, ;, <, >, backtick or $( after the path makes it an
// ordinary command, so the run: must stop workflow commands itself.
//
// -print-pins prints every uses: outside this repository with its commit SHA and version, and
// every entry of tools/binaries.lock with its version. -print-allowed-actions prints the body of
// GitHub's "set allowed actions" API request: GitHub-owned actions, and a pattern for every other
// action or reusable workflow the workflows use, in the forms GitHub's allow list takes:
// owner/repo@* for an action at the root of its repository, owner/repo/path@* for an action in a
// subdirectory, and owner/repo/.github/workflows/<file>@* for a reusable workflow. -include-ref
// adds the workflows that a git ref holds, such as origin/release/v1, and can be repeated.
//
// Exit codes:
//
//	0  every rule holds, or the -print output was written
//	1  a rule does not hold
//	2  cicheck did not run: the command line is wrong, the workflows directory holds no
//	   workflow or no job, a file cannot be read or parsed, such as .github/dependabot.yml,
//	   .pre-commit-config.yaml or tools/specs/lock.json, the pdp-cloud entry of that lock has no
//	   absolute url, git cannot read a ref or list the committed files, or git tracks no go.mod
//	   at the repository root
//
// The last line cicheck prints when it checks is its verdict: PASS, FAIL or DID NOT RUN. Build it
// before use, because go run reports every non-zero exit as 1:
//
//	go -C tools build -o ../bin/cicheck ./cmd/cicheck
//	bin/cicheck
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	exitPassed    = 0
	exitFailed    = 1
	exitDidNotRun = 2
)

const (
	// ciJob is the id of the aggregate job, and ciName its name: a check the ruleset requires.
	ciJob  = "ci"
	ciName = "CI"
	// runner is the runner image every job that runs steps uses.
	runner = "ubuntu-24.04"
	// lockFile is the lock of the release binaries that scripts download.
	lockFile = "tools/binaries.lock"
	// gateIf is the if: of the pull request checks, the jobs of the CI workflow outside
	// FIRST_STAGE_JOBS, SCHEDULED_JOBS, PULL_REQUEST_JOBS and E2E_JOBS: they run on pull_request
	// and push, and in the modes pr and release.
	gateIf = "(!inputs.mode && (github.event_name == 'pull_request' || " +
		"github.event_name == 'push')) || inputs.mode == 'pr' || inputs.mode == 'release'"
	// firstStageIf is the if: of a job in FIRST_STAGE_JOBS, which the pull request checks and
	// the end-to-end jobs wait for: it runs in every run that selects one of them.
	firstStageIf = gateIf + " || inputs.mode == 'e2e'"
	// pullRequestIf is the if: of a job in PULL_REQUEST_JOBS, which runs on pull_request only.
	pullRequestIf = "!inputs.mode && github.event_name == 'pull_request'"
	// afterCIIf is the if: of a job that needs CI: it runs when CI did not pass on a push, the
	// run cancelled included. The result of each scheduled job is posted, and release.yml posts
	// the release's.
	afterCIIf = "always() && !inputs.mode && github.event_name == 'push' && " +
		"needs.ci.result != 'success'"
	// e2eIf is the if: of a job in E2E_JOBS, an end-to-end job: it runs on a push, in the mode
	// e2e and in a release, and never on a pull request of the CI workflow.
	e2eIf = "(!inputs.mode && github.event_name == 'push') || inputs.mode == 'e2e' || " +
		"inputs.mode == 'release'"
	// e2eKey is the name of the organization secret that the end-to-end jobs read, the
	// project-level API key of the CI project.
	e2eKey = "PERMITIO_SDK_CI_PROJECT_API_KEY"
	// laneYAML is the pull request lane of the end-to-end tests, and laneJob its job that calls
	// the CI workflow. GitHub names the check of the CI job of that call laneCheck, which the
	// ruleset requires too.
	laneYAML  = ".github/workflows/e2e-pr.yml"
	laneJob   = "e2e"
	laneCheck = laneJob + " / " + ciName
	// sweepYAML is the workflow that sweeps up the scratch environments that CI left behind,
	// and sweepJob its job, the one job beside the end-to-end jobs that reads e2eKey.
	sweepYAML = ".github/workflows/scratch-env-sweep.yml"
	sweepJob  = "sweep"
	// sweepDelete is the DELETE of the step that runs scratchenvs sweep, which it passes to
	// -delete: true only when the repository variable SCRATCH_ENV_SWEEP is delete, on the
	// schedule or on a manual run with the input delete ticked. sweepVariable is that step's
	// SCRATCH_ENV_SWEEP, which scratchenvs checks too.
	sweepDelete = "${{ vars.SCRATCH_ENV_SWEEP == 'delete' && (github.event_name == 'schedule' " +
		"|| (github.event_name == 'workflow_dispatch' && inputs.delete)) }}"
	sweepVariable = "${{ vars.SCRATCH_ENV_SWEEP }}"
	// sweepNotifyIf is the if: of the job of sweepYAML that posts the result of sweepJob to
	// Slack: whatever that result, after every manual run and after a scheduled run that found a
	// leftover or did not pass, so that a clean scheduled run posts nothing.
	sweepNotifyIf = "always() && (github.event_name == 'workflow_dispatch' || " +
		"(github.event_name == 'schedule' && (needs.sweep.result != 'success' || " +
		"needs.sweep.outputs.found != '0')))"
	// minSweepHours is the least age of an environment that the sweep picks: past the longest
	// job that creates one, and GitHub's limit of 6 hours on a job.
	minSweepHours = 6
	// sameRepoIf is the if: of a job of a pull request lane that reads secrets: it runs only for
	// a pull request from a branch of this repository, in a run that Dependabot did not trigger,
	// as GitHub gives the others no secrets.
	sameRepoIf = "github.event.pull_request.head.repo.full_name == github.repository && " +
		"github.actor != 'dependabot[bot]'"
	// pinnedE2EJob is the end-to-end job with the pinned PDP, which a push to master and a
	// release require.
	pinnedE2EJob = "e2e"
	// containerRequiredTests lists the tests that every run of the end-to-end scenarios against
	// the PDP container must pass, and cloudRequiredTests those of a run of the leg cloudPDPLeg.
	containerRequiredTests = "tools/e2e/required.txt"
	cloudRequiredTests     = "tools/e2e/required-cloudpdp.txt"
	// pinnedLeg is the leg of pinnedE2EJob, cloudPDPLeg the leg of the end-to-end jobs whose
	// clients call the cloud PDP, and latestLeg the one that starts the candidate release of the
	// PDP container, which the pin moves to next.
	pinnedLeg   = "pinned"
	cloudPDPLeg = "cloudpdp"
	latestLeg   = "latest"
	// containerPDPURL is the URL of the PDP container that .github/scripts/pdp-up.sh starts,
	// which the clients of every leg but cloudPDPLeg call.
	containerPDPURL = "http://127.0.0.1:7766"
	// specLockFile is the lock of the spec snapshots, whose pdp-cloud entry has the url of the
	// cloud PDP's spec.
	specLockFile = "tools/specs/lock.json"
	// slackAction is the action that posts to Slack, which no workflow uses: a Slack script of
	// .github/scripts words and posts every message, and fails its job when Slack refuses it.
	slackAction = "slackapi/slack-github-action@"
	// runFailedName is the name of the last step of a job that posts to Slack, which posts that
	// the run failed when the script's post did not succeed, and runFailedIf its if:.
	runFailedName = "Post that the run failed"
	runFailedIf   = "${{ always() && steps.post.outcome != 'success' }}"
	// inJobPostIf is the if: of a step of inJobPosts, inJobPostID its id, and inJobPostOutput
	// the value of the job output that gives how it ended to the job that posts the result.
	inJobPostIf     = "${{ failure() }}"
	inJobPostID     = "locations"
	inJobPostOutput = "${{ steps.locations.outcome }}"
	// stopLines lists, for messages, the three lines that start a run: that stops workflow
	// commands.
	stopLines = `token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n'), ` +
		`echo "::stop-commands::$token" and trap 'echo "::$token::"' EXIT`
)

var (
	// pinnedUses matches an action or reusable workflow pinned to a full commit SHA.
	pinnedUses = regexp.MustCompile(
		`^([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+(?:/[^@\s]+)?)@([0-9a-f]{40})$`)
	// versionComment matches the comment that names a pinned action's version.
	versionComment = regexp.MustCompile(`^#\s*(v[0-9]+\.[0-9]+\.[0-9]+)$`)
	// exactGo matches an exact Go patch release.
	exactGo = regexp.MustCompile(`^1\.[0-9]+\.[0-9]+$`)
	// envRef and envMatrixRef match a go-version that reads the workflow env.
	envRef       = regexp.MustCompile(`^\$\{\{\s*env\.([A-Za-z_][A-Za-z0-9_]*)\s*\}\}$`)
	envMatrixRef = regexp.MustCompile(
		`^\$\{\{\s*env\[\s*matrix\.([A-Za-z_][A-Za-z0-9_-]*)\s*\]\s*\}\}$`)
	// stopCommands matches a stop-commands line whose token is a variable.
	stopCommands = regexp.MustCompile(`::stop-commands::\$\{?[A-Za-z_]`)
	// stopToken matches the first of the three lines that stop workflow commands, and captures
	// the name of the variable that holds the random token.
	stopToken = regexp.MustCompile(
		`^([A-Za-z_][A-Za-z0-9_]*)=\$\(od -An -N16 -tx1 /dev/urandom \| tr -d ' \\n'\)$`)
	// scriptCall matches a command line that runs a script in .github/scripts, and captures the
	// script's name and what follows it.
	scriptCall = regexp.MustCompile(`^\.github/scripts/([A-Za-z0-9._-]+)(\s.*)?$`)
	// shellOperator matches what makes the rest of a command line more than arguments: a control
	// operator or pipe, a redirection or a command substitution.
	shellOperator = regexp.MustCompile("[&|;<>`]|\\$\\(")
	// heredoc matches the name<<delimiter line of a multi-line GITHUB_OUTPUT or GITHUB_ENV value,
	// and captures the name and the delimiter without quotes.
	heredoc = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_-]*)<<['"]?([^<\s'"]+)`)
	// fingerprint matches a gitleaks fingerprint: <commit>:<path>:<rule>:<line>.
	fingerprint = regexp.MustCompile(`[0-9a-f]{40}:[^\s:]+:[^\s:]+:[0-9]+`)
	// hardVersion matches a version such as 1.2.3 or v1.2.3, but not an IPv4 address.
	hardVersion = regexp.MustCompile(`(?:^|[^0-9.])(v?[0-9]+\.[0-9]+\.[0-9]+)(?:[^0-9.]|$)`)
	// cronName matches the name of a workflow env variable that declares a cron.
	cronName = regexp.MustCompile(`^([A-Z][A-Z0-9]*)_CRON$`)
	// scheduledIf matches the if: of a job in SCHEDULED_JOBS, and captures its cron and mode.
	scheduledIf = regexp.MustCompile(`^\(!inputs\.mode\s*&&\s*github\.event\.schedule\s*==\s*` +
		`'([^']*)'\)\s*\|\|\s*inputs\.mode\s*==\s*'([^']*)'$`)
	// refersToSchedule matches an if: that depends on the schedule.
	refersToSchedule = regexp.MustCompile(
		`github\.event\.schedule|github\.event_name\s*==\s*'schedule'`)
	// settingRef matches a read of a secret or a variable, secrets.NAME or secrets['NAME'], in
	// any case, and captures the context and the name.
	settingRef = regexp.MustCompile(`(?i)\b(secrets|vars)\s*(?:\.\s*([A-Za-z_][A-Za-z0-9_]*)|` +
		`\[\s*'([^']*)'\s*\])`)
	// requiredTestsCall matches a command line that runs checkgotest with a list of the tests
	// that a run must pass, and captures the list's path.
	requiredTestsCall = regexp.MustCompile(`^"?[^\s"]*checkgotest"?\s(?:[^&|;]*\s)?` +
		`-require-file[\s=]"?([^\s"]+)"?(?:\s|$)`)
	// e2eTestCall matches a command line that runs go test on the end-to-end scenarios,
	// tools/e2e.
	e2eTestCall = regexp.MustCompile(`^"?(?:[^\s"]*/)?go"?\s(?:[^&|;]*\s)?test\s` +
		`(?:[^&|;]*\s)?\S*/e2e(?:\s|$)`)
	// legFlag matches an -e2e.leg flag and its value, and captures the value in double quotes
	// or, without them, up to the next space.
	legFlag = regexp.MustCompile(`(?:^|\s)--?e2e\.leg(?:=|\s+)(?:"([^"]*)"|(\S*))`)
	// scratchenvsDeleteCall matches a command line that runs the delete command of scratchenvs,
	// built to a binary or run with go run, and deleteLegFlag its -leg flag and value, which it
	// captures as legFlag does.
	scratchenvsDeleteCall = regexp.MustCompile(`(?:^|[\s/])scratchenvs"?\s+delete(?:\s|$)`)
	deleteLegFlag         = regexp.MustCompile(`(?:^|\s)--?leg(?:=|\s+)(?:"([^"]*)"|(\S*))`)
	// scratchenvsSweepCall matches a command line that runs the sweep command of scratchenvs, and
	// sweepHoursFlag its -older-than-hours flag and value, which it captures as legFlag does.
	scratchenvsSweepCall = regexp.MustCompile(`(?:^|[\s/])scratchenvs"?\s+sweep(?:\s|$)`)
	sweepHoursFlag       = regexp.MustCompile(
		`(?:^|\s)--?older-than-hours(?:=|\s+)(?:"([^"]*)"|(\S*))`)
	// pinnedImage matches an image reference with a tag, pinned by digest, as pdp-up.sh takes it,
	// and captures the tag.
	pinnedImage = regexp.MustCompile(
		`^[a-z0-9][a-z0-9._/-]*:([A-Za-z0-9._-]+)@sha256:[0-9a-f]{64}$`,
	)
	// pdpSpecCall matches a command line that runs specsnap -check-pdp, which checks that a
	// running PDP serves the spec of its snapshot, and imageFlag its -image flag, the PDP's image.
	pdpSpecCall = regexp.MustCompile(`^"?[^\s"]*specsnap"?\s(?:[^&|;]*\s)?-check-pdp[\s=]`)
	imageFlag   = regexp.MustCompile(`\s-image[\s=]`)
	// envExpression matches a read of the env context, ${{ env.NAME }}, and captures the name.
	envExpression = regexp.MustCompile(`\$\{\{\s*env\.([A-Za-z_][A-Za-z0-9_]*)\s*\}\}`)
	// slackScriptCall matches a run: that runs a Slack script of .github/scripts with node, and
	// captures the script's name.
	slackScriptCall = regexp.MustCompile(`\bnode \.github/scripts/([\w-]+-slack\.ts)\b`)
	// startsWithAlways matches the if: of a step of a job that posts to Slack: always() alone,
	// or before the step's own condition.
	startsWithAlways = regexp.MustCompile(`^\$\{\{ always\(\)(?: && .+)? \}\}$`)
	// resultIf matches the if: of a job of the CI workflow that posts to Slack the result of the
	// jobs it needs, always() && (<their if:>), and captures their if:.
	resultIf = regexp.MustCompile(`^always\(\) && \((.+)\)$`)
)

// cleanupCalls match the command lines that a step under if: always() may run: the removal of the
// PDP, and the deletion of a scratch environment by scratchenvs, which must run after a cancelled
// run too. Retarget them when a command changes.
var cleanupCalls = []func(command string) bool{
	func(command string) bool { return runsScript(command, "pdp-up.sh", "down") },
	scratchenvsDeleteCall.MatchString,
}

// workflowStep is a step of a job, by the workflow's path, the job's id and the step's name.
type workflowStep struct{ path, job, step string }

// inJobPosts are the steps that post to Slack from inside the job that did the work, because
// what they post must not leave that job: where a secret is, in a repository whose artifacts
// anyone can download. A job that only posts sends every other message.
var inJobPosts = []workflowStep{
	{
		path: ".github/workflows/ci.yml", job: "security-scan",
		step: "Post where the secrets are to Slack",
	},
}

// pullRequestLanes are the workflows that run on pull requests outside the CI workflow, so
// outside the check CI, by path, with what each is. Their jobs that read secrets run only on a
// pull request from a branch of this repository.
var pullRequestLanes = map[string]string{
	laneYAML: "the pull request lane of the end-to-end tests, whose check " + laneCheck +
		" the ruleset requires",
}

// retiredSettings are the secrets and variables that no workflow may read, by name, with why, or
// what to read instead: the v1 lane's, and those that the organization secrets replaced.
var retiredSettings = map[string]string{
	"PERMIT_API_KEY":         "only the v1 lane reads it",
	"PERMIT_ENV":             "only the v1 lane reads it",
	"PERMIT_E2E_PROJECT_KEY": "the end-to-end jobs read the organization secret " + e2eKey,
	"PERMIT_PROJECT": "the end-to-end jobs read the project from the scope of the secret " +
		e2eKey,
	"SLACK_WEBHOOK_URL":          "read the organization secret " + rndWebhook,
	"SECURITY_SLACK_WEBHOOK_URL": "read the organization secret " + securityWebhook,
}

// The organization secrets of the Slack webhooks, the only Slack and webhook secrets that a
// workflow reads: those of the R&D channel and of the security channel.
const (
	rndWebhook      = "PERMITIO_RND_SLACK_WEBHOOK_URL"
	securityWebhook = "PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL"
)

// e2eLegs are the legs of the end-to-end jobs, one job each.
var e2eLegs = []string{pinnedLeg, latestLeg, cloudPDPLeg}

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

// options is the command line.
type options struct {
	workflows           string
	printPins           bool
	printAllowedActions bool
	includeRefs         []string
}

// run parses the command line, reads the repository and checks it or prints what was asked for.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	opts, err := parseArgs(args, stderr)
	if err != nil {
		return abort(stdout, err)
	}
	root := filepath.Dir(filepath.Dir(opts.workflows))
	workflows, err := readWorkflows(opts.workflows, root)
	if err != nil {
		return abort(stdout, err)
	}
	switch {
	case opts.printPins:
		return printPins(stdout, workflows, root)
	case opts.printAllowedActions:
		for _, ref := range opts.includeRefs {
			fromRef, refErr := readWorkflowsAt(ctx, root, ref, opts.workflows)
			if refErr != nil {
				return abort(stdout, refErr)
			}
			workflows = append(workflows, fromRef...)
		}
		return printAllowedActions(stdout, workflows)
	}
	scripts, err := readScripts(filepath.Join(root, ".github", "scripts"))
	if err != nil {
		return abort(stdout, err)
	}
	files, err := readTree(root, ".github")
	if err != nil {
		return abort(stdout, err)
	}
	committed, err := listCommitted(ctx, root)
	if err != nil {
		return abort(stdout, err)
	}
	modules, err := readModuleSetup(root, committed)
	if err != nil {
		return abort(stdout, err)
	}
	cloudPDP, err := readCloudPDP(root)
	if err != nil {
		return abort(stdout, err)
	}
	return check(stdout, workflows, scripts, files, repository{
		trivyFiles: findTrivyFiles(committed), slackPreviews: findSlackPreviews(committed),
		modules: modules, cloudPDP: cloudPDP,
	})
}

// readCloudPDP returns the URL of the cloud PDP: the origin of the url of the pdp-cloud entry of
// specLockFile, under root.
func readCloudPDP(root string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(specLockFile)))
	if err != nil {
		return "", err
	}
	var lock map[string]struct {
		URL string `json:"url"`
	}
	if err = json.Unmarshal(data, &lock); err != nil {
		return "", fmt.Errorf("%s: %w", specLockFile, err)
	}
	cloud := lock["pdp-cloud"].URL
	spec, err := url.Parse(cloud)
	if err != nil || spec.Scheme == "" || spec.Host == "" {
		return "", fmt.Errorf("%s: the url of pdp-cloud, %q, is not an absolute URL such as "+
			"https://cloudpdp.api.permit.io/openapi.json; cicheck checks the PERMIT_PDP_URL of "+
			"the leg %s against its origin", specLockFile, cloud, cloudPDPLeg)
	}
	return spec.Scheme + "://" + spec.Host, nil
}

func parseArgs(args []string, stderr io.Writer) (options, error) {
	var opts options
	flags := flag.NewFlagSet("cicheck", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&opts.workflows, "workflows", filepath.Join(".github", "workflows"),
		"the workflows `directory`; the repository root is two levels above it")
	flags.BoolVar(&opts.printPins, "print-pins", false,
		"print every uses: and "+lockFile+" entry with its version, and do not check")
	flags.BoolVar(&opts.printAllowedActions, "print-allowed-actions", false,
		"print the allowed-actions API request body for the workflows, and do not check")
	flags.Func("include-ref",
		"with -print-allowed-actions, also read the workflows at this git `ref` (repeatable)",
		func(ref string) error {
			opts.includeRefs = append(opts.includeRefs, ref)
			return nil
		})
	if err := flags.Parse(args); err != nil {
		return options{}, err
	}
	switch {
	case flags.NArg() > 0:
		return options{}, fmt.Errorf("unexpected arguments %q", flags.Args())
	case opts.printPins && opts.printAllowedActions:
		return options{}, errors.New("-print-pins and -print-allowed-actions exclude each other")
	case len(opts.includeRefs) > 0 && !opts.printAllowedActions:
		return options{}, errors.New("-include-ref needs -print-allowed-actions")
	}
	return opts, nil
}

// abort prints why cicheck stopped before it checked anything, then the verdict, and returns
// exitDidNotRun.
func abort(output io.Writer, reason error) int {
	fmt.Fprintf(output, "cicheck: DID NOT RUN: %v\n", reason)
	fmt.Fprintln(output, "cicheck: DID NOT RUN")
	return exitDidNotRun
}

// workflow is a parsed workflow file.
type workflow struct {
	// path is the file's path relative to the repository root, with slashes, and with
	// "<ref>:" in front for a workflow read from a git ref.
	path string
	// doc is the top-level mapping.
	doc *yaml.Node
}

// readWorkflows reads and parses every .yml and .yaml file in dir.
func readWorkflows(dir, root string) ([]workflow, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var workflows []workflow
	for _, entry := range entries {
		if entry.IsDir() || !isYAML(entry.Name()) {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil, err
		}
		w, err := parseWorkflow(filepath.ToSlash(rel), data)
		if err != nil {
			return nil, err
		}
		workflows = append(workflows, w)
	}
	if len(workflows) == 0 {
		return nil, fmt.Errorf("%s holds no .yml or .yaml workflow", dir)
	}
	return workflows, nil
}

// readWorkflowsAt reads and parses the workflows that the git ref holds in the directory that
// dir names in the working tree.
func readWorkflowsAt(ctx context.Context, root, ref, dir string) ([]workflow, error) {
	treeDir := filepath.ToSlash(filepath.Join(filepath.Base(filepath.Dir(dir)),
		filepath.Base(dir)))
	listed, err := gitOutput(ctx, root, "ls-tree", "--name-only", ref+":"+treeDir)
	if err != nil {
		return nil, err
	}
	var workflows []workflow
	for name := range strings.SplitSeq(strings.TrimSpace(listed), "\n") {
		if !isYAML(name) {
			continue
		}
		data, err := gitOutput(ctx, root, "show", ref+":"+treeDir+"/"+name)
		if err != nil {
			return nil, err
		}
		w, err := parseWorkflow(ref+":"+treeDir+"/"+name, []byte(data))
		if err != nil {
			return nil, err
		}
		workflows = append(workflows, w)
	}
	if len(workflows) == 0 {
		return nil, fmt.Errorf("%s holds no .yml or .yaml workflow in %s", ref, treeDir)
	}
	return workflows, nil
}

// gitOutput runs git in dir and returns what it printed, or an error with what it printed on
// stderr.
func gitOutput(ctx context.Context, dir string, args ...string) (string, error) {
	//nolint:gosec // G204: git lists the files, or reads the ref -include-ref names.
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err,
			strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

func isYAML(name string) bool {
	return strings.HasSuffix(name, ".yml") || strings.HasSuffix(name, ".yaml")
}

// parseWorkflow parses a workflow file whose top level must be a mapping.
func parseWorkflow(path string, data []byte) (workflow, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return workflow{}, fmt.Errorf("%s: %w", path, err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 ||
		resolve(doc.Content[0]).Kind != yaml.MappingNode {
		return workflow{}, fmt.Errorf("%s is not a workflow: its top level is not a mapping", path)
	}
	return workflow{path: path, doc: resolve(doc.Content[0])}, nil
}

// readScripts reads every file in dir; a missing dir holds no scripts.
func readScripts(dir string) (map[string]string, error) {
	scripts := map[string]string{}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return scripts, nil
	}
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		scripts[entry.Name()] = string(data)
	}
	return scripts, nil
}

// readTree reads every regular file under dir, a slash path relative to root, keyed by its slash
// path relative to root. It reads through an os.Root, so a symbolic link cannot lead it out of
// root.
func readTree(root, dir string) (map[string]string, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	tree := r.FS()
	files := map[string]string{}
	walkErr := fs.WalkDir(tree, dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		data, err := fs.ReadFile(tree, path)
		if err != nil {
			return err
		}
		files[path] = string(data)
		return nil
	})
	if walkErr != nil {
		return nil, walkErr
	}
	return files, nil
}

// trivyFileNames are the names of the files Trivy reads its settings and ignored findings from.
var trivyFileNames = []string{"trivy.yaml", ".trivyignore", ".trivyignore.yaml"}

// listCommitted returns the slash path, relative to root, of every file git tracks. The rules
// about file names compare the names themselves, since git pathspec patterns change meaning with
// GIT_LITERAL_PATHSPECS and GIT_GLOB_PATHSPECS.
func listCommitted(ctx context.Context, root string) ([]string, error) {
	listed, err := gitOutput(ctx, root, "ls-files", "-z")
	if err != nil {
		return nil, fmt.Errorf("listing the committed files: %w", err)
	}
	return strings.Split(strings.TrimSuffix(listed, "\x00"), "\x00"), nil
}

// findTrivyFiles returns the committed files named like a Trivy settings or ignore file.
func findTrivyFiles(committed []string) []string {
	var found []string
	for _, name := range committed {
		if slices.Contains(trivyFileNames, path.Base(name)) {
			found = append(found, name)
		}
	}
	return found
}

// slackPreviewsDir is the name of the directory that slack-previews.ts writes the previews to,
// which .gitignore ignores.
const slackPreviewsDir = "slack-previews"

// findSlackPreviews returns the committed files in a directory named slackPreviewsDir.
func findSlackPreviews(committed []string) []string {
	var found []string
	for _, name := range committed {
		if slices.Contains(strings.Split(path.Dir(name), "/"), slackPreviewsDir) {
			found = append(found, name)
		}
	}
	return found
}

// resolve follows an alias to the node it names.
func resolve(n *yaml.Node) *yaml.Node {
	for n != nil && n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	return n
}

// pair is a key and its value in a mapping.
type pair struct {
	key   string
	line  int
	value *yaml.Node
}

// pairs returns the keys and values of the mapping m in order, or nothing when m is not a
// mapping.
func pairs(m *yaml.Node) []pair {
	m = resolve(m)
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	var all []pair
	for i := 0; i+1 < len(m.Content); i += 2 {
		key := m.Content[i]
		all = append(all, pair{key: key.Value, line: key.Line, value: resolve(m.Content[i+1])})
	}
	return all
}

// field returns the value of key in the mapping m, or nil.
func field(m *yaml.Node, key string) *yaml.Node {
	for _, p := range pairs(m) {
		if p.key == key {
			return p.value
		}
	}
	return nil
}

// scalar returns the value of n when it is a scalar.
func scalar(n *yaml.Node) (string, bool) {
	if n == nil || n.Kind != yaml.ScalarNode {
		return "", false
	}
	return n.Value, true
}

// items returns the items of n: those of a sequence, or n itself when it is a scalar.
func items(n *yaml.Node) []*yaml.Node {
	switch {
	case n == nil:
		return nil
	case n.Kind == yaml.SequenceNode:
		var all []*yaml.Node
		for _, item := range n.Content {
			all = append(all, resolve(item))
		}
		return all
	case n.Kind == yaml.ScalarNode:
		return []*yaml.Node{n}
	}
	return nil
}

// expression returns the text of an if:, without a ${{ }} around all of it.
func expression(text string) string {
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "${{") && strings.HasSuffix(text, "}}") {
		return strings.TrimSpace(text[len("${{") : len(text)-len("}}")])
	}
	return text
}

// finding is a rule that does not hold, at a line of a file.
type finding struct {
	path string
	line int
	msg  string
}

// checker collects findings and counts what it checked.
type checker struct {
	findings    []finding
	jobs, steps int
	// prefixes holds the literal prefix of every concurrency group, by workflow.
	prefixes []groupPrefix
	// cloudPDP is the URL of the cloud PDP, which the clients of the leg cloudpdp call.
	cloudPDP string
	// secretReads holds the reads of secrets in jobs other than sweepJob, and e2eJobs the
	// jobs that E2E_JOBS of the CI workflow names, by workflow and job.
	secretReads []secretRead
	e2eJobs     map[workflowJob]bool
	// runFailed is the first "Post that the run failed" step, whose bash every other copy has.
	runFailed runFailedCopy
}

// runFailedCopy is the bash of a "Post that the run failed" step, and where the step is.
type runFailedCopy struct{ bash, where string }

// workflowJob is a job of a workflow, by the workflow's path and the job's id.
type workflowJob struct{ path, job string }

// secretRead is a read of a secret by a job.
type secretRead struct {
	workflowJob
	setting
}

// groupPrefix is the literal start of a concurrency group.
type groupPrefix struct {
	path   string
	line   int
	prefix string
}

func (c *checker) add(path string, line int, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	c.findings = append(c.findings, finding{path: path, line: line, msg: msg})
}

// repository is what cicheck reads from the repository besides the workflows, the scripts and
// the files under .github.
type repository struct {
	// trivyFiles are the committed files named like Trivy's settings or ignore files.
	trivyFiles []string
	// slackPreviews are the committed files that slack-previews.ts writes.
	slackPreviews []string
	// modules are the Go modules and the configurations that update and tidy them.
	modules moduleSetup
	// cloudPDP is the URL of the cloud PDP, the origin of the url of the pdp-cloud entry of
	// specLockFile.
	cloudPDP string
}

// check checks every rule and prints the findings, the counts and the verdict.
func check(output io.Writer, workflows []workflow, scripts, files map[string]string,
	repo repository,
) int {
	c := &checker{cloudPDP: repo.cloudPDP, e2eJobs: map[workflowJob]bool{}}
	var ciWorkflows []string
	for _, w := range workflows {
		if c.checkWorkflow(w, scripts) {
			ciWorkflows = append(ciWorkflows, w.path)
		}
	}
	c.checkCalls(workflows)
	c.checkInJobEntries(workflows)
	c.checkSecretReads()
	c.checkLaneCheck(workflows)
	for _, w := range workflows {
		if w.path == sweepYAML {
			c.checkSweep(w)
		}
	}
	// Without any job there is nothing to check, which the verdict reports as not having run.
	switch len(ciWorkflows) {
	case 0:
		if c.jobs > 0 {
			c.add(".github/workflows", 0, "no workflow has a job %q named %q, the required check",
				ciJob, ciName)
		}
	case 1:
	default:
		c.add(".github/workflows", 0, "%d workflows have a job %q named %q: %s; keep one",
			len(ciWorkflows), ciJob, ciName, strings.Join(ciWorkflows, ", "))
	}
	c.checkPrefixes()
	c.checkScripts(scripts)
	c.checkFingerprints(files)
	for _, path := range repo.trivyFiles {
		c.add(path, 0, "Trivy reads its settings or ignored findings from a file of this name; "+
			".github/scripts/trivy.sh gives Trivy every setting on its command line, and this "+
			"file could weaken a scan that reads it; remove it")
	}
	for _, path := range repo.slackPreviews {
		c.add(path, 0, "the previews of the Slack messages are not committed: "+
			"slack-format.test.ts checks the messages as it renders them; remove it with "+
			"git rm --cached")
	}
	entries := c.checkModules(repo.modules)

	slices.SortStableFunc(c.findings, func(a, b finding) int {
		if a.path != b.path {
			return strings.Compare(a.path, b.path)
		}
		return a.line - b.line
	})
	for _, f := range c.findings {
		if f.line == 0 {
			fmt.Fprintf(output, "cicheck: %s: %s\n", f.path, f.msg)
			continue
		}
		fmt.Fprintf(output, "cicheck: %s:%d: %s\n", f.path, f.line, f.msg)
	}
	fmt.Fprintf(output, "cicheck: checked %d Go modules and %d Dependabot entries\n",
		len(repo.modules.dirs), entries)
	fmt.Fprintf(output, "cicheck: checked %d workflows, %d jobs, %d steps and %d scripts\n",
		len(workflows), c.jobs, c.steps, len(scripts))
	switch {
	case len(c.findings) > 0:
		fmt.Fprintf(output, "cicheck: rules that do not hold: %d\ncicheck: FAIL\n",
			len(c.findings))
		return exitFailed
	case c.jobs == 0:
		fmt.Fprintln(output, "cicheck: DID NOT RUN: the workflows have no jobs")
		fmt.Fprintln(output, "cicheck: DID NOT RUN")
		return exitDidNotRun
	}
	fmt.Fprintln(output, "cicheck: PASS")
	return exitPassed
}

// envVar is a variable of a workflow's top-level env.
type envVar struct {
	value string
	line  int
}

// checkWorkflow checks one workflow and reports whether it has the CI job.
func (c *checker) checkWorkflow(w workflow, scripts map[string]string) bool {
	env := map[string]envVar{}
	for _, p := range pairs(field(w.doc, "env")) {
		value, _ := scalar(p.value)
		env[p.key] = envVar{value: value, line: p.line}
	}
	c.checkTriggers(w, env)
	c.checkWorkflowSettings(w)
	c.collectPrefix(w.path, field(w.doc, "concurrency"))

	jobs := pairs(field(w.doc, "jobs"))
	hasCI := false
	for _, job := range jobs {
		c.jobs++
		c.checkJob(w, job, env, scripts)
		if job.key == ciJob {
			hasCI = true
		}
	}
	c.checkInJobNeeds(w.path, jobs)
	switch {
	case hasCI:
		c.checkCI(w, jobs, env)
	case runsOnPullRequest(w):
		c.checkPullRequestLane(w, jobs)
	}
	return hasCI
}

// runsOnPullRequest reports whether a workflow runs on pull_request.
func runsOnPullRequest(w workflow) bool {
	on := field(w.doc, "on")
	return field(on, "pull_request") != nil || slices.ContainsFunc(items(on),
		func(trigger *yaml.Node) bool { return trigger.Value == "pull_request" })
}

// checkPullRequestLane checks a workflow other than the CI workflow that runs on pull requests:
// it must be one of pullRequestLanes; each of its jobs that calls a workflow, runs in an
// environment or reads a secret must run only on a pull request from a branch of this
// repository, in a run that Dependabot did not trigger; and each call passes mode: e2e.
func (c *checker) checkPullRequestLane(w workflow, jobs []pair) {
	if _, ok := pullRequestLanes[w.path]; !ok {
		c.add(w.path, 0, "runs on pull_request outside the CI workflow, so outside the check %s, "+
			"which the ruleset requires; check pull requests in the CI workflow, or list this "+
			"workflow in cicheck's pullRequestLanes", ciName)
		return
	}
	for _, job := range jobs {
		readsSecret := slices.ContainsFunc(settingRefs(job.value), func(r setting) bool {
			return r.context == "secrets"
		})
		uses, calls := scalar(field(job.value, "uses"))
		if !calls && environment(job.value) == "" && !readsSecret {
			continue
		}
		if cond, _ := scalar(field(job.value, "if")); expression(cond) != sameRepoIf {
			c.add(w.path, job.line, "job %s of the pull request lane can read secrets, so its if: "+
				"must be %s; a pull request from a fork, or a run that Dependabot triggered, gets "+
				"no secrets", job.key, sameRepoIf)
		}
		if mode, _ := scalar(field(field(job.value, "with"), "mode")); calls && mode != "e2e" {
			c.add(w.path, job.line, "job %s of the pull request lane calls %s with mode: %s; "+
				"pass mode: e2e, so that the called run is the end-to-end jobs", job.key, uses,
				mode)
		}
	}
}

// checkLaneCheck checks that laneYAML reports laneCheck once the CI workflow has end-to-end jobs:
// a pull request waits forever for a check that the ruleset requires and no job reports.
func (c *checker) checkLaneCheck(workflows []workflow) {
	if len(c.e2eJobs) == 0 {
		return
	}
	var job *yaml.Node
	for _, w := range workflows {
		if w.path == laneYAML {
			job = field(field(w.doc, "jobs"), laneJob)
		}
	}
	const why = "the ruleset requires the check " + laneCheck + ", which GitHub names after the " +
		"job " + laneJob + " here and the job " + ciName + " that it calls, so every pull " +
		"request would wait for it forever; keep the name, or change the ruleset first"
	if job == nil {
		c.add(laneYAML, 0, "has no job %s: %s", laneJob, why)
		return
	}
	if name := field(job, "name"); name != nil && name.Value != laneJob {
		c.add(laneYAML, name.Line, "job %s is named %q: %s", laneJob, name.Value, why)
	}
}

// permissionLevels orders the levels of a permission of the GITHUB_TOKEN.
var permissionLevels = map[string]int{"none": 0, "read": 1, "write": 2}

// granted returns the level of the permission scope, such as contents, that a permissions:
// grants: a mapping of scopes, read-all or write-all. Without one it grants nothing.
func granted(permissions *yaml.Node, scope string) int {
	if all, ok := scalar(permissions); ok {
		switch all {
		case "write-all":
			return permissionLevels["write"]
		case "read-all":
			return permissionLevels["read"]
		}
		return permissionLevels["none"]
	}
	level, _ := scalar(field(permissions, scope))
	return permissionLevels[level]
}

// checkCalls checks the jobs that call a workflow. Each passes no secrets: inherit, and only
// a call of the CI workflow passes the key of the end-to-end jobs (checkCallSecrets). Each that
// calls a workflow of this repository grants every permission that a job of that workflow asks
// for: GitHub refuses to start the call otherwise, whatever the if: of the called job.
func (c *checker) checkCalls(workflows []workflow) {
	byPath := map[string]workflow{}
	for _, w := range workflows {
		byPath[w.path] = w
	}
	for _, w := range workflows {
		for _, job := range pairs(field(w.doc, "jobs")) {
			uses, calls := scalar(field(job.value, "uses"))
			if !calls {
				continue
			}
			if passed, _ := scalar(field(job.value, "secrets")); passed == "inherit" {
				c.add(w.path, job.line, "job %s passes secrets: inherit to %s, which gives each "+
					"of its jobs every secret, the key of the CI project too; pass the secrets "+
					"that it needs by name", job.key, uses)
			}
			path, local := strings.CutPrefix(uses, "./")
			called, ok := byPath[path]
			c.checkCallSecrets(w.path, job, local && ok && field(field(called.doc, "jobs"),
				ciJob) != nil)
			if !local {
				continue
			}
			if !ok {
				c.add(w.path, job.line, "job %s calls %s, but the workflows directory holds no "+
					"such workflow", job.key, uses)
				continue
			}
			grants := field(job.value, "permissions")
			if grants == nil {
				grants = field(w.doc, "permissions")
			}
			for _, calledJob := range pairs(field(called.doc, "jobs")) {
				asks := field(calledJob.value, "permissions")
				if asks == nil {
					asks = field(called.doc, "permissions")
				}
				for _, p := range pairs(asks) {
					level, _ := scalar(p.value)
					if granted(grants, p.key) < permissionLevels[level] {
						c.add(w.path, job.line, "job %s calls %s, whose job %s asks for %s: %s, "+
							"which job %s does not grant; GitHub refuses to start the call",
							job.key, uses, calledJob.key, p.key, level, job.key)
					}
				}
			}
		}
	}
}

// checkCallSecrets checks the secrets that a job that calls a workflow passes to it. A call of
// the CI workflow passes only e2eKey, from the secret of that name, in the modes e2e and release,
// which run the end-to-end jobs, and not in another mode. A call of another workflow does not
// pass e2eKey, which only the end-to-end jobs read.
func (c *checker) checkCallSecrets(path string, job pair, callsCI bool) {
	uses, _ := scalar(field(job.value, "uses"))
	passed := field(job.value, "secrets")
	if !callsCI {
		if slices.ContainsFunc(settingRefs(passed), isKeyRead) {
			c.add(path, job.line, "job %s passes the secret %s to %s; only the end-to-end jobs "+
				"of the CI workflow read it", job.key, e2eKey, uses)
		}
		return
	}
	want := "${{ secrets." + e2eKey + " }}"
	passesKey := false
	for _, p := range pairs(passed) {
		value, _ := scalar(p.value)
		switch {
		case !strings.EqualFold(p.key, e2eKey):
			c.add(path, p.line, "job %s passes the secret %s to %s; a call of the CI workflow "+
				"passes only %s", job.key, p.key, uses, e2eKey)
		case !readsOnlyKey(value):
			c.add(path, p.line, "job %s passes %s to %s as %q; pass %s", job.key, e2eKey, uses,
				value, want)
		default:
			passesKey = true
		}
	}
	mode, _ := scalar(field(field(job.value, "with"), "mode"))
	switch runsE2E := mode == "e2e" || mode == "release"; {
	case runsE2E && !passesKey:
		c.add(path, job.line, "job %s calls %s in the mode %s without the secret %s; a called "+
			"workflow gets only the secrets that its caller passes, so its end-to-end jobs would "+
			"have no key: pass %s: %s", job.key, uses, mode, e2eKey, e2eKey, want)
	case !runsE2E && mode != "" && passesKey:
		c.add(path, job.line, "job %s passes the secret %s to %s in the mode %s, which runs no "+
			"end-to-end job; pass it only in the modes e2e and release", job.key, e2eKey, uses,
			mode)
	}
}

// isKeyRead reports whether ref reads the secret e2eKey.
func isKeyRead(ref setting) bool {
	return ref.context == "secrets" && ref.name == e2eKey
}

// readsOnlyKey reports whether value is ${{ secrets.<e2eKey> }} and nothing else, in either form,
// secrets.NAME or secrets['NAME'], in any case.
func readsOnlyKey(value string) bool {
	text := strings.TrimSpace(value)
	inner := expression(text)
	m := settingRef.FindStringSubmatch(inner)
	return inner != text && m != nil && m[0] == inner && isKeyRead(newSetting(m, 0))
}

// checkSecretReads checks that each job that reads e2eKey, other than sweepJob, is an end-to-end
// job, one that E2E_JOBS of the CI workflow names, and that such a job reads no other secret.
func (c *checker) checkSecretReads() {
	for _, read := range c.secretReads {
		switch key, e2e := read.name == e2eKey, c.e2eJobs[read.workflowJob]; {
		case key && !e2e:
			c.add(read.path, read.line, "job %s reads the secret %s, but it is not an end-to-end "+
				"job, one that E2E_JOBS of the CI workflow names; an organization secret reaches "+
				"every job of the repository, so only the end-to-end jobs may read it", read.job,
				e2eKey)
		case !key && e2e:
			c.add(read.path, read.line, "job %s is an end-to-end job and reads the secret %s; "+
				"read only the secret %s there", read.job, read.name, e2eKey)
		}
	}
}

// environment returns the name of the GitHub environment that a job runs in, or "".
func environment(job *yaml.Node) string {
	env := field(job, "environment")
	if name, ok := scalar(env); ok {
		return name
	}
	name, _ := scalar(field(env, "name"))
	return name
}

// setting is a read of a secret or a variable: its context, secrets or vars, its name and its
// line.
type setting struct {
	context, name string
	line          int
}

// newSetting returns the read that a match of settingRef captures, at line: its context in lower
// case and its name in upper case, as GitHub matches both in any case.
func newSetting(match []string, line int) setting {
	return setting{
		context: strings.ToLower(match[1]), name: strings.ToUpper(match[2] + match[3]), line: line,
	}
}

// settingRefs returns the secrets and variables that the scalars under n read, in their order.
func settingRefs(n *yaml.Node) []setting {
	n = resolve(n)
	if n == nil {
		return nil
	}
	if n.Kind == yaml.ScalarNode {
		var found []setting
		for _, m := range settingRef.FindAllStringSubmatch(n.Value, -1) {
			found = append(found, newSetting(m, n.Line))
		}
		return found
	}
	var found []setting
	for _, child := range n.Content {
		found = append(found, settingRefs(child)...)
	}
	return found
}

// checkSettingName checks the name of a secret or a variable that reader, such as job test,
// reads: not one of retiredSettings, and no Slack or webhook secret but the organization's two.
// It reports whether it found a rule that does not hold.
func (c *checker) checkSettingName(path, reader string, ref setting) bool {
	if instead, retired := retiredSettings[ref.name]; retired {
		c.add(path, ref.line, "%s reads %s.%s, which no workflow may read: %s", reader,
			ref.context, ref.name, instead)
		return true
	}
	webhook := strings.Contains(ref.name, "SLACK") || strings.Contains(ref.name, "WEBHOOK")
	if ref.context == "secrets" && webhook && ref.name != rndWebhook &&
		ref.name != securityWebhook {
		c.add(path, ref.line, "%s reads the secret %s; the only Slack and webhook secrets that a "+
			"workflow reads are %s, of the R&D channel, and %s, of the security channel", reader,
			ref.name, rndWebhook, securityWebhook)
		return true
	}
	return false
}

// jobRead is a read of a secret or a variable by a job, and where in the job it is: where names
// the key that holds it, such as "its env:" or "the run: of a step"; stepEnv tells a read in the
// env: of a step, and passed one under the secrets: of a job that calls a workflow.
type jobRead struct {
	setting
	where           string
	stepEnv, passed bool
}

// jobReads returns the secrets and variables that a job reads, with where it reads each.
func jobReads(job *yaml.Node) []jobRead {
	_, calls := scalar(field(job, "uses"))
	var reads []jobRead
	for _, p := range pairs(job) {
		if p.key != "steps" {
			for _, ref := range settingRefs(p.value) {
				reads = append(reads, jobRead{
					setting: ref, where: "its " + p.key + ":", passed: calls && p.key == "secrets",
				})
			}
			continue
		}
		for _, step := range items(p.value) {
			for _, sp := range pairs(step) {
				where, stepEnv := "the "+sp.key+": of a step", sp.key == "env"
				for _, ref := range settingRefs(sp.value) {
					reads = append(reads, jobRead{setting: ref, where: where, stepEnv: stepEnv})
				}
			}
		}
	}
	return reads
}

// checkSettings checks the secrets and variables that a job reads: their names
// (checkSettingName), e2eKey only in the env: of a step, and no other secret in sweepJob of
// sweepYAML. It records the reads of the other jobs for checkSecretReads, which runs once the
// end-to-end jobs are known. A job that calls a workflow passes e2eKey under secrets:, not as an
// input; what it passes there reaches only the called workflow, whose jobs read it, so checkCalls
// checks it instead.
func (c *checker) checkSettings(path string, job pair) {
	_, calls := scalar(field(job.value, "uses"))
	sweep := path == sweepYAML && job.key == sweepJob
	for _, read := range jobReads(job.value) {
		ref := read.setting
		if c.checkSettingName(path, "job "+job.key, ref) || ref.context != "secrets" ||
			read.passed {
			continue
		}
		key := ref.name == e2eKey
		if key && calls {
			c.add(path, ref.line, "job %s reads the secret %s in %s; pass %s under secrets:, not "+
				"as an input", job.key, ref.name, read.where, e2eKey)
			continue
		}
		if key && !read.stepEnv {
			c.add(path, ref.line, "job %s reads the secret %s in %s; read it only in the env: of "+
				"a step that calls the Permit API, so that only that step gets it", job.key,
				ref.name, read.where)
		}
		switch {
		case !sweep:
			c.secretReads = append(c.secretReads, secretRead{
				workflowJob: workflowJob{path: path, job: job.key}, setting: ref,
			})
		case !key:
			c.add(path, ref.line, "job %s sweeps the scratch environments and reads the secret "+
				"%s; read only the secret %s there", job.key, ref.name, e2eKey)
		}
	}
}

// checkWorkflowSettings checks the secrets and variables that a workflow's top-level env and on:
// read, which reach every job of the workflow: their names (checkSettingName), and not e2eKey.
func (c *checker) checkWorkflowSettings(w workflow) {
	for _, key := range []string{"env", "on"} {
		for _, ref := range settingRefs(field(w.doc, key)) {
			reader := "the workflow's " + key + ":"
			if c.checkSettingName(w.path, reader, ref) {
				continue
			}
			if isKeyRead(ref) {
				c.add(w.path, ref.line, "%s reads the secret %s, which would reach every job of "+
					"the workflow; read it in the env of a step of an end-to-end job", reader,
					ref.name)
			}
		}
	}
}

// checkTriggers checks the pull_request filters and that on.schedule and the env's crons match.
func (c *checker) checkTriggers(w workflow, env map[string]envVar) {
	on := field(w.doc, "on")
	for _, trigger := range items(on) {
		if trigger.Value == "pull_request_target" {
			c.add(w.path, trigger.Line, "runs on pull_request_target, which runs with the base "+
				"repository's secrets; use pull_request")
		}
	}
	var schedule *yaml.Node
	for _, p := range pairs(on) {
		switch p.key {
		case "pull_request_target":
			c.add(w.path, p.line, "runs on pull_request_target, which runs with the base "+
				"repository's secrets; use pull_request")
		case "pull_request":
			for _, filter := range pairs(p.value) {
				switch filter.key {
				case "branches", "branches-ignore", "paths", "paths-ignore":
					c.add(w.path, filter.line, "pull_request has a %s filter; CI must run on "+
						"every pull request, into any branch", filter.key)
				}
			}
		case "schedule":
			schedule = p.value
		}
	}

	declared := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(env)) {
		if v := env[name]; cronName.MatchString(name) {
			if other, ok := declared[v.value]; ok {
				c.add(w.path, v.line, "env declares the cron %q as both %s and %s", v.value,
					other, name)
			}
			declared[v.value] = name
		}
	}
	scheduled := map[string]bool{}
	for _, entry := range items(schedule) {
		cron, _ := scalar(field(entry, "cron"))
		switch {
		case scheduled[cron]:
			c.add(w.path, entry.Line, "on.schedule lists the cron %q twice", cron)
		case declared[cron] == "":
			c.add(w.path, entry.Line, "on.schedule has the cron %q, which no <MODE>_CRON "+
				"variable in the workflow env declares", cron)
		}
		scheduled[cron] = true
	}
	for cron, name := range declared {
		if !scheduled[cron] {
			c.add(w.path, env[name].line, "env declares %s = %q, which on.schedule does not list",
				name, cron)
		}
	}
}

// collectPrefix records the literal prefix of a concurrency group, and reports a group that
// starts with an expression.
func (c *checker) collectPrefix(path string, concurrency *yaml.Node) {
	if concurrency == nil {
		return
	}
	group, ok := scalar(concurrency)
	line := concurrency.Line
	if !ok {
		groupNode := field(concurrency, "group")
		group, _ = scalar(groupNode)
		if groupNode != nil {
			line = groupNode.Line
		}
	}
	prefix, _, _ := strings.Cut(group, "${{")
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		c.add(path, line, "the concurrency group %q does not start with a literal prefix, such "+
			"as ci-; a called workflow and its caller could share the group", group)
		return
	}
	c.prefixes = append(c.prefixes, groupPrefix{path: path, line: line, prefix: prefix})
}

// checkPrefixes reports concurrency groups of different workflows where one prefix starts the
// other.
func (c *checker) checkPrefixes() {
	for i, a := range c.prefixes {
		for _, b := range c.prefixes[i+1:] {
			if a.path == b.path {
				continue
			}
			if strings.HasPrefix(a.prefix, b.prefix) || strings.HasPrefix(b.prefix, a.prefix) {
				c.add(b.path, b.line, "the concurrency group prefix %q overlaps %q in %s; "+
					"give each workflow its own prefix", b.prefix, a.prefix, a.path)
			}
		}
	}
}

// checkJob checks a job's runner, timeout, concurrency and steps.
func (c *checker) checkJob(w workflow, job pair, env map[string]envVar,
	scripts map[string]string,
) {
	steps := items(field(job.value, "steps"))
	inJob, posts := splitInJobPosts(w.path, job.key, slackPosts(steps))
	c.checkAlwaysJob(w.path, job, len(posts) > 0)
	c.collectPrefix(w.path, field(job.value, "concurrency"))
	c.checkSettings(w.path, job)
	if uses := field(job.value, "uses"); uses != nil {
		c.checkUses(w.path, uses)
		return
	}
	if runsOn, _ := scalar(field(job.value, "runs-on")); runsOn != runner {
		c.add(w.path, job.line, "job %s runs on %q; use %s", job.key, runsOn, runner)
	}
	timeout, _ := scalar(field(job.value, "timeout-minutes"))
	if minutes, err := strconv.Atoi(timeout); err != nil || minutes <= 0 {
		c.add(w.path, job.line, "job %s has no timeout-minutes", job.key)
	}
	for i, step := range steps {
		c.steps++
		c.checkStep(w, jobStep{
			job: job, step: step, postsToSlack: len(posts) > 0, last: i == len(steps)-1,
		}, env, scripts)
	}
	if len(posts) > 0 {
		c.checkSlackJob(w.path, job, steps, posts, scripts)
	}
	for _, step := range inJob {
		c.checkInJobPost(w.path, job, step, scripts)
	}
	if len(inJob) > 0 && len(posts) > 0 {
		c.add(w.path, job.line, "job %s posts from inside the job with a step of inJobPosts, "+
			"so it may run no other Slack script; post the result from a job that only posts",
			job.key)
	}
}

// splitInJobPosts splits the steps of a job that run a Slack script into those of inJobPosts and
// the others.
func splitInJobPosts(path, job string, posts []*yaml.Node) (inJob, others []*yaml.Node) {
	for _, step := range posts {
		name, _ := scalar(field(step, "name"))
		if slices.Contains(inJobPosts, workflowStep{path: path, job: job, step: name}) {
			inJob = append(inJob, step)
		} else {
			others = append(others, step)
		}
	}
	return inJob, others
}

// checkInJobPost checks a step of inJobPosts: it runs one Slack script, which exists, neither it
// nor its job has continue-on-error, its if: is inJobPostIf, its id is inJobPostID, and its job
// has an output that gives the step's outcome.
func (c *checker) checkInJobPost(path string, job pair, step *yaml.Node,
	scripts map[string]string,
) {
	script, _ := scalar(field(step, "run"))
	calls := slackScriptCall.FindAllStringSubmatch(script, -1)
	if len(calls) != 1 {
		c.add(path, step.Line, "the step of inJobPosts runs %d Slack scripts; run one",
			len(calls))
	}
	for _, m := range calls {
		if _, ok := scripts[m[1]]; !ok {
			c.add(path, step.Line, "the step runs .github/scripts/%s, which does not exist", m[1])
		}
	}
	if field(step, "continue-on-error") != nil || field(job.value, "continue-on-error") != nil {
		c.add(path, step.Line, "the step of inJobPosts or its job %s has continue-on-error, %s",
			job.key, refusedAsPass)
	}
	if cond, _ := scalar(field(step, "if")); cond != inJobPostIf {
		c.add(path, step.Line, "the step of inJobPosts needs the if: %s, so it posts when a step "+
			"before it failed, and not after a cancel", inJobPostIf)
	}
	if id, _ := scalar(field(step, "id")); id != inJobPostID {
		c.add(path, step.Line, "the step of inJobPosts needs the id %s, whose outcome its job "+
			"gives as an output", inJobPostID)
	}
	if !slices.ContainsFunc(pairs(field(job.value, "outputs")), func(p pair) bool {
		value, _ := scalar(p.value)
		return value == inJobPostOutput
	}) {
		c.add(path, job.line, "job %s posts with a step of inJobPosts, so it needs an output "+
			"whose value is %s, which the job that posts the result reports", job.key,
			inJobPostOutput)
	}
}

// checkInJobNeeds checks that a job of the workflow that posts to Slack with a script needs each
// job that posts with a step of inJobPosts, so that a post that did not succeed is reported.
func (c *checker) checkInJobNeeds(path string, jobs []pair) {
	var posting []pair
	for _, job := range jobs {
		if _, posts := splitInJobPosts(path, job.key, slackPosts(items(field(job.value,
			"steps")))); len(posts) > 0 {
			posting = append(posting, job)
		}
	}
	for _, job := range jobs {
		inJob, _ := splitInJobPosts(path, job.key, slackPosts(items(field(job.value, "steps"))))
		if len(inJob) == 0 {
			continue
		}
		if !slices.ContainsFunc(posting, func(p pair) bool {
			return slices.ContainsFunc(items(field(p.value, "needs")), func(need *yaml.Node) bool {
				return need.Value == job.key
			})
		}) {
			c.add(path, job.line, "job %s posts with a step of inJobPosts, so a job that posts to "+
				"Slack with a script must need it, to report a post that did not succeed",
				job.key)
		}
	}
}

// checkInJobEntries checks that each entry of inJobPosts whose job a workflow has names a step of
// that job that runs a Slack script.
func (c *checker) checkInJobEntries(workflows []workflow) {
	for _, entry := range inJobPosts {
		for _, w := range workflows {
			if w.path != entry.path {
				continue
			}
			job := field(field(w.doc, "jobs"), entry.job)
			if job == nil {
				continue
			}
			inJob, _ := splitInJobPosts(entry.path, entry.job, slackPosts(items(field(job,
				"steps"))))
			if len(inJob) == 0 {
				c.add(entry.path, job.Line, "inJobPosts names the step %q of job %s, which runs "+
					"no Slack script; remove the entry", entry.step, entry.job)
			}
		}
	}
}

// jobStep is a step of a job, with what the rules for a step need to know of its job.
type jobStep struct {
	job  pair
	step *yaml.Node
	// postsToSlack is set when the job runs a Slack script, and last when the step is the last.
	postsToSlack, last bool
}

// runsFailedPost reports whether the step is the last step of a job that posts to Slack, named
// "Post that the run failed", which checkSlackJob checks.
func (s jobStep) runsFailedPost() bool {
	name, _ := scalar(field(s.step, "name"))
	return s.postsToSlack && s.last && name == runFailedName
}

// checkStep checks a step's uses: and run:.
func (c *checker) checkStep(w workflow, s jobStep, env map[string]envVar,
	scripts map[string]string,
) {
	step := s.step
	c.checkAlwaysStep(w.path, s)
	if uses := field(step, "uses"); uses != nil {
		c.checkUses(w.path, uses)
		if strings.HasPrefix(uses.Value, slackAction) {
			c.add(w.path, uses.Line, "the step posts with %s; post through a .github/scripts "+
				"*-slack.ts script instead", strings.TrimSuffix(slackAction, "@"))
		}
		with := field(step, "with")
		switch action, _, _ := strings.Cut(uses.Value, "@"); action {
		case "actions/checkout":
			if value, _ := scalar(field(with, "persist-credentials")); value != "false" {
				c.add(w.path, uses.Line, "actions/checkout needs persist-credentials: false, so "+
					"later steps cannot use the token it stores")
			}
		case "actions/setup-go":
			c.checkSetupGo(w.path, uses.Line, s.job.value, with, env)
		}
	}
	runNode := field(step, "run")
	script, ok := scalar(runNode)
	if !ok {
		return
	}
	if strings.Contains(script, "${{") {
		c.add(w.path, runNode.Line, "run: contains ${{; pass the value through env: and use "+
			"the variable")
	}
	if !s.runsFailedPost() {
		c.checkStopCommands(w.path, runNode.Line, script, scripts)
	}
	for line := range strings.SplitSeq(script, "\n") {
		c.checkHeredoc(w.path, runNode.Line, line)
	}
}

// checkUses checks that a uses: outside this repository is pinned to a commit SHA with a
// version comment.
func (c *checker) checkUses(path string, uses *yaml.Node) {
	if strings.HasPrefix(uses.Value, "./") {
		return
	}
	if !pinnedUses.MatchString(uses.Value) {
		c.add(path, uses.Line, "uses: %s is not pinned to a 40-character commit SHA", uses.Value)
		return
	}
	if !versionComment.MatchString(uses.LineComment) {
		c.add(path, uses.Line, "uses: %s has no version comment such as # v1.2.3 after its SHA",
			uses.Value)
	}
}

// checkSetupGo checks that a setup-go step restores no cache and installs an exact Go release.
func (c *checker) checkSetupGo(path string, line int, job, with *yaml.Node,
	env map[string]envVar,
) {
	if cache, _ := scalar(field(with, "cache")); cache != "false" {
		c.add(path, line, "actions/setup-go needs cache: false; a cache from another run must "+
			"not decide a check")
	}
	if latest, _ := scalar(field(with, "check-latest")); latest != "" && latest != "false" {
		c.add(path, line, "actions/setup-go sets check-latest; pin an exact Go release instead")
	}
	versionFile, _ := scalar(field(with, "go-version-file"))
	versionNode := field(with, "go-version")
	version, _ := scalar(versionNode)
	switch {
	case versionNode == nil && filepath.Base(versionFile) == "go.mod":
		return
	case versionNode == nil:
		c.add(path, line, "actions/setup-go needs a go-version, or a go-version-file that "+
			"names a go.mod")
		return
	}
	var candidates []string
	if m := envRef.FindStringSubmatch(version); m != nil {
		candidates = []string{m[1]}
	} else if m := envMatrixRef.FindStringSubmatch(version); m != nil {
		for _, value := range matrixValues(job, m[1]) {
			candidates = append(candidates, value.Value)
		}
		if len(candidates) == 0 {
			c.add(path, line, "go-version %s: the job's matrix has no %s", version, m[1])
		}
	} else {
		if !exactGo.MatchString(version) {
			c.add(path, line, "go-version %q is not an exact Go release such as 1.27.1", version)
		}
		return
	}
	for _, name := range candidates {
		v, ok := env[name]
		switch {
		case !ok:
			c.add(path, line, "go-version %s: the workflow env has no %s", version, name)
		case !exactGo.MatchString(v.value):
			c.add(path, v.line, "%s = %q is not an exact Go release such as 1.27.1", name,
				v.value)
		}
	}
}

// matrixValues returns the values a job's matrix gives key, from a list and from include.
func matrixValues(job *yaml.Node, key string) []*yaml.Node {
	matrix := field(field(job, "strategy"), "matrix")
	var values []*yaml.Node
	for _, value := range items(field(matrix, key)) {
		if value.Kind == yaml.ScalarNode {
			values = append(values, value)
		}
	}
	for _, entry := range items(field(matrix, "include")) {
		if value := field(entry, key); value != nil && value.Kind == yaml.ScalarNode {
			values = append(values, value)
		}
	}
	return values
}

// checkStopCommands checks that a run: stops workflow commands itself, or only calls scripts
// that do.
func (c *checker) checkStopCommands(path string, line int, script string,
	scripts map[string]string,
) {
	commands := commandLines(script)
	if len(commands) == 0 {
		return
	}
	if stopsCommands(commands) {
		c.checkRunLength(path, line, commands[stopLineCount:])
		return
	}
	for _, command := range commands {
		m := scriptCall.FindStringSubmatch(command)
		if m == nil || shellOperator.MatchString(m[2]) {
			c.add(path, line, "run: does not start with the three lines that stop workflow "+
				"commands and does more than call scripts in .github/scripts, so tool output "+
				"could issue workflow commands; start it with %s", stopLines)
			return
		}
		content, ok := scripts[m[1]]
		switch {
		case !ok:
			c.add(path, line, "run: runs .github/scripts/%s, which does not exist", m[1])
		case !stopCommands.MatchString(content):
			c.add(path, line, "run: runs .github/scripts/%s, which prints no ::stop-commands:: "+
				"line with its token in a variable", m[1])
		}
	}
}

// checkRunLength reports a run: block with more than maxRunLines command lines after its stop
// lines. Such a block moves into a script of .github/scripts with a test.
func (c *checker) checkRunLength(path string, line int, body []string) {
	if len(body) <= maxRunLines {
		return
	}
	c.add(path, line, "run: has %d command lines after its stop lines, more than %d; move them "+
		"into a script in .github/scripts with a test", len(body), maxRunLines)
}

// stopLineCount is the number of lines that start a run: block and stop workflow commands.
const stopLineCount = 3

// maxRunLines is the most command lines a run: block may hold after its stop lines. Longer logic
// moves into a script of .github/scripts with a test.
const maxRunLines = 8

// stopsCommands reports whether the command lines of a run: start with the three lines that stop
// workflow commands until the step ends: a random token in a variable, the stop-commands line
// with that token, and a trap that resumes the commands with it on exit.
func stopsCommands(commands []string) bool {
	if len(commands) < stopLineCount {
		return false
	}
	m := stopToken.FindStringSubmatch(commands[0])
	return m != nil && commands[1] == `echo "::stop-commands::$`+m[1]+`"` &&
		commands[2] == `trap 'echo "::$`+m[1]+`::"' EXIT`
}

// commandLines returns the lines of a script that are not blank or comments, with lines that
// end in a backslash joined to the next.
func commandLines(script string) []string {
	var commands []string
	var current strings.Builder
	for line := range strings.SplitSeq(script, "\n") {
		trimmed := strings.TrimSpace(line)
		if current.Len() == 0 && (trimmed == "" || strings.HasPrefix(trimmed, "#")) {
			continue
		}
		if joined, ok := strings.CutSuffix(trimmed, `\`); ok {
			current.WriteString(joined + " ")
			continue
		}
		current.WriteString(trimmed)
		commands = append(commands, current.String())
		current.Reset()
	}
	if current.Len() > 0 {
		commands = append(commands, current.String())
	}
	return commands
}

// checkHeredoc reports a name<<delimiter line whose delimiter is fixed.
func (c *checker) checkHeredoc(path string, line int, text string) {
	for _, m := range heredoc.FindAllStringSubmatch(text, -1) {
		if !strings.HasPrefix(m[2], "$") {
			c.add(path, line, "the multi-line value %s uses the fixed delimiter %q; take a random "+
				"one from a variable", m[1], m[2])
		}
	}
}

// checkCI checks the CI job of a workflow and the lists of jobs its step reads.
func (c *checker) checkCI(w workflow, jobs []pair, env map[string]envVar) {
	var ci pair
	byID := map[string]*yaml.Node{}
	// after holds the jobs that need CI, which run after it.
	after := map[string]bool{}
	for _, job := range jobs {
		byID[job.key] = job.value
		if job.key == ciJob {
			ci = job
		}
		for _, need := range items(field(job.value, "needs")) {
			if need.Value == ciJob && job.key != ciJob {
				after[job.key] = true
			}
		}
	}
	conds := c.jobConds(w.path, jobs, after)
	if name, _ := scalar(field(ci.value, "name")); name != ciName {
		c.add(w.path, ci.line, "job %s is named %q; name it %s: the ruleset requires the checks "+
			"%s and %s, and every pull request would wait for them forever", ciJob, name, ciName,
			ciName, laneCheck)
	}
	if cond, _ := scalar(field(ci.value, "if")); expression(cond) != "always()" {
		c.add(w.path, ci.line, "job %s needs if: always(), so it reports when a job it needs "+
			"fails or is skipped", ciJob)
	}

	needs := map[string]bool{}
	for _, need := range items(field(ci.value, "needs")) {
		switch {
		case needs[need.Value]:
			c.add(w.path, need.Line, "CI's needs lists %s twice", need.Value)
		case byID[need.Value] == nil || need.Value == ciJob:
			c.add(w.path, need.Line, "CI's needs lists %s, which is not another job of this "+
				"workflow", need.Value)
		case after[need.Value]:
			c.add(w.path, need.Line, "CI's needs lists %s, which needs CI; a job that runs "+
				"after CI cannot be one CI waits for", need.Value)
		}
		needs[need.Value] = true
	}
	for _, job := range jobs {
		if job.key != ciJob && !needs[job.key] && !after[job.key] {
			c.add(w.path, job.line, "CI's needs does not list job %s, so CI would pass "+
				"whatever it does", job.key)
		}
	}

	stepEnv, line := c.ciStepEnv(w.path, ci)
	if stepEnv == nil {
		return
	}
	expected, _ := scalar(field(stepEnv, "EXPECTED_JOBS"))
	if count, err := strconv.Atoi(expected); err != nil || count != len(needs) {
		c.add(w.path, line, "EXPECTED_JOBS is %q, but CI needs %d jobs", expected, len(needs))
	}
	pullRequest := c.listedJobs(w.path, line, stepEnv, "PULL_REQUEST_JOBS", needs)
	e2e := c.listedJobs(w.path, line, stepEnv, "E2E_JOBS", needs)
	advisory := c.listedJobs(w.path, line, stepEnv, "ADVISORY_JOBS", needs)
	if advisory[pinnedE2EJob] {
		c.add(w.path, line, "ADVISORY_JOBS names %s, the end-to-end job with the pinned PDP, "+
			"which a push to master and a release require; only the other end-to-end jobs may "+
			"be advisory", pinnedE2EJob)
	}
	scheduled := map[string]bool{}
	value, _ := scalar(field(stepEnv, "SCHEDULED_JOBS"))
	for entry := range strings.FieldsSeq(value) {
		name, mode, ok := strings.Cut(entry, ":")
		switch {
		case !ok || name == "" || mode == "":
			c.add(w.path, line, "SCHEDULED_JOBS entry %q is not job:mode", entry)
		case !needs[name]:
			c.add(w.path, line, "SCHEDULED_JOBS names %s, which CI does not need", name)
		default:
			scheduled[name] = true
			c.checkScheduledJob(w.path, scheduledJob{
				name: name, mode: mode, value: byID[name], cond: conds[name],
			}, env)
		}
	}
	c.checkPullRequestChecks(position{w.path, line}, stepEnv, needs, scheduled, e2e)
	first := c.listedJobs(w.path, line, stepEnv, "FIRST_STAGE_JOBS", needs)
	c.checkFirstStage(position{w.path, line}, jobs, stageLists{
		first: first, scheduled: scheduled, advisory: advisory, after: after,
	})
	// legJobs holds the end-to-end job of each leg.
	legJobs := map[string]string{}
	for _, job := range jobs {
		switch {
		case job.key == ciJob || first[job.key] || scheduled[job.key]:
		case after[job.key]:
			if cond, _ := scalar(field(job.value, "if")); expression(cond) != afterCIIf {
				c.add(w.path, job.line, "job %s needs CI, so it runs after CI to report a "+
					"failure, and its if: must be %s", job.key, afterCIIf)
			}
		case e2e[job.key]:
			c.e2eJobs[workflowJob{path: w.path, job: job.key}] = true
			if cond, _ := scalar(field(job.value, "if")); expression(cond) != e2eIf {
				c.add(w.path, job.line, "job %s is in E2E_JOBS, so its if: must be %s", job.key,
					e2eIf)
			}
			leg := c.checkE2EJob(w.path, job, env, advisory[job.key])
			switch other := legJobs[leg]; {
			case leg == "":
			case other != "":
				c.add(w.path, job.line, "job %s sets LEG to %s, which job %s sets too; each leg "+
					"needs a scratch environment of its own, as e2e-env.sh names it by the leg",
					job.key, leg, other)
			default:
				legJobs[leg] = job.key
			}
		default:
			c.checkGateIf(w.path, job, conds[job.key], pullRequest[job.key])
		}
	}
}

// jobConds returns the if: of each job of the CI workflow, without a ${{ }} around it, for the
// rules of the list each job is in. A job that posts to Slack the result of the jobs it needs,
// other than CI, runs in the runs that select those jobs, a cancelled run included: its if: is
// always() && (<their if:>), and the rules check their if:. after holds the jobs that need CI.
func (c *checker) jobConds(path string, jobs []pair, after map[string]bool) map[string]string {
	byID := map[string]*yaml.Node{}
	for _, job := range jobs {
		byID[job.key] = job.value
	}
	conds := map[string]string{}
	for _, job := range jobs {
		cond, _ := scalar(field(job.value, "if"))
		conds[job.key] = expression(cond)
		needs := items(field(job.value, "needs"))
		posts := slackPosts(items(field(job.value, "steps")))
		if after[job.key] || len(needs) == 0 || len(posts) == 0 {
			continue
		}
		m := resultIf.FindStringSubmatch(conds[job.key])
		if m == nil {
			c.add(path, job.line, "job %s posts to Slack the result of the jobs it needs, so its "+
				"if: must be always() && (<their if:>), to post in the runs that select them, a "+
				"cancelled run included", job.key)
			continue
		}
		conds[job.key] = m[1]
		for _, need := range needs {
			needCond, _ := scalar(field(byID[need.Value], "if"))
			if want := expression(needCond); want != m[1] {
				c.add(path, job.line, "job %s posts the result of job %s, so the if: inside its "+
					"always() && (...) must be that job's: %s", job.key, need.Value, want)
			}
		}
	}
	return conds
}

// checkE2EJob checks a job in E2E_JOBS and returns its leg. Its env sets LEG to its leg, one of
// e2eLegs, and pinned in pinnedE2EJob; a step of it runs go test on ./e2e with -e2e.leg and that
// leg, and the PERMIT_PDP_URL of the leg's PDP; one runs checkgotest with -require-file and the
// list of required tests of that leg; when one creates a scratch environment with e2e-env.sh
// create, its last step deletes it with scratchenvs delete, as checkDeleteStep checks;
// each step that starts the PDP with pdp-up.sh up gives it a release by its tag, pinned by digest,
// and a later step checks the PDP's spec; the job of the leg cloudpdp starts no PDP and uploads no
// artifact; and the jobs of the legs latest and cloudpdp are advisory.
func (c *checker) checkE2EJob(path string, job pair, env map[string]envVar, advisory bool) string {
	leg, _ := scalar(field(field(job.value, "env"), "LEG"))
	knownLeg := slices.Contains(e2eLegs, leg)
	switch {
	case !knownLeg:
		c.add(path, job.line, "job %s is in E2E_JOBS, so its env: sets LEG to its leg, one of %s, "+
			"%s and %s: e2e-env.sh names the job's scratch environment by it, and it picks the "+
			"PDP that the tests call and the list of required tests that the job checks", job.key,
			pinnedLeg, latestLeg, cloudPDPLeg)
	case job.key == pinnedE2EJob && leg != pinnedLeg:
		c.add(path, job.line, "job %s is the end-to-end job with the pinned PDP, which a push to "+
			"master and a release require, so its env: sets LEG to %s, not %s", job.key,
			pinnedLeg, leg)
	}
	required := legRequiredTests(leg)
	requiresTests, runsTests, creates, deletes := false, false, false, false
	steps := items(field(job.value, "steps"))
	for _, step := range steps {
		uses, _ := scalar(field(step, "uses"))
		if leg == cloudPDPLeg && strings.HasPrefix(uses, "actions/upload-artifact@") {
			c.add(path, step.Line, "job %s runs the leg %s, so it uploads no artifact: its "+
				"request record must stay out of the API coverage, as its one request to POST "+
				"/allowed_url gets a 404 from a PDP that does not serve that route", job.key, leg)
		}
		script, _ := scalar(field(step, "run"))
		for _, command := range commandLines(script) {
			call := requiredTestsCall.FindStringSubmatch(command)
			switch {
			case call != nil:
				requiresTests = requiresTests || call[1] == required
			case e2eTestCall.MatchString(command):
				runsTests = true
				if knownLeg {
					c.checkTestCall(path, job, step, command, leg)
					c.checkPDPURL(path, job, step, env, leg)
				}
			case runsScript(command, "e2e-env.sh", "create"):
				creates = true
			case scratchenvsDeleteCall.MatchString(command):
				deletes = true
				c.checkDeleteStep(path, job, step, command, leg)
				if step != steps[len(steps)-1] {
					c.add(path, step.Line, "job %s deletes its scratch environment in a step "+
						"that is not its last, so a step after it could still use the "+
						"environment, or create what nothing deletes", job.key)
				}
			case runsScript(command, "pdp-up.sh", "up"):
				if leg == cloudPDPLeg {
					c.add(path, step.Line, "job %s runs the leg %s, whose clients call the cloud "+
						"PDP, so it starts no PDP container with pdp-up.sh up", job.key, leg)
				} else {
					c.checkPinnedPDP(path, job, step, env)
				}
			}
		}
	}
	if knownLeg && !runsTests {
		c.add(path, job.line, "job %s is in E2E_JOBS with the leg %s, so a step of it runs the "+
			"end-to-end tests, go test on ./e2e, with -e2e.leg \"$LEG\"", job.key, leg)
	}
	if knownLeg && !requiresTests {
		c.add(path, job.line, "job %s is in E2E_JOBS with the leg %s, so a step of it runs "+
			"checkgotest with -require-file %s, which fails a run that did not run and pass "+
			"each test of that file", job.key, leg, required)
	}
	if creates && !deletes {
		c.add(path, job.line, "job %s creates a scratch environment with e2e-env.sh create, so "+
			"its last step deletes it with scratchenvs delete, under if: always()", job.key)
	}
	if (leg == latestLeg || leg == cloudPDPLeg) && !advisory {
		c.add(path, job.line, "job %s runs the leg %s, against a PDP other than the pinned one, "+
			"so ADVISORY_JOBS names it: the candidate release of the PDP, or a change of the "+
			"cloud PDP, must not fail CI", job.key, leg)
	}
	c.checkPDPSpec(path, job, leg)
	return leg
}

// checkSweep checks sweepYAML: it runs on a schedule and on workflow_dispatch only, with the
// one input delete, a boolean that defaults to false; one command line of it runs scratchenvs
// sweep, as checkSweepStep checks; and one job of it posts the sweep's result to Slack, as
// checkSweepNotify checks.
func (c *checker) checkSweep(w workflow) {
	on := field(w.doc, "on")
	for _, trigger := range pairs(on) {
		if trigger.key != "schedule" && trigger.key != "workflow_dispatch" {
			c.add(w.path, trigger.line, "the sweep runs on %s; run it on a schedule and on "+
				"workflow_dispatch only", trigger.key)
		}
	}
	dispatch := field(on, "workflow_dispatch")
	inputs := pairs(field(dispatch, "inputs"))
	kind, _ := scalar(field(field(field(dispatch, "inputs"), "delete"), "type"))
	value, _ := scalar(field(field(field(dispatch, "inputs"), "delete"), "default"))
	if field(on, "schedule") == nil || dispatch == nil || len(inputs) != 1 ||
		inputs[0].key != "delete" || kind != "boolean" || value != "false" {
		line := 1
		if on != nil {
			line = on.Line
		}
		c.add(w.path, line, "the sweep runs on a schedule, and on workflow_dispatch "+
			"with one input, delete, of type boolean with default false, so that a manual run "+
			"only lists unless it is ticked")
	}
	var calls []*yaml.Node
	var jobs []string
	var notify []pair
	for _, job := range pairs(field(w.doc, "jobs")) {
		if len(slackPosts(items(field(job.value, "steps")))) > 0 {
			notify = append(notify, job)
		}
		for _, step := range items(field(job.value, "steps")) {
			script, _ := scalar(field(step, "run"))
			for _, command := range commandLines(script) {
				if scratchenvsSweepCall.MatchString(command) {
					calls = append(calls, step)
					jobs = append(jobs, job.key)
					c.checkSweepStep(w.path, step, command)
				}
			}
		}
	}
	if len(calls) != 1 || jobs[0] != sweepJob {
		c.add(w.path, 1, "the sweep runs scratchenvs sweep %d times, in the jobs %q; run it "+
			"once, in the job %s, the one job here that may read the secret %s", len(calls),
			jobs, sweepJob, e2eKey)
	}
	if len(notify) != 1 {
		c.add(w.path, 1, "the sweep posts its result to Slack from %d jobs; post it from one "+
			"job, which runs a Slack script, needs %s alone and has the if: %s", len(notify),
			sweepJob, sweepNotifyIf)
	}
	for _, job := range notify {
		c.checkSweepNotify(w.path, job)
	}
}

// checkSweepNotify checks a job of sweepYAML that posts to Slack with a script: it needs sweepJob
// alone, and its if: is sweepNotifyIf.
func (c *checker) checkSweepNotify(path string, job pair) {
	needs := items(field(job.value, "needs"))
	if len(needs) != 1 || needs[0].Value != sweepJob {
		c.add(path, job.line, "job %s posts the sweep's result, so it needs %s alone, whose "+
			"result and outputs its if: reads", job.key, sweepJob)
	}
	cond, _ := scalar(field(job.value, "if"))
	if got := strings.Join(strings.Fields(expression(cond)), " "); got != sweepNotifyIf {
		c.add(path, job.line, "job %s posts the sweep's result with the if: %q; use %s, so "+
			"that it posts after every manual run and after a scheduled run that found a "+
			"leftover or did not pass, a cancelled run included, and a clean scheduled run "+
			"posts nothing", job.key, got, sweepNotifyIf)
	}
}

// checkSweepStep checks a step whose command line runs scratchenvs sweep: it passes
// -delete="$DELETE" as its only -delete, and -older-than-hours of at least minSweepHours; its env
// sets DELETE to sweepDelete and SCRATCH_ENV_SWEEP to sweepVariable.
func (c *checker) checkSweepStep(path string, step *yaml.Node, command string) {
	var deletes []string
	for word := range strings.FieldsSeq(command) {
		if name, _, _ := strings.Cut(word, "="); name == "-delete" || name == "--delete" {
			deletes = append(deletes, word)
		}
	}
	if len(deletes) != 1 || !slices.Contains([]string{
		`delete="$DELETE"`, `delete=$DELETE`,
		`delete="${DELETE}"`, `delete=${DELETE}`,
	}, strings.TrimLeft(deletes[0], "-")) {
		passed := "no -delete"
		if len(deletes) > 0 {
			passed = strings.Join(deletes, " ")
		}
		c.add(path, step.Line, "the sweep passes %s; pass -delete=\"$DELETE\", once, so that "+
			"it deletes only when its step's DELETE says so", passed)
	}
	hours := sweepHoursFlag.FindAllStringSubmatch(command, -1)
	value := ""
	if len(hours) > 0 {
		value = hours[len(hours)-1][1] + hours[len(hours)-1][2]
	}
	if n, err := strconv.Atoi(value); err != nil || n < minSweepHours {
		c.add(path, step.Line, "the sweep passes -older-than-hours %q; pass at least %d, past "+
			"the longest job that creates a scratch environment and GitHub's limit of 6 hours "+
			"on a job, so that it never picks the environment of a run that is still going",
			value, minSweepHours)
	}
	env := field(step, "env")
	got, _ := scalar(field(env, "DELETE"))
	if strings.Join(strings.Fields(got), " ") != sweepDelete {
		c.add(path, step.Line, "the sweep's DELETE is %q; set it to %s, so that only an admin, "+
			"with the repository variable SCRATCH_ENV_SWEEP, turns deletes on", got, sweepDelete)
	}
	if got, _ := scalar(field(env, "SCRATCH_ENV_SWEEP")); got != sweepVariable {
		c.add(path, step.Line, "the sweep's SCRATCH_ENV_SWEEP is %q; set it to %s, which "+
			"scratchenvs checks before it deletes", got, sweepVariable)
	}
}

// minDeleteMinutes is the least timeout-minutes of a step that deletes a scratch environment:
// scratchenvs gives an environment 3 minutes, and the step builds it first.
const minDeleteMinutes = 4

// checkDeleteStep checks a step of an end-to-end job whose command line runs scratchenvs delete:
// it runs under if: always(), so a failed or cancelled step before it leaves nothing behind; it
// sets continue-on-error: true, as a leak is a warning that the daily sweep follows up, and a
// timeout-minutes of at least minDeleteMinutes, a whole number; and it passes the job's leg,
// "$LEG", ${LEG} or its value, in its last -leg, which the flag package takes.
func (c *checker) checkDeleteStep(path string, job pair, step *yaml.Node, command, leg string) {
	if cond, _ := scalar(field(step, "if")); expression(cond) != "always()" {
		c.add(path, step.Line, "job %s deletes its scratch environment in a step whose if: is "+
			"not always(), so a failed or cancelled step before it would leave the environment "+
			"behind", job.key)
	}
	if value, _ := scalar(field(step, "continue-on-error")); value != "true" {
		c.add(path, step.Line, "job %s deletes its scratch environment in a step without "+
			"continue-on-error: true; a leak is a warning, which the daily sweep follows up, "+
			"and does not fail the job", job.key)
	}
	value, _ := scalar(field(step, "timeout-minutes"))
	if minutes, err := strconv.Atoi(value); err != nil || minutes < minDeleteMinutes {
		c.add(path, step.Line, "job %s deletes its scratch environment in a step without a "+
			"timeout-minutes of at least %d, a whole number: scratchenvs gives an environment "+
			"3 minutes, and the step builds it first", job.key, minDeleteMinutes)
	}
	flags := deleteLegFlag.FindAllStringSubmatch(command, -1)
	value = ""
	if len(flags) > 0 {
		last := flags[len(flags)-1]
		value = last[1] + last[2]
	}
	if value != "$LEG" && value != "${LEG}" && value != leg {
		c.add(path, step.Line, "job %s deletes its scratch environment without -leg \"$LEG\", "+
			"the job's leg, which names the environment", job.key)
	}
}

// checkTestCall checks that a command line of a step of an end-to-end job that runs go test on
// ./e2e passes the job's leg, "$LEG" or its value, in its last -e2e.leg, which the flag package
// takes: the leg picks the scenarios of the leg's PDP and the prefix of what the run creates.
func (c *checker) checkTestCall(path string, job pair, step *yaml.Node, command, leg string) {
	flags := legFlag.FindAllStringSubmatch(command, -1)
	if len(flags) == 0 {
		c.add(path, step.Line, "job %s runs the end-to-end tests without -e2e.leg, so with the "+
			"leg %s; pass -e2e.leg \"$LEG\", the job's leg, which picks the scenarios of the "+
			"leg's PDP and the prefix of what the run creates", job.key, pinnedLeg)
		return
	}
	last := flags[len(flags)-1]
	value := last[1] + last[2]
	if value != "$LEG" && value != "${LEG}" && value != leg {
		c.add(path, step.Line, "job %s runs the end-to-end tests with %s; pass "+
			"-e2e.leg \"$LEG\", the job's leg, which picks the scenarios of the leg's PDP and the "+
			"prefix of what the run creates", job.key, strings.TrimSpace(last[0]))
	}
}

// checkPDPURL checks the PERMIT_PDP_URL of a step of an end-to-end job of leg that runs the
// tests: the cloud PDP's URL on the leg cloudpdp, and containerPDPURL on any other leg.
func (c *checker) checkPDPURL(path string, job pair, step *yaml.Node, env map[string]envVar,
	leg string,
) {
	pdp := "the PDP container that pdp-up.sh starts, at " + containerPDPURL
	want := containerPDPURL
	if leg == cloudPDPLeg {
		pdp = "the cloud PDP, at " + c.cloudPDP + ", the origin of the url of pdp-cloud in " +
			specLockFile
		want = c.cloudPDP
	}
	value, line, ok := stepEnv(job, step, env, "PERMIT_PDP_URL")
	switch {
	case !ok:
		c.add(path, step.Line, "job %s runs the end-to-end tests without a PERMIT_PDP_URL, so "+
			"the SDK's clients would call its default, http://localhost:7766, but the clients of "+
			"the leg %s call %s", job.key, leg, pdp)
	case value != want:
		c.add(path, line, "job %s runs the end-to-end tests with the PERMIT_PDP_URL %s, but the "+
			"clients of the leg %s call %s", job.key, value, leg, pdp)
	}
}

// legRequiredTests returns the list of the tests that a run of the end-to-end scenarios of leg
// must pass: those of the cloud PDP for the leg cloudpdp, and those of the PDP container for any
// other.
func legRequiredTests(leg string) string {
	if leg == cloudPDPLeg {
		return cloudRequiredTests
	}
	return containerRequiredTests
}

// stepRuns reports whether a command line of the run: of step matches.
func stepRuns(step *yaml.Node, match func(command string) bool) bool {
	script, _ := scalar(field(step, "run"))
	return slices.ContainsFunc(commandLines(script), match)
}

// checkPDPSpec checks that an end-to-end job that starts the PDP container checks that the PDP
// serves the spec of its snapshot: a step after the first one that runs pdp-up.sh up runs
// specsnap -check-pdp with the if: !cancelled() && steps.<id>.outcome == 'success', where <id>
// is the id: of the step that starts the PDP, so the check runs once the PDP started, whatever
// the tests did. On a leg other than latestLeg the command passes -image and has no shell
// operator, so that a difference fails the job.
func (c *checker) checkPDPSpec(path string, job pair, leg string) {
	checksSpec := func(command string) bool {
		return pdpSpecCall.MatchString(command) && (leg == latestLeg ||
			imageFlag.MatchString(command) && !shellOperator.MatchString(command))
	}
	var up *yaml.Node
	for _, step := range items(field(job.value, "steps")) {
		switch {
		case up == nil && stepRuns(step, func(command string) bool {
			return runsScript(command, "pdp-up.sh", "up")
		}):
			up = step
		case up != nil && stepRuns(step, checksSpec):
			id, _ := scalar(field(up, "id"))
			if cond, _ := scalar(field(step, "if")); expression(cond) !=
				"!cancelled() && steps."+id+".outcome == 'success'" {
				c.add(path, step.Line, "job %s checks the PDP's spec in a step whose if: is not "+
					"!cancelled() && steps.<id>.outcome == 'success', where <id> is the id: "+
					"of the step that starts the PDP, %q, so the check would not run when the "+
					"tests fail, or would run without a PDP", job.key, id)
			}
			return
		}
	}
	if up != nil {
		c.add(path, job.line, "job %s starts the PDP container, so a step after the one that "+
			"starts it runs specsnap -check-pdp with the if: !cancelled() && "+
			"steps.<id>.outcome == 'success', where <id> is that step's id:, which compares the "+
			"PDP's spec with tools/specs/pdp-container.json; on a leg other than %s, the command "+
			"passes -image and has no shell operator, so that a difference fails the job",
			job.key, latestLeg)
	}
}

// checkAlwaysJob checks that only the jobs that must run after a cancelled run use if: always():
// the CI job, which reports the result of every job it needs, a job that needs CI, whose if:
// checkCI fixes, and a job that posts to Slack with a script, which checkSlackJob checks.
func (c *checker) checkAlwaysJob(path string, job pair, postsToSlack bool) {
	needsCI := slices.ContainsFunc(items(field(job.value, "needs")), func(need *yaml.Node) bool {
		return need.Value == ciJob
	})
	if job.key == ciJob || needsCI || postsToSlack {
		return
	}
	cond, _ := scalar(field(job.value, "if"))
	if strings.Contains(expression(cond), "always()") {
		c.add(path, job.line, "job %s runs under if: always(), which only the CI job, a job "+
			"that needs CI and a job that posts to Slack may use; use if: !cancelled(), which "+
			"still runs after a failure", job.key)
	}
}

// checkAlwaysStep checks that a step under if: always() runs a cleanup command or posts to Slack,
// the two things that must run after a cancelled run: it is a step of a job that posts to Slack
// with a script. Any other step uses if: !cancelled().
func (c *checker) checkAlwaysStep(path string, s jobStep) {
	cond, _ := scalar(field(s.step, "if"))
	if !strings.Contains(expression(cond), "always()") || s.postsToSlack {
		return
	}
	script, _ := scalar(field(s.step, "run"))
	for _, command := range commandLines(script) {
		if matchesAny(command, cleanupCalls) {
			return
		}
	}
	c.add(path, s.step.Line, "a step under if: always() runs neither a cleanup nor a Slack "+
		"post, so a cancelled run would still run it; use if: !cancelled() instead")
}

// slackPosts returns the steps that run a Slack script of .github/scripts.
func slackPosts(steps []*yaml.Node) []*yaml.Node {
	var posts []*yaml.Node
	for _, step := range steps {
		if script, _ := scalar(field(step, "run")); slackScriptCall.MatchString(script) {
			posts = append(posts, step)
		}
	}
	return posts
}

// refusedAsPass ends the findings for a continue-on-error on a job or step that posts to Slack.
const refusedAsPass = "which would turn a post that Slack refused into a pass"

// checkSlackJob checks a job that posts to Slack with a script: posts holds the steps of steps
// that run one. Each script exists, neither the job nor those steps has continue-on-error, one
// step posts, with the id post, every step runs whatever came before, and the last step is the
// one that posts that the run failed.
func (c *checker) checkSlackJob(path string, job pair, steps, posts []*yaml.Node,
	scripts map[string]string,
) {
	if field(job.value, "continue-on-error") != nil {
		c.add(path, job.line, "job %s runs a Slack script with continue-on-error, %s", job.key,
			refusedAsPass)
	}
	for _, step := range posts {
		if field(step, "continue-on-error") != nil {
			c.add(path, step.Line, "the step runs a Slack script with continue-on-error, %s",
				refusedAsPass)
		}
		script, _ := scalar(field(step, "run"))
		for _, m := range slackScriptCall.FindAllStringSubmatch(script, -1) {
			if _, ok := scripts[m[1]]; !ok {
				c.add(path, step.Line, "the step runs .github/scripts/%s, which does not exist",
					m[1])
			}
		}
	}
	var post *yaml.Node
	switch id, _ := scalar(field(posts[0], "id")); {
	case len(posts) > 1:
		c.add(path, job.line, "job %s runs a Slack script in %d steps; post from one step, "+
			"with the id post", job.key, len(posts))
	case id != "post":
		c.add(path, job.line, "job %s runs a Slack script in a step without the id post; give "+
			"that step id: post, which its last step reads", job.key)
	default:
		post = posts[0]
	}
	if len(items(field(job.value, "needs"))) > 0 {
		cond, _ := scalar(field(job.value, "if"))
		if !strings.HasPrefix(expression(cond), "always()") {
			c.add(path, job.line, "job %s posts to Slack after the jobs it needs, so its if: "+
				"must start with always(), to post after a cancelled run too", job.key)
		}
	}
	for _, step := range steps {
		if cond, _ := scalar(field(step, "if")); !startsWithAlways.MatchString(cond) {
			c.add(path, step.Line, "the steps of a job that posts to Slack need an if: that "+
				"starts with always(), such as ${{ always() }}, so the post runs whatever came "+
				"before")
		}
	}
	last := steps[len(steps)-1]
	if name, _ := scalar(field(last, "name")); name != runFailedName {
		c.add(path, job.line, "job %s posts to Slack, so its last step must be %q, which posts "+
			"when the script did not", job.key, runFailedName)
		return
	}
	c.checkRunFailedStep(path, job, last, post)
}

// checkRunFailedStep checks the step that posts that the run failed, the last step of a job that
// posts to Slack: post is the job's step with the id post, or nil when it has none. The step
// runs whenever post did not succeed, needs nothing from the checkout, has the bash of every
// other copy, which run-failed-step.test.ts runs, and posts to post's webhook.
func (c *checker) checkRunFailedStep(path string, job pair, step, post *yaml.Node) {
	name := strconv.Quote(runFailedName)
	if cond, _ := scalar(field(step, "if")); cond != runFailedIf {
		c.add(path, step.Line, "%s needs the if: %s, so it posts whenever the script's post did "+
			"not succeed", name, runFailedIf)
	}
	if field(step, "continue-on-error") != nil {
		c.add(path, step.Line, "%s has continue-on-error, %s", name, refusedAsPass)
	}
	bash, _ := scalar(field(step, "run"))
	if field(step, "uses") != nil || strings.Contains(bash, ".github/") {
		c.add(path, step.Line, "%s reads .github/ or uses an action; it must need nothing that "+
			"the checkout brings, as it posts when the checkout failed too", name)
	}
	switch {
	case c.runFailed.where == "":
		c.runFailed = runFailedCopy{bash: bash, where: path + ", job " + job.key}
	case bash != c.runFailed.bash:
		c.add(path, step.Line, "the bash of %s differs from that of %s; keep one bash in every "+
			"copy, which run-failed-step.test.ts runs", name, c.runFailed.where)
	}
	env := field(step, "env")
	secret, _ := scalar(field(env, "SECRET_NAME"))
	if secret != rndWebhook && secret != securityWebhook {
		c.add(path, step.Line, "%s sets SECRET_NAME to %q; name %s or %s", name, secret,
			rndWebhook, securityWebhook)
		return
	}
	want := "${{ secrets." + secret + " }}"
	webhook, _ := scalar(field(env, "WEBHOOK"))
	posted, _ := scalar(field(field(post, "env"), secret))
	if post != nil && (webhook != want || posted != want) {
		c.add(path, step.Line, "%s must post to the webhook of the script's post: its WEBHOOK, "+
			"and the post's %s, must both be %s", name, secret, want)
	}
}

// matchesAny reports whether one of the matches accepts the command line.
func matchesAny(command string, matches []func(command string) bool) bool {
	return slices.ContainsFunc(matches, func(match func(command string) bool) bool {
		return match(command)
	})
}

// runsScript reports whether a command line runs the script name of .github/scripts with the
// first argument arg.
func runsScript(command, name, arg string) bool {
	m := scriptCall.FindStringSubmatch(command)
	if m == nil || m[1] != name {
		return false
	}
	args := strings.Fields(m[2])
	return len(args) > 0 && strings.Trim(args[0], `"'`) == arg
}

// checkPinnedPDP checks that a step of an end-to-end job that starts the PDP gives it a release
// by its tag, pinned by digest, in its PDP_IMAGE: <image>:<tag>@sha256:<64 hex digits>, with a
// tag other than latest, which names whatever release is newest.
func (c *checker) checkPinnedPDP(path string, job pair, step *yaml.Node,
	env map[string]envVar,
) {
	image, line, ok := stepEnv(job, step, env, "PDP_IMAGE")
	pinned := pinnedImage.FindStringSubmatch(image)
	switch {
	case !ok:
		c.add(path, step.Line, "job %s starts the PDP without a PDP_IMAGE; an end-to-end job "+
			"runs a release of the PDP by its tag, pinned by digest: "+
			"<image>:<tag>@sha256:<64 hex digits>", job.key)
	case pinned == nil:
		c.add(path, line, "job %s starts the PDP image %s, which is not "+
			"<image>:<tag>@sha256:<64 hex digits>; an end-to-end job runs a release of the PDP "+
			"by its tag, pinned by digest", job.key, image)
	case pinned[1] == "latest":
		c.add(path, line, "job %s starts the PDP image %s, whose tag latest names no release; "+
			"an end-to-end job runs a release of the PDP by its tag, pinned by digest", job.key,
			image)
	}
}

// stepEnv returns the value of the variable name that a step of a job sees: the step's, the job's
// or the workflow's, with each ${{ env.NAME }} in it replaced with the job's or the workflow's
// value of NAME, and the line that sets it. ok is false when none of them sets name.
func stepEnv(job pair, step *yaml.Node, env map[string]envVar, name string) (string, int, bool) {
	jobEnv := field(job.value, "env")
	node := field(field(step, "env"), name)
	if node == nil {
		node = field(jobEnv, name)
	}
	var value string
	var line int
	switch workflowValue, ok := env[name]; {
	case node != nil:
		value, _ = scalar(node)
		line = node.Line
	case ok:
		value, line = workflowValue.value, workflowValue.line
	default:
		return "", 0, false
	}
	resolved := envExpression.ReplaceAllStringFunc(value, func(ref string) string {
		refName := envExpression.FindStringSubmatch(ref)[1]
		if refValue, ok := scalar(field(jobEnv, refName)); ok {
			return refValue
		}
		if refValue, ok := env[refName]; ok {
			return refValue.value
		}
		return ref
	})
	return resolved, line, true
}

// listedJobs returns the jobs that a list in the CI step's env names, and reports each job that
// CI does not need.
func (c *checker) listedJobs(path string, line int, env *yaml.Node, list string,
	needs map[string]bool,
) map[string]bool {
	listed := map[string]bool{}
	value, _ := scalar(field(env, list))
	for name := range strings.FieldsSeq(value) {
		if !needs[name] {
			c.add(path, line, "%s names %s, which CI does not need", list, name)
		}
		listed[name] = true
	}
	return listed
}

// position is a line of a workflow.
type position struct {
	path string
	line int
}

// checkPullRequestChecks checks PULL_REQUEST_CHECKS in env, the env of CI's step: one entry,
// job:check, for each job in scheduled and e2e, the jobs that no pull request runs, where check is
// another job that CI needs.
func (c *checker) checkPullRequestChecks(at position, env *yaml.Node,
	needs, scheduled, e2e map[string]bool,
) {
	const list = "PULL_REQUEST_CHECKS"
	checked := map[string]bool{}
	value, _ := scalar(field(env, list))
	for entry := range strings.FieldsSeq(value) {
		name, check, _ := strings.Cut(entry, ":")
		switch {
		case name == "" || check == "":
			c.add(at.path, at.line, "%s entry %q is not job:check", list, entry)
			continue
		case !scheduled[name] && !e2e[name]:
			c.add(at.path, at.line, "%s names %s, which is in neither SCHEDULED_JOBS nor E2E_JOBS",
				list, name)
		case checked[name]:
			c.add(at.path, at.line, "%s names %s twice", list, name)
		case !needs[check]:
			c.add(at.path, at.line, "%s gives job %s the check %s, which CI does not need", list,
				name, check)
		case scheduled[check] || e2e[check]:
			c.add(at.path, at.line, "%s gives job %s the check %s, which no pull request runs",
				list, name, check)
		}
		checked[name] = true
	}
	for _, name := range slices.Sorted(maps.Keys(needs)) {
		if (scheduled[name] || e2e[name]) && !checked[name] {
			c.add(at.path, at.line, "job %s does not run on pull requests, so %s must name the "+
				"job that checks the same on a pull request, does a dry run of it or runs its "+
				"tests, as %s:<job>", name, list, name)
		}
	}
}

// stageLists are the jobs that checkFirstStage tells apart: those of FIRST_STAGE_JOBS,
// SCHEDULED_JOBS and ADVISORY_JOBS, and those that need CI.
type stageLists struct{ first, scheduled, advisory, after map[string]bool }

// checkFirstStage checks that formatting and linting come first: the jobs in FIRST_STAGE_JOBS
// need no job and run in every run that selects a job that waits for them, and every other job
// needs them all, but CI, a job that needs CI, a periodic job, whose mode does not run them, and a
// job that posts to Slack, which posts whatever came before. checkCI checks the if: of each job.
func (c *checker) checkFirstStage(at position, jobs []pair, lists stageLists) {
	const list = "FIRST_STAGE_JOBS"
	if len(lists.first) == 0 {
		c.add(at.path, at.line, "%s names no job; list the jobs that check formatting and "+
			"linting, which every other job of a pull request waits for", list)
		return
	}
	first := slices.Sorted(maps.Keys(lists.first))
	for _, name := range first {
		if lists.advisory[name] {
			c.add(at.path, at.line, "ADVISORY_JOBS names %s, a job in %s, which every other job "+
				"of a pull request waits for", name, list)
		}
	}
	for _, job := range jobs {
		needs := map[string]bool{}
		for _, need := range items(field(job.value, "needs")) {
			needs[need.Value] = true
		}
		cond, _ := scalar(field(job.value, "if"))
		switch {
		case job.key == ciJob || lists.after[job.key]:
		case lists.first[job.key]:
			if expression(cond) != firstStageIf {
				c.add(at.path, job.line, "job %s is in %s, so its if: must be %s", job.key, list,
					firstStageIf)
			}
			if len(needs) > 0 {
				c.add(at.path, job.line, "job %s is in %s, so it must need no job", job.key, list)
			}
		case lists.scheduled[job.key]:
			for _, name := range first {
				if needs[name] {
					c.add(at.path, job.line, "job %s is in SCHEDULED_JOBS and needs %s, a job in "+
						"%s, which its mode does not run, so it would never run", job.key, name,
						list)
				}
			}
		case refersToSchedule.MatchString(cond) ||
			len(slackPosts(items(field(job.value, "steps")))) > 0:
			// checkGateIf reports a job that depends on the schedule outside SCHEDULED_JOBS.
		default:
			for _, name := range first {
				if !needs[name] {
					c.add(at.path, job.line, "job %s must need %s, a job in %s, so that it does "+
						"not run when formatting or linting fails", job.key, name, list)
				}
			}
		}
	}
}

// checkGateIf checks the if: of a job of the CI workflow outside SCHEDULED_JOBS, cond as jobConds
// returns it: the if: of the pull request checks, or the one of a job that runs on pull requests
// only.
func (c *checker) checkGateIf(path string, job pair, cond string, pullRequestOnly bool) {
	want, where := gateIf, "is outside SCHEDULED_JOBS and PULL_REQUEST_JOBS"
	if pullRequestOnly {
		want, where = pullRequestIf, "is in PULL_REQUEST_JOBS"
	}
	switch {
	case cond == want:
	case refersToSchedule.MatchString(cond):
		c.add(path, job.line, "job %s's if: depends on the schedule; list it in "+
			"SCHEDULED_JOBS as %s:<mode>, with the if: that rule describes", job.key, job.key)
	default:
		c.add(path, job.line, "job %s %s, so its if: must be %s", job.key, where, want)
	}
}

// ciStepEnv returns the env of the CI step that sets EXPECTED_JOBS, and its line.
func (c *checker) ciStepEnv(path string, ci pair) (*yaml.Node, int) {
	var found []*yaml.Node
	for _, step := range items(field(ci.value, "steps")) {
		if env := field(step, "env"); field(env, "EXPECTED_JOBS") != nil {
			found = append(found, env)
		}
	}
	switch len(found) {
	case 0:
		c.add(path, ci.line, "no step of job %s sets EXPECTED_JOBS, the number of jobs CI needs",
			ciJob)
		return nil, 0
	case 1:
		return found[0], field(found[0], "EXPECTED_JOBS").Line
	}
	c.add(path, ci.line, "%d steps of job %s set EXPECTED_JOBS; keep one", len(found), ciJob)
	return nil, 0
}

// scheduledJob is a job in SCHEDULED_JOBS: its id, its mode, its if: as jobConds returns it,
// and the job.
type scheduledJob struct {
	name, mode, cond string
	value            *yaml.Node
}

// checkScheduledJob checks that a job in SCHEDULED_JOBS runs on one declared cron and one mode.
func (c *checker) checkScheduledJob(path string, job scheduledJob, env map[string]envVar) {
	name, mode, cond := job.name, job.mode, job.cond
	condNode := field(job.value, "if")
	line := 0
	if condNode != nil {
		line = condNode.Line
	}
	cronVar := strings.ToUpper(mode) + "_CRON"
	m := scheduledIf.FindStringSubmatch(cond)
	if m == nil {
		c.add(path, line, "job %s is in SCHEDULED_JOBS, so its if: must be (!inputs.mode && "+
			"github.event.schedule == '<%s>') || inputs.mode == '%s'", name, cronVar, mode)
		return
	}
	declared, ok := env[cronVar]
	switch {
	case m[2] != mode:
		c.add(path, line, "job %s is in SCHEDULED_JOBS for mode %s, but its if: names mode %s",
			name, mode, m[2])
	case !ok:
		c.add(path, line, "job %s runs in mode %s, but the workflow env has no %s", name, mode,
			cronVar)
	case declared.value != m[1]:
		c.add(path, line, "job %s's if: names the cron %q, but %s is %q", name, m[1], cronVar,
			declared.value)
	}
}

// checkScripts checks the scripts in .github/scripts for hard-coded versions and fixed
// heredoc delimiters.
func (c *checker) checkScripts(scripts map[string]string) {
	for name, content := range scripts {
		path := ".github/scripts/" + name
		for i, line := range strings.Split(content, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "#") {
				continue
			}
			c.checkHeredoc(path, i+1, line)
			if !strings.HasSuffix(name, ".sh") {
				continue
			}
			if m := hardVersion.FindStringSubmatch(line); m != nil {
				c.add(path, i+1, "hard-codes the version %s; read versions from %s", m[1],
					lockFile)
			}
		}
	}
}

// checkFingerprints reports files that hold a string shaped like a gitleaks fingerprint,
// without printing it.
func (c *checker) checkFingerprints(files map[string]string) {
	for path, content := range files {
		for i, line := range strings.Split(content, "\n") {
			if fingerprint.MatchString(line) {
				c.add(path, i+1, "holds a string shaped like a gitleaks fingerprint "+
					"(<commit>:<path>:<rule>:<line>); keep accepted findings out of the repository")
			}
		}
	}
}

// pin is a uses: outside this repository.
type pin struct {
	path, action, ref, version string
	line                       int
}

// pins returns every uses: outside this repository in the workflows, in file order.
func pins(workflows []workflow) []pin {
	var all []pin
	for _, w := range workflows {
		var nodes []*yaml.Node
		for _, job := range pairs(field(w.doc, "jobs")) {
			if uses := field(job.value, "uses"); uses != nil {
				nodes = append(nodes, uses)
			}
			for _, step := range items(field(job.value, "steps")) {
				if uses := field(step, "uses"); uses != nil {
					nodes = append(nodes, uses)
				}
			}
		}
		for _, uses := range nodes {
			if strings.HasPrefix(uses.Value, "./") {
				continue
			}
			action, ref, _ := strings.Cut(uses.Value, "@")
			version := strings.TrimSpace(strings.TrimPrefix(uses.LineComment, "#"))
			all = append(all, pin{
				path: w.path, line: uses.Line, action: action, ref: ref,
				version: version,
			})
		}
	}
	return all
}

// printPins prints every uses: and every entry of the binaries lock with its version.
func printPins(output io.Writer, workflows []workflow, root string) int {
	entries, err := readLock(filepath.Join(root, filepath.FromSlash(lockFile)))
	if err != nil {
		return abort(output, err)
	}
	for _, p := range pins(workflows) {
		version := p.version
		if version == "" {
			version = "(no version comment)"
		}
		fmt.Fprintf(output, "action %s %s %s %s:%d\n", p.action, version, p.ref, p.path, p.line)
	}
	for _, e := range entries {
		fmt.Fprintf(output, "binary %s %s %s:%d\n", e.name, e.version, lockFile, e.line)
	}
	return exitPassed
}

// lockEntry is an entry of the binaries lock.
type lockEntry struct {
	name, version string
	line          int
}

// readLock reads the name and version of every entry of the binaries lock.
func readLock(path string) ([]lockEntry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var entries []lockEntry
	for i, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if name, ok := strings.CutPrefix(line, "["); ok && strings.HasSuffix(name, "]") {
			entries = append(entries, lockEntry{name: strings.TrimSuffix(name, "]"), line: i + 1})
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(key) != "version" {
			continue
		}
		if len(entries) == 0 {
			return nil, fmt.Errorf("%s:%d: version is set outside an entry; put it after the "+
				"[name] line of its entry", lockFile, i+1)
		}
		entries[len(entries)-1].version = strings.TrimSpace(value)
	}
	for _, e := range entries {
		if e.version == "" {
			return nil, fmt.Errorf("%s:%d: [%s] has no version", lockFile, e.line, e.name)
		}
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("%s has no entries", lockFile)
	}
	return entries, nil
}

// allowedActions is the body of GitHub's "set allowed actions and reusable workflows" request.
type allowedActions struct {
	GithubOwnedAllowed bool     `json:"github_owned_allowed"`
	VerifiedAllowed    bool     `json:"verified_allowed"`
	PatternsAllowed    []string `json:"patterns_allowed"`
}

// printAllowedActions prints the allowed-actions request body for the workflows: GitHub-owned
// actions, and a pattern for each other action or reusable workflow they use, its full path
// followed by @*, which GitHub's allow list takes.
func printAllowedActions(output io.Writer, workflows []workflow) int {
	body := allowedActions{GithubOwnedAllowed: true, PatternsAllowed: []string{}}
	for _, p := range pins(workflows) {
		owner, _, _ := strings.Cut(p.action, "/")
		if owner == "actions" || owner == "github" {
			continue
		}
		pattern := p.action + "@*"
		if !slices.Contains(body.PatternsAllowed, pattern) {
			body.PatternsAllowed = append(body.PatternsAllowed, pattern)
		}
	}
	slices.Sort(body.PatternsAllowed)
	data, err := json.MarshalIndent(body, "", "  ")
	if err != nil {
		return abort(output, err)
	}
	fmt.Fprintf(output, "%s\n", data)
	return exitPassed
}
