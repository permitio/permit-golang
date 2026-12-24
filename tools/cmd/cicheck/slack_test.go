package main

import (
	_ "embed"
	"strings"
	"testing"
)

var (
	// slackJob is a job notify, for the end of ci.yml, that posts to Slack when CI did not pass.
	// Its last step, which posts when the action did not start, has more than maxRunLines lines
	// and no stop-commands lines.
	//
	//go:embed testdata/slack-job.yml
	slackJob string
	// scanJob is a job that posts where the secrets are from inside the job, with the step that
	// inJobPosts names.
	//
	//go:embed testdata/scan-job.yml
	scanJob string
)

const (
	// slackUses is the uses: of a step that posts to Slack.
	slackUses = "permitio/actions/slack-notify@6b18f2be28883bd66ee2efdf44cdf98fa789cc4d  # v1.0.0"
	// slackNeeds are the needs: and if: of slackJob.
	slackNeeds = "    needs: ci\n    if: " + afterCIIf + "\n"
	// weeklyResultIf is the if: of a job that posts the result of the job weekly.
	weeklyResultIf = "    if: always() && (" + weeklyIf + ")\n"
)

// withSlackJob returns the changes that add slackJob, followed by changes.
func withSlackJob(changes ...change) []change {
	return append([]change{{file: ciYML, to: validWorkflow + slackJob}}, changes...)
}

// TestCheckSlackPosts checks the rules for a job that posts to Slack with the shared action, and
// for its last step, which posts when the action did not start.
func TestCheckSlackPosts(t *testing.T) {
	t.Parallel()
	const (
		notPosted = "\"Post that the message was not posted\" "
		lastStep  = "      - name: Post that the message was not posted\n"
		lastIf    = "        if: ${{ always() && steps.post.outputs.outcome == '' }}\n"
		webhook   = "${{ secrets.PERMITIO_RND_SLACK_WEBHOOK_URL }}"
		security  = "${{ secrets.PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL }}"
		asPass    = "continue-on-error, which would turn a post that Slack refused into a pass"
		outside   = "outside of the webhook-url of a step that uses permitio/actions/slack-notify"
	)
	checkRepositories(t, []checkCase{
		{name: "a job that posts to Slack", changes: withSlackJob()},
		{
			name: "a job that posts to Slack and needs no job, with an if: without always()",
			changes: withSlackJob(pushWorkflow(releaseYML, strings.NewReplacer(
				slackNeeds, "    if: github.event_name == 'push'\n",
				"          needs: ${{ toJSON(needs) }}\n", "").Replace(slackJob))),
		},
		{
			name: "a job that skips its post or hides that Slack refused it",
			changes: withSlackJob(
				inCI(slackNeeds, strings.Replace(slackNeeds, "always()", "failure()", 1)+
					"    continue-on-error: true\n"),
				inCI("        id: post\n", "        id: slack\n        continue-on-error: true\n")),
			findings: []wantFinding{
				{"  notify:", "job notify posts to Slack with " + asPass},
				{"  notify:", "job notify posts to Slack in a step without the id post"},
				{"  notify:", "job notify posts to Slack after the jobs it needs, so its if: " +
					"must start with always(), to post after a cancelled run too"},
				{"  notify:", "job notify needs CI, to report a failure of it on master, so its "},
				{"- name: Post the failure", "the step posts to Slack with " + asPass},
			},
		},
		{
			name: "a post that says nothing of the jobs it needs, and one that posts nothing",
			changes: withSlackJob(
				inCI("          needs: ${{ toJSON(needs) }}\n", ""),
				pushWorkflow(releaseYML, strings.NewReplacer(slackNeeds, "",
					"          needs: ${{ toJSON(needs) }}\n",
					"          dry-run: ${{ github.event_name == 'push' }}\n").Replace(slackJob))),
			findings: []wantFinding{
				{"- name: Post the failure", "the step posts to Slack in a job that needs other " +
					"jobs, with the input needs \"\"; pass ${{ toJSON(needs) }}"},
				{"- name: Post the failure", "the step that posts to Slack sets dry-run, with " +
					"which the action posts nothing and passes"},
			},
		},
		{
			name: "a job with two posts",
			changes: withSlackJob(inCI(lastStep, "      - if: ${{ always() }}\n        uses: "+
				slackUses+"\n        with:\n          needs: ${{ toJSON(needs) }}\n"+lastStep)),
			findings: []wantFinding{
				{"  notify:", "job notify posts to Slack in 2 steps; post from one step, with " +
					"the id post"},
			},
		},
		{
			name: "another Slack action, always() after a function, and a post without a webhook",
			changes: withSlackJob(
				inCI("          webhook-url: "+webhook+"\n", ""),
				inCI("        if: ${{ always() }}\n        uses: actions/checkout@",
					"        if: ${{ failure() && always() }}\n        uses: actions/checkout@"),
				inCI(lastStep, "      - if: ${{ always() }}\n"+
					"        uses: slackapi/slack-github-action@"+checkoutSHA+"  # v3.0.1\n"+
					lastStep)),
			findings: []wantFinding{
				{"- name: Checkout", "the steps of a job that posts to Slack need an if: that " +
					"starts with always(), such as ${{ always() }}"},
				{"slack-github-action", "the step posts with slackapi/slack-github-action; " +
					"post with permitio/actions/slack-notify instead"},
				{"- name: Post that", notPosted + "must post to the webhook of the step post: " +
					"its WEBHOOK is \"" + webhook + "\", and that step's webhook-url \"\""},
			},
		},
		{
			name: "a step after the one that posts when the action did not start",
			changes: withSlackJob(inCI("          echo 9\n", "          echo 9\n"+
				"      - if: ${{ always() }}\n        run: gitleaks git\n")),
			findings: []wantFinding{
				{"  notify:", "its last step must be " + strings.TrimSpace(notPosted) +
					", which posts when the action did not start"},
				{"          WEBHOOK: ", "job notify reads the webhook " +
					"PERMITIO_RND_SLACK_WEBHOOK_URL " + outside},
				{"        run: |", notStopped},
				{"run: gitleaks", notStopped},
			},
		},
		{
			name: "a last step with another if:, continue-on-error, a script and another webhook",
			changes: withSlackJob(
				inCI(lastIf, "        if: ${{ always() }}\n        continue-on-error: true\n"),
				inCI("          set -euo pipefail\n", "          .github/scripts/wrap.sh\n"),
				inCI("WEBHOOK: "+webhook+"\n", "WEBHOOK: "+security+"\n")),
			findings: []wantFinding{
				{"- name: Post that", notPosted + "needs the if: ${{ always() && " +
					"steps.post.outputs.outcome == '' }}, so it posts whenever the action did " +
					"not start, and only then"},
				{"- name: Post that", notPosted + "has " + asPass},
				{"- name: Post that", notPosted + "reads .github/ or uses an action; it must " +
					"need neither"},
				{"- name: Post that", notPosted + "must post to the webhook of the step post: " +
					"its WEBHOOK is \"" + security + "\", and that step's webhook-url \"" +
					webhook},
			},
		},
		{
			name: "a last step with an action, whose text reads a branch",
			changes: withSlackJob(
				inCI(lastIf, lastIf+"        uses: ./.github/actions/post\n"),
				inCI("The run of ${{ github.repository }}", "The run of ${{ github.repository }} "+
					"on ${{ github.ref_name }} by ${{ needs.ci.outputs.name }}")),
			findings: []wantFinding{
				{"- name: Post that", notPosted + "reads .github/ or uses an action"},
				{"          TEXT: ", "the TEXT of " + notPosted + "reads github.ref_name; it is " +
					"not escaped, so read only github.repository and needs.<job>.result there"},
				{"          TEXT: ", "the TEXT of " + notPosted + "reads needs.ci.outputs.name"},
			},
		},
		{
			name: "two last steps with different bash",
			changes: withSlackJob(pushWorkflow(releaseYML, strings.NewReplacer(
				slackNeeds, "", "          echo 1\n", "          echo 0\n").Replace(slackJob))),
			findings: []wantFinding{
				{"- name: Post that", "the bash of " + notPosted + "differs from that of " + ciYML +
					", job notify; keep one bash in every copy"},
			},
		},
		{
			name: "a webhook in the job's env, in another step and in another input of the post",
			changes: withSlackJob(
				inCI(slackNeeds, slackNeeds+"    env:\n      A: "+webhook+"\n"),
				inCI("          persist-credentials: false\n      - name: Post the failure",
					"          persist-credentials: false\n        env:\n          B: "+security+
						"\n      - name: Post the failure"),
				inCI("          message: checks\n", "          message: "+webhook+"\n")),
			findings: []wantFinding{
				{"      A: ", "job notify reads the webhook PERMITIO_RND_SLACK_WEBHOOK_URL " +
					outside + " and the WEBHOOK of its last step, " + strings.TrimSpace(notPosted)},
				{"          B: ", "job notify reads the webhook " +
					"PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL " + outside},
				{"          message: ", "job notify reads the webhook " +
					"PERMITIO_RND_SLACK_WEBHOOK_URL " + outside},
			},
		},
		{
			name: "a step named like the last one in a job that does not post to Slack",
			changes: []change{
				testSteps(lastStep + "        if: ${{ always() }}\n        env:\n" +
					"          WEBHOOK: " + webhook + "\n        run: gitleaks git\n"),
			},
			findings: []wantFinding{
				{"- name: Post that", "a step under if: always() runs neither a cleanup nor a " +
					"Slack post"},
				{"          WEBHOOK: ", "job test reads the webhook " +
					"PERMITIO_RND_SLACK_WEBHOOK_URL " + outside},
				{"run: gitleaks", notStopped},
			},
		},
	})
}

// TestCheckSlackResultJob checks the if: of a job of scheduled.yml that posts to Slack the result
// of a job it needs: always() && (<that job's if:>).
func TestCheckSlackResultJob(t *testing.T) {
	t.Parallel()
	// withResultJob adds a job that posts the result of the job weekly, with lines as its needs:
	// and if:.
	withResultJob := func(lines string) []change {
		return []change{
			{
				file: scheduleYML,
				to:   validScheduled + strings.Replace(slackJob, slackNeeds, lines, 1),
			},
			inScheduled(weeklyChecks, "  PULL_REQUEST_CHECKS: weekly:test notify:test\n"),
		}
	}
	checkRepositories(t, []checkCase{
		{
			name:    "a job that posts the result of a scheduled job",
			changes: withResultJob("    needs: weekly\n" + weeklyResultIf),
		},
		{
			name:    "a job that posts to Slack and needs no job",
			changes: withResultJob("    if: " + weeklyIf + "\n"),
		},
		{
			name:    "a job that posts the result of a scheduled job without always()",
			changes: withResultJob("    needs: weekly\n    if: " + weeklyIf + "\n"),
			findings: []wantFinding{
				{"  notify:", "job notify posts to Slack after the jobs it needs, so its if: " +
					"must start"},
				{"  notify:", "job notify posts to Slack the result of the jobs it needs, so " +
					"its if: must be always() && (<their if:>)"},
			},
		},
		{
			name: "a job that posts the result of a scheduled job, or on any push",
			changes: withResultJob("    needs: weekly\n    if: always() && (" + weeklyIf + ") || " +
				"github.event_name == 'push'\n"),
			findings: []wantFinding{
				{"  notify:", "its if: must be always() && (<their if:>)"},
			},
		},
		{
			name: "a job that posts the result of a scheduled job, on a push too",
			changes: withResultJob("    needs: weekly\n    if: always() && (" +
				"github.event_name == 'push' || " + weeklyIf + ")\n"),
			findings: []wantFinding{
				{"  notify:", "job notify posts the result of job weekly, so the if: inside " +
					"its always() && (...) must be that job's: " + weeklyIf},
			},
		},
	})
}

// TestCheckInJobPosts checks the rules for a step of inJobPosts, which posts from inside the job
// that did the work, and for the job that posts the result after it.
func TestCheckInJobPosts(t *testing.T) {
	t.Parallel()
	const postStep = "      - name: Post where the secrets are to Slack\n"
	notify := strings.NewReplacer(
		slackNeeds, "    needs: [security-scan]\n"+weeklyResultIf,
		"PERMITIO_RND_SLACK_WEBHOOK_URL", "PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL",
	).Replace(slackJob)
	// withScan adds scanJob and the job that posts after it, followed by changes.
	withScan := func(changes ...change) []change {
		return append([]change{
			{file: scheduleYML, to: validScheduled + scanJob + notify},
			inScheduled(weeklyChecks, "  PULL_REQUEST_CHECKS: weekly:test security-scan:test "+
				"notify:test\n"),
		}, changes...)
	}
	checkRepositories(t, []checkCase{
		{name: "a job that posts where the secrets are, and a job after it", changes: withScan()},
		{
			name:    "a job that only posts, with the name of a step of inJobPosts",
			changes: withScan(inScheduled("      - name: Post the failure to Slack\n", postStep)),
		},
		{
			name: "a step that runs after a cancel, hides a refused post and gives no outcome",
			changes: withScan(
				inScheduled("if: ${{ failure() }}\n", "if: ${{ failure() || cancelled() }}\n"+
					"        continue-on-error: true\n"),
				inScheduled("        id: locations\n", "        id: post\n"),
				inScheduled("${{ steps.locations.outcome }}", "${{ steps.locations.conclusion }}")),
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
			name: "a job with continue-on-error, whose step posts nothing",
			changes: withScan(
				inScheduled(
					"  security-scan:\n",
					"  security-scan:\n    continue-on-error: true\n",
				),
				inScheduled("          message: verified-secrets\n",
					"          message: verified-secrets\n          dry-run: false\n"),
			),
			findings: []wantFinding{
				{"- name: Post where", "the step that posts to Slack sets dry-run"},
				{"- name: Post where", "the step of inJobPosts or its job security-scan has " +
					"continue-on-error"},
			},
		},
		{
			name: "the job posts from another step too",
			changes: withScan(
				inScheduled(postStep, "      - name: Post the result\n        id: post\n"+
					"        if: ${{ always() }}\n        uses: "+slackUses+"\n"+postStep),
			),
			findings: []wantFinding{
				{"  security-scan:", "job security-scan posts to Slack, so its last step must be"},
				{"  security-scan:", "job security-scan posts from inside the job with a step " +
					"of inJobPosts, so no other step of it may post"},
				{"- name: Scan", "the steps of a job that posts to Slack need an if:"},
				{"- name: Post where", "the steps of a job that posts to Slack need an if:"},
			},
		},
		{
			name: "only a job that does not post to Slack needs the job",
			changes: withScan(
				inScheduled("    needs: [security-scan]\n", "    needs: [weekly]\n"),
				inScheduled("  weekly:\n", "  weekly:\n    needs: [security-scan]\n")),
			findings: []wantFinding{
				{"  security-scan:", "job security-scan posts with a step of inJobPosts, so a " +
					"job that posts to Slack must need it, to report a post that did not"},
			},
		},
		{
			name: "an entry of inJobPosts whose step does not post to Slack",
			changes: withScan(inScheduled(slackUses+"\n        with:\n          webhook-url: "+
				"${{ secrets.PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL }}\n",
				"./.github/actions/post\n        with:\n")),
			findings: []wantFinding{
				{"    if: ", "inJobPosts names the step \"Post where the secrets are to " +
					"Slack\" of job security-scan, which does not post to Slack; remove the"},
			},
		},
	})
}
