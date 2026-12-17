package scripts

import (
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/permitio/permit-golang/v2/tools/internal/execfile"
)

// scriptResult is a script's exit code and what it printed.
type scriptResult struct {
	exit           int
	stdout, stderr string
}

// runScript runs the program at path with args in dir, in the test's environment plus env. A
// process that keeps the output open after the program exits is cut off after WaitDelay instead of
// hanging the test; the call then fails the test when the program exited 0.
func runScript(t *testing.T, dir string, env []string, path string, args ...string) scriptResult {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), path, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.WaitDelay = 30 * time.Second
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	result := scriptResult{stdout: stdout.String(), stderr: stderr.String()}
	if exitErr := (*exec.ExitError)(nil); errors.As(err, &exitErr) {
		result.exit = exitErr.ExitCode()
	} else if err != nil {
		t.Fatalf("%s %s: %v", path, strings.Join(args, " "), err)
	}
	return result
}

// check fails the test unless the script exited with exit and printed each of texts, on stdout or
// on stderr.
func (r scriptResult) check(t *testing.T, exit int, texts ...string) {
	t.Helper()
	if r.exit != exit {
		t.Errorf("exit = %d, want %d; stdout:\n%s\nstderr:\n%s", r.exit, exit, r.stdout, r.stderr)
	}
	for _, text := range texts {
		if !strings.Contains(r.stdout, text) && !strings.Contains(r.stderr, text) {
			t.Errorf("the output does not contain %q; stdout:\n%s\nstderr:\n%s", text, r.stdout,
				r.stderr)
		}
	}
}

// runLinked runs the script name of .github/scripts by its link under root, as runScript does.
func runLinked(t *testing.T, root string, env []string, name string, args ...string) scriptResult {
	t.Helper()
	return runScript(t, root, env, filepath.Join(root, ".github", "scripts", name), args...)
}

// environ returns the settings of maps as runScript takes them; a later map replaces the settings
// of an earlier one.
func environ(all ...map[string]string) []string {
	merged := map[string]string{}
	for _, settings := range all {
		maps.Copy(merged, settings)
	}
	var env []string
	for name, value := range merged {
		env = append(env, name+"="+value)
	}
	return env
}

// pathWith returns a PATH that finds the programs in dir before those of the test's own PATH.
func pathWith(dir string) string {
	inherited := os.Getenv("PATH") //nolint:forbidigo // the programs in dir go before it
	return dir + string(os.PathListSeparator) + inherited
}

// onlyTools returns a new directory that holds links to the tools, for the PATH of a script that
// must find no other program.
func onlyTools(t *testing.T, tools ...string) string {
	t.Helper()
	bin := t.TempDir()
	for _, tool := range tools {
		path, err := exec.LookPath(tool)
		if err != nil {
			t.Fatal(err)
		}
		linkFile(t, bin, tool, path)
	}
	return bin
}

// readFile returns the content of the file at path, or "" when there is none.
func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

// repositoryFile returns the path of a file in the repository, given relative to its root.
func repositoryFile(name string) string {
	return filepath.Join("..", "..", filepath.FromSlash(name))
}

// linkScripts links the named scripts of .github/scripts into the same place under root. A script
// finds the repository root from the path it runs by, so run by its link it takes root for the
// repository root. Unlike a copy, a link is not a new executable: some systems, such as macOS,
// check each new executable the first time it runs, one at a time, which makes the tests that run
// in parallel wait for each other. Stubs that many subtests run are linked from one file per test
// for the same reason.
func linkScripts(t *testing.T, root string, names ...string) {
	t.Helper()
	for _, name := range names {
		source, err := filepath.Abs(repositoryFile(".github/scripts/" + name))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(source); err != nil {
			t.Fatal(err)
		}
		linkFile(t, root, ".github/scripts/"+name, source)
	}
}

// writeStub writes content to an executable file named name in a new directory, which the tests'
// repositories link to, and returns its path.
func writeStub(t *testing.T, name, content string) string {
	t.Helper()
	dir := t.TempDir()
	writeExecutable(t, dir, name, content)
	return filepath.Join(dir, name)
}

// linkFile links name, a path relative to root, to target, and makes the directory it is in.
func linkFile(t *testing.T, root, name, target string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

// writeExecutable writes content to an executable file at name, a path relative to root.
func writeExecutable(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := execfile.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

// writeFiles writes each file in files, a map from a path relative to root to its content.
func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// gitEnv returns environment variables that keep git from reading the configuration of the
// machine that runs the test, from finding a repository above root, and from running maintenance
// or gc, which a commit starts in a background process that outlives it.
func gitEnv(root string) []string {
	return []string{
		"GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=maintenance.auto", "GIT_CONFIG_VALUE_0=false",
		"GIT_CONFIG_KEY_1=gc.auto", "GIT_CONFIG_VALUE_1=0",
		"GIT_CEILING_DIRECTORIES=" + filepath.Dir(root),
	}
}

// TestScriptsFindTheirRootByLink checks that no script of .github/scripts resolves links when it
// finds its own directory: the tests run each script through a link from a temporary root, as
// linkScripts says, so a script that resolved the link would act on the repository itself.
func TestScriptsFindTheirRootByLink(t *testing.T) {
	t.Parallel()
	scripts, err := filepath.Glob(repositoryFile(".github/scripts/*.sh"))
	if err != nil || len(scripts) == 0 {
		t.Fatalf("found no script in .github/scripts (%v)", err)
	}
	source := regexp.MustCompile(`.*BASH_SOURCE.*`)
	resolver := regexp.MustCompile(`pwd -P|cd -P|realpath|readlink`)
	for _, script := range scripts {
		for _, line := range source.FindAllString(readFile(t, script), -1) {
			if resolver.MatchString(line) {
				t.Errorf("%s resolves the link that the tests run it by: %s", filepath.Base(script),
					line)
			}
		}
	}
}

// gitInit makes root a git repository that tracks every file in it.
func gitInit(t *testing.T, root string) {
	t.Helper()
	for _, args := range [][]string{{"init", "--quiet"}, {"add", "--all"}} {
		result := runScript(t, root, gitEnv(root), "git", args...)
		if result.exit != 0 {
			t.Fatalf("git %s exited %d: %s", strings.Join(args, " "), result.exit,
				result.stderr)
		}
	}
}
