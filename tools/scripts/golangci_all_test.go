package scripts

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// golangciStub is a stand-in for golangci-lint. It appends its directory and arguments to the
// file STUB_LOG names, prints its version, 2.14.0, for version --short, and exits with the code
// that STUB_EXITS gives the step, as space-separated "<step>=<code>" pairs. A step is "verify",
// "fmt", or "run:<directory name>".
const golangciStub = `#!/bin/sh
printf '%s|%s\n' "$(pwd -P)" "$*" >>"$STUB_LOG"
case "$1" in
version) echo 2.14.0; exit 0 ;;
config) step=verify ;;
fmt) step=fmt ;;
run) step="run:${PWD##*/}" ;;
*) exit 99 ;;
esac
for pair in $STUB_EXITS; do
	if [ "${pair%%=*}" = "$step" ]; then exit "${pair#*=}"; fi
done
exit 0
`

func TestGolangciAll(t *testing.T) {
	t.Parallel()
	const (
		version = "ROOT|version --short\n"
		verify  = "ROOT|config verify --config CONFIG\n"
		// everyStep are the calls of golangci-lint on a repository with a root module and a
		// module in tools.
		everyStep = version + verify + "ROOT|fmt --diff --config CONFIG\n" +
			"ROOT|run ./... --config CONFIG\nROOT/tools|run ./... --config CONFIG\n"
		download = "fetch-tool: downloading golangci-lint 2.14.0"
		linted   = "golangci-all: linted 2 modules; exit "
	)
	oldStub := strings.Replace(golangciStub, "echo 2.14.0", "echo 2.13.0", 1)
	binary := "golangci-lint-2.14.0-" + runtime.GOOS + "-" + runtime.GOARCH
	archive, oldArchive := tarGz(t, binary+"/lint", golangciStub), tarGz(t, binary+"/lint", oldStub)
	url, settings := startArchiveServer(t, map[string][]byte{
		"/" + binary + ".tar.gz": archive, "/old.tar.gz": oldArchive,
	}, nil)
	lockFor := func(file string, archive []byte) string {
		return "[golangci-lint]\nversion=2.14.0  \nurl = " + url + file + "\narchive = tar.gz\n" +
			"binary = golangci-lint-{version}-{os}-{arch}/lint\n" + sumLines(sha256Hex(archive))
	}
	lock := lockFor("/golangci-lint-{version}-{os}-{arch}.tar.gz", archive)
	// fetch-tool.sh replaces the link to a stub, not the stub, when it installs another binary.
	stub, old := writeStub(t, "lint", golangciStub), writeStub(t, "lint", oldStub)
	for _, tt := range []struct {
		name string
		// installed is the golangci-lint that bin/golangci-lint links to, if any.
		installed string
		// lock is tools/binaries.lock, when it is not the one for the 2.14.0 release. The files in
		// without are missing from the working tree, and untracked is a file that git does not
		// track.
		lock, without, untracked string
		noRepository             bool
		args                     []string
		exits                    string
		exit                     int
		want                     []string
		steps                    string
	}{
		{
			name: "every step passes", installed: stub, steps: everyStep,
			want: []string{
				"golangci-all: golangci-lint 2.14.0: verifying .golangci.yml\n",
				"golangci-all: linting the module in tools\n", linted + "0\n",
			},
		},
		{
			name: "an installed golangci-lint of another version", installed: old,
			want: []string{download, linted + "0\n"}, steps: version + everyStep,
		},
		{
			name: "a download that reports another version",
			lock: lockFor("/old.tar.gz", oldArchive), exit: 2, steps: version,
			want: []string{
				download, "golangci-all: bin/golangci-lint is version 2.13.0, want 2.14.0 from " +
					"tools/binaries.lock\n",
			},
		},
		{
			name: "a download that fails", lock: lockFor("/missing.tar.gz", archive), exit: 2,
			want: []string{"golangci-all: installing golangci-lint 2.14.0 with " +
				".github/scripts/fetch-tool.sh failed\n"},
		},
		{
			name: "a file that is not formatted", installed: stub, exits: "fmt=1", exit: 1,
			want: []string{linted + "1\n"}, steps: everyStep,
		},
		{
			name: "a failure in one step and an issue in another", installed: stub,
			exits: "fmt=3 run:tools=1", exit: 2, steps: everyStep,
			want: []string{
				"golangci-all: golangci-lint fmt --diff in . exited 3, so it did not finish\n",
				linted + "2\n",
			},
		},
		{
			name: "a configuration that does not verify", installed: stub, exits: "verify=1",
			exit: 2, steps: version + verify,
			want: []string{"golangci-all: golangci-lint config verify rejected .golangci.yml\n"},
		},
		{
			name: "a module that git tracks and the working tree does not have", installed: stub,
			without: "tools/go.mod", exit: 2, steps: version,
			want: []string{"golangci-all: git tracks tools/go.mod, but the working tree does not " +
				"have it"},
		},
		{
			name: "no go.mod at the root that git tracks", installed: stub, untracked: "go.mod",
			exit: 2, steps: version,
			want: []string{"golangci-all: git lists no go.mod at the repository root"},
		},
		{
			name: "not a git repository", installed: stub, noRepository: true, exit: 2,
			steps: version,
			want:  []string{"golangci-all: listing the go.mod files git tracks failed\n"},
		},
		{
			name: "no .golangci.yml", installed: stub, without: ".golangci.yml", exit: 2,
			want: []string{"golangci-all: .golangci.yml is missing\n"},
		},
		{
			name: "no golangci-lint in the lock", installed: stub, exit: 2,
			lock: "[other]\nversion = 2.14.0\n",
			want: []string{"golangci-all: tools/binaries.lock has no version for golangci-lint\n"},
		},
		{
			name: "no lock", installed: stub, without: "tools/binaries.lock", exit: 2,
			want: []string{"golangci-all: reading tools/binaries.lock failed\n"},
		},
		{
			name: "arguments", installed: stub, args: []string{"./..."}, exit: 2,
			want: []string{"golangci-all: usage: golangci-all.sh (it takes no arguments)\n"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root, log := t.TempDir(), filepath.Join(t.TempDir(), "stub.log")
			linkScripts(t, root, "golangci-all.sh", "fetch-tool.sh")
			writeFiles(t, root, map[string]string{
				".golangci.yml": "version: \"2\"\n", "tools/binaries.lock": lock,
				"go.mod": "module example.com/root\n", "tools/go.mod": "module example.com/tools\n",
				// The script must not lint these two: the go.mod of .github only keeps it out of
				// the module zip.
				".github/go.mod":                "module example.com/ci\n",
				"tools/testdata/fixture/go.mod": "module example.com/fixture\n",
			})
			if tt.lock != "" {
				writeFiles(t, root, map[string]string{"tools/binaries.lock": tt.lock})
			}
			if !tt.noRepository {
				gitInit(t, root)
			}
			if tt.untracked != "" {
				runGit(t, root, "rm", "--cached", "--quiet", tt.untracked)
			}
			if tt.without != "" {
				if err := os.Remove(filepath.Join(root, tt.without)); err != nil {
					t.Fatal(err)
				}
			}
			if tt.installed != "" {
				linkFile(t, root, "bin/golangci-lint", tt.installed)
			}

			result := runLinked(t, root, append(gitEnv(root), environ(settings, map[string]string{
				"STUB_LOG": log, "STUB_EXITS": tt.exits, "TMPDIR": t.TempDir(),
			})...), "golangci-all.sh", tt.args...)

			result.check(t, tt.exit, tt.want...)
			physical, err := filepath.EvalSymlinks(root)
			if err != nil {
				t.Fatal(err)
			}
			steps := strings.NewReplacer(" "+filepath.Join(root, ".golangci.yml")+"\n", " CONFIG\n",
				physical, "ROOT").Replace(readFile(t, log))
			if steps != tt.steps {
				t.Errorf("golangci-lint ran:\n%s\nwant:\n%s", steps, tt.steps)
			}
		})
	}
}
