package main

import "testing"

// TestCheckJobAfterCI checks the rules for a job that needs CI, which posts when CI did not pass
// on a push.
func TestCheckJobAfterCI(t *testing.T) {
	t.Parallel()
	const (
		notifyIf = "    if: " + afterCIIf + "\n"
		notify   = "  notify:\n    needs: [test, ci]\n" + notifyIf +
			"    runs-on: ubuntu-24.04\n    timeout-minutes: 5\n    steps:\n" +
			"      - run: .github/scripts/wrap.sh\n"
	)
	// withNotify adds a job that needs CI, followed by changes.
	withNotify := func(changes ...change) []change {
		return append([]change{{file: ciYML, to: validWorkflow + notify}}, changes...)
	}
	checkRepositories(t, []checkCase{
		{name: "a job that needs CI and another job", changes: withNotify()},
		{
			// release.yml posts the failure of a release.
			name: "a job that needs CI and posts in a release too",
			changes: withNotify(inCI(notifyIf, "    if: always() && needs.ci.result != "+
				"'success'\n")),
			findings: []wantFinding{
				{"  notify:", "job notify needs CI, to report a failure of it on master, " +
					"so its if: must be " + afterCIIf},
			},
		},
		{
			name: "CI needs a job that needs CI",
			changes: withNotify(
				inCI("needs: [format, test]", "needs: [format, test, notify]"),
				inCI("EXPECTED_JOBS: 2", "EXPECTED_JOBS: 3")),
			findings: []wantFinding{
				{"    needs: [format, test", "CI's needs lists notify, which needs CI; a job " +
					"that runs after CI cannot be one CI waits for"},
			},
		},
	})
}
