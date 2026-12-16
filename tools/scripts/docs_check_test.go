package scripts

import (
	"maps"
	"strings"
	"testing"
)

// TestDocsCheck checks the exit paths of docs-check.sh: the checks that pass, fewer than two
// packages outside internal/, a test that fails, and a checkgotest that finds a required test
// missing.
func TestDocsCheck(t *testing.T) {
	t.Parallel()
	const (
		permit = "github.com/permitio/permit-golang/v2"
		models = permit + "/models"
		hidden = permit + "/internal/logging"
	)
	cases := []struct {
		name     string
		list     string
		vars     map[string]string
		wantExit int
		wantOut  string
	}{
		{
			name: "the checks pass", list: permit + "\n" + models + "\n" + hidden, wantExit: 0,
			wantOut: "go vet and go doc -all checked 2 packages: " + permit + " " + models,
		},
		{
			name: "fewer than two packages outside internal/", list: permit + "\n" + hidden,
			wantExit: 2, wantOut: "go list found 1 packages outside internal/",
		},
		{
			name: "a test fails", list: permit + "\n" + models, wantExit: 1,
			vars:    map[string]string{"STUB_TEST_EXIT": "1"},
			wantOut: "go test exited 1.",
		},
		{
			name: "checkgotest finds a required test that did not run", wantExit: 2,
			list: permit + "\n" + models, vars: map[string]string{"STUB_BUILT_EXIT": "2"},
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			vars := map[string]string{"STUB_LIST": tt.list}
			maps.Copy(vars, tt.vars)
			run := runCIScript(t, "docs-check.sh", nil, nil, vars)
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
