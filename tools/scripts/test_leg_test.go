package scripts

import (
	"maps"
	"strings"
	"testing"
)

// TestTestLeg checks the exit paths of test-leg.sh: a leg that passes, a ceiling leg that moves the
// dependencies first, a leg on another Go release, a failed test, a checkgotest that finds a test
// skipped or a required test missing, and the time of the tests of tools/scripts.
func TestTestLeg(t *testing.T) {
	t.Parallel()
	const (
		timed       = "The tests of tools/scripts took 12.5s, of at most 150s."
		testsFailed = "go test exited 1 in the root module, 1 in tools/, 1 in the end-to-end " +
			"dry run, 1 in the dry run of the upgrade test and 1 in " +
			"skills/permit-golang-v2-migration."
	)
	cases := []struct {
		name      string
		vars      map[string]string
		wantExit  int
		wantOut   []string
		wantCalls []string
	}{
		{
			name: "a floor leg that passes", wantExit: 0,
			wantOut:   []string{"Go: go1.27.2, dependencies: floor", timed},
			wantCalls: []string{"build -o", "test -count=1 -run ^$ -bench . -benchtime 100x ."},
		},
		{
			name: "a ceiling leg moves the dependencies first", wantExit: 0,
			vars:      map[string]string{"DEPS": "ceiling"},
			wantCalls: []string{"get -u -t ./...", "git diff --stat"},
		},
		{
			name: "a leg on another Go release", wantExit: 2,
			vars:    map[string]string{"STUB_GOVERSION": "go1.26.9"},
			wantOut: []string{"This leg must run go1.27.2, but go env GOVERSION is go1.26.9."},
		},
		{
			name: "a failed test", wantExit: 1,
			vars:    map[string]string{"STUB_TEST_EXIT": "1"},
			wantOut: []string{testsFailed},
		},
		{
			name: "checkgotest finds a test skipped", wantExit: 1,
			vars: map[string]string{"STUB_BUILT_EXIT": "1"},
		},
		{
			name: "checkgotest finds a required test that did not run", wantExit: 2,
			vars: map[string]string{"STUB_BUILT_EXIT": "2"},
		},
		{
			name: "the tests of tools/scripts took too long", wantExit: 1,
			vars: map[string]string{"STUB_SCRIPTS_SECONDS": "151"},
			wantOut: []string{
				"The tests of tools/scripts took longer than 150 seconds: run them in parallel",
			},
		},
		{
			name: "go test reports no time for tools/scripts", wantExit: 2,
			vars:    map[string]string{"STUB_SCRIPTS_SECONDS": ""},
			wantOut: []string{"go test reported no single time for the tests of tools/scripts"},
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			vars := map[string]string{
				"GO_VERSION": "1.27.2", "DEPS": "floor", "SCRIPTS_TEST_SECONDS": "150",
			}
			maps.Copy(vars, tt.vars)
			run := runCIScript(t, "test-leg.sh", nil, nil, vars)
			if run.exit != tt.wantExit {
				t.Errorf("exit = %d, want %d; stdout:\n%s\nstderr:\n%s",
					run.exit, tt.wantExit, run.stdout, run.stderr)
			}
			for _, want := range tt.wantOut {
				if !strings.Contains(run.stdout, want) {
					t.Errorf("stdout does not contain %q:\n%s", want, run.stdout)
				}
			}
			for _, want := range tt.wantCalls {
				if !strings.Contains(run.calls, want) {
					t.Errorf("the stubs did not log %q; calls:\n%s", want, run.calls)
				}
			}
		})
	}
}
