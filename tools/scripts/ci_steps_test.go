package scripts

import (
	"maps"
	"path/filepath"
	"strings"
	"testing"
)

// queueGhStub is a stand-in for gh: gh pr list prints STUB_PULLS and exits with STUB_PR_EXIT.
const queueGhStub = `#!/bin/sh
echo "gh $*" >>"$STUB_LOG"
echo "$STUB_PULLS"
exit "$STUB_PR_EXIT"
`

// accessGhStub is a stand-in for gh: gh api prints STUB_ACCESS and exits with STUB_API_EXIT.
const accessGhStub = `#!/bin/sh
echo "gh $*" >>"$STUB_LOG"
echo "$STUB_ACCESS"
exit "$STUB_API_EXIT"
`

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

// ciStep is a script of a CI step, with what each of its cases runs it with.
type ciStep struct {
	files, stubs, vars map[string]string
	cases              []ciCase
}

// ciCase is a run of a ciStep with more files and variables: its exit code, parts of what the
// script prints and of the attestations that watchdog-read.sh writes, all of GITHUB_OUTPUT, and
// parts of the log of the programs that it runs.
type ciCase struct {
	name         string
	files, vars  map[string]string
	exit         int
	out          []string
	attestations []string
	output       string
	calls        []string
	// unresumed says that the script ends inside a command whose output goes to a file, which then
	// gets the line that resumes workflow commands.
	unresumed bool
}

// accessCases returns the cases of pr-author-permission.sh: each access that GitHub gives, a
// refused read and an answer that is no access.
func accessCases() []ciCase {
	cases := []ciCase{
		{
			name: "gh cannot read the access", exit: 1,
			vars: map[string]string{
				"STUB_ACCESS": `{"message":"Must have push access"}`, "STUB_API_EXIT": "1",
			},
			out: []string{"pr-author-permission: gh api could not read the access of octocat to " +
				"permitio/permit-golang\n"},
		},
		{
			name: "gh returns something else", exit: 1,
			vars: map[string]string{"STUB_ACCESS": "write\npermission=admin"},
			out:  []string{"\", not admin, write, read or none\n"},
		},
	}
	for _, access := range []string{"admin", "write", "read", "none"} {
		cases = append(cases, ciCase{
			name: "the access " + access, vars: map[string]string{"STUB_ACCESS": access},
			output: "permission=" + access + "\n",
			calls: []string{"gh api repos/permitio/permit-golang/collaborators/octocat/" +
				"permission --jq .permission\n"},
		})
	}
	return cases
}

// TestCISteps checks the scripts of the CI steps that only run other programs, with stubs of
// these: their exit codes, outputs and calls. Each stops workflow commands until it ends.
func TestCISteps(t *testing.T) {
	t.Parallel()
	const (
		sha = "0123456789abcdef0123456789abcdef01234567"
		v1  = `[{"name": "v1.3.0", "commit": {"sha": "` + sha + `"}}]`
		v2  = `[{"tag_name": "v2.0.0", "draft": false}, {"tag_name": "v2.1.0", "draft": true}]`
		// queueNow is 2026-12-16T12:00:00Z.
		queueNow = "1797422400"
	)
	steps := map[string]ciStep{
		"api-coverage.sh": {cases: []ciCase{
			{name: "the records hold", calls: []string{"built apicoverage"}},
			{
				name: "a record is incomplete",
				vars: map[string]string{"STUB_BUILT_EXIT": "2"},
				exit: 2,
			},
			{
				name: "only a test of the root package fails", exit: 1,
				vars: map[string]string{"STUB_TESTS": "test *", "STUB_TEST_EXIT": "1"},
			},
			{
				name: "only the end-to-end dry run fails", exit: 1,
				vars: map[string]string{"STUB_TESTS": "-C tools test *", "STUB_TEST_EXIT": "1"},
			},
		}},
		"consumer-check.sh": {cases: []ciCase{
			{name: "the checks pass", calls: []string{"go vet ./...", "built checkgotest"}},
			{
				name: "a test of consumer/ fails", vars: map[string]string{"STUB_TEST_EXIT": "3"},
				exit: 1, out: []string{"go test exited 3 in consumer/."},
			},
			{
				name: "checkgotest finds a required test that did not run",
				vars: map[string]string{"STUB_BUILT_EXIT": "2"}, exit: 2,
			},
		}},
		"dependabot-queue.sh": {
			stubs: map[string]string{"gh": queueGhStub},
			vars: map[string]string{
				"GH_TOKEN": "fake", "GITHUB_REPOSITORY": "permitio/permit-golang", "NOW": queueNow,
				"STUB_PR_EXIT": "0",
			},
			cases: []ciCase{
				{
					name: "two open, the oldest 9 days and 12 hours old",
					vars: map[string]string{"STUB_PULLS": `[{"createdAt":"2026-12-15T00:00:00Z"},` +
						`{"createdAt":"2026-12-07T00:00:00Z"}]`},
					output: "open=2\noldest_days=9\n",
					out: []string{"dependabot-queue: 2 open Dependabot pull requests; the oldest " +
						"is 9 days old\n"},
					calls: []string{"gh pr list --repo permitio/permit-golang --app dependabot " +
						"--state open --limit 1000 --json createdAt\n"},
				},
				{
					name: "none open", vars: map[string]string{"STUB_PULLS": "[]"},
					output: "open=0\noldest_days=\n", out: []string{"the oldest is no days old\n"},
				},
				{
					name: "gh fails", exit: 1,
					vars: map[string]string{"STUB_PULLS": "[]", "STUB_PR_EXIT": "1"},
					out: []string{"dependabot-queue: gh pr list could not list the open " +
						"Dependabot pull requests of permitio/permit-golang\n"},
				},
				{
					name: "gh lists something else", exit: 1,
					vars: map[string]string{"STUB_PULLS": `{"message":"Bad credentials"}`},
					out: []string{"dependabot-queue: gh pr list returned something other than a " +
						"list of pull requests\n"},
				},
			},
		},
		"module-artifacts.sh": {
			// dist holds the zip that the archive step of the job left, so SHA256SUMS lists it.
			files: map[string]string{"runner/dist/placeholder.txt": "x"},
			vars: map[string]string{
				"TAG": "v2.0.0",
			},
			cases: []ciCase{
				{
					name: "the artifacts are written",
					out:  []string{sha256Hex([]byte("x")) + "  placeholder.txt\n"},
				},
				{
					name: "zipcheck did not run", vars: map[string]string{"STUB_BUILT_EXIT": "2"},
					exit: 2,
				},
			},
		},
		"pr-author-permission.sh": {
			stubs: map[string]string{"gh": accessGhStub},
			vars: map[string]string{
				"GH_TOKEN": "fake", "GITHUB_REPOSITORY": "permitio/permit-golang",
				"PR_AUTHOR": "octocat", "STUB_API_EXIT": "0",
			},
			cases: accessCases(),
		},
		"test-leg.sh": {
			vars: map[string]string{
				"GO_VERSION": "1.27.2", "DEPS": "floor", "SCRIPTS_TEST_SECONDS": "150",
			},
			cases: []ciCase{
				{
					name: "a floor leg that passes",
					out: []string{
						"Go: go1.27.2, dependencies: floor",
						"The tests of tools/scripts took 12.5s, of at most 150s.",
					},
					calls: []string{
						"fetch-tool.sh gitleaks\n", "built checkgotest\nbuilt checkgotest\n",
						"test -count=1 -run ^$ -bench . -benchtime 100x .",
					},
				},
				{
					name:  "a ceiling leg moves the dependencies first",
					vars:  map[string]string{"DEPS": "ceiling"},
					calls: []string{"get -u -t ./...", "git diff --stat"},
				},
				{
					name: "a leg on another Go release",
					vars: map[string]string{"STUB_GOVERSION": "go1.26.9"}, exit: 2,
					out: []string{"This leg must run go1.27.2, but go env GOVERSION is go1.26.9."},
				},
				{
					name: "only a test of the root module fails", exit: 1,
					vars: map[string]string{"STUB_TESTS": "test *", "STUB_TEST_EXIT": "1"},
					out:  []string{"go test exited 1 in the root module, 0 in tools/, 0 in the "},
				},
				{
					name: "only a test of tools/ fails", exit: 1,
					vars: map[string]string{
						"STUB_TESTS": "-C tools test *-json ./...", "STUB_TEST_EXIT": "1",
					},
					out: []string{"go test exited 0 in the root module, 1 in tools/, 0 in the "},
				},
				{
					name: "only the end-to-end dry run fails", exit: 1,
					vars: map[string]string{"STUB_TESTS": "*-e2e.dryrun", "STUB_TEST_EXIT": "1"},
					out:  []string{" 0 in tools/, 1 in the end-to-end dry run, 0 in the dry run"},
				},
				{
					name: "only the dry run of the upgrade test fails", exit: 1,
					vars: map[string]string{
						"STUB_TESTS": "*-upgrade.dryrun", "STUB_TEST_EXIT": "1",
					},
					out: []string{" 1 in the dry run of the upgrade test and 0 in skills/"},
				},
				{
					name: "only a test of the migration skill fails", exit: 1,
					vars: map[string]string{"STUB_TESTS": "-C skills/*", "STUB_TEST_EXIT": "1"},
					out: []string{" 0 in the dry run of the upgrade test and 1 in " +
						"skills/permit-golang-v2-migration."},
				},
				{
					name: "only a benchmark fails", exit: 1,
					vars: map[string]string{"STUB_TESTS": "*-bench *", "STUB_TEST_EXIT": "1"},
				},
				{
					name: "checkgotest finds a required test that did not run",
					vars: map[string]string{"STUB_BUILT_EXIT": "2"}, exit: 2,
				},
				{
					name: "the tests of tools/scripts took too long",
					vars: map[string]string{"STUB_SCRIPTS_SECONDS": "151"}, exit: 1,
					out: []string{"The tests of tools/scripts took longer than 150 seconds: run " +
						"them in parallel"},
				},
				{
					name: "go test reports no time for tools/scripts",
					vars: map[string]string{"STUB_SCRIPTS_SECONDS": ""}, exit: 2,
					out: []string{"go test reported no single time for the tests of tools/scripts"},
				},
			},
		},
		"watchdog-read.sh": {
			stubs: map[string]string{"gh": watchdogGhStub},
			vars: map[string]string{
				"GH_TOKEN": "fake", "REPOSITORY": "permitio/permit-golang", "STUB_API_EXIT": "0",
				"STUB_TAGS_JSON": v1, "STUB_RELEASES_JSON": v2, "STUB_DOWNLOAD_EXIT": "0",
				"STUB_VERIFY_EXIT": "0", "STUB_VERIFIED": `"genuine"`,
			},
			cases: []ciCase{
				{
					name: "everything is read",
					attestations: []string{
						`"tag": "v2.0.0"`, `"error": ""`, `"verified": "genuine"`,
						`"sha256": "` + sha256Hex([]byte("zip")) + `"`,
					},
					calls: []string{
						"workflows/release.yml/runs?per_page=100\n",
						"workflows/ci.yml/runs?head_sha=" + sha + "&event=push&per_page=100\n",
						"--signer-workflow permitio/permit-golang/.github/workflows/release.yml " +
							"--source-ref refs/heads/master --format json\n",
					},
				},
				{
					name: "an attestation that does not verify is recorded",
					vars: map[string]string{"STUB_VERIFY_EXIT": "1"},
					attestations: []string{
						`"error": "gh attestation verify failed: `, `"verified": null`,
					},
				},
				{
					name: "a zip that cannot be downloaded is recorded",
					vars: map[string]string{"STUB_DOWNLOAD_EXIT": "1"},
					attestations: []string{
						`"error": "gh release download failed: `, `"verified": null`,
					},
				},
				{
					name: "a v1 tag whose commit is not a commit hash", exit: 1,
					vars: map[string]string{
						"STUB_TAGS_JSON": `[{"name": "v1.3.0", "commit": {"sha": "not-a-hash"}}]`,
					},
					out: []string{`The tags list a v1 tag whose commit is "not-a-hash", not a ` +
						"commit hash."},
				},
				{
					name:      "the tags cannot be read",
					vars:      map[string]string{"STUB_API_EXIT": "1"},
					exit:      2,
					unresumed: true,
					out: []string{
						"watchdog-read: gh api --paginate repos/permitio/permit-golang/tags",
					},
				},
			},
		},
		"zapslog-example.sh": {
			files: map[string]string{
				"internal/logging/testdata/zapslog_example.go.txt": "package main\n",
			},
			vars: map[string]string{
				"ZAP_VERSION": "v1.0.0", "ZAP_EXP_VERSION": "v0.1.0", "SDK_VERSION": "v2.0.0",
			},
			cases: []ciCase{
				{name: "the example passes", calls: []string{"built zapslog-example-bin"}},
				{
					name: "the example fails",
					vars: map[string]string{"STUB_BUILT_EXIT": "1"},
					exit: 1,
				},
				{
					name: "a setup command fails",
					files: map[string]string{
						"runner/zapslog-example/main.go": "from another run\n",
					},
					exit: 2,
					out:  []string{`zapslog-example: did not run: "mkdir `},
				},
			},
		},
	}
	for script, step := range steps {
		for _, tt := range step.cases {
			t.Run(script+"/"+tt.name, func(t *testing.T) {
				t.Parallel()
				files, vars := maps.Clone(step.files), maps.Clone(step.vars)
				if files == nil {
					files = map[string]string{}
				}
				if vars == nil {
					vars = map[string]string{}
				}
				maps.Copy(files, tt.files)
				maps.Copy(vars, tt.vars)

				run := runCIScript(t, script, files, step.stubs, vars)

				run.check(t, tt.exit, tt.out...)
				if !tt.unresumed {
					if _, after := splitStopped(t, run.stdout); after != "" {
						t.Errorf("printed after workflow commands resumed: %q", after)
					}
				}
				if got := readFile(t, filepath.Join(run.root, "output")); got != tt.output {
					t.Errorf("GITHUB_OUTPUT holds %q, want %q", got, tt.output)
				}
				for _, want := range tt.calls {
					if !strings.Contains(run.calls, want) {
						t.Errorf("the stubs did not log %q; calls:\n%s", want, run.calls)
					}
				}
				attestations := readFile(t, filepath.Join(run.root, "runner", "watchdog",
					"attestations.json"))
				if len(tt.attestations) > 0 && strings.Count(attestations, `"tag"`) != 1 {
					t.Errorf("attestations.json is not of the one published release:\n%s",
						attestations)
				}
				for _, want := range tt.attestations {
					if !strings.Contains(attestations, want) {
						t.Errorf("attestations.json does not contain %q:\n%s", want, attestations)
					}
				}
			})
		}
	}
}
