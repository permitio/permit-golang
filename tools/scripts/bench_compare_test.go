package scripts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBenchCompare checks the exit paths of bench-compare.sh: a comparison without a regression,
// one with a regression, which passes because the job posts it, and a benchreport that did not
// run, which fails. Each writes its report to the job summary.
func TestBenchCompare(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"runner/previous/bench.txt": "BenchmarkX 1 10 ns/op\n",
		"runner/bench/bench.txt":    "BenchmarkX 1 20 ns/op\n",
	}
	cases := []struct {
		name     string
		output   string
		exit     string
		wantExit int
		wantText string
	}{
		{
			name: "no regression", wantExit: 0,
			output:   "benchreport: PASS: no benchmark is 20% slower or allocates more",
			wantText: "benchreport: PASS",
		},
		{
			name: "a regression", wantExit: 0, exit: "1",
			output:   "benchreport: REGRESSION: BenchmarkX 25% in ns/op",
			wantText: "benchreport: REGRESSION: BenchmarkX 25% in ns/op",
		},
		{
			name: "benchreport did not run", wantExit: 1, exit: "2",
			output:   "benchreport: DID NOT RUN: no previous output",
			wantText: "benchreport: DID NOT RUN: no previous output",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			vars := map[string]string{"STUB_BUILT_OUTPUT": tt.output}
			if tt.exit != "" {
				vars["STUB_BUILT_EXIT"] = tt.exit
			}
			run := runCIScript(t, "bench-compare.sh", files, nil, vars)
			if run.exit != tt.wantExit {
				t.Errorf("exit = %d, want %d; stdout:\n%s\nstderr:\n%s",
					run.exit, tt.wantExit, run.stdout, run.stderr)
			}
			if !strings.Contains(run.stdout, tt.wantText) {
				t.Errorf("stdout does not contain %q:\n%s", tt.wantText, run.stdout)
			}
			summary, err := os.ReadFile(filepath.Join(run.root, "summary"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(string(summary), "### Decision benchmarks\n") {
				t.Errorf("the job summary has no benchmark report:\n%s", summary)
			}
		})
	}
}
