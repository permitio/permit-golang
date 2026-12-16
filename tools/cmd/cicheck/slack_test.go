package main

import (
	"strings"
	"testing"
)

// slackJob is a job that posts to Slack with a script of .github/scripts, as the CI workflow's
// notify-gate-failure does: every step under always(), slackPost with the id post, and fallback,
// the step that posts that the run failed, last, whose bash has more than maxRunLines lines and
// no stop-commands lines.
const (
	slackPostRun = "        run: |\n" +
		"          token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \\n')\n" +
		"          echo \"::stop-commands::$token\"\n" +
		"          trap 'echo \"::$token::\"' EXIT\n" +
		"          echo \"::$token::\"\n          trap - EXIT\n" +
		"          node .github/scripts/ci-failure-slack.ts\n"
	slackPost = "      - name: Post the failure to Slack\n        id: post\n" +
		"        if: ${{ always() }}\n        env:\n" +
		"          PERMITIO_RND_SLACK_WEBHOOK_URL:" +
		" ${{ secrets.PERMITIO_RND_SLACK_WEBHOOK_URL }}\n" +
		slackPostRun
	fallbackIf  = "        if: ${{ always() && steps.post.outcome != 'success' }}\n"
	fallbackRun = "        run: |\n          set -euo pipefail\n" +
		"          echo 1\n          echo 2\n          echo 3\n          echo 4\n" +
		"          echo 5\n          echo 6\n          echo 7\n          echo 8\n          echo 9\n"
	fallback = "      - name: Post that the run failed\n" + fallbackIf + "        env:\n" +
		"          WEBHOOK: ${{ secrets.PERMITIO_RND_SLACK_WEBHOOK_URL }}\n" +
		"          SECRET_NAME: PERMITIO_RND_SLACK_WEBHOOK_URL\n" + fallbackRun
	slackCheckout = "      - name: Checkout\n        if: ${{ always() }}\n" +
		"        uses: actions/checkout@" + checkoutSHA + "  # v7.0.1\n" +
		"        with:\n          persist-credentials: false\n"
	slackNeeds = "    needs: ci\n" +
		"    if: always() && !inputs.mode && github.event_name == 'push' && " +
		"needs.ci.result != 'success'\n"
	slackJob = "  notify:\n" + slackNeeds +
		"    runs-on: ubuntu-24.04\n    timeout-minutes: 5\n    steps:\n" +
		slackCheckout + slackPost + fallback
	slackScript = ".github/scripts/ci-failure-slack.ts"
)

// withSlackJob returns the changes that add slackJob, with from replaced by to, to the CI
// workflow, and the Slack script it runs to the scripts.
func withSlackJob(from, to string) []change {
	return []change{
		{file: ciYML, to: validWorkflow + strings.Replace(slackJob, from, to, 1)},
		{file: slackScript, to: "process.exitCode = 0;\n"},
	}
}

// TestCheckSlackPosts checks the rules for a job that posts to Slack with a script of
// .github/scripts, and for its last step, which posts that the run failed when the script did
// not post.
func TestCheckSlackPosts(t *testing.T) {
	const (
		release     = ".github/workflows/release.yml"
		tagWatchdog = ".github/workflows/tag-watchdog.yml"
		goNotify    = "          \"$RUNNER_TEMP/notify\" -channel ops -result PASS\n"
		jobSteps    = "    runs-on: ubuntu-24.04\n    timeout-minutes: 5\n    steps:\n"
	)
	tests := []checkCase{
		{
			name: "a job that posts to Slack with a script", changes: withSlackJob("", ""),
			wantExit: exitPassed,
			wantStdout: []string{
				"cicheck: checked 1 workflows, 4 jobs, 9 steps and 3 scripts\ncicheck: PASS\n",
			},
		},
		{
			name: "a step that posts with the Slack action",
			changes: withSlackJob(slackCheckout, slackCheckout+
				"      - if: ${{ always() }}\n        uses: slackapi/slack-github-action@"+
				checkoutSHA+"  # v3.0.1\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"posts with slackapi/slack-github-action; post through a .github/scripts " +
					"*-slack.ts script instead",
			},
		},
		{
			name: "a Slack script's step with continue-on-error",
			changes: withSlackJob("        id: post\n",
				"        id: post\n        continue-on-error: true\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: .github/workflows/ci.yml:86: the step runs a Slack script with " +
					"continue-on-error, which would turn a post that Slack refused into a pass\n",
			},
		},
		{
			name: "a job that posts to Slack with continue-on-error",
			changes: withSlackJob("    timeout-minutes: 5\n",
				"    timeout-minutes: 5\n    continue-on-error: true\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: .github/workflows/ci.yml:75: job notify runs a Slack script with " +
					"continue-on-error, which would turn a post that Slack refused into a pass\n",
			},
		},
		{
			name: "a job that posts to Slack after CI without always()",
			changes: withSlackJob("    if: always() && !inputs.mode",
				"    if: failure() && !inputs.mode"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: .github/workflows/ci.yml:75: job notify posts to Slack after the jobs " +
					"it needs, so its if: must start with always(), to post after a cancelled " +
					"run too\n",
			},
		},
		{
			name:     "a Slack script's step without the id post",
			changes:  withSlackJob("        id: post\n", "        id: slack\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: .github/workflows/ci.yml:75: job notify runs a Slack script in a step " +
					"without the id post; give that step id: post, which its last step reads\n",
			},
		},
		{
			name: "a job with two steps that run a Slack script",
			changes: withSlackJob(slackPost, slackPost+strings.Replace(slackPost,
				"        id: post\n", "", 1)),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: .github/workflows/ci.yml:75: job notify runs a Slack script in 2 " +
					"steps; post from one step, with the id post\n",
			},
		},
		{
			name:     "a job that posts to Slack without the step that posts that the run failed",
			changes:  withSlackJob(fallback, ""),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: .github/workflows/ci.yml:75: job notify posts to Slack, so its last " +
					"step must be \"Post that the run failed\", which posts when the script did " +
					"not\n",
			},
		},
		{
			name:     "a step after the one that posts that the run failed",
			changes:  withSlackJob(fallbackRun, fallbackRun+slackCheckout),
			wantExit: exitFailed,
			wantStdout: []string{
				"job notify posts to Slack, so its last step must be \"Post that the run failed\"",
			},
		},
		{
			name: "the step that posts that the run failed with another if:",
			changes: withSlackJob(fallbackIf,
				"        if: ${{ always() && steps.post.outcome == 'failure' }}\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: .github/workflows/ci.yml:98: \"Post that the run failed\" needs the " +
					"if: ${{ always() && steps.post.outcome != 'success' }}, so it posts " +
					"whenever the script's post did not succeed\n",
			},
		},
		{
			name: "the step that posts that the run failed with continue-on-error",
			changes: withSlackJob(fallbackIf,
				fallbackIf+"        continue-on-error: true\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: .github/workflows/ci.yml:98: \"Post that the run failed\" has " +
					"continue-on-error, which would turn a post that Slack refused into a pass\n",
			},
		},
		{
			name: "the step that posts that the run failed runs a script of .github",
			changes: withSlackJob("          set -euo pipefail\n",
				"          set -euo pipefail\n          .github/scripts/wrap.sh\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: .github/workflows/ci.yml:98: \"Post that the run failed\" reads " +
					".github/ or uses an action; it must need nothing that the checkout brings, " +
					"as it posts when the checkout failed too\n",
			},
		},
		{
			name: "the step that posts that the run failed uses an action",
			changes: withSlackJob(fallbackIf, fallbackIf+
				"        uses: actions/checkout@"+checkoutSHA+"  # v7.0.1\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"\"Post that the run failed\" reads .github/ or uses an action",
			},
		},
		{
			name: "two steps that post that the run failed with different bash",
			changes: append(withSlackJob("", ""), change{
				file: release,
				to: "on: push\njobs:\n" + strings.Replace(
					strings.Replace(slackJob, slackNeeds, "", 1),
					"          echo 1\n", "          echo 0\n", 1),
			}),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: .github/workflows/release.yml:24: the bash of \"Post that the run " +
					"failed\" differs from that of .github/workflows/ci.yml, job notify; keep " +
					"one bash in every copy, which run-failed-step.test.ts runs\n",
			},
		},
		{
			name: "the step that posts that the run failed with another webhook than the post",
			changes: withSlackJob(
				"          WEBHOOK: ${{ secrets.PERMITIO_RND_SLACK_WEBHOOK_URL }}\n",
				"          WEBHOOK: ${{ secrets.PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL }}\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: .github/workflows/ci.yml:98: \"Post that the run failed\" must post " +
					"to the webhook of the script's post: its WEBHOOK, and the post's " +
					"PERMITIO_RND_SLACK_WEBHOOK_URL, must both be " +
					"${{ secrets.PERMITIO_RND_SLACK_WEBHOOK_URL }}\n",
			},
		},
		{
			name: "the step that posts that the run failed names another secret",
			changes: withSlackJob("          SECRET_NAME: PERMITIO_RND_SLACK_WEBHOOK_URL\n",
				"          SECRET_NAME: OTHER_WEBHOOK\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: .github/workflows/ci.yml:98: \"Post that the run failed\" sets " +
					"SECRET_NAME to \"OTHER_WEBHOOK\"; name " + rndWebhook + " or " +
					securityWebhook + "\n",
			},
		},
		{
			name: "a step of a job that posts to Slack without always()",
			changes: withSlackJob("      - name: Checkout\n        if: ${{ always() }}\n",
				"      - name: Checkout\n        if: success()\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: .github/workflows/ci.yml:81: the steps of a job that posts to Slack " +
					"need an if: that starts with always(), such as ${{ always() }}, so the post " +
					"runs whatever came before\n",
			},
		},
		{
			name: "a step of a job that posts to Slack with always() after another function",
			changes: withSlackJob("      - name: Checkout\n        if: ${{ always() }}\n",
				"      - name: Checkout\n        if: ${{ failure() && always() }}\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: .github/workflows/ci.yml:81: the steps of a job that posts to Slack",
			},
		},
		{
			name:     "a Slack script that does not exist",
			changes:  withSlackJob("ci-failure-slack.ts", "ci-failures-slack.ts"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: .github/workflows/ci.yml:86: the step runs " +
					".github/scripts/ci-failures-slack.ts, which does not exist\n",
			},
		},
		{
			name: "a second Slack script in the step that does not exist",
			changes: withSlackJob("          node .github/scripts/ci-failure-slack.ts\n",
				"          node .github/scripts/ci-failure-slack.ts\n"+
					"          node .github/scripts/bench-slack.ts\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: .github/workflows/ci.yml:86: the step runs " +
					".github/scripts/bench-slack.ts, which does not exist\n",
			},
		},
		{
			name: "a job that posts to Slack and needs no job, with an if: without always()",
			changes: append(withSlackJob("", ""), change{
				file: release,
				to: "on: push\njobs:\n" + strings.Replace(slackJob, slackNeeds,
					"    if: github.event_name == 'push'\n", 1),
			}),
			wantExit: exitPassed,
		},
		{
			name: "a step named like the last step of a Slack post outside a job that posts",
			changes: []change{inCI("          go test ./...\n  weekly:\n",
				"          go test ./...\n"+fallback+"  weekly:\n")},
			wantExit: exitFailed,
			wantStdout: []string{
				"a step under if: always() runs neither a cleanup nor a Slack post",
				notWrappedMessage,
			},
		},
		{
			name: "a step under always() that posts with notify, which goNotifySteps does not name",
			changes: []change{inCI("          go test ./...\n  weekly:\n",
				"          go test ./...\n"+alwaysSlackStep+"  weekly:\n")},
			wantExit: exitFailed,
			wantStdout: []string{
				"a step under if: always() runs neither a cleanup nor a Slack post",
			},
		},
		{
			name: "a run block over eight command lines that posts with notify, unnamed",
			changes: []change{inCI("          go test ./...\n  weekly:\n",
				"          go test ./...\n"+longRunStep(8)+goNotify+"  weekly:\n")},
			wantExit: exitFailed,
			wantStdout: []string{
				"run: has 9 command lines after its stop lines, more than 8",
			},
		},
		{
			name: "a step that goNotifySteps names, under always() and over eight lines",
			changes: []change{{
				file: tagWatchdog,
				to: "on: push\njobs:\n  watchdog:\n" + jobSteps + strings.Replace(alwaysSlackStep,
					goNotify, strings.Repeat("          true\n", 8)+goNotify, 1),
			}},
			wantExit: exitPassed,
		},
		{
			// release.yml posts with release-slack.ts, so no step of it may post with notify.
			name: "a step of release.yml under always() and over eight lines that runs notify",
			changes: []change{{
				file: release,
				to: "on: push\njobs:\n  verify:\n" + jobSteps + strings.Replace(alwaysSlackStep,
					goNotify, strings.Repeat("          true\n", 8)+goNotify, 1),
			}},
			wantExit: exitFailed,
			wantStdout: []string{
				"a step under if: always() runs neither a cleanup nor a Slack post",
				"run: has 9 command lines after its stop lines, more than 8",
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

// notWrappedMessage is the start of the finding for a run: that does not stop workflow commands.
const notWrappedMessage = "run: does not start with the three lines that stop workflow commands"

// TestCheckSlackResultJob checks the if: of a job of the CI workflow that posts to Slack the result
// of a job it needs, other than CI: always() && (<that job's if:>), whose inner if: the rules of
// the job's list check.
func TestCheckSlackResultJob(t *testing.T) {
	const (
		weeklyIf = "(!inputs.mode && github.event.schedule == '0 1 * * 1') || " +
			"inputs.mode == 'weekly'"
		resultIf  = "    if: always() && (" + weeklyIf + ")\n"
		scheduled = "SCHEDULED_JOBS: weekly:weekly weekly-notify:weekly"
		resultJob = "  weekly-notify:\n    needs: weekly\n" + resultIf +
			"    runs-on: ubuntu-24.04\n    timeout-minutes: 5\n    steps:\n" +
			slackCheckout + slackPost + fallback
	)
	withResultJob := func(from, to string) []change {
		return []change{
			{file: ciYML, to: validWorkflow + strings.Replace(resultJob, from, to, 1)},
			{file: slackScript, to: "process.exitCode = 0;\n"},
			inCI("needs: [test, weekly]", "needs: [test, weekly, weekly-notify]"),
			inCI("EXPECTED_JOBS: 2", "EXPECTED_JOBS: 3"),
			inCI("SCHEDULED_JOBS: weekly:weekly", scheduled),
		}
	}
	tests := []checkCase{
		{
			name: "a job that posts the result of a scheduled job", changes: withResultJob("", ""),
			wantExit: exitPassed,
		},
		{
			name:     "a job that posts the result of a scheduled job without always()",
			changes:  withResultJob(resultIf, "    if: "+weeklyIf+"\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: .github/workflows/ci.yml:75: job weekly-notify posts to Slack the " +
					"result of the jobs it needs, so its if: must be always() && (<their if:>), " +
					"to post in the runs that select them, a cancelled run included\n",
			},
		},
		{
			name: "a job that posts the result of a scheduled job, on a push too",
			changes: append(withResultJob(resultIf, "    if: always() && ((!inputs.mode && "+
				"(github.event_name == 'push' || github.event.schedule == '0 1 * * 1')) || "+
				"inputs.mode == 'weekly')\n"),
				inCI("ADVISORY_JOBS: \"\"", "ADVISORY_JOBS: weekly-notify")),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: .github/workflows/ci.yml:75: job weekly-notify posts the result of job " +
					"weekly, so the if: inside its always() && (...) must be that job's: " +
					weeklyIf + "\n",
			},
		},
		{
			name: "a job of the CI workflow that posts to Slack and needs no job",
			changes: append(withResultJob("    needs: weekly\n"+resultIf, "    if: >-\n"+
				"      (!inputs.mode && (github.event_name == 'pull_request' || "+
				"github.event_name == 'push'))\n      || inputs.mode == 'pr' || "+
				"inputs.mode == 'release'\n"),
				inCI(scheduled, "SCHEDULED_JOBS: weekly:weekly")),
			wantExit: exitPassed,
		},
		{
			name: "a job that posts the result of a scheduled job, outside SCHEDULED_JOBS",
			changes: append(withResultJob("", ""), inCI(
				scheduled, "SCHEDULED_JOBS: weekly:weekly")),
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: .github/workflows/ci.yml:75: job weekly-notify's if: depends on the " +
					"schedule; list it in SCHEDULED_JOBS as weekly-notify:<mode>",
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

// inJobScan is a job that posts where the secrets are from inside the job, with the step that
// inJobPosts names, and inJobNotifyIf the if: of the job that posts the result after it, both on
// the weekly schedule, as the CI workflow's security-scan and security-notify are on theirs.
const (
	inJobWeeklyIf = "(!inputs.mode && github.event.schedule == '0 1 * * 1') || " +
		"inputs.mode == 'weekly'"
	inJobScan = "  security-scan:\n    if: " + inJobWeeklyIf + "\n" +
		"    runs-on: ubuntu-24.04\n    timeout-minutes: 5\n" +
		"    outputs:\n      locations: ${{ steps.locations.outcome }}\n    steps:\n" +
		"      - name: Scan\n        run: .github/scripts/wrap.sh\n" +
		"      - name: Post where the secrets are to Slack\n        id: locations\n" +
		"        if: ${{ failure() }}\n        env:\n" +
		"          PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL:" +
		" ${{ secrets.PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL }}\n" +
		"        run: |\n" +
		"          token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \\n')\n" +
		"          echo \"::stop-commands::$token\"\n" +
		"          trap 'echo \"::$token::\"' EXIT\n" +
		"          echo \"::$token::\"\n          trap - EXIT\n" +
		"          node .github/scripts/security-slack.ts\n"
	inJobNotifyIf = "    if: always() && (" + inJobWeeklyIf + ")\n"
	inJobScript   = ".github/scripts/security-slack.ts"
)

// withInJobPost returns the changes that add inJobScan and the job that posts after it, with
// from replaced by to in the two, to the CI workflow, and the Slack scripts they run.
func withInJobPost(from, to string) []change {
	toSecurity := strings.NewReplacer("PERMITIO_RND_SLACK_WEBHOOK_URL",
		"PERMITIO_SECURITY_ALERTS_SLACK_WEBHOOK_URL", "ci-failure-slack.ts", "security-slack.ts")
	notify := "  notify:\n    needs: [security-scan]\n" + inJobNotifyIf +
		"    runs-on: ubuntu-24.04\n    timeout-minutes: 5\n    steps:\n" +
		slackCheckout + toSecurity.Replace(slackPost) + toSecurity.Replace(fallback)
	workflow := strings.NewReplacer(
		"    needs: [test, weekly]\n", "    needs: [test, weekly, security-scan, notify]\n",
		"EXPECTED_JOBS: 2\n", "EXPECTED_JOBS: 4\n",
		"SCHEDULED_JOBS: weekly:weekly\n",
		"SCHEDULED_JOBS: weekly:weekly security-scan:weekly notify:weekly\n",
	).Replace(validWorkflow)
	return []change{
		{file: ciYML, to: workflow + strings.Replace(inJobScan+notify, from, to, 1)},
		{file: inJobScript, to: "process.exitCode = 0;\n"},
		{file: slackScript, to: "process.exitCode = 0;\n"},
	}
}

// TestCheckInJobPosts checks the rules for a step of inJobPosts, which posts from inside the job
// that did the work, and for the job that posts the result after it.
func TestCheckInJobPosts(t *testing.T) {
	const inJobPost = "      - name: Post where the secrets are to Slack\n"
	tests := []checkCase{
		{
			name:       "a job that posts where the secrets are, and a job after it that posts",
			changes:    withInJobPost("", ""),
			wantExit:   exitPassed,
			wantStdout: []string{"cicheck: checked 1 workflows, 5 jobs, 11 steps and 4 scripts\n"},
		},
		{
			name: "the step with continue-on-error",
			changes: withInJobPost("        id: locations\n",
				"        id: locations\n        continue-on-error: true\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"the step of inJobPosts or its job security-scan has continue-on-error, which " +
					"would turn a post that Slack refused into a pass\n",
			},
		},
		{
			name: "the step runs a Slack script that does not exist",
			changes: withInJobPost("          node .github/scripts/security-slack.ts\n  notify:",
				"          node .github/scripts/security-alerts-slack.ts\n  notify:"),
			wantExit: exitFailed,
			wantStdout: []string{
				"the step runs .github/scripts/security-alerts-slack.ts, which does not exist\n",
			},
		},
		{
			name: "the step runs two Slack scripts",
			changes: withInJobPost("          node .github/scripts/security-slack.ts\n",
				"          node .github/scripts/security-slack.ts\n"+
					"          node .github/scripts/ci-failure-slack.ts\n"),
			wantExit:   exitFailed,
			wantStdout: []string{"the step of inJobPosts runs 2 Slack scripts; run one\n"},
		},
		{
			name: "the step runs after a cancel",
			changes: withInJobPost("        if: ${{ failure() }}\n",
				"        if: ${{ failure() || cancelled() }}\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"the step of inJobPosts needs the if: ${{ failure() }}, so it posts when a step " +
					"before it failed, and not after a cancel\n",
			},
		},
		{
			name:     "the step with another id",
			changes:  withInJobPost("        id: locations\n", "        id: post\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"the step of inJobPosts needs the id locations, whose outcome its job gives as " +
					"an output\n",
			},
		},
		{
			name: "the job without the output of the step's outcome",
			changes: withInJobPost("      locations: ${{ steps.locations.outcome }}\n",
				"      locations: ${{ steps.locations.conclusion }}\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"job security-scan posts with a step of inJobPosts, so it needs an output " +
					"whose value is ${{ steps.locations.outcome }}, which the job that posts " +
					"the result reports\n",
			},
		},
		{
			name:     "no job that posts to Slack needs the job",
			changes:  withInJobPost("    needs: [security-scan]\n", "    needs: [test]\n"),
			wantExit: exitFailed,
			wantStdout: []string{
				"job security-scan posts with a step of inJobPosts, so a job that posts to Slack " +
					"with a script must need it, to report a post that did not succeed\n",
			},
		},
		{
			name: "the job runs another Slack script",
			changes: withInJobPost(inJobPost, "      - name: Post the result\n"+
				"        id: post\n        if: ${{ always() }}\n"+
				"        run: node .github/scripts/ci-failure-slack.ts\n"+inJobPost),
			wantExit: exitFailed,
			wantStdout: []string{
				"job security-scan posts from inside the job with a step of inJobPosts, so it " +
					"may run no other Slack script; post the result from a job that only posts\n",
			},
		},
		{
			name: "an entry of inJobPosts whose step runs no Slack script",
			changes: withInJobPost("          node .github/scripts/security-slack.ts\n"+
				"  notify:", "          .github/scripts/wrap.sh\n  notify:"),
			wantExit: exitFailed,
			wantStdout: []string{
				"inJobPosts names the step \"Post where the secrets are to Slack\" of job " +
					"security-scan, which runs no Slack script; remove the entry\n",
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
