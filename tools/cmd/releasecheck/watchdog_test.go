package main

import (
	"fmt"
	"maps"
	"path/filepath"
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

// The repository of the fixtures, the workflow that signs the attestations of its v2 releases,
// and the SHA-256 of the module zips that tag-watchdog.yml downloaded.
const (
	testRepo      = "octo/repo"
	releaseSigner = "https://github.com/octo/repo/.github/workflows/release.yml@refs/heads/master"
	zipSum        = "9999999999999999999999999999999999999999999999999999999999999999"
	sbomSum       = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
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

// fixtureRun is a run of a workflow in its latest attempt, as the GitHub API lists it.
type fixtureRun struct {
	id                                               int
	title, commit, branch, event, status, conclusion string
}

func (r fixtureRun) json() string {
	return fmt.Sprintf(`{"id": %d, "run_attempt": 1, "display_title": %q, "head_sha": %q, `+
		`"head_branch": %q, "event": %q, "status": %q, "conclusion": %q}`, r.id, r.title,
		r.commit, r.branch, r.event, r.status, r.conclusion)
}

// with returns the run with a change, as JSON.
func (r fixtureRun) with(change func(*fixtureRun)) string {
	change(&r)
	return r.json()
}

// releaseRun is a run of release.yml from master, whose run-name is release <tag>.
func releaseRun(id int, title, commit, status, conclusion string) string {
	return fixtureRun{id, title, commit, "master", "workflow_dispatch", status, conclusion}.json()
}

// ciRun is a run of ci.yml for a push of the commit to the branch.
func ciRun(id int, commit, branch, status, conclusion string) string {
	return fixtureRun{id, "a change", commit, branch, "push", status, conclusion}.json()
}

// releaseOf is a GitHub release of the tag, as the API lists it.
func releaseOf(tagName string, draft bool) string {
	return fmt.Sprintf(`{"tag_name": %q, "draft": %t, "prerelease": false}`, tagName, draft)
}

// provenance is an attestation of a module zip: its predicate type; the workflow that signed
// it, by its URI; the ref and the commit it was built from; and the name and SHA-256 of the
// zip among its subjects, with the SBOM.
type provenance struct {
	predicateType, signer, ref, commit, zip, sum string
}

// v2Provenance is the attestation that release.yml, run from master, makes of the module zip of
// v2.0.0.
var v2Provenance = provenance{
	provenanceType, releaseSigner, releaseRef, v2Commit, "permit-golang-v2.0.0.zip", zipSum,
}

// json is the attestation as gh attestation verify --format json prints it.
func (p provenance) json() string {
	return fmt.Sprintf(`{"attestation": {"bundle": {"mediaType": `+
		`"application/vnd.dev.sigstore.bundle.v0.3+json"}}, "verificationResult": {"mediaType": `+
		`"application/vnd.dev.sigstore.verificationresult+json;version=0.1", "signature": `+
		`{"certificate": {"certificateIssuer": "CN=sigstore-intermediate,O=sigstore.dev", `+
		`"subjectAlternativeName": %q, "issuer": "https://token.actions.githubusercontent.com", `+
		`"buildSignerURI": %q, "sourceRepositoryRef": %q, "sourceRepositoryDigest": %q, `+
		`"buildTrigger": "workflow_dispatch"}}, "statement": {"_type": `+
		`"https://in-toto.io/Statement/v1", "predicateType": %q, "subject": [{"name": %q, `+
		`"digest": {"sha256": %q}}, {"name": %q, "digest": {"sha256": %q}}], "predicate": `+
		`{}}}}`, p.signer, p.signer, p.ref, p.commit, p.predicateType, p.zip, p.sum,
		strings.TrimSuffix(p.zip, ".zip")+".cdx.json", sbomSum)
}

// zipOf is what tag-watchdog.yml found for the module zip of the tag's release: its SHA-256,
// zipSum, and the attestations that gh attestation verify verified.
func zipOf(tagName string, attestations ...provenance) string {
	var verified []string
	for _, a := range attestations {
		verified = append(verified, a.json())
	}
	return fmt.Sprintf(`{"tag": %q, "sha256": %q, "error": "", "verified": [%s]}`, tagName, zipSum,
		strings.Join(verified, ",\n"))
}

// v2ZipError is the module zip of the release of v2.0.0, which tag-watchdog.yml could not
// download or verify, with why.
func v2ZipError(err string) string {
	return fmt.Sprintf(`{"tag": "v2.0.0", "sha256": %q, "error": %q, "verified": null}`, zipSum,
		err)
}

// watchdogFiles are the inputs of a repository whose every tag was published by the rules:
// v2.0.0 by release.yml, which attested its module zip; v1.3.0 with a release and CI of a push to
// master; v1.10.0 with a release and CI of a push to release/v1; v1.2.8 and v0.0.1 that
// accepted-tags.txt accepts; and 1.2.1, which is no version. The tags and the release runs come
// in two pages each.
func watchdogFiles() map[string]string {
	return map[string]string{
		"tags.json": pageOf(tagOf("v2.0.0", v2Commit), tagOf("v1.10.0", v1Commit),
			tagOf("1.2.1", legacyCommit)) +
			pageOf(tagOf("v1.3.0", masterCommit), tagOf("v1.2.8", legacyCommit),
				tagOf("v0.0.1", legacyCommit)),
		"release-runs.json": runsOf(releaseRun(12, "release v2.0.0", v2Commit, "completed",
			"success")) + "\n" + runsOf(releaseRun(11, "release v2.0.0-rc.1", otherSHA,
			"completed", "failure")),
		"releases.json": pageOf(releaseOf("v2.0.0", false), releaseOf("v1.10.0", false),
			releaseOf("v1.3.0", false), releaseOf("v1.2.8", false)),
		"ci-runs.json": runsOf() + "\n" + runsOf(ciRun(31, masterCommit, "master", "completed",
			"success")) + "\n" + runsOf(ciRun(42, v1Commit, "release/v1", "completed", "success"),
			ciRun(41, v1Commit, "release/v1", "completed", "failure")),
		"attestations.json": pageOf(zipOf("v2.0.0", v2Provenance)),
		acceptedTagsFile: "# Accepted tags.\n\nv1.2.8 " + legacyCommit + " before the release " +
			"rules\nv0.0.1 " + legacyCommit + " before the release rules\n",
	}
}

// runWatchdogCase writes the inputs with changes, a map from a file to its content, where an
// empty content removes the file, and runs watchdog.
func runWatchdogCase(t *testing.T, changes map[string]string) (int, string) {
	t.Helper()
	dir := t.TempDir()
	files := watchdogFiles()
	maps.Copy(files, changes)
	for name, content := range files {
		if content == "" {
			delete(files, name)
		}
	}
	writeTree(t, dir, files)
	return runCheck("watchdog", "-root", dir, "-repo", testRepo,
		"-tags", filepath.Join(dir, "tags.json"),
		"-release-runs", filepath.Join(dir, "release-runs.json"),
		"-releases", filepath.Join(dir, "releases.json"),
		"-ci-runs", filepath.Join(dir, "ci-runs.json"),
		"-attestations", filepath.Join(dir, "attestations.json"))
}

// The ends of the failures of a v2 tag without a run of release.yml, and of any failure that a
// maintainer handles.
const (
	createdOutside = "a v2 version is published from the draft that release.yml makes, so the " +
		"tag was created without it; " + seeReleases
	seeReleases = "see Releases in CONTRIBUTING.md for what to do"
)

func TestWatchdog(t *testing.T) {
	files := watchdogFiles()
	// withRuns returns runs of release.yml, and no attestation of the module zip of v2.0.0.
	withRuns := func(runs ...string) map[string]string {
		return map[string]string{
			"release-runs.json": runsOf(runs...),
			"attestations.json": pageOf(v2ZipError("Error: no attestations found\n")),
		}
	}
	const unattested = "the module zip permit-golang-v2.0.0.zip of its release did not verify: " +
		"Error: no attestations found"
	// v2Run is a run of release.yml for v2.0.0 that has not finished.
	v2Run := fixtureRun{
		title: "release v2.0.0", commit: v2Commit, branch: "master", event: "workflow_dispatch",
		status: "in_progress",
	}
	// outputOf is the output for the tags of the fixture, with the line of v2.0.0.
	outputOf := func(v2 string) string {
		return "releasecheck: ok: v1.3.0 at " + masterCommit + ": its release is published, and " +
			"CI succeeded for a push of it to master, in run 31\n" +
			"releasecheck: ok: v1.10.0 at " + v1Commit + ": its release is published, and CI " +
			"succeeded for a push of it to release/v1, in run 42\n" +
			"releasecheck: " + v2 + "\n" +
			"releasecheck: not checked: 1.2.1, which is not a semantic version such as v2.1.0, " +
			"so no version of the module\n" +
			"releasecheck: ok: .github/accepted-tags.txt accepts 2 of the tags, each at the " +
			"commit it names\nreleasecheck: PASS\n"
	}
	attested := outputOf("ok: v2.0.0 at " + v2Commit + ": the module zip of its published " +
		"release is attested by release.yml from master for that commit")
	// provenanceWith is v2Provenance with a change.
	provenanceWith := func(change func(*provenance)) provenance {
		p := v2Provenance
		change(&p)
		return p
	}
	workflows := "https://github.com/octo/repo/.github/workflows/"
	fork := "https://github.com/fork/repo/.github/workflows/release.yml@refs/heads/master"
	notOurs := []provenance{
		provenanceWith(func(p *provenance) { p.predicateType = "https://spdx.dev/Document/v2.3" }),
		provenanceWith(func(p *provenance) { p.signer = workflows + "ci.yml@refs/heads/master" }),
		provenanceWith(func(p *provenance) { p.signer = workflows + "release.yml@refs/heads/fix" }),
		provenanceWith(func(p *provenance) { p.signer = fork }),
		provenanceWith(func(p *provenance) { p.ref = "refs/heads/fix" }),
		provenanceWith(func(p *provenance) { p.commit = otherSHA }),
		provenanceWith(func(p *provenance) { p.zip = "permit-golang-v2.0.0-rc.1.zip" }),
		provenanceWith(func(p *provenance) { p.sum = sbomSum }),
	}
	tests := []struct {
		name string
		// files replace the inputs of watchdogFiles; an empty content removes the file.
		files map[string]string
		// out is the whole output when the watchdog passes, and fails are its failures.
		out   string
		fails []string
	}{
		{name: "every tag published by the rules", out: attested},
		{
			name: "an attestation of release.yml after another, and no run of it",
			files: map[string]string{
				"attestations.json": pageOf(zipOf("v2.0.0", notOurs[5],
					v2Provenance)),
				"release-runs.json": runsOf(),
			},
			out: attested,
		},
		{
			name: "a release run that has not attested the zip yet, after one that failed",
			files: withRuns(releaseRun(12, "release v2.0.0", v2Commit, "in_progress", ""),
				releaseRun(11, "release v2.0.0", v2Commit, "completed", "failure")),
			out: outputOf("pending: v2.0.0 at " + v2Commit + ": " + unattested + ", and its " +
				"release run 12 of release.yml has not finished; the next run of the watchdog " +
				"checks it"),
		},
		{
			name: "no tag", files: map[string]string{"tags.json": pageOf()},
			out: "releasecheck: ok: .github/accepted-tags.txt accepts 0 of the tags, each at " +
				"the commit it names\nreleasecheck: PASS\n",
		},
		{
			name: "only release runs that cannot have drafted the release",
			files: withRuns(
				v2Run.with(func(r *fixtureRun) { r.id, r.commit = 12, otherSHA }),
				v2Run.with(func(r *fixtureRun) { r.id, r.branch = 13, "fix" }),
				v2Run.with(func(r *fixtureRun) { r.id, r.event = 14, "push" }),
				v2Run.with(func(r *fixtureRun) { r.id, r.status = 15, "waiting" }),
				v2Run.with(func(r *fixtureRun) { r.id, r.status = 16, "queued" }),
				v2Run.with(func(r *fixtureRun) { r.id, r.title = 17, "dry release v2.0.0" }),
				releaseRun(18, "release v2.0.0", otherSHA, "completed", "success")),
			fails: []string{
				"v2.0.0 at " + v2Commit + ": " + unattested + ", and release.yml has no run " +
					"named \"release v2.0.0\" from master for that commit, only run 12 for " +
					otherSHA + " on master by workflow_dispatch, in_progress; run 13 for " +
					v2Commit + " on fix by workflow_dispatch, in_progress; run 14 for " +
					v2Commit + " on master by push, in_progress; run 15 for " + v2Commit +
					" on master by workflow_dispatch, waiting; run 16 for " + v2Commit +
					" on master by workflow_dispatch, queued; run 18 for " + otherSHA +
					" on master by workflow_dispatch, completed success: " + createdOutside,
			},
		},
		{
			name:  "a release run that failed",
			files: withRuns(releaseRun(12, "release v2.0.0", v2Commit, "completed", "failure")),
			fails: []string{
				"v2.0.0 at " + v2Commit + ": " + unattested + "; the release run 12 for that " +
					"commit concluded failure: re-run its failed jobs and publish the draft, or " +
					"see Releases in CONTRIBUTING.md",
			},
		},
		{
			name: "release runs that failed and were cancelled",
			files: withRuns(releaseRun(14, "release v2.0.0", v2Commit, "completed", "cancelled"),
				releaseRun(12, "release v2.0.0", v2Commit, "completed", "failure")),
			fails: []string{
				"v2.0.0 at " + v2Commit + ": " + unattested + "; the release run 14 for that " +
					"commit concluded cancelled; run 12 for that commit concluded failure: " +
					"re-run the failed jobs of one of them and publish the draft, or see " +
					"Releases in CONTRIBUTING.md",
			},
		},
		{
			name: "a release run that succeeded without an attestation",
			files: withRuns(releaseRun(13, "release v2.0.0", v2Commit, "completed", "failure"),
				releaseRun(12, "release v2.0.0", v2Commit, "completed", "success")),
			fails: []string{
				"v2.0.0 at " + v2Commit + ": " + unattested + ", although its release run 12 " +
					"of release.yml succeeded: its draft is not published, or the release or " +
					"its attestation changed after the run; " + seeReleases,
			},
		},
		{
			name: "tags that no workflow published",
			files: map[string]string{"tags.json": files["tags.json"] +
				pageOf(tagOf("v3.0.0", v2Commit), tagOf("v2.1.0", otherSHA),
					tagOf("v2.0", v2Commit), tagOf("v0.0.20", v2Commit))},
			fails: []string{
				"v0.0.20 at " + v2Commit + " is neither a v1 nor a v2 version, and " +
					".github/accepted-tags.txt does not accept it: no workflow of this " +
					"repository publishes it; " + seeReleases,
				"v2.0 at " + v2Commit + ": it has no published GitHub release, and release.yml " +
					"has no run named \"release v2.0\" from master for that commit: " +
					createdOutside,
				"v2.1.0 at " + otherSHA + ": it has no published GitHub release, and " +
					"release.yml has no run named \"release v2.1.0\" from master for that " +
					"commit: " + createdOutside,
				"v3.0.0 at " + v2Commit + " is neither a v1 nor a v2 version, and " +
					".github/accepted-tags.txt does not accept it: no workflow of this " +
					"repository publishes it; " + seeReleases,
			},
		},
		{
			name: "only attestations that are not release.yml's for the zip and the commit",
			files: map[string]string{
				"attestations.json": pageOf(zipOf("v2.0.0", notOurs...)),
				"release-runs.json": runsOf(),
			},
			fails: []string{
				"v2.0.0 at " + v2Commit + ": no attestation of the module zip " +
					"permit-golang-v2.0.0.zip of its release is release.yml's from master for " +
					"that commit: one has the predicate type \"https://spdx.dev/Document/v2.3\"" +
					", not https://slsa.dev/provenance/v1; one is signed by \"" + workflows +
					"ci.yml@refs/heads/master\", not " + releaseSigner + "; one is signed by \"" +
					workflows + "release.yml@refs/heads/fix\", not " + releaseSigner +
					"; one is signed by \"" + fork + "\", not " + releaseSigner +
					"; one is of the ref \"refs/heads/fix\", not refs/heads/master; one is of " +
					"the commit \"" + otherSHA + "\"; one has no subject " +
					"permit-golang-v2.0.0.zip with the SHA-256 of the zip, " + zipSum +
					"; one has no subject permit-golang-v2.0.0.zip with the SHA-256 of the " +
					"zip, " + zipSum + ", and release.yml has no run named \"release v2.0.0\" " +
					"from master for that commit: " + createdOutside,
			},
		},
		{
			name: "draft releases",
			files: map[string]string{
				"releases.json": pageOf(releaseOf("v2.0.0", true), releaseOf("v1.10.0", true),
					releaseOf("v1.3.0", false)),
				"release-runs.json": runsOf(),
			},
			fails: []string{
				"v1.10.0 at " + v1Commit + " has no published GitHub release: a v1 version is " +
					"published with gh release create, once CI succeeded for a push of its " +
					"commit to release/v1; " + seeReleases,
				"v2.0.0 at " + v2Commit + ": it has no published GitHub release, and " +
					"release.yml has no run named \"release v2.0.0\" from master for that " +
					"commit: " + createdOutside,
			},
		},
		{
			name:  "a v2 release whose zip was not checked",
			files: map[string]string{"attestations.json": pageOf(), "release-runs.json": runsOf()},
			fails: []string{
				"v2.0.0 at " + v2Commit + ": the module zip permit-golang-v2.0.0.zip of its " +
					"release was not checked, and release.yml has no run named \"release " +
					"v2.0.0\" from master for that commit: " + createdOutside,
			},
		},
		{
			name: "a v2 release whose zip did not verify, with an error of several lines",
			files: map[string]string{
				"attestations.json": pageOf(v2ZipError("Error: verifying with issuer " +
					"\"sigstore.dev\"\n\n  no matching attestations\n")),
				"release-runs.json": runsOf(),
			},
			fails: []string{
				"v2.0.0 at " + v2Commit + ": the module zip permit-golang-v2.0.0.zip of its " +
					"release did not verify: Error: verifying with issuer \"sigstore.dev\" no " +
					"matching attestations, and release.yml has no run named \"release v2.0.0\" " +
					"from master for that commit: " + createdOutside,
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
							44, "a change", v1Commit, "release/v1", "pull_request", "completed",
							"success",
						}.json()),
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
			exit, stdout := runWatchdogCase(t, tt.files)

			if len(tt.fails) == 0 {
				if exit != exitPassed || stdout != tt.out {
					t.Errorf("watchdog exited %d and printed\n%s\nwant %d and\n%s", exit, stdout,
						exitPassed, tt.out)
				}
				return
			}
			assertResult(t, exit, exitFailed, stdout)
			assertFailures(t, stdout, tt.fails...)
			for _, failure := range tt.fails {
				name, _, _ := strings.Cut(failure, " ")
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
			name: "release runs that are not a list",
			files: map[string]string{
				"release-runs.json": runsOf() + `{"message": "Not Found"}`,
			},
			want: "release-runs.json has no workflow_runs: it is not a list of workflow runs\n",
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
			name:  "attestations that are not a list",
			files: map[string]string{"attestations.json": zipOf("v2.0.0")},
			want: "attestations.json: json: cannot unmarshal object into Go value of type " +
				"[]main.zipCheck\n",
		},
		{
			name: "a zip without a tag",
			files: map[string]string{
				"attestations.json": pageOf(zipOf("", v2Provenance)),
			},
			want: "attestations.json lists a module zip without a tag, or without either an " +
				"error or its SHA-256 and verified attestations: it is not what tag-watchdog.yml " +
				"writes\n",
		},
		{
			name:  "a zip without an error or an attestation",
			files: map[string]string{"attestations.json": pageOf(zipOf("v2.0.0"))},
			want:  "attestations.json lists a module zip without a tag, or without either",
		},
		{
			name: "a zip with attestations but without its SHA-256",
			files: map[string]string{"attestations.json": pageOf(strings.Replace(zipOf("v2.0.0",
				v2Provenance), zipSum, "", 1))},
			want: "attestations.json lists a module zip without a tag, or without either",
		},
		{
			name: "a zip with an error and attestations",
			files: map[string]string{"attestations.json": pageOf(strings.Replace(zipOf("v2.0.0",
				v2Provenance), `"error": ""`, `"error": "exit 1"`, 1))},
			want: "attestations.json lists a module zip without a tag, or without either",
		},
		{
			name: "a zip listed twice",
			files: map[string]string{"attestations.json": pageOf(v2ZipError("exit 1"),
				v2ZipError("exit 1"))},
			want: "attestations.json lists the module zip of v2.0.0 twice\n",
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
			exit, stdout := runWatchdogCase(t, tt.files)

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
