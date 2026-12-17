package scripts

import (
	"crypto/rand"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// checkSARIFRedacted runs check-sarif-redacted.sh with args, and fails the test when the script
// prints key: the check must print counts only.
func checkSARIFRedacted(t *testing.T, key string, args ...string) scriptResult {
	t.Helper()
	root := t.TempDir()
	linkScripts(t, root, "check-sarif-redacted.sh")
	got := runLinked(t, root, nil, "check-sarif-redacted.sh", args...)
	if strings.Contains(got.stdout+got.stderr, key) {
		t.Errorf("check-sarif-redacted.sh printed the key:\nstdout:\n%s\nstderr:\n%s",
			got.stdout, got.stderr)
	}
	splitStopped(t, got.stdout)
	return got
}

// TestCheckSARIFRedacted checks that the redaction check passes a report whose snippets are all
// REDACTED, and fails one that holds a secret in a snippet or in a message, so that no report
// with a secret value is uploaded to code scanning. The key is built when the test runs.
func TestCheckSARIFRedacted(t *testing.T) {
	t.Parallel()
	key := "permit_key_" + rand.Text() + rand.Text()
	// result is a result in the shape in which gitleaks writes it.
	result := func(message, snippet string) string {
		return fmt.Sprintf(`{"runs": [{"results": [{"ruleId": "permit-api-key", "message": `+
			`{"text": %q}, "locations": [{"physicalLocation": {"region": {"startLine": 1, `+
			`"snippet": {"text": %q}}}}]}]}]}`, message, snippet)
	}
	const found = "permit-api-key has detected secret for file key.go."
	dir := t.TempDir()
	for _, tt := range []struct {
		name string
		// report is the report's content; an empty one makes no file.
		report string
		exit   int
		want   string
	}{
		{
			name: "redacted snippets pass", report: result(found, "REDACTED"),
			want: "holds no secret: every snippet is REDACTED\n",
		},
		{name: "a report without results passes", report: `{"runs": [{"results": []}]}`},
		{
			name: "an unredacted snippet fails", report: result(found, key), exit: 1,
			want: "holds 1 snippets that are not REDACTED and 1 strings that look like a secret",
		},
		{
			name:   "a snippet that is redacted only in part fails",
			report: result(found, "permit_key_REDACTED"), exit: 1,
			want: "holds 1 snippets that are not REDACTED and 0 strings",
		},
		{
			name: "a key in a message fails", report: result("in "+key, "REDACTED"), exit: 1,
			want: "holds 0 snippets that are not REDACTED and 1 strings",
		},
		{
			name: "a Finding line in a message fails", exit: 1,
			report: result("Finding: x", "REDACTED"),
		},
		{
			name: "a Secret line in a message fails", exit: 1,
			report: result("Secret: x", "REDACTED"),
		},
		{
			name: "a Match line in a message fails", exit: 1,
			report: result("Match: x", "REDACTED"),
		},
		{name: "a file without a list of runs is an error", report: `{"runs": {}}`, exit: 2},
		{name: "a file that is not JSON is an error", report: "not json " + key, exit: 2},
		{name: "a file that does not exist is an error", exit: 2, want: "is not a readable file"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			name := strings.ReplaceAll(tt.name, " ", "-")
			if tt.report != "" {
				writeFiles(t, dir, map[string]string{name: tt.report})
			}
			checkSARIFRedacted(t, key, filepath.Join(dir, name)).check(t, tt.exit, tt.want)
		})
	}
	t.Run("no argument is an error", func(t *testing.T) {
		t.Parallel()
		checkSARIFRedacted(t, key).check(t, 2, "usage: check-sarif-redacted.sh <file>\n")
	})
}
