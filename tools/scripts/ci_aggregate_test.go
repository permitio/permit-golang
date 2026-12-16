package scripts

import (
	"strings"
	"testing"
)

// aggregateJobs are the jobs of the aggregate tests, one of each kind that ci.yml has: a job of
// the first stage, a job of pull requests only, the pinned and an advisory end-to-end job, a job
// of each other periodic mode, and a pull request check that waits for the first stage.
var aggregateJobs = []string{
	"prek", "dco", "e2e", "e2e-latest", "scan", "prek-upstream", "test",
}

// aggregateNeeds returns toJSON(needs) with the results of aggregateJobs, separated by commas.
func aggregateNeeds(results string) string {
	var jobs []string
	for i, result := range strings.Split(results, ",") {
		jobs = append(jobs, `"`+aggregateJobs[i]+`": {"result": "`+result+`", "outputs": {}}`)
	}
	return "{" + strings.Join(jobs, ", ") + "}"
}

// runAggregate runs ci-aggregate.sh as a pull request on which every selected job succeeded, with
// the lists of ci.yml and vars replacing or adding to that.
func runAggregate(t *testing.T, vars map[string]string, args ...string) scriptResult {
	t.Helper()
	root := t.TempDir()
	linkScripts(t, root, "ci-aggregate.sh")
	return runLinked(t, root, environ(map[string]string{
		"EVENT": "pull_request", "INPUT_MODE": "", "SCHEDULE": "", "EXPECTED_JOBS": "7",
		"NEEDS": aggregateNeeds("success,success,skipped,skipped,skipped,skipped," +
			"success"),
		"FIRST_STAGE_JOBS":  "prek",
		"PULL_REQUEST_JOBS": "dco", "E2E_JOBS": "e2e e2e-latest", "ADVISORY_JOBS": "e2e-latest",
		"SCHEDULED_JOBS": "scan:security prek-upstream:weekly",
		"SECURITY_CRON":  "23 4 * * 1,4", "WEEKLY_CRON": "41 6 * * 1",
	}, vars), "ci-aggregate.sh", args...)
}

// TestCIAggregate checks which jobs each run selects, by a run that skipped every job: the jobs
// that its mode selects fail CI, those that wait for the first stage named apart from it, and
// each other one gets a notice.
func TestCIAggregate(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, event, input, schedule string
		mode, selected               string
	}{
		{
			name: "a pull request", event: "pull_request",
			mode: "pull_request", selected: "prek dco test",
		},
		{name: "a push", event: "push", mode: "push", selected: "prek e2e e2e-latest test"},
		{
			name: "the mode pr", event: "workflow_dispatch", input: "pr", mode: "pr",
			selected: "prek test",
		},
		{
			name: "a release, which calls CI with the event of its caller", event: "push",
			input: "release", mode: "release", selected: "prek e2e e2e-latest test",
		},
		{
			name: "the pull request lane, which calls CI in the mode e2e", event: "pull_request",
			input: "e2e", mode: "e2e", selected: "prek e2e e2e-latest",
		},
		{
			name: "the mode security", event: "workflow_dispatch", input: "security",
			mode: "security", selected: "scan",
		},
		{
			name: "the security cron", event: "schedule", schedule: "23 4 * * 1,4",
			mode: "security", selected: "scan",
		},
		{
			name: "the weekly cron", event: "schedule", schedule: "41 6 * * 1", mode: "weekly",
			selected: "prek-upstream",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			run := runAggregate(t, map[string]string{
				"EVENT": tt.event, "INPUT_MODE": tt.input, "SCHEDULE": tt.schedule,
				"NEEDS": aggregateNeeds("skipped,skipped,skipped,skipped,skipped,skipped," +
					"skipped"),
			})

			run.check(t, 1)
			_, after := splitStopped(t, run.stdout)
			var notices strings.Builder
			var selected []string
			for _, job := range aggregateJobs {
				if strings.Contains(" "+tt.selected+" ", " "+job+" ") {
					selected = append(selected, job)
				} else {
					notices.WriteString("::notice title=CI::" + job + " was not selected in mode " +
						tt.mode + "\n")
				}
			}
			// The periodic modes have one job each, and no first stage.
			problems := selected[0] + " skipped, although mode " + tt.mode + " selects it"
			if len(selected) > 1 {
				problems += "; jobs that did not run, as they wait for the first stage: " +
					strings.Join(selected[1:], ", ")
			}
			want := "ci-aggregate: mode " + tt.mode + ": 7 job results\n" + notices.String() +
				"::error title=CI::Jobs that did not succeed in mode " + tt.mode + ": " +
				problems + "\n"
			if after != want {
				t.Errorf("printed:\n%s\nwant:\n%s", after, want)
			}
		})
	}
}

// TestCIAggregateResults checks what the result of each job makes of a push: only an advisory job
// may fail or be cancelled.
func TestCIAggregateResults(t *testing.T) {
	t.Parallel()
	const failed = "::error title=CI::Jobs that did not succeed in mode push: "
	for _, tt := range []struct {
		name string
		// needs are the results of aggregateJobs, of which dco, scan and prek-upstream are not
		// selected.
		needs string
		exit  int
		want  []string
	}{
		{
			name:  "every selected job succeeded",
			needs: "success,skipped,success,success,skipped,skipped,success",
			want:  []string{"ci-aggregate: every job that mode push selects succeeded\n"},
		},
		{
			name: "a failed and a cancelled job", exit: 1,
			needs: "success,skipped,cancelled,success,skipped,skipped,failure",
			want:  []string{failed + "e2e cancelled, test failure\n"},
		},
		{
			name: "a first stage that failed, so that no other job ran", exit: 1,
			needs: "failure,skipped,skipped,skipped,skipped,skipped,skipped",
			want: []string{failed + "prek failure; jobs that did not run, as they wait for the " +
				"first stage: e2e, e2e-latest, test\n"},
		},
		{
			name: "a first stage that was cancelled, and a job that a newer run cancelled", exit: 1,
			needs: "cancelled,skipped,cancelled,skipped,skipped,skipped,skipped",
			want: []string{failed + "prek cancelled, e2e cancelled; jobs that did not run, as " +
				"they wait for the first stage: e2e-latest, test\n"},
		},
		{
			name: "a job that did not run after a first stage that passed", exit: 1,
			needs: "success,skipped,success,success,skipped,skipped,skipped",
			want:  []string{failed + "test skipped, although mode push selects it\n"},
		},
		{
			name:  "a failed advisory job",
			needs: "success,skipped,success,failure,skipped,skipped,success",
			want: []string{
				"::warning title=CI::e2e-latest failure; it is advisory, so CI does not fail\n",
				"ci-aggregate: every job that mode push selects succeeded\n",
			},
		},
		{
			name:  "a cancelled advisory job",
			needs: "success,skipped,success,cancelled,skipped,skipped,success",
			want:  []string{"::warning title=CI::e2e-latest cancelled; it is advisory"},
		},
		{
			name: "a failed job that the push does not select", exit: 1,
			needs: "success,skipped,success,success,skipped,failure,success",
			want:  []string{failed + "prek-upstream failure\n"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			run := runAggregate(t, map[string]string{
				"EVENT": "push", "NEEDS": aggregateNeeds(tt.needs),
			})

			run.check(t, tt.exit, tt.want...)
			stopped, _ := splitStopped(t, run.stdout)
			results := strings.Split(tt.needs, ",")
			for i, job := range aggregateJobs {
				if !strings.Contains("\n"+stopped, "\n"+job+" "+results[i]+"\n") {
					t.Errorf("the log lacks the result of %s:\n%s", job, stopped)
				}
			}
		})
	}
	// A token that a result could guess would let it resume workflow commands.
	t.Run("a new token in each run", func(t *testing.T) {
		t.Parallel()
		first, second := runAggregate(t, nil), runAggregate(t, nil)
		if first.stdout == second.stdout {
			t.Errorf("two runs stopped workflow commands with the same token:\n%s", first.stdout)
		}
	})
}

// TestCIAggregateDidNotRun checks that a run that could not check every job fails with exit 2.
func TestCIAggregateDidNotRun(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		vars map[string]string
		args []string
		want string
	}{
		{
			name: "a job that EXPECTED_JOBS does not count",
			vars: map[string]string{"EXPECTED_JOBS": "5"},
			want: "7 job results, but EXPECTED_JOBS is 5; CI did not check every job\n",
		},
		{
			name: "EXPECTED_JOBS that is not a number",
			vars: map[string]string{"EXPECTED_JOBS": "six"},
			want: `EXPECTED_JOBS "six" is not a positive number`,
		},
		{
			name: "NEEDS that is not JSON", vars: map[string]string{"NEEDS": "{prek: success"},
			want: "NEEDS is not a JSON object of job results\n",
		},
		{
			name: "NEEDS that is a JSON array", vars: map[string]string{"NEEDS": `["prek"]`},
			want: "NEEDS is not a JSON object of job results\n",
		},
		{
			name: "no NEEDS", vars: map[string]string{"NEEDS": ""},
			want: "0 job results, but EXPECTED_JOBS is 7",
		},
		{
			name: "a result that CI does not know",
			vars: map[string]string{
				"NEEDS": aggregateNeeds("neutral,success,skipped,skipped,skipped,skipped," +
					"success"),
			},
			want: `job prek has the result "neutral", which CI does not know`,
		},
		{
			name: "a job id with a space",
			vars: map[string]string{"NEEDS": `{"a job": {"result": "success"}}`},
			want: "NEEDS has a job id with characters other than letters, digits, - and _",
		},
		{
			name: "a mode that CI does not know", vars: map[string]string{"INPUT_MODE": "nightly"},
			want: `the mode "nightly" is not one of pr, release, e2e, security and weekly`,
		},
		{
			name: "a mode that tries to issue a workflow command",
			vars: map[string]string{"INPUT_MODE": "pr\n::warning::injected"},
			want: "the mode input is not one of pr, release, e2e, security and weekly\n",
		},
		{
			name: "an event without a mode", vars: map[string]string{"EVENT": "workflow_dispatch"},
			want: `CI does not run on the event "workflow_dispatch" without a mode`,
		},
		{
			name: "a cron that no <MODE>_CRON declares",
			vars: map[string]string{"EVENT": "schedule", "SCHEDULE": "0 0 * * *"},
			want: `the cron "0 0 * * *" is not the value of any <MODE>_CRON`,
		},
		{
			name: "a cron for a mode that CI does not know",
			vars: map[string]string{
				"EVENT": "schedule", "SCHEDULE": "0 0 * * *", "NIGHTLY_CRON": "0 0 * * *",
			},
			want: "NIGHTLY_CRON names the mode nightly, which is not one of",
		},
		{
			name: "two crons with the same value",
			vars: map[string]string{
				"EVENT": "schedule", "SCHEDULE": "41 6 * * 1", "E2E_CRON": "41 6 * * 1",
			},
			want: `two <MODE>_CRON variables are "41 6 * * 1"`,
		},
		{
			name: "FIRST_STAGE_JOBS with a job that CI does not need",
			vars: map[string]string{"FIRST_STAGE_JOBS": "lint"},
			want: "FIRST_STAGE_JOBS names lint, which CI does not need\n",
		},
		{
			name: "PULL_REQUEST_JOBS with a job that CI does not need",
			vars: map[string]string{"PULL_REQUEST_JOBS": "lint"},
			want: "PULL_REQUEST_JOBS names lint, which CI does not need\n",
		},
		{
			name: "E2E_JOBS with a job that CI does not need",
			vars: map[string]string{"E2E_JOBS": "lint"},
			want: "E2E_JOBS names lint, which CI does not need\n",
		},
		{
			name: "ADVISORY_JOBS with a job that CI does not need",
			vars: map[string]string{"ADVISORY_JOBS": "lint"},
			want: "ADVISORY_JOBS names lint, which CI does not need\n",
		},
		{
			name: "SCHEDULED_JOBS with a job that CI does not need",
			vars: map[string]string{"SCHEDULED_JOBS": "lint:weekly"},
			want: "SCHEDULED_JOBS names lint, which CI does not need\n",
		},
		{
			name: "a SCHEDULED_JOBS entry that is not job:mode",
			vars: map[string]string{"SCHEDULED_JOBS": "scan"},
			want: `SCHEDULED_JOBS entry "scan" is not job:<mode>`,
		},
		{
			name: "a SCHEDULED_JOBS entry for a mode that is not periodic",
			vars: map[string]string{"SCHEDULED_JOBS": "scan:pr"},
			want: `SCHEDULED_JOBS entry "scan:pr" is not job:<mode>`,
		},
		{
			name: "arguments", args: []string{"x"},
			want: "usage: ci-aggregate.sh (it takes no arguments)",
		},
		{
			name: "no jq", vars: map[string]string{"PATH": onlyTools(t, "bash")},
			want: "jq is not installed",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			run := runAggregate(t, tt.vars, tt.args...)

			run.check(t, 2, "::error title=CI::"+tt.want)
			if strings.Count(run.stdout, "\n") != 1 {
				t.Errorf("printed more than its one error:\n%s", run.stdout)
			}
		})
	}
}
