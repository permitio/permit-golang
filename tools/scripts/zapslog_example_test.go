package scripts

import (
	"maps"
	"strings"
	"testing"
)

// TestZapslogExample checks the exit paths of zapslog-example.sh: an example that passes, one that
// fails, and a setup that did not run because the example's source is missing.
func TestZapslogExample(t *testing.T) {
	t.Parallel()
	const source = "internal/logging/testdata/zapslog_example.go.txt"
	versions := map[string]string{
		"ZAP_VERSION": "v1.0.0", "ZAP_EXP_VERSION": "v0.1.0", "SDK_VERSION": "v2.0.0",
	}
	cases := []struct {
		name     string
		files    map[string]string
		exit     string
		wantExit int
		wantOut  string
	}{
		{
			name: "the example passes", wantExit: 0,
			files: map[string]string{source: "package main\n"},
		},
		{
			name: "the example fails", wantExit: 1, exit: "1",
			files: map[string]string{source: "package main\n"},
		},
		{
			name: "the example's source is missing", wantExit: 2,
			wantOut: "zapslog-example: did not run: \"cp internal/logging/testdata/",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			vars := map[string]string{"GITHUB_WORKSPACE": t.TempDir()}
			maps.Copy(vars, versions)
			if tt.exit != "" {
				vars["STUB_BUILT_EXIT"] = tt.exit
			}
			run := runCIScript(t, "zapslog-example.sh", tt.files, nil, vars)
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
