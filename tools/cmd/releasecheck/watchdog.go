package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/mod/semver"
)

// acceptedTagsFile lists the version tags that watchdog accepts at a commit, without the release
// that the rules ask for.
const acceptedTagsFile = ".github/accepted-tags.txt"

// lastV1FromMaster is the last v1 version released from master, before release/v1 held v1. A later
// v1 tag needs CI of a push to release/v1.
const lastV1FromMaster = "v1.3.0"

// whatToDo ends a failure of watchdog: the section of CONTRIBUTING.md that says how to handle a
// tag created outside the release rules.
const whatToDo = "see Releases in CONTRIBUTING.md for what to do"

// tag is a tag of the repository, as the GitHub API lists it (repos/<repo>/tags): its name and
// the commit it names, an annotated tag's commit included.
type tag struct {
	Name   string `json:"name"`
	Commit struct {
		SHA string `json:"sha"`
	} `json:"commit"`
}

// release is a GitHub release, as the API lists it (repos/<repo>/releases).
type release struct {
	TagName string `json:"tag_name"`
	Draft   bool   `json:"draft"`
}

// watchdogInputs is what watchdog checks.
type watchdogInputs struct {
	tags     []tag
	releases []release
	// master are the commits of master.
	master commits
	// ciRuns are the runs of ci.yml for a push of the commit of each v1 and v2 tag.
	ciRuns []workflowRun
	// accepted maps each tag of acceptedTagsFile to the commit it is accepted at.
	accepted map[string]string
}

// watchdogResult is what watchdog writes to -report: the JSON report of a check that
// permitio/actions/slack-notify reads.
type watchdogResult struct {
	// Result is the exit code.
	Result string `json:"result"`
	Reason string `json:"reason,omitempty"`
	// Tags is the number of tags that failed a check, and Lines are their names.
	Tags  int      `json:"tags"`
	Lines []string `json:"lines"`
}

// write writes the result to the file as one line, which a step output can hold.
func (r watchdogResult) write(file string) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return os.WriteFile(file, append(data, '\n'), 0o600)
}

func runWatchdog(args []string, stdout, stderr io.Writer) int {
	var root, tagsFile, releasesFile, master, ciRuns, reportFile string
	flags := newFlags("watchdog", stderr, &root)
	flags.StringVar(&tagsFile, "tags", "", "the tags of the repository, a JSON `file` of pages")
	flags.StringVar(&releasesFile, "releases", "", "the GitHub releases, a JSON `file` of pages")
	flags.StringVar(&master, "master", "", "the commits of master, a `file` of git rev-list")
	flags.StringVar(&ciRuns, "ci-runs", "", "the runs of ci.yml for a push of the commit of "+
		"each v1 and v2 tag, a JSON `file` of pages")
	flags.StringVar(&reportFile, "report", "", "the `file` to write the result to, as JSON")
	err := parse(flags, args, map[string]*string{
		"tags": &tagsFile, "releases": &releasesFile, "master": &master, "ci-runs": &ciRuns,
	})
	if err != nil {
		return abort(stdout, err)
	}
	var code int
	result := watchdogResult{Lines: []string{}}
	in, err := readWatchdogInputs(tagsFile, releasesFile, master, ciRuns,
		filepath.Join(root, filepath.FromSlash(acceptedTagsFile)))
	if err != nil {
		code = abort(stdout, err)
		result.Reason = "releasecheck could not read or check the tags, the releases or the runs"
	} else {
		r := &report{out: stdout}
		result.Lines = append(result.Lines, watchdog(r, in)...)
		code = r.finish()
	}
	if reportFile == "" {
		return code
	}
	result.Result, result.Tags = strconv.Itoa(code), len(result.Lines)
	if err := result.write(reportFile); err != nil {
		return abort(stdout, err)
	}
	return code
}

func readWatchdogInputs(tags, releases, master, ciRuns, accepted string) (watchdogInputs, error) {
	var in watchdogInputs
	var err error
	if in.tags, err = readTags(tags); err != nil {
		return in, err
	}
	if in.releases, err = readReleases(releases); err != nil {
		return in, err
	}
	if in.master, err = readCommits(master); err != nil {
		return in, err
	}
	if in.ciRuns, err = readWorkflowRuns(ciRuns); err != nil {
		return in, err
	}
	in.accepted, err = readAcceptedTags(accepted)
	return in, err
}

// watchdog checks that each version tag was published by the rules: a v1 or v2 tag with a published
// GitHub release, once CI succeeded for a push of its commit to its branch; and any other tag at
// the commit that acceptedTagsFile accepts it at. A tag that is not a semantic version is no
// version of the module, and is not checked. watchdog returns the names of the tags that failed.
func watchdog(r *report, in watchdogInputs) []string {
	slices.SortFunc(in.tags, func(a, b tag) int {
		if c := semver.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	var ignored, failed []string
	accepted := 0
	for _, t := range in.tags {
		failures := len(r.failures)
		commit, isAccepted := in.accepted[t.Name]
		switch {
		case !semver.IsValid(t.Name):
			ignored = append(ignored, t.Name)
		case isAccepted && commit == t.Commit.SHA:
			accepted++
		case isAccepted:
			r.failf("%s names %s, but %s accepts it at %s: a published version never moves; %s",
				t.Name, t.Commit.SHA, acceptedTagsFile, commit, whatToDo)
		case semver.Major(t.Name) == "v1", semver.Major(t.Name) == "v2":
			checkVersionTag(r, t, in)
		default:
			r.failf("%s at %s is neither a v1 nor a v2 version, and %s does not accept it: no "+
				"workflow of this repository checks it; %s", t.Name, t.Commit.SHA,
				acceptedTagsFile, whatToDo)
		}
		if len(r.failures) > failures {
			failed = append(failed, t.Name)
		}
	}
	if len(ignored) > 0 {
		r.notef("not checked", "%s, which is not a semantic version such as v2.1.0, so no "+
			"version of the module", strings.Join(ignored, ", "))
	}
	r.passf("%s accepts %d of the tags, each at the commit it names", acceptedTagsFile, accepted)
	return failed
}

// isPublished reports whether the releases include a published release of the tag, one that is
// not a draft.
func isPublished(releases []release, tagName string) bool {
	return slices.ContainsFunc(releases, func(rel release) bool {
		return rel.TagName == tagName && !rel.Draft
	})
}

// checkVersionTag checks that a v1 or v2 tag has a published GitHub release, that the commit of a
// v2 tag is on master, and that CI succeeded for a push of the commit to its branch: release/v1 for
// a v1 tag after lastV1FromMaster, and master for the others.
func checkVersionTag(r *report, t tag, in watchdogInputs) {
	major, branch := semver.Major(t.Name), "master"
	if major == "v1" && semver.Compare(t.Name, lastV1FromMaster) > 0 {
		branch = "release/v1"
	}
	failed := len(r.failures)
	if !isPublished(in.releases, t.Name) {
		r.failf("%s at %s has no published GitHub release: a %s version is published with one, "+
			"once CI succeeded for a push of its commit to %s; %s", t.Name, t.Commit.SHA, major,
			branch, whatToDo)
	}
	if major == "v2" && !in.master[t.Commit.SHA] {
		r.failf("%s at %s is not on master: a v2 version is published from a commit of master; %s",
			t.Name, t.Commit.SHA, whatToDo)
	}
	var found []string
	for _, run := range in.ciRuns {
		if run.HeadSHA != t.Commit.SHA || run.Event != "push" {
			continue
		}
		if run.HeadBranch == branch && run.Status == "completed" && run.Conclusion == "success" {
			if len(r.failures) == failed {
				r.passf("%s at %s: its release is published, and CI succeeded for a push of it "+
					"to %s, in run %d", t.Name, t.Commit.SHA, branch, run.ID)
			}
			return
		}
		found = append(found, fmt.Sprintf("run %d on %s, %s", run.ID, run.HeadBranch,
			runState(run)))
	}
	runsFound := "it has no such run"
	if len(found) > 0 {
		runsFound = "its runs are " + strings.Join(found, "; ")
	}
	r.failf("%s at %s has no successful run of ci.yml for a push of that commit to %s, and %s: "+
		"a %s version is published only once CI succeeded on its commit; %s", t.Name,
		t.Commit.SHA, branch, runsFound, major, whatToDo)
}

// runState returns the status of a run, and its conclusion once it has one.
func runState(run workflowRun) string {
	if run.Conclusion == "" {
		return run.Status
	}
	return run.Status + " " + run.Conclusion
}

// readTags reads the tags of the repository: one or more pages of the GitHub API's list.
func readTags(file string) ([]tag, error) {
	pages, err := readPages[[]tag](file, "a list of the repository's tags")
	if err != nil {
		return nil, err
	}
	tags := slices.Concat(pages...)
	for _, t := range tags {
		if t.Name == "" || !commitPattern.MatchString(t.Commit.SHA) {
			return nil, fmt.Errorf("%s lists a tag without a name or a full commit hash: it is "+
				"not a list of the repository's tags", file)
		}
	}
	return tags, nil
}

// readReleases reads the GitHub releases: one or more pages of the GitHub API's list.
func readReleases(file string) ([]release, error) {
	pages, err := readPages[[]release](file, "a list of releases")
	if err != nil {
		return nil, err
	}
	releases := slices.Concat(pages...)
	for _, rel := range releases {
		if rel.TagName == "" {
			return nil, fmt.Errorf("%s lists a release without a tag_name: it is not a list of "+
				"releases", file)
		}
	}
	return releases, nil
}

// readAcceptedTags reads acceptedTagsFile: <tag> <commit> <reason> per line. It returns the
// commit of each tag.
func readAcceptedTags(file string) (map[string]string, error) {
	lines, err := readLines(file, true)
	if err != nil {
		return nil, err
	}
	accepted := map[string]string{}
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 3 || !commitPattern.MatchString(fields[1]) {
			return nil, fmt.Errorf("%s: %q is not <tag> <commit> <reason>, with a full commit "+
				"hash", file, line)
		}
		if _, ok := accepted[fields[0]]; ok {
			return nil, fmt.Errorf("%s accepts %s twice", file, fields[0])
		}
		accepted[fields[0]] = fields[1]
	}
	return accepted, nil
}
