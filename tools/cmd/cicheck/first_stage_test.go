package main

import "testing"

// TestCheckFirstStage checks the rules of FIRST_STAGE_JOBS, the jobs that check formatting and
// linting before any other job of the CI workflow starts.
func TestCheckFirstStage(t *testing.T) {
	t.Parallel()
	const (
		list  = "FIRST_STAGE_JOBS: format"
		at    = "EXPECTED_JOBS: "
		waits = ", so that it does not run when formatting or linting fails"
	)
	// withLint adds lint, a second job of the first stage, followed by changes.
	withLint := func(changes ...change) []change {
		return append([]change{
			inCI("  format:\n", "  lint:\n    runs-on: ubuntu-24.04\n    timeout-minutes: 5\n"+
				"    steps:\n      - run: .github/scripts/wrap.sh\n  format:\n"),
			inCI("needs: [format, test]", "needs: [format, lint, test]"),
			inCI("EXPECTED_JOBS: 2", "EXPECTED_JOBS: 3"),
			inCI(list, "FIRST_STAGE_JOBS: format lint"),
		}, changes...)
	}
	checkRepositories(t, []checkCase{
		{
			name:    "a first stage of two jobs",
			changes: withLint(inCI(testNeeds, "  test:\n    needs: [lint, format]\n")),
		},
		{
			name:    "a job that waits for one of the two jobs of the first stage",
			changes: withLint(),
			findings: []wantFinding{
				{"  test:", "job test must need lint, a job in FIRST_STAGE_JOBS" + waits},
			},
		},
		{
			name: "jobs that do not wait for the first stage",
			changes: withE2E(
				inCI(testNeeds, "  test:\n"),
				inCI("  e2e-latest:\n    needs: [format]\n", "  e2e-latest:\n    needs: test\n")),
			findings: []wantFinding{
				{"  test:", "job test must need format, a job in FIRST_STAGE_JOBS" + waits},
				{"  e2e-latest:", "job e2e-latest must need format, a job in FIRST_STAGE_JOBS"},
			},
		},
		{
			// With a status function in its if:, a job runs whatever the jobs it needs did.
			name: "jobs that run after a first stage that failed",
			changes: withE2E(
				inCI(testNeeds, testNeeds+"    if: ${{ !cancelled() }}\n"),
				inCI("  e2e:\n    needs: format\n    if: >-\n      github",
					"  e2e:\n    needs: format\n    if: >-\n      !cancelled() || github")),
			findings: []wantFinding{
				{"  test:", "job test runs in every run of this workflow, so it must have no if:"},
				{"  e2e:", "job e2e is in E2E_JOBS, so its if: must be " + e2eIf},
			},
		},
		{
			name: "a first stage that only pull requests run and that needs a job",
			changes: []change{
				inCI("  format:\n", "  format:\n    needs: test\n    if: "+pullRequestIf+"\n"),
				inCI(`PULL_REQUEST_JOBS: ""`, "PULL_REQUEST_JOBS: format"),
			},
			findings: []wantFinding{
				{"  format:", "job format is in FIRST_STAGE_JOBS, so it must need no job"},
				{"  format:", "job format runs in every run of this workflow, so it must have no " +
					"if:"},
			},
		},
		{
			name:    "an advisory job in the first stage",
			changes: []change{inCI(`ADVISORY_JOBS: ""`, "ADVISORY_JOBS: format")},
			findings: []wantFinding{
				{at, "ADVISORY_JOBS names format, a job in FIRST_STAGE_JOBS, which every other " +
					"job waits for"},
			},
		},
		{
			name:    "no first stage",
			changes: []change{inCI("          "+list+"\n", "")},
			findings: []wantFinding{
				{at, "FIRST_STAGE_JOBS names no job; list the jobs that check formatting and " +
					"linting, which every other job waits for"},
			},
		},
		{
			name:    "a first stage that names a job CI does not need",
			changes: []change{inCI(list, list+" gone")},
			findings: []wantFinding{
				{"  test:", "job test must need gone, a job in FIRST_STAGE_JOBS"},
				{at, "FIRST_STAGE_JOBS names gone, which CI does not need"},
			},
		},
	})
}
