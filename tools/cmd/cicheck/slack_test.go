package main

import (
	_ "embed"
	"strings"
	"testing"
)

var (
	// slackJob is a job notify, for the end of ci.yml, that posts to Slack with slackScript when CI
	// did not pass. Its last step, which posts that the run failed, has more than maxRunLines lines
	// and no stop-commands lines.
	//
	//go:embed testdata/slack-job.yml
	slackJob string
	// scanJob is a job that posts where the secrets are from inside the job, with the step that
	// inJobPosts names and the script scanScript.
	//
	//go:embed testdata/scan-job.yml
	scanJob string
)

const (
	slackScript = ".github/scripts/ci-failure-slack.ts"
	scanScript  = ".github/scripts/security-slack.ts"
	// slackCall is the line of slackJob that runs slackScript.
	slackCall = "          node " + slackScript + "\n"
	// slackNeeds are the needs: and if: of slackJob.
	slackNeeds = "    needs: ci\n    if: always() && !inputs.mode && " +
		"github.event_name == 'push' && needs.ci.result != 'success'\n"
	// weeklyResultIf is the if: of a job that posts the result of the job weekly.
	weeklyResultIf = "    if: always() && (" + weeklyIf + ")\n"
)

// withSlackJob returns the changes that add slackJob and its script, followed by changes.
func withSlackJob(changes ...change) []change {
	return append([]change{
		{file: ciYML, to: validWorkflow + slackJob},
		{file: slackScript, to: "process.exitCode = 0;\n"},
	}, changes...)
}

// TestCheckSlackPosts checks the rules for a job that posts to Slack with a script of
// .github/scripts, and for its last step, which posts that the run failed when the script did
// not post.
func TestCheckSlackPosts(t *testing.T) {
	t.Parallel()
	const (
		runFailed = "\"Post that the run failed\" "
		lastStep  = "      - name: Post that the run failed\n"
		lastIf    = "        if: ${{ always() && steps.post.outcome != 'success' }}\n"
		webhook   = "${{ secrets.PERMITIO_RND_SLACK_WEBHOOK_URL }}"
		asPass    = "continue-on-error, which would turn a post that Slack refused into a pass"
	)
	checkRepositories(t, []checkCase{
		{name: "a job that posts to Slack with a script", changes: withSlackJob()},
		{
			name: "a job that posts to Slack and needs no job, with an if: without always()",
			changes: withSlackJob(pushWorkflow(releaseYML,
				strings.Replace(slackJob, slackNeeds, "    if: github.event_name == 'push'\n", 1))),
		},
		{
			name: "a job that skips its post or hides that Slack refused it",
			changes: withSlackJob(
				inCI(slackNeeds, strings.Replace(slackNeeds, "always()", "failure()", 1)+
					"    continue-on-error: true\n"),
				inCI("        id: post\n", "        id: slack\n        continue-on-error: true\n")),
			findings: []wantFinding{
				{"  notify:", "job notify runs a Slack script with " + asPass},
				{"  notify:", "job notify runs a Slack script in a step without the id post"},
				{"  notify:", "job notify posts to Slack after the jobs it needs, so its if: " +
					"must start with always(), to post after a cancelled run too"},
				{"  notify:", "job notify needs CI, so it runs after CI to report a failure"},
				{"- name: Post the failure", "the step runs a Slack script with " + asPass},
			},
		},
		{
			name: "a job with two posts, one with a script that does not exist",
			changes: withSlackJob(inCI(slackCall, slackCall+
				"          node .github/scripts/gone-slack.ts\n"+
				stopStep("      - if: ${{ always() }}\n        ", "node "+slackScript))),
			findings: []wantFinding{
				{"  notify:", "job notify runs a Slack script in 2 steps; post from one step, " +
					"with the id"},
				{"- name: Post the failure", "the step runs .github/scripts/gone-slack.ts, " +
					"which does not exist"},
			},
		},
		{
			name: "the Slack action, always() after another function, and a post without a webhook",
			changes: withSlackJob(
				inCI("          PERMITIO_RND_SLACK_WEBHOOK_URL: "+webhook+"\n", "          A: a\n"),
				inCI("        if: ${{ always() }}\n        uses: actions/checkout@",
					"        if: ${{ failure() && always() }}\n        uses: actions/checkout@"),
				inCI(lastStep, "      - if: ${{ always() }}\n"+
					"        uses: slackapi/slack-github-action@"+checkoutSHA+"  # v3.0.1\n"+
					lastStep)),
			findings: []wantFinding{
				{"- name: Checkout", "the steps of a job that posts to Slack need an if: that " +
					"starts with always(), such as ${{ always() }}"},
				{"slack-github-action", "the step posts with slackapi/slack-github-action; " +
					"post through a .github/scripts *-slack.ts script instead"},
				{"- name: Post that", runFailed + "must post to the webhook of the script's post"},
			},
		},
		{
			name: "a step after the one that posts that the run failed",
			changes: withSlackJob(inCI("          echo 9\n", "          echo 9\n"+
				"      - if: ${{ always() }}\n        run: gitleaks git\n")),
			findings: []wantFinding{
				{"  notify:", "its last step must be \"Post that the run failed\""},
				{"        run: |", notStopped},
				{"run: gitleaks", notStopped},
			},
		},
		{
			name: "a last step with another if:, continue-on-error, a script and another webhook",
			changes: withSlackJob(
				inCI(lastIf, "        if: ${{ always() }}\n        continue-on-error: true\n"),
				inCI("          set -euo pipefail\n", "          .github/scripts/wrap.sh\n"),
				inCI("WEBHOOK: "+webhook+"\n          SECRET", "WEBHOOK: "+
					"${{ secrets.PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL }}\n          SECRET")),
			findings: []wantFinding{
				{"- name: Post that", runFailed + "needs the if: ${{ always() && " +
					"steps.post.outcome != 'success' }}, so it posts whenever the script's"},
				{"- name: Post that", runFailed + "has " + asPass},
				{"- name: Post that", runFailed + "reads .github/ or uses an action; it must " +
					"need nothing that the checkout brings"},
				{"- name: Post that", runFailed + "must post to the webhook of the script's " +
					"post: its WEBHOOK, and the post's PERMITIO_RND_SLACK_WEBHOOK_URL, must " +
					"both be " + webhook},
			},
		},
		{
			name: "a last step with an action and the name of another secret",
			changes: withSlackJob(
				inCI(lastIf, lastIf+"        uses: ./.github/actions/post\n"),
				inCI("SECRET_NAME: PERMITIO_RND_SLACK_WEBHOOK_URL", "SECRET_NAME: OTHER_WEBHOOK")),
			findings: []wantFinding{
				{"- name: Post that", runFailed + "reads .github/ or uses an action"},
				{"- name: Post that", runFailed + "sets SECRET_NAME to \"OTHER_WEBHOOK\"; name " +
					"PERMITIO_RND_SLACK_WEBHOOK_URL or PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL"},
			},
		},
		{
			name: "two last steps with different bash",
			changes: withSlackJob(pushWorkflow(releaseYML, strings.NewReplacer(
				slackNeeds, "", "          echo 1\n", "          echo 0\n").Replace(slackJob))),
			findings: []wantFinding{
				{"- name: Post that", "the bash of " + runFailed + "differs from that of " + ciYML +
					", job notify; keep one bash in every copy"},
			},
		},
		{
			name: "a step named like the last one in a job that does not post to Slack",
			changes: []change{
				testSteps(lastStep + "        if: ${{ always() }}\n        run: gitleaks git\n"),
			},
			findings: []wantFinding{
				{"- name: Post that", "a step under if: always() runs neither a cleanup nor a " +
					"Slack post"},
				{"run: gitleaks", notStopped},
			},
		},
	})
}

// TestCheckSlackResultJob checks the if: of a job of the CI workflow that posts to Slack the result
// of a job it needs, other than CI: always() && (<that job's if:>).
func TestCheckSlackResultJob(t *testing.T) {
	t.Parallel()
	// withResultJob adds a job that posts the result of the job weekly, with lines as its needs:
	// and if:, and scheduled as the jobs in SCHEDULED_JOBS.
	withResultJob := func(lines, scheduled string) []change {
		return withSlackJob(
			inCI(slackNeeds, lines),
			inCI("needs: [format, test, weekly]", "needs: [format, test, weekly, notify]"),
			inCI("EXPECTED_JOBS: 3", "EXPECTED_JOBS: 4"),
			inCI("SCHEDULED_JOBS: weekly:weekly", "SCHEDULED_JOBS: "+scheduled),
			inCI(checks, "PULL_REQUEST_CHECKS: "+strings.ReplaceAll(scheduled, ":weekly", ":test")),
		)
	}
	const both = "weekly:weekly notify:weekly"
	checkRepositories(t, []checkCase{
		{
			name:    "a job that posts the result of a scheduled job",
			changes: withResultJob("    needs: weekly\n"+weeklyResultIf, both),
		},
		{
			name:    "a job that posts to Slack and needs no job",
			changes: withResultJob(testGate, "weekly:weekly"),
		},
		{
			name:    "a job that posts the result of a scheduled job without always()",
			changes: withResultJob("    needs: weekly\n    if: "+weeklyIf+"\n", both),
			findings: []wantFinding{
				{"  notify:", "job notify posts to Slack after the jobs it needs, so its if: " +
					"must start"},
				{"  notify:", "job notify posts to Slack the result of the jobs it needs, so " +
					"its if: must be always() && (<their if:>)"},
			},
		},
		{
			name: "a job that posts the result of a scheduled job, or on any push",
			changes: withResultJob("    needs: weekly\n    if: always() && ("+weeklyIf+") || "+
				"github.event_name == 'push'\n", both),
			findings: []wantFinding{
				{"  notify:", "its if: must be always() && (<their if:>)"},
				{"    if: always() && (", "job notify is in SCHEDULED_JOBS, so its if: must be"},
			},
		},
		{
			name: "a job that posts the result of a scheduled job, on a push too",
			changes: withResultJob("    needs: weekly\n    if: always() && ("+
				"github.event_name == 'push' || "+weeklyIf+")\n", both),
			findings: []wantFinding{
				{"  notify:", "job notify posts the result of job weekly, so the if: inside " +
					"its always() && (...) must be that job's: " + weeklyIf},
				{"    if: always() && (github", "job notify is in SCHEDULED_JOBS, so its if: " +
					"must be"},
			},
		},
	})
}

// TestCheckInJobPosts checks the rules for a step of inJobPosts, which posts from inside the job
// that did the work, and for the job that posts the result after it.
func TestCheckInJobPosts(t *testing.T) {
	t.Parallel()
	const (
		scanCall = "          node " + scanScript + "\n"
		postStep = "      - name: Post where the secrets are to Slack\n"
	)
	notify := strings.NewReplacer(
		slackNeeds, "    needs: [security-scan]\n"+weeklyResultIf, slackScript, scanScript,
		"PERMITIO_RND_SLACK_WEBHOOK_URL", "PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL",
	).Replace(slackJob)
	// withScan adds scanJob and the job that posts after it, followed by changes.
	withScan := func(changes ...change) []change {
		return append([]change{
			{file: ciYML, to: validWorkflow + scanJob + notify},
			{file: scanScript, to: "process.exitCode = 0;\n"},
			inCI("needs: [format, test, weekly]",
				"needs: [format, test, weekly, security-scan, notify]"),
			inCI("EXPECTED_JOBS: 3", "EXPECTED_JOBS: 5"),
			inCI("SCHEDULED_JOBS: weekly:weekly",
				"SCHEDULED_JOBS: weekly:weekly security-scan:weekly notify:weekly"),
			inCI(checks, checks+" security-scan:test notify:test"),
		}, changes...)
	}
	checkRepositories(t, []checkCase{
		{name: "a job that posts where the secrets are, and a job after it", changes: withScan()},
		{
			name:    "a job that only posts, with the name of a step of inJobPosts",
			changes: withScan(inCI("      - name: Post the failure to Slack\n", postStep)),
		},
		{
			name: "a step that runs after a cancel, hides a refused post and gives no outcome",
			changes: withScan(
				inCI("if: ${{ failure() }}\n", "if: ${{ failure() || cancelled() }}\n"+
					"        continue-on-error: true\n"),
				inCI("        id: locations\n", "        id: post\n"),
				inCI("${{ steps.locations.outcome }}", "${{ steps.locations.conclusion }}")),
			findings: []wantFinding{
				{"  security-scan:", "job security-scan posts with a step of inJobPosts, so it " +
					"needs an output whose value is ${{ steps.locations.outcome }}"},
				{"- name: Post where", "the step of inJobPosts or its job security-scan " +
					"has continue-on-error, which would turn a post that Slack refused into a"},
				{"- name: Post where", "the step of inJobPosts needs the if: ${{ " +
					"failure() }}, so it posts when a step before it failed, and not after a"},
				{"- name: Post where", "the step of inJobPosts needs the id locations"},
			},
		},
		{
			name: "a job with continue-on-error, whose step runs two Slack scripts, one missing",
			changes: withScan(
				inCI("  security-scan:\n", "  security-scan:\n    continue-on-error: true\n"),
				inCI(scanCall, scanCall+"          node .github/scripts/gone-slack.ts\n")),
			findings: []wantFinding{
				{"- name: Post where", "the step of inJobPosts runs 2 Slack scripts; run one"},
				{"- name: Post where", "the step runs .github/scripts/gone-slack.ts, which " +
					"does not exist"},
				{"- name: Post where", "the step of inJobPosts or its job security-scan has " +
					"continue-on-error"},
			},
		},
		{
			name: "the job runs another Slack script too",
			changes: withScan(inCI(postStep, "      - name: Post the result\n        id: post\n"+
				"        if: ${{ always() }}\n        run: node "+scanScript+"\n"+postStep)),
			findings: []wantFinding{
				{"  security-scan:", "job security-scan posts to Slack, so its last step must be"},
				{"  security-scan:", "job security-scan posts from inside the job with a step " +
					"of inJobPosts, so it may run no other Slack script"},
				{"- name: Scan", "the steps of a job that posts to Slack need an if:"},
				{"        run: node", notStopped},
				{"- name: Post where", "the steps of a job that posts to Slack need an if:"},
			},
		},
		{
			name: "no job that posts to Slack needs the job",
			changes: withScan(
				inCI("    needs: [security-scan]\n", "    needs: [weekly]\n")),
			findings: []wantFinding{
				{"  security-scan:", "job security-scan posts with a step of inJobPosts, so a " +
					"job that posts to Slack with a script must need it, to report a post that"},
			},
		},
		{
			name:    "an entry of inJobPosts whose step runs no Slack script",
			changes: withScan(inCI(scanCall, "          .github/scripts/wrap.sh\n")),
			findings: []wantFinding{
				{"    if: ", "inJobPosts names the step \"Post where the secrets are to " +
					"Slack\" of job security-scan, which runs no Slack script; remove the entry"},
			},
		},
	})
}
