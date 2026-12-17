package scripts

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// prekStub is a stand-in for prek. It appends its arguments and PREK_NO_FAST_PATH to the file
// STUB_LOG names, prints STUB_FAST or, when PREK_NO_FAST_PATH is set, STUB_UPSTREAM, and exits
// with STUB_FAST_EXIT or STUB_UPSTREAM_EXIT.
const prekStub = `#!/bin/sh
printf '%s|%s\n' "$*" "${PREK_NO_FAST_PATH:-}" >>"$STUB_LOG"
if [ -n "${PREK_NO_FAST_PATH:-}" ]; then
	printf '%s' "$STUB_UPSTREAM"
	exit "$STUB_UPSTREAM_EXIT"
fi
printf '%s' "$STUB_FAST"
exit "$STUB_FAST_EXIT"
`

// stoppedBlock matches what is printed from a line that stops workflow commands to the line that
// resumes them, and captures the token of each.
var stoppedBlock = regexp.MustCompile(
	`(?s)::stop-commands::([0-9a-f]{32})\n.*?::([0-9a-f]{32})::\n`)

// hookLine returns the line prek prints for a hook's result, padded with dots to 79 columns.
func hookLine(name, result string) string {
	return name + strings.Repeat(".", 79-len(name)-len(result)) + result + "\n"
}

func TestPrekCount(t *testing.T) {
	t.Parallel()
	const run = "run --all-files --show-diff-on-failure --color=never --no-progress " +
		"--no-hide-status"
	var (
		yaml    = hookLine("check yaml", "Passed")
		noJSON  = hookLine("check json", "(no files to check)Skipped")
		json    = hookLine("check json", "Passed")
		typos   = hookLine("typos", "Passed")
		skipped = hookLine("typos", "Skipped")
		failed  = hookLine("typos", "Failed")
		shfmt   = hookLine("shfmt", "Passed")
		clean   = "::error::a hook printed this\n" + yaml + noJSON + typos
	)
	upstream := []string{"--upstream"}
	prek := writeStub(t, "prek", prekStub)
	for _, tt := range []struct {
		name string
		args []string
		// fast and upstream are what prek prints without and with PREK_NO_FAST_PATH, and
		// fastExit and upstreamExit its exit codes.
		fast, upstream         string
		fastExit, upstreamExit int
		// expected is EXPECTED_HOOKS, or "" for 3.
		expected string
		noPrek   bool
		exit     int
		want     []string
		// runs are the arguments and PREK_NO_FAST_PATH of each run of prek, or "" for none.
		runs string
	}{
		{
			name: "every hook passed or had no files", fast: clean, runs: run + "|\n",
			want: []string{"3 of 3 hooks passed or had nothing to check (built-in hooks)\n"},
		},
		{
			name: "a hook that SKIP skipped", fast: yaml + noJSON + skipped, exit: 2,
			runs: run + "|\n",
			want: []string{"2 of 3 hooks passed or had nothing to check (built-in hooks); a hook " +
				"was skipped, added or removed: run every hook, or change EXPECTED_HOOKS\n"},
		},
		{
			name: "a hook added", fast: clean + shfmt, exit: 2, runs: run + "|\n",
			want: []string{"4 of 3 hooks passed or had nothing to check"},
		},
		{
			name: "prek did not run the hooks", fast: "error: invalid config\n", fastExit: 2,
			exit: 2, runs: run + "|\n",
			want: []string{"prek exited 2 (built-in hooks), so the hooks did not run"},
		},
		{
			name: "a built-in hook that fails before the upstream run", args: upstream,
			fast: yaml + noJSON + failed, fastExit: 1, exit: 1, runs: run + "|\n",
			want: []string{"a hook failed (built-in hooks); see its output"},
		},
		{
			name: "upstream hooks that match", args: upstream, fast: clean, upstream: clean,
			runs: run + "|\n" + run + "|1\n",
			want: []string{
				"3 of 3 hooks passed or had nothing to check (upstream hooks)\n",
				"the built-in and upstream hooks reported every hook the same way\n",
			},
		},
		{
			name: "an upstream hook that fails", args: upstream, fast: clean,
			upstream: yaml + noJSON + failed, upstreamExit: 1, exit: 1,
			runs: run + "|\n" + run + "|1\n",
			want: []string{"a hook failed (upstream hooks); see its output"},
		},
		{
			name: "an upstream hook that reports differently", args: upstream, fast: clean,
			upstream: yaml + json + typos, exit: 1, runs: run + "|\n" + run + "|1\n",
			want: []string{
				"--- built-in\n+++ upstream\n", "-" + noJSON, "+" + json,
				"the built-in and upstream hooks reported hooks differently",
			},
		},
		{
			name: "EXPECTED_HOOKS zero", fast: clean, expected: "0", exit: 2,
			want: []string{`EXPECTED_HOOKS "0" is not a positive number`},
		},
		{
			name: "no prek", noPrek: true, exit: 2,
			want: []string{
				"bin/prek is not an executable; install it with .github/scripts/fetch-tool.sh prek",
			},
		},
		{
			name: "an unknown argument", args: []string{"--all"}, exit: 2,
			want: []string{"usage: prek-count.sh [--upstream]"},
		},
		{
			name: "two arguments", args: []string{"--upstream", "--upstream"}, exit: 2,
			want: []string{"usage: prek-count.sh [--upstream]"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			linkScripts(t, root, "prek-count.sh")
			if !tt.noPrek {
				linkFile(t, root, "bin/prek", prek)
			}
			if tt.expected == "" {
				tt.expected = "3"
			}
			log := filepath.Join(root, "log")

			result := runLinked(t, root, environ(map[string]string{
				"EXPECTED_HOOKS": tt.expected, "PREK_NO_FAST_PATH": "", "STUB_LOG": log,
				"STUB_FAST": tt.fast, "STUB_FAST_EXIT": strconv.Itoa(tt.fastExit),
				"STUB_UPSTREAM": tt.upstream, "STUB_UPSTREAM_EXIT": strconv.Itoa(tt.upstreamExit),
			}), "prek-count.sh", tt.args...)

			result.check(t, tt.exit, tt.want...)
			if runs := readFile(t, log); runs != tt.runs {
				t.Errorf("prek ran with:\n%s\nwant:\n%s", runs, tt.runs)
			}
			// What prek and diff print, which is all of stdout, cannot issue workflow commands.
			if rest := stoppedBlock.ReplaceAllString(result.stdout, ""); rest != "" {
				t.Errorf("printed with workflow commands not stopped: %q", rest)
			}
			for _, m := range stoppedBlock.FindAllStringSubmatch(result.stdout, -1) {
				if m[1] != m[2] {
					t.Errorf("stop-commands token %s is resumed with %s", m[1], m[2])
				}
			}
		})
	}
}
