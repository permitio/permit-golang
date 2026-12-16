package scripts

import (
	"strings"
	"testing"
)

// commitEnv returns the environment of a git command that commits in root, with a fixed author.
func commitEnv(root string) []string {
	return append(gitEnv(root),
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com")
}

// runGit runs git in root with a fixed author and no user or system configuration, and fails the
// test when git fails. It returns what git printed, without the last newline.
func runGit(t *testing.T, root string, args ...string) string {
	t.Helper()
	result := runScript(t, root, commitEnv(root), "git", args...)
	if result.exit != 0 {
		t.Fatalf("git %s exited %d: %s", strings.Join(args, " "), result.exit, result.stderr)
	}
	return strings.TrimSuffix(result.stdout, "\n")
}

// commit commits an empty change with message in root and returns its SHA.
func commit(t *testing.T, root, message string) string {
	t.Helper()
	runGit(t, root, "commit", "--quiet", "--allow-empty", "--allow-empty-message",
		"--cleanup=verbatim", "-m", message)
	return runGit(t, root, "rev-parse", "HEAD")
}

func TestCommitsCheck(t *testing.T) {
	t.Parallel()
	const reject = "::error title=Commit messages::"
	root := t.TempDir()
	linkScripts(t, root, "commits-check.sh", "check-commit-msg.sh")
	gitInit(t, root)
	base := commit(t, root, "PER-1: Add the scripts\n")
	good := commit(t, root, "PER-2: Return an error for an empty user key\n\n"+
		"The body says why.\n\nCo-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>\n")
	command := commit(t, root, "::warning::Log the key\n\n::error::from a commit message\n")
	closing := commit(t, root, "PER-3: Fix the key\n\nFixes #73\n")
	// git commit -m keeps a line that starts with #.
	hash := commit(t, root, "PER-4: Check the key\n\n#12 is fixed by this\n")
	empty := commit(t, root, "")
	missing := strings.Repeat("0", 40)
	alone := t.TempDir()
	linkScripts(t, alone, "commits-check.sh")

	for _, tt := range []struct {
		name string
		// root holds the scripts, when it is not the repository above.
		root string
		args []string
		exit int
		// stopped is printed with workflow commands stopped, as it has text of a commit.
		stopped []string
		want    string
	}{
		{
			name: "commits whose messages pass", args: []string{base, command},
			stopped: []string{
				"commits-check: " + good[:12] + " PER-2: Return an error for an empty user key\n" +
					"commits-check: " + command[:12] + " ::warning::Log the key\n",
			},
			want: "commits-check: checked 2 commits; every message passed\n",
		},
		{
			name: "two of three commits with issue references", args: []string{good, hash}, exit: 1,
			stopped: []string{
				`check-commit-msg: line 3: "Fixes #73"`, `check-commit-msg: line 3: "#12"`,
			},
			want: reject + "2 of 3 commit messages have text that must not reach the public " +
				"history; see check-commit-msg above\n",
		},
		{
			name: "a commit with an empty message", args: []string{hash, empty}, exit: 2,
			stopped: []string{"has no message text to check"},
			want: "commits-check: check-commit-msg.sh exited 2 on " + empty[:12] +
				", so its message was not checked\n",
		},
		{
			name: "a range with no commits", args: []string{good, good}, exit: 2,
			want: good + ".." + good + " holds no commit, so no message was checked\n",
		},
		{
			name: "a base that is not in the repository", args: []string{missing, good}, exit: 2,
			want: "commit " + missing + " is not in the repository; check it out with " +
				"fetch-depth: 0\n",
		},
		{
			name: "a head that is not in the repository", args: []string{base, missing}, exit: 2,
			want: "commit " + missing + " is not in the repository",
		},
		{
			name: "a base that is not a commit SHA", args: []string{"master", good}, exit: 2,
			want: `want two 40-character commit SHAs, got "master" and "` + good + `"`,
		},
		{
			name: "one argument", args: []string{base}, exit: 2,
			want: "usage: commits-check.sh <base> <head>\n",
		},
		{
			name: "no check-commit-msg.sh", root: alone, args: []string{base, closing}, exit: 2,
			want: ".github/scripts/check-commit-msg.sh is missing or not executable\n",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := root
			if tt.root != "" {
				dir = tt.root
			}

			result := runLinked(t, dir, gitEnv(dir), "commits-check.sh", tt.args...)

			result.check(t, tt.exit, tt.want)
			if tt.stopped == nil {
				return
			}
			stopped, after := splitStopped(t, result.stdout)
			for _, want := range tt.stopped {
				if !strings.Contains(stopped, want) {
					t.Errorf("the stopped part does not contain %q:\n%s", want, stopped)
				}
			}
			if after != "" && !strings.HasPrefix(after, reject) {
				t.Errorf("printed after workflow commands resumed: %q", after)
			}
		})
	}
}
