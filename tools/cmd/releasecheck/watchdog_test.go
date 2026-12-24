package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/mod/semver"
)

// The commits that the tags of the fixtures name.
var (
	v2Commit     = strings.Repeat("4", 40)
	v1Commit     = strings.Repeat("5", 40)
	masterCommit = strings.Repeat("6", 40)
	legacyCommit = strings.Repeat("7", 40)
	movedCommit  = strings.Repeat("8", 40)
)

// tagOf is a tag at the commit, as the GitHub API lists it.
func tagOf(name, commit string) string {
	return fmt.Sprintf(`{"name": %q, "commit": {"sha": %q, "url": "https://example.com"}}`, name,
		commit)
}

// pageOf is a page of a list that the GitHub API returns as an array.
func pageOf(items ...string) string {
	return "[" + strings.Join(items, ",\n") + "]\n"
}

// fixtureRun is a run of ci.yml in its latest attempt, as the GitHub API lists it.
type fixtureRun struct {
	id                                        int
	commit, branch, event, status, conclusion string
}

func (r fixtureRun) json() string {
	return fmt.Sprintf(`{"id": %d, "run_attempt": 1, "head_sha": %q, "head_branch": %q, `+
		`"event": %q, "status": %q, "conclusion": %q}`, r.id, r.commit, r.branch, r.event,
		r.status, r.conclusion)
}

// ciRun is a run of ci.yml for a push of the commit to the branch.
func ciRun(id int, commit, branch, status, conclusion string) string {
	return fixtureRun{id, commit, branch, "push", status, conclusion}.json()
}

// releaseOf is a GitHub release of the tag, as the API lists it.
func releaseOf(tagName string, draft bool) string {
	return fmt.Sprintf(`{"tag_name": %q, "draft": %t, "prerelease": false}`, tagName, draft)
}

// watchdogFiles are the inputs of a repository whose every tag was published by the rules:
// v2.0.0 and v1.3.0 with a release and CI of a push to master, v2.0.0 on a commit that master has
// moved on from; v1.10.0 with a release and CI of a push to release/v1; v1.2.8 and v0.0.1 that
// accepted-tags.txt accepts; and 1.2.1, which is no version. The tags come in two pages.
func watchdogFiles() map[string]string {
	return map[string]string{
		"tags.json": pageOf(tagOf("v2.0.0", v2Commit), tagOf("v1.10.0", v1Commit),
			tagOf("1.2.1", legacyCommit)) +
			pageOf(tagOf("v1.3.0", masterCommit), tagOf("v1.2.8", legacyCommit),
				tagOf("v0.0.1", legacyCommit)),
		"releases.json": pageOf(releaseOf("v2.0.0", false), releaseOf("v1.10.0", false),
			releaseOf("v1.3.0", false), releaseOf("v1.2.8", false)),
		"master.txt": otherSHA + "\n" + v2Commit + "\n" + masterCommit + "\n",
		"ci-runs.json": runsOf() + "\n" + runsOf(ciRun(31, masterCommit, "master", "completed",
			"success")) + "\n" + runsOf(ciRun(42, v1Commit, "release/v1", "completed", "success"),
			ciRun(41, v1Commit, "release/v1", "completed", "failure")) + "\n" +
			runsOf(ciRun(21, v2Commit, "master", "completed", "success")),
		acceptedTagsFile: "# Accepted tags.\n\nv1.2.8 " + legacyCommit + " before the release " +
			"rules\nv0.0.1 " + legacyCommit + " before the release rules\n",
	}
}

// runWatchdogCase writes the inputs with changes, a map from a file to its content, where an
// empty content removes the file, and runs watchdog, which must write wantReport to -report.
func runWatchdogCase(t *testing.T, changes map[string]string, wantReport string) (int, string) {
	t.Helper()
	dir, reportFile := t.TempDir(), filepath.Join(t.TempDir(), "report.json")
	exit, stdout := runWatchdogIn(t, dir, changes, reportFile)
	got, err := os.ReadFile(reportFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != wantReport+"\n" {
		t.Errorf("-report holds %s\nwant %s", got, wantReport)
	}
	return exit, stdout
}

// runWatchdogIn is runWatchdogCase with the directory of the inputs and the file of -report.
func runWatchdogIn(
	t *testing.T, dir string, changes map[string]string, reportFile string,
) (int, string) {
	t.Helper()
	files := watchdogFiles()
	maps.Copy(files, changes)
	for name, content := range files {
		if content == "" {
			delete(files, name)
		}
	}
	writeTree(t, dir, files)
	return runCheck("watchdog", "-root", dir,
		"-tags", filepath.Join(dir, "tags.json"),
		"-releases", filepath.Join(dir, "releases.json"),
		"-master", filepath.Join(dir, "master.txt"),
		"-ci-runs", filepath.Join(dir, "ci-runs.json"),
		"-report", reportFile)
}

// TestWatchdogReport checks that a result that cannot be written fails the run, also when every
// tag passed, and that watchdog needs no -report.
func TestWatchdogReport(t *testing.T) {
	exit, stdout := runWatchdogIn(t, t.TempDir(), nil, filepath.Join(t.TempDir(), "none", "file"))
	if exit != exitDidNotRun || !strings.HasSuffix(stdout, "no such file or directory\n"+
		"releasecheck: DID NOT RUN\n") {
		t.Errorf("watchdog exited %d and printed\n%s", exit, stdout)
	}
	if exit, stdout := runWatchdogIn(t, t.TempDir(), nil, ""); exit != exitPassed {
		t.Errorf("without -report, watchdog exited %d and printed\n%s", exit, stdout)
	}
}

// seeReleases is the end of every failure.
const seeReleases = "see Releases in CONTRIBUTING.md for what to do"

func TestWatchdog(t *testing.T) {
	files := watchdogFiles()
	tests := []struct {
		name string
		// files replace the inputs of watchdogFiles; an empty content removes the file.
		files map[string]string
		// out is the whole output when the watchdog passes, and fails are its failures.
		out   string
		fails []string
	}{
		{
			name: "every tag published by the rules",
			out: "releasecheck: ok: v1.3.0 at " + masterCommit + ": its release is published, " +
				"and CI succeeded for a push of it to master, in run 31\n" +
				"releasecheck: ok: v1.10.0 at " + v1Commit + ": its release is published, and " +
				"CI succeeded for a push of it to release/v1, in run 42\n" +
				"releasecheck: ok: v2.0.0 at " + v2Commit + ": its release is published, and CI " +
				"succeeded for a push of it to master, in run 21\n" +
				"releasecheck: not checked: 1.2.1, which is not a semantic version such as " +
				"v2.1.0, so no version of the module\n" +
				"releasecheck: ok: .github/accepted-tags.txt accepts 2 of the tags, each at the " +
				"commit it names\nreleasecheck: PASS\n",
		},
		{
			name: "no tag", files: map[string]string{"tags.json": pageOf()},
			out: "releasecheck: ok: .github/accepted-tags.txt accepts 0 of the tags, each at " +
				"the commit it names\nreleasecheck: PASS\n",
		},
		{
			name: "tags without a release, on master and not",
			files: map[string]string{"tags.json": files["tags.json"] +
				pageOf(tagOf("v3.0.0", v2Commit), tagOf("v2.1.0", releaseSHA),
					tagOf("v2.0.1", v2Commit), tagOf("v0.0.20", v2Commit))},
			fails: []string{
				"v0.0.20 at " + v2Commit + " is neither a v1 nor a v2 version, and " +
					".github/accepted-tags.txt does not accept it: no workflow of this " +
					"repository checks it; " + seeReleases,
				"v2.0.1 at " + v2Commit + " has no published GitHub release: a v2 version is " +
					"published with one, once CI succeeded for a push of its commit to master; " +
					seeReleases,
				"v2.1.0 at " + releaseSHA + " has no published GitHub release: a v2 version is " +
					"published with one, once CI succeeded for a push of its commit to master; " +
					seeReleases,
				"v2.1.0 at " + releaseSHA + " is not on master: a v2 version is published from " +
					"a commit of master; " + seeReleases,
				"v2.1.0 at " + releaseSHA + " has no successful run of ci.yml for a push of " +
					"that commit to master, and it has no such run: a v2 version is published " +
					"only once CI succeeded on its commit; " + seeReleases,
				"v3.0.0 at " + v2Commit + " is neither a v1 nor a v2 version, and " +
					".github/accepted-tags.txt does not accept it: no workflow of this " +
					"repository checks it; " + seeReleases,
			},
		},
		{
			name: "draft releases",
			files: map[string]string{
				"releases.json": pageOf(releaseOf("v2.0.0", true), releaseOf("v1.10.0", true),
					releaseOf("v1.3.0", false)),
			},
			fails: []string{
				"v1.10.0 at " + v1Commit + " has no published GitHub release: a v1 version is " +
					"published with one, once CI succeeded for a push of its commit to " +
					"release/v1; " + seeReleases,
				"v2.0.0 at " + v2Commit + " has no published GitHub release: a v2 version is " +
					"published with one, once CI succeeded for a push of its commit to master; " +
					seeReleases,
			},
		},
		{
			name:  "a v2 release of a commit that is not on master, whose CI passed",
			files: map[string]string{"master.txt": otherSHA + "\n" + masterCommit + "\n"},
			fails: []string{
				"v2.0.0 at " + v2Commit + " is not on master: a v2 version is published from a " +
					"commit of master; " + seeReleases,
			},
		},
		{
			name: "a v2 release whose CI did not succeed for a push to master",
			files: map[string]string{
				"ci-runs.json": files["ci-runs.json"][:strings.LastIndex(
					files["ci-runs.json"], `{"total_count"`)] +
					runsOf(ciRun(21, v2Commit, "master", "completed", "failure"),
						ciRun(22, v2Commit, "release/v1", "completed", "success"),
						ciRun(23, v2Commit, "master", "in_progress", ""),
						fixtureRun{
							24, v2Commit, "master", "workflow_dispatch", "completed", "success",
						}.json()),
			},
			fails: []string{
				"v2.0.0 at " + v2Commit + " has no successful run of ci.yml for a push of that " +
					"commit to master, and its runs are run 21 on master, completed failure; " +
					"run 22 on release/v1, completed success; run 23 on master, in_progress: a " +
					"v2 version is published only once CI succeeded on its commit; " + seeReleases,
			},
		},
		{
			// CI of v1.3.0 ran on release/v1, and that of v1.10.0 in each other wrong way.
			name: "v1 tags whose CI did not succeed for a push to their branch",
			files: map[string]string{
				"ci-runs.json": runsOf(ciRun(31, masterCommit, "release/v1", "completed",
					"success"), ciRun(41, v1Commit, "release/v1", "completed", "failure")) +
					runsOf(ciRun(42, v1Commit, "master", "completed", "success"),
						ciRun(43, v1Commit, "release/v1", "in_progress", "success"),
						fixtureRun{
							44, v1Commit, "release/v1", "pull_request", "completed", "success",
						}.json(), ciRun(21, v2Commit, "master", "completed", "success")),
				"tags.json":     files["tags.json"] + pageOf(tagOf("v1.10.1", releaseSHA)),
				"releases.json": files["releases.json"] + pageOf(releaseOf("v1.10.1", false)),
			},
			fails: []string{
				"v1.3.0 at " + masterCommit + " has no successful run of ci.yml for a push of " +
					"that commit to master, and its runs are run 31 on release/v1, completed " +
					"success: a v1 version is published only once CI succeeded on its commit; " +
					seeReleases,
				"v1.10.0 at " + v1Commit + " has no successful run of ci.yml for a push of " +
					"that commit to release/v1, and its runs are run 41 on release/v1, " +
					"completed failure; run 42 on master, completed success; run 43 on " +
					"release/v1, in_progress success: a v1 version is published only once CI " +
					"succeeded on its commit; " + seeReleases,
				"v1.10.1 at " + releaseSHA + " has no successful run of ci.yml for a push of " +
					"that commit to release/v1, and it has no such run: a v1 version is " +
					"published only once CI succeeded on its commit; " + seeReleases,
			},
		},
		{
			name: "an accepted tag that moved",
			files: map[string]string{
				"tags.json": pageOf(tagOf("v1.2.8", movedCommit), tagOf("v0.0.1", legacyCommit)),
			},
			fails: []string{
				"v1.2.8 names " + movedCommit + ", but .github/accepted-tags.txt accepts it at " +
					legacyCommit + ": a published version never moves; " + seeReleases,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Each tag that failed, once, in the order of the failures.
			names := []string{}
			for _, failure := range tt.fails {
				name, _, _ := strings.Cut(failure, " ")
				if !slices.Contains(names, name) {
					names = append(names, name)
				}
			}
			wantReport := `{"result":"0","tags":0,"lines":[]}`
			if len(names) > 0 {
				wantReport = fmt.Sprintf(`{"result":"1","tags":%d,"lines":["%s"]}`, len(names),
					strings.Join(names, `","`))
			}

			exit, stdout := runWatchdogCase(t, tt.files, wantReport)

			if len(tt.fails) == 0 {
				if exit != exitPassed || stdout != tt.out {
					t.Errorf("watchdog exited %d and printed\n%s\nwant %d and\n%s", exit, stdout,
						exitPassed, tt.out)
				}
				return
			}
			assertResult(t, exit, exitFailed, stdout)
			assertFailures(t, stdout, tt.fails...)
			for _, name := range names {
				if strings.Contains(stdout, "ok: "+name+" at ") {
					t.Errorf("the output also says that %s is ok:\n%s", name, stdout)
				}
			}
		})
	}
}

func TestWatchdogDidNotRun(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{
			name:  "a page of tags that is not a list",
			files: map[string]string{"tags.json": `{"message": "Not Found"}`},
			want:  "tags.json: json: cannot unmarshal object into Go value of type []main.tag\n",
		},
		{
			name:  "no page of tags",
			files: map[string]string{"tags.json": "\n"},
			want:  "tags.json is empty: it is not a list of the repository's tags\n",
		},
		{
			name: "a tag without a commit",
			files: map[string]string{
				"tags.json": pageOf(`{"name": "v2.0.0", "commit": {"sha": "4444"}}`),
			},
			want: "tags.json lists a tag without a name or a full commit hash: it is not a " +
				"list of the repository's tags\n",
		},
		{
			name:  "a tag without a name",
			files: map[string]string{"tags.json": pageOf(tagOf("", v2Commit))},
			want: "tags.json lists a tag without a name or a full commit hash: it is not a " +
				"list of the repository's tags\n",
		},
		{
			name:  "no tags file",
			files: map[string]string{"tags.json": ""},
			want:  "tags.json: no such file or directory\n",
		},
		{
			name: "CI runs that are not a list",
			files: map[string]string{
				"ci-runs.json": runsOf() + `{"message": "Not Found"}`,
			},
			want: "ci-runs.json has no workflow_runs: it is not a list of workflow runs\n",
		},
		{
			name:  "no commits of master",
			files: map[string]string{"master.txt": ""},
			want:  "master.txt: no such file or directory\n",
		},
		{
			name:  "commits of master that are no list",
			files: map[string]string{"master.txt": "fatal: bad revision\n"},
			want:  "master.txt: \"fatal: bad revision\" is not a full commit hash\n",
		},
		{
			name:  "releases that are not JSON",
			files: map[string]string{"releases.json": "Not Found"},
			want:  "releases.json: invalid character 'N' looking for beginning of value\n",
		},
		{
			name:  "a release without a tag",
			files: map[string]string{"releases.json": pageOf(`{"tag_name": "", "draft": false}`)},
			want: "releases.json lists a release without a tag_name: it is not a list of " +
				"releases\n",
		},
		{
			name:  "no CI runs",
			files: map[string]string{"ci-runs.json": ""},
			want:  "ci-runs.json: no such file or directory\n",
		},
		{
			name:  "no accepted tags",
			files: map[string]string{acceptedTagsFile: ""},
			want:  "accepted-tags.txt: no such file or directory\n",
		},
		{
			name:  "an accepted tag without a reason",
			files: map[string]string{acceptedTagsFile: "v1.2.8 " + legacyCommit + "\n"},
			want: "accepted-tags.txt: \"v1.2.8 " + legacyCommit + "\" is not <tag> <commit> " +
				"<reason>, with a full commit hash\n",
		},
		{
			name:  "an accepted tag with a short commit",
			files: map[string]string{acceptedTagsFile: "v1.2.8 7777777 before the rules\n"},
			want:  "\"v1.2.8 7777777 before the rules\" is not <tag> <commit> <reason>",
		},
		{
			name: "a tag accepted twice",
			files: map[string]string{acceptedTagsFile: "v1.2.8 " + legacyCommit + " a\n" +
				"v1.2.8 " + movedCommit + " b\n"},
			want: "accepted-tags.txt accepts v1.2.8 twice\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			exit, stdout := runWatchdogCase(t, tt.files, `{"result":"2","reason":"releasecheck `+
				`could not read or check the tags, the releases or the runs","tags":0,"lines":[]}`)

			assertResult(t, exit, exitDidNotRun, stdout, tt.want)
			if strings.Contains(stdout, "ok: ") || strings.Contains(stdout, "FAIL: ") {
				t.Errorf("a run that did not run reports checks:\n%s", stdout)
			}
		})
	}
}

// TestRepositoryAcceptedTags checks that this repository's list of accepted tags is one that
// watchdog reads, and that each tag on it is a semantic version, which watchdog checks.
func TestRepositoryAcceptedTags(t *testing.T) {
	accepted, err := readAcceptedTags(filepath.Join("..", "..", "..",
		filepath.FromSlash(acceptedTagsFile)))
	if err != nil {
		t.Fatal(err)
	}
	if len(accepted) == 0 {
		t.Errorf("%s accepts no tag", acceptedTagsFile)
	}
	for name := range accepted {
		if !semver.IsValid(name) {
			t.Errorf("%s accepts %s, which is not a semantic version, so watchdog never checks "+
				"it", acceptedTagsFile, name)
		}
	}
}
