package scripts

import (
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

// workflowStep returns the shell of the workflow file and the run: of the step that contains text
// in the job with the id job.
func workflowStep(t *testing.T, file, job, text string) (shell, script string) {
	t.Helper()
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
	if err := yaml.Unmarshal([]byte(readFile(t, repositoryFile(".github/workflows/"+file))),
		&workflow); err != nil {
		t.Fatal(err)
	}
	for _, step := range workflow.Jobs[job].Steps {
		if strings.Contains(step.Run, text) {
			return workflow.Defaults.Run.Shell, step.Run
		}
	}
	t.Fatalf("%s has no step in its job %s that contains %q", file, job, text)
	return "", ""
}

// TestPDPSpecSteps runs the steps of ci.yml that check the spec of the PDP of an end-to-end job,
// with a stub of specsnap. A difference from the snapshot fails the job of the pinned PDP, and the
// job of the candidate PDP reports it and passes. A check that did not run fails both. What
// specsnap prints holds text of the PDP, so it stays between the stop-commands lines.
func TestPDPSpecSteps(t *testing.T) {
	t.Parallel()
	const (
		pinned    = "e2e"
		candidate = "e2e-latest"
		image     = "permitio/pdp-v2:0.9.16@sha256:0"
		passed    = "PASS: the PDP serves the spec of pdp-container.json"
		differs   = "FAIL: they first differ at line 15, \"::error::x\" in the PDP's"
		didNotRun = "DID NOT RUN: reading the PDP's spec: HTTP 500"
		check     = "-check-pdp http://127.0.0.1:7766"
	)
	specsnap := writeStub(t, "specsnap", specsnapStub)
	for _, tt := range []struct {
		name, job string
		// verdict is what specsnap prints, and exit its exit code; buildExit, when it is not
		// empty, is that of its build.
		verdict, exit, buildExit string
		wantExit                 int
		// args are the arguments of specsnap, and after what the step prints after workflow
		// commands resumed.
		args, after string
	}{
		{
			name: "the pinned PDP serves its spec", job: pinned, verdict: passed, exit: "0",
			args: check + " -image " + image + "\n",
		},
		{
			name: "the pinned PDP serves another spec", job: pinned, verdict: differs, exit: "1",
			wantExit: 1, args: check + " -image " + image + "\n",
		},
		{
			name: "the candidate PDP serves the spec", job: candidate, verdict: passed, exit: "0",
			args: check + "\n",
		},
		{
			name: "the candidate PDP serves another spec", job: candidate, verdict: differs,
			exit: "1", args: check + "\n",
			after: "::notice title=Candidate PDP::Its spec differs from the snapshot of the " +
				"pinned image, which does not fail this job. The job summary says where they " +
				"first differ.\n",
		},
		{
			name: "the check of the candidate PDP did not run", job: candidate, verdict: didNotRun,
			exit: "2", wantExit: 2, args: check + "\n",
		},
		{
			name: "specsnap does not build for the candidate PDP", job: candidate, buildExit: "1",
			wantExit: 1,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			shell, script := workflowStep(t, "ci.yml", tt.job, "-check-pdp")
			root, bin := t.TempDir(), t.TempDir()
			writeExecutable(t, bin, "go", goBuildStub)
			writeFiles(t, root, map[string]string{"step.sh": script})
			log, summary := filepath.Join(root, "log"), filepath.Join(root, "summary.md")
			command := strings.Fields(strings.ReplaceAll(shell, "{0}", "step.sh"))

			result := runScript(t, root, environ(map[string]string{
				"PATH": pathWith(bin), "RUNNER_TEMP": root, "GITHUB_STEP_SUMMARY": summary,
				"PDP_IMAGE": image, "STUB_SPECSNAP": specsnap, "STUB_LOG": log,
				"STUB_VERDICT": tt.verdict, "STUB_EXIT": tt.exit, "STUB_BUILD_EXIT": tt.buildExit,
			}), command[0], command[1:]...)

			result.check(t, tt.wantExit)
			stopped, after := splitStopped(t, result.stdout)
			if !strings.Contains(stopped, tt.verdict) || after != tt.after {
				t.Errorf("want the verdict %q while workflow commands are stopped, and then %q; "+
					"stdout:\n%s", tt.verdict, tt.after, result.stdout)
			}
			if args := readFile(t, log); args != tt.args {
				t.Errorf("specsnap got the arguments %q, want %q", args, tt.args)
			}
			if tt.job == candidate && tt.buildExit == "" &&
				!strings.Contains(readFile(t, summary), "\n"+tt.verdict+"\n") {
				t.Errorf("the job summary lacks the verdict %q", tt.verdict)
			}
		})
	}
}
