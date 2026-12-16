package main

import (
	"strings"
	"testing"
)

// sweepFixture is a scratch-env-sweep.yml, at sweepFile, that follows every rule. sweepDeleteEnv
// is the DELETE of its sweep step, and sweepCall the command line that runs the sweep.
const (
	sweepFile      = ".github/workflows/scratch-env-sweep.yml"
	sweepDeleteEnv = "          DELETE: >-\n" +
		"            ${{ vars.SCRATCH_ENV_SWEEP == 'delete' && (github.event_name == " +
		"'schedule'\n" +
		"            || (github.event_name == 'workflow_dispatch' && inputs.delete)) }}\n"
	sweepCall = "          \"$RUNNER_TEMP/scratchenvs\" sweep -older-than-hours 6 " +
		"-delete=\"$DELETE\" \\\n            -summary \"$GITHUB_STEP_SUMMARY\"\n"
	sweepFixture = "name: scratch-env-sweep\non:\n  schedule:\n    - cron: '17 5 * * *'\n" +
		"  workflow_dispatch:\n    inputs:\n      delete:\n        description: Delete\n" +
		"        type: boolean\n        default: false\n" +
		"env:\n  SWEEP_CRON: '17 5 * * *'\npermissions: {}\n" +
		"concurrency:\n  group: scratch-env-sweep\n  cancel-in-progress: false\n" +
		"jobs:\n  sweep:\n    runs-on: ubuntu-24.04\n    timeout-minutes: 60\n" +
		"    permissions:\n      contents: read\n    steps:\n" +
		"      - name: Sweep\n        env:\n" +
		"          PERMIT_E2E_PROJECT_KEY: ${{ secrets.PERMITIO_SDK_CI_PROJECT_API_KEY }}\n" +
		sweepDeleteEnv +
		"          SCRATCH_ENV_SWEEP: ${{ vars.SCRATCH_ENV_SWEEP }}\n" +
		"        run: |\n" +
		"          token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \\n')\n" +
		"          echo \"::stop-commands::$token\"\n" +
		"          trap 'echo \"::$token::\"' EXIT\n" + sweepCall
)

// withSweep adds sweepFixture to the valid repository, with from replaced by to.
func withSweep(t *testing.T, from, to string) change {
	t.Helper()
	if !strings.Contains(sweepFixture, from) {
		t.Fatalf("the sweep workflow has no %q", from)
	}
	return change{file: sweepFile, to: strings.Replace(sweepFixture, from, to, 1)}
}

// TestCheckSweep checks the rules of scratch-env-sweep.yml: it runs on a schedule and on a
// manual run whose input delete defaults to false; its one sweep call passes -delete="$DELETE"
// and an age of at least 6 hours; DELETE is true only when the repository variable
// SCRATCH_ENV_SWEEP is delete; and only its job sweep may read the key of the CI project outside
// the integration environment, with no other secret.
func TestCheckSweep(t *testing.T) {
	const (
		keyRead = "          PERMIT_E2E_PROJECT_KEY: " +
			"${{ secrets.PERMITIO_SDK_CI_PROJECT_API_KEY }}\n"
		inputMsg = "the sweep runs on a schedule, and on workflow_dispatch with one input, " +
			"delete, of type boolean with default false, so that a manual run only lists " +
			"unless it is ticked\n"
		deleteMsg = "the sweep's DELETE is "
		flagMsg   = "pass -delete=\"$DELETE\", once, so that it deletes only when its " +
			"step's DELETE says so\n"
		hoursMsg = "pass at least 6, past the longest job that creates a scratch environment " +
			"and GitHub's limit of 6 hours on a job, so that it never picks the environment of " +
			"a run that is still going\n"
	)
	at := "cicheck: " + sweepFile + ":"
	tests := []checkCase{
		{
			name:     "the sweep as it should be",
			changes:  []change{withSweep(t, "", "")},
			wantExit: exitPassed,
		},
		{
			name: "the sweep with $DELETE in braces and the flag written out",
			changes: []change{withSweep(t, `-delete="$DELETE"`,
				`--delete=${DELETE}`)},
			wantExit: exitPassed,
		},
		{
			name:     "the sweep on a push too",
			changes:  []change{withSweep(t, "on:\n", "on:\n  push:\n")},
			wantExit: exitFailed,
			wantStdout: []string{
				at + "3: the sweep runs on push; run it on a schedule and on " +
					"workflow_dispatch only\n",
			},
		},
		{
			name: "the sweep without a schedule",
			changes: []change{
				withSweep(t, "  schedule:\n    - cron: '17 5 * * *'\n", ""),
				{file: sweepFile, from: "env:\n  SWEEP_CRON: '17 5 * * *'\n", to: ""},
			},
			wantExit:   exitFailed,
			wantStdout: []string{at + "3: " + inputMsg},
		},
		{
			name: "the sweep with no triggers",
			changes: []change{withSweep(t, "on:\n  schedule:\n    - cron: '17 5 * * *'\n"+
				"  workflow_dispatch:\n    inputs:\n      delete:\n        description: Delete\n"+
				"        type: boolean\n        default: false\nenv:\n  SWEEP_CRON: '17 5 * * *'\n",
				"")},
			wantExit:   exitFailed,
			wantStdout: []string{at + "1: " + inputMsg},
		},
		{
			name:       "the sweep's input delete defaults to true",
			changes:    []change{withSweep(t, "default: false", "default: true")},
			wantExit:   exitFailed,
			wantStdout: []string{at + "3: " + inputMsg},
		},
		{
			name:       "the sweep's input delete is a string",
			changes:    []change{withSweep(t, "type: boolean", "type: string")},
			wantExit:   exitFailed,
			wantStdout: []string{at + "3: " + inputMsg},
		},
		{
			name: "the sweep has another input",
			changes: []change{withSweep(t, "    inputs:\n",
				"    inputs:\n      age:\n        type: string\n")},
			wantExit:   exitFailed,
			wantStdout: []string{at + "3: " + inputMsg},
		},
		{
			name: "the sweep deletes on a manual run without the variable",
			changes: []change{withSweep(t, sweepDeleteEnv, "          DELETE: ${{ "+
				"(github.event_name == 'workflow_dispatch' && inputs.delete) || "+
				"(github.event_name == 'schedule' && vars.SCRATCH_ENV_SWEEP == 'delete') }}\n")},
			wantExit: exitFailed,
			wantStdout: []string{
				at + "24: " + deleteMsg + "\"${{ (github.event_name == 'workflow_dispatch' && " +
					"inputs.delete) || (github.event_name == 'schedule' && " +
					"vars.SCRATCH_ENV_SWEEP == 'delete') }}\"; set it to ${{ " +
					"vars.SCRATCH_ENV_SWEEP == 'delete' && (github.event_name == 'schedule' || " +
					"(github.event_name == 'workflow_dispatch' && inputs.delete)) }}, so that " +
					"only an admin, with the repository variable SCRATCH_ENV_SWEEP, turns " +
					"deletes on\n",
			},
		},
		{
			name:       "the sweep without DELETE",
			changes:    []change{withSweep(t, sweepDeleteEnv, "")},
			wantExit:   exitFailed,
			wantStdout: []string{at + "24: " + deleteMsg + "\"\"; set it to"},
		},
		{
			name: "the sweep without SCRATCH_ENV_SWEEP",
			changes: []change{
				withSweep(t, "          SCRATCH_ENV_SWEEP: ${{ vars.SCRATCH_ENV_SWEEP }}\n", ""),
			},
			wantExit: exitFailed,
			wantStdout: []string{
				at + "24: the sweep's SCRATCH_ENV_SWEEP is \"\"; set it to " +
					"${{ vars.SCRATCH_ENV_SWEEP }}, which scratchenvs checks before it deletes\n",
			},
		},
		{
			name:       "the sweep always deletes",
			changes:    []change{withSweep(t, `-delete="$DELETE"`, "-delete")},
			wantExit:   exitFailed,
			wantStdout: []string{at + "24: the sweep passes -delete; " + flagMsg},
		},
		{
			name:     "the sweep deletes whatever DELETE says",
			changes:  []change{withSweep(t, `-delete="$DELETE"`, `-delete="$DELETE" -delete`)},
			wantExit: exitFailed,
			wantStdout: []string{
				at + "24: the sweep passes -delete=\"$DELETE\" -delete; " + flagMsg,
			},
		},
		{
			name:       "the sweep without -delete",
			changes:    []change{withSweep(t, ` -delete="$DELETE"`, "")},
			wantExit:   exitFailed,
			wantStdout: []string{at + "24: the sweep passes no -delete; " + flagMsg},
		},
		{
			name: "the sweep of environments an hour old",
			changes: []change{
				withSweep(t, "-older-than-hours 6", "-older-than-hours 1"),
			},
			wantExit:   exitFailed,
			wantStdout: []string{at + "24: the sweep passes -older-than-hours \"1\"; " + hoursMsg},
		},
		{
			name: "the sweep of environments 6 hours old, then an hour old",
			changes: []change{
				withSweep(t, "-older-than-hours 6", "-older-than-hours 6 -older-than-hours=1"),
			},
			wantExit:   exitFailed,
			wantStdout: []string{"the sweep passes -older-than-hours \"1\""},
		},
		{
			name:       "the sweep without an age",
			changes:    []change{withSweep(t, " -older-than-hours 6", "")},
			wantExit:   exitFailed,
			wantStdout: []string{at + "24: the sweep passes -older-than-hours \"\"; " + hoursMsg},
		},
		{
			name:     "the sweep that never runs scratchenvs sweep",
			changes:  []change{withSweep(t, sweepCall, "          echo nothing\n")},
			wantExit: exitFailed,
			wantStdout: []string{
				at + "1: the sweep runs scratchenvs sweep 0 times, in the jobs []; run it once, " +
					"in the job sweep, the one job here that may read the secret " +
					"PERMITIO_SDK_CI_PROJECT_API_KEY\n",
			},
		},
		{
			name:     "the sweep that runs scratchenvs sweep twice",
			changes:  []change{withSweep(t, sweepCall, sweepCall+sweepCall)},
			wantExit: exitFailed,
			wantStdout: []string{
				at + "1: the sweep runs scratchenvs sweep 2 times, in the jobs " +
					"[\"sweep\" \"sweep\"]; run it once",
			},
		},
		{
			name:     "the sweep in a job of another name",
			changes:  []change{withSweep(t, "jobs:\n  sweep:\n", "jobs:\n  clean:\n")},
			wantExit: exitFailed,
			wantStdout: []string{
				at + "1: the sweep runs scratchenvs sweep 1 times, in the jobs [\"clean\"]",
				at + "26: job clean reads the secret PERMITIO_SDK_CI_PROJECT_API_KEY outside " +
					"the integration environment",
			},
		},
		{
			name: "the sweep reads the R&D webhook too",
			changes: []change{withSweep(t, keyRead,
				keyRead+"          HOOK: ${{ secrets.PERMITIO_RND_SLACK_WEBHOOK_URL }}\n")},
			wantExit: exitFailed,
			wantStdout: []string{
				at + "27: job sweep sweeps the scratch environments and reads the secret " +
					"PERMITIO_RND_SLACK_WEBHOOK_URL; read only the secret " +
					"PERMITIO_SDK_CI_PROJECT_API_KEY there\n",
			},
		},
		{
			name: "the sweep reads the key in the job's env",
			changes: []change{withSweep(t, "    steps:\n", "    env:\n  "+keyRead+
				"    steps:\n")},
			wantExit: exitFailed,
			wantStdout: []string{
				at + "24: job sweep reads the secret PERMITIO_SDK_CI_PROJECT_API_KEY in its " +
					"env:; read it only in the env: of a step that calls the Permit API",
			},
		},
		{
			name: "another job of the sweep workflow reads the key",
			changes: []change{withSweep(t, "jobs:\n", "jobs:\n  peek:\n"+
				"    runs-on: ubuntu-24.04\n    timeout-minutes: 5\n    steps:\n"+
				"      - env:\n  "+keyRead+"        run: .github/scripts/wrap.sh\n")},
			wantExit: exitFailed,
			wantStdout: []string{
				at + "23: job peek reads the secret PERMITIO_SDK_CI_PROJECT_API_KEY outside " +
					"the integration environment",
			},
		},
		{
			name: "a job sweep of another workflow reads the key",
			changes: []change{{
				file: ".github/workflows/other-sweep.yml",
				to:   strings.Replace(sweepFixture, "group: scratch-env-sweep", "group: other", 1),
			}},
			wantExit: exitFailed,
			wantStdout: []string{
				"cicheck: .github/workflows/other-sweep.yml:26: job sweep reads the secret " +
					"PERMITIO_SDK_CI_PROJECT_API_KEY outside the integration environment",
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
