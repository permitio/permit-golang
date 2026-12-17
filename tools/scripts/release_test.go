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

// verifiedVersion is the version that release-verify.sh checks in the tests, and keptZip where
// it keeps the zip of the module proxy, from the repository's root, in which it runs.
const (
	verifiedVersion = "example.com/m/v2@v2.1.0"
	keptZip         = "kept.zip"
)

// runReleaseVerify runs release-verify.sh with args, offline, with zipcheck, the stub, at
// bin/zipcheck, and with vars, in root. It returns the result and the arguments of each zipcheck,
// and checks that the script advises to retract the version exactly when it exits 1: a version
// that verifies, or a check that did not run, says nothing against the version. It also checks
// that the script keeps a zip exactly when the version verifies.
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
	if kept := readFile(t, filepath.Join(root, keptZip)); (kept != "") != (result.exit == 0) {
		t.Errorf("release-verify.sh exited %d and kept a zip of %d bytes", result.exit, len(kept))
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
			name: "a version that the proxy does not serve", proxy: t.TempDir(), wantExit: 2,
			want: []string{
				"release-verify: the module proxy file://",
				" does not serve " + verifiedVersion + " after 1 attempts: ",
				"; this says nothing of the version: run the job again\n",
				"release-verify: DID NOT RUN\n",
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
				"; this says nothing of the version: run the job again\n",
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

			root := t.TempDir()
			result, checked := runReleaseVerify(t, root, zipcheck, vars, verifiedVersion, sum,
				keptZip)

			result.check(t, tt.wantExit, tt.want...)
			if kept := readFile(t, filepath.Join(root, keptZip)); kept != "" && kept != zip {
				t.Error("release-verify.sh kept another zip than the one that the proxy serves")
			}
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
// alone. The script asks again after such a lookup, and for a version that the proxy does not serve
// yet, and, once the attempts run out, reports a check that did not run, exit 2, not a version to
// retract.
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
		unknown = "invalid version: unknown revision v2.1.0"
		rejects = "release-verify: FAIL: the checksum database rejects " + verifiedVersion + ": "
	)
	// The script runs in the directory of m.zip.
	downloaded := goReply{json: `{"Zip": "m.zip", "Sum": "` + served + `"}` + "\n"}
	version := []string{verifiedVersion, served, keptZip}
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
					"version: run the job again\n",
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
			// The proxy remembers for 30 minutes that a version did not exist.
			name:     "a version that the proxy does not serve for 34 minutes",
			replies:  []goReply{downloadError(unknown)},
			vars:     map[string]string{"RELEASE_VERIFY_ATTEMPTS": ""},
			wantExit: 2,
			calls:    strings.Repeat(download+"sleep 30\n", 69) + download,
			want: []string{
				"release-verify: the module proxy https://proxy.golang.org does not serve " +
					verifiedVersion + " after 70 attempts: " + verifiedVersion + ": " + unknown +
					"; this says nothing of the version: run the job again\n",
				"release-verify: DID NOT RUN\n",
			},
		},
		{
			name:    "a version that the proxy serves later",
			replies: []goReply{downloadError(unknown), downloaded},
			calls:   download + "sleep 30\n" + download, zipcheck: true,
			want: []string{
				"release-verify: attempt 1: the proxy does not serve " + verifiedVersion +
					" yet: " + verifiedVersion + ": " + unknown + "\n",
				"release-verify: PASS\n",
			},
		},
		{
			name: "a hash that is not the release's", replies: []goReply{downloaded},
			args: []string{verifiedVersion, other, keptZip}, wantExit: 1, calls: download,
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
			name: "two arguments", args: []string{verifiedVersion, served}, wantExit: 2,
			want: []string{"release-verify: usage: release-verify.sh <module>@<version> <h1> " +
				"<zip>\n"},
		},
		{
			name: "a module without a version",
			args: []string{"example.com/m/v2", served, keptZip}, wantExit: 2,
			want: []string{"\"example.com/m/v2\" is not <module>@<version>\n"},
		},
		{
			name: "a hash that is not h1", args: []string{verifiedVersion, "abc", keptZip},
			wantExit: 2, want: []string{"release-verify: \"abc\" is not an h1: hash\n"},
		},
		{
			name: "a zip to keep that exists", args: []string{verifiedVersion, served, "m.zip"},
			wantExit: 2,
			want:     []string{"release-verify: m.zip exists already, or its directory does not\n"},
		},
		{
			name: "a zip to keep in no directory", wantExit: 2,
			args: []string{verifiedVersion, served, "none/kept.zip"},
			want: []string{"none/kept.zip exists already, or its directory does not\n"},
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
