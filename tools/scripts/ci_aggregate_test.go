package scripts

import (
	"maps"
	"strings"
	"testing"
)

// aggregateJobs are the jobs of the aggregate tests, one of each kind that ci.yml has: a job of
// the first stage, a job of pull requests only, the pinned and an advisory end-to-end job, and a
// check that waits for the first stage.
var aggregateJobs = []string{"prek", "dco", "e2e", "e2e-latest", "test"}

// aggregateNeeds returns toJSON(needs) with the results of aggregateJobs, separated by commas.
func aggregateNeeds(results string) string {
	var jobs []string
	for i, result := range strings.Split(results, ",") {
		jobs = append(jobs, `"`+aggregateJobs[i]+`": {"result": "`+result+`", "outputs": {}}`)
	}
	return "{" + strings.Join(jobs, ", ") + "}"
}

// runAggregate runs ci-aggregate.sh as a pull request from a branch of the repository, on which
// every job succeeded, with the lists of ci.yml and vars replacing or adding to that.
func runAggregate(t *testing.T, vars map[string]string, args ...string) scriptResult {
	t.Helper()
	root := t.TempDir()
	linkScripts(t, root, "ci-aggregate.sh")
	return runLinked(t, root, environ(map[string]string{
		"EVENT": "pull_request", "INPUT_MODE": "", "EXPECTED_JOBS": "5",
		"HEAD_REPOSITORY": "owner/sdk", "REPOSITORY": "owner/sdk", "ACTOR": "dev",
		"NEEDS":            aggregateNeeds("success,success,success,success,success"),
		"FIRST_STAGE_JOBS": "prek", "PULL_REQUEST_JOBS": "dco",
		"E2E_JOBS": "e2e e2e-latest", "ADVISORY_JOBS": "e2e-latest",
	}, vars), "ci-aggregate.sh", args...)
}

// TestCIAggregate checks which jobs each run selects, by a run that skipped every job: the jobs
// that its mode selects fail CI, those that wait for the first stage named apart from it, and
// each other one gets a notice.
func TestCIAggregate(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, event, input string
		mode, selected     string
	}{
		{
			name: "a pull request", event: "pull_request",
			mode: "pull_request", selected: "prek dco e2e e2e-latest test",
		},
		{name: "a push", event: "push", mode: "push", selected: "prek e2e e2e-latest test"},
		{
			name: "a manual run", event: "workflow_dispatch", mode: "manual",
			selected: "prek e2e e2e-latest test",
		},
		{
			name:  "a release, which calls CI with the event of its caller",
			event: "workflow_dispatch", input: "release", mode: "release",
			selected: "prek e2e e2e-latest test",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			run := runAggregate(t, map[string]string{
				"EVENT": tt.event, "INPUT_MODE": tt.input,
				"NEEDS": aggregateNeeds("skipped,skipped,skipped,skipped,skipped"),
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
			problems := selected[0] + " skipped, although mode " + tt.mode + " selects it; jobs " +
				"that did not run, as they wait for the first stage: " +
				strings.Join(selected[1:], ", ")
			want := "ci-aggregate: mode " + tt.mode + ": 5 job results\n" + notices.String() +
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
		// needs are the results of aggregateJobs, of which dco is not selected.
		needs string
		exit  int
		want  []string
	}{
		{
			name:  "every selected job succeeded",
			needs: "success,skipped,success,success,success",
			want:  []string{"ci-aggregate: every job that mode push selects succeeded\n"},
		},
		{
			name: "a failed and a cancelled job", exit: 1,
			needs: "success,skipped,cancelled,success,failure",
			want:  []string{failed + "e2e cancelled, test failure\n"},
		},
		{
			name: "a first stage that failed, so that no other job ran", exit: 1,
			needs: "failure,skipped,skipped,skipped,skipped",
			want: []string{failed + "prek failure; jobs that did not run, as they wait for the " +
				"first stage: e2e, e2e-latest, test\n"},
		},
		{
			name: "a first stage that was cancelled, and a job that a newer run cancelled", exit: 1,
			needs: "cancelled,skipped,cancelled,skipped,skipped",
			want: []string{failed + "prek cancelled, e2e cancelled; jobs that did not run, as " +
				"they wait for the first stage: e2e-latest, test\n"},
		},
		{
			name: "a job that did not run after a first stage that passed", exit: 1,
			needs: "success,skipped,success,success,skipped",
			want:  []string{failed + "test skipped, although mode push selects it\n"},
		},
		{
			name:  "a failed advisory job",
			needs: "success,skipped,success,failure,success",
			want: []string{
				"::warning title=CI::e2e-latest failure; it is advisory, so CI does not fail\n",
				"ci-aggregate: every job that mode push selects succeeded\n",
			},
		},
		{
			name:  "a cancelled advisory job",
			needs: "success,skipped,success,cancelled,success",
			want:  []string{"::warning title=CI::e2e-latest cancelled; it is advisory"},
		},
		{
			name: "a failed job that the push does not select", exit: 1,
			needs: "success,failure,success,success,success",
			want:  []string{failed + "dco failure\n"},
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

// TestCIAggregateNoKey checks that a pull request whose run gets no API key, so that GitHub skipped
// the live tests, never passes, and that the error says why and what a maintainer does.
func TestCIAggregateNoKey(t *testing.T) {
	t.Parallel()
	const (
		skipped = "success,success,skipped,skipped,success"
		fork    = "::error title=CI::The live tests did not run, as a pull request from a fork " +
			"gets no API key. A maintainer cherry-picks its commits onto a branch of this " +
			"repository and opens a pull request from it.\n"
		dependabot = "::error title=CI::The live tests did not run, as a run that Dependabot " +
			"starts gets no API key. A maintainer reviews the update and pushes a commit to its " +
			"branch, an empty one will do: the run of that push gets the key.\n"
		failed = "::error title=CI::Jobs that did not succeed in mode pull_request: "
	)
	for _, tt := range []struct {
		name string
		vars map[string]string
		exit int
		// want is what the script prints after the results.
		want string
	}{
		{
			name: "a pull request from a fork", exit: 1,
			vars: map[string]string{"HEAD_REPOSITORY": "fork/sdk"}, want: fork,
		},
		{
			name: "a pull request from a fork that was deleted", exit: 1,
			vars: map[string]string{"HEAD_REPOSITORY": ""}, want: fork,
		},
		{
			name: "a run that Dependabot started", exit: 1,
			vars: map[string]string{"ACTOR": "dependabot[bot]"}, want: dependabot,
		},
		{
			name: "a fork whose tests failed too", exit: 1,
			vars: map[string]string{
				"HEAD_REPOSITORY": "fork/sdk",
				"NEEDS":           aggregateNeeds("success,success,skipped,skipped,failure"),
			},
			want: failed + "test failure\n" + fork,
		},
		{
			name: "a fork whose first stage failed", exit: 1,
			vars: map[string]string{
				"HEAD_REPOSITORY": "fork/sdk",
				"NEEDS":           aggregateNeeds("failure,skipped,skipped,skipped,skipped"),
			},
			want: failed + "prek failure; jobs that did not run, as they wait for the first " +
				"stage: dco, test\n" + fork,
		},
		{
			name: "a branch of the repository, whose run gets the key", exit: 1,
			want: failed + "e2e skipped, although mode pull_request selects it, e2e-latest " +
				"skipped, although mode pull_request selects it\n",
		},
		{
			name: "a push, whose run gets the key", exit: 1,
			vars: map[string]string{
				"EVENT": "push", "HEAD_REPOSITORY": "", "ACTOR": "dependabot[bot]",
				"NEEDS": aggregateNeeds("success,success,skipped,success,success"),
			},
			want: "::error title=CI::Jobs that did not succeed in mode push: e2e skipped, " +
				"although mode push selects it\n",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			vars := map[string]string{"NEEDS": aggregateNeeds(skipped)}
			maps.Copy(vars, tt.vars)

			run := runAggregate(t, vars)

			run.check(t, tt.exit)
			_, after := splitStopped(t, run.stdout)
			if _, errors, _ := strings.Cut(after, " job results\n"); errors != tt.want {
				t.Errorf("printed:\n%s\nwant:\n%s", errors, tt.want)
			}
		})
	}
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
			vars: map[string]string{"EXPECTED_JOBS": "4"},
			want: "5 job results, but EXPECTED_JOBS is 4; CI did not check every job\n",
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
			want: "0 job results, but EXPECTED_JOBS is 5",
		},
		{
			name: "a result that CI does not know",
			vars: map[string]string{
				"NEEDS": aggregateNeeds("neutral,success,success,success,success"),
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
			want: `the mode "nightly" is not release, the one mode that a call passes`,
		},
		{
			name: "a mode that tries to issue a workflow command",
			vars: map[string]string{"INPUT_MODE": "release\n::warning::injected"},
			want: "the mode input is not release, the one mode that a call passes\n",
		},
		{
			name: "an event that CI does not run on", vars: map[string]string{"EVENT": "schedule"},
			want: `CI does not run on the event "schedule"`,
		},
		{
			name: "a pull request without the name of the repository",
			vars: map[string]string{"HEAD_REPOSITORY": "", "REPOSITORY": ""},
			want: "REPOSITORY is not set, so whether the run gets the API key is not known\n",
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
