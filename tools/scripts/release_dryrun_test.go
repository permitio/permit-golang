package scripts

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The stubs of the dry run's tools append their command lines to the file STUB_LOG names.
// releasecheck lanes prints STUB_LANES and exits with STUB_LANES_EXIT; any other releasecheck
// copies the files that -ci-runs and -evidence name into STUB_DIR, and exits with STUB_VALIDATE.
// apisurface exits with STUB_MIGRATION. zipcheck -repo <dir> -version <v> -out <file> copies
// STUB_DIR/module.zip to <file>, prints zipcheck's first line with the version STUB_VERSION, or
// <v>, and the hash STUB_HASH, and exits with STUB_ZIPCHECK; zipcheck -zip <file> exits 0.
const (
	releasecheckStub = `#!/bin/sh
printf 'releasecheck %s\n' "$*" >>"$STUB_LOG"
if [ "$1" = lanes ]; then
	printf '%s' "$STUB_LANES"
	exit "${STUB_LANES_EXIT:-0}"
fi
while [ $# -gt 0 ]; do
	case $1 in
	-ci-runs) cp "$2" "$STUB_DIR/ci-runs.json" ;;
	-evidence) cp "$2" "$STUB_DIR/evidence.json" ;;
	esac
	shift
done
exit "${STUB_VALIDATE:-0}"
`
	apisurfaceStub = `#!/bin/sh
printf 'apisurface %s\n' "$*" >>"$STUB_LOG"
exit "${STUB_MIGRATION:-0}"
`
	dryrunZipcheckStub = `#!/bin/sh
printf 'zipcheck %s\n' "$*" >>"$STUB_LOG"
if [ "$1" = -zip ]; then
	exit 0
fi
cp "$STUB_DIR/module.zip" "$6"
printf 'zipcheck: example.com/m/v2@%s %s\n' "${STUB_VERSION:-$4}" "$STUB_HASH"
exit "${STUB_ZIPCHECK:-0}"
`
)

// newDryrunRepository makes a git repository in which release-dryrun.sh would pass: its version.go
// has the Version 2.1.0, and bin/ links to the stubs of the dry run's tools in stubs. changed
// replaces files of the repository, and an empty content leaves the file out. It returns the
// repository and its HEAD.
func newDryrunRepository(
	t *testing.T,
	stubs string,
	changed map[string]string,
) (root, head string) {
	t.Helper()
	root = t.TempDir()
	linkScripts(t, root, "release-dryrun.sh", "release-verify.sh")
	for _, tool := range []string{"releasecheck", "apisurface", "zipcheck"} {
		if _, ok := changed["bin/"+tool]; !ok {
			linkFile(t, root, "bin/"+tool, filepath.Join(stubs, tool))
		}
	}
	files := map[string]string{
		"version.go": "package permit\n\n// Version is the version.\nconst Version = \"2.1.0\"\n",
		"tools/e2e/local-only.txt": "# Local-only methods.\n\n  # A.B org-key api.old\n" +
			"ProjectsService.List org-key api.projects\nAPIKeysService.Get org-key api.api_keys\n" +
			"ProjectsService.Create org-key api.projects\n",
	}
	maps.Copy(files, changed)
	maps.DeleteFunc(files, func(_, content string) bool { return content == "" })
	writeFiles(t, root, files)
	gitInit(t, root)
	return root, commit(t, root, "The release.")
}

// TestReleaseDryrun checks the checks that the dry run of a release runs, with the real go, git
// and jq: it runs each of them whatever the others did, and passes only when each of them does.
func TestReleaseDryrun(t *testing.T) {
	t.Parallel()
	genuine, hash := moduleZip(t, "v2.1.0-dryrun", moduleFiles)
	tampered, _ := moduleZip(t, "v2.1.0-dryrun", map[string]string{
		"go.mod": moduleFiles["go.mod"], "LICENSE": moduleFiles["LICENSE"],
		"m.go": moduleFiles["m.go"], "install.go": "package m\n\nfunc init() {}\n",
	})
	lanes := "releasecheck lanes -root <root>"
	validate := "releasecheck validate -root <root> -tag v2.1.0-rc.1 -sha {head} " +
		"-master {head} -ci-runs "
	migration := "apisurface -mode migration -root <root>"
	build := "zipcheck -repo <root> -version v2.1.0-dryrun -out "
	check := "zipcheck -zip "
	tests := []struct {
		name string
		// args are the arguments, HEAD's commit when nil.
		args []string
		// zip is the zip that zipcheck writes, the genuine one when empty.
		zip string
		// files replace files of the repository, and an empty content leaves the file out; env
		// adds to the environment.
		files, env map[string]string
		// wantExit is the exit code, want parts of what the script prints, and ran the tools
		// that it ran, in order, each by a prefix of its command line; {head} in want and ran is
		// HEAD's commit, and <root> in ran the repository root.
		wantExit int
		want     []string
		ran      []string
	}{
		{
			name: "a pull request whose release would pass", wantExit: 0,
			ran: []string{lanes, validate, migration, build, check},
			want: []string{
				"release-dryrun: validate v2.1.0-rc.1 at {head}\n",
				"release-dryrun: validate passed\n", "release-dryrun: migration passed\n",
				"release-dryrun: zipcheck passed\n",
				"release-verify: the module proxy serves example.com/m/v2@v2.1.0-dryrun with " +
					"the hash " + hash + " of the zip built from the tagged commit\n",
				"release-dryrun: verify passed\n", "release-dryrun: PASS\n",
			},
		},
		{
			name: "a tampered zip", zip: tampered, wantExit: 1,
			ran: []string{lanes, validate, migration, build},
			want: []string{
				"release-verify: FAIL: the module proxy serves example.com/m/v2@v2.1.0-dryrun " +
					"with the hash h1:",
				"release-dryrun: FAIL: verify\n", "release-dryrun: FAIL\n",
			},
		},
		{
			name:     "a release that validate fails",
			env:      map[string]string{"STUB_VALIDATE": "1"},
			wantExit: 1,
			ran:      []string{lanes, validate, migration, build, check},
			want: []string{
				"release-dryrun: verify passed\n",
				"release-dryrun: FAIL: validate\n",
			},
		},
		{
			name:     "a migration check that did not run",
			env:      map[string]string{"STUB_MIGRATION": "2"},
			wantExit: 2,
			ran:      []string{lanes, validate, migration, build, check},
			want: []string{
				"release-dryrun: did not run: migration (exit 2)\n",
				"release-dryrun: DID NOT RUN\n",
			},
		},
		{
			name:     "a zip that zipcheck fails",
			env:      map[string]string{"STUB_ZIPCHECK": "1"},
			wantExit: 1,
			ran:      []string{lanes, validate, migration, build},
			want: []string{
				"release-dryrun: verify does not run, as zipcheck did not pass\n",
				"release-dryrun: did not run: verify\n", "release-dryrun: FAIL: zipcheck\n",
			},
		},
		{
			name:     "a zipcheck that printed no hash",
			env:      map[string]string{"STUB_HASH": "sha256:abc"},
			wantExit: 2,
			ran:      []string{lanes, validate, migration, build},
			want: []string{
				"release-dryrun: zipcheck printed no h1: hash of the module at v2.1.0-dryrun\n",
				"release-dryrun: did not run: verify (exit 2)\n",
			},
		},
		{
			name: "a zipcheck that printed the hash of another version", wantExit: 2,
			env: map[string]string{"STUB_VERSION": "v2.1.0"},
			ran: []string{lanes, validate, migration, build},
			want: []string{
				"release-dryrun: zipcheck printed no h1: hash of the module at v2.1.0-dryrun\n",
				"release-dryrun: did not run: verify (exit 2)\n",
			},
		},
		{
			name: "a commit that is not a hash", args: []string{"HEAD"}, wantExit: 2,
			want: []string{"release-dryrun: \"HEAD\" is not a full commit hash\n"},
		},
		{
			name: "a commit that is not HEAD", args: []string{otherCommit}, wantExit: 2,
			want: []string{"release-dryrun: " + otherCommit + " is not HEAD, {head}, whose tree " +
				"zipcheck builds: check out " + otherCommit + " first\n"},
		},
		{
			name: "no argument", args: []string{}, wantExit: 2,
			want: []string{"release-dryrun: usage: release-dryrun.sh <sha>\n"},
		},
		{
			name: "a version.go without Version", wantExit: 2,
			files: map[string]string{"version.go": "package permit\n"},
			want: []string{"release-dryrun: version.go has no line const Version = " +
				"\"<version>\"\n"},
		},
		{
			name:     "test legs that releasecheck cannot read",
			wantExit: 2,
			env: map[string]string{
				"STUB_LANES_EXIT": "2",
				"STUB_LANES": "releasecheck: DID NOT RUN: ci.yml: " +
					"no such file or directory\nreleasecheck: DID NOT RUN\n",
			},
			ran: []string{lanes},
			want: []string{
				"releasecheck: DID NOT RUN: ci.yml: no such file or directory\n",
				"release-dryrun: releasecheck lanes printed no Go release of a test leg of " +
					".github/workflows/ci.yml\nrelease-dryrun: DID NOT RUN\n",
			},
		},
		{
			name:     "no test legs",
			wantExit: 2,
			env:      map[string]string{"STUB_LANES": ""},
			ran:      []string{lanes},
			want: []string{"release-dryrun: releasecheck lanes printed no Go release of a test " +
				"leg of .github/workflows/ci.yml\n"},
		},
		{
			name: "no zipcheck", wantExit: 2,
			files: map[string]string{"bin/zipcheck": ""},
			want:  []string{"release-dryrun: zipcheck is not at "},
		},
	}
	stubs := t.TempDir()
	writeExecutable(t, stubs, "releasecheck", releasecheckStub)
	writeExecutable(t, stubs, "apisurface", apisurfaceStub)
	writeExecutable(t, stubs, "zipcheck", dryrunZipcheckStub)
	// The script changes nothing in the repository, so the cases that change no file share one.
	sharedRoot, sharedHead := newDryrunRepository(t, stubs, nil)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root, head := sharedRoot, sharedHead
			if tt.files != nil {
				root, head = newDryrunRepository(t, stubs, tt.files)
			}
			stubDir := t.TempDir()
			log, zip, args := filepath.Join(stubDir, "tools.log"), tt.zip, tt.args
			if zip == "" {
				zip = genuine
			}
			if args == nil {
				args = []string{head}
			}
			writeFiles(t, stubDir, map[string]string{"module.zip": zip})

			result := runLinked(t, root, append(gitEnv(root), environ(offline, map[string]string{
				"STUB_LOG": log, "STUB_DIR": stubDir, "STUB_HASH": hash,
				"STUB_LANES": "go1.26.0\ngo1.26.9\ngo1.27.2\n",
			}, tt.env)...), "release-dryrun.sh", args...)

			names := strings.NewReplacer("{head}", head, "<root>", root)
			for i := range tt.want {
				tt.want[i] = names.Replace(tt.want[i])
			}
			result.check(t, tt.wantExit, tt.want...)
			ran := strings.Split(strings.TrimSuffix(readFile(t, log), "\n"), "\n")
			if !slices.EqualFunc(ran, tt.ran, func(got, want string) bool {
				return strings.HasPrefix(got, names.Replace(want))
			}) && (tt.ran != nil || ran[0] != "") {
				t.Errorf("the tools ran\n%q\nwant\n%q", ran, tt.ran)
			}
			if tt.wantExit == 0 {
				checkDryrunInputs(t, head, readFile(t, filepath.Join(stubDir, "ci-runs.json")),
					readFile(t, filepath.Join(stubDir, "evidence.json")))
			}
		})
	}
}

// checkDryrunInputs checks the inputs that the dry run made up for releasecheck: one run of CI, a
// push of head that succeeded; and harness evidence of head, on each Go release that releasecheck
// lanes printed, with each phase of tools/e2e/local-only.txt passed.
func checkDryrunInputs(t *testing.T, head, ciRuns, evidence string) {
	t.Helper()
	type run struct {
		ID         int64  `json:"id"`
		RunAttempt int    `json:"run_attempt"`
		HeadSHA    string `json:"head_sha"`
		Event      string `json:"event"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
	}
	var runs struct {
		TotalCount   int   `json:"total_count"`
		WorkflowRuns []run `json:"workflow_runs"`
	}
	if err := json.Unmarshal([]byte(ciRuns), &runs); err != nil {
		t.Fatalf("the runs of CI are not JSON: %v\n%s", err, ciRuns)
	}
	want := []run{{1, 1, head, "push", "completed", "success"}}
	if runs.TotalCount != 1 || !slices.Equal(runs.WorkflowRuns, want) {
		t.Errorf("the runs of CI are %+v, want %+v", runs, want)
	}
	var got struct {
		SDKCommit    string   `json:"sdk_commit"`
		ReportSHA256 string   `json:"report_sha256"`
		Lanes        []string `json:"lanes"`
		PassedPhases []string `json:"passed_phases"`
	}
	if err := json.Unmarshal([]byte(evidence), &got); err != nil {
		t.Fatalf("the evidence is not JSON: %v\n%s", err, evidence)
	}
	if got.SDKCommit != head || got.ReportSHA256 != strings.Repeat("0", 64) ||
		!slices.Equal(got.Lanes, []string{"go1.26.0", "go1.26.9", "go1.27.2"}) ||
		!slices.Equal(got.PassedPhases, []string{"api.api_keys", "api.projects"}) {
		t.Errorf("the evidence is %+v; want the commit, zeros, the three legs and the two phases",
			got)
	}
}
