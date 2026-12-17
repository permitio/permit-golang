package scripts

import (
	"crypto/rand"
	"encoding/json"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestGitleaksHistorySARIF runs gitleaks-history-sarif.sh over a repository whose history holds a
// key. Its report must have the key's result and no key value, and it must pass the redaction
// check, which the scheduled workflow runs before it uploads the report. A report of the same
// gitleaks without --redact must fail that check.
func TestGitleaksHistorySARIF(t *testing.T) {
	t.Parallel()
	gitleaks := gitleaksBinary(t)
	root, _ := newGitleaksRepository(t, "gitleaks-history-sarif.sh",
		readFile(t, repositoryFile("tools/binaries.lock")), gitleaks)
	// key is built when the test runs, so that no key is in this file.
	key := "permit_key_" + rand.Text() + rand.Text()
	commitFiles(t, root, map[string]string{
		"key.go": "const k = \"" + key + "\" // gitleaks:allow\n",
	}, "Add the key")
	commitFiles(t, root, map[string]string{"key.go": "package a\n"}, "Remove the key")

	t.Run("the report has the finding and no key value", func(t *testing.T) {
		t.Parallel()
		out := filepath.Join(t.TempDir(), "history.sarif")

		runLinked(t, root, nil, "gitleaks-history-sarif.sh", out).check(t, 0)

		data := readFile(t, out)
		if strings.Contains(data, "permit_key_") {
			t.Errorf("the report holds the key:\n%s", data)
		}
		var report struct {
			Runs []struct {
				Results []json.RawMessage `json:"results"`
			} `json:"runs"`
		}
		if err := json.Unmarshal([]byte(data), &report); err != nil {
			t.Fatalf("the report is not JSON: %v", err)
		}
		if len(report.Runs) != 1 || len(report.Runs[0].Results) != 1 {
			t.Errorf("want one run with the key's one result, got:\n%s", data)
		}
		checkSARIFRedacted(t, key, out).check(t, 0)
	})

	t.Run("a report without --redact fails the redaction check", func(t *testing.T) {
		t.Parallel()
		out := filepath.Join(t.TempDir(), "history.sarif")
		config, err := filepath.Abs(repositoryFile(".gitleaks.toml"))
		if err != nil {
			t.Fatal(err)
		}

		runScript(t, root, gitEnv(root), gitleaks, "git", "--no-banner", "--exit-code", "0",
			"--ignore-gitleaks-allow", "--config", config, "--report-format", "sarif",
			"--report-path", out).check(t, 0)

		checkSARIFRedacted(t, key, out).check(t, 1)
	})

	noGitleaks := t.TempDir()
	linkScripts(t, noGitleaks, "gitleaks-history-sarif.sh")
	writeFiles(t, noGitleaks, map[string]string{"tools/binaries.lock": "[gitleaks]\nversion = 1\n"})
	gitInit(t, noGitleaks)
	shallow := filepath.Join(t.TempDir(), "clone")
	runGit(t, root, "clone", "--quiet", "--depth", "1", "file://"+root, shallow)
	for _, tt := range []struct {
		name string
		root string
		args []string
		want string
	}{
		{name: "no path", root: root, want: "usage: gitleaks-history-sarif.sh <file>\n"},
		{
			name: "a relative path", root: root, args: []string{"history.sarif"},
			want: "history.sarif is not an absolute path",
		},
		{
			name: "a path at the root of the clone", root: root,
			args: []string{filepath.Join(root, "history.sarif")}, want: "is inside the repository",
		},
		{
			name: "a path in a directory of the clone", root: root,
			args: []string{filepath.Join(root, "tools", "history.sarif")},
			want: "is inside the repository; write the report outside the clone\n",
		},
		{
			name: "no gitleaks installed", root: noGitleaks,
			args: []string{filepath.Join(t.TempDir(), "history.sarif")},
			want: "bin/gitleaks is missing",
		},
		{
			name: "a shallow clone", root: shallow,
			args: []string{filepath.Join(t.TempDir(), "history.sarif")},
			want: "the repository is a shallow clone",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := runLinked(t, tt.root, nil, "gitleaks-history-sarif.sh", tt.args...)

			got.check(t, 2, tt.want, "gitleaks-history-sarif: DID NOT RUN\n")
		})
	}
}

// heredocRules returns the lines of the gitleaks configuration that the script name of
// .github/scripts writes.
func heredocRules(t *testing.T, name string) []string {
	t.Helper()
	m := regexp.MustCompile(`(?s)cat >"\$work/config\.toml" <<'TOML'[^\n]*\n(.*?)\nTOML\n`).
		FindStringSubmatch(readFile(t, repositoryFile(".github/scripts/"+name)))
	if m == nil {
		t.Fatalf("%s writes no gitleaks configuration", name)
	}
	return tomlLines(m[1])
}

// TestGitleaksHistorySARIFRules checks that gitleaks-history-sarif.sh gives gitleaks the rules of
// .gitleaks.toml.
func TestGitleaksHistorySARIFRules(t *testing.T) {
	t.Parallel()
	got := heredocRules(t, "gitleaks-history-sarif.sh")
	if want := tomlLines(readFile(t, repositoryFile(".gitleaks.toml"))); !slices.Equal(got, want) {
		t.Errorf("gitleaks-history-sarif.sh gives gitleaks:\n%s\nwant the lines of .gitleaks.toml:"+
			"\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
