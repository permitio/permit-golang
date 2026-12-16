package scripts

import (
	"path/filepath"
	"strings"
	"testing"
)

// installStub stands in for prek and for go. It appends its name and arguments to the file that
// STUB_CALLS names, prints a workflow command, and fails while STUB_FAILS, a list of the numbers
// of calls, holds the number of this call.
const installStub = `#!/bin/sh
printf '%s %s\n' "${0##*/}" "$*" >>"$STUB_CALLS"
echo "::error::a download printed this"
case " $STUB_FAILS " in
*" $(grep -vc '^sleep ' "$STUB_CALLS") "*) exit 1 ;;
esac
`

// TestPrekInstall checks that prek-install.sh downloads the hooks and the Go modules, tries again
// when a download fails, three times in all, and runs no hook.
func TestPrekInstall(t *testing.T) {
	t.Parallel()
	const (
		hooks   = "prek --cd ROOT prepare-hooks --color=never --no-progress\n"
		modules = "go -C ROOT/. mod download\ngo -C ROOT/tools mod download\n"
		wait    = "sleep 10\n"
	)
	bin := t.TempDir()
	writeExecutable(t, bin, "go", installStub)
	writeExecutable(t, bin, "sleep", sleepStub)
	prek := writeStub(t, "prek", installStub)
	for _, tt := range []struct {
		name string
		args []string
		// fails are the numbers of the calls of prek and go that fail.
		fails      string
		noPrek     bool
		noModules  bool
		exit       int
		want       []string
		calls      string
		notStopped bool
	}{
		{
			name: "downloads that succeed", calls: hooks + modules,
			want: []string{"prek-install: downloaded what the hooks need; attempt 1 of 3\n"},
		},
		{
			name: "a hook and then a module whose download breaks off", fails: "1 4",
			calls: hooks + wait + hooks + modules + wait + hooks + modules,
			want: []string{
				"a download failed; attempt 1 of 3\n", "a download failed; attempt 2 of 3\n",
				"downloaded what the hooks need; attempt 3 of 3\n",
			},
		},
		{
			name: "a download that fails three times", fails: "1 2 3", exit: 2,
			calls: hooks + wait + hooks + wait + hooks,
			want: []string{
				"a download failed; attempt 3 of 3\n",
				"the hooks did not run, as a download failed three times; run the job again\n",
			},
		},
		{
			name: "no prek", noPrek: true, exit: 2, notStopped: true,
			want: []string{
				"bin/prek is not an executable; install it with .github/scripts/fetch-tool.sh prek",
			},
		},
		{
			name: "no go.mod", noModules: true, exit: 2, notStopped: true,
			want: []string{"git lists no go.mod in the repository\n"},
		},
		{
			name: "an argument", args: []string{"--upstream"}, exit: 2, notStopped: true,
			want: []string{"usage: prek-install.sh (it takes no arguments)\n"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			linkScripts(t, root, "prek-install.sh")
			if !tt.noPrek {
				linkFile(t, root, "bin/prek", prek)
			}
			if !tt.noModules {
				writeFiles(t, root, map[string]string{
					"go.mod": "module m\n", "tools/go.mod": "module m/tools\n",
					".github/go.mod":                "module github\n",
					"tools/cmd/x/testdata/y/go.mod": "module y\n",
				})
			}
			gitInit(t, root)
			runGit(t, root, "add", "--all")
			calls := filepath.Join(root, "calls.log")

			result := runLinked(t, root, environ(map[string]string{
				"PATH": pathWith(bin), "STUB_CALLS": calls, "STUB_FAILS": tt.fails,
			}), "prek-install.sh", tt.args...)

			result.check(t, tt.exit, tt.want...)
			got := strings.ReplaceAll(readFile(t, calls), root, "ROOT")
			if got != tt.calls {
				t.Errorf("the script ran\n%s\nwant\n%s", got, tt.calls)
			}
			// What prek and go print, which is all of stdout, cannot issue workflow commands.
			if rest := stoppedBlock.ReplaceAllString(result.stdout, ""); rest != "" {
				t.Errorf("printed with workflow commands not stopped: %q", rest)
			}
			if stopped := stoppedBlock.MatchString(result.stdout); stopped == tt.notStopped {
				t.Errorf("stopped workflow commands: %t, want %t", stopped, !tt.notStopped)
			}
		})
	}
}
