package scripts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestModuleArtifacts checks the exit paths of module-artifacts.sh: the artifacts that are written
// with zipcheck's h1: hash, a zipcheck finding, a zipcheck that did not run, and a zipcheck that
// prints no hash for the module.
func TestModuleArtifacts(t *testing.T) {
	t.Parallel()
	const (
		h1   = "zipcheck: github.com/permitio/permit-golang/v2@v2.0.0 h1:AbC+/d=\n"
		noH1 = "zipcheck: something else\n"
	)
	// dist holds the zip that the archive step of the job left, so that SHA256SUMS lists it.
	files := map[string]string{"runner/dist/placeholder.txt": "x"}
	cases := []struct {
		name     string
		output   string
		exit     string
		wantExit int
		wantOut  string
		wantH1   bool
	}{
		{name: "the artifacts are written", output: h1, wantExit: 0, wantH1: true},
		{
			name: "zipcheck finds a problem", output: h1, exit: "1", wantExit: 1,
		},
		{
			name: "zipcheck did not run", output: "", exit: "2", wantExit: 2,
		},
		{
			name: "zipcheck prints no hash", output: noH1, wantExit: 1,
			wantOut: "zipcheck printed no h1: hash of github.com/permitio/permit-golang/v2@v2.0.0",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			vars := map[string]string{
				"TAG": "v2.0.0", "MODULE": "github.com/permitio/permit-golang/v2",
				"STUB_BUILT_OUTPUT": strings.TrimSuffix(tt.output, "\n"),
			}
			if tt.exit != "" {
				vars["STUB_BUILT_EXIT"] = tt.exit
			}
			run := runCIScript(t, "module-artifacts.sh", files, nil, vars)
			if run.exit != tt.wantExit {
				t.Errorf("exit = %d, want %d; stdout:\n%s\nstderr:\n%s",
					run.exit, tt.wantExit, run.stdout, run.stderr)
			}
			if tt.wantOut != "" && !strings.Contains(run.stdout, tt.wantOut) {
				t.Errorf("stdout does not contain %q:\n%s", tt.wantOut, run.stdout)
			}
			output, err := os.ReadFile(filepath.Join(run.root, "output"))
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(string(output), "h1=h1:AbC+/d="); got != tt.wantH1 {
				t.Errorf("GITHUB_OUTPUT = %q, want the h1 output %t", output, tt.wantH1)
			}
		})
	}
}
