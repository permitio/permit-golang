package main

import (
	"strings"
	"testing"
)

// TestCheckPullRequestChecks checks PULL_REQUEST_CHECKS: each job that no pull request runs has one
// entry, which names a job that pull requests run.
func TestCheckPullRequestChecks(t *testing.T) {
	const (
		list    = "PULL_REQUEST_CHECKS: weekly:test"
		at      = "cicheck: .github/workflows/ci.yml:70: "
		missing = " does not run on pull requests, so PULL_REQUEST_CHECKS must name the job that " +
			"checks the same on a pull request, does a dry run of it or runs its tests, as "
		reportJob = "  weekly-report:\n" +
			"    if: \"!inputs.mode && github.event_name == 'pull_request'\"\n" +
			"    runs-on: ubuntu-24.04\n    timeout-minutes: 5\n    steps:\n" +
			"      - run: .github/scripts/wrap.sh\n"
	)
	tests := []checkCase{
		{
			name: "a check that runs on pull requests only",
			changes: []change{
				{
					file: ciYML,
					to:   strings.Replace(validWorkflow, "  ci:\n", reportJob+"  ci:\n", 1),
				},
				inCI("needs: [test, weekly]", "needs: [test, weekly, weekly-report]"),
				inCI("EXPECTED_JOBS: 2", "EXPECTED_JOBS: 3"),
				inCI(`PULL_REQUEST_JOBS: ""`, "PULL_REQUEST_JOBS: weekly-report"),
				inCI(list, "PULL_REQUEST_CHECKS: weekly:weekly-report"),
			},
			wantExit: exitPassed,
		},
		{
			name:       "a periodic job without an entry",
			changes:    []change{inCI(list, `PULL_REQUEST_CHECKS: ""`)},
			wantExit:   exitFailed,
			wantStdout: []string{at + "job weekly" + missing + "weekly:<job>\n"},
		},
		{
			name:       "no PULL_REQUEST_CHECKS",
			changes:    []change{inCI("          "+list+"\n", "")},
			wantExit:   exitFailed,
			wantStdout: []string{at + "job weekly" + missing + "weekly:<job>\n"},
		},
		{
			name: "an end-to-end job without an entry",
			changes: append(withE2E("", ""),
				inCI("PULL_REQUEST_CHECKS: weekly:test e2e:test", list)),
			wantExit:   exitFailed,
			wantStdout: []string{at + "job e2e" + missing + "e2e:<job>\n"},
		},
		{
			name:     "a check that no pull request runs",
			changes:  []change{inCI(list, "PULL_REQUEST_CHECKS: weekly:weekly")},
			wantExit: exitFailed,
			wantStdout: []string{
				at + "PULL_REQUEST_CHECKS gives job weekly the check weekly, which no pull " +
					"request runs\n",
			},
		},
		{
			name:     "a check that is no job of CI",
			changes:  []change{inCI(list, "PULL_REQUEST_CHECKS: weekly:lint")},
			wantExit: exitFailed,
			wantStdout: []string{
				at + "PULL_REQUEST_CHECKS gives job weekly the check lint, which CI does not " +
					"need\n",
			},
		},
		{
			name:     "an entry for a job that pull requests run",
			changes:  []change{inCI(list, "PULL_REQUEST_CHECKS: weekly:test test:test")},
			wantExit: exitFailed,
			wantStdout: []string{
				at + "PULL_REQUEST_CHECKS names test, which is in neither SCHEDULED_JOBS nor " +
					"E2E_JOBS\n",
			},
		},
		{
			name:     "two entries for a job",
			changes:  []change{inCI(list, "PULL_REQUEST_CHECKS: weekly:test weekly:lint")},
			wantExit: exitFailed,
			wantStdout: []string{
				at + "PULL_REQUEST_CHECKS names weekly twice\n",
			},
		},
		{
			name:       "an entry without a check",
			changes:    []change{inCI(list, "PULL_REQUEST_CHECKS: weekly")},
			wantExit:   exitFailed,
			wantStdout: []string{at + "PULL_REQUEST_CHECKS entry \"weekly\" is not job:check\n"},
		},
		{
			name:       "an entry with an empty check",
			changes:    []change{inCI(list, `PULL_REQUEST_CHECKS: "weekly:"`)},
			wantExit:   exitFailed,
			wantStdout: []string{at + "PULL_REQUEST_CHECKS entry \"weekly:\" is not job:check\n"},
		},
		{
			name:       "an entry without a job",
			changes:    []change{inCI(list, `PULL_REQUEST_CHECKS: "weekly:test :test"`)},
			wantExit:   exitFailed,
			wantStdout: []string{at + "PULL_REQUEST_CHECKS entry \":test\" is not job:check\n"},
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
