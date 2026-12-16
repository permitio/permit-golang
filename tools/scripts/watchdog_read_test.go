package scripts

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// watchdogGhStub is a stand-in for gh. For gh api it prints STUB_TAGS_JSON for the tags,
// STUB_RELEASES_JSON for the releases and an empty list for the runs, and exits with
// STUB_API_EXIT. For gh release download it writes the zip into the --dir, as the --pattern names
// it, and exits with STUB_DOWNLOAD_EXIT. For gh attestation verify it prints STUB_VERIFIED and
// exits with STUB_VERIFY_EXIT.
const watchdogGhStub = `#!/bin/sh
echo "gh $*" >>"$STUB_LOG"
case $1 in
api)
	case $* in
	*/tags*) echo "$STUB_TAGS_JSON" ;;
	*/releases*) echo "$STUB_RELEASES_JSON" ;;
	*) echo '[]' ;;
	esac
	exit "$STUB_API_EXIT"
	;;
release)
	while [ $# -gt 0 ]; do
		case $1 in
		--dir) dir=$2 ;;
		--pattern) pattern=$2 ;;
		esac
		shift
	done
	if [ "$STUB_DOWNLOAD_EXIT" = 0 ]; then printf 'zip' >"$dir/$pattern"; fi
	exit "$STUB_DOWNLOAD_EXIT"
	;;
attestation)
	echo "$STUB_VERIFIED"
	exit "$STUB_VERIFY_EXIT"
	;;
esac
`

// TestWatchdogRead checks the exit paths of watchdog-read.sh: everything read and every v2
// release recorded, a release whose attestation does not verify, which is recorded and passes, a
// v1 tag whose commit is not a commit hash, and a read of the tags that fails.
func TestWatchdogRead(t *testing.T) {
	t.Parallel()
	const (
		sha    = "0123456789abcdef0123456789abcdef01234567"
		v1     = `[{"name": "v1.3.0", "commit": {"sha": "` + sha + `"}}]`
		v2     = `[{"tag_name": "v2.0.0", "draft": false}]`
		verify = `{"verified": true}`
	)
	cases := []struct {
		name     string
		vars     map[string]string
		wantExit int
		wantOut  string
		// wantTag and wantError are checked in attestations.json, which the script writes.
		wantTag, wantError string
	}{
		{
			name: "everything is read", wantExit: 0,
			vars: map[string]string{
				"STUB_TAGS_JSON": v1, "STUB_RELEASES_JSON": v2, "STUB_VERIFIED": verify,
			},
			wantTag: `"tag": "v2.0.0"`, wantError: `"error": ""`,
		},
		{
			name: "an attestation that does not verify is recorded", wantExit: 0,
			vars: map[string]string{
				"STUB_TAGS_JSON": v1, "STUB_RELEASES_JSON": v2, "STUB_VERIFY_EXIT": "1",
			},
			wantTag:   `"tag": "v2.0.0"`,
			wantError: `"error": "gh attestation verify failed: `,
		},
		{
			name: "a v1 tag whose commit is not a commit hash", wantExit: 1,
			vars: map[string]string{
				"STUB_TAGS_JSON":     `[{"name": "v1.3.0", "commit": {"sha": "not-a-hash"}}]`,
				"STUB_RELEASES_JSON": "[]",
			},
			wantOut: `The tags list a v1 tag whose commit is "not-a-hash", not a commit hash.`,
		},
		{
			name: "the tags cannot be read", wantExit: 2,
			vars: map[string]string{
				"STUB_TAGS_JSON": "[]", "STUB_RELEASES_JSON": "[]", "STUB_API_EXIT": "1",
			},
			wantOut: "watchdog-read: gh api --paginate repos/permitio/permit-golang/tags",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			stubs := map[string]string{"gh": watchdogGhStub}
			vars := map[string]string{
				"GH_TOKEN": "fake", "REPOSITORY": "permitio/permit-golang",
				"STUB_DOWNLOAD_EXIT": "0", "STUB_VERIFY_EXIT": "0", "STUB_API_EXIT": "0",
				"STUB_TAGS_JSON": "[]", "STUB_RELEASES_JSON": "[]", "STUB_VERIFIED": "null",
			}
			maps.Copy(vars, tt.vars)
			run := runCIScript(t, "watchdog-read.sh", nil, stubs, vars)
			if run.exit != tt.wantExit {
				t.Errorf("exit = %d, want %d; stdout:\n%s\nstderr:\n%s",
					run.exit, tt.wantExit, run.stdout, run.stderr)
			}
			if output := run.stdout + run.stderr; tt.wantOut != "" &&
				!strings.Contains(output, tt.wantOut) {
				t.Errorf("the output does not contain %q:\n%s", tt.wantOut, output)
			}
			if tt.wantTag == "" {
				return
			}
			attestations, err := os.ReadFile(filepath.Join(run.root, "runner", "watchdog",
				"attestations.json"))
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{tt.wantTag, tt.wantError} {
				if !strings.Contains(string(attestations), want) {
					t.Errorf("attestations.json does not contain %q:\n%s", want, attestations)
				}
			}
		})
	}
}
