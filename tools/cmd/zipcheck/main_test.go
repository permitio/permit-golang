package main

import (
	"archive/zip"
	"bytes"
	"cmp"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/mod/module"
)

// testLimits are small limits for the fixtures: a per-file cap of 1 KiB and a budget that every
// fixture keeps to unless a test lowers it.
var testLimits = limits{
	fileCap: 1 << 10,
	budget: budget{
		baseline: 1 << 20, measured: "2026-10-14", headroom: 0, reason: "the fixtures",
	},
}

// verdicts is the last line zipcheck prints for each exit code.
var verdicts = map[int]string{
	exitPassed:    "zipcheck: PASS\n",
	exitFailed:    "zipcheck: FAIL\n",
	exitDidNotRun: "zipcheck: DID NOT RUN\n",
}

// validFiles are the files of a repository whose module zip keeps every rule of testLimits. The
// zip leaves out .github/, tools/ and consumer/, which have a go.mod of their own, with the
// workflow, the specification and the image in them. As cmd/go builds a module zip, it holds
// ignored.go, which .gitattributes marks export-ignore, and subst.go as committed, though
// .gitattributes marks it export-subst.
func validFiles() map[string]string {
	return map[string]string{
		".editorconfig":                   "root = true\n",
		".gitattributes":                  "ignored.go export-ignore\nsubst.go export-subst\n",
		".github/go.mod":                  "module example.com/m-ci\n",
		".github/workflows/ci.yml":        "name: CI\n",
		"AGENTS.md":                       "# Agents\n",
		"CHANGELOG.md":                    "# Changelog\n",
		"CODE_OF_CONDUCT.md":              "# Code of conduct\n",
		"CONTRIBUTING.md":                 "# Contributing\n",
		"LICENSE":                         "MIT License\n",
		"MIGRATION.md":                    "# Migration\n",
		"README.md":                       "# m\n",
		"SECURITY.md":                     "# Security\n",
		"_typos.toml":                     "[files]\n",
		"consumer/go.mod":                 "module example.com/consumer\n",
		"consumer/main_test.go":           "package consumer\n",
		"doc.go":                          "// Package m is a module.\npackage m\n",
		"go.mod":                          "module example.com/m/v2\n\ngo 1.26.0\n",
		"go.sum":                          "",
		"ignored.go":                      "package m\n",
		"internal/x/testdata/golden.json": "{}\n",
		"internal/x/x_test.go":            "package x\n",
		"subst.go":                        substGo,
		"testdata/blob.bin":               "\x00\xff binary\n",
		"tools/go.mod":                    "module example.com/m/v2/tools\n",
		"tools/logo.png":                  "\x89PNG\r\n",
		"tools/specs/openapi.json":        "{}\n",
	}
}

// substGo is subst.go of validFiles, with a placeholder that git archive replaces with the
// commit's hash in a file marked export-subst, unless an attribute turns export-subst off.
const substGo = "// Commit $Format:%H$.\npackage m\n"

// validZip lists the files of the module zip of validFiles.
var validZip = []string{
	".editorconfig", ".gitattributes", "AGENTS.md", "CHANGELOG.md", "CODE_OF_CONDUCT.md",
	"CONTRIBUTING.md", "LICENSE", "MIGRATION.md", "README.md", "SECURITY.md", "_typos.toml",
	"doc.go", "go.mod", "go.sum", "ignored.go", "internal/x/testdata/golden.json",
	"internal/x/x_test.go", "subst.go", "testdata/blob.bin",
}

// zipContent returns the content of the file name of the module zip data of version.
func zipContent(t *testing.T, version module.Version, data []byte, name string) string {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	f, err := archive.Open(version.Path + "@" + version.Version + "/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	content, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// gitIn runs git in dir with a fixed author, no user or system configuration and no automatic
// maintenance or gc. A process that keeps the output open after git exits fails the test after
// WaitDelay instead of hanging it.
func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=maintenance.auto", "GIT_CONFIG_VALUE_0=false",
		"GIT_CONFIG_KEY_1=gc.auto", "GIT_CONFIG_VALUE_1=0",
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com")
	cmd.WaitDelay = 30 * time.Second
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
}

// initRepo makes dir a git repository with files, a map from a slash path to its content, in its
// working tree. Nothing is committed yet.
func initRepo(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	gitIn(t, dir, "init", "--quiet", "--initial-branch=main")
	for name, content := range files {
		writeFile(t, filepath.Join(dir, filepath.FromSlash(name)), content)
	}
}

func writeFile(t *testing.T, file, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// commitAll commits every file in the working tree of the repository in dir.
func commitAll(t *testing.T, dir string) {
	t.Helper()
	gitIn(t, dir, "add", "--all")
	gitIn(t, dir, "commit", "--quiet", "--message", "fixture")
}

// committedRepo creates a git repository with files committed, and returns its directory.
func committedRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	initRepo(t, dir, files)
	commitAll(t, dir)
	return dir
}

// shared is the repository that validRepo returns. TestMain makes and removes its directory.
var shared struct {
	dir  string
	once sync.Once
}

func TestMain(m *testing.M) {
	var err error
	if shared.dir, err = os.MkdirTemp("", "zipcheck-test-"); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	_ = os.RemoveAll(shared.dir)
	os.Exit(code)
}

// validRepo returns a repository with validFiles committed, which the tests share and must not
// change. It also has CLAUDE.md, a symbolic link, which a module zip leaves out, and untracked.go,
// which is not committed.
func validRepo(t *testing.T) string {
	t.Helper()
	shared.once.Do(func() {
		initRepo(t, shared.dir, validFiles())
		if err := os.Symlink("AGENTS.md", filepath.Join(shared.dir, "CLAUDE.md")); err != nil {
			t.Fatal(err)
		}
		commitAll(t, shared.dir)
		writeFile(t, filepath.Join(shared.dir, "untracked.go"), "package m\n")
	})
	return shared.dir
}

// runZipcheck runs zipcheck on the repository in dir with lim and the extra arguments, and
// returns its exit code and what it printed on stdout.
func runZipcheck(t *testing.T, dir string, lim limits, args ...string) (int, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	exit := run(t.Context(), append([]string{"-repo", dir}, args...), &stdout, &stderr, lim)
	return exit, stdout.String()
}

// assertResult checks the exit code, that the output holds every part of want, and that it ends
// with the verdict of the exit code.
func assertResult(t *testing.T, exit, wantExit int, output string, want ...string) {
	t.Helper()
	if exit != wantExit {
		t.Errorf("exit = %d, want %d; output:\n%s", exit, wantExit, output)
	}
	for _, part := range want {
		if !strings.Contains(output, part) {
			t.Errorf("output does not hold %q:\n%s", part, output)
		}
	}
	if !strings.HasSuffix(output, verdicts[wantExit]) {
		t.Errorf("output does not end with %q:\n%s", verdicts[wantExit], output)
	}
}

func TestBuildZip(t *testing.T) {
	t.Parallel()
	version, data, err := buildZip(t.Context(), validRepo(t), "")
	if err != nil {
		t.Fatal(err)
	}
	files, err := readZip(version, data)
	if err != nil {
		t.Fatal(err)
	}

	want := module.Version{Path: "example.com/m/v2", Version: "v2.0.0"}
	if version != want {
		t.Errorf("version = %v, want %v", version, want)
	}
	if names := fileNames(files); !slices.Equal(names, validZip) {
		t.Fatalf("the zip holds\n\t%s\nwant\n\t%s", strings.Join(names, "\n\t"),
			strings.Join(validZip, "\n\t"))
	}
	blob := files[slices.Index(validZip, "testdata/blob.bin")]
	if blob.text || blob.size != int64(len("\x00\xff binary\n")) || blob.compressed == 0 {
		t.Errorf("testdata/blob.bin is %+v, want a binary file of 10 bytes", blob)
	}
	if got := zipContent(t, version, data, "subst.go"); got != substGo {
		t.Errorf("subst.go holds %q, want %q as committed: cmd/go turns export-subst off", got,
			substGo)
	}
}

func fileNames(files []zipFile) []string {
	var names []string
	for _, f := range files {
		names = append(names, f.name)
	}
	return names
}

// TestBuildZipIgnoresGitConfiguration checks that no git configuration or attributes that would
// change what git archive prints change the zip, as the module proxy has none. Each kind would
// leave another file out of the zip, so a file that is missing names the kind that zipcheck used.
func TestBuildZipIgnoresGitConfiguration(t *testing.T) {
	version, want, err := buildZip(t.Context(), validRepo(t), "")
	if err != nil {
		t.Fatal(err)
	}
	dir := committedRepo(t, validFiles())
	leaveOut := func(file, name string) {
		t.Helper()
		writeFile(t, file, name+" export-ignore\n")
	}
	home := t.TempDir()
	for variable, name := range map[string]string{
		"GIT_CONFIG_GLOBAL": "LICENSE", "GIT_CONFIG_SYSTEM": "README.md",
	} {
		attributes := filepath.Join(home, variable+".attributes")
		leaveOut(attributes, name)
		writeFile(t, filepath.Join(home, variable),
			fmt.Sprintf("[core]\n\tattributesFile = %q\n", attributes))
		t.Setenv(variable, filepath.Join(home, variable))
	}
	// git reads the user's attributes file when no configuration names one.
	leaveOut(filepath.Join(home, "git", "attributes"), "SECURITY.md")
	t.Setenv("XDG_CONFIG_HOME", home)
	// The repository's info/attributes takes precedence over every .gitattributes.
	leaveOut(filepath.Join(dir, ".git", "info", "attributes"), "CHANGELOG.md")
	// This .gitattributes is not committed.
	leaveOut(filepath.Join(dir, ".gitattributes"), "doc.go")
	// It would end every text line with CRLF.
	gitIn(t, dir, "config", "core.autocrlf", "true")

	_, got, err := buildZip(t.Context(), dir, "")
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(got, want) {
		gotFiles, _ := readZip(version, got)
		wantFiles, _ := readZip(version, want)
		t.Errorf("the zip changed; it holds\n\t%+v\nwant\n\t%+v", gotFiles, wantFiles)
	}
}

func TestRunPasses(t *testing.T) {
	t.Parallel()
	exit, stdout := runZipcheck(t, validRepo(t), testLimits)

	assertResult(t, exit, exitPassed, stdout,
		"zipcheck: example.com/m/v2@v2.0.0: 19 files, ",
		" bytes compressed, of a budget of 1048576 bytes\n"+
			"zipcheck: the 10 largest files, in bytes uncompressed and compressed:\n"+
			"zipcheck:         47 ")
	if strings.Contains(stdout, "FAIL") {
		t.Errorf("output reports a failure:\n%s", stdout)
	}
}

// TestRunFails checks a commit that breaks every rule, and that a file that just keeps to its cap
// breaks none.
func TestRunFails(t *testing.T) {
	t.Parallel()
	files := validFiles()
	delete(files, "tools/go.mod")
	delete(files, "LICENSE")
	maps.Copy(files, map[string]string{
		".blob":                         "a\x00b\n",
		"bad.go":                        "package m // \xff\n",
		"internal/README.md":            "# internal\n",
		"internal/x/testdata/logo.PNG":  "\x89PNG\r\n",
		"testdata/at-the-cap.txt":       strings.Repeat("x", 1024),
		"testdata/over-the-cap.txt":     strings.Repeat("x", 1025),
		"testdata/at-its-exception.txt": strings.Repeat("x", 2048),
		"testdata/over-exception.txt":   strings.Repeat("x", 2049),
		"testdata/openapi.json":         "{}\n",
	})
	lim := limits{
		fileCap: 1024,
		exceptions: []exception{
			{path: "testdata/at-its-exception.txt", maxBytes: 2048, reason: "a fixture"},
			{path: "testdata/over-exception.txt", maxBytes: 2048, reason: "a fixture"},
			{path: "testdata/gone.txt", maxBytes: 2048, reason: "a fixture"},
		},
		budget: budget{baseline: 100, measured: "2026-10-14", headroom: 50, reason: "fixtures"},
	}

	exit, stdout := runZipcheck(t, committedRepo(t, files), lim)

	assertResult(t, exit, exitFailed, stdout,
		"zipcheck: the 10 largest files, in bytes uncompressed and compressed:\n")
	const (
		notText = "not text, as it holds a NUL byte or is not valid UTF-8; only files in " +
			"testdata directories may be binary"
		outOfZip = "tools/ must stay out of the module zip; keep it out with a go.mod of its " +
			"own, as the module proxy ignores export-ignore in .gitattributes"
	)
	want := []string{
		".blob: " + notText,
		"bad.go: " + notText,
		"internal/README.md: not on the allow list of the module zip; CONTRIBUTING.md says what " +
			"the zip may hold",
		"internal/x/testdata/logo.PNG: an image; images stay out of the module zip, so link to " +
			"them from the docs",
		"testdata/openapi.json: an API specification; specifications stay out of the module zip, " +
			"in tools/",
		"testdata/over-exception.txt: 2049 bytes, over the cap of 2048 bytes that its exception " +
			"in limits.go allows; make it smaller, or raise the cap with the reason",
		"testdata/over-the-cap.txt: 1025 bytes, over the per-file cap of 1024 bytes; make it " +
			"smaller, or add an exception for it to limits.go with its own cap and the reason",
		"tools/logo.png: " + outOfZip,
		"tools/logo.png: " + notText,
		"tools/specs/openapi.json: " + outOfZip,
		"LICENSE: not in the zip; pkg.go.dev shows the documentation of a module only when it " +
			"detects a license it allows",
		"testdata/gone.txt: not in the zip, but limits.go has an exception for it; remove the " +
			"exception",
	}
	var got []string
	for line := range strings.Lines(stdout) {
		if problem, ok := strings.CutPrefix(line, "zipcheck: FAIL: "); ok {
			got = append(got, strings.TrimSuffix(problem, "\n"))
		}
	}
	// The size of the zip depends on the compression.
	last := len(got) - 1
	if last < 0 || !strings.HasPrefix(got[last], "the zip, as built for v2.0.0, has ") ||
		!strings.HasSuffix(got[last], " bytes compressed, over the budget of 150: 100 measured on "+
			"2026-10-14 plus 50 of headroom; make it smaller, or raise the budget in limits.go "+
			"with the reason") {
		t.Fatalf("the last problem is not the budget:\n\t%s", strings.Join(got, "\n\t"))
	}
	if !slices.Equal(got[:last], want) {
		t.Errorf("zipcheck found\n\t%s\nwant\n\t%s", strings.Join(got[:last], "\n\t"),
			strings.Join(want, "\n\t"))
	}
}

// TestRunFromASubdirectory checks that zipcheck checks the whole repository from any directory in
// it, a nested module's too, as go -C tools run ./cmd/zipcheck runs it.
func TestRunFromASubdirectory(t *testing.T) {
	t.Parallel()
	dir := validRepo(t)
	_, want := runZipcheck(t, dir, testLimits)

	exit, stdout := runZipcheck(t, filepath.Join(dir, "tools"), testLimits)

	assertResult(t, exit, exitPassed, stdout)
	if stdout != want {
		t.Errorf("zipcheck in tools printed\n%s\nwant what it prints at the root:\n%s", stdout,
			want)
	}
}

// TestRunFailsOnAFileTheZipCannotHold checks that a committed file whose name the module zip
// format rejects is a failure that names the file: the module proxy cannot serve such a commit.
func TestRunFailsOnAFileTheZipCannotHold(t *testing.T) {
	t.Parallel()
	dir := committedRepo(t, map[string]string{
		"go.mod":            "module example.com/m/v2\n",
		"testdata/aux.json": "{}\n", // Windows reserves the name aux.
		"testdata/a:b.txt":  "a\n",
	})

	exit, stdout := runZipcheck(t, dir, testLimits)

	assertResult(t, exit, exitFailed, stdout,
		"zipcheck: FAIL: testdata/a:b.txt: malformed file path \"testdata/a:b.txt\": ",
		"zipcheck: FAIL: testdata/aux.json: malformed file path \"testdata/aux.json\": "+
			"\"aux\" disallowed as path element component on Windows; a module zip cannot hold "+
			"it, so the module proxy cannot serve the commit: rename or remove it\n")
}

func TestRunDidNotRun(t *testing.T) {
	t.Parallel()
	valid, files, noCommit := validRepo(t), t.TempDir(), t.TempDir()
	initRepo(t, noCommit, validFiles())
	zipFile := func(name, content string) []string {
		writeFile(t, filepath.Join(files, name), content)
		return []string{"-zip", filepath.Join(files, name)}
	}
	badLimits := testLimits
	badLimits.fileCap = 0
	tests := []struct {
		name string
		dir  string // valid when it is ""
		args []string
		lim  limits // testLimits when it is empty
		want string
	}{
		{
			name: "a directory that is not a git repository", dir: files,
			want: "git rev-parse --show-toplevel in ",
		},
		{
			name: "a repository without a commit", dir: noCommit,
			want: "git archive HEAD in ",
		},
		{
			name: "a commit without go.mod",
			dir:  committedRepo(t, map[string]string{"doc.go": "package m\n"}),
			want: "the commit has no go.mod at its root,",
		},
		{
			name: "a go.mod without a module path",
			dir:  committedRepo(t, map[string]string{"go.mod": "go 1.26.0\n"}),
			want: "the commit's go.mod names no module path\n",
		},
		{
			name: "a module path that is not valid",
			dir:  committedRepo(t, map[string]string{"go.mod": "module m\n"}),
			want: "building the module zip of m: ",
		},
		{
			name: "an argument", args: []string{"extra"},
			want: "unexpected arguments [\"extra\"]\n",
		},
		{
			name: "an unknown flag", args: []string{"-unknown"},
			want: "flag provided but not defined: -unknown\n",
		},
		{
			name: "limits that are not valid", lim: badLimits,
			want: "the limits in limits.go are not valid: the per-file cap is 0 bytes;",
		},
		{
			name: "-zip with -version", args: []string{"-zip", "m.zip", "-version", "v2.1.0"},
			want: "-zip checks a zip that exists, so it takes neither -version nor -out\n",
		},
		{
			name: "-zip with -out", args: []string{"-zip", "m.zip", "-out", "copy.zip"},
			want: "-zip checks a zip that exists",
		},
		{
			name: "a version of another major version", args: []string{"-version", "v3.0.0"},
			want: "-version v3.0.0 is not a canonical semantic version of example.com/m/v2, such " +
				"as v2.0.0\n",
		},
		{
			name: "a version that is not canonical", args: []string{"-version", "v2.1.0+build"},
			want: "-version v2.1.0+build is not a canonical semantic",
		},
		{
			name: "an -out in a directory that does not exist",
			args: []string{"-out", filepath.Join(files, "missing", "m.zip")},
			want: "open " + filepath.Join(files, "missing", "m.zip"),
		},
		{
			name: "a zip that does not exist",
			args: []string{"-zip", filepath.Join(files, "missing.zip")},
			want: "open " + filepath.Join(files, "missing.zip"),
		},
		{
			name: "a file that is not a zip", args: zipFile("text.zip", "not a zip"),
			want: "reading the module zip " + filepath.Join(files, "text.zip"),
		},
		{
			name: "a zip without files", args: zipFile("empty.zip", zipOf(t)),
			want: "the module zip " + filepath.Join(files, "empty.zip") + " holds no file\n",
		},
		{
			name: "a zip whose first file has no version prefix",
			args: zipFile("bare.zip", zipOf(t, "go.mod")),
			want: "the module zip " + filepath.Join(files, "bare.zip") + " holds go.mod, which " +
				"is not under a <module path>@<version>/ prefix\n",
		},
		{
			name: "a zip under a query instead of a version",
			args: zipFile("latest.zip", zipOf(t, "example.com/m/v2@latest/go.mod")),
			want: "the module zip " + filepath.Join(files, "latest.zip") + " holds " +
				"example.com/m/v2@latest/go.mod, which is not under a ",
		},
		{
			name: "a zip with a file under another version",
			args: zipFile("mixed.zip", zipOf(t, "example.com/m@v1.0.0/go.mod",
				"example.com/m@v1.0.1/a.go")),
			want: "the module zip holds example.com/m@v1.0.1/a.go, which is outside " +
				"example.com/m@v1.0.0/\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			lim := tt.lim
			if lim.budget.reason == "" {
				lim = testLimits
			}

			exit, stdout := runZipcheck(t, cmp.Or(tt.dir, valid), lim, tt.args...)

			assertResult(t, exit, exitDidNotRun, stdout, "zipcheck: DID NOT RUN: "+tt.want)
			if strings.Contains(stdout, "largest") {
				t.Errorf("output lists the largest files of a zip it did not check:\n%s", stdout)
			}
		})
	}
}

func TestReportWithoutFiles(t *testing.T) {
	var stdout bytes.Buffer
	version := module.Version{Path: "example.com/m", Version: "v0.0.0"}

	exit := report(&stdout, version, nil, 22, testLimits)

	assertResult(t, exit, exitDidNotRun, stdout.String(),
		"zipcheck: DID NOT RUN: the zip of example.com/m@v0.0.0 holds no file,")
}

func TestDisallowed(t *testing.T) {
	const (
		notAllowed = "not on the allow list of the module zip; CONTRIBUTING.md says what the " +
			"zip may hold"
		image    = "an image; images stay out of the module zip, so link to them from the docs"
		spec     = "an API specification; specifications stay out of the module zip, in tools/"
		outOfZip = " must stay out of the module zip; keep it out with a go.mod of its own, as " +
			"the module proxy ignores export-ignore in .gitattributes"
	)
	tests := map[string]string{
		"doc.go":                         "",
		"internal/x/x_test.go":           "",
		"openapi.go":                     "",
		"go.mod":                         "",
		"go.sum":                         "",
		"LICENSE":                        "",
		"README.md":                      "",
		"MIGRATION.md":                   "",
		"CHANGELOG.md":                   "",
		"AGENTS.md":                      "",
		"CODE_OF_CONDUCT.md":             "",
		"CONTRIBUTING.md":                "",
		"SECURITY.md":                    "",
		"_typos.toml":                    "",
		".golangci.yml":                  "",
		".github/scripts/vuln.sh":        ".github/" + outOfZip,
		".github/CODEOWNERS":             ".github/" + outOfZip,
		"testdata/api-surface.txt":       "",
		"internal/x/testdata/reply.json": "",
		"testdata":                       notAllowed,
		"mytestdata/a.json":              notAllowed,
		"internal/go.sum":                notAllowed,
		"internal/LICENSE":               notAllowed,
		"internal/.hidden":               notAllowed,
		"docs/guide.md":                  notAllowed,
		"Makefile":                       notAllowed,
		"x.github/a.yml":                 notAllowed,
		".githooks/pre-commit":           notAllowed,
		".gitlab/ci.yml":                 notAllowed,
		"logo.png":                       image,
		"docs/banner.JPEG":               image,
		"testdata/diagram.svg":           image,
		"testdata/openapi.json":          spec,
		"testdata/Swagger.yaml":          spec,
		"testdata/specs/api.json":        spec,
		"specs/api.json":                 spec,
		"tools/main.go":                  "tools/" + outOfZip,
		"consumer/go.sum":                "consumer/" + outOfZip,
		"skills/a/SKILL.md":              "skills/" + outOfZip,
		"tools":                          notAllowed,
		"internal/tools/a.go":            "",
	}
	for _, ext := range []string{
		".avif", ".bmp", ".gif", ".heic", ".ico", ".jpeg", ".jpg", ".png", ".svg", ".tif", ".tiff",
		".webp",
	} {
		tests["testdata/a"+ext] = image
		tests["docs/a"+strings.ToUpper(ext)] = image
	}
	for name, want := range tests {
		if got := disallowed(name); got != want {
			t.Errorf("disallowed(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestValidate(t *testing.T) {
	valid := limits{
		fileCap: 1,
		exceptions: []exception{
			{path: "testdata/a.txt", maxBytes: 2, reason: "a fixture"},
			{path: "b.go", maxBytes: 3, reason: "a fixture"},
		},
		budget: budget{baseline: 1, measured: "2026-10-14", headroom: 0, reason: "fixtures"},
	}
	tests := []struct {
		name   string
		change func(l *limits)
		want   string
	}{
		{
			name:   "a per-file cap of zero",
			change: func(l *limits) { l.fileCap = 0 },
			want:   "the per-file cap is 0 bytes; it must be positive",
		},
		{
			name:   "a baseline of zero",
			change: func(l *limits) { l.budget.baseline = 0 },
			want: "the budget's baseline is 0 bytes and its headroom 0; the baseline must be " +
				"positive and the headroom not negative",
		},
		{
			name:   "a negative headroom",
			change: func(l *limits) { l.budget.headroom = -1 },
			want: "the budget's baseline is 1 bytes and its headroom -1; the baseline must be " +
				"positive and the headroom not negative",
		},
		{
			name:   "a day that does not exist",
			change: func(l *limits) { l.budget.measured = "2026-13-01" },
			want:   `the budget was measured on "2026-13-01", which is not a day written as`,
		},
		{
			name:   "a budget without a reason",
			change: func(l *limits) { l.budget.reason = " " },
			want:   "the budget has no reason",
		},
		{
			name:   "an exception for the module's root",
			change: func(l *limits) { l.exceptions[0].path = "." },
			want:   `the exception for "." does not name a file by its path in the module,`,
		},
		{
			name:   "an exception for a path that is not clean",
			change: func(l *limits) { l.exceptions[0].path = "testdata/../a.txt" },
			want:   `the exception for "testdata/../a.txt" does not name a file`,
		},
		{
			name:   "two exceptions for one file",
			change: func(l *limits) { l.exceptions[1].path = "testdata/a.txt" },
			want:   "two exceptions name testdata/a.txt; keep one",
		},
		{
			name:   "an exception that allows no more than the per-file cap",
			change: func(l *limits) { l.exceptions[0].maxBytes = 1 },
			want: "the exception for testdata/a.txt allows 1 bytes, which is not above the " +
				"per-file cap of 1; remove it",
		},
		{
			name:   "an exception without a reason",
			change: func(l *limits) { l.exceptions[1].reason = "" },
			want:   "the exception for b.go has no reason",
		},
	}
	if err := valid.validate(); err != nil {
		t.Fatalf("validate() of the valid limits = %v, want nil", err)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lim := valid
			lim.exceptions = slices.Clone(valid.exceptions)
			tt.change(&lim)

			err := lim.validate()

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("validate() = %v, want an error that holds %q", err, tt.want)
			}
		})
	}
}

func TestZipLimits(t *testing.T) {
	if err := zipLimits.validate(); err != nil {
		t.Errorf("zipLimits are not valid: %v", err)
	}
}

func TestPrintLargest(t *testing.T) {
	var files []zipFile
	for i := range 11 {
		files = append(files, zipFile{
			name: fmt.Sprintf("f%02d.go", i), size: int64(i % 10), compressed: uint64(i),
		})
	}
	var stdout bytes.Buffer

	printLargest(&stdout, files)

	want := "zipcheck: the 10 largest files, in bytes uncompressed and compressed:\n" +
		"zipcheck:          9          9  f09.go\n" +
		"zipcheck:          8          8  f08.go\n" +
		"zipcheck:          7          7  f07.go\n" +
		"zipcheck:          6          6  f06.go\n" +
		"zipcheck:          5          5  f05.go\n" +
		"zipcheck:          4          4  f04.go\n" +
		"zipcheck:          3          3  f03.go\n" +
		"zipcheck:          2          2  f02.go\n" +
		"zipcheck:          1          1  f01.go\n" +
		"zipcheck:          0          0  f00.go\n"
	if stdout.String() != want {
		t.Errorf("printLargest printed\n%s\nwant\n%s", stdout.String(), want)
	}

	stdout.Reset()
	printLargest(&stdout, files[:2])

	want = "zipcheck: the 2 largest files, in bytes uncompressed and compressed:\n" +
		"zipcheck:          1          1  f01.go\n" +
		"zipcheck:          0          0  f00.go\n"
	if stdout.String() != want {
		t.Errorf("printLargest of two files printed\n%s\nwant\n%s", stdout.String(), want)
	}
}

// zipOf returns a zip that holds an empty file under each of the names, in their order.
func zipOf(t *testing.T, names ...string) string {
	t.Helper()
	var data strings.Builder
	w := zip.NewWriter(&data)
	for _, name := range names {
		if _, err := w.Create(name); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return data.String()
}

// readZip sorts the files by name, and fails on bytes that are not a zip.
func TestReadZip(t *testing.T) {
	version := module.Version{Path: "example.com/m", Version: "v0.0.0"}
	data := zipOf(t, "example.com/m@v0.0.0/b.go", "example.com/m@v0.0.0/a.go")
	files, err := readZip(version, []byte(data))
	if want := []string{"a.go", "b.go"}; err != nil || !slices.Equal(fileNames(files), want) {
		t.Errorf("readZip() = %v, %v, want %v", fileNames(files), err, want)
	}
	_, err = readZip(version, []byte("not a zip"))
	if err == nil || !strings.HasPrefix(err.Error(), "reading the module zip: ") {
		t.Errorf("readZip() of bytes that are not a zip = %v, want a read error", err)
	}
}

func TestZipVersion(t *testing.T) {
	tests := map[string]string{
		"example.com/m":    "v0.0.0",
		"example.com/m/v2": "v2.0.0",
		"example.com/m/v3": "v3.0.0",
		"gopkg.in/yaml.v3": "v3.0.0",
	}
	for modulePath, want := range tests {
		if got := zipVersion(modulePath); got != want {
			t.Errorf("zipVersion(%q) = %q, want %q", modulePath, got, want)
		}
	}
}
