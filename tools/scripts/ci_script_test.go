package scripts

import (
	"maps"
	"os"
	"path/filepath"
	"testing"
)

// ciGoStub is a stand-in for go, for the scripts of the CI steps that run it. It records its
// arguments, without -C, in the file STUB_LOG names. For go env GOVERSION it prints STUB_GOVERSION,
// and for go list it prints STUB_LIST. For go build it writes to the -o file, relative to the -C
// directory, a program that records its name, prints STUB_BUILT_OUTPUT and exits with
// STUB_BUILT_EXIT. For go test with -json it prints the line that go test prints for the tests of
// tools/scripts, with STUB_SCRIPTS_SECONDS as the time when that is set; every go test exits with
// STUB_TEST_EXIT.
const ciGoStub = `#!/bin/sh
dir=.
if [ "$1" = -C ]; then dir=$2; shift 2; fi
echo "go $*" >>"$STUB_LOG"
case $1 in
env) echo "$STUB_GOVERSION" ;;
list) printf '%s\n' "$STUB_LIST" ;;
build)
	while [ $# -gt 0 ]; do
		if [ "$1" = -o ]; then out=$2; fi
		shift
	done
	case $out in
	/*) ;;
	*) out=$dir/$out ;;
	esac
	mkdir -p "$(dirname "$out")"
	cat >"$out" <<'PROGRAM'
#!/bin/sh
echo "built $(basename "$0")" >>"$STUB_LOG"
printf '%s\n' "$STUB_BUILT_OUTPUT"
exit "$STUB_BUILT_EXIT"
PROGRAM
	chmod +x "$out"
	;;
test)
	case " $* " in
	*" -json "*)
		if [ -n "$STUB_SCRIPTS_SECONDS" ]; then
			printf '{"Action":"pass","Package":"%s","Elapsed":%s}\n' \
				"github.com/permitio/permit-golang/v2/tools/scripts" "$STUB_SCRIPTS_SECONDS"
		fi
		;;
	esac
	exit "$STUB_TEST_EXIT"
	;;
esac
`

// ciLogStub is a stand-in for a command whose calls the test only records.
const ciLogStub = `#!/bin/sh
echo "$(basename "$0") $*" >>"$STUB_LOG"
`

// ciRun is the result of a script of a CI step that ran in a test repository: the script's result,
// the calls that the stubs recorded, and the repository's root, where the outputs are.
type ciRun struct {
	scriptResult
	calls string
	root  string
}

// runCIScript runs the script name of .github/scripts in a test repository. The repository holds
// the files, which are relative to its root, and a stub of fetch-tool.sh; the directory of the
// stubs holds go, git and the extra stubs, which are named by the keys of stubs. The variables of
// the step are the defaults that the test's vars override: RUNNER_TEMP is runner in the repository,
// and GITHUB_OUTPUT and GITHUB_STEP_SUMMARY are empty files in it.
func runCIScript(t *testing.T, name string, files, stubs, vars map[string]string) ciRun {
	t.Helper()
	root := t.TempDir()
	linkScripts(t, root, name)
	writeExecutable(t, root, ".github/scripts/fetch-tool.sh", ciLogStub)
	writeFiles(t, root, files)
	writeFiles(t, root, map[string]string{"output": "", "summary": ""})
	if err := os.MkdirAll(filepath.Join(root, "runner"), 0o755); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	writeExecutable(t, bin, "go", ciGoStub)
	writeExecutable(t, bin, "git", ciLogStub)
	for stub, content := range stubs {
		writeExecutable(t, bin, stub, content)
	}
	log := filepath.Join(t.TempDir(), "calls.log")
	defaults := map[string]string{
		"PATH": bin + string(os.PathListSeparator) +
			os.Getenv("PATH"), //nolint:forbidigo // the stubs go before the inherited PATH
		"STUB_LOG":             log,
		"RUNNER_TEMP":          filepath.Join(root, "runner"),
		"GITHUB_OUTPUT":        filepath.Join(root, "output"),
		"GITHUB_STEP_SUMMARY":  filepath.Join(root, "summary"),
		"OFFLINE_PROXY":        "http://127.0.0.1:9",
		"STUB_GOVERSION":       "go1.27.2",
		"STUB_LIST":            "",
		"STUB_BUILT_EXIT":      "0",
		"STUB_BUILT_OUTPUT":    "",
		"STUB_TEST_EXIT":       "0",
		"STUB_SCRIPTS_SECONDS": "12.5",
	}
	maps.Copy(defaults, vars)
	var env []string
	for key, value := range defaults {
		env = append(env, key+"="+value)
	}
	result := runScript(t, root, env, filepath.Join(root, ".github", "scripts", name))
	calls, err := os.ReadFile(log)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return ciRun{scriptResult: result, calls: string(calls), root: root}
}
