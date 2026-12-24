package main

import (
	_ "embed"
	"strings"
	"testing"
)

// sweepWorkflow is the job of scratch-env-sweep.yml that sweeps, with the triggers, which follow
// every rule.
//
//go:embed testdata/scratch-env-sweep.yml
var sweepWorkflow string

const (
	sweepFile = ".github/workflows/scratch-env-sweep.yml"
	// sweepNotifyLines are the needs: and if: of the job that posts the result of the sweep.
	sweepNotifyLines = "    needs: sweep\n    if: >-\n" +
		"      ${{ always() && (github.event_name == 'workflow_dispatch' ||\n" +
		"      (github.event_name == 'schedule' &&\n" +
		"      (needs.sweep.result != 'success' || needs.sweep.outputs.found == '' ||\n" +
		"      needs.sweep.outputs.found != '0'))) }}\n"
)

// sweepNotify is the job notify that posts the result of the sweep.
var sweepNotify = strings.Replace(slackJob, slackNeeds, sweepNotifyLines, 1)

// withSweep returns the changes that add the sweep workflow, followed by changes.
func withSweep(changes ...change) []change {
	return append([]change{{file: sweepFile, to: sweepWorkflow + sweepNotify}}, changes...)
}

// inSweep replaces from with to in the sweep workflow.
func inSweep(from, to string) change {
	return change{file: sweepFile, from: from, to: to}
}

// TestCheckSweep checks the rules of scratch-env-sweep.yml: it runs on a schedule and on a
// manual run whose input delete defaults to false; its one sweep call passes -delete="$DELETE"
// and an age of at least 6 hours; DELETE is true only when the repository variable
// SCRATCH_ENV_SWEEP is delete; only its job sweep reads the key of the CI project, with no other
// secret; and one job posts the sweep's result to Slack, after sweep alone, on every manual run
// and on a scheduled run that found a leftover, gave no count or did not pass.
func TestCheckSweep(t *testing.T) {
	t.Parallel()
	const (
		step     = "      - name: Sweep"
		schedule = "  schedule:\n    - cron: '17 5 * * *'\n"
		dispatch = "  workflow_dispatch:\n    inputs:\n      delete:\n" +
			"        description: Delete\n        type: boolean\n        default: false\n"
		cronEnv     = "env:\n  SWEEP_CRON: '17 5 * * *'\n"
		call        = `"$RUNNER_TEMP/scratchenvs" sweep -older-than-hours 6 -delete="$DELETE"`
		variableEnv = "          SCRATCH_ENV_SWEEP: ${{ vars.SCRATCH_ENV_SWEEP }}\n"
		notifyIf    = "always() && (github.event_name == 'workflow_dispatch' || " +
			"(github.event_name == 'schedule' && (needs.sweep.result != 'success' || " +
			"needs.sweep.outputs.found == '' || needs.sweep.outputs.found != '0')))"
		flagMsg   = "; pass -delete=\"$DELETE\", once"
		hoursMsg  = "; pass at least 6, past the longest job that creates a scratch environment"
		countsMsg = "post it from one job, which needs sweep alone"
		needsMsg  = "job notify posts the sweep's result, so it needs sweep alone"
	)
	tests := []checkCase{
		{name: "the sweep as it should be", changes: withSweep()},
		{
			name: "the sweep with other forms of its flags and of the if: of its notify",
			changes: withSweep(
				inSweep(`-older-than-hours 6 -delete="$DELETE"`,
					`--older-than-hours=7 --delete=${DELETE}`),
				inSweep(sweepNotifyLines, "    needs: [sweep]\n    if: "+notifyIf+"\n")),
		},
		{
			name:    "the sweep on a push too",
			changes: withSweep(inSweep("on:\n", "on:\n  push:\n")),
			findings: []wantFinding{
				{"  push:", "the sweep runs on push; run it on a schedule and on " +
					"workflow_dispatch only"},
			},
		},
		{
			name: "the sweep deletes without the variable, whatever DELETE says, after an hour",
			changes: withSweep(
				inSweep("vars.SCRATCH_ENV_SWEEP == 'delete' && ", ""), inSweep(variableEnv, ""),
				inSweep(call, call+" -delete -older-than-hours=1")),
			findings: []wantFinding{
				{step, "the sweep passes -delete=\"$DELETE\" -delete" + flagMsg},
				{step, "the sweep passes -older-than-hours \"1\"" + hoursMsg},
				{step, "the sweep's DELETE is \"${{ (github.event_name == 'schedule' || (github" +
					".event_name == 'workflow_dispatch' && inputs.delete)) }}\"; set it to"},
				{step, "the sweep's SCRATCH_ENV_SWEEP is \"\"; set it to ${{ " +
					"vars.SCRATCH_ENV_SWEEP }}, which scratchenvs checks before it deletes"},
			},
		},
		{
			name: "the sweep always deletes, with an age of 5 hours",
			changes: withSweep(
				inSweep(`-older-than-hours 6 -delete="$DELETE"`, "-older-than-hours 5 -delete")),
			findings: []wantFinding{
				{step, "the sweep passes -delete" + flagMsg},
				{step, "the sweep passes -older-than-hours \"5\"" + hoursMsg},
			},
		},
		{
			name:    "the sweep without -delete and an age",
			changes: withSweep(inSweep(` -older-than-hours 6 -delete="$DELETE"`, "")),
			findings: []wantFinding{
				{step, "the sweep passes no -delete" + flagMsg},
				{step, "the sweep passes -older-than-hours \"\"" + hoursMsg},
			},
		},
		{
			name:    "a workflow that neither sweeps nor posts",
			changes: withSweep(inSweep(call, "true"), inSweep(sweepNotify, "")),
			findings: []wantFinding{
				{"name: ", "the sweep runs scratchenvs sweep 0 times, in the jobs []; run it " +
					"once, in the job sweep, the one job here that may read the secret"},
				{"name: ", "the sweep posts its result to Slack from 0 jobs; " + countsMsg},
			},
		},
		{
			name: "a workflow that sweeps and posts twice",
			changes: withSweep(
				inSweep(call, call+"\n          "+call),
				inSweep(sweepNotify, sweepNotify+
					strings.Replace(sweepNotify, "notify:", "again:", 1))),
			findings: []wantFinding{
				{"name: ", "the sweep runs scratchenvs sweep 2 times, in the jobs [\"sweep\" " +
					"\"sweep\"]"},
				{"name: ", "the sweep posts its result to Slack from 2 jobs; " + countsMsg},
			},
		},
		{
			name: "the sweep in a job of another name",
			changes: withSweep(
				inSweep("  sweep:\n", "  clean:\n"), inSweep("needs: sweep", "needs: clean")),
			findings: []wantFinding{
				{"name: ", "the sweep runs scratchenvs sweep 1 times, in the jobs [\"clean\"]"},
				{"PERMIT_E2E_PROJECT_KEY: ", "job clean reads the secret " +
					"PERMITIO_SDK_CI_PROJECT_API_KEY, but it is not an end-to-end job"},
				{"  notify:", needsMsg},
			},
		},
		{
			name: "a job sweep of another workflow",
			changes: withSweep(change{
				file: otherYML,
				to:   strings.Replace(sweepWorkflow, "group: scratch-env-sweep", "group: other", 1),
			}),
			findings: []wantFinding{
				{"PERMIT_E2E_PROJECT_KEY: ", "job sweep reads the secret " +
					"PERMITIO_SDK_CI_PROJECT_API_KEY, but it is not an end-to-end job"},
			},
		},
		{
			name: "the sweep reads the key in the job's env and a webhook",
			changes: withSweep(
				inSweep("    steps:\n", "    env:\n      A: "+key+"\n    steps:\n"),
				inSweep(variableEnv, variableEnv+
					"          HOOK: ${{ secrets.PERMITIO_RND_SLACK_WEBHOOK_URL }}\n")),
			findings: []wantFinding{
				{"      A: ", "job sweep reads the secret PERMITIO_SDK_CI_PROJECT_API_KEY in " +
					"its env:"},
				{"          HOOK: ", "job sweep sweeps the scratch environments and reads the " +
					"secret PERMITIO_RND_SLACK_WEBHOOK_URL; read only the secret"},
				{"          HOOK: ", "job sweep reads the webhook PERMITIO_RND_SLACK_WEBHOOK_URL"},
			},
		},
		{
			// GitHub takes an output that a job did not set as equal to '0'.
			name:    "the sweep's notify that a scheduled run without a count skips",
			changes: withSweep(inSweep(" || needs.sweep.outputs.found == '' ||\n     ", " ||")),
			findings: []wantFinding{
				{"  notify:", "gave no count or did not pass, a cancelled run included"},
			},
		},
		{
			name: "the sweep's notify needs no job and posts after every scheduled run",
			changes: withSweep(inSweep(sweepNotifyLines, "    if: always() && ("+
				"github.event_name == 'workflow_dispatch' || github.event_name == 'schedule')\n")),
			findings: []wantFinding{
				{"  notify:", needsMsg},
				{"  notify:", "job notify posts the sweep's result with the if: \"always() && " +
					"(github.event_name == 'workflow_dispatch' || github.event_name == " +
					"'schedule')\"; use " + notifyIf},
			},
		},
		{
			name:    "the sweep's notify needs another job too",
			changes: withSweep(inSweep("    needs: sweep\n", "    needs: [sweep, peek]\n")),
			findings: []wantFinding{
				{"  notify:", needsMsg},
			},
		},
	}
	// A manual run only lists unless its one input, delete, is ticked.
	for _, tt := range []struct{ name, from, to, at string }{
		{"no triggers", "on:\n" + schedule + dispatch + cronEnv, "", "name: "},
		{"no schedule", schedule + dispatch + cronEnv, dispatch, "  workflow_dispatch:"},
		{"no manual run", dispatch, "", "  schedule:"},
		{"delete ticked by default", "default: false", "default: true", "  schedule:"},
		{"delete as a string", "type: boolean", "type: string", "  schedule:"},
		{
			"a second input", dispatch, dispatch + "      age:\n        type: string\n",
			"  schedule:",
		},
	} {
		tests = append(tests, checkCase{
			name: "the sweep with " + tt.name, changes: withSweep(inSweep(tt.from, tt.to)),
			findings: []wantFinding{
				{tt.at, "the sweep runs on a schedule, and on workflow_dispatch with one " +
					"input, delete, of type boolean with default false, so that a manual run"},
			},
		})
	}
	checkRepositories(t, tests)
}
