package scripts

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// checkCommitMsg runs check-commit-msg.sh on a file that holds message, after the options.
func checkCommitMsg(t *testing.T, message string, options ...string) scriptResult {
	t.Helper()
	root := t.TempDir()
	linkScripts(t, root, "check-commit-msg.sh")
	writeFiles(t, root, map[string]string{"COMMIT_EDITMSG": message})
	return runLinked(t, root, nil, "check-commit-msg.sh", append(options, "COMMIT_EDITMSG")...)
}

// TestCheckCommitMsgLines checks each rule on one line of a message's body: what the hook
// rejects, and what --committed rejects, which also checks the lines that git removes.
func TestCheckCommitMsgLines(t *testing.T) {
	t.Parallel()
	const (
		at      = ": remove @handles and e-mail addresses; "
		closing = ": remove the closing keyword and move issue links to the pull request " +
			"description"
		issue   = ": an issue reference; move issue links to the pull request description"
		path    = ": a path on your machine; use a path relative to the repository root"
		session = ": remove it; session links stay out of the public history"
	)
	type bodyLine struct {
		text string
		want []string
	}
	lines := []bodyLine{
		{text: "Fix the prefix-30 case and close the PERIOD-1 gap in UTF-8 for high-5 users."},
		{text: "Keep the suffix PER-12 in the name."},
		{text: "Pin golang.org/x/vuln@v1.8.0 and actions/checkout@v5, run go install x@v1.2.3, " +
			"and read the list from proxy.golang.org/golang.org/x/vuln/@v/list."},

		{"Reported by @someone.", []string{`"@someone"` + at}},
		{"@someone reported it.", []string{`"@someone"` + at}},
		{"Ping me@", []string{`"me@"` + at}},
		{"Reported by someone@example.com.", []string{`"someone@example.com"` + at}},
		{"Reported by Jane <jane@example.com>.", []string{`"jane@example.com"` + at}},
		{"Co-authored-by: Jane <jane@example.com>", []string{`"jane@example.com"` + at}},

		{"Follows up on #12.", []string{`"#12"` + issue}},
		{"See #7.", []string{`"#7"` + issue}},
		{"Follows up on GH-73.", []string{`"GH-73"` + issue}},

		{"Fixes #73", []string{`"Fixes #73"` + closing, `"#73"` + issue}},
		{"Fixes GH-73", []string{`"Fixes GH-73"` + closing, `"GH-73"` + issue}},
		{"RESOLVED: per-12", []string{`"RESOLVED: per-12"` + closing}},
		{"Fixed example/repo#3", []string{`"Fixed example/repo#3"` + closing, `"#3"` + issue}},
		{
			"Resolves https://github.com/example/repo/issues/3",
			[]string{`"Resolves https://github.com/example/repo/issues/3"` + closing},
		},

		{
			"Planned in https://claude.ai/code/1.",
			[]string{`"claude.ai/": remove the claude.ai link`},
		},
		{"Claude-Session: https://example.com/session", []string{`"Claude-Session"` + session}},
		{"Claude_Session: 1", []string{`"Claude_Session"` + session}},
		{"Keep the Claude - session id.", []string{`"Claude - session"` + session}},

		{"The log is in /private/tmp/example/run.log.", []string{`"/private/tmp/"` + path}},
		{"The log is in /tmp/claude-example/run.log.", []string{`"/tmp/claude-"` + path}},
		{"Run /Users/someone/bin/tool.", []string{`"/Users/"` + path}},
		{"Run /home/someone/bin/tool.", []string{`"/home/"` + path}},

		// git removes these two from a message that the hook checks, and not from a committed one.
		{"#12 reported it.", []string{`"#12"` + issue}},
		{"# Claude-Session: https://claude.ai/code/session_1", []string{
			`"Claude-Session"` + session, `"claude.ai/": remove the claude.ai link`,
		}},
	}
	for _, verb := range []string{"close", "fix", "resolve", "complete"} {
		stem := strings.TrimSuffix(verb, "e")
		forms := []string{verb, verb + "s", stem + "ed", stem + "ing"}
		if verb == "fix" {
			forms[1] = "fixes"
		}
		for _, form := range forms {
			lines = append(lines, bodyLine{
				"This " + form + " PER-12.", []string{`"` + form + ` PER-12"` + closing},
			})
		}
	}
	var message strings.Builder
	message.WriteString("PER-1: Return an error for an empty user key\n\n")
	for _, line := range lines {
		message.WriteString(line.text + "\n")
	}
	for _, mode := range []string{"hook", "--committed"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			var options []string
			if mode != "hook" {
				options = []string{mode}
			}

			result := checkCommitMsg(t, message.String(), options...)

			problems := 0
			for i, line := range lines {
				want := line.want
				if mode == "hook" && strings.HasPrefix(line.text, "#") {
					want = nil
				}
				problems += len(want)
				prefix := fmt.Sprintf("check-commit-msg: line %d: ", i+3)
				var got []string
				for rejected := range strings.Lines(result.stderr) {
					if text, ok := strings.CutPrefix(rejected, prefix); ok {
						got = append(got, text)
					}
				}
				ok := len(got) == len(want)
				for j := 0; ok && j < len(want); j++ {
					ok = strings.HasPrefix(got[j], want[j])
				}
				if !ok {
					t.Errorf("%q is rejected with %q, want %q", line.text, got, want)
				}
			}
			result.check(t, 1, fmt.Sprintf("check-commit-msg: %d problems in the commit message",
				problems))
		})
	}
}

// TestCheckCommitMsg checks the messages whose result depends on more than one line: the trailer
// block, the only place for an e-mail address, and the lines that git adds and removes.
func TestCheckCommitMsg(t *testing.T) {
	t.Parallel()
	const (
		subject = "PER-1: Return an error for an empty user key\n\n"
		trailer = "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>\n"
		// edited is what git commit --verbose gives its editor for a squash of two commits.
		edited = "# This is the 1st commit message:\n\n" + subject +
			"# This is the commit message #2:\n\nA body.\n\n" + trailer +
			"# Please enter the commit message for your changes.\n" +
			"# Author:    Name <a@example.com>\n" +
			"# ------------------------ >8 ------------------------\n" +
			"+// Fixes GH-73, see /Users/someone/x.go\n"
	)
	for _, tt := range []struct {
		name      string
		message   string
		committed bool
		exit      int
		// want is what stderr must contain; it holds no other rejection.
		want []string
	}{
		{
			name: "every trailer that may hold an e-mail address, in any case",
			message: subject + "A body.\n\n" + trailer +
				"Co-authored-by: X <id+user@users.noreply.github.com> <b@example.com>\n" +
				"SIGNED-OFF-BY: B <b@example.com>\nreviewed-by: C <c@example.com>\n" +
				"Tested-By: D <d@example.com>\nAcked-by: E <e@example.com>\n" +
				"Reported-by: F <f@example.com>\nSuggested-by: G <g@example.com>\n" +
				"Helped-by: H <h@example.com>\n",
		},
		{
			name: "what else a trailer block may not hold", exit: 1,
			message: subject + "A body.\n\nCo-authored-by: A <a@example.com>\n" +
				"Co-authored-by: Octo <@octocat>\nReviewed-by: @someone <b@example.com>\n" +
				"See: C <c@example.com>\nX-Co-authored-by: D <d@example.com>\n",
			want: []string{
				`line 6: "@octocat"`, `line 7: "@someone"`, `line 8: "c@example.com"`,
				`line 9: "d@example.com"`,
			},
		},
		{
			name: "a trailer line before the trailer block", exit: 1,
			message: subject + "Co-authored-by: Jane <jane@example.com>\n\n" + trailer,
			want:    []string{`line 3: "jane@example.com"`},
		},
		{
			name: "a trailer line next to a line with a later colon", exit: 1,
			message: subject + "Co-authored-by: A <a@example.com>\n" +
				"Thanks to the note: it helped.\n",
			want: []string{`line 3: "a@example.com"`},
		},
		{
			name:    "a trailer line next to a committed line that starts with #",
			message: subject + "Co-authored-by: A <a@example.com>\n# A note.\n", committed: true,
			exit: 1, want: []string{`line 3: "a@example.com"`},
		},
		{
			name: "a trailer line as the subject", exit: 1,
			message: "Co-authored-by: Jane <jane@example.com>\n",
			want:    []string{`line 1: "jane@example.com"`},
		},
		{name: "what git adds to a message", message: edited},
		{
			name:    "what git adds to a message, with CRLF line endings",
			message: strings.ReplaceAll(edited, "\n", "\r\n"),
		},
		{
			name: "the same lines in a committed message", message: edited, committed: true,
			exit: 1,
			want: []string{
				`line 5: "#2"`, `line 9: "noreply@anthropic.com"`, `line 11: "a@example.com"`,
				`line 13: "Fixes GH-73"`, `line 13: "GH-73"`, `line 13: "/Users/"`,
			},
		},
		{
			name: "a last line with no newline", message: subject + "See #73", exit: 1,
			want: []string{`line 3: "#73"`},
		},
		{
			name: "only lines that start with #", message: "# Return an error.\n#\n", exit: 2,
			want: []string{"COMMIT_EDITMSG has no message text to check"},
		},
		{
			name:    "only lines that start with #, in a committed message",
			message: "# Return an error.\n#\n", committed: true,
		},
		{
			name: "only whitespace", message: "\n  \n\t\n", exit: 2,
			want: []string{"COMMIT_EDITMSG has no message text to check"},
		},
		{
			name: "an empty message", committed: true, exit: 2,
			want: []string{"COMMIT_EDITMSG has no message text to check"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var options []string
			if tt.committed {
				options = []string{"--committed"}
			}

			result := checkCommitMsg(t, tt.message, options...)

			result.check(t, tt.exit, tt.want...)
			lines := len(tt.want)
			if tt.exit == 1 {
				lines++ // the line that counts the problems
			}
			if strings.Count(result.stderr, "\n") != lines || result.stdout != "" {
				t.Errorf("want %d rejections and nothing on stdout; stdout:\n%s\nstderr:\n%s",
					len(tt.want), result.stdout, result.stderr)
			}
		})
	}
}

// TestCheckCommitMsgDidNotRun checks that the script fails when it gets no message to check.
func TestCheckCommitMsgDidNotRun(t *testing.T) {
	t.Parallel()
	const usage = "usage: check-commit-msg.sh [--committed] <commit message file>"
	for _, tt := range []struct {
		name string
		args []string
		want string
	}{
		{name: "no arguments", want: usage},
		{name: "no file", args: []string{"--committed"}, want: usage},
		{name: "another option", args: []string{"--verbose", "x"}, want: usage},
		{
			name: "a file that does not exist", args: []string{"missing.txt"},
			want: "cannot read the commit message file missing.txt",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			linkScripts(t, root, "check-commit-msg.sh")
			runLinked(t, root, nil, "check-commit-msg.sh", tt.args...).check(t, 2, tt.want)
		})
	}
}

// TestCheckCommitMsgDependabot checks that the commit messages Dependabot writes for the entries
// of .github/dependabot.yml pass, so that the commit message check in CI passes its pull
// requests. Each file in testdata/dependabot holds one message in the format of Dependabot's
// message builder and of its commits on public repositories: the subject with the entry's
// prefix, shortened when it is longer than 72 characters; the Bumps line with links; the Release
// notes, Changelog and Commits links; the updated-dependencies block that GitHub adds; and the
// sign-off. With five updates or more, Dependabot lists them in a table.
func TestCheckCommitMsgDependabot(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("testdata/dependabot/*.txt")
	if err != nil || len(files) == 0 {
		t.Fatalf("found no message in testdata/dependabot (%v)", err)
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			t.Parallel()
			message, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			result := checkCommitMsg(t, string(message), "--committed")
			result.check(t, 0)
		})
	}
}
