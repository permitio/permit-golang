package scripts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// driftGoStub is a stand-in for the go commands of spec-drift-report.sh: it links the stub
// STUB_SPECSNAP to the path that specsnap is built to, and for go test it writes its arguments and
// proxies to the file STUB_GO_LOG, prints STUB_MODELS and exits with STUB_MODELS_EXIT. A build or
// a download fails when STUB_BUILD_EXIT or STUB_DOWNLOAD_EXIT is set.
const driftGoStub = `#!/bin/sh
case "$1 $2 $3" in
"-C tools build")
	[ -z "$STUB_BUILD_EXIT" ] || exit "$STUB_BUILD_EXIT"
	ln -s "$STUB_SPECSNAP" "$5"
	;;
"-C tools mod") [ -z "$STUB_DOWNLOAD_EXIT" ] || exit "$STUB_DOWNLOAD_EXIT" ;;
"-C tools test")
	printf '%s\n' "$*" "$HTTP_PROXY" "$HTTPS_PROXY" >"$STUB_GO_LOG"
	printf '%s\n' "$STUB_MODELS"
	exit "$STUB_MODELS_EXIT"
	;;
*)
	echo "unexpected go $*" >&2
	exit 64
	;;
esac
`

// readFile returns the text of the file at path.
func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestSpecDriftReport checks that a pull request gets a notice for a difference of the published
// specs or of the models, and fails only when a check did not complete. What the checks print may
// hold text of a spec, so it stays between the stop-commands lines.
func TestSpecDriftReport(t *testing.T) {
	t.Parallel()
	const (
		proxy        = "http://127.0.0.1:9"
		passed       = "PASS: every published spec matches its snapshot"
		differs      = "FAIL: pdp-cloud: they first differ at line 15, \"::error::x\""
		didNotRun    = "DID NOT RUN: control-plane: HTTP 500"
		testsPass    = "ok  \tgithub.com/permitio/permit-golang/v2/tools/drift\t1.0s"
		testFails    = "--- FAIL: TestModels (0.00s)\n    ::error::User has no field x\nFAIL"
		testNotRun   = "--- FAIL: TestModels (0.00s)\n    drift_test.go:65: DID NOT RUN: no spec"
		testPanics   = "--- FAIL: TestModels (0.00s)\npanic: nil map"
		testNoBuild  = "FAIL\tgithub.com/permitio/permit-golang/v2/tools/drift [build failed]"
		specsNotice  = "::notice title=Spec drift::A published spec or the latest PDP differs"
		modelsNotice = "::notice title=Spec drift::The models do not match the published specs."
		incomplete   = "::error title=Spec drift::A check did not complete: "
	)
	inherited := os.Getenv("PATH") //nolint:forbidigo // the stub goes before it
	goStub, specsnap := writeStub(t, "go", driftGoStub), writeStub(t, "specsnap", specsnapStub)
	for _, tt := range []struct {
		name string
		// specs and models are what specsnap and go test print, and specsExit and modelsExit
		// their exit codes.
		specs, specsExit, models, modelsExit string
		buildExit, downloadExit              string
		wantExit                             int
		// want holds the start of each line after the stop-commands lines.
		want []string
	}{
		{
			name: "no difference", specs: passed, specsExit: "0", models: testsPass,
			modelsExit: "0",
		},
		{
			name: "a spec differs", specs: differs, specsExit: "1", models: testsPass,
			modelsExit: "0", want: []string{specsNotice},
		},
		{
			name: "a model differs", specs: passed, specsExit: "0", models: testFails,
			modelsExit: "1", want: []string{modelsNotice},
		},
		{
			name: "a spec and a model differ", specs: differs, specsExit: "1", models: testFails,
			modelsExit: "1", want: []string{specsNotice, modelsNotice},
		},
		{
			name: "the comparison of the specs did not run", specs: didNotRun, specsExit: "2",
			models: testsPass, modelsExit: "0", wantExit: 2,
			want: []string{incomplete + "specs incomplete, models passed"},
		},
		{
			name: "specsnap was killed", specsExit: "137", models: testsPass, modelsExit: "0",
			wantExit: 2, want: []string{incomplete + "specs incomplete, models passed"},
		},
		{
			name: "a test of the models did not run and a spec differs", specs: differs,
			specsExit: "1", models: testNotRun, modelsExit: "1", wantExit: 2,
			want: []string{specsNotice, incomplete + "specs differ, models incomplete"},
		},
		{
			name: "a test of the models panics", specs: passed, specsExit: "0",
			models: testPanics, modelsExit: "1", wantExit: 2,
			want: []string{incomplete + "specs passed, models incomplete"},
		},
		{
			name: "the tests of the models do not build", specs: passed, specsExit: "0",
			models: testNoBuild, modelsExit: "1", wantExit: 2,
			want: []string{incomplete + "specs passed, models incomplete"},
		},
		{
			name: "specsnap does not build", buildExit: "1", wantExit: 2,
			want: []string{"::error title=Spec drift::specsnap does not build"},
		},
		{
			name: "the modules cannot be downloaded", specs: passed, specsExit: "0",
			downloadExit: "1", wantExit: 2,
			want: []string{"::error title=Spec drift::the modules of tools/ cannot be downloaded"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			linkScripts(t, root, "spec-drift-report.sh")
			linkFile(t, root, "bin/go", goStub)
			writeFiles(t, root, map[string]string{"out/summary.md": "", "out/log": ""})
			out := filepath.Join(root, "out")
			goLog := filepath.Join(out, "go.log")
			env := []string{
				"PATH=" + filepath.Join(root, "bin") + string(os.PathListSeparator) + inherited,
				"GITHUB_STEP_SUMMARY=" + filepath.Join(out, "summary.md"), "OFFLINE_PROXY=" + proxy,
				"STUB_SPECSNAP=" + specsnap, "STUB_LOG=" + filepath.Join(out, "log"),
				"STUB_VERDICT=" + tt.specs, "STUB_EXIT=" + tt.specsExit, "STUB_GO_LOG=" + goLog,
				"STUB_MODELS=" + tt.models, "STUB_MODELS_EXIT=" + tt.modelsExit,
				"STUB_BUILD_EXIT=" + tt.buildExit, "STUB_DOWNLOAD_EXIT=" + tt.downloadExit,
			}

			result := runScript(t, root, env, ".github/scripts/spec-drift-report.sh", "out")

			if result.exit != tt.wantExit {
				t.Errorf("exit %d, want %d; stdout:\n%s\nstderr:\n%s", result.exit, tt.wantExit,
					result.stdout, result.stderr)
			}
			stopped, after := splitStopped(t, result.stdout)
			lines := strings.Split(strings.TrimSuffix(after, "\n"), "\n")
			if after == "" {
				lines = nil
			}
			if len(lines) != len(tt.want) {
				t.Fatalf("after the stop-commands lines, got %q, want %d lines", after,
					len(tt.want))
			}
			for i, want := range tt.want {
				if !strings.HasPrefix(lines[i], want) {
					t.Errorf("line %d after the stop-commands lines is %q, want %q", i+1, lines[i],
						want)
				}
			}
			if tt.buildExit != "" || tt.downloadExit != "" {
				return
			}
			summary := readFile(t, filepath.Join(out, "summary.md"))
			for _, printed := range []string{tt.specs, tt.models} {
				if !strings.Contains(stopped, printed) || !strings.Contains(summary, printed) {
					t.Errorf("the log between the stop-commands lines or the job summary lacks "+
						"%q:\n%s\n%s", printed, stopped, summary)
				}
			}
			specArgs := strings.TrimSpace(readFile(t, filepath.Join(out, "log")))
			snapshots, ok := strings.CutPrefix(specArgs, "-check-live -out ")
			if !ok || !strings.HasSuffix(snapshots, "/out/spec-snapshots") {
				t.Errorf("specsnap got the arguments %q, want -check-live -out <directory>",
					specArgs)
			}
			want := "-C tools test -count=1 ./drift -args -specs " + snapshots + "\n" + proxy +
				"\n" + proxy + "\n"
			if got := readFile(t, goLog); got != want {
				t.Errorf("go test got the arguments and proxies %q, want %q", got, want)
			}
		})
	}
}

// TestSpecDriftReportArguments checks that the script refuses wrong arguments and a missing proxy.
func TestSpecDriftReportArguments(t *testing.T) {
	t.Parallel()
	const usage = "::error title=Spec drift::usage: spec-drift-report.sh <directory>\n"
	for _, tt := range []struct {
		name, proxy, want string
		args              []string
	}{
		{name: "no directory", proxy: "http://127.0.0.1:9", want: usage},
		{
			name: "a directory that does not exist", proxy: "http://127.0.0.1:9",
			args: []string{"missing"}, want: usage,
		},
		{
			name: "two directories", proxy: "http://127.0.0.1:9", args: []string{".", "."},
			want: usage,
		},
		{
			name: "no proxy", args: []string{"."},
			want: "::error title=Spec drift::OFFLINE_PROXY is not set\n",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			linkScripts(t, root, "spec-drift-report.sh")

			result := runScript(t, root, []string{"OFFLINE_PROXY=" + tt.proxy},
				".github/scripts/spec-drift-report.sh", tt.args...)

			if _, after := splitStopped(t, result.stdout); result.exit != 2 || after != tt.want {
				t.Errorf("exit %d and %q after the stop-commands lines, want 2 and %q; stderr:\n%s",
					result.exit, after, tt.want, result.stderr)
			}
		})
	}
}
