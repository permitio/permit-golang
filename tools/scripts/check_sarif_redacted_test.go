package scripts

import (
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sarifResult is one result of a SARIF report, with the region snippet and message that the
// redaction check reads.
type sarifResult struct {
	message, snippet string
}

// sarifReport returns a SARIF report of one run with the results given, in the shape gitleaks
// writes them.
func sarifReport(t *testing.T, results ...sarifResult) string {
	t.Helper()
	var list []map[string]any
	for _, r := range results {
		list = append(list, map[string]any{
			"ruleId":  "permit-api-key",
			"message": map[string]any{"text": r.message},
			"locations": []any{map[string]any{"physicalLocation": map[string]any{
				"artifactLocation": map[string]any{"uri": "key.go"},
				"region": map[string]any{
					"startLine": 1,
					"snippet":   map[string]any{"text": r.snippet},
				},
			}}},
		})
	}
	report := map[string]any{
		"version": "2.1.0",
		"runs": []any{map[string]any{
			"tool":    map[string]any{"driver": map[string]any{"name": "gitleaks"}},
			"results": list,
		}},
	}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// checkSARIFScript returns the absolute path of check-sarif-redacted.sh, which runScript needs
// because it runs the script in another directory.
func checkSARIFScript(t *testing.T) string {
	t.Helper()
	path, err := filepath.Abs(repositoryFile(".github/scripts/check-sarif-redacted.sh"))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// writeSARIF writes the report to a file in a new directory and returns its path.
func writeSARIF(t *testing.T, report string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "history.sarif")
	if err := os.WriteFile(path, []byte(report), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// checkSARIFRedacted runs check-sarif-redacted.sh on the file, and fails the test when the
// script prints the key it is given: the check must print counts only.
func checkSARIFRedacted(t *testing.T, file, key string) scriptResult {
	t.Helper()
	got := runScript(t, t.TempDir(), nil, checkSARIFScript(t), file)
	if key != "" && (strings.Contains(got.stdout, key) || strings.Contains(got.stderr, key)) {
		t.Errorf("check-sarif-redacted.sh printed the key:\nstdout:\n%s\nstderr:\n%s",
			got.stdout, got.stderr)
	}
	return got
}

// TestCheckSARIFRedacted checks that the redaction check passes a report whose snippets are all
// REDACTED, and fails one that holds a secret in a snippet or in a message, so that no report
// with a secret value is uploaded to code scanning. The keys are built when the test runs.
func TestCheckSARIFRedacted(t *testing.T) {
	t.Parallel()
	key := "permit_key_" + rand.Text() + rand.Text()
	tests := []struct {
		name     string
		report   string
		wantExit int
		secret   string
	}{
		{
			name: "redacted snippets pass",
			report: sarifReport(t, sarifResult{
				message: "permit-api-key has detected secret for file key.go.",
				snippet: "REDACTED",
			}),
		},
		{
			name:   "an empty report passes",
			report: sarifReport(t),
		},
		{
			name: "an unredacted snippet fails",
			report: sarifReport(t, sarifResult{
				message: "permit-api-key has detected secret for file key.go.",
				snippet: key,
			}),
			wantExit: 1,
			secret:   key,
		},
		{
			name: "a snippet that is redacted only in part fails",
			report: sarifReport(t, sarifResult{
				message: "permit-api-key has detected secret for file key.go.",
				snippet: "permit_key_REDACTED",
			}),
			wantExit: 1,
		},
		{
			name: "a key in a message fails",
			report: sarifReport(t, sarifResult{
				message: "Finding: " + key,
				snippet: "REDACTED",
			}),
			wantExit: 1,
			secret:   key,
		},
		{
			name: "a secret line in a message fails",
			report: sarifReport(t, sarifResult{
				message: "Secret: REDACTED-BUT-NOT-MARKED",
				snippet: "REDACTED",
			}),
			wantExit: 1,
		},
		{
			name:     "a file that is not a SARIF report is an error",
			report:   `{"runs": {}}`,
			wantExit: 2,
		},
		{
			name:     "a file that is not JSON is an error",
			report:   "not json " + key,
			wantExit: 2,
			secret:   key,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := checkSARIFRedacted(t, writeSARIF(t, tt.report), tt.secret)
			if got.exit != tt.wantExit {
				t.Errorf("exit = %d, want %d; stdout:\n%s\nstderr:\n%s", got.exit, tt.wantExit,
					got.stdout, got.stderr)
			}
		})
	}
}

// TestCheckSARIFRedactedArguments checks that the redaction check exits 2 when it gets the
// wrong arguments or a file that does not exist.
func TestCheckSARIFRedactedArguments(t *testing.T) {
	t.Parallel()
	script := checkSARIFScript(t)
	missing := filepath.Join(t.TempDir(), "missing.sarif")
	tests := []struct {
		name string
		args []string
	}{
		{name: "no argument", args: nil},
		{name: "two arguments", args: []string{writeSARIF(t, sarifReport(t)), "extra"}},
		{name: "a file that does not exist", args: []string{missing}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := runScript(t, t.TempDir(), nil, script, tt.args...)
			if got.exit != 2 {
				t.Errorf("exit = %d, want 2; stdout:\n%s\nstderr:\n%s", got.exit, got.stdout,
					got.stderr)
			}
		})
	}
}

// TestCheckSARIFRedactedGitleaks runs the gitleaks that tools/binaries.lock pins over a commit
// with a key: its report with --redact passes the check, and its report without --redact fails
// it, so the check catches the output of the real scanner.
func TestCheckSARIFRedactedGitleaks(t *testing.T) {
	t.Parallel()
	gitleaks := gitleaksBinary(t)
	key := "permit_key_" + rand.Text() + rand.Text()
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"key.go": "const k = \"" + key + "\"\n"})
	runGit(t, root, "init", "--quiet")
	commitFiles(t, root, nil, "Add the key")
	config := filepath.Join(t.TempDir(), "gitleaks.toml")
	writeFiles(t, filepath.Dir(config), map[string]string{filepath.Base(config): `title = "test"

[extend]
useDefault = true

[[rules]]
id = "permit-api-key"
description = "Permit API key"
regex = '''permit_key_[A-Za-z0-9]{20,}'''
keywords = ["permit_key_"]
`})
	for _, tt := range []struct {
		name     string
		redact   bool
		wantExit int
	}{
		{name: "the report with --redact passes", redact: true, wantExit: 0},
		{name: "the report without --redact fails", redact: false, wantExit: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			report := filepath.Join(t.TempDir(), "history.sarif")
			args := []string{
				"git", "--no-banner", "--exit-code", "0", "--config", config,
				"--report-format", "sarif", "--report-path", report,
			}
			if tt.redact {
				args = append(args, "--redact")
			}
			runScript(t, root, []string{"GIT_CONFIG_GLOBAL=/dev/null"}, gitleaks, args...)
			got := checkSARIFRedacted(t, report, key)
			if got.exit != tt.wantExit {
				t.Errorf("exit = %d, want %d; stdout:\n%s\nstderr:\n%s", got.exit, tt.wantExit,
					got.stdout, got.stderr)
			}
		})
	}
}
