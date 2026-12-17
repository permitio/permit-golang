package scripts

import (
	"path/filepath"
	"strings"
	"testing"
)

// The stand-ins for the programs that the job publish of release.yml runs. go builds nothing, and
// for go mod download prints the version that the module proxy serves, with the hash STUB_SERVED
// and the zip proxy.zip of STUB_DIR. zipcheck prints its first line for the module STUB_BUILT, with
// the hash STUB_HASH, for the zip that it builds, and passes the zip of -zip.
const (
	publishGoStub = `#!/bin/sh
[ "$1" != mod ] || printf '{"Zip": "%s/proxy.zip", "Sum": "%s"}\n' "$STUB_DIR" "$STUB_SERVED"
`
	publishZipcheckStub = `#!/bin/sh
[ "$1" != -zip ] || exit 0
[ "$*" = "-version v2.1.0" ] || exit 2
printf 'zipcheck: %s %s\nzipcheck: PASS\n' "$STUB_BUILT" "$STUB_HASH"
exit "$STUB_ZIPCHECK"
`
)

// TestReleasePublishSteps runs the steps of release.yml that check a published version before the
// job signs it, with release-verify.sh and stubs of the other programs: the zip of the tag's commit
// is built, and the module proxy must serve the version with its hash. The job signs the file that
// the proxy serves, named after the tag, and has none when the version does not verify. Its output
// code is release-verify.sh's exit code, and empty when no zip could be built.
func TestReleasePublishSteps(t *testing.T) {
	t.Parallel()
	const (
		builtHash = "h1:BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB="
		otherHash = "h1:CCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCC="
	)
	for _, tt := range []struct {
		name string
		// built is the module that zipcheck built, served the hash of the proxy's zip, and zipcheck
		// the exit code of zipcheck's build.
		built, served, zipcheck string
		wantExit                int
		want, output, signed    string
	}{
		{
			name: "the proxy serves the zip of the commit", built: verifiedVersion,
			served: builtHash, zipcheck: "0", want: "release-verify: PASS\n", output: "code=0\n",
			signed: "the proxy's zip\n",
		},
		{
			name: "the proxy serves another zip", built: verifiedVersion, served: otherHash,
			zipcheck: "0", wantExit: 1, output: "code=1\n",
			want: "with the hash " + otherHash + ", not " + builtHash + ", the hash of the zip",
		},
		{
			name: "the built zip is of another version", built: "example.com/m/v2@v2.0.0",
			served: builtHash, zipcheck: "0", wantExit: 2, output: "code=2\n",
			want: "release-verify: \"\" is not an h1: hash\n",
		},
		{
			name: "a zip that zipcheck fails", built: verifiedVersion, served: builtHash,
			zipcheck: "1", wantExit: 1, want: "zipcheck: PASS\n",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root, bin := t.TempDir(), t.TempDir()
			linkScripts(t, root, "release-verify.sh")
			writeExecutable(t, root, "bin/zipcheck", publishZipcheckStub)
			writeExecutable(t, bin, "go", publishGoStub)
			writeFiles(t, root, map[string]string{
				"runner/empty": "", "proxy.zip": "the proxy's zip\n",
			})
			output := filepath.Join(root, "output")
			env := environ(map[string]string{
				"PATH": pathWith(bin), "RUNNER_TEMP": filepath.Join(root, "runner"),
				"GITHUB_OUTPUT": output, "TAG": "v2.1.0", "MODULE": "example.com/m/v2",
				"ZIPCHECK": "", "GOPROXY": "https://proxy.golang.org", "GOSUMDB": "sum.golang.org",
				"STUB_DIR": root, "STUB_BUILT": tt.built, "STUB_HASH": builtHash,
				"STUB_SERVED": tt.served, "STUB_ZIPCHECK": tt.zipcheck,
			})

			var result scriptResult
			for _, text := range []string{"bin/zipcheck -version", "release-verify.sh"} {
				shell, script := workflowStep(t, "release.yml", "publish", text)
				writeFiles(t, root, map[string]string{"step.sh": script})
				command := strings.Fields(strings.ReplaceAll(shell, "{0}", "step.sh"))
				result = runScript(t, root, env, command[0], command[1:]...)
				if result.exit != 0 {
					break
				}
			}

			result.check(t, tt.wantExit, tt.want)
			if got := readFile(t, output); got != tt.output {
				t.Errorf("GITHUB_OUTPUT holds %q, want %q", got, tt.output)
			}
			if got := readFile(t, filepath.Join(root, "runner", "v2.1.0.zip")); got != tt.signed {
				t.Errorf("the zip to sign is %q, want %q", got, tt.signed)
			}
		})
	}
}
