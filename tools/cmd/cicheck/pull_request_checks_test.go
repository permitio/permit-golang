package main

import (
	"strings"
	"testing"
)

// TestCheckPullRequestChecks checks PULL_REQUEST_CHECKS: each job that no pull request runs has one
// entry, which names a job that pull requests run.
func TestCheckPullRequestChecks(t *testing.T) {
	t.Parallel()
	const (
		list      = "PULL_REQUEST_CHECKS: "
		at        = "EXPECTED_JOBS: "
		missing   = " does not run on pull requests, so PULL_REQUEST_CHECKS must name the job that"
		reportJob = "  weekly-report:\n    needs: format\n" +
			"    if: \"!inputs.mode && github.event_name == 'pull_request'\"\n" +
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
				inCI("needs: [format, test, weekly]",
					"needs: [format, test, weekly, weekly-report]"),
				inCI("EXPECTED_JOBS: 3", "EXPECTED_JOBS: 4"),
				inCI(`PULL_REQUEST_JOBS: ""`, "PULL_REQUEST_JOBS: weekly-report"),
				inCI(checks, list+"weekly:weekly-report"),
			},
		},
		{
			name:    "a periodic job and end-to-end jobs without an entry",
			changes: withE2E(inCI(list, "OTHER: ")),
			findings: []wantFinding{
				{at, "job e2e" + missing},
				{at, "job e2e-cloudpdp" + missing},
				{at, "job e2e-latest" + missing},
				{at, "job weekly" + missing},
			},
		},
		{
			name: "checks that no pull request runs",
			changes: withE2E(
				inCI(checks+" e2e:test", list+"weekly:weekly e2e:e2e-latest")),
			findings: []wantFinding{
				{at, "PULL_REQUEST_CHECKS gives job weekly the check weekly, which no " +
					"pull request runs"},
				{at, "PULL_REQUEST_CHECKS gives job e2e the check e2e-latest, which no " +
					"pull request runs"},
			},
		},
		{
			name: "entries that are not job:check, and for jobs that need none",
			changes: []change{
				inCI(checks, list+
					`"weekly:lint weekly:test test:test weekly weekly: :test"`),
			},
			findings: []wantFinding{
				{at, "PULL_REQUEST_CHECKS gives job weekly the check lint, which CI " +
					"does not need"},
				{at, "PULL_REQUEST_CHECKS names weekly twice"},
				{at, "PULL_REQUEST_CHECKS names test, which is in neither " +
					"SCHEDULED_JOBS nor E2E_JOBS"},
				{at, "PULL_REQUEST_CHECKS entry \"weekly\" is not job:check"},
				{at, "PULL_REQUEST_CHECKS entry \"weekly:\" is not job:check"},
				{at, "PULL_REQUEST_CHECKS entry \":test\" is not job:check"},
			},
		},
	})
}
