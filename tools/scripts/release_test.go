package scripts

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/mod/module"
	"golang.org/x/mod/sumdb/dirhash"
	modzip "golang.org/x/mod/zip"
)

// The release of the fixtures.
const (
	releaseCommit = "1111111111111111111111111111111111111111"
	otherCommit   = "2222222222222222222222222222222222222222"
)

// ghStub stands in for gh. It appends its arguments to the file STUB_LOG names. For release view
// it prints the file view-<n>.json of STUB_DIR, where n counts the views so far, and fails as gh
// does for a release it does not find when there is no such file. For release create and release
// edit it exits with STUB_EXIT. For api repos/octo/repo/git/ref/tags/<tag> it prints STUB_REF.
const ghStub = `#!/bin/sh
printf '%s\n' "$*" >>"$STUB_LOG"
case "$1 $2" in
"release view")
	n=$(grep -c '^release view' "$STUB_LOG")
	if [ ! -f "$STUB_DIR/view-$n.json" ]; then
		echo "release not found" >&2
		exit 1
	fi
	cat "$STUB_DIR/view-$n.json"
	;;
"release create" | "release edit") exit "${STUB_EXIT:-0}" ;;
"api repos/octo/repo/git/ref/tags/"*) printf '%s' "$STUB_REF" ;;
*) exit 99 ;;
esac
`

// releaseJSON is gh release view's JSON of a release of v2.1.0, or of v2.1.0-rc.1 when
// prerelease, at the target, with the assets.
func releaseJSON(draft, prerelease bool, target string, assets ...string) string {
	tag := "v2.1.0"
	if prerelease {
		tag = "v2.1.0-rc.1"
	}
	var names []string
	for _, a := range assets {
		names = append(names, fmt.Sprintf(`{"name": %q}`, a))
	}
	return fmt.Sprintf(`{"isDraft": %t, "isPrerelease": %t, "tagName": %q, `+
		`"targetCommitish": %q, "assets": [%s]}`, draft, prerelease, tag, target,
		strings.Join(names, ", "))
}

// TestReleaseGitHub checks the release that release-github.sh drafts and publishes: at the
// commit, with every asset, as a prerelease and never the latest exactly when its tag is a
// release candidate. It checks each release on the way, and stops at the first that is not as it
// should be.
func TestReleaseGitHub(t *testing.T) {
	t.Parallel()
	const (
		final     = "v2.1.0 " + releaseCommit
		candidate = "v2.1.0-rc.1 " + releaseCommit
		files     = " notes.md dist"
		// The gh commands that draft and publish.
		create = "release create v2.1.0 --draft --target " + releaseCommit +
			" --title v2.1.0 --notes-file notes.md dist/SHA256SUMS dist/m.zip"
		createCandidate = "release create v2.1.0-rc.1 --draft --target " + releaseCommit +
			" --title v2.1.0-rc.1 --notes-file notes.md --prerelease dist/SHA256SUMS dist/m.zip"
		edit          = "release edit v2.1.0 --draft=false --latest"
		editCandidate = "release edit v2.1.0-rc.1 --draft=false --prerelease --latest=false"
	)
	assets := []string{"SHA256SUMS", "m.zip"}
	var (
		drafted            = releaseJSON(true, false, releaseCommit, assets...)
		draftedCandidate   = releaseJSON(true, true, releaseCommit, assets...)
		published          = releaseJSON(false, false, releaseCommit, assets...)
		publishedCandidate = releaseJSON(false, true, releaseCommit, assets...)
	)
	tests := []struct {
		name, args string
		// views are the releases that gh release view prints in turn, none when empty; ref is
		// the tag's commit, and ghExit the exit code of gh release create and edit.
		views       []string
		ref, ghExit string
		wantExit    int
		want        string
		// wrote is the gh release create or edit that the script runs, or "" for none.
		wrote string
	}{
		{
			name: "draft a release", args: "draft " + final + files, views: []string{"", drafted},
			want:  "release-github: drafted v2.1.0 at " + releaseCommit + " with 2 assets\n",
			wrote: create,
		},
		{
			name: "draft a release candidate", args: "draft " + candidate + files,
			views: []string{"", draftedCandidate},
			want:  "release-github: drafted v2.1.0-rc.1 at ", wrote: createCandidate,
		},
		{
			name: "a draft of a release candidate that is not a prerelease",
			args: "draft " + candidate + files, views: []string{"", drafted}, wantExit: 1,
			want: "release-github: FAIL: the draft of v2.1.0-rc.1 must be a prerelease exactly " +
				"when the tag is a release candidate; v2.1.0-rc.1 is one: true, and the draft " +
				"is a prerelease: false\n",
			wrote: createCandidate,
		},
		{
			name: "a release that exists", args: "draft " + final + files,
			views: []string{published}, wantExit: 1,
			want: "release-github: FAIL: a release of v2.1.0 exists already: ",
		},
		{
			name: "a draft without an asset", args: "draft " + final + files,
			views:    []string{"", releaseJSON(true, false, releaseCommit, "SHA256SUMS")},
			wantExit: 1, want: "release-github: FAIL: the draft of v2.1.0 has no asset m.zip\n",
			wrote: create,
		},
		{
			name: "a draft at another commit", args: "draft " + final + files,
			views:    []string{"", releaseJSON(true, false, otherCommit, assets...)},
			wantExit: 1,
			want: "release-github: FAIL: the draft of v2.1.0 targets " + otherCommit +
				", not " + releaseCommit + "\n",
			wrote: create,
		},
		{
			name: "a create that fails", args: "draft " + final + files, ghExit: "1",
			wantExit: 2, want: "release-github: gh release create v2.1.0 failed\n", wrote: create,
		},
		{
			name: "a tag that is not a release tag", args: "draft v2.1 " + releaseCommit + files,
			wantExit: 2, want: "release-github: the tag \"v2.1\" is not a v2 release tag",
		},
		{
			name: "a commit that is not a hash", args: "draft v2.1.0 HEAD" + files,
			wantExit: 2, want: "release-github: \"HEAD\" is not a full commit hash\n",
		},
		{
			name: "a directory without SHA256SUMS", args: "draft " + final + " notes.md views",
			wantExit: 2, want: "release-github: views holds no SHA256SUMS\n",
		},
		{
			name: "no notes", args: "draft " + final + " none.md dist",
			wantExit: 2, want: "release-github: the notes none.md are not a file\n",
		},
		{
			name: "no directory", args: "draft " + final + " notes.md",
			wantExit: 2, want: "release-github: usage: release-github.sh draft <tag> <sha>",
		},
		{
			name: "publish a release, which becomes the latest", args: "publish " + final,
			views: []string{drafted, published}, ref: releaseCommit,
			want:  "release-github: published v2.1.0 at " + releaseCommit + "\n",
			wrote: edit,
		},
		{
			name: "publish a release candidate", args: "publish " + candidate,
			views: []string{draftedCandidate, publishedCandidate}, ref: releaseCommit,
			want: "release-github: published v2.1.0-rc.1 at ", wrote: editCandidate,
		},
		{
			name: "a release whose draft is a prerelease", args: "publish " + final,
			views: []string{draftedCandidate}, wantExit: 1,
			want: "v2.1.0 is one: false, and the draft is a prerelease: true\n",
		},
		{
			name: "a release candidate that was published as a release",
			args: "publish " + candidate, views: []string{draftedCandidate, published}, wantExit: 1,
			want: "release-github: FAIL: the published release of v2.1.0-rc.1 is a prerelease: " +
				"false, but v2.1.0-rc.1 is a release candidate: true\n",
			wrote: editCandidate,
		},
		{
			name: "a release that is published already", args: "publish " + final,
			views: []string{published}, wantExit: 1,
			want: "release-github: FAIL: the release of v2.1.0 is published already, or is not " +
				"a draft\n",
		},
		{
			name: "a draft without SHA256SUMS", args: "publish " + final,
			views: []string{releaseJSON(true, false, releaseCommit, "m.zip")}, wantExit: 1,
			want: "release-github: FAIL: the draft of v2.1.0 has no asset SHA256SUMS\n",
		},
		{
			name: "a release that is still a draft", args: "publish " + final,
			views: []string{drafted, drafted}, wantExit: 1,
			want: "release-github: FAIL: the release of v2.1.0 is still a draft\n", wrote: edit,
		},
		{
			name: "a tag at another commit", args: "publish " + final,
			views: []string{drafted, published}, ref: otherCommit, wantExit: 1,
			want: "release-github: FAIL: the tag v2.1.0 points at " + otherCommit + ", not " +
				releaseCommit + ": retract the version in the next patch release",
			wrote: edit,
		},
		{
			name: "no draft", args: "publish " + final, wantExit: 2,
			want: "release-github: gh release view v2.1.0 failed: there is no draft of v2.1.0\n",
		},
		{
			name: "an edit that fails", args: "publish " + final, views: []string{drafted},
			ghExit: "1", wantExit: 2, want: "release-github: gh release edit v2.1.0 failed\n",
			wrote: edit,
		},
		{
			name: "no commit", args: "publish v2.1.0",
			wantExit: 2, want: "release-github: usage: ",
		},
		{
			name: "an extra argument", args: "publish " + final + " notes.md",
			wantExit: 2, want: "release-github: usage: ",
		},
	}
	gh := writeStub(t, "gh", ghStub)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			linkScripts(t, root, "release-github.sh")
			contents := map[string]string{
				"dist/SHA256SUMS": "sums\n", "dist/m.zip": "zip\n", "notes.md": "- A change.\n",
				"views/README": "",
			}
			for i, view := range tt.views {
				if view != "" {
					contents["views/view-"+strconv.Itoa(i+1)+".json"] = view
				}
			}
			writeFiles(t, root, contents)
			log := filepath.Join(root, "gh.log")

			result := runLinked(t, root, environ(map[string]string{
				"PATH": pathWith(filepath.Dir(gh)), "STUB_LOG": log, "STUB_REF": tt.ref,
				"STUB_DIR": filepath.Join(root, "views"), "STUB_EXIT": tt.ghExit,
				"GITHUB_REPOSITORY": "octo/repo",
			}), "release-github.sh", strings.Fields(tt.args)...)

			result.check(t, tt.wantExit, tt.want)
			var wrote strings.Builder
			for command := range strings.Lines(readFile(t, log)) {
				if strings.HasPrefix(command, "release create") ||
					strings.HasPrefix(command, "release edit") {
					wrote.WriteString(strings.TrimSuffix(command, "\n"))
				}
			}
			if wrote.String() != tt.wrote {
				t.Errorf("gh wrote with %q, want %q", wrote.String(), tt.wrote)
			}
		})
	}
}

// moduleFiles are the files of the fixture module.
var moduleFiles = map[string]string{
	"go.mod": "module example.com/m/v2\n\ngo 1.26.0\n", "LICENSE": "MIT License\n",
	"m.go": "// Package m is a module.\npackage m\n",
}

// moduleZip returns the module zip of the version of example.com/m/v2 with the files, and its
// h1: hash.
func moduleZip(t *testing.T, version string, files map[string]string) (data, hash string) {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, files)
	var zip bytes.Buffer
	if err := modzip.CreateFromDir(&zip, module.Version{
		Path: "example.com/m/v2", Version: version,
	}, dir); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "m.zip")
	if err := os.WriteFile(file, zip.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	hash, err := dirhash.HashZip(file, dirhash.Hash1)
	if err != nil {
		t.Fatal(err)
	}
	return zip.String(), hash
}

// zipcheckStub stands in for zipcheck: it appends its arguments to the file STUB_LOG names and
// exits with STUB_ZIPCHECK.
const zipcheckStub = `#!/bin/sh
printf '%s\n' "$*" >>"$STUB_LOG"
exit "${STUB_ZIPCHECK:-0}"
`

// offline sends every HTTP request of the go command to an address that refuses connections, so
// that a test that asks the checksum database never leaves the machine.
var offline = map[string]string{
	"HTTP_PROXY": "http://127.0.0.1:9", "HTTPS_PROXY": "http://127.0.0.1:9", "NO_PROXY": "",
	"http_proxy": "http://127.0.0.1:9", "https_proxy": "http://127.0.0.1:9", "no_proxy": "",
}

// verifiedVersion is the version that release-verify.sh checks in the tests.
const verifiedVersion = "example.com/m/v2@v2.1.0"

// runReleaseVerify runs release-verify.sh with args, offline, with zipcheck, the stub, at
// bin/zipcheck, and with vars, in root. It returns the result and the arguments of each zipcheck,
// and checks that the script advises to retract the version exactly when it exits 1: a version
// that verifies, or a check that did not run, says nothing against the version.
func runReleaseVerify(t *testing.T, root, zipcheck string, vars map[string]string,
	args ...string,
) (scriptResult, string) {
	t.Helper()
	linkScripts(t, root, "release-verify.sh")
	linkFile(t, root, "bin/zipcheck", zipcheck)
	log := filepath.Join(root, "zipcheck.log")
	result := runLinked(t, root, environ(offline, map[string]string{
		"STUB_LOG": log, "ZIPCHECK": "",
	}, vars), "release-verify.sh", args...)
	const advice = "release-verify: a published version cannot change: retract it in the next " +
		"patch release, as Releases in CONTRIBUTING.md says\n"
	if advises := strings.Contains(result.stdout, advice); advises != (result.exit == 1) {
		t.Errorf("release-verify.sh exited %d and advised to retract the version: %t; stdout:\n%s",
			result.exit, advises, result.stdout)
	}
	return result, readFile(t, log)
}

// TestReleaseVerifyDownload checks release-verify.sh with the real go command and a module proxy
// in a directory: no setting of the environment keeps the go command from the proxy and from the
// checksum database.
func TestReleaseVerifyDownload(t *testing.T) {
	t.Parallel()
	zip, sum := moduleZip(t, "v2.1.0", moduleFiles)
	proxy := t.TempDir()
	const at = "example.com/m/v2/@v/"
	writeFiles(t, proxy, map[string]string{
		at + "list":        "v2.1.0\n",
		at + "v2.1.0.info": `{"Version":"v2.1.0","Time":"2026-10-16T00:00:00Z"}` + "\n",
		at + "v2.1.0.mod":  moduleFiles["go.mod"],
		at + "v2.1.0.zip":  zip,
	})
	tests := []struct {
		name     string
		proxy    string
		vars     map[string]string
		wantExit int
		want     []string
		// zipcheck says whether the script runs zipcheck on the zip of the module cache.
		zipcheck bool
	}{
		{
			name: "the version the release built", proxy: proxy, zipcheck: true,
			vars: map[string]string{
				"GOTOOLCHAIN": "go1.99.0", "GOPRIVATE": "example.com/m/v2",
				"GONOPROXY": "example.com/m/v2",
			},
			want: []string{
				"release-verify: GOSUMDB=off: no checksum database is asked, so only the hash " +
					"of the zip that the proxy serves is checked\n",
				"release-verify: the module proxy serves " + verifiedVersion + " with the hash " +
					sum + " of the zip built from the tagged commit\n",
				"release-verify: PASS\n",
			},
		},
		{
			name: "a version that the proxy does not serve", proxy: t.TempDir(), wantExit: 1,
			want: []string{
				"release-verify: FAIL: the module proxy file://",
				" does not serve " + verifiedVersion + " after 1 attempts: ",
			},
		},
		{
			name: "a checksum database that cannot be reached", proxy: proxy, wantExit: 2,
			vars: map[string]string{
				"GOSUMDB": "sum.golang.org", "GONOSUMDB": "example.com/m/v2",
			},
			want: []string{
				"release-verify: the checksum database sum.golang.org does not answer for " +
					verifiedVersion + " after 1 attempts: " + verifiedVersion + ": verifying ",
				"; this says nothing of the version: re-run verify\n",
				"release-verify: DID NOT RUN\n",
			},
		},
	}
	zipcheck := writeStub(t, "zipcheck", zipcheckStub)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			vars := map[string]string{
				"GOPROXY": "file://" + filepath.ToSlash(tt.proxy), "GOSUMDB": "off",
				"RELEASE_VERIFY_ATTEMPTS": "1",
			}
			maps.Copy(vars, tt.vars)

			result, checked := runReleaseVerify(t, t.TempDir(), zipcheck, vars,
				verifiedVersion, sum)

			result.check(t, tt.wantExit, tt.want...)
			onCache := strings.HasPrefix(checked, "-zip ") && strings.Count(checked, "\n") == 1 &&
				strings.HasSuffix(checked, "/cache/download/"+at+"v2.1.0.zip\n")
			if onCache != tt.zipcheck || (checked != "") != tt.zipcheck {
				t.Errorf("zipcheck ran with %q; want it run once on the module cache's zip: %t",
					checked, tt.zipcheck)
			}
		})
	}
}

// goStub stands in for go, and sleepStub for sleep; both append their command line to the file
// STUB_CALLS names. The nth go prints the files go-<n>.json and go-<n>.err of STUB_DIR, on stdout
// and stderr, and exits with the code in go-<n>.exit; once there is no reply n, it gives the
// reply last.
const (
	goStub = `#!/bin/sh
printf 'go %s\n' "$*" >>"$STUB_CALLS"
n=$(grep -c '^go ' "$STUB_CALLS")
[ -f "$STUB_DIR/go-$n.exit" ] || n=last
cat "$STUB_DIR/go-$n.json"
cat "$STUB_DIR/go-$n.err" >&2
exit "$(cat "$STUB_DIR/go-$n.exit")"
`
	sleepStub = `#!/bin/sh
printf 'sleep %s\n' "$*" >>"$STUB_CALLS"
`
)

// goReply is what the go stub prints for one go mod download -json, and its exit code.
type goReply struct {
	json, stderr string
	exit         int
}

// downloadError is the reply of a go mod download -json of verifiedVersion that failed with err.
func downloadError(err string) goReply {
	return goReply{exit: 1, json: fmt.Sprintf(`{"Path": "example.com/m/v2", "Version": "v2.1.0", `+
		`"Error": %q}`+"\n", verifiedVersion+": "+err)}
}

// TestReleaseVerify checks what release-verify.sh does with each answer of the go command and of
// zipcheck. The go command reports a rejection by the checksum database as a checksum mismatch
// with a SECURITY ERROR, which exits 1 at once, and a lookup that failed as "verifying module:"
// alone, which the script asks again and, once the attempts run out, reports as a check that did
// not run, exit 2, not as a version to retract.
func TestReleaseVerify(t *testing.T) {
	t.Parallel()
	const (
		served   = "h1:BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB="
		other    = "h1:CCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCC="
		download = "go mod download -json " + verifiedVersion + "\n"
		// The texts of the go command's errors.
		security = "\n\nSECURITY ERROR\nThis download does NOT match the one reported by the " +
			"checksum server.\n"
		mismatch = "verifying module: checksum mismatch\n\tdownloaded: " + served +
			"\n\tsum.golang.org: " + other
		notFound = "verifying module: " + verifiedVersion + ": reading https://sum.golang.org/" +
			"lookup/" + verifiedVersion + ": 404 Not Found\n\tserver response: not found\n"
		rejects = "release-verify: FAIL: the checksum database rejects " + verifiedVersion + ": "
	)
	// The script runs in the directory of m.zip.
	downloaded := goReply{json: `{"Zip": "m.zip", "Sum": "` + served + `"}` + "\n"}
	version := []string{verifiedVersion, served}
	tests := []struct {
		name    string
		replies []goReply
		// args are the arguments, version when nil.
		args     []string
		vars     map[string]string
		wantExit int
		want     []string
		// calls are the commands of go and sleep, and zipcheck says whether zipcheck runs.
		calls    string
		zipcheck bool
	}{
		{
			name: "a checksum mismatch", replies: []goReply{downloadError(mismatch + security)},
			wantExit: 1, calls: download,
			want: []string{
				rejects + verifiedVersion + ": verifying module: checksum mismatch\n",
				"release-verify: FAIL\n",
			},
		},
		{
			name:     "a checksum mismatch on stderr alone",
			wantExit: 1,
			calls:    download,
			replies: []goReply{
				{stderr: "go: " + mismatch + "\n", exit: 1},
			},
			want: []string{rejects},
		},
		{
			name: "a version that the database's answer leaves out", wantExit: 1, calls: download,
			replies: []goReply{
				downloadError("verifying module: checksum missing from sumdb response" + security),
			},
			want: []string{rejects},
		},
		{
			name:     "a lookup that fails on each attempt",
			replies:  []goReply{downloadError(notFound)},
			wantExit: 2,
			calls:    download + "sleep 30\n" + download + "sleep 30\n" + download,
			want: []string{
				"release-verify: attempt 1: the checksum database does not answer for " +
					verifiedVersion + " yet: " + verifiedVersion + ": verifying module: ",
				"release-verify: attempt 2: the checksum database does not answer for ",
				"release-verify: the checksum database sum.golang.org does not answer for " +
					verifiedVersion + " after 3 attempts: ",
				": 404 Not Found\n\tserver response: not found; this says nothing of the " +
					"version: re-run verify\n",
				"release-verify: DID NOT RUN\n",
			},
		},
		{
			name:    "a lookup that fails, then succeeds",
			replies: []goReply{downloadError(notFound), downloaded},
			calls:   download + "sleep 30\n" + download, zipcheck: true,
			want: []string{
				"release-verify: attempt 1: the checksum database does not answer for ",
				"release-verify: the checksum database sum.golang.org has the same hash\n",
				"release-verify: PASS\n",
			},
		},
		{
			name: "a hash that is not the release's", replies: []goReply{downloaded},
			args: []string{verifiedVersion, other}, wantExit: 1, calls: download,
			want: []string{
				"release-verify: FAIL: the module proxy serves " + verifiedVersion + " with the " +
					"hash " + served + ", not " + other + ", the hash of the zip built from the " +
					"tagged commit\n",
			},
		},
		{
			name: "a zip that zipcheck fails", replies: []goReply{downloaded},
			vars:     map[string]string{"STUB_ZIPCHECK": "1"},
			wantExit: 1, calls: download, zipcheck: true,
			want: []string{"release-verify: FAIL: zipcheck fails on the zip that the module " +
				"proxy serves\n"},
		},
		{
			name: "a zip that zipcheck does not check", replies: []goReply{downloaded},
			vars:     map[string]string{"STUB_ZIPCHECK": "2"},
			wantExit: 2, calls: download, zipcheck: true,
			want: []string{"release-verify: zipcheck did not run on the zip that the module " +
				"proxy serves; it exited 2\n"},
		},
		{
			name: "one argument", args: []string{verifiedVersion}, wantExit: 2,
			want: []string{"release-verify: usage: release-verify.sh <module>@<version> <h1>\n"},
		},
		{
			name: "a module without a version", args: []string{"example.com/m/v2", served},
			wantExit: 2, want: []string{"\"example.com/m/v2\" is not <module>@<version>\n"},
		},
		{
			name: "a hash that is not h1", args: []string{verifiedVersion, "abc"},
			wantExit: 2, want: []string{"release-verify: \"abc\" is not an h1: hash\n"},
		},
		{
			name: "a proxy with a fallback", wantExit: 2,
			vars: map[string]string{"GOPROXY": "https://proxy.golang.org,direct"},
			want: []string{"GOPROXY \"https://proxy.golang.org,direct\" is not one https:// " +
				"or file:// URL without a fallback\n"},
		},
		{
			name: "no proxy", vars: map[string]string{"GOPROXY": ""}, wantExit: 2,
			want: []string{"GOPROXY \"\" is not one"},
		},
		{
			name: "a count of attempts that is not a count", wantExit: 2,
			vars: map[string]string{"RELEASE_VERIFY_ATTEMPTS": "0"},
			want: []string{"RELEASE_VERIFY_ATTEMPTS \"0\" is not a count\n"},
		},
		{
			name: "no zipcheck", wantExit: 2,
			vars: map[string]string{"ZIPCHECK": "/nonexistent/zipcheck"},
			want: []string{"release-verify: zipcheck is not at /nonexistent/zipcheck; build it"},
		},
	}
	zipcheck := writeStub(t, "zipcheck", zipcheckStub)
	bin := t.TempDir()
	writeExecutable(t, bin, "go", goStub)
	writeExecutable(t, bin, "sleep", sleepStub)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			files := map[string]string{"m.zip": "zip\n"}
			for i, reply := range tt.replies {
				for _, n := range []string{strconv.Itoa(i + 1), "last"} {
					files["go-"+n+".json"], files["go-"+n+".err"] = reply.json, reply.stderr
					files["go-"+n+".exit"] = strconv.Itoa(reply.exit)
				}
			}
			writeFiles(t, root, files)
			calls := filepath.Join(root, "calls.log")
			vars := map[string]string{
				"PATH": pathWith(bin), "STUB_CALLS": calls, "STUB_DIR": root,
				"GOPROXY": "https://proxy.golang.org", "GOSUMDB": "sum.golang.org",
				"RELEASE_VERIFY_ATTEMPTS": "3",
			}
			maps.Copy(vars, tt.vars)
			args := tt.args
			if args == nil {
				args = version
			}

			result, checked := runReleaseVerify(t, root, zipcheck, vars, args...)

			result.check(t, tt.wantExit, tt.want...)
			if got := readFile(t, calls); got != tt.calls {
				t.Errorf("go and sleep ran with\n%s\nwant\n%s", got, tt.calls)
			}
			if (checked == "-zip m.zip\n") != tt.zipcheck || (checked != "") != tt.zipcheck {
				t.Errorf("zipcheck ran with %q; want it run once on m.zip: %t", checked,
					tt.zipcheck)
			}
		})
	}
}
