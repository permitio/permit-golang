package main

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// otherImage is an image of the container PDP other than the one of the snapshot.
const otherImage = "permitio/pdp-v2:0.9.17@" + newDigest

// TestCheckPDP checks -check-pdp: it passes when the container PDP serves the spec of its
// snapshot, also when only the prose differs, and fails, saying
// where the two first differ, when the PDP's spec or the snapshot changed, or when the PDP runs
// another image.
func TestCheckPDP(t *testing.T) {
	fixture := string(readFixture(t, "pdp-container.json"))
	for _, tc := range []struct {
		name string

		// spec is what the PDP serves at /pdp/openapi.json.
		spec string

		// cut takes the line feed at its end from the committed snapshot.
		cut bool

		// args are the flags beside -dir and -check-pdp.
		args []string

		code int
		want []string
	}{
		{
			name: "the same spec", spec: fixture, code: exitPassed,
			want: []string{
				"PASS: the PDP at {url} serves the spec of pdp-container.json, the snapshot of " +
					pinnedImage + "\n",
			},
		},
		{
			name: "only the prose differs",
			spec: strings.Replace(fixture, `"Decision"`, `"The decision"`, 1), code: exitPassed,
			want: []string{"PASS: the PDP at {url} serves the spec of"},
		},
		{
			name: "the PDP serves another spec",
			spec: strings.Replace(fixture, `"/user-tenants"`, `"/tenants"`, 1), code: exitFailed,
			want: []string{
				"FAIL: the spec at {url}/openapi.json is not pdp-container.json, the snapshot " +
					"of " + pinnedImage + ": its snapshot has sha256 ",
				" and 2 operations, and pdp-container.json has sha256 ",
				`; they first differ at line 15, "\"/tenants\": {" in the PDP's and ` +
					`"\"/user-tenants\": {" in pdp-container.json` + "\n",
			},
		},
		{
			name: "the snapshot lost its last line", spec: fixture, cut: true, code: exitFailed,
			want: []string{`"" in the PDP's and "<end of file>" in pdp-container.json`},
		},
		{
			name: "another image", spec: fixture, args: []string{"-image", otherImage},
			code: exitFailed,
			want: []string{
				"FAIL: the PDP runs " + otherImage + ", and pdp-container.json is the snapshot " +
					"of " + pinnedImage + "\n",
			},
		},
		{
			name: "another image and another spec",
			spec: strings.Replace(fixture, `"/allowed"`, `"/allow"`, 1),
			args: []string{"-image", otherImage}, code: exitFailed,
			want: []string{
				"FAIL: the PDP runs " + otherImage + ", and pdp-container.json is the snapshot " +
					"of " + pinnedImage + "; the spec at {url}/openapi.json is not",
			},
		},
		{
			name: "a spec cut short", spec: `{"paths": {"/allowed": {"post": {}}}}`,
			code: exitDidNotRun,
			want: []string{
				"DID NOT RUN: the spec at {url}/openapi.json: it has 1 operation, and a " +
					"complete pdp-container spec has at least 2",
			},
		},
		{
			name: "no spec", code: exitDidNotRun,
			want: []string{"DID NOT RUN: reading the PDP's spec: fetching {url}/openapi.json: " +
				"HTTP 404"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWeb(t)
			sys := w.sys()
			dir := refreshAll(t, sys)
			if tc.spec != "" {
				w.serve("/pdp/openapi.json", http.StatusOK, []byte(tc.spec))
			}
			if tc.cut {
				path := filepath.Join(dir, "pdp-container.json")
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				writeFile(t, dir, "pdp-container.json", bytes.TrimSuffix(data, []byte("\n")))
			}
			url := w.server.URL + "/pdp"
			args := append([]string{"-dir", dir, "-check-pdp", url}, tc.args...)

			code, output := runSpecsnap(t, sys, args...)

			if code != tc.code {
				t.Errorf("exit %d, want %d:\n%s", code, tc.code, output)
			}
			for _, want := range tc.want {
				if want = strings.ReplaceAll(want, "{url}", url); !strings.Contains(output, want) {
					t.Errorf("output lacks %q:\n%s", want, output)
				}
			}
			if lines := strings.Count(output, "\n"); lines != 1 {
				t.Errorf("output has %d lines, want the verdict alone:\n%s", lines, output)
			}
			if got := w.hitCount("/pdp/openapi.json"); got != 1 {
				t.Errorf("the PDP's spec was fetched %d times, want once", got)
			}
		})
	}
}

// TestCheckPDPDidNotRun checks the cases where -check-pdp cannot compare: no lock, no entry of
// the container PDP's spec in it, a snapshot that is missing or not JSON, and a specsnap that
// keeps no container PDP's spec. It fetches nothing then.
func TestCheckPDPDidNotRun(t *testing.T) {
	for _, tc := range []struct {
		name string
		// files are the changes to the snapshot directory, as changeFiles takes them.
		files   map[string]string
		noEntry bool
		sources int
		want    string
	}{
		{
			name: "no lock", files: map[string]string{lockFile: ""}, sources: 3,
			want: "DID NOT RUN: reading lock.json: ",
		},
		{
			name: "no entry", noEntry: true, sources: 3,
			want: "DID NOT RUN: lock.json has no entry for pdp-container\n",
		},
		{
			name: "no snapshot", files: map[string]string{"pdp-container.json": ""}, sources: 3,
			want: "DID NOT RUN: reading the snapshot: open ",
		},
		{
			name:  "a snapshot that is not JSON",
			files: map[string]string{"pdp-container.json": "{"}, sources: 3,
			want: "DID NOT RUN: parsing pdp-container.json: ",
		},
		{
			name: "no container PDP's spec", sources: 2,
			want: "DID NOT RUN: specsnap keeps no pdp-container spec\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWeb(t)
			sys := w.sys()
			dir := refreshAll(t, sys)
			changeFiles(t, dir, tc.files)
			if tc.noEntry {
				changeLock(t, dir, func(lock map[string]*lockEntry) {
					delete(lock, "pdp-container")
				})
			}
			sys.sources = sys.sources[:tc.sources]
			w.serve("/pdp/openapi.json", http.StatusOK, readFixture(t, "pdp-container.json"))

			code, output := runSpecsnap(t, sys, "-dir", dir, "-check-pdp", w.server.URL+"/pdp")

			if code != exitDidNotRun || !strings.Contains(output, tc.want) {
				t.Errorf("exit %d, want 2 with %q:\n%s", code, tc.want, output)
			}
			if got := w.hitCount("/pdp/openapi.json"); got != 0 {
				t.Errorf("the PDP's spec was fetched %d times, want none", got)
			}
		})
	}
}

// TestCheckPDPCommittedSnapshot checks -check-pdp with the specs that specsnap keeps and the
// committed snapshots: a PDP that serves pdp-container.json, and runs the image that lock.json
// records for it, passes, also with a slash at the end of its base URL.
func TestCheckPDPCommittedSnapshot(t *testing.T) {
	w := newWeb(t)
	sys := w.sys()
	sys.sources = sources
	snapshot, err := os.ReadFile(filepath.Join(specsDir, "pdp-container.json"))
	if err != nil {
		t.Fatal(err)
	}
	w.serve("/pdp/openapi.json", http.StatusOK, snapshot)
	entry := readLockFile(t, specsDir)["pdp-container"]

	code, output := runSpecsnap(t, sys, "-dir", specsDir, "-check-pdp", w.server.URL+"/pdp/",
		"-image", entry.Image+"@"+entry.Digest)

	if code != exitPassed || !strings.HasPrefix(output, "PASS: ") {
		t.Errorf("exit %d, want 0:\n%s", code, output)
	}
}

// TestFirstDifference checks the line in which two snapshots first differ.
func TestFirstDifference(t *testing.T) {
	for _, tc := range []struct {
		a, b     string
		line     int
		aAt, bAt string
	}{
		{a: "x\n", b: "x\n", line: 0},
		{a: "{\n  \"a\": 1\n}\n", b: "{\n  \"a\": 2\n}\n", line: 2, aAt: `"a": 1`, bAt: `"a": 2`},
		{a: "x\n", b: "x", line: 2, aAt: "", bAt: endOfFile},
		{a: "x", b: "x\ny", line: 2, aAt: endOfFile, bAt: "y"},
	} {
		line, aAt, bAt := firstDifference([]byte(tc.a), []byte(tc.b))
		if line != tc.line || aAt != tc.aAt || bAt != tc.bAt {
			t.Errorf("firstDifference(%q, %q) = %d, %q, %q; want %d, %q, %q", tc.a, tc.b, line,
				aAt, bAt, tc.line, tc.aAt, tc.bAt)
		}
	}
}
