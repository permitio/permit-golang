package permit_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// publicTextBan is a phrase that the public documents of the repository must not hold.
type publicTextBan struct {
	// Phrase is the text to look for. The comparison ignores case and counts a line break or a run
	// of spaces as one space, so a phrase that the document wraps still matches.
	Phrase string

	// Reason says what to write in its place.
	Reason string
}

// publicTextBans are the phrases that no public document may hold. The repository is public, so
// its documents name the code owners in words, and say only what the SDK does and why.
var publicTextBans = []publicTextBan{
	{
		Phrase: "@permitio/",
		Reason: "an organization handle; name the code owners, whom .github/CODEOWNERS lists",
	},
	{
		Phrase: "the API decodes an escaped",
		Reason: "how the API routes a path; say what the SDK does and why, not how the API reacts",
	},
	{
		Phrase: "forwards the path that it decoded",
		Reason: "how the PDP container handles a path; say what the SDK does and why instead",
	},
}

// publicTextProblems returns a problem for each phrase of bans that the document name holds.
func publicTextProblems(name, text string, bans []publicTextBan) []string {
	var problems []string
	normalized := normalizePhrase(text)
	for _, ban := range bans {
		if strings.Contains(normalized, normalizePhrase(ban.Phrase)) {
			problems = append(problems, fmt.Sprintf("%s holds %q: %s", name, ban.Phrase,
				ban.Reason))
		}
	}
	return problems
}

// publicTextFiles returns the Markdown documents at the root of the repository, which the module
// zip holds. CLAUDE.md is a link to AGENTS.md, so it is left out.
func publicTextFiles(t *testing.T) []string {
	t.Helper()
	names, err := filepath.Glob("*.md")
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, name := range names {
		info, err := os.Lstat(name)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().IsRegular() {
			files = append(files, name)
		}
	}
	return files
}

func TestPublicTextBans(t *testing.T) {
	files := publicTextFiles(t)
	for _, name := range files {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, problem := range publicTextProblems(name, string(data), publicTextBans) {
			t.Error(problem)
		}
	}
	if want := 7; len(files) < want {
		t.Errorf("count sentinel: the test read %d documents %v, want at least %d", len(files),
			files, want)
	}
}

func TestPublicTextProblems(t *testing.T) {
	bans := []publicTextBan{
		{Phrase: "@org/", Reason: "name the owners"},
		{Phrase: "the api decodes", Reason: "say what the SDK does"},
	}
	const handle = `doc.md holds "@org/": name the owners`
	const reaction = `doc.md holds "the api decodes": say what the SDK does`
	for _, tc := range []struct {
		name, text string
		want       []string
	}{
		{name: "neither phrase", text: "The code owners own image@sha256:abc and pkg@v1.8.0."},
		{name: "a handle in code format", text: "Owned by `@org/team`.", want: []string{handle}},
		{name: "capitals, twice", text: "@ORG/a and @Org/b", want: []string{handle}},
		{name: "a wrapped phrase", text: "that The API\n  decodes it", want: []string{reaction}},
		{name: "both phrases", text: "@org/ the API decodes", want: []string{handle, reaction}},
	} {
		if got := publicTextProblems("doc.md", tc.text, bans); !slices.Equal(got, tc.want) {
			t.Errorf("%s: publicTextProblems = %q, want %q", tc.name, got, tc.want)
		}
	}
}
