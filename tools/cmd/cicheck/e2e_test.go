package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// pinnedPDP is a PDP image pinned by digest, a digest of zeros.
const pinnedPDP = "permitio/pdp-v2:0.9.16@sha256:" +
	"0000000000000000000000000000000000000000000000000000000000000000"

// candidatePDP is the candidate release of the PDP, pinned by digest, a digest of ones.
const candidatePDP = "permitio/pdp-v2:0.9.17@sha256:" +
	"1111111111111111111111111111111111111111111111111111111111111111"

// latestPinned is the PDP image by the tag latest, pinned by digest, a digest of ones.
const latestPinned = "permitio/pdp-v2:latest@sha256:" +
	"1111111111111111111111111111111111111111111111111111111111111111"

// imageRule ends the problem of a step that starts the PDP image that it follows.
const imageRule = ", which is not <image>:<tag>@sha256:<64 hex digits>; an end-to-end job runs " +
	"a release of the PDP by its tag, pinned by digest\n"

// specCall is the command line of specStep, and candidateSpecCall that of e2eLatestJob, which
// keeps specsnap's exit code, as a difference does not fail the leg latest.
const (
	specCall = "          \"$RUNNER_TEMP/specsnap\" -check-pdp http://127.0.0.1:7766 " +
		"-image \"$PDP_IMAGE\"\n"
	candidateSpecCall = "          \"$RUNNER_TEMP/specsnap\" -check-pdp " +
		"http://127.0.0.1:7766 >spec.txt || code=$?\n"
)

// specStep is the step of e2eJob that checks the PDP's spec, and candidateSpecStep that of
// e2eLatestJob.
const (
	specStep          = specStepStart + specCall
	candidateSpecStep = specStepStart + candidateSpecCall
)

// specStepStart is the start of a step that checks the PDP's spec, up to its command line.
const specStepStart = "      - name: Check the PDP's spec\n" +
	"        if: ${{ !cancelled() && steps.pdp.outcome == 'success' }}\n        run: |\n" +
	"          token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \\n')\n" +
	"          echo \"::stop-commands::$token\"\n" +
	"          trap 'echo \"::$token::\"' EXIT\n"

// e2eIfLines is the if: of an end-to-end job, as a job of ci.yml writes it.
const e2eIfLines = "    if: >-\n" +
	"      (!inputs.mode && github.event_name == 'push') || inputs.mode == 'e2e'\n" +
	"      || inputs.mode == 'release'\n"

// containerPDPEnv gives the step that runs the end-to-end tests of a leg of the PDP container the
// URL of that container, and goTestLine runs the tests of the job's leg.
const (
	containerPDPEnv = "        env:\n          PERMIT_PDP_URL: http://127.0.0.1:7766\n"
	goTestLine      = "          go -C tools test -json -tags e2e ./e2e -args -e2e.leg \"$LEG\" " +
		">e2e.json\n"
)

// e2eJob is an end-to-end job that follows every rule, for the end of ci.yml.
const e2eJob = "  e2e:\n" + e2eIfLines +
	"    runs-on: ubuntu-24.04\n    timeout-minutes: 30\n    environment: integration\n" +
	"    env:\n      LEG: pinned\n" +
	"    steps:\n      - name: Create the scratch environment\n        env:\n" +
	"          PERMIT_E2E_PROJECT_KEY: ${{ secrets.PERMITIO_SDK_CI_PROJECT_API_KEY }}\n" +
	"        run: .github/scripts/e2e-env.sh create pinned\n" +
	"      - name: Start the PDP\n        id: pdp\n        env:\n" +
	"          PDP_IMAGE: " + pinnedPDP + "\n" +
	"        run: .github/scripts/pdp-up.sh up\n" +
	"      - name: Run the end-to-end tests\n" + containerPDPEnv + "        run: |\n" +
	"          token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \\n')\n" +
	"          echo \"::stop-commands::$token\"\n" +
	"          trap 'echo \"::$token::\"' EXIT\n" + goTestLine +
	"          \"$RUNNER_TEMP/checkgotest\" -require-file tools/e2e/required.txt \\\n" +
	"            -allow-skips tools/e2e/allowed-skips.txt \"$RUNNER_TEMP/e2e.json\"\n" +
	specStep + deleteStep

// deleteStep deletes the scratch environment of a job's leg, as the last step of the job, and
// deleteCall is its command line.
const (
	deleteCall = "          \"$RUNNER_TEMP/scratchenvs\" delete -leg \"$LEG\"\n"
	deleteStep = "      - name: Delete the scratch environment\n        if: always()\n" +
		"        continue-on-error: true\n        timeout-minutes: 5\n        run: |\n" +
		"          token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \\n')\n" +
		"          echo \"::stop-commands::$token\"\n" +
		"          trap 'echo \"::$token::\"' EXIT\n" + deleteCall
)

// passKey passes the key of the CI project, the one secret of the end-to-end jobs, to a call of
// the CI workflow, as a called workflow gets only the secrets its caller passes.
const passKey = "    secrets:\n" +
	"      PERMITIO_SDK_CI_PROJECT_API_KEY: ${{ secrets.PERMITIO_SDK_CI_PROJECT_API_KEY }}\n"

// e2ePR is the pull request lane of the end-to-end tests, which follows every rule.
const e2ePR = "name: e2e (pull request)\non:\n  pull_request:\npermissions: {}\n" +
	"concurrency:\n  group: e2e-pr-${{ github.event.pull_request.number }}\njobs:\n" +
	"  e2e:\n    if: >-\n" +
	"      github.event.pull_request.head.repo.full_name == github.repository &&\n" +
	"      github.actor != 'dependabot[bot]'\n" +
	"    uses: ./.github/workflows/ci.yml\n    with:\n      mode: e2e\n" + passKey +
	"  skipped:\n    if: >-\n" +
	"      github.event.pull_request.head.repo.full_name != github.repository ||\n" +
	"      github.actor == 'dependabot[bot]'\n" +
	"    runs-on: ubuntu-24.04\n    timeout-minutes: 5\n    steps:\n" +
	"      - run: .github/scripts/wrap.sh\n"

// e2ePRFile is the path of the pull request lane.
const e2ePRFile = ".github/workflows/e2e-pr.yml"

// releaseFile is the path of the release workflow, and releaseCall its job that calls CI in the
// mode release, which grants contents: read and ends with its permissions.
const (
	releaseFile = ".github/workflows/release.yml"
	releaseCall = "name: release\non: workflow_dispatch\npermissions: {}\n" +
		"concurrency:\n  group: release-${{ github.sha }}\njobs:\n" +
		"  gates:\n    uses: ./.github/workflows/ci.yml\n    with:\n      mode: release\n" +
		passKey + "    permissions:\n      contents: read\n"
)

// withRelease returns the changes that add the e2e job and the pull request lane, make the test
// job of ci.yml ask for contents: read and pull-requests: write, which the lane grants, and add
// the release workflow, release.
func withRelease(release string) []change {
	return append(withE2E("", ""),
		inCI("    timeout-minutes: 10\n    strategy:", "    timeout-minutes: 10\n"+
			"    permissions:\n      contents: read\n      pull-requests: write\n    strategy:"),
		change{file: e2ePRFile, from: "permissions: {}\n", to: "permissions: write-all\n"},
		change{file: releaseFile, to: release})
}

// withE2E returns the changes that add the e2e job to ci.yml, with from replaced with to in the
// job, the scripts it runs, and the pull request lane.
func withE2E(from, to string) []change {
	return []change{
		inCI("needs: [test, weekly]", "needs: [test, weekly, e2e]"),
		inCI("EXPECTED_JOBS: 2", "EXPECTED_JOBS: 3"),
		inCI("PULL_REQUEST_CHECKS: weekly:test", "PULL_REQUEST_CHECKS: weekly:test e2e:test"),
		inCI(`ADVISORY_JOBS: ""`, "E2E_JOBS: e2e\n          ADVISORY_JOBS: \"\""),
		{file: ".github/scripts/e2e-env.sh", to: validScript},
		{file: ".github/scripts/pdp-up.sh", to: validScript},
		{file: e2ePRFile, to: e2ePR},
		// The e2e job goes at the end, after CI's step.
		{
			file: ciYML, from: "ADVISORY_JOBS: \"\"\n        run: .github/scripts/wrap.sh\n",
			to: "ADVISORY_JOBS: \"\"\n        run: .github/scripts/wrap.sh\n" +
				strings.Replace(e2eJob, from, to, 1),
		},
	}
}

// TestCheckE2E checks the rules of the end-to-end jobs: where their secrets may be read, which
// runs select them, and the pull request lane outside the CI workflow.
func TestCheckE2E(t *testing.T) {
	const (
		ciE2E      = ".github/workflows/ci.yml"
		secretRead = "${{ secrets.PERMITIO_SDK_CI_PROJECT_API_KEY }}"
		sameRepo   = "github.event.pull_request.head.repo.full_name == github.repository && " +
			"github.actor != 'dependabot[bot]'"
		laneIf = "      github.event.pull_request.head.repo.full_name == github.repository &&\n" +
			"      github.actor != 'dependabot[bot]'\n"
	)
	inLane := func(from, to string) change { return change{file: e2ePRFile, from: from, to: to} }
	tests := []checkCase{
		{
			name: "an e2e job and the pull request lane", changes: withE2E("", ""),
			wantExit: exitPassed,
			wantStdout: []string{
				"cicheck: checked 2 workflows, 6 jobs, 12 steps and 4 scripts\ncicheck: PASS\n",
			},
		},
		{
			name: "an e2e job whose tests do not check the required tests",
			changes: withE2E("checkgotest\" -require-file tools/e2e/required.txt \\\n",
				"checkgotest\" \\\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":77: job e2e is in E2E_JOBS with the leg pinned, so a " +
					"step of it runs checkgotest with -require-file tools/e2e/required.txt, " +
					"which fails a run that did not run and pass each test of that file\n",
			},
		},
		{
			name: "an e2e job that checks another list of required tests",
			changes: withE2E("-require-file tools/e2e/required.txt",
				"-require-file .github/required-tests.txt"),
			wantExit:   exitFailed,
			wantStdout: []string{"job e2e is in E2E_JOBS with the leg pinned, so a step of it"},
		},
		{
			name: "an e2e job whose checkgotest is only built",
			changes: withE2E("\"$RUNNER_TEMP/checkgotest\" -require-file tools/e2e/required.txt",
				"go -C tools build -o \"$RUNNER_TEMP/checkgotest\" ./cmd/checkgotest && echo "+
					"-require-file tools/e2e/required.txt"),
			wantExit:   exitFailed,
			wantStdout: []string{"job e2e is in E2E_JOBS with the leg pinned, so a step of it"},
		},
		{
			name:     "the e2e job of the leg latest",
			changes:  withE2E("      LEG: pinned\n", "      LEG: latest\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":77: job e2e is the end-to-end job with the pinned PDP, " +
					"which a push to master and a release require, so its env: sets LEG to " +
					"pinned, not latest\n",
			},
		},
		{
			name:     "an e2e job that starts a PDP without a digest",
			changes:  withE2E(pinnedPDP, "permitio/pdp-v2:0.9.16"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":94: job e2e starts the PDP image permitio/pdp-v2:0.9.16" +
					imageRule,
			},
		},
		{
			name: "an e2e job that starts a PDP by its digest without a tag",
			changes: withE2E(pinnedPDP,
				"permitio/pdp-v2@sha256:"+strings.Repeat("0", 64)),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":94: job e2e starts the PDP image permitio/pdp-v2@sha256:" +
					strings.Repeat("0", 64) + imageRule,
			},
		},
		{
			name:     "an e2e job that starts a PDP without an image",
			changes:  withE2E("        env:\n          PDP_IMAGE: "+pinnedPDP+"\n", ""),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":91: job e2e starts the PDP without a PDP_IMAGE; an " +
					"end-to-end job runs a release of the PDP by its tag, pinned by digest: " +
					"<image>:<tag>@sha256:<64 hex digits>\n",
			},
		},
		{
			name: "an e2e job that starts a PDP pinned in the workflow env", wantExit: exitPassed,
			changes: append(withE2E("PDP_IMAGE: "+pinnedPDP,
				"PDP_IMAGE: ${{ env.PDP_TAG }}@${{env.PDP_DIGEST}}"),
				inCI("  WEEKLY_CRON: \"0 1 * * 1\"\n", "  WEEKLY_CRON: \"0 1 * * 1\"\n"+
					"  PDP_TAG: permitio/pdp-v2:0.9.16\n  PDP_DIGEST: sha256:"+
					strings.Repeat("0", 64)+"\n")),
		},
		{
			name: "an e2e job that starts a PDP of the workflow env without a digest",
			changes: append(withE2E("PDP_IMAGE: "+pinnedPDP, "PDP_IMAGE: ${{ env.PDP_TAG }}"),
				inCI("  WEEKLY_CRON: \"0 1 * * 1\"\n", "  WEEKLY_CRON: \"0 1 * * 1\"\n"+
					"  PDP_TAG: permitio/pdp-v2:0.9.16\n")),
			wantExit:   exitFailed,
			wantStdout: []string{"job e2e starts the PDP image permitio/pdp-v2:0.9.16" + imageRule},
		},
		{
			name: "an e2e job that starts a PDP of a variable the env does not set",
			changes: withE2E("PDP_IMAGE: "+pinnedPDP,
				"PDP_IMAGE: ${{ env.PDP_TAG }}@sha256:"+strings.Repeat("0", 64)),
			wantExit:   exitFailed,
			wantStdout: []string{"job e2e starts the PDP image ${{ env.PDP_TAG }}@sha256:"},
		},
		{
			name: "an e2e job that runs pdp-up.sh without a command", wantExit: exitPassed,
			changes: withE2E("run: .github/scripts/pdp-up.sh up", "run: .github/scripts/pdp-up.sh"),
		},
		{
			name:     "the pinned e2e job in ADVISORY_JOBS",
			changes:  append(withE2E("", ""), inCI(`ADVISORY_JOBS: ""`, "ADVISORY_JOBS: e2e")),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":70: ADVISORY_JOBS names e2e, the end-to-end job with the " +
					"pinned PDP, which a push to master and a release require; only the other " +
					"end-to-end jobs may be advisory\n",
			},
		},
		{
			name: "an e2e job that deletes the environment without always()",
			changes: withE2E("        if: always()\n        continue-on-error: true\n",
				"        continue-on-error: true\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":113: job e2e deletes its scratch environment in a step " +
					"whose if: is not always(), so a failed or cancelled step before it would " +
					"leave the environment behind\n",
			},
		},
		{
			name: "an e2e job that deletes the environment only on success",
			changes: withE2E("        if: always()\n        continue-on-error: true\n",
				"        if: success()\n        continue-on-error: true\n"),
			wantExit:   exitFailed,
			wantStdout: []string{"job e2e deletes its scratch environment in a step whose if:"},
		},
		{
			name:     "an e2e job that never deletes the environment",
			changes:  withE2E(deleteStep, ""),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":77: job e2e creates a scratch environment with " +
					"e2e-env.sh create, so its last step deletes it with scratchenvs delete, " +
					"under if: always()\n",
			},
		},
		{
			name: "an e2e job whose delete step runs the removed e2e-env.sh delete",
			changes: withE2E(deleteStep, "      - name: Delete the scratch environment\n"+
				"        if: always()\n        run: .github/scripts/e2e-env.sh delete pinned\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":77: job e2e creates a scratch environment with " +
					"e2e-env.sh create, so its last step deletes it with scratchenvs delete",
				"cicheck: " + ciE2E + ":113: a step under if: always() runs neither a cleanup " +
					"nor a Slack post, so a cancelled run would still run it; use if: " +
					"!cancelled() instead\n",
				"cicheck: rules that do not hold: 2\n",
			},
		},
		{
			name:     "an e2e job whose delete step may fail the job",
			changes:  withE2E("        continue-on-error: true\n", ""),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":113: job e2e deletes its scratch environment in a step " +
					"without continue-on-error: true; a leak is a warning, which the daily " +
					"sweep follows up, and does not fail the job\n",
			},
		},
		{
			name: "an e2e job whose delete step sets continue-on-error: false",
			changes: withE2E("        continue-on-error: true\n",
				"        continue-on-error: false\n"),
			wantExit:   exitFailed,
			wantStdout: []string{"job e2e deletes its scratch environment in a step without con"},
		},
		{
			name:     "an e2e job whose delete step has no timeout",
			changes:  withE2E("        timeout-minutes: 5\n", ""),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":113: job e2e deletes its scratch environment in a step " +
					"without a timeout-minutes of at least 4, a whole number: scratchenvs gives " +
					"an environment 3 minutes, and the step builds it first\n",
			},
		},
		{
			name:       "an e2e job whose delete step has a timeout of 3 minutes",
			changes:    withE2E("        timeout-minutes: 5\n", "        timeout-minutes: 3\n"),
			wantExit:   exitFailed,
			wantStdout: []string{"without a timeout-minutes of at least 4, a whole number"},
		},
		{
			name:     "an e2e job whose delete step has a timeout of 4 minutes",
			changes:  withE2E("        timeout-minutes: 5\n", "        timeout-minutes: 4\n"),
			wantExit: exitPassed,
		},
		{
			name: "an e2e job whose delete step has a timeout from an expression",
			changes: withE2E("        timeout-minutes: 5\n",
				"        timeout-minutes: ${{ inputs.minutes }}\n"),
			wantExit:   exitFailed,
			wantStdout: []string{"without a timeout-minutes of at least 4, a whole number"},
		},
		{
			name:     "an e2e job whose delete step is not its last",
			changes:  withE2E(specStep+deleteStep, deleteStep+specStep),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":106: job e2e deletes its scratch environment in a step " +
					"that is not its last, so a step after it could still use the environment, " +
					"or create what nothing deletes\n",
			},
		},
		{
			name:     "an e2e job that deletes without its leg",
			changes:  withE2E(deleteCall, "          \"$RUNNER_TEMP/scratchenvs\" delete\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":113: job e2e deletes its scratch environment without " +
					"-leg \"$LEG\", the job's leg, which names the environment\n",
			},
		},
		{
			name: "an e2e job that deletes the environment of another leg",
			changes: withE2E(deleteCall,
				"          \"$RUNNER_TEMP/scratchenvs\" delete -leg \"$LEG\" -leg latest\n"),
			wantExit:   exitFailed,
			wantStdout: []string{"job e2e deletes its scratch environment without -leg \"$LEG\""},
		},
		{
			name: "an e2e job that deletes with go run and its leg by name",
			changes: withE2E(deleteCall,
				"          go -C tools run ./cmd/scratchenvs delete -leg=pinned -summary s\n"),
			wantExit: exitPassed,
		},
		{
			name:     "an e2e job that does not check the PDP's spec",
			changes:  withE2E(specStep, ""),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":77: job e2e starts the PDP container, so a step after " +
					"the one that starts it runs specsnap -check-pdp with the if: " +
					"!cancelled() && steps.<id>.outcome == 'success', where <id> is that step's " +
					"id:, which compares the PDP's spec with tools/specs/pdp-container.json; on " +
					"a leg other than latest, the command passes -image and has no shell " +
					"operator, so that a difference fails the job\n",
			},
		},
		{
			name:     "an e2e job that only reports a difference of the PDP's spec",
			changes:  withE2E(specCall, candidateSpecCall),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":77: job e2e starts the PDP container, so a step after " +
					"the one that starts it runs specsnap -check-pdp",
			},
		},
		{
			name: "an e2e job that ignores the exit code of the check of the PDP's spec",
			changes: withE2E("-image \"$PDP_IMAGE\"\n",
				"-image \"$PDP_IMAGE\" || true\n"),
			wantExit:   exitFailed,
			wantStdout: []string{"job e2e starts the PDP container, so a step after the one"},
		},
		{
			name:       "an e2e job that checks the PDP's spec without its image",
			changes:    withE2E(" -image \"$PDP_IMAGE\"\n", "\n"),
			wantExit:   exitFailed,
			wantStdout: []string{"job e2e starts the PDP container, so a step after the one"},
		},
		{
			name: "an e2e job that checks the PDP's spec before it starts the PDP",
			changes: append(withE2E("      - name: Start the PDP\n",
				specStep+"      - name: Start the PDP\n"),
				inCI(specStep+"      - name: Delete", "      - name: Delete")),
			wantExit:   exitFailed,
			wantStdout: []string{"job e2e starts the PDP container, so a step after the one"},
		},
		{
			name: "an e2e job that checks the PDP's spec only when the tests pass",
			changes: withE2E("if: ${{ !cancelled() && steps.pdp.outcome",
				"if: ${{ steps.pdp.outcome"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":106: job e2e checks the PDP's spec in a step whose if: " +
					"is not !cancelled() && steps.<id>.outcome == 'success', where <id> is the " +
					"id: of the step that starts the PDP, \"pdp\", so the check would not run " +
					"when the tests fail, or would run without a PDP\n",
			},
		},
		{
			name:     "an e2e job that checks the PDP's spec after another step's outcome",
			changes:  withE2E("steps.pdp.outcome", "steps.tests.outcome"),
			wantExit: exitFailed,
			wantStdout: []string{
				"job e2e checks the PDP's spec in a step whose if: is not !cancelled() && " +
					"steps.<id>.outcome == 'success', where <id> is the id: of the step that " +
					"starts the PDP, \"pdp\"",
			},
		},
		{
			name:     "an e2e job that starts the PDP in a step without an id",
			changes:  withE2E("        id: pdp\n", ""),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":105: job e2e checks the PDP's spec in a step whose if: " +
					"is not !cancelled() && steps.<id>.outcome == 'success', where <id> is the " +
					"id: of the step that starts the PDP, \"\", so",
			},
		},
		{
			name:    "an e2e job reading the secret outside the integration environment",
			changes: withE2E("    environment: integration\n", ""), wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":88: job e2e reads the secret " +
					"PERMITIO_SDK_CI_PROJECT_API_KEY outside the integration environment; give " +
					"it environment: integration",
			},
		},
		{
			name:     "an e2e job in another environment",
			changes:  withE2E("environment: integration", "environment: production"),
			wantExit: exitFailed,
			wantStdout: []string{
				"job e2e reads the secret PERMITIO_SDK_CI_PROJECT_API_KEY outside the " +
					"integration environment",
			},
		},
		{
			name: "an e2e job whose environment is a mapping", wantExit: exitPassed,
			changes: withE2E("environment: integration",
				"environment:\n      name: integration\n      url: https://example.com"),
		},
		{
			name: "an e2e job with the if: of the pull request checks",
			changes: withE2E("      (!inputs.mode && github.event_name == 'push') || "+
				"inputs.mode == 'e2e'\n      || inputs.mode == 'release'\n",
				"      (!inputs.mode && (github.event_name == 'pull_request' || "+
					"github.event_name == 'push'))\n      || inputs.mode == 'pr' || "+
					"inputs.mode == 'release'\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":77: job e2e is in E2E_JOBS, so its if: must be " +
					"(!inputs.mode && github.event_name == 'push') || inputs.mode == 'e2e' || " +
					"inputs.mode == 'release'\n",
			},
		},
		{
			name:     "a job in the integration environment outside E2E_JOBS",
			changes:  append(withE2E("", ""), inCI("E2E_JOBS: e2e", `E2E_JOBS: ""`)),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":77: job e2e runs in the integration environment, so " +
					"list it in E2E_JOBS, whose if: keeps it off this workflow's pull requests",
			},
		},
		{
			name:     "E2E_JOBS with a job CI does not need",
			changes:  append(withE2E("", ""), inCI("E2E_JOBS: e2e", "E2E_JOBS: e2e lint")),
			wantExit: exitFailed,
			wantStdout: []string{"cicheck: " + ciE2E + ":70: E2E_JOBS names lint, which CI " +
				"does not need\n"},
		},
		{
			name: "another secret in the integration environment",
			changes: withE2E(secretRead, secretRead+"\n          WEBHOOK: "+
				"${{ secrets.PERMITIO_RND_SLACK_WEBHOOK_URL }}"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":90: job e2e runs in the integration environment and " +
					"reads the secret PERMITIO_RND_SLACK_WEBHOOK_URL; read only the secret " +
					"PERMITIO_SDK_CI_PROJECT_API_KEY there\n",
			},
		},
		{
			name: "the v1 lane's API key",
			changes: withE2E(secretRead, secretRead+"\n          V1: "+
				"${{ secrets.PERMIT_API_KEY }}"),
			wantExit: exitFailed,
			wantStdout: []string{
				"job e2e reads secrets.PERMIT_API_KEY, which no workflow may read: only the v1 " +
					"lane reads it",
			},
		},
		{
			name: "the v1 lane's environment as a variable in another job",
			changes: []change{inCI("GO_VERSION: ${{ env[matrix.go] }}",
				"GO_VERSION: ${{ env[matrix.go] }}\n          ENV: ${{ vars.PERMIT_ENV }}")},
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":43: job test reads vars.PERMIT_ENV, which no workflow " +
					"may read: only the v1 lane reads it",
			},
		},
		{
			name: "the secret in brackets in a job without an environment",
			changes: []change{inCI("GO_VERSION: ${{ env[matrix.go] }}",
				"GO_VERSION: ${{ env[matrix.go] }}\n          KEY: "+
					"${{ secrets[ 'PERMITIO_SDK_CI_PROJECT_API_KEY' ] }}")},
			wantExit: exitFailed,
			wantStdout: []string{
				"job test reads the secret PERMITIO_SDK_CI_PROJECT_API_KEY outside the " +
					"integration environment",
			},
		},
		{
			name: "the secret after another read in one value",
			changes: []change{inCI("GO_VERSION: ${{ env[matrix.go] }}",
				"GO_VERSION: ${{ env[matrix.go] }}\n          KEY: "+
					"${{ vars.NAME }}-${{ secrets.PERMITIO_SDK_CI_PROJECT_API_KEY }}")},
			wantExit: exitFailed,
			wantStdout: []string{
				"job test reads the secret PERMITIO_SDK_CI_PROJECT_API_KEY outside the " +
					"integration environment",
			},
		},
		{
			name: "the workflow's env reads the secret of the e2e jobs",
			changes: append(withE2E("", ""), inCI("  WEEKLY_CRON: \"0 1 * * 1\"\n",
				"  WEEKLY_CRON: \"0 1 * * 1\"\n  LEAK: "+secretRead+"\n")),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":20: the workflow's env: reads the secret " +
					"PERMITIO_SDK_CI_PROJECT_API_KEY, which would reach every job of the " +
					"workflow; read it in the env of a step of a job in the integration " +
					"environment\n",
			},
		},
		{
			name: "the workflow's env reads the v1 lane's environment",
			changes: []change{inCI("  WEEKLY_CRON: \"0 1 * * 1\"\n",
				"  WEEKLY_CRON: \"0 1 * * 1\"\n  V1: ${{ vars.PERMIT_ENV }}\n")},
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":20: the workflow's env: reads vars.PERMIT_ENV, which no " +
					"workflow may read: only the v1 lane reads it\n",
			},
		},
		{
			name: "the workflow's on: reads the v1 lane's API key",
			changes: []change{inCI("        options: [pr, weekly]\n",
				"        options: [pr, weekly]\n        default: ${{ secrets.PERMIT_API_KEY }}\n")},
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":13: the workflow's on: reads secrets.PERMIT_API_KEY, " +
					"which no workflow may read: only the v1 lane reads it\n",
			},
		},
		{
			name: "the pull request lane without the same-repo condition",
			changes: append(withE2E("", ""), inLane(laneIf,
				"      github.actor != 'dependabot[bot]'\n")),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + e2ePRFile + ":8: job e2e of the pull request lane can read " +
					"secrets, so its if: must be " + sameRepo + "; a pull request from a fork, " +
					"or a run that Dependabot triggered, gets no secrets\n",
			},
		},
		{
			name: "the pull request lane calls CI in the mode pr",
			changes: append(withE2E("", ""), inLane("      mode: e2e\n",
				"      mode: pr\n")),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + e2ePRFile + ":8: job e2e of the pull request lane calls " +
					"./.github/workflows/ci.yml with mode: pr; pass mode: e2e, so that the " +
					"called run is the end-to-end jobs\n",
			},
		},
		{
			name: "the pull request lane calls CI without a mode",
			changes: append(withE2E("", ""), inLane("    with:\n      mode: e2e\n",
				"")),
			wantExit: exitFailed,
			wantStdout: []string{
				"job e2e of the pull request lane calls ./.github/workflows/ci.yml with mode: ;",
			},
		},
		{
			name:       "the pull request lane without an if:",
			changes:    append(withE2E("", ""), inLane("    if: >-\n"+laneIf, "")),
			wantExit:   exitFailed,
			wantStdout: []string{"job e2e of the pull request lane can read secrets"},
		},
		{
			name: "a job of the lane in an environment",
			changes: append(withE2E("", ""), inLane("    timeout-minutes: 5\n",
				"    timeout-minutes: 5\n    environment: integration\n")),
			wantExit:   exitFailed,
			wantStdout: []string{"job skipped of the pull request lane can read secrets"},
		},
		{
			name: "a job of the lane that reads a secret",
			changes: append(withE2E("", ""), inLane("      - run: .github/scripts/wrap.sh\n",
				"      - run: .github/scripts/wrap.sh\n        env:\n          TOKEN: "+
					"${{ secrets.ANY }}\n")),
			wantExit:   exitFailed,
			wantStdout: []string{"job skipped of the pull request lane can read secrets"},
		},
		{
			name: "a call that does not grant a permission the called workflow asks for",
			changes: append(withE2E("", ""), inCI("    timeout-minutes: 10\n    strategy:",
				"    timeout-minutes: 10\n    permissions:\n      contents: read\n"+
					"      pull-requests: write\n    strategy:")),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + e2ePRFile + ":8: job e2e calls ./.github/workflows/ci.yml, whose " +
					"job test asks for contents: read, which job e2e does not grant; GitHub " +
					"refuses to start the call\n",
				"job test asks for pull-requests: write, which job e2e does not grant",
			},
		},
		{
			name: "a call that grants less than the called workflow asks for",
			changes: append(withE2E("", ""),
				inCI("    timeout-minutes: 10\n    strategy:", "    timeout-minutes: 10\n"+
					"    permissions:\n      pull-requests: write\n    strategy:"),
				inLane("      mode: e2e\n", "      mode: e2e\n    permissions:\n"+
					"      pull-requests: read\n")),
			wantExit:   exitFailed,
			wantStdout: []string{"job test asks for pull-requests: write, which job e2e does not"},
		},
		{
			name: "a call that grants what the called workflow asks for", wantExit: exitPassed,
			changes: append(withE2E("", ""),
				inCI("    timeout-minutes: 10\n    strategy:", "    timeout-minutes: 10\n"+
					"    permissions:\n      contents: read\n      checks: read\n    strategy:"),
				inLane("      mode: e2e\n", "      mode: e2e\n    permissions:\n"+
					"      contents: write\n      checks: read\n")),
		},
		{
			name: "a release workflow that grants what CI asks for", wantExit: exitPassed,
			changes: withRelease(releaseCall + "      pull-requests: write\n"),
		},
		{
			name:     "a release workflow that does not grant a permission CI asks for",
			changes:  withRelease(releaseCall),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + releaseFile + ":7: job gates calls ./.github/workflows/ci.yml, " +
					"whose job test asks for pull-requests: write, which job gates does not " +
					"grant; GitHub refuses to start the call\n",
			},
		},
		{
			name: "a workflow that grants everything to the call", wantExit: exitPassed,
			changes: append(withE2E("", ""),
				inCI("    timeout-minutes: 10\n    strategy:", "    timeout-minutes: 10\n"+
					"    permissions:\n      pull-requests: write\n    strategy:"),
				inLane("permissions: {}\n", "permissions: write-all\n")),
		},
		{
			name: "a workflow that grants only reads to the call",
			changes: append(withE2E("", ""),
				inCI("    timeout-minutes: 10\n    strategy:", "    timeout-minutes: 10\n"+
					"    permissions:\n      pull-requests: write\n    strategy:"),
				inLane("permissions: {}\n", "permissions: read-all\n")),
			wantExit:   exitFailed,
			wantStdout: []string{"job test asks for pull-requests: write, which job e2e does not"},
		},
		{
			name: "a call of a workflow that does not exist",
			changes: append(withE2E("", ""), inLane("uses: ./.github/workflows/ci.yml",
				"uses: ./.github/workflows/gone.yml")),
			wantExit: exitFailed,
			wantStdout: []string{
				"job e2e calls ./.github/workflows/gone.yml, but the workflows directory holds " +
					"no such workflow\n",
			},
		},
		{
			name: "another workflow on pull requests",
			changes: []change{{
				file: ".github/workflows/lint.yml",
				to: "on: [pull_request, push]\njobs:\n  lint:\n    runs-on: ubuntu-24.04\n" +
					"    timeout-minutes: 5\n    steps:\n      - run: .github/scripts/wrap.sh\n",
			}},
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: .github/workflows/lint.yml: runs on pull_request outside the CI " +
					"workflow, so outside the check the ruleset requires; check pull requests " +
					"in the CI workflow, or list this workflow in cicheck's pullRequestLanes\n",
			},
		},
		{
			name: "another workflow on pull_request as a mapping key",
			changes: []change{{
				file: ".github/workflows/lint.yml",
				to: "on:\n  pull_request:\n    types: [opened]\njobs:\n  lint:\n" +
					"    runs-on: ubuntu-24.04\n    timeout-minutes: 5\n    steps:\n" +
					"      - run: .github/scripts/wrap.sh\n",
			}},
			wantExit:   exitFailed,
			wantStdout: []string{"lint.yml: runs on pull_request outside the CI workflow"},
		},
		{
			name: "another workflow on a push only", wantExit: exitPassed,
			changes: []change{{
				file: ".github/workflows/lint.yml",
				to: "on: push\njobs:\n  lint:\n    runs-on: ubuntu-24.04\n" +
					"    timeout-minutes: 5\n    steps:\n      - run: .github/scripts/wrap.sh\n",
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			workflows := writeRepository(t, withChanges(t, tt.changes))

			exit, stdout, _ := runCicheck(t, "-workflows", workflows)

			if exit != tt.wantExit {
				t.Errorf("exit = %d, want %d; stdout:\n%s", exit, tt.wantExit, stdout)
			}
			for _, want := range tt.wantStdout {
				if !strings.Contains(stdout, want) {
					t.Errorf("stdout does not contain %q:\n%s", want, stdout)
				}
			}
		})
	}
}

// TestCheckSecrets checks which secrets and variables the workflows read: the key of the CI
// project, an organization secret that reaches every job of the repository, only in the
// end-to-end jobs, and in a call of the CI workflow that runs them, passed there by name; only
// the two Slack webhooks of the organization; and none of the retired settings.
func TestCheckSecrets(t *testing.T) {
	const (
		ciE2E     = ".github/workflows/ci.yml"
		goVersion = "GO_VERSION: ${{ env[matrix.go] }}"
		keyRead   = "${{ secrets.PERMITIO_SDK_CI_PROJECT_API_KEY }}"
		laneCall  = "      mode: e2e\n" + passKey
		otherFile = ".github/workflows/other.yml"
		calledYML = ".github/workflows/called.yml"
		called    = "on:\n  workflow_call:\npermissions: {}\njobs:\n  x:\n" +
			"    runs-on: ubuntu-24.04\n    timeout-minutes: 5\n    steps:\n" +
			"      - run: .github/scripts/wrap.sh\n"
		caller = "on: push\npermissions: {}\njobs:\n  call:\n" +
			"    uses: ./.github/workflows/called.yml\n"
	)
	inTest := func(line string) change {
		return inCI(goVersion, goVersion+"\n          "+line)
	}
	inLane := func(from, to string) change { return change{file: e2ePRFile, from: from, to: to} }
	retired := func(read, reason string) string {
		return "cicheck: " + ciE2E + ":43: job test reads " + read + ", which no workflow " +
			"may read: " + reason + "\n"
	}
	lowerKey := "job test reads the secret PERMITIO_SDK_CI_PROJECT_API_KEY outside the " +
		"integration environment"
	tests := []checkCase{
		{
			name:       "the key in lower case in a job that is not an end-to-end job",
			changes:    []change{inTest("KEY: ${{ secrets.permitio_sdk_ci_project_api_key }}")},
			wantExit:   exitFailed,
			wantStdout: []string{"cicheck: " + ciE2E + ":43: " + lowerKey},
		},
		{
			name:       "the key in lower case by index",
			changes:    []change{inTest("KEY: ${{ secrets['permitio_sdk_ci_project_api_key'] }}")},
			wantExit:   exitFailed,
			wantStdout: []string{"cicheck: " + ciE2E + ":43: " + lowerKey},
		},
		{
			name:       "the key under the context in upper case",
			changes:    []change{inTest("KEY: ${{ SECRETS.PERMITIO_SDK_CI_PROJECT_API_KEY }}")},
			wantExit:   exitFailed,
			wantStdout: []string{"cicheck: " + ciE2E + ":43: " + lowerKey},
		},
		{
			name: "the support channel's webhook in lower case", changes: []change{
				inTest("HOOK: ${{ secrets.permitio_support_github_slack_webhook_url }}"),
			},
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":43: job test reads the secret " +
					"PERMITIO_SUPPORT_GITHUB_SLACK_WEBHOOK_URL; the only Slack and webhook",
			},
		},
		{
			name:     "the R&D channel's old webhook in lower case",
			changes:  []change{inTest("HOOK: ${{ secrets.slack_webhook_url }}")},
			wantExit: exitFailed,
			wantStdout: []string{retired("secrets.SLACK_WEBHOOK_URL",
				"read the organization secret PERMITIO_RND_SLACK_WEBHOOK_URL")},
		},
		{
			name:     "the project as a variable in lower case",
			changes:  []change{inTest("PROJECT: ${{ vars.permit_project }}")},
			wantExit: exitFailed,
			wantStdout: []string{retired("vars.PERMIT_PROJECT", "the end-to-end jobs read the "+
				"project from the scope of the secret PERMITIO_SDK_CI_PROJECT_API_KEY")},
		},
		{
			name: "a call of another workflow with the key in lower case",
			changes: []change{
				{file: calledYML, to: called},
				{file: otherFile, to: caller + "    secrets:\n      KEY: " +
					"${{ secrets.permitio_sdk_ci_project_api_key }}\n"},
			},
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + otherFile + ":4: job call passes the secret " +
					"PERMITIO_SDK_CI_PROJECT_API_KEY to ./.github/workflows/called.yml",
			},
		},
		{
			name: "the pull request lane passes the key in lower case", wantExit: exitPassed,
			changes: append(withE2E("", ""), inLane(passKey, "    secrets:\n"+
				"      permitio_sdk_ci_project_api_key: "+
				"${{ secrets['permitio_sdk_ci_project_api_key'] }}\n")),
		},
		{
			name: "the key in the env of the e2e job",
			changes: withE2E("    env:\n      LEG: pinned\n",
				"    env:\n      LEG: pinned\n      KEY: "+keyRead+"\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":86: job e2e reads the secret " +
					"PERMITIO_SDK_CI_PROJECT_API_KEY in its env:; read it only in the env: of a " +
					"step that calls the Permit API, so that only that step gets it\n",
			},
		},
		{
			name: "the key in an input of a step of the e2e job",
			changes: withE2E("        run: .github/scripts/e2e-env.sh create pinned\n",
				"        run: .github/scripts/e2e-env.sh create pinned\n"+
					"      - uses: ./.github/actions/setup\n        with:\n          key: "+
					keyRead+"\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"job e2e reads the secret PERMITIO_SDK_CI_PROJECT_API_KEY in the with: of a " +
					"step; read it only in the env: of a step",
			},
		},
		{
			name: "the R&D channel's old webhook", changes: []change{
				inTest("HOOK: ${{ secrets.SLACK_WEBHOOK_URL }}"),
			},
			wantExit: exitFailed,
			wantStdout: []string{retired("secrets.SLACK_WEBHOOK_URL",
				"read the organization secret PERMITIO_RND_SLACK_WEBHOOK_URL")},
		},
		{
			name: "the security channel's old webhook", changes: []change{
				inTest("HOOK: ${{ secrets.SECURITY_SLACK_WEBHOOK_URL }}"),
			},
			wantExit: exitFailed,
			wantStdout: []string{retired("secrets.SECURITY_SLACK_WEBHOOK_URL",
				"read the organization secret PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL")},
		},
		{
			name: "the old key of the end-to-end jobs as a secret",
			changes: append(withE2E(keyRead, "${{ secrets.PERMIT_E2E_PROJECT_KEY }}"),
				inTest("KEY: ${{ secrets.PERMIT_E2E_PROJECT_KEY }}")),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":90: job e2e reads secrets.PERMIT_E2E_PROJECT_KEY, which " +
					"no workflow may read: the end-to-end jobs read the organization secret " +
					"PERMITIO_SDK_CI_PROJECT_API_KEY\n",
				retired("secrets.PERMIT_E2E_PROJECT_KEY", "the end-to-end jobs read the "+
					"organization secret PERMITIO_SDK_CI_PROJECT_API_KEY"),
			},
		},
		{
			name:     "the project as a variable",
			changes:  []change{inTest("PROJECT: ${{ vars.PERMIT_PROJECT }}")},
			wantExit: exitFailed,
			wantStdout: []string{retired("vars.PERMIT_PROJECT", "the end-to-end jobs read the "+
				"project from the scope of the secret PERMITIO_SDK_CI_PROJECT_API_KEY")},
		},
		{
			name: "the workflow's env reads the old webhook",
			changes: []change{inCI("  WEEKLY_CRON: \"0 1 * * 1\"\n",
				"  WEEKLY_CRON: \"0 1 * * 1\"\n  HOOK: ${{ secrets.SLACK_WEBHOOK_URL }}\n")},
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":20: the workflow's env: reads secrets.SLACK_WEBHOOK_URL, " +
					"which no workflow may read: read the organization secret " +
					"PERMITIO_RND_SLACK_WEBHOOK_URL\n",
			},
		},
		{
			name: "the support channel's webhook", changes: []change{
				inTest("HOOK: ${{ secrets.PERMITIO_SUPPORT_GITHUB_SLACK_WEBHOOK_URL }}"),
			},
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":43: job test reads the secret " +
					"PERMITIO_SUPPORT_GITHUB_SLACK_WEBHOOK_URL; the only Slack and webhook " +
					"secrets that a workflow reads are PERMITIO_RND_SLACK_WEBHOOK_URL, of the " +
					"R&D channel, and PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL, of the " +
					"security channel\n",
			},
		},
		{
			name:       "another webhook",
			changes:    []change{inTest("HOOK: ${{ secrets.DEPLOY_WEBHOOK }}")},
			wantExit:   exitFailed,
			wantStdout: []string{"job test reads the secret DEPLOY_WEBHOOK; the only Slack and"},
		},
		{
			name: "another Slack secret in the workflow's on:",
			changes: []change{inCI("        options: [pr, weekly]\n",
				"        options: [pr, weekly]\n        default: ${{ secrets.SLACK_TOKEN }}\n")},
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + ciE2E + ":13: the workflow's on: reads the secret SLACK_TOKEN; " +
					"the only Slack and webhook secrets that a workflow reads are",
			},
		},
		{
			name: "the two webhooks of the organization", wantExit: exitPassed,
			changes: []change{inTest("RND: ${{ secrets.PERMITIO_RND_SLACK_WEBHOOK_URL }}\n" +
				"          SECURITY: ${{ secrets.PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL }}")},
		},
		{
			name: "a job of another workflow in the integration environment reads the key",
			changes: append(withE2E("", ""), change{
				file: otherFile,
				to: "on: push\npermissions: {}\njobs:\n  leak:\n    runs-on: ubuntu-24.04\n" +
					"    timeout-minutes: 5\n    environment: integration\n    steps:\n" +
					"      - env:\n          KEY: " + keyRead + "\n" +
					"        run: .github/scripts/wrap.sh\n",
			}),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + otherFile + ":10: job leak reads the secret " +
					"PERMITIO_SDK_CI_PROJECT_API_KEY, but it is not an end-to-end job, one that " +
					"E2E_JOBS of the CI workflow names; an organization secret reaches every job " +
					"of the repository, so only the end-to-end jobs may read it\n",
			},
		},
		{
			name: "a call of CI passes the key as an input",
			changes: append(withE2E("", ""), inLane("      mode: e2e\n",
				"      mode: e2e\n      key: "+keyRead+"\n")),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + e2ePRFile + ":15: job e2e reads the secret " +
					"PERMITIO_SDK_CI_PROJECT_API_KEY in its with:; pass " +
					"PERMITIO_SDK_CI_PROJECT_API_KEY under secrets:, not as an input\n",
			},
		},
		{
			name:     "the pull request lane without the key",
			changes:  append(withE2E("", ""), inLane(laneCall, "      mode: e2e\n")),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + e2ePRFile + ":8: job e2e calls ./.github/workflows/ci.yml in the " +
					"mode e2e without the secret PERMITIO_SDK_CI_PROJECT_API_KEY; a called " +
					"workflow gets only the secrets that its caller passes, so its end-to-end " +
					"jobs would have no key: pass PERMITIO_SDK_CI_PROJECT_API_KEY: " +
					"${{ secrets.PERMITIO_SDK_CI_PROJECT_API_KEY }}\n",
			},
		},
		{
			name: "the pull request lane passes every secret",
			changes: append(withE2E("", ""), inLane(laneCall,
				"      mode: e2e\n    secrets: inherit\n")),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + e2ePRFile + ":8: job e2e passes secrets: inherit to " +
					"./.github/workflows/ci.yml, which gives each of its jobs every secret, the " +
					"key of the CI project too; pass the secrets that it needs by name\n",
			},
		},
		{
			name: "the pull request lane passes a webhook too",
			changes: append(withE2E("", ""), inLane(laneCall, laneCall+
				"      HOOK: ${{ secrets.PERMITIO_RND_SLACK_WEBHOOK_URL }}\n")),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + e2ePRFile + ":17: job e2e passes the secret HOOK to " +
					"./.github/workflows/ci.yml; a call of the CI workflow passes only " +
					"PERMITIO_SDK_CI_PROJECT_API_KEY\n",
			},
		},
		{
			name: "the pull request lane passes another secret as the key",
			changes: append(withE2E("", ""), inLane(passKey, "    secrets:\n"+
				"      PERMITIO_SDK_CI_PROJECT_API_KEY: ${{ secrets.OTHER_KEY }}\n")),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + e2ePRFile + ":16: job e2e passes PERMITIO_SDK_CI_PROJECT_API_KEY " +
					"to ./.github/workflows/ci.yml as \"${{ secrets.OTHER_KEY }}\"; pass " +
					"${{ secrets.PERMITIO_SDK_CI_PROJECT_API_KEY }}\n",
			},
		},
		{
			name: "a release without the key",
			changes: withRelease(strings.Replace(releaseCall, passKey, "", 1) +
				"      pull-requests: write\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + releaseFile + ":7: job gates calls ./.github/workflows/ci.yml in " +
					"the mode release without the secret PERMITIO_SDK_CI_PROJECT_API_KEY",
			},
		},
		{
			name: "a call of CI in the mode pr with the key",
			changes: withRelease(strings.Replace(releaseCall, "mode: release", "mode: pr", 1) +
				"      pull-requests: write\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + releaseFile + ":7: job gates passes the secret " +
					"PERMITIO_SDK_CI_PROJECT_API_KEY to ./.github/workflows/ci.yml in the mode " +
					"pr, which runs no end-to-end job; pass it only in the modes e2e and release\n",
			},
		},
		{
			name: "a call of another workflow with the key",
			changes: []change{
				{file: calledYML, to: called},
				{file: otherFile, to: caller + "    secrets:\n      KEY: " + keyRead + "\n"},
			},
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + otherFile + ":4: job call passes the secret " +
					"PERMITIO_SDK_CI_PROJECT_API_KEY to ./.github/workflows/called.yml; only the " +
					"end-to-end jobs of the CI workflow read it\n",
			},
		},
		{
			name: "a call of another workflow with every secret",
			changes: []change{
				{file: calledYML, to: called},
				{file: otherFile, to: caller + "    secrets: inherit\n"},
			},
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: " + otherFile + ":4: job call passes secrets: inherit to " +
					"./.github/workflows/called.yml",
			},
		},
		{
			name: "a call of another workflow with a webhook", wantExit: exitPassed,
			changes: []change{
				{file: calledYML, to: called},
				{file: otherFile, to: caller + "    secrets:\n      HOOK: >-\n" +
					"        ${{ secrets.PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL }}\n"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			workflows := writeRepository(t, withChanges(t, tt.changes))

			exit, stdout, _ := runCicheck(t, "-workflows", workflows)

			if exit != tt.wantExit {
				t.Errorf("exit = %d, want %d; stdout:\n%s", exit, tt.wantExit, stdout)
			}
			for _, want := range tt.wantStdout {
				if !strings.Contains(stdout, want) {
					t.Errorf("stdout does not contain %q:\n%s", want, stdout)
				}
			}
		})
	}
}

// stopRun is the start of a run: that stops workflow commands, in a step of a job of ci.yml.
const stopRun = "          token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \\n')\n" +
	"          echo \"::stop-commands::$token\"\n" +
	"          trap 'echo \"::$token::\"' EXIT\n"

// advisoryLegStart is the start of an advisory end-to-end job up to its env: the if: of the
// end-to-end jobs, and the integration environment without a deployment.
const advisoryLegStart = e2eIfLines +
	"    runs-on: ubuntu-24.04\n    timeout-minutes: 30\n" +
	"    environment:\n      name: integration\n      deployment: false\n"

// createStep creates the scratch environment of a job's leg.
const createStep = "      - name: Create the scratch environment\n        env:\n" +
	"          PERMIT_E2E_PROJECT_KEY: ${{ secrets.PERMITIO_SDK_CI_PROJECT_API_KEY }}\n" +
	"        run: .github/scripts/e2e-env.sh create \"$LEG\"\n"

// uploadStep uploads the request record of an end-to-end job.
const uploadStep = "      - name: Upload the request record\n" +
	"        uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9  # v7.0.2\n" +
	"        with:\n          name: e2e-record\n          path: e2e-record.jsonl\n"

// e2eLatestJob is the advisory leg latest, which follows every rule: the candidate release of the
// PDP container by its tag, pinned by digest, its tests run against it and checked against
// tools/e2e/required.txt, and its spec checked.
const e2eLatestJob = "  e2e-latest:\n" + advisoryLegStart +
	"    env:\n      LEG: latest\n    steps:\n" + createStep +
	"      - name: Start the PDP\n        id: pdp\n        env:\n" +
	"          PDP_IMAGE: " + candidatePDP + "\n" +
	"        run: .github/scripts/pdp-up.sh up\n" +
	"      - name: Run the end-to-end tests\n" + containerPDPEnv + "        run: |\n" + stopRun +
	goTestLine +
	"          \"$RUNNER_TEMP/checkgotest\" -require-file tools/e2e/required.txt e2e.json\n" +
	candidateSpecStep + deleteStep

// cloudPDPEnv gives the step that runs the end-to-end tests of the leg cloudpdp the URL of the
// cloud PDP, the origin of the pdp-cloud url of validSpecLock.
const cloudPDPEnv = "        env:\n          PERMIT_PDP_URL: https://cloudpdp.api.permit.io\n"

// e2eCloudJob is the advisory leg cloudpdp, which follows every rule: no PDP container, its
// tests run against the cloud PDP and checked against tools/e2e/required-cloudpdp.txt.
const e2eCloudJob = "  e2e-cloudpdp:\n" + advisoryLegStart +
	"    env:\n      LEG: cloudpdp\n    steps:\n" + createStep +
	"      - name: Run the end-to-end tests\n" + cloudPDPEnv + "        run: |\n" + stopRun +
	goTestLine +
	"          \"$RUNNER_TEMP/checkgotest\" -require-file tools/e2e/required-cloudpdp.txt " +
	"e2e.json\n" + deleteStep

// The ids of the advisory legs' jobs.
const (
	latestJob = "e2e-latest"
	cloudJob  = "e2e-cloudpdp"
)

// withLegs returns the changes that add the e2e job and the advisory legs latest and cloudpdp
// to ci.yml, with from replaced with to in the job job, one of latestJob and cloudJob, or in
// neither when from is empty.
func withLegs(t *testing.T, job, from, to string) []change {
	t.Helper()
	jobs := map[string]string{latestJob: e2eLatestJob, cloudJob: e2eCloudJob}
	if from != "" {
		if !strings.Contains(jobs[job], from) {
			t.Fatalf("job %s has no %q", job, from)
		}
		jobs[job] = strings.Replace(jobs[job], from, to, 1)
	}
	return append(withE2E("", ""),
		inCI("needs: [test, weekly, e2e]",
			"needs: [test, weekly, e2e, e2e-latest, e2e-cloudpdp]"),
		inCI("EXPECTED_JOBS: 3", "EXPECTED_JOBS: 5"),
		inCI("E2E_JOBS: e2e\n", "E2E_JOBS: e2e e2e-latest e2e-cloudpdp\n"),
		inCI("weekly:test e2e:test", "weekly:test e2e:test e2e-latest:test e2e-cloudpdp:test"),
		inCI(`ADVISORY_JOBS: ""`, "ADVISORY_JOBS: e2e-latest e2e-cloudpdp"),
		inCI(deleteCall, deleteCall+jobs[latestJob]+jobs[cloudJob]))
}

// TestCheckE2ELegs checks the rules of the legs of the end-to-end jobs: each sets its own leg, one
// of pinned, latest and cloudpdp, runs the tests of that leg against the PDP of that leg, checks
// its run against the list of required tests of that leg, deletes its scratch environment under
// always() and reads the secret only in the integration environment; the leg latest starts the
// candidate release of the PDP, by its tag pinned by digest; the leg cloudpdp starts no PDP; and
// an advisory leg makes no deployment. Each case adds the e2e job and the advisory legs to
// ci.yml, with from replaced with to in the job job, and then makes the changes extra.
func TestCheckE2ELegs(t *testing.T) {
	const (
		at         = "cicheck: .github/workflows/ci.yml:"
		cloudList  = "-require-file tools/e2e/required-cloudpdp.txt "
		noDeploy   = "    environment:\n      name: integration\n      deployment: false\n"
		latestPDP  = "PDP_IMAGE: " + candidatePDP
		deleteIf   = "        if: always()\n        continue-on-error: true\n"
		deleteNoIf = "        continue-on-error: true\n"
		testStep   = "      - name: Run the end-to-end tests\n"
		legArg     = "-e2e.leg \"$LEG\""
		cloudURL   = "PERMIT_PDP_URL: https://cloudpdp.api.permit.io"
		cloudMsg   = "job e2e-cloudpdp is in E2E_JOBS with the leg cloudpdp, so a step of " +
			"it runs checkgotest with -require-file tools/e2e/required-cloudpdp.txt, which " +
			"fails a run that did not run and pass each test of that file\n"
		legMsg = "is in E2E_JOBS, so its env: sets LEG to its leg, one of pinned, latest and " +
			"cloudpdp: e2e-env.sh names the job's scratch environment by it, and it picks the " +
			"PDP that the tests call and the list of required tests that the job checks\n"
		legArgMsg = "; pass -e2e.leg \"$LEG\", the job's leg, which picks the scenarios of " +
			"the leg's PDP and the prefix of what the run creates\n"
		cloudPDPMsg = "but the clients of the leg cloudpdp call the cloud PDP, at " +
			"https://cloudpdp.api.permit.io, the origin of the url of pdp-cloud in " +
			"tools/specs/lock.json\n"
		lockMsg = "cicheck: DID NOT RUN: tools/specs/lock.json: the url of pdp-cloud, %q, is " +
			"not an absolute URL such as https://cloudpdp.api.permit.io/openapi.json; cicheck " +
			"checks the PERMIT_PDP_URL of the leg cloudpdp against its origin\n"
		latestMsg   = "job e2e-latest starts the PDP image "
		unpinnedMsg = ", against a PDP other than the pinned one, so ADVISORY_JOBS names it: " +
			"the candidate release of the PDP, or a change of the cloud PDP, must not fail CI\n"
		ones = "1111111111111111111111111111111111111111111111111111111111111111"
		// shortDigest is candidatePDP with a digest of 63 hex digits.
		shortDigest = "permitio/pdp-v2:0.9.17@sha256:" +
			"111111111111111111111111111111111111111111111111111111111111111"
		deployMsg = "is in ADVISORY_JOBS, so it uses the integration environment with " +
			"deployment: false and makes no deployment: a pull request into master needs a " +
			"successful deployment to that environment, which a job that may fail must not " +
			"decide\n"
	)
	tests := []struct {
		name          string
		job, from, to string
		extra         []change
		wantExit      int
		wantStdout    []string
	}{
		{
			name: "the e2e job and the advisory legs", wantExit: exitPassed,
			wantStdout: []string{
				"cicheck: checked 2 workflows, 8 jobs, 20 steps and 4 scripts\ncicheck: PASS\n",
			},
		},
		{
			name: "the cloud leg that checks the list of the PDP container",
			job:  cloudJob, from: cloudList, to: "-require-file tools/e2e/required.txt ",
			wantExit: exitFailed, wantStdout: []string{at + "168: " + cloudMsg},
		},
		{
			name: "the cloud leg without a list of required tests",
			job:  cloudJob, from: cloudList, to: "",
			wantExit: exitFailed, wantStdout: []string{at + "168: " + cloudMsg},
		},
		{
			name: "the latest leg that checks the list of the cloud PDP", job: latestJob,
			from: "-require-file tools/e2e/required.txt",
			to:   "-require-file tools/e2e/required-cloudpdp.txt", wantExit: exitFailed,
			wantStdout: []string{
				at + "122: job e2e-latest is in E2E_JOBS with the leg latest, so a step of it " +
					"runs checkgotest with -require-file tools/e2e/required.txt",
			},
		},
		{
			name: "the pinned job that checks the list of the cloud PDP",
			extra: []change{inCI("-require-file tools/e2e/required.txt \\\n",
				"-require-file tools/e2e/required-cloudpdp.txt \\\n")},
			wantExit: exitFailed,
			wantStdout: []string{
				at + "77: job e2e is in E2E_JOBS with the leg pinned, so a step of it runs " +
					"checkgotest with -require-file tools/e2e/required.txt",
			},
		},
		{
			name: "a leg without LEG",
			job:  cloudJob, from: "    env:\n      LEG: cloudpdp\n", to: "",
			wantExit: exitFailed, wantStdout: []string{at + "168: job e2e-cloudpdp " + legMsg},
		},
		{
			name: "a leg from a matrix",
			job:  cloudJob, from: "LEG: cloudpdp", to: "LEG: ${{ matrix.leg }}",
			wantExit: exitFailed, wantStdout: []string{"job e2e-cloudpdp " + legMsg},
		},
		{
			name: "a leg renamed",
			job:  latestJob, from: "LEG: latest", to: "LEG: newest",
			wantExit: exitFailed, wantStdout: []string{at + "122: job e2e-latest " + legMsg},
		},
		{
			name: "a leg of 17 characters",
			job:  cloudJob, from: "LEG: cloudpdp", to: "LEG: abcdefghijklmnopq",
			wantExit: exitFailed, wantStdout: []string{at + "168: job e2e-cloudpdp " + legMsg},
		},
		{
			name: "two jobs of the leg pinned",
			job:  latestJob, from: "LEG: latest", to: "LEG: pinned", wantExit: exitFailed,
			wantStdout: []string{
				at + "122: job e2e-latest sets LEG to pinned, which job e2e sets too; each leg " +
					"needs a scratch environment of its own, as e2e-env.sh names it by the leg\n",
			},
		},
		{
			name: "the cloud leg's list in quotes", wantExit: exitPassed,
			job: cloudJob, from: cloudList,
			to: "-require-file \"tools/e2e/required-cloudpdp.txt\" ",
		},
		{
			name: "a leg that does not run the end-to-end tests",
			job:  cloudJob, from: goTestLine, to: "", wantExit: exitFailed,
			wantStdout: []string{
				at + "168: job e2e-cloudpdp is in E2E_JOBS with the leg cloudpdp, so a step of " +
					"it runs the end-to-end tests, go test on ./e2e, with -e2e.leg \"$LEG\"\n",
			},
		},
		{
			name: "a leg that runs go test on another package",
			job:  cloudJob, from: "./e2e -args", to: "./cmd/checkgotest -args",
			wantExit: exitFailed,
			wantStdout: []string{
				at + "168: job e2e-cloudpdp is in E2E_JOBS with the leg cloudpdp, so a step of " +
					"it runs the end-to-end tests, go test on ./e2e, with -e2e.leg \"$LEG\"\n",
			},
		},
		{
			name: "a leg's tests without -e2e.leg",
			job:  cloudJob, from: " -args " + legArg, to: "", wantExit: exitFailed,
			wantStdout: []string{
				at + "184: job e2e-cloudpdp runs the end-to-end tests without -e2e.leg, so with " +
					"the leg pinned" + legArgMsg,
			},
		},
		{
			name: "a leg's tests with the leg of another job",
			job:  latestJob, from: legArg, to: "-e2e.leg pinned", wantExit: exitFailed,
			wantStdout: []string{
				at + "143: job e2e-latest runs the end-to-end tests with -e2e.leg pinned" +
					legArgMsg,
			},
		},
		{
			name: "a leg's tests with its leg, then another",
			job:  cloudJob, from: legArg, to: legArg + " -e2e.leg pinned", wantExit: exitFailed,
			wantStdout: []string{"job e2e-cloudpdp runs the end-to-end tests with -e2e.leg pinned"},
		},
		{
			name: "a leg's tests with the leg in single quotes",
			job:  latestJob, from: legArg, to: "-e2e.leg '$LEG'", wantExit: exitFailed,
			wantStdout: []string{"job e2e-latest runs the end-to-end tests with -e2e.leg '$LEG';"},
		},
		{
			name: "a leg's tests with its leg by name", wantExit: exitPassed,
			job: cloudJob, from: legArg, to: "-e2e.leg=cloudpdp",
		},
		{
			name: "the cloud leg calls the PDP container",
			job:  cloudJob, from: cloudURL, to: "PERMIT_PDP_URL: http://127.0.0.1:7766",
			wantExit: exitFailed,
			wantStdout: []string{
				at + "186: job e2e-cloudpdp runs the end-to-end tests with the PERMIT_PDP_URL " +
					"http://127.0.0.1:7766, " + cloudPDPMsg,
			},
		},
		{
			name: "the cloud leg without a PERMIT_PDP_URL",
			job:  cloudJob, from: cloudPDPEnv, to: "", wantExit: exitFailed,
			wantStdout: []string{
				at + "184: job e2e-cloudpdp runs the end-to-end tests without a PERMIT_PDP_URL, " +
					"so the SDK's clients would call its default, http://localhost:7766, " +
					cloudPDPMsg,
			},
		},
		{
			name: "the latest leg calls the cloud PDP",
			job:  latestJob, from: "PERMIT_PDP_URL: http://127.0.0.1:7766", to: cloudURL,
			wantExit: exitFailed,
			wantStdout: []string{
				at + "145: job e2e-latest runs the end-to-end tests with the PERMIT_PDP_URL " +
					"https://cloudpdp.api.permit.io, but the clients of the leg latest call the " +
					"PDP container that pdp-up.sh starts, at http://127.0.0.1:7766\n",
			},
		},
		{
			name: "the cloud leg and a lock of another cloud PDP",
			extra: []change{{
				file: specLock, to: `{"pdp-cloud": {"url": "https://pdp.example.com/spec.json"}}`,
			}},
			wantExit: exitFailed,
			wantStdout: []string{
				at + "186: job e2e-cloudpdp runs the end-to-end tests with the PERMIT_PDP_URL " +
					"https://cloudpdp.api.permit.io, but the clients of the leg cloudpdp call " +
					"the cloud PDP, at https://pdp.example.com, the origin",
			},
		},
		{
			name: "the cloud leg starts the PDP container",
			job:  cloudJob, from: testStep, wantExit: exitFailed,
			to: "      - name: Start the PDP\n        id: pdp\n        env:\n" +
				"          " + latestPDP + "\n        run: .github/scripts/pdp-up.sh up\n" +
				testStep,
			wantStdout: []string{
				at + "184: job e2e-cloudpdp runs the leg cloudpdp, whose clients call the cloud " +
					"PDP, so it starts no PDP container with pdp-up.sh up\n",
			},
		},
		{
			name:       "no lock of the spec snapshots",
			extra:      []change{{file: specLock, remove: true}},
			wantExit:   exitDidNotRun,
			wantStdout: []string{filepath.FromSlash(specLock) + ": no such file or directory\n"},
		},
		{
			name:       "a lock of the spec snapshots that is not JSON",
			extra:      []change{{file: specLock, to: "{\n"}},
			wantExit:   exitDidNotRun,
			wantStdout: []string{"cicheck: DID NOT RUN: tools/specs/lock.json: unexpected end"},
		},
		{
			name: "a lock without the cloud PDP",
			extra: []change{{
				file: specLock, to: `{"pdp-container": {"image": "permitio/pdp-v2:0.9.16"}}`,
			}},
			wantExit:   exitDidNotRun,
			wantStdout: []string{fmt.Sprintf(lockMsg, "")},
		},
		{
			name: "a lock with a relative URL of the cloud PDP",
			extra: []change{{
				file: specLock, to: `{"pdp-cloud": {"url": "cloudpdp.api.permit.io/openapi.json"}}`,
			}},
			wantExit:   exitDidNotRun,
			wantStdout: []string{fmt.Sprintf(lockMsg, "cloudpdp.api.permit.io/openapi.json")},
		},
		{
			name: "the cloud leg reading the secret outside the integration environment",
			job:  cloudJob, from: noDeploy, to: "", wantExit: exitFailed,
			wantStdout: []string{
				at + "179: job e2e-cloudpdp reads the secret PERMITIO_SDK_CI_PROJECT_API_KEY " +
					"outside the integration environment",
			},
		},
		{
			name: "the cloud leg deletes its environment without always()",
			job:  cloudJob, from: deleteIf, to: deleteNoIf, wantExit: exitFailed,
			wantStdout: []string{
				at + "193: job e2e-cloudpdp deletes its scratch environment in a step whose " +
					"if: is not always(), so a failed or cancelled step before it would leave " +
					"the environment behind\n",
			},
		},
		{
			name: "the latest leg deletes its environment only on success",
			job:  latestJob, from: deleteIf, to: "        if: success()\n" + deleteNoIf,
			wantExit:   exitFailed,
			wantStdout: []string{"job e2e-latest deletes its scratch environment in a step"},
		},
		{
			name: "the latest leg by its tag without a digest",
			job:  latestJob, from: latestPDP, to: "PDP_IMAGE: permitio/pdp-v2:0.9.17",
			wantExit:   exitFailed,
			wantStdout: []string{at + "141: " + latestMsg + "permitio/pdp-v2:0.9.17" + imageRule},
		},
		{
			name: "the latest leg by the tag latest",
			job:  latestJob, from: latestPDP, to: "PDP_IMAGE: permitio/pdp-v2:latest",
			wantExit:   exitFailed,
			wantStdout: []string{at + "141: " + latestMsg + "permitio/pdp-v2:latest" + imageRule},
		},
		{
			name: "the latest leg by the tag latest pinned by digest",
			job:  latestJob, from: latestPDP, to: "PDP_IMAGE: " + latestPinned,
			wantExit: exitFailed,
			wantStdout: []string{
				at + "141: " + latestMsg + latestPinned + ", whose tag latest names no " +
					"release; an end-to-end job runs a release of the PDP by its tag, pinned " +
					"by digest\n",
			},
		},
		{
			name: "the latest leg by its digest without a tag",
			job:  latestJob, from: latestPDP, to: "PDP_IMAGE: permitio/pdp-v2@sha256:" + ones,
			wantExit:   exitFailed,
			wantStdout: []string{latestMsg + "permitio/pdp-v2@sha256:" + ones + imageRule},
		},
		{
			name: "the latest leg without a tag or a digest",
			job:  latestJob, from: latestPDP, to: "PDP_IMAGE: permitio/pdp-v2",
			wantExit: exitFailed, wantStdout: []string{latestMsg + "permitio/pdp-v2" + imageRule},
		},
		{
			name: "the latest leg with a short digest",
			job:  latestJob, from: latestPDP, to: "PDP_IMAGE: " + shortDigest,
			wantExit: exitFailed, wantStdout: []string{latestMsg + shortDigest + imageRule},
		},
		{
			name: "the latest leg with an upper-case digest",
			job:  latestJob, from: latestPDP, to: "PDP_IMAGE: permitio/pdp-v2:0.9.17@sha256:" +
				strings.Repeat("A", 64),
			wantExit:   exitFailed,
			wantStdout: []string{latestMsg + "permitio/pdp-v2:0.9.17@sha256:AAAA"},
		},
		{
			name: "the latest leg without a PDP_IMAGE",
			job:  latestJob, from: "        env:\n          " + latestPDP + "\n", to: "",
			wantExit: exitFailed,
			wantStdout: []string{
				at + "138: job e2e-latest starts the PDP without a PDP_IMAGE; an end-to-end job " +
					"runs a release of the PDP by its tag, pinned by digest: " +
					"<image>:<tag>@sha256:<64 hex digits>\n",
			},
		},
		{
			name: "the latest leg's image from the workflow env", wantExit: exitPassed,
			job: latestJob, from: latestPDP,
			to: "PDP_IMAGE: ${{ env.PDP_IMAGE_CANDIDATE_TAG }}@" +
				"${{ env.PDP_IMAGE_CANDIDATE_DIGEST }}",
			extra: []change{inCI("  WEEKLY_CRON: \"0 1 * * 1\"\n",
				"  WEEKLY_CRON: \"0 1 * * 1\"\n  PDP_IMAGE_CANDIDATE_TAG: permitio/pdp-v2:0.9.17\n"+
					"  PDP_IMAGE_CANDIDATE_DIGEST: >-\n    sha256:"+ones+"\n")},
		},
		{
			name: "the latest leg's image from a variable the env does not set",
			job:  latestJob, from: latestPDP, to: "PDP_IMAGE: ${{ env.PDP_IMAGE_CANDIDATE_TAG }}",
			wantExit:   exitFailed,
			wantStdout: []string{latestMsg + "${{ env.PDP_IMAGE_CANDIDATE_TAG }}" + imageRule},
		},
		{
			name: "the latest leg outside ADVISORY_JOBS",
			extra: []change{
				inCI("ADVISORY_JOBS: e2e-latest e2e-cloudpdp", "ADVISORY_JOBS: e2e-cloudpdp"),
			},
			wantExit:   exitFailed,
			wantStdout: []string{at + "122: job e2e-latest runs the leg latest" + unpinnedMsg},
		},
		{
			name: "the cloud leg outside ADVISORY_JOBS",
			extra: []change{
				inCI("ADVISORY_JOBS: e2e-latest e2e-cloudpdp", "ADVISORY_JOBS: e2e-latest"),
			},
			wantExit:   exitFailed,
			wantStdout: []string{at + "168: job e2e-cloudpdp runs the leg cloudpdp" + unpinnedMsg},
		},
		{
			name: "the latest leg without the spec check",
			job:  latestJob, from: candidateSpecStep, to: "", wantExit: exitFailed,
			wantStdout: []string{
				at + "122: job e2e-latest starts the PDP container, so a step after the one " +
					"that starts it runs specsnap -check-pdp",
			},
		},
		{
			name: "the latest leg checks the spec only when the tests pass",
			job:  latestJob, from: "if: ${{ !cancelled() && steps.pdp.outcome",
			to:         "if: ${{ steps.pdp.outcome",
			wantExit:   exitFailed,
			wantStdout: []string{"job e2e-latest checks the PDP's spec in a step whose if: is not"},
		},
		{
			name: "the latest leg fails on a difference of the spec", wantExit: exitPassed,
			job: latestJob, from: candidateSpecCall, to: specCall,
		},
		{
			name: "the cloud leg uploads its request record",
			job:  cloudJob, from: deleteStep, to: uploadStep + deleteStep, wantExit: exitFailed,
			wantStdout: []string{
				at + "193: job e2e-cloudpdp runs the leg cloudpdp, so it uploads no artifact: " +
					"its request record must stay out of the API coverage, as its one request " +
					"to POST /allowed_url gets a 404 from a PDP that does not serve that route\n",
			},
		},
		{
			name: "the latest leg uploads its request record", wantExit: exitPassed,
			job: latestJob, from: deleteStep, to: uploadStep + deleteStep,
		},
		{
			name: "an advisory leg that makes a deployment",
			job:  cloudJob, from: noDeploy, to: "    environment: integration\n",
			wantExit: exitFailed, wantStdout: []string{at + "168: job e2e-cloudpdp " + deployMsg},
		},
		{
			name: "an advisory leg with deployment: true",
			job:  latestJob, from: "deployment: false", to: "deployment: true",
			wantExit: exitFailed, wantStdout: []string{at + "122: job e2e-latest " + deployMsg},
		},
		{
			name: "an advisory leg whose deployment is an expression", job: latestJob,
			from: "deployment: false", to: "deployment: ${{ github.ref_name == 'master' }}",
			wantExit: exitFailed, wantStdout: []string{"job e2e-latest " + deployMsg},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			changes := append(withLegs(t, tt.job, tt.from, tt.to), tt.extra...)
			workflows := writeRepository(t, withChanges(t, changes))

			exit, stdout, _ := runCicheck(t, "-workflows", workflows)

			if exit != tt.wantExit {
				t.Errorf("exit = %d, want %d; stdout:\n%s", exit, tt.wantExit, stdout)
			}
			for _, want := range tt.wantStdout {
				if !strings.Contains(stdout, want) {
					t.Errorf("stdout does not contain %q:\n%s", want, stdout)
				}
			}
		})
	}
}
