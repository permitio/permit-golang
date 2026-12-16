package scripts

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/permitio/permit-golang/v2/tools/internal/execfile"
)

// releasesStub stands in for gh and curl. It acts by the name it was run as, and appends its
// name, its arguments and the token in its environment to the file STUB_LOG names. gh prints,
// and curl writes to the file after --output, the file in STUB_DIR named like the API path or
// URL, their last argument, with each of / ? & = . : as _; without that file they fail as a
// missing page does. When the file named like the API path with _error appended exists too, gh
// then prints it to standard error and fails, as gh does for an HTTP error.
const releasesStub = `#!/bin/sh
name=${0##*/}
printf '%s|%s|GH_TOKEN=%s|GITHUB_TOKEN=%s\n' "$name" "$*" "${GH_TOKEN-unset}" \
	"${GITHUB_TOKEN-unset}" >>"$STUB_LOG"
for last in "$@"; do :; done
page="$STUB_DIR/$(printf '%s' "$last" | tr '/?&=.:' '______')"
case "$name" in
gh)
	if [ ! -f "$page" ]; then
		echo "HTTP 404: Not Found ($last)" >&2
		exit 1
	fi
	cat "$page"
	if [ -f "${page}_error" ]; then
		cat "${page}_error" >&2
		exit 1
	fi
	;;
curl)
	out=
	prev=
	for arg in "$@"; do
		[ "$prev" != --output ] || out=$arg
		prev=$arg
	done
	if [ ! -f "$page" ]; then
		echo "curl: (22) The requested URL returned error: 404" >&2
		exit 22
	fi
	cp "$page" "$out"
	;;
*) exit 99 ;;
esac
`

// releasesPage names the stub's file for an API path or URL.
func releasesPage(path string) string {
	return strings.NewReplacer("/", "_", "?", "_", "&", "_", "=", "_", ".", "_", ":", "_").
		Replace(path)
}

// The pages newer-releases.sh reads.
const (
	gitleaksReleases    = "repos/gitleaks/gitleaks/releases?per_page=30"
	gitleaksReleasesURL = "https://api.github.com/" + gitleaksReleases
	goDownloads         = "https://go.dev/dl/?mode=json&include=all"
	goHistory           = "https://go.dev/doc/devel/release"
	nodeIndex           = "https://nodejs.org/dist/index.json"
	newerLock           = "# Release binaries.\n[gitleaks]\nversion = 8.30.1\n" +
		"url = https://github.com/gitleaks/gitleaks/releases/download/v{version}/" +
		"gitleaks_{version}.tar.gz\n"
	toolchainPin = "the toolchain line of go.mod"
	go126Pin     = "GO_126 in .github/workflows/ci.yml"
	go127Pin     = "GO_127 in .github/workflows/ci.yml"
	gitleaksPin  = "gitleaks in tools/binaries.lock"
	nodeManifest = ".github/scripts/package.json"
	nodePin      = "node in " + nodeManifest
)

// newerRelease is a pin and the newer release that the report lists for it.
type newerRelease struct {
	Pin      string `json:"pin"`
	Current  string `json:"current"`
	Version  string `json:"version"`
	Released string `json:"released"`
}

// newerReleasesReport is the report newer-releases.sh writes.
type newerReleasesReport struct {
	Newer     []newerRelease `json:"newer"`
	Unchecked []string       `json:"unchecked"`
}

// goReleased is the release history's markup for a Go release.
func goReleased(version, date string) string {
	return "<p id=\"" + version + "\">\n\t\t" + version + "\n\t\t(released " + date +
		")\n\t\tincludes fixes.\n</p>\n"
}

// TestNewerReleases checks that newer-releases.sh reports, for go.mod's toolchain, the Go
// releases of ci.yml's test legs, the release binaries and the Slack scripts' Node, the newest
// release that is at least 7 days old and newer than the pin; reports each pin it could not check
// and exits 1 then; reads releases behind an IP allow list without the token; passes the token to
// gh alone; and writes no report when it cannot run.
func TestNewerReleases(t *testing.T) {
	t.Parallel()
	// NOW is 2026-12-16T12:00:00Z: a release of 2026-12-09 is 7 days old, one of 2026-12-10 is
	// not.
	const now = "1797422400"
	release := func(tag, published string, draft, pre bool) string {
		return `{"tag_name":"` + tag + `","draft":` + strconv.FormatBool(draft) +
			`,"prerelease":` + strconv.FormatBool(pre) + `,"published_at":"` + published + `"}`
	}
	gitleaks := func(published string) string {
		return "[" + release("v8.31.0", published, false, false) + "," +
			release("v9.0.0", "2026-11-01T00:00:00Z", true, false) + "," +
			release("v8.32.0-rc.1", "2026-11-01T00:00:00Z", false, true) + "," +
			release("v8.30.1", "2026-11-01T00:00:00Z", false, false) + "]"
	}
	history := func(go1273 string) string {
		return goReleased("go1.26.9", "2026-11-01") + goReleased("go1.27.2", "2026-11-05") +
			goReleased("go1.27.3", go1273) + goReleased("go1.28.0", "2026-12-01")
	}
	node := func(v24 string) string {
		return `[{"version":"v25.1.0","date":"2026-12-01"},{"version":"v24.24.0","date":"` + v24 +
			`"},{"version":"v24.23.0","date":"2026-11-20"}]`
	}
	// ipBlocked is GitHub's message when it refuses the token for the releases of gitleaks
	// because the IP allow list of the gitleaks organization does not permit the address.
	const ipBlocked = "Although you appear to have the correct authorization credentials, the " +
		"`gitleaks` organization has an IP allow list enabled, and your IP address is not " +
		"permitted to access this resource."
	defaultPages := map[string]string{
		goDownloads: `[{"version":"go1.28.0","stable":true},{"version":"go1.27.3","stable":true},` +
			`{"version":"go1.27rc1","stable":false},{"version":"go1.27.2","stable":true},` +
			`{"version":"go1.26.9","stable":true}]`,
		goHistory:        history("2026-12-10"),
		gitleaksReleases: gitleaks("2026-12-12T00:00:00Z"),
		nodeIndex:        node("2026-12-12"),
	}
	type newer = newerRelease
	tests := []struct {
		name string
		// pages replace or, when empty, remove the default pages; files replace the default
		// files of the repository.
		pages, files  map[string]string
		env           []string
		args          []string
		wantExit      int
		wantNewer     []newer
		wantUnchecked []string
		wantStdout    []string
		notStdout     []string
		notLog        []string
	}{
		{
			name:     "every pin on its newest release that is 7 days old",
			wantExit: 0,
			wantStdout: []string{
				"newer-releases: GO_127 in .github/workflows/ci.yml: 1.27.2 is the newest " +
					"release that is at least 7 days old\n",
				"newer-releases: 0 newer releases; 0 pins not checked\n",
			},
		},
		{
			name: "newer releases 7 days old",
			pages: map[string]string{
				goHistory:        history("2026-12-09"),
				gitleaksReleases: gitleaks("2026-12-09T12:00:00Z"),
				nodeIndex:        node("2026-12-09"),
			},
			wantExit: 0,
			wantNewer: []newer{
				{toolchainPin, "go1.27.2", "go1.27.3", "2026-12-09"},
				{go127Pin, "1.27.2", "1.27.3", "2026-12-09"},
				{gitleaksPin, "8.30.1", "8.31.0", "2026-12-09"},
				{nodePin, "24.23.0", "24.24.0", "2026-12-09"},
			},
			wantStdout: []string{
				"newer-releases: node in .github/scripts/package.json: 24.24.0, released " +
					"2026-12-09, is newer than 24.23.0\n",
				"newer-releases: 4 newer releases; 0 pins not checked\n",
			},
		},
		{
			name:     "a binary published a second short of 168 hours ago",
			pages:    map[string]string{gitleaksReleases: gitleaks("2026-12-09T12:00:01Z")},
			wantExit: 0,
		},
		{
			name: "releases behind an IP allow list, read without the token",
			pages: map[string]string{
				gitleaksReleases:            `{"message":"` + ipBlocked + `","status":"403"}`,
				gitleaksReleases + "_error": "gh: " + ipBlocked + " (HTTP 403)\n",
				gitleaksReleasesURL:         gitleaks("2026-12-01T00:00:00Z"),
			},
			wantExit:  0,
			wantNewer: []newer{{gitleaksPin, "8.30.1", "8.31.0", "2026-12-01"}},
			wantStdout: []string{
				"newer-releases: GitHub refused the token for gitleaks/gitleaks, whose " +
					"organization has an IP allow list; reading its public releases without the " +
					"token\n",
			},
		},
		{
			name: "releases refused with another 403",
			pages: map[string]string{
				gitleaksReleases: `{"message":"Resource not accessible by integration"}`,
				gitleaksReleases + "_error": "gh: Resource not accessible by integration " +
					"(HTTP 403)\n",
				gitleaksReleasesURL: gitleaks("2026-12-01T00:00:00Z"),
			},
			wantExit: 1, wantUnchecked: []string{gitleaksPin},
			wantStdout: []string{
				"gh: Resource not accessible by integration (HTTP 403)\n" +
					"newer-releases: gitleaks in tools/binaries.lock was not checked: its " +
					"releases could not be read\n",
				"newer-releases: 0 newer releases; 1 pins not checked\n",
			},
			notStdout: []string{"reading its public releases without the token"},
			notLog:    []string{gitleaksReleasesURL},
		},
		{
			name:     "releases that are not a list",
			pages:    map[string]string{gitleaksReleases: `{"message":"Bad credentials"}`},
			wantExit: 1, wantUnchecked: []string{gitleaksPin},
			wantStdout: []string{
				"gitleaks in tools/binaries.lock was not checked: GitHub returned something " +
					"other than a list of releases\n",
			},
		},
		{
			name:     "go.dev that cannot be reached",
			pages:    map[string]string{goDownloads: ""},
			wantExit: 1, wantUnchecked: []string{toolchainPin, go126Pin, go127Pin},
			wantStdout: []string{
				"newer-releases: GO_126 in .github/workflows/ci.yml was not checked: go.dev/dl " +
					"or go.dev/doc/devel/release could not be read\n",
			},
		},
		{
			name:     "a release history without a pin's own release",
			pages:    map[string]string{goHistory: goReleased("go1.27.2", "2026-11-05")},
			wantExit: 1, wantUnchecked: []string{go126Pin},
			wantStdout: []string{
				"GO_126 in .github/workflows/ci.yml was not checked: go.dev/doc/devel/release " +
					"has no release date for go1.26.9\n",
			},
		},
		{
			name:     "a release history with no date at all",
			pages:    map[string]string{goHistory: "<p>moved</p>\n"},
			wantExit: 1, wantUnchecked: []string{toolchainPin, go126Pin, go127Pin},
		},
		{
			name:     "go.mod without a toolchain line",
			files:    map[string]string{"go.mod": "module example.com/m\n\ngo 1.26.0\n"},
			wantExit: 1, wantUnchecked: []string{toolchainPin},
			wantStdout: []string{
				"the toolchain line of go.mod was not checked: go.mod has no toolchain line with " +
					"a Go patch release\n",
			},
		},
		{
			name: "ci.yml without a test leg's Go release",
			files: map[string]string{
				".github/workflows/ci.yml": "env:\n  GO_FLOOR: \"1.26.0\"\n",
			},
			wantExit: 1,
			wantUnchecked: []string{
				"the Go releases of the test legs of .github/workflows/ci.yml",
			},
		},
		{
			name: "a binary that is not a GitHub release",
			files: map[string]string{
				"tools/binaries.lock": newerLock + "\n[other]\nversion = 1.0.0\n" +
					"url = https://example.com/other-{version}.tar.gz\n",
			},
			wantExit: 1, wantUnchecked: []string{"other in tools/binaries.lock"},
			wantStdout: []string{
				"other in tools/binaries.lock was not checked: its url is not a GitHub release, " +
					"so check it by hand\n",
			},
		},
		{
			name:     "nodejs.org that cannot be reached",
			pages:    map[string]string{nodeIndex: ""},
			wantExit: 1, wantUnchecked: []string{nodePin},
			wantStdout: []string{
				"node in .github/scripts/package.json was not checked: " +
					"nodejs.org/dist/index.json could not be read\n",
			},
		},
		{
			name:     "a package.json whose Node is not an exact version",
			files:    map[string]string{nodeManifest: `{"engines":{"node":"^24.23.0"}}`},
			wantExit: 1, wantUnchecked: []string{nodePin},
			wantStdout: []string{
				"node in .github/scripts/package.json was not checked: engines.node is not " +
					"a Node version as major.minor.patch\n",
			},
		},
		{
			name: "no NEWER_RELEASES", env: []string{"NEWER_RELEASES="}, wantExit: 2,
			wantStdout: []string{
				"newer-releases: NEWER_RELEASES is not set; set it to the file to write the " +
					"report to\nnewer-releases: DID NOT RUN\n",
			},
		},
		{
			name: "NOW that is not a number", env: []string{"NOW=today"}, wantExit: 2,
			wantStdout: []string{"newer-releases: NOW \"today\" is not a number of seconds\n"},
		},
		{
			name: "an argument", args: []string{"now"}, wantExit: 2,
			wantStdout: []string{
				"newer-releases: usage: newer-releases.sh (it takes no arguments)\n",
			},
		},
	}
	stub := filepath.Join(t.TempDir(), "stub")
	if err := execfile.WriteFile(stub, []byte(releasesStub), 0o700); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	for _, name := range []string{"gh", "curl"} {
		if err := os.Symlink(stub, filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			linkScripts(t, root, "newer-releases.sh")
			files := map[string]string{
				"go.mod":              "module example.com/m\n\ngo 1.26.0\n\ntoolchain go1.27.2\n",
				"tools/binaries.lock": newerLock,
				nodeManifest:          `{"engines":{"node":"24.23.0"}}`,
				".github/workflows/ci.yml": "env:\n  GO_FLOOR: \"1.26.0\"\n  GO_126: \"1.26.9\"\n" +
					"  GO_127: \"1.27.2\"\n",
			}
			maps.Copy(files, tt.files)
			writeFiles(t, root, files)
			pages := maps.Clone(defaultPages)
			maps.Copy(pages, tt.pages)
			stubDir := t.TempDir()
			for path, content := range pages {
				if content == "" {
					continue
				}
				if err := os.WriteFile(filepath.Join(stubDir, releasesPage(path)),
					[]byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			tmp, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
			report := filepath.Join(t.TempDir(), "report.json")
			env := append([]string{
				//nolint:forbidigo // the stubs go before the inherited PATH
				"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"), "TMPDIR=" + tmp,
				"STUB_LOG=" + log, "STUB_DIR=" + stubDir, "NOW=" + now,
				"NEWER_RELEASES=" + report, "GH_TOKEN=gh-token", "GITHUB_TOKEN=github-token",
			}, tt.env...)

			got := runScript(t, root, env, filepath.Join(root, ".github", "scripts",
				"newer-releases.sh"), tt.args...)

			if got.exit != tt.wantExit {
				t.Errorf("exit = %d, want %d; stdout:\n%s\nstderr:\n%s", got.exit, tt.wantExit,
					got.stdout, got.stderr)
			}
			stopped, after := splitStopped(t, got.stdout)
			if after != "" {
				t.Errorf("stdout after workflow commands resume = %q, want nothing", after)
			}
			for _, want := range tt.wantStdout {
				if !strings.Contains(stopped, want) {
					t.Errorf("stdout does not contain %q:\n%s", want, got.stdout)
				}
			}
			for _, unwanted := range tt.notStdout {
				if strings.Contains(got.stdout, unwanted) {
					t.Errorf("stdout contains %q:\n%s", unwanted, got.stdout)
				}
			}
			checkReleasesLog(t, log, tt.notLog)
			if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 0 {
				t.Errorf("newer-releases.sh left %d entries in TMPDIR (%v), want none",
					len(entries), err)
			}
			data, err := os.ReadFile(report)
			if tt.wantExit == 2 {
				if !os.IsNotExist(err) {
					t.Errorf("a run that did not run wrote a report (%v): %s", err, data)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var gotReport newerReleasesReport
			if err := json.Unmarshal(data, &gotReport); err != nil {
				t.Fatalf("the report is not JSON: %v\n%s", err, data)
			}
			wantNewer, wantUnchecked := tt.wantNewer, tt.wantUnchecked
			if wantNewer == nil {
				wantNewer = []newerRelease{}
			}
			if wantUnchecked == nil {
				wantUnchecked = []string{}
			}
			if !reflect.DeepEqual(gotReport.Newer, wantNewer) {
				t.Errorf("newer = %+v, want %+v", gotReport.Newer, wantNewer)
			}
			if !reflect.DeepEqual(gotReport.Unchecked, wantUnchecked) {
				t.Errorf("unchecked = %q, want %q", gotReport.Unchecked, wantUnchecked)
			}
		})
	}
}

// checkReleasesLog checks that the token reached gh alone, in its environment and never in the
// arguments of a command, and that no command in the stubs' log contains a string of notLog.
func checkReleasesLog(t *testing.T, log string, notLog []string) {
	t.Helper()
	data, err := os.ReadFile(log)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSuffix(line, "\n")
		name, _, _ := strings.Cut(line, "|")
		secrets := "|GH_TOKEN=unset|GITHUB_TOKEN=unset"
		if name == "gh" {
			secrets = "|GH_TOKEN=gh-token|GITHUB_TOKEN=unset"
		}
		switch {
		case !strings.HasSuffix(line, secrets):
			t.Errorf("%s ran with %s, want %s", name, line, secrets)
		case strings.Contains(strings.TrimSuffix(line, secrets), "gh-token"):
			t.Errorf("%s got the token in its arguments: %s", name, line)
		}
		for _, unwanted := range notLog {
			if strings.Contains(line, unwanted) {
				t.Errorf("the stubs' log contains %q: %s", unwanted, line)
			}
		}
	}
}
