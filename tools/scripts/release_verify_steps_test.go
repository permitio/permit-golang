package scripts

import (
	"path/filepath"
	"strings"
	"testing"
)

// The stand-ins for the programs that the job verify of release-verify.yml runs. Each appends its
// arguments to the file STUB_LOG names. gh release download writes the file --pattern names into
// --dir, its last argument, and gh attestation verify exits with STUB_ATTEST. zipcheck, which reads
// the zip, prints zipcheck's first line for the module STUB_ZIP, with the hash STUB_HASH.
const (
	verifyGhStub = `#!/bin/sh
printf 'gh %s\n' "$*" >>"$STUB_LOG"
case $1 in
release) printf 'zip\n' >"$9/$7" ;;
attestation) exit "$STUB_ATTEST" ;;
esac
`
	verifyZipcheckStub = `#!/bin/sh
cat "$2" >/dev/null || exit 2
printf 'zipcheck: %s %s\nzipcheck: PASS\n' "$STUB_ZIP" "$STUB_HASH"
`
)

// TestReleaseVerifySteps runs the steps of release-verify.yml that check a published release, with
// release-verify.sh and stubs of the other programs: the attestations of the release's zip first,
// by release.yml on master for the tag's commit, and then that the module proxy serves the version
// with the hash of that zip. The job's output code is release-verify.sh's exit code, and empty when
// the attestations do not verify.
func TestReleaseVerifySteps(t *testing.T) {
	t.Parallel()
	const (
		attestedHash = "h1:BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB="
		otherHash    = "h1:CCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCC="
		attestation  = "gh attestation verify {zip} --repo octo/repo --cert-identity " +
			"https://github.com/octo/repo/.github/workflows/release.yml@refs/heads/master " +
			"--source-ref refs/heads/master --source-digest " + releaseCommit +
			" --predicate-type "
		download = "gh release download v2.1.0 --repo octo/repo --pattern " +
			"permit-golang-v2.1.0.zip --dir {dir}\n"
		provenance = attestation + "https://slsa.dev/provenance/v1\n"
		sbom       = attestation + "https://cyclonedx.org/bom\n"
	)
	for _, tt := range []struct {
		name string
		// zip is the module that zipcheck finds in the zip, served the hash of the proxy's zip,
		// and attest the exit code of gh attestation verify.
		zip, served, attest string
		wantExit            int
		want, output, calls string
	}{
		{
			name: "the proxy serves the attested zip", zip: verifiedVersion, served: attestedHash,
			attest: "0", want: "release-verify: PASS\n", output: "code=0\n",
			calls: download + provenance + sbom,
		},
		{
			name: "the proxy serves another zip", zip: verifiedVersion, served: otherHash,
			attest: "0", wantExit: 1, output: "code=1\n", calls: download + provenance + sbom,
			want: "with the hash " + otherHash + ", not " + attestedHash + ", the hash of the zip",
		},
		{
			name: "the attested zip is of another version", zip: "example.com/m/v2@v2.0.0",
			served: attestedHash, attest: "0", wantExit: 2, output: "code=2\n",
			want: "release-verify: \"\" is not an h1: hash\n", calls: download + provenance + sbom,
		},
		{
			name: "an attestation that does not verify", zip: verifiedVersion,
			served: attestedHash, attest: "1", wantExit: 1, calls: download + provenance,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root, bin := t.TempDir(), t.TempDir()
			linkScripts(t, root, "release-verify.sh")
			writeExecutable(t, root, "bin/zipcheck", verifyZipcheckStub)
			writeExecutable(t, bin, "gh", verifyGhStub)
			writeExecutable(t, bin, "go", goStub)
			writeFiles(t, root, map[string]string{
				"runner/m.zip": "zip\n", "go-last.err": "", "go-last.exit": "0",
				"go-last.json": `{"Zip": "` + filepath.Join(root, "runner", "m.zip") +
					`", "Sum": "` + tt.served + `"}`,
			})
			log, output := filepath.Join(root, "gh.log"), filepath.Join(root, "output")
			env := environ(map[string]string{
				"PATH": pathWith(bin), "RUNNER_TEMP": filepath.Join(root, "runner"),
				"GITHUB_OUTPUT": output, "GITHUB_SHA": releaseCommit, "REPOSITORY": "octo/repo",
				"TAG": "v2.1.0", "MODULE": "example.com/m/v2", "ZIPCHECK": "",
				"GOPROXY": "https://proxy.golang.org", "GOSUMDB": "sum.golang.org",
				"STUB_LOG": log, "STUB_ATTEST": tt.attest, "STUB_ZIP": tt.zip,
				"STUB_HASH": attestedHash, "STUB_DIR": root,
				"STUB_CALLS": filepath.Join(root, "go.log"),
			})

			var result scriptResult
			for _, text := range []string{"gh attestation verify", "release-verify.sh"} {
				shell, script := workflowStep(t, "release-verify.yml", "verify", text)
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
			dir := filepath.Join(root, "runner", "attested")
			want := strings.NewReplacer("{dir}", dir,
				"{zip}", filepath.Join(dir, "permit-golang-v2.1.0.zip")).Replace(tt.calls)
			if got := readFile(t, log); got != want {
				t.Errorf("gh ran with\n%s\nwant\n%s", got, want)
			}
		})
	}
}
