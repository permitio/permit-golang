package scripts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// queueGhStub is a stand-in for gh: gh pr list prints STUB_PULLS and exits with STUB_PR_EXIT.
const queueGhStub = `#!/bin/sh
echo "gh $*" >>"$STUB_LOG"
echo "$STUB_PULLS"
exit "$STUB_PR_EXIT"
`

// TestDependabotQueue checks that dependabot-queue.sh counts the open Dependabot pull requests and
// the oldest one's age in whole days, gives no age when none is open, and fails when gh fails or
// lists something else.
func TestDependabotQueue(t *testing.T) {
	t.Parallel()
	// NOW is 2026-12-16T12:00:00Z.
	const now = "1797422400"
	cases := []struct {
		name, pulls, prExit string
		wantExit            int
		wantOutput, wantOut string
	}{
		{
			name: "two open, the oldest 9 days and 12 hours old",
			pulls: `[{"createdAt":"2026-12-07T00:00:00Z"},` +
				`{"createdAt":"2026-12-15T00:00:00Z"}]`,
			prExit:     "0",
			wantExit:   0,
			wantOutput: "open=2\noldest_days=9\n",
			wantOut: "dependabot-queue: 2 open Dependabot pull requests; the oldest is 9 " +
				"days old\n",
		},
		{
			name: "one opened today", pulls: `[{"createdAt":"2026-12-16T11:00:00Z"}]`,
			prExit: "0", wantExit: 0, wantOutput: "open=1\noldest_days=0\n",
		},
		{
			name: "none open", pulls: "[]", prExit: "0", wantExit: 0,
			wantOutput: "open=0\noldest_days=\n",
			wantOut:    "the oldest is no days old\n",
		},
		{
			name: "gh fails", pulls: "", prExit: "1", wantExit: 1,
			wantOut: "dependabot-queue: gh pr list could not list the open Dependabot pull " +
				"requests of permitio/permit-golang\n",
		},
		{
			name: "gh lists something else", pulls: `{"message":"Bad credentials"}`, prExit: "0",
			wantExit: 1,
			wantOut: "dependabot-queue: gh pr list returned something other than a list of pull " +
				"requests\n",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			run := runCIScript(t, "dependabot-queue.sh", nil,
				map[string]string{"gh": queueGhStub}, map[string]string{
					"GH_TOKEN": "fake", "GITHUB_REPOSITORY": "permitio/permit-golang",
					"NOW": now, "STUB_PULLS": tt.pulls, "STUB_PR_EXIT": tt.prExit,
				})
			if run.exit != tt.wantExit {
				t.Errorf("exit = %d, want %d; stdout:\n%s\nstderr:\n%s", run.exit, tt.wantExit,
					run.stdout, run.stderr)
			}
			if !strings.Contains(run.stdout, tt.wantOut) {
				t.Errorf("stdout does not contain %q:\n%s", tt.wantOut, run.stdout)
			}
			output, err := os.ReadFile(filepath.Join(run.root, "output"))
			if err != nil {
				t.Fatal(err)
			}
			if string(output) != tt.wantOutput {
				t.Errorf("GITHUB_OUTPUT got %q, want %q", output, tt.wantOutput)
			}
			want := "gh pr list --repo permitio/permit-golang --app dependabot --state open " +
				"--limit 1000 --json createdAt\n"
			if run.calls != want {
				t.Errorf("gh ran as %q, want %q", run.calls, want)
			}
		})
	}
}
