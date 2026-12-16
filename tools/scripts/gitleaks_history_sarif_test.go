package scripts

import (
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// newHistoryRepository makes a repository laid out like this one, with gitleaks-history-sarif.sh
// and tools/binaries.lock, and a commit that holds a Permit API key built when the test runs. It
// links bin/gitleaks to the pinned gitleaks unless withGitleaks is false. It returns the root and
// the key.
func newHistoryRepository(t *testing.T, withGitleaks bool) (root, key string) {
	t.Helper()
	root = t.TempDir()
	linkScripts(t, root, "gitleaks-history-sarif.sh")
	lock, err := os.ReadFile(repositoryFile("tools/binaries.lock"))
	if err != nil {
		t.Fatal(err)
	}
	key = "permit_key_" + rand.Text() + rand.Text()
	writeFiles(t, root, map[string]string{
		"tools/binaries.lock": string(lock), ".gitignore": "/bin/\n",
		"key.go": "const k = \"" + key + "\"\n",
	})
	if withGitleaks {
		linkGitleaks(t, root, gitleaksBinary(t))
	}
	runGit(t, root, "init", "--quiet")
	commitFiles(t, root, nil, "Add the key")
	return root, key
}

// TestGitleaksHistorySARIF runs gitleaks-history-sarif.sh over a repository whose history holds a
// key. Its report must have the key's result and no key value, and it must pass the redaction
// check, which the scheduled workflow runs before it uploads the report.
func TestGitleaksHistorySARIF(t *testing.T) {
	t.Parallel()
	t.Run("the report has the finding and no key value", func(t *testing.T) {
		t.Parallel()
		root, key := newHistoryRepository(t, true)
		out := filepath.Join(t.TempDir(), "history.sarif")
		script := filepath.Join(root, ".github", "scripts", "gitleaks-history-sarif.sh")

		got := runScript(t, root, nil, script, out)

		data, err := os.ReadFile(out)
		if err != nil || got.exit != 0 {
			t.Fatalf("exit %d, report: %v; stdout:\n%s\nstderr:\n%s", got.exit, err, got.stdout,
				got.stderr)
		}
		if strings.Contains(string(data), key) || regexp.MustCompile("permit_key_[A-Za-z0-9]{20,}").
			Match(data) {
			t.Errorf("the report holds the key:\n%s", data)
		}
		var report struct {
			Runs []struct {
				Results []json.RawMessage `json:"results"`
			} `json:"runs"`
		}
		if err := json.Unmarshal(data, &report); err != nil {
			t.Fatalf("the report is not JSON: %v", err)
		}
		if len(report.Runs) != 1 || len(report.Runs[0].Results) != 1 {
			t.Errorf("the report has %d runs, want one run with the key's one result",
				len(report.Runs))
		}
		if check := runScript(t, t.TempDir(), nil, checkSARIFScript(t), out); check.exit != 0 {
			t.Errorf("check-sarif-redacted.sh exit %d on the report:\n%s%s", check.exit,
				check.stdout, check.stderr)
		}
	})

	for _, tt := range []struct {
		name string
		// path is the argument, where "inside" is a path in the clone and "" passes none.
		path     string
		wantText string
	}{
		{name: "no path", path: "", wantText: "usage: gitleaks-history-sarif.sh <file>"},
		{name: "a relative path", path: "history.sarif", wantText: "is not an absolute path"},
		{name: "a path inside the clone", path: "inside", wantText: "is inside the repository"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root, _ := newHistoryRepository(t, true)
			script := filepath.Join(root, ".github", "scripts", "gitleaks-history-sarif.sh")
			var args []string
			switch tt.path {
			case "":
			case "inside":
				args = []string{filepath.Join(root, "history.sarif")}
			default:
				args = []string{tt.path}
			}

			got := runScript(t, root, nil, script, args...)

			if got.exit != 2 || !strings.Contains(got.stdout, tt.wantText) ||
				!strings.Contains(got.stdout, "gitleaks-history-sarif: DID NOT RUN") {
				t.Errorf("exit %d, stdout:\n%s\nwant exit 2 and %q", got.exit, got.stdout,
					tt.wantText)
			}
			if _, err := os.Stat(filepath.Join(root, "history.sarif")); err == nil {
				t.Errorf("the script wrote a report inside the clone")
			}
		})
	}

	t.Run("no gitleaks installed", func(t *testing.T) {
		t.Parallel()
		root, _ := newHistoryRepository(t, false)
		script := filepath.Join(root, ".github", "scripts", "gitleaks-history-sarif.sh")

		got := runScript(t, root, nil, script, filepath.Join(t.TempDir(), "history.sarif"))

		if got.exit != 2 || !strings.Contains(got.stdout, "bin/gitleaks is missing") {
			t.Errorf("exit %d, stdout:\n%s\nwant exit 2 and a missing gitleaks", got.exit,
				got.stdout)
		}
	})

	t.Run("a shallow clone", func(t *testing.T) {
		t.Parallel()
		root, _ := newHistoryRepository(t, true)
		clone := t.TempDir()
		runGit(t, root, "clone", "--quiet", "--depth", "1", "file://"+root, clone)
		linkGitleaks(t, clone, gitleaksBinary(t))
		script := filepath.Join(clone, ".github", "scripts", "gitleaks-history-sarif.sh")

		got := runScript(t, clone, nil, script, filepath.Join(t.TempDir(), "history.sarif"))

		if got.exit != 2 || !strings.Contains(got.stdout, "is a shallow clone") {
			t.Errorf("exit %d, stdout:\n%s\nwant exit 2 and a refusal", got.exit, got.stdout)
		}
	})
}

// TestGitleaksHistorySARIFRules checks that gitleaks-history-sarif.sh gives gitleaks the rules of
// .gitleaks.toml.
func TestGitleaksHistorySARIFRules(t *testing.T) {
	t.Parallel()
	script, err := os.ReadFile(repositoryFile(".github/scripts/gitleaks-history-sarif.sh"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)cat >"\$work/config\.toml" <<'TOML'[^\n]*\n(.*?)\nTOML\n`).
		FindSubmatch(script)
	if m == nil {
		t.Fatal("gitleaks-history-sarif.sh writes no gitleaks configuration")
	}
	committed, err := os.ReadFile(repositoryFile(".gitleaks.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := tomlLines(m[1]), tomlLines(committed); !slices.Equal(got, want) {
		t.Errorf("gitleaks-history-sarif.sh gives gitleaks:\n%s\nwant the lines of .gitleaks.toml:"+
			"\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
