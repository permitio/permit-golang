package scripts

import (
	"crypto/rand"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// gitleaksStub is a stand-in for gitleaks. For version it prints STUB_VERSION. For a scan it
// appends its working directory, the number of files in it, its arguments, the GITLEAKS_
// variables of its environment and the size of the file that --gitleaks-ignore-path names to the
// file STUB_LOG names, and copies the file --config names to STUB_CONFIG. Then it writes
// STUB_REPORT to the --report-path, unless it is none, prints STUB_STDERR to stderr and exits
// with STUB_EXIT.
const gitleaksStub = `#!/bin/sh
if [ "$1" = version ]; then
	echo "$STUB_VERSION"
	exit 0
fi
{
	echo "pwd $PWD"
	echo "files $(ls -A | wc -l | tr -d ' ')"
	for arg in "$@"; do echo "arg $arg"; done
	env | grep '^GITLEAKS_' | sed 's/^/env /'
} >>"$STUB_LOG"
prev=
for arg in "$@"; do
	case $prev in
	--config) cp "$arg" "$STUB_CONFIG" ;;
	--gitleaks-ignore-path) echo "ignore-size $(wc -c <"$arg" | tr -d ' ')" >>"$STUB_LOG" ;;
	--report-path) report=$arg ;;
	esac
	prev=$arg
done
[ "$STUB_REPORT" = none ] || printf '%s' "$STUB_REPORT" >"$report"
printf '%s' "$STUB_STDERR" >&2
exit "$STUB_EXIT"
`

// gitleaksOutput matches the output of gitleaks-range.sh: it stops workflow commands first and
// resumes them with the same token. It captures the token, what is printed while the commands are
// stopped, the token that resumes them and what follows.
var gitleaksOutput = regexp.MustCompile(
	`(?s)^::stop-commands::([0-9a-f]{32})\n(.*)::([0-9a-f]{32})::\n(.*)$`)

// splitStopped checks that stdout stops workflow commands first and resumes them once with the
// same token, and returns what it printed while they were stopped and what it printed after.
func splitStopped(t *testing.T, stdout string) (stopped, after string) {
	t.Helper()
	m := gitleaksOutput.FindStringSubmatch(stdout)
	if m == nil || m[1] != m[3] || strings.Count(stdout, m[1]) != 2 {
		t.Fatalf("stdout does not stop workflow commands first and resume them once with the "+
			"same token:\n%s", stdout)
	}
	return m[2], m[4]
}

// commitFiles writes files in root, commits every change with message, and returns the commit's
// SHA.
func commitFiles(t *testing.T, root string, files map[string]string, message string) string {
	t.Helper()
	writeFiles(t, root, files)
	runGit(t, root, "add", "--all")
	runGit(t, root, "commit", "--quiet", "--allow-empty", "-m", message)
	return runGit(t, root, "rev-parse", "HEAD")
}

// newGitleaksRepository makes a git repository laid out like this one, with the script, lock as
// tools/binaries.lock, and bin/gitleaks linked to gitleaks. Its first commit holds every file but
// bin/; it returns the repository's root and that commit.
func newGitleaksRepository(t *testing.T, script, lock, gitleaks string) (root, first string) {
	t.Helper()
	root = t.TempDir()
	linkScripts(t, root, script)
	linkFile(t, root, "bin/gitleaks", gitleaks)
	runGit(t, root, "init", "--quiet")
	return root, commitFiles(t, root, map[string]string{
		"tools/binaries.lock": lock, ".gitignore": "/bin/\n",
	}, "First")
}

// gitleaksBinary returns the absolute path of bin/gitleaks, which .github/scripts/fetch-tool.sh
// gitleaks installs, and fails the test when it is missing.
func gitleaksBinary(t *testing.T) string {
	t.Helper()
	path, err := filepath.Abs(repositoryFile("bin/gitleaks"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("this test runs the gitleaks that tools/binaries.lock pins; install it with "+
			".github/scripts/fetch-tool.sh gitleaks: %v", err)
	}
	return path
}

// tomlLines returns the lines of a TOML file that are not blank or comments.
func tomlLines(data string) []string {
	var lines []string
	for line := range strings.Lines(data) {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			lines = append(lines, line)
		}
	}
	return lines
}

// gitleaksHistory is a repository with the gitleaks stub and the commits base, middle and tip
// after its first one. The tags v1.0.0, vnext and v1.1.0 are on base, middle and tip.
type gitleaksHistory struct {
	root, first, base, tip string
}

func newGitleaksHistory(t *testing.T) gitleaksHistory {
	t.Helper()
	var h gitleaksHistory
	h.root, h.first = newGitleaksRepository(t, "gitleaks-range.sh",
		"[gitleaks]\nversion = 1.2.3\n", writeStub(t, "gitleaks", gitleaksStub))
	h.base = commitFiles(t, h.root, nil, "Base")
	runGit(t, h.root, "tag", "v1.0.0")
	commitFiles(t, h.root, nil, "Middle")
	runGit(t, h.root, "tag", "vnext")
	h.tip = commitFiles(t, h.root, nil, "Tip")
	runGit(t, h.root, "tag", "v1.1.0")
	return h
}

// run runs gitleaks-range.sh in root with the settings for the stub, and checks that it leaves
// nothing in TMPDIR. It returns the result and what the stub logged, in which WORK is the
// script's temporary directory and GITDIR the git directory of the history.
func (h gitleaksHistory) run(
	t *testing.T, root string, settings map[string]string, args ...string,
) (scriptResult, string) {
	t.Helper()
	// tmp is a resolved path, so that the paths the stub logs are the ones the script gives it.
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	log, config := filepath.Join(t.TempDir(), "log"), filepath.Join(t.TempDir(), "config.toml")
	defaults := map[string]string{
		"TMPDIR": tmp, "STUB_LOG": log, "STUB_CONFIG": config, "STUB_VERSION": "1.2.3",
		"STUB_REPORT": "[]", "STUB_STDERR": "", "STUB_EXIT": "0",
		"GITLEAKS_CONFIG": config, "GITLEAKS_CONFIG_TOML": `title = "from the environment"`,
	}

	result := runLinked(t, root, append(gitEnv(root), environ(defaults, settings)...),
		"gitleaks-range.sh", args...)

	left, err := os.ReadDir(tmp)
	if err != nil || len(left) != 0 {
		t.Errorf("the script left %v in TMPDIR (%v), want nothing", left, err)
	}
	call := readFile(t, log)
	if call == "" {
		return result, ""
	}
	committed := tomlLines(readFile(t, repositoryFile(".gitleaks.toml")))
	if got := tomlLines(readFile(t, config)); !slices.Equal(got, committed) {
		t.Errorf("gitleaks got the configuration:\n%s\nwant the lines of .gitleaks.toml, "+
			"without comments:\n%s", strings.Join(got, "\n"), strings.Join(committed, "\n"))
	}
	gitDir, err := filepath.EvalSymlinks(filepath.Join(h.root, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	pwd, _, _ := strings.Cut(strings.TrimPrefix(call, "pwd "), "\n")
	if work := filepath.Dir(pwd); filepath.Dir(work) == tmp {
		call = strings.ReplaceAll(call, work, "WORK")
	}
	return result, strings.ReplaceAll(call, gitDir, "GITDIR")
}

// TestGitleaksRange checks how gitleaks-range.sh runs gitleaks, and what it makes of its exit
// code, its log and its report.
func TestGitleaksRange(t *testing.T) {
	t.Parallel()
	const (
		passed   = "SCANNED, findings: 0\ngitleaks-range: PASS\n"
		lastTag  = "gitleaks-range: v1.0.0 is the newest tag that matches v[0-9]* before HEAD\n"
		noReport = "gitleaks-range: gitleaks wrote no report, or one that is not a JSON list of " +
			"findings\ngitleaks-range: DID NOT RUN\n"
		logged = "gitleaks-range: gitleaks logged an error, so it may not have scanned every " +
			"commit\ngitleaks-range: DID NOT RUN\n"
		renames = "\x1b[90m11:32PM\x1b[0m \x1b[33mWRN\x1b[0m \x1b[1minexact rename detection was " +
			"skipped due to too many files.\x1b[0m\n"
		badObject = "\x1b[90m11:32PM\x1b[0m \x1b[31mERR\x1b[0m \x1b[1m[git] fatal: bad object " +
			"HEAD\x1b[0m\n"
		twoFindings = `[{"File":"a.go","StartLine":3,"RuleID":"permit-api-key",` +
			`"Description":"Permit API key","Commit":"0123456789abcdef0123456789abcdef01234567"},` +
			`{"File":"b.txt","StartLine":1,"RuleID":"generic-api-key",` +
			`"Description":"Generic API Key"}]`
	)
	h := newGitleaksHistory(t)
	for _, tt := range []struct {
		name string
		// args are v1.0.0 and HEAD when there are none. Each case scans base..tip.
		args []string
		// code, log and report are the exit code of gitleaks, or "" for 0, what it logs, and its
		// report, or "" for one without findings.
		code, log, report string
		exit              int
		// stopped is what the script prints while workflow commands are stopped, after the log,
		// and after what it prints then. SCANNED and BASE..TIP stand for the range.
		stopped, after string
	}{
		{
			name: "commits without a secret, and a warning in the log", log: renames,
			args: []string{"--if-empty", "notice", "v1.0.0", "HEAD"}, stopped: passed,
		},
		{
			// vnext matches v* but not v[0-9]*, and v1.1.0 is the head's own tag.
			name: "--since-last-tag", stopped: lastTag + passed,
			args: []string{"--if-empty", "error", "--since-last-tag", "HEAD"},
		},
		{
			name: "two findings", code: "10", report: twoFindings, exit: 1,
			stopped: "a.go:3: permit-api-key (Permit API key), commit 0123456789ab\n" +
				"b.txt:1: generic-api-key (Generic API Key), commit \n" +
				"SCANNED, findings: 2\ngitleaks-range: FAIL\n",
			after: "::error title=Secret scan::gitleaks found secrets in the commits BASE..TIP " +
				"(findings: 2); see the job log. Revoke each one, remove it from the branch's " +
				"history, and use fake keys that start with permit_key_FAKE in tests and docs.\n",
		},
		{
			name: "a fatal error", code: "1", log: "11:32PM FTL unable to load the config\n",
			report: "none", exit: 2,
			stopped: "gitleaks-range: gitleaks exited 1\ngitleaks-range: DID NOT RUN\n",
		},
		{name: "a git error in the log", log: badObject, exit: 2, stopped: logged},
		{
			name: "a fatal line in the log and exit 0", log: "11:32PM FTL failed\n", exit: 2,
			stopped: logged,
		},
		{name: "no report", report: "none", exit: 2, stopped: noReport},
		{name: "an empty report", report: "\n", exit: 2, stopped: noReport},
		{name: "a report that is an object", report: "{}", exit: 2, stopped: noReport},
		{name: "a report that lists numbers", report: "[1]", exit: 2, stopped: noReport},
		{name: "a report with two lists", report: "[] []", exit: 2, stopped: noReport},
		{
			name: "exit 0 with findings", report: twoFindings, exit: 2,
			stopped: "gitleaks-range: gitleaks exited 0, but its report lists findings: 2\n" +
				"gitleaks-range: DID NOT RUN\n",
		},
		{
			name: "the finding exit code without findings", code: "10", exit: 2,
			stopped: "gitleaks-range: gitleaks exited 10, its code for a finding, but its " +
				"report lists none\ngitleaks-range: DID NOT RUN\n",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			settings := map[string]string{"STUB_STDERR": tt.log}
			if tt.code != "" {
				settings["STUB_EXIT"] = tt.code
			}
			if tt.report != "" {
				settings["STUB_REPORT"] = tt.report
			}
			args := tt.args
			if args == nil {
				args = []string{"v1.0.0", "HEAD"}
			}

			got, call := h.run(t, h.root, settings, args...)

			got.check(t, tt.exit)
			short := h.base[:12] + ".." + h.tip[:12]
			want := strings.ReplaceAll(tt.stopped, "SCANNED",
				"gitleaks-range: "+short+": gitleaks 1.2.3; commits scanned: 2")
			// The tag is printed before gitleaks runs, and the rest after its log.
			if rest, found := strings.CutPrefix(want, lastTag); found {
				want = lastTag + tt.log + rest
			} else {
				want = tt.log + want
			}
			stopped, after := splitStopped(t, got.stdout)
			if stopped != want {
				t.Errorf("printed with workflow commands stopped:\n%s\nwant:\n%s", stopped, want)
			}
			if want := strings.ReplaceAll(tt.after, "BASE..TIP", short); after != want {
				t.Errorf("printed after workflow commands resumed:\n%s\nwant:\n%s", after, want)
			}
			wantCall := "pwd WORK/empty\nfiles 0\n" +
				"arg git\narg --no-banner\narg --redact\narg --exit-code\narg 10\n" +
				"arg --config\narg WORK/config.toml\n" +
				"arg --gitleaks-ignore-path\narg WORK/ignore\narg --ignore-gitleaks-allow\n" +
				"arg --report-format\narg json\narg --report-path\narg WORK/report.json\n" +
				"arg --log-opts=--text --diff-merges=first-parent " + h.base + ".." + h.tip +
				"\narg GITDIR\nignore-size 0\n"
			if call != wantCall {
				t.Errorf("gitleaks ran with:\n%s\nwant:\n%s", call, wantCall)
			}
		})
	}
}

// TestGitleaksRangeDidNotRun checks the runs that end before gitleaks, with exit 2 unless the
// range may be empty.
func TestGitleaksRangeDidNotRun(t *testing.T) {
	t.Parallel()
	const usage = "usage: gitleaks-range.sh [--if-empty error|notice] {<base> | " +
		"--since-last-tag} <head>"
	h := newGitleaksHistory(t)
	zeros := strings.Repeat("0", 40)
	empty := h.tip[:12] + ".." + h.base[:12]
	zeroSHA := `"` + zeros + `" is the zero SHA, which a push sends for a branch it creates or ` +
		"deletes, so there is no range of commits to scan"
	// The lock and bin/gitleaks are read before the repository, which these two don't need.
	noGitleaks, noVersion := t.TempDir(), t.TempDir()
	linkScripts(t, noGitleaks, "gitleaks-range.sh")
	writeFiles(t, noGitleaks, map[string]string{"tools/binaries.lock": "[gitleaks]\nversion=1.2.3"})
	linkScripts(t, noVersion, "gitleaks-range.sh")
	writeFiles(t, noVersion, map[string]string{"tools/binaries.lock": "[prek]\nversion = 0.5.5\n"})
	shallow := filepath.Join(t.TempDir(), "clone")
	runGit(t, h.root, "clone", "--quiet", "--depth", "1", "file://"+h.root, shallow)
	linkFile(t, shallow, "bin/gitleaks", filepath.Join(h.root, "bin", "gitleaks"))

	for _, tt := range []struct {
		name string
		// root holds the script, when it is not the history.
		root     string
		settings map[string]string
		args     []string
		want     string
	}{
		{name: "one argument", args: []string{h.base}, want: usage},
		{name: "three arguments", args: []string{h.first, h.base, h.tip}, want: usage},
		{name: "--if-empty without a value", args: []string{"--if-empty"}, want: usage},
		{name: "--since-last-tag without a head", args: []string{"--since-last-tag"}, want: usage},
		{
			name: "--since-last-tag with a base", args: []string{"--since-last-tag", h.base, h.tip},
			want: usage,
		},
		{
			name: "--if-empty pass", args: []string{"--if-empty", "pass", h.base, h.tip},
			want: `--if-empty takes error or notice, not "pass"`,
		},
		{
			name:     "without jq",
			settings: map[string]string{"PATH": onlyTools(t, "bash", "od", "tr")},
			want:     "jq is not installed, so the gitleaks report cannot be read",
		},
		{
			name: "a lock without gitleaks", root: noVersion,
			want: "tools/binaries.lock has no version for gitleaks",
		},
		{
			name: "no bin/gitleaks", root: noGitleaks,
			want: "bin/gitleaks is missing; install it with .github/scripts/fetch-tool.sh gitleaks",
		},
		{
			name: "another gitleaks version", settings: map[string]string{"STUB_VERSION": "1.2.2"},
			want: `bin/gitleaks reports version "1.2.2", want 1.2.3 from tools/binaries.lock; ` +
				"install it with .github/scripts/fetch-tool.sh gitleaks",
		},
		{
			name: "a shallow clone", root: shallow,
			want: "the repository is a shallow clone, which may lack the commits of the range; " +
				"clone the full history (fetch-depth: 0)",
		},
		{
			name: "the zero SHA as the base, as a push that creates a branch sends",
			args: []string{zeros, h.tip}, want: zeroSHA,
		},
		{name: "the zero SHA as the head", args: []string{h.base, zeros}, want: zeroSHA},
		{
			name: "an option as the base", args: []string{"--all", h.tip},
			want: `the base "--all" is not a commit in the repository; clone the full history ` +
				"(fetch-depth: 0)",
		},
		{
			name: "a tree as the head", args: []string{h.base, "HEAD^{tree}"},
			want: `the head "HEAD^{tree}" is not a commit in the repository; clone the full ` +
				"history (fetch-depth: 0)",
		},
		{
			name: "--since-last-tag without a tag before the head",
			args: []string{"--since-last-tag", h.base},
			want: `no tag that matches v[0-9]* comes before the head "` + h.base + `", so there ` +
				"is no release to scan from; fetch the tags, as a clone of the full history does " +
				"(fetch-depth: 0)",
		},
		{
			name: "a range without commits", args: []string{h.tip, h.base},
			want: empty + " holds no commit, so there is nothing to scan",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root, args := h.root, tt.args
			if tt.root != "" {
				root = tt.root
			}
			if args == nil {
				args = []string{"HEAD", "HEAD"}
			}

			got, call := h.run(t, root, tt.settings, args...)

			got.check(t, 2)
			want := "gitleaks-range: " + tt.want + "\ngitleaks-range: DID NOT RUN\n"
			if stopped, after := splitStopped(t, got.stdout); stopped != want || after != "" {
				t.Errorf("printed:\n%s\nwant:\n%s", got.stdout, want)
			}
			if call != "" {
				t.Errorf("gitleaks ran, want no run:\n%s", call)
			}
		})
	}

	t.Run("a range without commits and --if-empty notice", func(t *testing.T) {
		t.Parallel()

		got, call := h.run(t, h.root, nil, "--if-empty", "notice", h.tip, h.base)

		got.check(t, 0)
		stopped, after := splitStopped(t, got.stdout)
		if want := "gitleaks-range: " + empty + " holds no commit; nothing to scan\n" +
			"gitleaks-range: PASS\n"; stopped != want || call != "" {
			t.Errorf("printed:\n%s\nwant:\n%s\nand no run of gitleaks:\n%s", stopped, want, call)
		}
		if want := "::notice title=Secret scan::" + empty + " holds no commit, so no commit was " +
			"scanned for secrets\n"; after != want {
			t.Errorf("printed %q after workflow commands resumed, want %q", after, want)
		}
	})
}

// TestGitleaksRangeScans runs gitleaks-range.sh with the gitleaks that tools/binaries.lock pins,
// in a linked worktree, on commits that hold Permit API keys and everything that could keep
// gitleaks from reporting them. Nothing in the commits, the environment or the user's git
// configuration may hide a key, and the output must not hold one.
func TestGitleaksRangeScans(t *testing.T) {
	t.Parallel()
	gitleaks := gitleaksBinary(t)
	main, first := newGitleaksRepository(t, "gitleaks-range.sh",
		readFile(t, repositoryFile("tools/binaries.lock")), gitleaks)
	root := filepath.Join(t.TempDir(), "worktree")
	runGit(t, main, "worktree", "add", "--quiet", "-b", "keys", root)
	linkFile(t, root, "bin/gitleaks", gitleaks)
	// key is built when the test runs, so that no key is in this file.
	key := "permit_key_" + rand.Text() + rand.Text()
	line := "const k = \"" + key + "\""
	const allowAll = "[extend]\nuseDefault = true\n\n[[allowlists]]\n" +
		"description = \"every path\"\npaths = ['''.*''']\n"

	commitFiles(t, root, map[string]string{
		".gitleaks.toml": allowAll, ".gitattributes": "* binary\n",
	}, "Allow every path, and mark every file binary")
	added := commitFiles(t, root, map[string]string{
		"removed.go": line + "\n", "allowed.go": line + " // gitleaks:allow\n",
		// git log prints only that a file with a NUL byte differs, unless it is given --text.
		"binary": "\x00\n" + line + "\n",
	}, "Add keys")
	runGit(t, root, "checkout", "--quiet", "-b", "side")
	commitFiles(t, root, map[string]string{"removed.go": "package a\n"}, "Remove a key")
	runGit(t, root, "checkout", "--quiet", "keys")
	commitFiles(t, root, map[string]string{"other.go": "package b\n"}, "Add another file")
	runGit(t, root, "merge", "--quiet", "--no-commit", "side")
	merged := commitFiles(t, root, map[string]string{"merged.go": line + "\n"}, "Merge side")
	findings := map[string]string{
		"removed.go:1": added, "allowed.go:1": added, "binary:2": added, "merged.go:1": merged,
	}
	var ignored strings.Builder
	for place, commit := range findings {
		file, number, _ := strings.Cut(place, ":")
		ignored.WriteString(commit + ":" + file + ":permit-api-key:" + number + "\n")
	}
	commitFiles(t, root, map[string]string{".gitleaksignore": ignored.String()}, "Ignore the keys")
	clean := commitFiles(t, root, map[string]string{
		"fake.go": "const k = \"permit_key_FAKE" + rand.Text() + "\"\n",
	}, "Add a fake key")

	home := t.TempDir()
	writeFiles(t, home, map[string]string{
		"allow.toml": allowAll, "gitconfig": "[format]\n\tpretty = oneline\n",
	})
	env := append(gitEnv(root), "GITLEAKS_CONFIG="+home+"/allow.toml",
		"GITLEAKS_CONFIG_TOML="+allowAll, "GIT_CONFIG_GLOBAL="+home+"/gitconfig")

	got := runLinked(t, root, env, "gitleaks-range.sh", first, clean+"^")

	got.check(t, 1, "; commits scanned: 6, findings: 4\ngitleaks-range: FAIL\n")
	stopped, _ := splitStopped(t, got.stdout)
	for _, place := range slices.Sorted(maps.Keys(findings)) {
		want := fmt.Sprintf("%s: permit-api-key (Permit API key), commit %s\n", place,
			findings[place][:12])
		if !strings.Contains(stopped, want) {
			t.Errorf("stdout does not report %q:\n%s", want, got.stdout)
		}
	}
	if strings.Contains(got.stdout+got.stderr, key) {
		t.Errorf("the output holds the key:\n%s%s", got.stdout, got.stderr)
	}

	runLinked(t, root, env, "gitleaks-range.sh", clean+"^", clean).
		check(t, 0, "; commits scanned: 1, findings: 0\ngitleaks-range: PASS\n")
}
