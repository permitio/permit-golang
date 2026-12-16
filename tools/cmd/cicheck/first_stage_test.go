package main

import "testing"

// TestCheckFirstStage checks the rules of FIRST_STAGE_JOBS, the jobs that check formatting and
// linting before any other job of a pull request, a push, a release or the mode e2e starts.
func TestCheckFirstStage(t *testing.T) {
	t.Parallel()
	const (
		list      = "FIRST_STAGE_JOBS: format"
		at        = "EXPECTED_JOBS: "
		testNeeds = "  test:\n    needs: format\n"
		waits     = ", so that it does not run when formatting or linting fails"
	)
	// withLint adds lint, a second job of the first stage, followed by changes.
	withLint := func(changes ...change) []change {
		return append([]change{
			inCI("  format:\n", "  lint:\n    if: "+firstStageIf+"\n    runs-on: ubuntu-24.04\n"+
				"    timeout-minutes: 5\n    steps:\n      - run: .github/scripts/wrap.sh\n"+
				"  format:\n"),
			inCI("needs: [format, test, weekly]", "needs: [format, lint, test, weekly]"),
			inCI("EXPECTED_JOBS: 3", "EXPECTED_JOBS: 4"),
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
				inCI(testGate, "    if: ${{ !cancelled() && ("+gateIf+") }}\n"),
				inCI("  e2e:\n    needs: format\n    if: >-\n      (!inputs.mode",
					"  e2e:\n    needs: format\n    if: >-\n      !cancelled() && (!inputs.mode")),
			findings: []wantFinding{
				{"  test:", "job test is outside SCHEDULED_JOBS and PULL_REQUEST_JOBS, so its " +
					"if: must be " + gateIf},
				{"  e2e:", "job e2e is in E2E_JOBS, so its if: must be " + e2eIf},
			},
		},
		{
			name:    "a periodic job that needs the first stage, which its mode does not run",
			changes: []change{inCI("  weekly:\n", "  weekly:\n    needs: format\n")},
			findings: []wantFinding{
				{"  weekly:", "job weekly is in SCHEDULED_JOBS and needs format, a job in " +
					"FIRST_STAGE_JOBS, which its mode does not run, so it would never run"},
			},
		},
		{
			name: "a first stage that the mode e2e does not run and that needs a job",
			changes: []change{
				inCI(" || inputs.mode == 'e2e'\n", "\n    needs: weekly\n"),
			},
			findings: []wantFinding{
				{"  format:", "job format is in FIRST_STAGE_JOBS, so its if: must be " +
					firstStageIf},
				{"  format:", "job format is in FIRST_STAGE_JOBS, so it must need no job"},
			},
		},
		{
			name:    "an advisory job in the first stage",
			changes: []change{inCI(`ADVISORY_JOBS: ""`, "ADVISORY_JOBS: format")},
			findings: []wantFinding{
				{at, "ADVISORY_JOBS names format, a job in FIRST_STAGE_JOBS, which every other " +
					"job of a pull request waits for"},
			},
		},
		{
			name:    "no first stage",
			changes: []change{inCI("          "+list+"\n", "")},
			findings: []wantFinding{
				{"  format:", "job format is outside SCHEDULED_JOBS and PULL_REQUEST_JOBS, so " +
					"its if: must be " + gateIf},
				{at, "FIRST_STAGE_JOBS names no job; list the jobs that check formatting and " +
					"linting, which every other job of a pull request waits for"},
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
