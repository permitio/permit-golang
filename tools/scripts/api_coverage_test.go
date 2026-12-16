package scripts

import "testing"

// TestAPICoverage checks the exit paths of api-coverage.sh: records that are complete and hold,
// a decision of coverage.yaml that does not hold, a record that is incomplete, and a test that
// fails before the records are checked.
func TestAPICoverage(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		vars     map[string]string
		wantExit int
	}{
		{name: "the records hold", wantExit: 0},
		{
			name: "a decision does not hold", wantExit: 1,
			vars: map[string]string{"STUB_BUILT_EXIT": "1"},
		},
		{
			name: "a record is incomplete", wantExit: 2,
			vars: map[string]string{"STUB_BUILT_EXIT": "2"},
		},
		{
			name: "a test fails", wantExit: 1,
			vars: map[string]string{"STUB_TEST_EXIT": "1"},
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			run := runCIScript(t, "api-coverage.sh", nil, nil, tt.vars)
			if run.exit != tt.wantExit {
				t.Errorf("exit = %d, want %d; stdout:\n%s\nstderr:\n%s",
					run.exit, tt.wantExit, run.stdout, run.stderr)
			}
		})
	}
}
