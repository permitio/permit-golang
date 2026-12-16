package scripts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// goBuildStub is a stand-in for go -C tools build -o <path> ./cmd/specsnap: it links the stub
// STUB_SPECSNAP to the path, or fails as a build does when STUB_BUILD_EXIT is set.
const goBuildStub = `#!/bin/sh
if [ "$1 $2 $3 $4 $6" != "-C tools build -o ./cmd/specsnap" ]; then
	echo "unexpected go $*" >&2
	exit 64
fi
[ -z "$STUB_BUILD_EXIT" ] || exit "$STUB_BUILD_EXIT"
ln -s "$STUB_SPECSNAP" "$5"
`

// specsnapStub is a stand-in for specsnap: it writes its arguments to the file STUB_LOG, prints
// STUB_VERDICT and exits with STUB_EXIT.
const specsnapStub = `#!/bin/sh
printf '%s\n' "$*" >"$STUB_LOG"
printf '%s\n' "$STUB_VERDICT"
exit "$STUB_EXIT"
`

// specStep returns the shell of ci.yml and the run: of the step that runs specsnap -check-pdp in
// the job with the id job.
func specStep(t *testing.T, job string) (shell, script string) {
	t.Helper()
	data, err := os.ReadFile(repositoryFile(".github/workflows/ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Defaults struct {
			Run struct {
				Shell string `yaml:"shell"`
			} `yaml:"run"`
		} `yaml:"defaults"`
		Jobs map[string]struct {
			Steps []struct {
				Run string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	for _, step := range workflow.Jobs[job].Steps {
		if strings.Contains(step.Run, "-check-pdp") {
			return workflow.Defaults.Run.Shell, step.Run
		}
	}
	t.Fatalf("ci.yml has no step in its job %s that runs specsnap -check-pdp", job)
	return "", ""
}

// TestPDPSpecSteps runs the steps of ci.yml that check the spec of the PDP of an end-to-end job,
// with a stub of specsnap. A difference from the snapshot fails the job of the pinned PDP, and the
// job of the candidate PDP reports it and passes. A check that did not run fails both. What
// specsnap prints holds text of the PDP, so it stays between the stop-commands lines.
func TestPDPSpecSteps(t *testing.T) {
	t.Parallel()
	const (
		pinnedJob    = "e2e"
		candidateJob = "e2e-latest"
		image        = "permitio/pdp-v2:0.9.16@sha256:0"
		checkArgs    = "-check-pdp http://127.0.0.1:7766"
		passed       = "PASS: the PDP serves the spec of pdp-container.json"
		differs      = "FAIL: they first differ at line 15, \"::error::x\" in the PDP's"
		didNotRun    = "DID NOT RUN: reading the PDP's spec: HTTP 500"
		notice       = "::notice title=Candidate PDP::"
	)
	inherited := os.Getenv("PATH") //nolint:forbidigo // the stub goes before it
	goStub, specsnap := writeStub(t, "go", goBuildStub), writeStub(t, "specsnap", specsnapStub)
	for _, tt := range []struct {
		name, job, verdict string
		// exit is specsnap's exit code, and buildExit, unless it is empty, that of its build.
		exit, buildExit string
		wantExit        int
		wantNotice      bool
	}{
		{name: "the pinned PDP serves its spec", job: pinnedJob, verdict: passed, exit: "0"},
		{
			name: "the pinned PDP serves another spec", job: pinnedJob, verdict: differs,
			exit: "1", wantExit: 1,
		},
		{
			name: "the check of the pinned PDP did not run", job: pinnedJob, verdict: didNotRun,
			exit: "2", wantExit: 2,
		},
		{name: "the candidate PDP serves the spec", job: candidateJob, verdict: passed, exit: "0"},
		{
			name: "the candidate PDP serves another spec", job: candidateJob, verdict: differs,
			exit: "1", wantExit: 0, wantNotice: true,
		},
		{
			name: "the check of the candidate PDP did not run", job: candidateJob,
			verdict: didNotRun, exit: "2", wantExit: 2,
		},
		{
			name: "specsnap was killed on the candidate PDP", job: candidateJob,
			exit: "137", wantExit: 137,
		},
		{
			name: "specsnap does not build for the candidate PDP", job: candidateJob,
			buildExit: "1", wantExit: 1,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			shell, script := specStep(t, tt.job)
			root := t.TempDir()
			linkFile(t, root, "bin/go", goStub)
			writeFiles(t, root, map[string]string{"step.sh": script, "summary.md": "", "log": ""})
			env := []string{
				"PATH=" + filepath.Join(root, "bin") + string(os.PathListSeparator) + inherited,
				"RUNNER_TEMP=" + root, "GITHUB_STEP_SUMMARY=" + filepath.Join(root, "summary.md"),
				"PDP_IMAGE=" + image, "STUB_SPECSNAP=" + specsnap,
				"STUB_LOG=" + filepath.Join(root, "log"), "STUB_VERDICT=" + tt.verdict,
				"STUB_EXIT=" + tt.exit, "STUB_BUILD_EXIT=" + tt.buildExit,
			}
			command := strings.Fields(strings.ReplaceAll(shell, "{0}", "step.sh"))

			result := runScript(t, root, env, command[0], command[1:]...)

			if result.exit != tt.wantExit {
				t.Errorf("exit %d, want %d; stdout:\n%s\nstderr:\n%s", result.exit, tt.wantExit,
					result.stdout, result.stderr)
			}
			stopped, after := splitStopped(t, result.stdout)
			if !strings.Contains(stopped, tt.verdict) {
				t.Errorf("the log lacks the verdict %q between the stop-commands lines:\n%s",
					tt.verdict, result.stdout)
			}
			switch {
			case tt.wantNotice && (!strings.HasPrefix(after, notice) ||
				strings.Count(after, "\n") != 1):
				t.Errorf("after the stop-commands lines, got %q, want one %q", after, notice)
			case !tt.wantNotice && after != "":
				t.Errorf("after the stop-commands lines, got %q, want nothing", after)
			}
			if tt.buildExit != "" {
				return
			}
			wantArgs := checkArgs + "\n"
			if tt.job == pinnedJob {
				wantArgs = checkArgs + " -image " + image + "\n"
			}
			args, err := os.ReadFile(filepath.Join(root, "log"))
			if err != nil {
				t.Fatal(err)
			}
			if string(args) != wantArgs {
				t.Errorf("specsnap got the arguments %q, want %q", args, wantArgs)
			}
			summary, err := os.ReadFile(filepath.Join(root, "summary.md"))
			if err != nil {
				t.Fatal(err)
			}
			if tt.job == candidateJob && !strings.Contains(string(summary),
				"\n"+tt.verdict+"\n") {
				t.Errorf("the job summary lacks the verdict %q:\n%s", tt.verdict, summary)
			}
		})
	}
}
