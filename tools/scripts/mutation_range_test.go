package scripts

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// rangeGhStub is a gh that answers gh api from the files in $FAKE_GH: commits for the commits of
// pull request 7 of o/r, and the one named by a commit for its check runs with the name mutants.
// It fails when the file does not exist, and logs each call to $FAKE_GH/calls.
const rangeGhStub = `#!/usr/bin/env bash
set -euo pipefail
echo "$*" >>"$FAKE_GH/calls"
case "$*" in
"api --paginate repos/o/r/pulls/7/commits?per_page=100") file=commits ;;
"api repos/o/r/commits/"*"/check-runs?check_name=mutants&filter=latest&per_page=100")
	file=${2#repos/o/r/commits/}
	file=${file%%/*} ;;
*) file=unexpected ;;
esac
cat "$FAKE_GH/$file"
`

// rangeGitStub is a git that runs $REAL_GIT, except that with FAKE_GIT=is-ancestor-fails git
// merge-base --is-ancestor exits 128, and with FAKE_GIT=merge-base-junk git merge-base prints
// something that is not a commit SHA.
const rangeGitStub = `#!/usr/bin/env bash
case "${FAKE_GIT:-} $*" in
"is-ancestor-fails "*" merge-base --is-ancestor "*) exit 128 ;;
"merge-base-junk "*" merge-base "*) echo "::warning::not a commit"; exit 0 ;;
esac
exec "$REAL_GIT" "$@"
`

// checkRuns returns the check runs response of a commit with one check run named name that
// concluded conclusion, created by the GitHub App app.
func checkRuns(name, conclusion, app string) string {
	return fmt.Sprintf(`{"check_runs": [{"name": %q, "conclusion": %q, "app": {"slug": %q}}]}`,
		name, conclusion, app)
}

// commitsJSON returns the pull request commits response for shas, oldest first, with each commit
// on a page of its own, as gh api --paginate prints them.
func commitsJSON(shas ...string) string {
	var pages strings.Builder
	for _, sha := range shas {
		fmt.Fprintf(&pages, "[{\"sha\": %q, \"commit\": {\"message\": \"x\"}}]\n", sha)
	}
	return pages.String()
}

func TestMutationRange(t *testing.T) {
	t.Parallel()
	// The history: base, then master moves on; the pull request adds c1, c2 and c3 (head) on base;
	// dropped is on another branch from base, as a force push leaves a commit.
	root := t.TempDir()
	linkScripts(t, root, "mutation-range.sh")
	gitInit(t, root)
	base := commit(t, root, "base\n")
	runGit(t, root, "branch", "pr")
	master := commit(t, root, "master moves on\n")
	runGit(t, root, "checkout", "--quiet", "-b", "old", base)
	dropped := commit(t, root, "a commit a force push dropped\n")
	runGit(t, root, "checkout", "--quiet", "pr")
	c1, c2, c3 := commit(t, root, "c1\n"), commit(t, root, "c2\n"), commit(t, root, "c3\n")
	missing := strings.Repeat("a", 40)
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	writeExecutable(t, bin, "gh", rangeGhStub)
	writeExecutable(t, bin, "git", rangeGitStub)

	success, none := checkRuns("mutants", "success", "github-actions"), `{"check_runs": []}`
	listed := "api --paginate repos/o/r/pulls/7/commits?per_page=100\n"
	runsOf := func(commit string) string {
		return "api repos/o/r/commits/" + commit + "/check-runs?check_name=mutants&filter=latest&" +
			"per_page=100\n"
	}
	for _, tt := range []struct {
		name string
		// args are the script's arguments, and o/r 7 master c3 mutants when there are none.
		args []string
		// files are the answers of gh.
		files map[string]string
		vars  map[string]string
		// start is the commit that the script prints, and empty when it fails.
		start string
		want  []string
		// calls are the calls of gh, when they are not empty.
		calls string
	}{
		{
			name: "the newest commit whose check succeeded", start: c2,
			files: map[string]string{
				"commits": commitsJSON(c1, c2, c3), c1: success, c2: success, c3: none,
			},
			want: []string{"mutation-range: starting at " + c2[:12] + ", the newest commit of " +
				"pull request 7 whose mutants check succeeded\n"},
			calls: listed + runsOf(c3) + runsOf(c2),
		},
		{
			name: "no successful check of this name and of GitHub Actions: the merge base",
			files: map[string]string{
				"commits": commitsJSON(c1, c2, c3),
				c1:        checkRuns("mutants", "cancelled", "github-actions"),
				c2:        checkRuns("mutants", "success", "some-other-app"),
				c3:        checkRuns("mutants-all", "success", "github-actions"),
			},
			start: base,
			want: []string{"mutation-range: starting at the merge base " + base[:12] + ": no " +
				"commit of pull request 7 in the history of head has a successful mutants check\n"},
		},
		{
			name: "commits that head or the repository does not have are skipped", start: c1,
			files: map[string]string{
				"commits": commitsJSON(c1, dropped, missing), c1: success, dropped: success,
				missing: success,
			},
			want: []string{
				"mutation-range: skipping " + dropped[:12] + ": its mutants check succeeded, but " +
					"head does not contain it\n",
				"mutation-range: skipping " + missing[:12] + ": its mutants check succeeded, but " +
					"the repository does not have it\n",
			},
		},
		{
			name:  "a pull request with no commits listed, without GITHUB_OUTPUT",
			files: map[string]string{"commits": "[]"}, start: base,
			vars: map[string]string{"GITHUB_OUTPUT": ""},
		},
		{
			name: "gh fails",
			want: []string{"mutation-range: listing the commits of pull request 7 with gh api " +
				"failed"},
		},
		{
			name:  "gh fails on the check runs",
			files: map[string]string{"commits": commitsJSON(c1)},
			want: []string{"mutation-range: reading the check runs of " + c1 + " with gh api " +
				"failed"},
		},
		{
			name:  "gh lists commits that are not JSON",
			files: map[string]string{"commits": "<html>rate limited</html>"},
			want: []string{
				"mutation-range: gh api did not list the commits of pull request 7 as JSON",
			},
		},
		{
			name:  "gh lists something that is not a commit SHA",
			files: map[string]string{"commits": commitsJSON("::error::injected")},
			want: []string{`mutation-range: gh api listed "::error::injected", which is not a ` +
				"commit SHA"},
		},
		{
			name:  "check runs that are not JSON",
			files: map[string]string{"commits": commitsJSON(c1), c1: `{"message": "x"}`},
			want: []string{"mutation-range: gh api did not list the check runs of " + c1 +
				" as JSON"},
		},
		{
			name:  "git merge-base --is-ancestor fails",
			files: map[string]string{"commits": commitsJSON(c1), c1: success},
			vars:  map[string]string{"FAKE_GIT": "is-ancestor-fails"},
			want: []string{"mutation-range: git merge-base --is-ancestor " + c1 + " " + c3 +
				" failed"},
		},
		{
			name:  "git merge-base prints something that is not a commit SHA",
			files: map[string]string{"commits": "[]"},
			vars:  map[string]string{"FAKE_GIT": "merge-base-junk"},
			want: []string{`mutation-range: the start commit "::warning::not a commit" is not a ` +
				"40-character commit SHA"},
		},
		{
			name:  "a GITHUB_OUTPUT that cannot be written",
			files: map[string]string{"commits": "[]"},
			vars:  map[string]string{"GITHUB_OUTPUT": root},
			want:  []string{"mutation-range: writing the start commit to GITHUB_OUTPUT (" + root},
		},
		{
			name: "jq is not installed",
			vars: map[string]string{"PATH": onlyTools(t, "bash", "od", "tr")},
			want: []string{"mutation-range: jq is not installed"},
		},
		{
			name: "four arguments", args: []string{"o/r", "7", base, c3},
			want: []string{"mutation-range: usage: mutation-range.sh <owner/repo> <pull request> " +
				"<base> <head> <check name>"},
		},
		{
			name: "a repository that is not owner/repo", args: []string{"o", "7", base, c3, "x"},
			want: []string{`mutation-range: "o" is not owner/repo`},
		},
		{
			name: "a pull request that is not a number", args: []string{"o/r", "7a", base, c3, "x"},
			want: []string{`mutation-range: "7a" is not a pull request number`},
		},
		{
			name: "a base that is not a SHA", args: []string{"o/r", "7", "master", c3, "x"},
			want: []string{`mutation-range: want two 40-character commit SHAs, got "master" and "`},
		},
		{
			name: "a check name that is not a job id", args: []string{"o/r", "7", base, c3, "a/b"},
			want: []string{`mutation-range: check name "a/b" is not a job id`},
		},
		{
			name: "a head the repository does not have",
			args: []string{"o/r", "7", base, missing, "x"},
			want: []string{"mutation-range: commit " + missing + " is not in the repository; " +
				"check it out with fetch-depth: 0"},
		},
		{
			name: "a base the repository does not have",
			args: []string{"o/r", "7", missing, c3, "x"},
			want: []string{"mutation-range: commit " + missing + " is not in the repository"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			answers, args := t.TempDir(), tt.args
			writeFiles(t, answers, tt.files)
			if args == nil {
				args = []string{"o/r", "7", master, c3, "mutants"}
			}
			output := filepath.Join(t.TempDir(), "output")

			result := runLinked(t, root, append(gitEnv(root), environ(map[string]string{
				"FAKE_GH": answers, "REAL_GIT": realGit, "PATH": pathWith(bin),
				"GITHUB_OUTPUT": output,
			}, tt.vars)...), "mutation-range.sh", args...)

			wantExit, wantStdout, wantOutput := 2, "", ""
			if tt.start != "" {
				wantExit, wantStdout, wantOutput = 0, tt.start+"\n", "start="+tt.start+"\n"
			}
			if _, set := tt.vars["GITHUB_OUTPUT"]; set {
				wantOutput = ""
			}
			result.check(t, wantExit)
			if result.stdout != wantStdout {
				t.Errorf("stdout = %q, want %q", result.stdout, wantStdout)
			}
			if got := readFile(t, output); got != wantOutput {
				t.Errorf("GITHUB_OUTPUT holds %q, want %q", got, wantOutput)
			}
			// What the script reports, and what gh and git print, cannot issue a workflow command.
			stopped, after := splitStopped(t, result.stderr)
			for _, want := range tt.want {
				if !strings.Contains(stopped, want) || after != "" {
					t.Errorf("stderr does not contain %q while commands are stopped:\n%s", want,
						result.stderr)
				}
			}
			if got := readFile(
				t,
				filepath.Join(answers, "calls"),
			); tt.calls != "" &&
				got != tt.calls {
				t.Errorf("gh ran with:\n%s\nwant:\n%s", got, tt.calls)
			}
		})
	}
}
