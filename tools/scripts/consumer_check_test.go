package scripts

import (
	"strings"
	"testing"
)

// TestConsumerCheck checks the exit paths of consumer-check.sh: the checks that pass, a test of
// consumer/ that fails, and a checkgotest that finds a required test missing.
func TestConsumerCheck(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		vars     map[string]string
		wantExit int
		wantOut  string
	}{
		{name: "the checks pass", wantExit: 0},
		{
			name: "a test of consumer/ fails", wantExit: 1,
			vars:    map[string]string{"STUB_TEST_EXIT": "3"},
			wantOut: "go test exited 3 in consumer/.",
		},
		{
			name: "checkgotest finds a required test that did not run", wantExit: 2,
			vars: map[string]string{"STUB_BUILT_EXIT": "2"},
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			run := runCIScript(t, "consumer-check.sh", nil, nil, tt.vars)
			if run.exit != tt.wantExit {
				t.Errorf("exit = %d, want %d; stdout:\n%s\nstderr:\n%s",
					run.exit, tt.wantExit, run.stdout, run.stderr)
			}
			if tt.wantOut != "" && !strings.Contains(run.stdout, tt.wantOut) {
				t.Errorf("stdout does not contain %q:\n%s", tt.wantOut, run.stdout)
			}
		})
	}
}
