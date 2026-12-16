package main

import (
	"strings"
	"testing"
)

// Parts of validScheduled that the tests replace: the if: of its job weekly, the line that declares
// the cron of that job, and the entry of that job in PULL_REQUEST_CHECKS.
const (
	weeklyIf     = "github.event.schedule == '0 1 * * 1' || inputs.mode == 'weekly'"
	weeklyEnv    = "  WEEKLY_CRON: \"0 1 * * 1\"\n"
	weeklyChecks = "  PULL_REQUEST_CHECKS: weekly:test\n"
)

// TestCheckScheduled checks the rules of scheduled.yml: each job runs on one declared cron and in
// its mode, a maintainer can start each mode by hand, and a variable that ci.yml sets too has the
// same value in both.
func TestCheckScheduled(t *testing.T) {
	t.Parallel()
	const (
		cron    = "    - cron: \"0 1 * * 1\"\n"
		options = "        options: [weekly]\n"
		needsIf = "job weekly needs the if: github.event.schedule == '<cron>' || " +
			"inputs.mode == '<mode>'"
	)
	checkRepositories(t, []checkCase{
		{
			name:    "no scheduled workflow",
			changes: []change{{file: scheduleYML, remove: true}},
		},
		{
			name:    "a job that runs in every scheduled run",
			changes: []change{inScheduled(weeklyIf, "github.event_name == 'schedule'")},
			findings: []wantFinding{
				{"  weekly:", needsIf},
			},
		},
		{
			name:    "a job that runs in every run",
			changes: []change{inScheduled("    if: "+weeklyIf+"\n", "")},
			findings: []wantFinding{
				{"  weekly:", needsIf},
			},
		},
		{
			name:    "a job that runs on a push too",
			changes: []change{inScheduled(weeklyIf, weeklyIf+" || github.event_name == 'push'")},
			findings: []wantFinding{
				{"  weekly:", needsIf},
			},
		},
		{
			name: "a job that names a cron its mode does not declare",
			changes: []change{
				inScheduled("event.schedule == '0 1 * * 1'", "event.schedule == '0 3 * * 1'"),
			},
			findings: []wantFinding{
				{"  weekly:", "job weekly's if: names the cron \"0 3 * * 1\", but WEEKLY_CRON " +
					"is \"0 1 * * 1\""},
			},
		},
		{
			name:    "a job in a mode without a cron",
			changes: []change{inScheduled("inputs.mode == 'weekly'", "inputs.mode == 'security'")},
			findings: []wantFinding{
				{"  weekly:", "job weekly runs in the mode security, but the workflow env has no " +
					"SECURITY_CRON"},
			},
		},
		{
			name: "modes that the input and the env do not both have",
			changes: []change{
				inScheduled(cron, cron+"    - cron: \"0 2 * * 4\"\n"),
				inScheduled(weeklyEnv, weeklyEnv+"  SECURITY_CRON: \"0 2 * * 4\"\n"),
				inScheduled(options, "        options: [weekly, nightly]\n"),
			},
			findings: []wantFinding{
				{
					"        options: ",
					"the input mode offers nightly, but the workflow env has no " +
						"NIGHTLY_CRON, so a run in that mode would run no job",
				},
				{"  SECURITY_CRON", "the input mode does not offer security, the mode of " +
					"SECURITY_CRON, so no one could start that mode by hand"},
			},
		},
		{
			name: "crons that on.schedule and the env do not both have once",
			changes: []change{
				inScheduled(cron, cron+cron+"    - cron: \"0 0 * * *\"\n"),
				inScheduled(weeklyEnv, weeklyEnv+
					"  E2E_CRON: \"0 1 * * 1\"\n  DRIFT_CRON: \"0 2 * * 4\"\n"+
					"  DAILY_CRON_OLD: \"0 0 * * *\"\n"),
				inScheduled(options, "        options: [weekly, e2e, drift]\n"),
			},
			findings: []wantFinding{
				{"- cron: \"0 1", "on.schedule lists the cron \"0 1 * * 1\" twice"},
				{"- cron: \"0 0", "on.schedule has the cron \"0 0 * * *\", which no " +
					"<MODE>_CRON variable in the workflow env declares"},
				{"  WEEKLY_CRON", "declares the cron \"0 1 * * 1\" as both E2E_CRON and " +
					"WEEKLY_CRON"},
				{"  DRIFT_CRON", "DRIFT_CRON = \"0 2 * * 4\", which on.schedule does not list"},
			},
		},
		{
			name:    "a variable with another value than in ci.yml",
			changes: []change{inScheduled("  HOOKS: \"28\"\n", "  HOOKS: \"27\"\n")},
			findings: []wantFinding{
				{"  HOOKS", "env sets HOOKS to \"27\", but " + ciYML + " sets it to \"28\"; " +
					"give it one value in both"},
			},
		},
	})
}

// TestCheckPullRequestChecks checks PULL_REQUEST_CHECKS of scheduled.yml: each of its jobs, none of
// which a pull request runs, has one entry, which names a job that CI needs.
func TestCheckPullRequestChecks(t *testing.T) {
	t.Parallel()
	const (
		list    = "  PULL_REQUEST_CHECKS: "
		missing = "no pull request runs job weekly, so PULL_REQUEST_CHECKS must name the job of " +
			"the CI workflow that checks the same"
		reportJob = "  weekly-report:\n    needs: format\n    if: " + pullRequestIf + "\n" +
			"    runs-on: ubuntu-24.04\n    timeout-minutes: 5\n    steps:\n" +
			"      - run: .github/scripts/wrap.sh\n"
	)
	checkRepositories(t, []checkCase{
		{
			name: "a check that runs on pull requests only",
			changes: []change{
				{
					file: ciYML,
					to:   strings.Replace(validWorkflow, "  ci:\n", reportJob+"  ci:\n", 1),
				},
				inCI("needs: [format, test]", "needs: [format, test, weekly-report]"),
				inCI("EXPECTED_JOBS: 2", "EXPECTED_JOBS: 3"),
				inCI(`PULL_REQUEST_JOBS: ""`, "PULL_REQUEST_JOBS: weekly-report"),
				inScheduled(weeklyChecks, list+"weekly:weekly-report\n"),
			},
		},
		{
			name:    "no list",
			changes: []change{inScheduled(weeklyChecks, "")},
			findings: []wantFinding{
				{"  weekly:", missing},
			},
		},
		{
			name: "entries that are not job:check, and that name no job",
			changes: []change{inScheduled(weeklyChecks, list+
				"\"weekly weekly: :test gone:test\"\n")},
			findings: []wantFinding{
				{list, "PULL_REQUEST_CHECKS entry \"weekly\" is not job:check"},
				{list, "PULL_REQUEST_CHECKS entry \"weekly:\" is not job:check"},
				{list, "PULL_REQUEST_CHECKS entry \":test\" is not job:check"},
				{list, "PULL_REQUEST_CHECKS names gone, which is not a job of this workflow"},
				{"  weekly:", missing},
			},
		},
		{
			name: "a job with two entries, one with a check that CI does not need",
			changes: []change{
				inScheduled(weeklyChecks, list+"weekly:weekly weekly:test\n"),
			},
			findings: []wantFinding{
				{list, "PULL_REQUEST_CHECKS gives job weekly the check weekly, which CI does " +
					"not need"},
				{list, "PULL_REQUEST_CHECKS names weekly twice"},
			},
		},
	})
}
