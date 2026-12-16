package main

import "testing"

// TestCheckJobAfterCI checks the rules for a job that needs CI, which posts when CI did not pass
// on a push.
func TestCheckJobAfterCI(t *testing.T) {
	t.Parallel()
	const (
		notifyIf = "    if: always() && !inputs.mode && github.event_name == 'push' && " +
			"needs.ci.result != 'success'\n"
		notify = "  notify:\n    needs: [test, ci]\n" + notifyIf +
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
			changes: withNotify(inCI(notifyIf, "    if: failure() && ((!inputs.mode && "+
				"github.event_name == 'push') || inputs.mode == 'release')\n")),
			findings: []wantFinding{
				{"  notify:", "job notify needs CI, so it runs after CI to report a failure, " +
					"and its if: must be always() && !inputs.mode && github.event_name =="},
			},
		},
		{
			name: "CI needs a job that needs CI",
			changes: withNotify(
				inCI("needs: [format, test, weekly]", "needs: [format, test, weekly, notify]"),
				inCI("EXPECTED_JOBS: 3", "EXPECTED_JOBS: 4")),
			findings: []wantFinding{
				{"    needs: [format, test", "CI's needs lists notify, which needs CI; a job " +
					"that runs after CI cannot be one CI waits for"},
			},
		},
	})
}
