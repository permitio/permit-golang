package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	// pinnedDigest and newDigest are made-up image digests.
	pinnedDigest = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	newDigest    = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	pinnedImage  = "permitio/pdp-v2:0.9.16@" + pinnedDigest
	// containerNote is the note the tests record for the container PDP's spec.
	containerNote = "saved from a test container"
)

// now is the clock of the tests: late on 2026-10-11 in New York, already 2026-10-12 in UTC.
var now = time.Date(2026, 10, 11, 23, 30, 0, 0, time.FixedZone("EDT", -4*60*60))

// reply is what the fake web answers on a path.
type reply struct {
	status int
	body   []byte
}

// web is an httptest server that stands in for the published specs and Docker Hub.
type web struct {
	server  *httptest.Server
	mu      sync.Mutex
	replies map[string]reply
	hits    map[string]int
}

// newWeb starts a web that serves the fixtures and a Docker Hub whose latest is the pinned image.
func newWeb(t *testing.T) *web {
	t.Helper()
	w := &web{replies: map[string]reply{}, hits: map[string]int{}}
	w.server = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.hits[r.URL.Path]++
		if r.Method != http.MethodGet || r.Header.Get("Accept") != "application/json" {
			t.Errorf("request %s %s with Accept %q, want GET with application/json", r.Method,
				r.URL, r.Header.Get("Accept"))
		}
		if r.URL.Path == "/hub" && r.URL.RawQuery != "page_size=100&ordering=last_updated" {
			t.Errorf("Docker Hub query = %q", r.URL.RawQuery)
		}
		got, ok := w.replies[r.URL.Path]
		if !ok {
			http.NotFound(rw, r)
			return
		}
		rw.WriteHeader(got.status)
		_, _ = rw.Write(got.body)
	}))
	t.Cleanup(w.server.Close)
	w.serve("/control-plane", http.StatusOK, readFixture(t, "control-plane.json"))
	w.serve("/pdp-cloud", http.StatusOK, readFixture(t, "pdp-cloud.json"))
	w.serve("/hub", http.StatusOK, hubReply(t, map[string]string{
		"0.9.17-rc1": newDigest, "latest": pinnedDigest, "0.9.16": pinnedDigest,
	}))
	return w
}

// serve sets the reply on a path.
func (w *web) serve(path string, status int, body []byte) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.replies[path] = reply{status: status, body: body}
}

// hitCount returns the number of requests on a path.
func (w *web) hitCount(path string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.hits[path]
}

// sys returns a system whose specs and Docker Hub are on the web.
func (w *web) sys() system {
	return system{
		sources: []source{
			{
				name: "control-plane", url: w.server.URL + "/control-plane", minOperations: 3,
				patches: controlPlanePatches,
			},
			{name: "pdp-cloud", url: w.server.URL + "/pdp-cloud", minOperations: 1},
			{name: "pdp-container", minOperations: 2},
		},
		hubURL:  w.server.URL + "/hub?page_size=100&ordering=last_updated",
		client:  w.server.Client(),
		maxBody: 1 << 20,
		now:     func() time.Time { return now },
	}
}

// hubReply returns Docker Hub's tag list with the tags and digests, in no particular order.
func hubReply(t *testing.T, tags map[string]string) []byte {
	t.Helper()
	type tag struct {
		Name   string `json:"name"`
		Digest string `json:"digest"`
	}
	list := struct {
		Count   int   `json:"count"`
		Results []tag `json:"results"`
	}{Count: len(tags)}
	for name, digest := range tags {
		list.Results = append(list.Results, tag{Name: name, Digest: digest})
	}
	data, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// runSpecsnap runs specsnap and returns its exit code and output.
func runSpecsnap(t *testing.T, sys system, args ...string) (int, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(t.Context(), args, &stdout, &stderr, sys)
	return code, stdout.String() + stderr.String()
}

// lastLine returns the last line of the output, the verdict.
func lastLine(output string) string {
	lines := strings.Split(strings.TrimRight(output, "\n"), "\n")
	return lines[len(lines)-1]
}

// writeFile writes a file in dir and returns its path.
func writeFile(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// refreshAll writes the three snapshots into a new directory and returns it.
func refreshAll(t *testing.T, sys system) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"-dir", dir, "-refresh", "control-plane"},
		{"-dir", dir, "-refresh", "pdp-cloud", "-fetched", "2026-10-01"},
		{
			"-dir", dir, "-refresh", "pdp-container", "-image", pinnedImage, "-fetched",
			"2026-09-30", "-note", containerNote, "-from",
			filepath.Join("testdata", "pdp-container.json"),
		},
	} {
		if code, out := runSpecsnap(t, sys, args...); code != exitPassed {
			t.Fatalf("specsnap %q exited %d:\n%s", args, code, out)
		}
	}
	return dir
}

// readLockFile reads the lock in dir.
func readLockFile(t *testing.T, dir string) map[string]lockEntry {
	t.Helper()
	lock, err := readLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	return lock
}

// changeLock applies change to the entries of the lock in dir.
func changeLock(t *testing.T, dir string, change func(lock map[string]*lockEntry)) {
	t.Helper()
	entries := map[string]*lockEntry{}
	for name, entry := range readLockFile(t, dir) {
		entries[name] = &entry
	}
	change(entries)
	lock := map[string]lockEntry{}
	for name, entry := range entries {
		lock[name] = *entry
	}
	data, err := encodeLock(lock)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, lockFile, data)
}

// changeFiles writes files, by name, in dir, and removes the ones with an empty content.
func changeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		if content != "" {
			writeFile(t, dir, name, []byte(content))
		} else if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRefresh(t *testing.T) {
	w := newWeb(t)
	sys := w.sys()
	dir := t.TempDir()
	code, out := runSpecsnap(t, sys, "-dir", dir, "-refresh", "control-plane")
	if code != exitPassed {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if w.hitCount("/control-plane") != 1 {
		t.Errorf("the spec was fetched %d times, want 1", w.hitCount("/control-plane"))
	}
	doc := mustParse(t, readFixture(t, "control-plane.json"))
	if _, err := prefix(doc, controlPlanePatches); err != nil {
		t.Fatal(err)
	}
	want := mustCanonical(t, doc)
	got, err := os.ReadFile(filepath.Join(dir, "control-plane.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("control-plane.json is not the pre-fixed canonical spec:\n%s", got)
	}
	wantEntry := lockEntry{
		File:         "control-plane.json",
		URL:          w.server.URL + "/control-plane",
		Fetched:      "2026-10-12",
		SourceSHA256: sha256Hex(readFixture(t, "control-plane.json")),
		SHA256:       sha256Hex(want),
		Operations:   3,
	}
	if lock := readLockFile(t, dir); !reflect.DeepEqual(lock,
		map[string]lockEntry{"control-plane": wantEntry}) {
		t.Errorf("lock.json = %+v, want only %+v", lock, wantEntry)
	}
	for _, line := range []string{
		`control-plane: pre-fix "repeated Bulk Operations tag": fixed 1 place`,
		"PASS: wrote " + filepath.Join(dir, "control-plane.json") + ": 3 operations, sha256 " +
			wantEntry.SHA256,
	} {
		if !strings.Contains(out, line+"\n") {
			t.Errorf("output lacks %q:\n%s", line, out)
		}
	}
}

// TestRefreshKeepsTheOtherEntries checks the lock after three refreshes, and that a refresh from
// a file records the URL, the day given and the note.
func TestRefreshKeepsTheOtherEntries(t *testing.T) {
	w := newWeb(t)
	sys := w.sys()
	dir := refreshAll(t, sys)
	cloudFile := writeFile(t, t.TempDir(), "cloud.json", readFixture(t, "pdp-cloud.json"))
	code, out := runSpecsnap(t, sys, "-dir", dir, "-refresh", "pdp-cloud", "-from", cloudFile,
		"-fetched", "2026-10-02", "-note", "from a file")
	if code != exitPassed {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if w.hitCount("/pdp-cloud") != 1 {
		t.Errorf("the cloud spec was fetched %d times, want once, by refreshAll",
			w.hitCount("/pdp-cloud"))
	}
	lock := readLockFile(t, dir)
	if len(lock) != 3 {
		t.Fatalf("lock.json has %d entries, want 3: %+v", len(lock), lock)
	}
	cloud := lock["pdp-cloud"]
	if cloud.URL != w.server.URL+"/pdp-cloud" || cloud.Fetched != "2026-10-02" ||
		cloud.Note != "from a file" || cloud.Image != "" || cloud.Digest != "" {
		t.Errorf("pdp-cloud entry = %+v", cloud)
	}
	container := lock["pdp-container"]
	wantContainer := lockEntry{
		File:         "pdp-container.json",
		Image:        "permitio/pdp-v2:0.9.16",
		Digest:       pinnedDigest,
		Note:         containerNote,
		Fetched:      "2026-09-30",
		SourceSHA256: sha256Hex(readFixture(t, "pdp-container.json")),
		SHA256:       container.SHA256,
		Operations:   2,
	}
	if container != wantContainer {
		t.Errorf("pdp-container entry = %+v, want %+v", container, wantContainer)
	}
	if code, out := runSpecsnap(t, sys, "-dir", dir, "-verify"); code != exitPassed {
		t.Errorf("-verify after the refreshes exited %d:\n%s", code, out)
	}
	names := slices.Sorted(maps.Keys(dirContents(t, dir)))
	if want := []string{
		"control-plane.json", lockFile, "pdp-cloud.json", "pdp-container.json",
	}; !slices.Equal(names, want) {
		t.Errorf("the refreshes left %q, want %q", names, want)
	}
	data, err := os.ReadFile(filepath.Join(dir, lockFile))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasSuffix(data, []byte("}\n")) || !bytes.HasPrefix(data,
		[]byte("{\n  \"control-plane\": {\n    \"file\": \"control-plane.json\",\n")) {
		t.Errorf("lock.json is not indented by two spaces with its keys in order:\n%s", data)
	}
}

// TestRefreshDidNotRun checks the refreshes that cannot write a snapshot: they exit 2, or 1
// for a pre-fix patch that is no longer needed, and write nothing.
func TestRefreshDidNotRun(t *testing.T) {
	fixtureDoc := string(readFixture(t, "control-plane.json"))
	oneTag := strings.Replace(fixtureDoc,
		",\n    {\"name\": \"Bulk Operations\", \"description\": \"None\"}\n  ]", "\n  ]", 1)
	if oneTag == fixtureDoc {
		t.Fatal("the fixture has no second tag to remove")
	}
	for _, tc := range []struct {
		name   string
		status int
		body   string
		from   string
		code   int
		want   string
	}{
		{
			name: "server error", status: http.StatusInternalServerError, body: fixtureDoc,
			code: exitDidNotRun, want: "/control-plane: HTTP 500",
		},
		{
			name: "cut short", status: http.StatusOK, body: fixtureDoc[:len(fixtureDoc)/2],
			code: exitDidNotRun,
			want: "DID NOT RUN: the control-plane spec: it is not a JSON object: unexpected EOF",
		},
		{
			name: "more data", status: http.StatusOK, body: fixtureDoc + "{}",
			code: exitDidNotRun, want: "it has more data after its JSON object",
		},
		{
			name: "too few operations", status: http.StatusOK,
			body: `{"openapi": "3.1.0", "paths": {"/a": {"get": {}, "post": {}}}}`,
			code: exitDidNotRun,
			want: "DID NOT RUN: the control-plane spec: it has 2 operations, and a complete " +
				"control-plane spec has at least 3: it is cut short",
		},
		{
			name: "fix no longer needed", status: http.StatusOK, body: oneTag,
			code: exitFailed,
			want: `FAIL: the control-plane spec: pre-fix "repeated Bulk Operations tag": fix ` +
				"no longer needed",
		},
		{
			name: "missing file", from: "testdata/no-such-file.json",
			code: exitDidNotRun, want: "DID NOT RUN: reading the control-plane spec: open ",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWeb(t)
			w.serve("/control-plane", tc.status, []byte(tc.body))
			dir := t.TempDir()
			args := []string{"-dir", dir, "-refresh", "control-plane"}
			if tc.from != "" {
				args = append(args, "-from", tc.from)
			}
			code, out := runSpecsnap(t, w.sys(), args...)
			if code != tc.code || !strings.Contains(lastLine(out), tc.want) {
				t.Errorf("exit %d, want %d, with a last line containing %q:\n%s", code, tc.code,
					tc.want, out)
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 0 {
				t.Errorf("the refresh wrote %d files", len(entries))
			}
		})
	}
}

// TestRefreshCannotWrite checks a refresh of a snapshot that changed, in a directory whose lock or
// files are unusable: it exits 2 and changes nothing, and fetches nothing when it cannot read the
// lock.
func TestRefreshCannotWrite(t *testing.T) {
	for _, tc := range []struct {
		name string
		// dir is the directory to refresh, in the one that holds the snapshots.
		dir string
		// lock is the content of lock.json, unless it is "".
		lock string
		// blocked is the name that a directory takes, unless it is "".
		blocked string
		fetches int
		want    string
	}{
		{
			name: "bad lock", lock: `{"control-plane": {"file": 1}}`,
			want: "DID NOT RUN: parsing lock.json: json: ",
		},
		{
			name: "lock is null", lock: "null\n",
			want: "DID NOT RUN: parsing lock.json: it is not a JSON object",
		},
		{name: "lock is a directory", blocked: lockFile, want: "DID NOT RUN: reading lock.json"},
		{
			name: "no directory", dir: "missing", fetches: 1,
			want: "DID NOT RUN: writing pdp-cloud.json",
		},
		{
			name: "lock cannot be written", blocked: lockFile + ".tmp", fetches: 1,
			want: "DID NOT RUN: writing lock.json",
		},
		{
			name: "snapshot cannot be replaced", blocked: "pdp-cloud.json", fetches: 1,
			want: "DID NOT RUN: writing pdp-cloud.json",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWeb(t)
			dir := refreshAll(t, w.sys())
			fetched := w.hitCount("/pdp-cloud")
			w.serve("/pdp-cloud", http.StatusOK, bytes.Replace(readFixture(t, "pdp-cloud.json"),
				[]byte("allowed"), []byte("denied"), 1))
			if tc.lock != "" {
				writeFile(t, dir, lockFile, []byte(tc.lock))
			}
			if tc.blocked != "" {
				name := filepath.Join(dir, tc.blocked)
				if err := errors.Join(os.RemoveAll(name), os.Mkdir(name, 0o750)); err != nil {
					t.Fatal(err)
				}
			}
			before := dirContents(t, dir)
			code, out := runSpecsnap(t, w.sys(), "-dir", filepath.Join(dir, tc.dir), "-refresh",
				"pdp-cloud")
			if code != exitDidNotRun || !strings.Contains(out, tc.want) {
				t.Errorf("exit %d, want 2 and %q:\n%s", code, tc.want, out)
			}
			if after := dirContents(t, dir); !maps.Equal(after, before) {
				t.Errorf("the refresh left %q, want %q", after, before)
			}
			if got := w.hitCount("/pdp-cloud") - fetched; got != tc.fetches {
				t.Errorf("the spec was fetched %d times, want %d", got, tc.fetches)
			}
		})
	}
}

// dirContents returns the content of each file in dir by name, and "directory" for each
// directory in it.
func dirContents(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	contents := map[string]string{}
	for _, entry := range entries {
		if entry.IsDir() {
			contents[entry.Name()] = "directory"
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		contents[entry.Name()] = string(data)
	}
	return contents
}

// TestVerify checks -verify on snapshots that match and, one change at a time, on snapshots or
// a lock that do not.
func TestVerify(t *testing.T) {
	w := newWeb(t)
	sys := w.sys()
	// record makes the lock's entry of the cloud PDP's spec match a snapshot with data.
	record := func(data string, operations int) func(map[string]*lockEntry) {
		return func(lock map[string]*lockEntry) {
			lock["pdp-cloud"].SHA256 = sha256Hex([]byte(data))
			lock["pdp-cloud"].Operations = operations
		}
	}
	const notCanonical = `{"paths": {"/allowed": {"post": {}}}}` + "\n"
	for _, tc := range []struct {
		name string
		// files are the changes to the directory, as changeFiles takes them.
		files map[string]string
		// lock changes the lock, unless it is nil.
		lock func(lock map[string]*lockEntry)
		code int
		want []string
	}{
		{
			name: "match", code: exitPassed,
			want: []string{
				"control-plane: PASS: matches lock.json", "pdp-container: PASS: matches lock.json",
				"PASS: the 3 snapshots match lock.json",
			},
		},
		{
			name:  "a snapshot changed by hand",
			files: map[string]string{"pdp-cloud.json": "{}\n"},
			code:  exitFailed,
			want: []string{
				"pdp-cloud: FAIL: pdp-cloud.json has sha256 ",
				"refresh it with specsnap -refresh, never by hand",
				"control-plane: PASS", "FAIL: failed for pdp-cloud",
			},
		},
		{
			name: "operations in the lock",
			lock: func(lock map[string]*lockEntry) { lock["control-plane"].Operations = 4 },
			code: exitFailed,
			want: []string{"control-plane: FAIL: control-plane.json has 3 operations, and " +
				"lock.json records 4"},
		},
		{
			name:  "not canonical",
			files: map[string]string{"pdp-cloud.json": notCanonical},
			lock:  record(notCanonical, 1),
			code:  exitFailed,
			want:  []string{"pdp-cloud: FAIL: pdp-cloud.json is not in canonical form"},
		},
		{
			name:  "a snapshot with too few operations",
			files: map[string]string{"pdp-cloud.json": "{}\n"},
			lock:  record("{}\n", 0),
			code:  exitDidNotRun,
			want: []string{
				"pdp-cloud: DID NOT RUN: pdp-cloud.json has 0 operations, and a complete " +
					"pdp-cloud spec has at least 1",
				"DID NOT RUN: did not complete for pdp-cloud",
			},
		},
		{
			name:  "a snapshot that is not JSON",
			files: map[string]string{"pdp-cloud.json": "not json\n"},
			lock:  record("not json\n", 0),
			code:  exitDidNotRun,
			want:  []string{"pdp-cloud: DID NOT RUN: parsing pdp-cloud.json: it is not a JSON"},
		},
		{
			name:  "a missing snapshot and a changed one",
			files: map[string]string{"control-plane.json": "", "pdp-cloud.json": "{}\n"},
			code:  exitDidNotRun,
			want: []string{
				"control-plane: DID NOT RUN: reading the snapshot: open ",
				"DID NOT RUN: did not complete for control-plane; failed for pdp-cloud",
			},
		},
		{
			name: "the lock names another file",
			lock: func(lock map[string]*lockEntry) { lock["pdp-cloud"].File = "x.json" },
			code: exitDidNotRun,
			want: []string{`pdp-cloud: DID NOT RUN: lock.json names the file "x.json", not ` +
				`"pdp-cloud.json"`},
		},
		{
			name: "the lock has no entry for a spec",
			lock: func(lock map[string]*lockEntry) { delete(lock, "pdp-cloud") },
			code: exitDidNotRun,
			want: []string{"DID NOT RUN: lock.json has no entry for pdp-cloud: write it with " +
				"specsnap -refresh pdp-cloud"},
		},
		{
			name: "the lock has an entry for an unknown spec",
			lock: func(lock map[string]*lockEntry) { lock["pdp-edge"] = lock["pdp-cloud"] },
			code: exitDidNotRun,
			want: []string{`DID NOT RUN: lock.json has an entry for "pdp-edge", which is not ` +
				"one of control-plane, pdp-cloud, pdp-container"},
		},
		{
			name:  "the lock has an unknown field",
			files: map[string]string{lockFile: `{"pdp-cloud": {"files": "x"}}`},
			code:  exitDidNotRun,
			want:  []string{`DID NOT RUN: parsing lock.json: json: unknown field "files"`},
		},
		{
			name:  "the lock has more data after its object",
			files: map[string]string{lockFile: "{}\n{}\n"},
			code:  exitDidNotRun,
			want:  []string{"DID NOT RUN: parsing lock.json: it has more data after its JSON"},
		},
		{
			name:  "no lock",
			files: map[string]string{lockFile: ""},
			code:  exitDidNotRun,
			want:  []string{"DID NOT RUN: reading lock.json: open "},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := refreshAll(t, sys)
			changeFiles(t, dir, tc.files)
			if tc.lock != nil {
				changeLock(t, dir, tc.lock)
			}
			code, out := runSpecsnap(t, sys, "-verify", "-dir", dir)
			wantOutput(t, code, out, tc.code, tc.want)
		})
	}
}

// wantOutput checks the exit code of a run, that its output holds each of want, and that the last
// line is the verdict of the exit code.
func wantOutput(t *testing.T, code int, out string, wantCode int, want []string) {
	t.Helper()
	if code != wantCode {
		t.Errorf("exit %d, want %d:\n%s", code, wantCode, out)
	}
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("output lacks %q:\n%s", w, out)
		}
	}
	if !strings.HasPrefix(lastLine(out), verdictWord(wantCode)+": ") {
		t.Errorf("the last line is not the verdict %s:\n%s", verdictWord(wantCode), out)
	}
}

// TestBadArgs checks the command lines that specsnap does not run.
func TestBadArgs(t *testing.T) {
	const (
		pdp        = "http://127.0.0.1:7766"
		notAPDP    = "is not the base URL of a PDP"
		notADay    = "is not a day as YYYY-MM-DD"
		notAnImage = "is not permitio/pdp-v2:<tag>@sha256:<64 hex digits>"
	)
	sys := newWeb(t).sys()
	container := func(image string) []string {
		return []string{"-refresh", "pdp-container", "-from", "x", "-image", image}
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "give exactly one of -refresh, -verify, -check-live and -check-pdp"},
		{[]string{"-verify", "-check-live"}, "give exactly one of"},
		{[]string{"-verify", "extra"}, `unexpected arguments ["extra"]`},
		{[]string{"-no-such-flag"}, "flag provided but not defined: -no-such-flag"},
		{[]string{"-verify", "-from", "x", "-note", "y"}, "-verify does not take -from, -note"},
		{[]string{"-check-live", "-image", pinnedImage}, "-check-live does not take -image"},
		{[]string{"-refresh", "pdp-cloud", "-out", "x"}, "-refresh does not take -out"},
		{[]string{"-check-pdp", pdp, "-out", "x"}, "-check-pdp does not take -out"},
		{[]string{"-verify", "-dir", ""}, "-dir is empty"},
		{
			[]string{"-refresh", "pdp-edge"},
			`-refresh "pdp-edge" is not one of control-plane, pdp-cloud, pdp-container`,
		},
		{
			[]string{"-refresh", "pdp-container", "-image", pinnedImage},
			"-refresh pdp-container needs -from, the spec saved from the container's " +
				"GET /openapi.json, and -image",
		},
		{[]string{"-refresh", "pdp-container", "-from", "x.json"}, "needs -from"},
		{container("permitio/pdp-v2:0.9.16"), `-image "permitio/pdp-v2:0.9.16" ` + notAnImage},
		{container("permitio/pdp:0.9.16@" + pinnedDigest), notAnImage},
		{container(pinnedImage + "0"), notAnImage},
		{container("x" + pinnedImage), notAnImage},
		{
			[]string{"-refresh", "control-plane", "-image", pinnedImage},
			"-image is only for the container PDP's spec, not control-plane",
		},
		{[]string{"-refresh", "pdp-cloud", "-note", "two\nlines"}, "-note must be one line"},
		{[]string{"-refresh", "pdp-cloud", "-note", "a\rb"}, "-note must be one line"},
		{
			[]string{"-refresh", "pdp-cloud", "-fetched", "2026-02-30"},
			`-fetched "2026-02-30" ` + notADay,
		},
		{[]string{"-check-pdp", "127.0.0.1:7766"}, `-check-pdp "127.0.0.1:7766" ` + notAPDP},
		{[]string{"-check-pdp", "ftp://127.0.0.1"}, notAPDP},
		{[]string{"-check-pdp", "http://"}, notAPDP},
		{[]string{"-check-pdp", pdp + "?x=1"}, notAPDP},
		{[]string{"-check-pdp", pdp + "#x"}, notAPDP},
		{[]string{"-check-pdp", "http://u:p@127.0.0.1:7766"}, notAPDP},
		{[]string{"-check-pdp", "http://[::1"}, notAPDP},
		{[]string{"-check-pdp", pdp, "-image", "permitio/pdp-v2:0.9.16"}, notAnImage},
	} {
		code, out := runSpecsnap(t, sys, tc.args...)
		if code != exitDidNotRun || !strings.Contains(out, "DID NOT RUN: ") ||
			!strings.Contains(out, tc.want) {
			t.Errorf("specsnap %q: exit %d, want 2 and %q:\n%s", tc.args, code, tc.want, out)
		}
	}
}
