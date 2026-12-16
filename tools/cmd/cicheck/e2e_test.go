package main

import (
	_ "embed"
	"strings"
	"testing"
)

// e2eJobs are the end-to-end jobs of the three legs, for the end of ci.yml, and lane is the pull
// request lane that calls them. Both follow every rule.
var (
	//go:embed testdata/e2e-jobs.yml
	e2eJobs string
	//go:embed testdata/e2e-pr.yml
	lane string
)

const (
	laneFile   = ".github/workflows/e2e-pr.yml"
	calledFile = ".github/workflows/called.yml"
	// key is a read of the key of the CI project, the one secret of the end-to-end jobs.
	key = "${{ secrets.PERMITIO_SDK_CI_PROJECT_API_KEY }}"
	// passKey passes the key to a call of the CI workflow.
	passKey = "    secrets:\n      PERMITIO_SDK_CI_PROJECT_API_KEY: " + key + "\n"
	// checks is the list of the jobs that check on a pull request what a scheduled job checks.
	checks = "PULL_REQUEST_CHECKS: weekly:test"
	// testEnv is the last line of the env of a step of the job test of ci.yml.
	testEnv = "          GO_VERSION: ${{ env[matrix.go] }}\n"
)

// withE2E returns the changes that add e2eJobs and the pull request lane, followed by changes.
func withE2E(changes ...change) []change {
	return append([]change{
		{file: ciYML, to: validWorkflow + e2eJobs},
		inCI("needs: [format, test, weekly]",
			"needs: [format, test, weekly, e2e, e2e-latest, e2e-cloudpdp]"),
		inCI("EXPECTED_JOBS: 3", "EXPECTED_JOBS: 6"),
		inCI(`ADVISORY_JOBS: ""`, "E2E_JOBS: e2e e2e-latest e2e-cloudpdp\n"+
			"          ADVISORY_JOBS: e2e-latest e2e-cloudpdp"),
		inCI(checks, checks+" e2e:test e2e-latest:test e2e-cloudpdp:test"),
		inCI(weeklyEnv, weeklyEnv+"  PDP_TAG: permitio/pdp-v2:0.9.17\n"),
		{file: ".github/scripts/e2e-env.sh", to: validScript},
		{file: ".github/scripts/pdp-up.sh", to: validScript},
		{file: laneFile, to: lane},
	}, changes...)
}

// inLane replaces from with to in the pull request lane.
func inLane(from, to string) change {
	return change{file: laneFile, from: from, to: to}
}

// release is a release workflow that calls CI in the mode release, with more after the call.
func release(more string) change {
	return pushWorkflow(releaseYML, "  gates:\n    uses: ./.github/workflows/ci.yml\n"+
		"    with:\n      mode: release\n"+more)
}

// TestCheckE2E checks the rules of the pull request lane outside the CI workflow, and of the jobs
// that call the CI workflow.
func TestCheckE2E(t *testing.T) {
	t.Parallel()
	const (
		laneIf = "if: must be github.event.pull_request.head.repo.full_name == github.repository " +
			"&& github.actor != 'dependabot[bot]'"
		laneCheckMsg = ": the ruleset requires the check e2e / CI"
		laneJobs     = "jobs:\n  e2e:\n"
		shortJob     = "    runs-on: ubuntu-24.04\n    timeout-minutes: 5\n"
		wrapStep     = "    steps:\n      - run: .github/scripts/wrap.sh\n"
		outsideCI    = "runs on pull_request outside the CI workflow, so outside the check CI"
	)
	// testAsks makes the job test of ci.yml ask for two permissions.
	testAsks := inCI("    timeout-minutes: 10\n    strategy:", "    timeout-minutes: 10\n"+
		"    permissions:\n      contents: read\n      pull-requests: write\n    strategy:")
	checkRepositories(t, []checkCase{
		{name: "the end-to-end jobs and the pull request lane", changes: withE2E()},
		{
			// GitHub matches the names of secrets in any case.
			name: "calls that grant what CI asks for and pass the key in lower case, one unnamed",
			changes: withE2E(testAsks, inLane("permissions: {}\n", "permissions: write-all\n"),
				inLane("    name: e2e\n", ""),
				release("    permissions:\n      contents: write\n      pull-requests: write\n"+
					"    secrets:\n      permitio_sdk_ci_project_api_key: "+
					"${{ secrets['permitio_sdk_ci_project_api_key'] }}\n")),
		},
		{
			name: "calls that do not grant a permission that CI asks for",
			changes: withE2E(testAsks,
				inLane("      mode: e2e\n", "      mode: e2e\n    permissions:\n"+
					"      pull-requests: read\n"),
				release(passKey),
				change{file: releaseYML, from: "permissions: {}\n", to: "permissions: read-all\n"}),
			findings: []wantFinding{
				{"  e2e:", "job e2e calls ./.github/workflows/ci.yml, whose job test asks for " +
					"contents: read, which job e2e does not grant; GitHub refuses to start the"},
				{"  e2e:", "job test asks for pull-requests: write, which job e2e does not grant"},
				{"  gates:", "job test asks for pull-requests: write, which job gates does not " +
					"grant"},
			},
		},
		{
			name: "calls of a workflow that does not exist, and of one that asks for a permission",
			changes: []change{
				pushWorkflow(otherYML, "  x:\n    uses: ./.github/workflows/gone.yml\n"+
					"  y:\n    uses: ./.github/workflows/called.yml\n"),
				{file: calledFile, to: "on: workflow_call\npermissions:\n  contents: read\n" +
					"jobs:\n  z:\n" + shortJob + wrapStep},
			},
			findings: []wantFinding{
				{"  x:", "job x calls ./.github/workflows/gone.yml, but the workflows " +
					"directory holds no such workflow"},
				{"  y:", "job y calls ./.github/workflows/called.yml, whose job z asks for " +
					"contents: read, which job y does not grant"},
			},
		},
		{
			name: "the pull request lane for forks and in the mode pr",
			changes: withE2E(
				inLane("github.event.pull_request.head.repo.full_name == github.repository &&", ""),
				inLane("      mode: e2e\n", "      mode: pr\n")),
			findings: []wantFinding{
				{"  e2e:", "job e2e of the pull request lane can read secrets, so its " + laneIf},
				{"  e2e:", "job e2e of the pull request lane calls ./.github/workflows/ci.yml " +
					"with mode: pr; pass mode: e2e, so that the called run is the end-to-end jobs"},
				{"  e2e:", "job e2e passes the secret PERMITIO_SDK_CI_PROJECT_API_KEY to " +
					"./.github/workflows/ci.yml in the mode pr, which runs no end-to-end job"},
			},
		},
		{
			name: "jobs of the lane in an environment or with a secret, without its if:",
			changes: withE2E(change{
				file: laneFile,
				to: lane + "  one:\n    environment: release\n" + shortJob + wrapStep +
					"  two:\n    environment:\n      name: release\n" + shortJob + wrapStep +
					"  three:\n" + shortJob + wrapStep +
					"        env:\n          A: ${{ secrets.A }}\n",
			}),
			findings: []wantFinding{
				{"  one:", "job one of the pull request lane can read secrets, so its " + laneIf},
				{"  two:", "job two of the pull request lane can read secrets, so its " + laneIf},
				{"  three:", "job three of the pull request lane can read secrets, so its " +
					laneIf},
			},
		},
		{
			name:    "the pull request lane with another id of its job",
			changes: withE2E(inLane(laneJobs, "jobs:\n  live:\n")),
			findings: []wantFinding{
				{laneFile, "has no job e2e" + laneCheckMsg},
			},
		},
		{
			name:    "the pull request lane with another name of its job",
			changes: withE2E(inLane("    name: e2e\n", "    name: live\n")),
			findings: []wantFinding{
				{"    name: live", "job e2e is named \"live\"" + laneCheckMsg},
			},
		},
		{
			name: "other workflows on pull requests",
			changes: []change{
				{file: otherYML, to: "on: [pull_request, push]\njobs:\n  x:\n" +
					shortJob + wrapStep},
				{file: releaseYML, to: "on:\n  pull_request:\n    types: [opened]\njobs:\n  x:\n" +
					shortJob + wrapStep},
			},
			findings: []wantFinding{
				{otherYML, outsideCI},
				{releaseYML, outsideCI},
			},
		},
	})
}

// TestCheckSecrets checks which secrets and variables the workflows read: the key of the CI
// project, an organization secret that reaches every job of the repository, only in the env: of a
// step of an end-to-end job, and in a call of the CI workflow that runs them, passed there by
// name; only the two Slack webhooks of the organization; and none of the retired settings.
func TestCheckSecrets(t *testing.T) {
	t.Parallel()
	const (
		keyName   = "PERMITIO_SDK_CI_PROJECT_API_KEY"
		notE2E    = " reads the secret " + keyName + ", but it is not an end-to-end job, one that "
		noWebhook = "; the only Slack and webhook secrets that a workflow reads are " +
			"PERMITIO_RND_SLACK_WEBHOOK_URL, of the R&D channel, and " +
			"PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL, of the security channel"
		readKey    = "the end-to-end jobs read the organization secret " + keyName
		withoutKey = "without the secret " + keyName
	)
	inTest := func(lines ...string) change {
		return inCI(testEnv, testEnv+"          "+strings.Join(lines, "\n          ")+"\n")
	}
	checkRepositories(t, []checkCase{
		{
			name: "the key in a job that is not an end-to-end job, in every form",
			changes: []change{inTest(
				"A: "+key,
				"B: ${{ secrets[ 'PERMITIO_SDK_CI_PROJECT_API_KEY' ] }}",
				"C: ${{ secrets['permitio_sdk_ci_project_api_key'] }}",
				"D: ${{ SECRETS.permitio_sdk_ci_project_api_key }}",
				"E: ${{ vars.NAME }}-${{ secrets.PERMITIO_SDK_CI_PROJECT_API_KEY }}",
			)},
			findings: []wantFinding{
				{"A: ", "job test" + notE2E},
				{"B: ", "job test" + notE2E},
				{"C: ", "job test" + notE2E},
				{"D: ", "job test" + notE2E},
				{"E: ", "job test" + notE2E},
			},
		},
		{
			name: "the retired settings",
			changes: []change{inTest(
				"A: ${{ secrets.PERMIT_API_KEY }}", "B: ${{ vars.PERMIT_ENV }}",
				"C: ${{ secrets.PERMIT_E2E_PROJECT_KEY }}", "D: ${{ vars.permit_project }}",
				"E: ${{ secrets.slack_webhook_url }}",
				"F: ${{ secrets.SECURITY_SLACK_WEBHOOK_URL }}",
			)},
			findings: []wantFinding{
				{"A: ", "job test reads secrets.PERMIT_API_KEY, which no workflow may read: " +
					"only the v1 lane reads it"},
				{"B: ", "job test reads vars.PERMIT_ENV, which no workflow may read: only the " +
					"v1 lane"},
				{"C: ", "job test reads secrets.PERMIT_E2E_PROJECT_KEY, which no workflow may " +
					"read: " + readKey},
				{"D: ", "job test reads vars.PERMIT_PROJECT, which no workflow may read: the " +
					"end-to-end jobs read the project from the scope of the secret " + keyName},
				{"E: ", "job test reads secrets.SLACK_WEBHOOK_URL, which no workflow may read: " +
					"read the organization secret PERMITIO_RND_SLACK_WEBHOOK_URL"},
				{"F: ", "job test reads secrets.SECURITY_SLACK_WEBHOOK_URL, which no workflow " +
					"may read: read the organization secret " +
					"PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL"},
			},
		},
		{
			name: "Slack and webhook secrets",
			changes: []change{inTest(
				"A: ${{ secrets.permitio_support_github_slack_webhook_url }}",
				"B: ${{ secrets.DEPLOY_WEBHOOK }}", "C: ${{ secrets.SLACK_TOKEN }}",
				"D: ${{ secrets.PERMITIO_RND_SLACK_WEBHOOK_URL }}",
				"E: ${{ secrets.PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL }}",
				"F: ${{ vars.SLACK }}",
			)},
			findings: []wantFinding{
				{"A: ", "job test reads the secret PERMITIO_SUPPORT_GITHUB_SLACK_WEBHOOK_URL" +
					noWebhook},
				{"B: ", "job test reads the secret DEPLOY_WEBHOOK" + noWebhook},
				{"C: ", "job test reads the secret SLACK_TOKEN" + noWebhook},
			},
		},
		{
			name: "what the workflow's on: and env: give every job",
			changes: []change{
				inCI("        options: [pr, weekly]\n",
					"        options: [pr, weekly]\n        default: ${{ secrets.SLACK_TOKEN }}\n"),
				inCI(weeklyEnv, weeklyEnv+"  A: "+key+"\n  B: ${{ vars.PERMIT_ENV }}\n"),
			},
			findings: []wantFinding{
				{"        default: ", "the workflow's on: reads the secret SLACK_TOKEN" +
					noWebhook},
				{"  A: ", "the workflow's env: reads the secret " + keyName + ", which would " +
					"reach every job of the workflow; read it in the env of a step of an"},
				{"  B: ", "the workflow's env: reads vars.PERMIT_ENV, which no workflow may read"},
			},
		},
		{
			name: "an end-to-end job that reads the key outside the env: of a step, and a webhook",
			changes: withE2E(
				inCI("      LEG: pinned\n    steps:\n", "      LEG: pinned\n      A: "+key+"\n"+
					"    steps:\n      - uses: ./.github/actions/setup\n        with:\n"+
					"          key: "+key+"\n"),
				inCI("          PERMIT_PDP_URL: http://127.0.0.1:7766\n",
					"          PERMIT_PDP_URL: http://127.0.0.1:7766\n"+
						"          B: ${{ secrets.PERMITIO_RND_SLACK_WEBHOOK_URL }}\n")),
			findings: []wantFinding{
				{"      A: ", "job e2e reads the secret " + keyName + " in its env:; read it " +
					"only in the env: of a step that calls the Permit API, so that only that"},
				{"          key: ", "job e2e reads the secret " + keyName + " in the with: of " +
					"a step"},
				{"          B: ", "job e2e is an end-to-end job and reads the secret " +
					"PERMITIO_RND_SLACK_WEBHOOK_URL; read only the secret " + keyName + " there"},
			},
		},
		{
			name: "the key in a job of another workflow, and in calls of one that is not CI",
			changes: []change{
				pushWorkflow(calledFile, "  x:\n    runs-on: ubuntu-24.04\n"+
					"    timeout-minutes: 5\n    steps:\n      - run: .github/scripts/wrap.sh\n"+
					"        env:\n          A: "+key+"\n"),
				pushWorkflow(otherYML, "  by-name:\n    uses: ./.github/workflows/called.yml\n"+
					"    secrets:\n      A: ${{ secrets.permitio_sdk_ci_project_api_key }}\n"+
					"  all:\n    uses: ./.github/workflows/called.yml\n    secrets: inherit\n"+
					"  webhook:\n    uses: ./.github/workflows/called.yml\n"+
					"    secrets:\n      A: ${{ secrets.PERMITIO_RND_SLACK_WEBHOOK_URL }}\n"+
					"  no-mode:\n    uses: ./.github/workflows/ci.yml\n"+passKey+
					"  weekly:\n    uses: ./.github/workflows/ci.yml\n    with:\n"+
					"      mode: weekly\n"+passKey),
			},
			findings: []wantFinding{
				{"          A: ", "job x" + notE2E + "E2E_JOBS of the CI workflow names; an " +
					"organization secret reaches every job of the repository"},
				{"  by-name:", "job by-name passes the secret " + keyName +
					" to ./.github/workflows/called.yml; only the end-to-end jobs of the CI"},
				{"  all:", "job all passes secrets: inherit to ./.github/workflows/called.yml, " +
					"which gives each of its jobs every secret"},
				{"  weekly:", "job weekly passes the secret " + keyName +
					" to ./.github/workflows/ci.yml in the mode weekly, which runs no end-to-end"},
			},
		},
		{
			name:    "calls of CI in the modes e2e and release without the key",
			changes: withE2E(inLane(passKey, ""), release("")),
			findings: []wantFinding{
				{"  e2e:", "job e2e calls ./.github/workflows/ci.yml in the mode e2e " +
					withoutKey},
				{"  gates:", "job gates calls ./.github/workflows/ci.yml in the mode release " +
					withoutKey},
			},
		},
		{
			name: "calls of CI with the key and more, and with the name of the key as its value",
			changes: withE2E(
				inLane(key, "${{ secrets.PERMITIO_SDK_CI_PROJECT_API_KEY || secrets.OTHER }}"),
				release(strings.Replace(passKey, key, "secrets."+keyName, 1))),
			findings: []wantFinding{
				{"  e2e:", "in the mode e2e " + withoutKey},
				{"secrets.OTHER", "job e2e passes " + keyName + " to ./.github/workflows/ci.yml"},
				{"  gates:", "in the mode release " + withoutKey},
				{"      " + keyName, "job gates passes " + keyName +
					" to ./.github/workflows/ci.yml as \"secrets." + keyName + "\"; pass " + key},
			},
		},
		{
			name: "a call of CI with the key as an input, another secret as the key, and a webhook",
			changes: withE2E(inLane("      mode: e2e\n"+passKey, "      mode: e2e\n"+
				"      key: "+key+"\n    secrets:\n"+
				"      PERMITIO_SDK_CI_PROJECT_API_KEY: ${{ secrets.OTHER }}\n"+
				"      HOOK: ${{ secrets.PERMITIO_RND_SLACK_WEBHOOK_URL }}\n")),
			findings: []wantFinding{
				{"  e2e:", "in the mode e2e " + withoutKey},
				{"      key: ", "job e2e reads the secret " + keyName + " in its with:; pass " +
					keyName + " under secrets:, not as an input"},
				{"secrets.OTHER", "job e2e passes " + keyName +
					" to ./.github/workflows/ci.yml as \"${{ secrets.OTHER }}\"; pass " + key},
				{"      HOOK: ", "job e2e passes the secret HOOK to " +
					"./.github/workflows/ci.yml; a call of the CI workflow passes only " + keyName},
			},
		},
	})
}

// TestCheckE2ELegs checks the rules of the end-to-end jobs: each sets its own leg, one of pinned,
// latest and cloudpdp, runs the tests of that leg against the PDP of that leg, checks its run
// against the list of required tests of that leg, and deletes its scratch environment in its last
// step, whatever came before; a job that starts a PDP starts a release by its tag, pinned by
// digest, and checks its spec; and the leg cloudpdp starts no PDP.
func TestCheckE2ELegs(t *testing.T) {
	t.Parallel()
	const (
		pdpStep   = "      - name: Start the PDP\n        id: pdp\n"
		testsStep = "      - name: Run the end-to-end tests\n"
		startPDP  = "        run: .github/scripts/pdp-up.sh up\n"
		specCall  = `"$RUNNER_TEMP/specsnap" -check-pdp http://127.0.0.1:7766 -image "$PDP_IMAGE"`
		specIf    = "if: ${{ !cancelled() && steps."
		deleteIf  = "        if: always()\n        continue-on-error: true\n" +
			"        timeout-minutes: 5\n"
		deletes     = " deletes its scratch environment "
		imageRule   = ", which is not <image>:<tag>@sha256:<64 hex digits>"
		noSpecCheck = "job e2e starts the PDP container, so a step after the one that starts " +
			"it runs specsnap -check-pdp"
		specNotIf = " checks the PDP's spec in a step whose if: is not !cancelled() && " +
			"steps.<id>.outcome == 'success', where <id> is the id: of the step that starts " +
			"the PDP, "
		notPinned = ", against a PDP other than the pinned one, so ADVISORY_JOBS names it"
	)
	digest := "@sha256:" + strings.Repeat("0", 64)
	// startImage is a step that starts the PDP image.
	startImage := func(image string) string {
		return "      - env:\n          PDP_IMAGE: " + image + "\n" + startPDP
	}
	// started is the finding of a step that starts the PDP image.
	started := func(image, rule string) wantFinding {
		return wantFinding{"PDP_IMAGE: " + image, "job e2e starts the PDP image " + image + rule}
	}
	checkRepositories(t, []checkCase{
		{
			name: "an end-to-end job with the if: of the pull request checks",
			changes: withE2E(inCI("(!inputs.mode && github.event_name == 'push')",
				"(!inputs.mode && github.event_name == 'pull_request')")),
			findings: []wantFinding{
				{"  e2e:", "job e2e is in E2E_JOBS, so its if: must be (!inputs.mode && " +
					"github.event_name == 'push') || inputs.mode == 'e2e' || inputs.mode =="},
			},
		},
		{
			name: "jobs that set an unknown leg, or the leg of another job",
			changes: withE2E(
				inCI("      LEG: pinned\n", "      LEG: latest\n"),
				inCI("      LEG: cloudpdp\n", "      LEG: cloud\n")),
			findings: []wantFinding{
				{"  e2e:", "job e2e is the end-to-end job with the pinned PDP, which a push to " +
					"master and a release require, so its env: sets LEG to pinned, not latest"},
				{"  e2e:", "job e2e runs the leg latest" + notPinned},
				{"  e2e-latest:", "job e2e-latest sets LEG to latest, which job e2e sets too"},
				{"  e2e-cloudpdp:", "job e2e-cloudpdp is in E2E_JOBS, so its env: sets LEG to " +
					"its leg, one of pinned, latest and cloudpdp"},
			},
		},
		{
			name: "two jobs that set no leg",
			changes: withE2E(
				inCI("      LEG: pinned\n", "      A: a\n"),
				inCI("      LEG: cloudpdp\n", "      A: a\n")),
			findings: []wantFinding{
				{"  e2e:", "job e2e is in E2E_JOBS, so its env: sets LEG to its leg, one of"},
				{"  e2e-cloudpdp:", "job e2e-cloudpdp is in E2E_JOBS, so its env: sets LEG to its"},
			},
		},
		{
			name: "only the pinned job in ADVISORY_JOBS",
			changes: withE2E(inCI("ADVISORY_JOBS: e2e-latest e2e-cloudpdp",
				"ADVISORY_JOBS: e2e")),
			findings: []wantFinding{
				{"EXPECTED_JOBS: ", "ADVISORY_JOBS names e2e, the end-to-end job with the " +
					"pinned PDP"},
				{"  e2e-latest:", "job e2e-latest runs the leg latest" + notPinned},
				{"  e2e-cloudpdp:", "job e2e-cloudpdp runs the leg cloudpdp" + notPinned},
			},
		},
		{
			name: "jobs that check no required tests, or those of another leg",
			changes: withE2E(
				inCI(`"$RUNNER_TEMP/checkgotest" -require-file tools`,
					`go build -o "$RUNNER_TEMP/checkgotest" . && echo -require-file tools`),
				inCI("required-cloudpdp.txt", "required.txt")),
			findings: []wantFinding{
				{"  e2e:", "job e2e is in E2E_JOBS with the leg pinned, so a step of it runs " +
					"checkgotest with -require-file tools/e2e/required.txt, which fails a run"},
				{"  e2e-cloudpdp:", "with the leg cloudpdp, so a step of it runs checkgotest " +
					"with -require-file tools/e2e/required-cloudpdp.txt"},
			},
		},
		{
			name: "jobs that run no end-to-end tests, or not those of their leg",
			changes: withE2E(
				inCI(` -args -e2e.leg "$LEG"`, ""),
				inCI("-e2e.leg=latest", "-e2e.leg=latest -e2e.leg pinned"),
				inCI("./tools/e2e -args", "./tools/cmd/checkgotest -args")),
			findings: []wantFinding{
				{"- name: Run the end-to-end tests", "job e2e runs the end-to-end tests without " +
					"-e2e.leg, so with the leg pinned; pass -e2e.leg \"$LEG\""},
				{"- name: Run the end-to-end tests", "job e2e-latest runs the end-to-end tests " +
					"with -e2e.leg pinned; pass -e2e.leg \"$LEG\""},
				{"  e2e-cloudpdp:", "job e2e-cloudpdp is in E2E_JOBS with the leg cloudpdp, so " +
					"a step of it runs the end-to-end tests, go test on ./e2e, with -e2e.leg"},
			},
		},
		{
			// The lock of the spec snapshots gives the URL of the cloud PDP.
			name: "tests without a PERMIT_PDP_URL, or with the one of another PDP",
			changes: withE2E(
				inCI("        env:\n          PERMIT_PDP_URL: http://127.0.0.1:7766\n", ""),
				change{file: specLock, from: "cloudpdp.api.permit.io", to: "pdp.example.com"}),
			findings: []wantFinding{
				{"- name: Run the end-to-end tests", "job e2e runs the end-to-end tests " +
					"without a PERMIT_PDP_URL, so the SDK's clients would call its default"},
				{"PERMIT_PDP_URL: https://", "the PERMIT_PDP_URL https://cloudpdp.api.permit.io, " +
					"but the clients of the leg cloudpdp call the cloud PDP, at " +
					"https://pdp.example.com"},
			},
		},
		{
			name: "the cloud leg starts the PDP container and uploads an artifact",
			changes: withE2E(inCI("      LEG: cloudpdp\n    steps:\n", "      LEG: cloudpdp\n"+
				"    steps:\n"+startImage("permitio/pdp-v2:0.9.16"+digest)+
				"      - uses: actions/upload-artifact@"+checkoutSHA+"  # v7.0.2\n")),
			findings: []wantFinding{
				{"  e2e-cloudpdp:", "job e2e-cloudpdp starts the PDP container, so a step after"},
				{"      - env:", "job e2e-cloudpdp runs the leg cloudpdp, whose clients call " +
					"the cloud PDP, so it starts no PDP container with pdp-up.sh up"},
				{"upload-artifact", "job e2e-cloudpdp runs the leg cloudpdp, so it uploads no " +
					"artifact"},
			},
		},
		{
			name: "PDP images that are not a release pinned by digest",
			changes: withE2E(inCI(testsStep, startImage("permitio/pdp-v2:latest"+digest)+
				startImage("permitio/pdp-v2"+digest)+
				startImage("permitio/pdp-v2:0.9.16"+digest[:71])+
				startImage("${{ env.GONE }}"+digest)+
				"      - name: No image\n"+startPDP+testsStep)),
			findings: []wantFinding{
				started("permitio/pdp-v2:latest"+digest, ", whose tag latest names no release; an "+
					"end-to-end job runs a release of the PDP by its tag, pinned by digest"),
				started("permitio/pdp-v2"+digest, imageRule),
				started("permitio/pdp-v2:0.9.16"+digest[:71], imageRule),
				started("${{ env.GONE }}"+digest, imageRule),
				{"- name: No image", "job e2e starts the PDP without a PDP_IMAGE; an " +
					"end-to-end job runs a release of the PDP by its tag, pinned by digest"},
			},
		},
		{
			name: "spec checks without the image, and only when the tests pass",
			changes: withE2E(
				inCI(` -image "$PDP_IMAGE"`, ""),
				inCI(specIf+"candidate", "if: ${{ steps.candidate")),
			findings: []wantFinding{
				{"  e2e:", noSpecCheck},
				{"- name: Check the PDP's spec", "job e2e-latest" + specNotIf + `"candidate"`},
			},
		},
		{
			name: "spec checks that ignore a difference, and of a PDP whose step has no id",
			changes: withE2E(
				inCI(specCall, specCall+" || true"), inCI("        id: candidate\n", "")),
			findings: []wantFinding{
				{"  e2e:", noSpecCheck},
				{"- name: Check the PDP's spec", "job e2e-latest" + specNotIf +
					`"", so the check would`},
			},
		},
		{
			name: "a spec check before the step that starts the PDP",
			changes: withE2E(
				inCI(specCall, `"$RUNNER_TEMP/specsnap" -image "$PDP_IMAGE"`),
				inCI(pdpStep, stopStep("      - ", specCall)+pdpStep)),
			findings: []wantFinding{
				{"  e2e:", noSpecCheck},
			},
		},
		{
			name: "a scratch environment that no step deletes",
			changes: withE2E(
				inCI(`scratchenvs" delete -leg "$LEG"`, `scratchenvs" deleted -leg "$LEG"`)),
			findings: []wantFinding{
				{"  e2e:", "job e2e creates a scratch environment with e2e-env.sh create, so " +
					"its last step deletes it with scratchenvs delete, under if: always()"},
				{"- name: Delete", "a step under if: always() runs neither a cleanup nor a " +
					"Slack post"},
			},
		},
		{
			name: "a delete step that a failure skips and that can fail the job, without its leg",
			changes: withE2E(
				inCI(deleteIf, "        continue-on-error: false\n        timeout-minutes: 3\n"),
				inCI(` delete -leg "$LEG"`, " delete")),
			findings: []wantFinding{
				{"- name: Delete", "job e2e" + deletes + "in a step whose if: is not always()"},
				{"- name: Delete", "job e2e" + deletes + "in a step without continue-on-error: " +
					"true"},
				{"- name: Delete", "job e2e" + deletes + "in a step without a timeout-minutes " +
					"of at least 4, a whole number"},
				{"- name: Delete", "job e2e" + deletes + "without -leg \"$LEG\", the job's leg"},
			},
		},
		{
			name: "a delete step of another leg and without a fixed timeout, before another step",
			changes: withE2E(
				inCI(deleteIf, "        if: always()\n        timeout-minutes: ${{ env.M }}\n"),
				inCI(` delete -leg "$LEG"`, ` delete -leg "$LEG" -leg latest`),
				inCI("  e2e-latest:\n", "      - run: .github/scripts/wrap.sh\n  e2e-latest:\n")),
			findings: []wantFinding{
				{"- name: Delete", "job e2e" + deletes + "in a step without continue-on-error: " +
					"true"},
				{"- name: Delete", "job e2e" + deletes + "in a step without a timeout-minutes"},
				{"- name: Delete", "job e2e" + deletes + "without -leg \"$LEG\", the job's leg"},
				{"- name: Delete", "job e2e" + deletes + "in a step that is not its last"},
			},
		},
	})
}
