package permit_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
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
// zip holds, and llms.txt. CLAUDE.md is a link to AGENTS.md, so it is left out.
func publicTextFiles(t *testing.T) []string {
	t.Helper()
	names, err := filepath.Glob("*.md")
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, name := range append(names, llmsFile) {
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
	if want := 8; len(files) < want {
		t.Errorf("count sentinel: the test read %d documents %v, want at least %d", len(files),
			files, want)
	}
}

func TestPublicTextProblems(t *testing.T) {
	bans := []publicTextBan{{Phrase: "@org/", Reason: "name the owners"}}
	for _, tc := range []struct {
		name, text string
		want       []string
	}{
		{name: "a document without the phrase", text: "The code owners own it.\n"},
		{
			name: "the phrase in code format",
			text: "Owned by `@org/team`.\n",
			want: []string{`doc.md holds "@org/": name the owners`},
		},
		{
			name: "the phrase in capitals, twice",
			text: "@ORG/a and @Org/b",
			want: []string{`doc.md holds "@org/": name the owners`},
		},
		{name: "a version after an at sign", text: "image@sha256:abc and pkg@v1.8.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := publicTextProblems("doc.md", tc.text, bans)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("publicTextProblems differs (-want +got):\n%s", diff)
			}
		})
	}

	wrapped := []publicTextBan{{Phrase: "the api decodes", Reason: "say what the SDK does"}}
	got := publicTextProblems("doc.md", "so that The API\n  decodes it", wrapped)
	want := []string{`doc.md holds "the api decodes": say what the SDK does`}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("publicTextProblems of a wrapped phrase differs (-want +got):\n%s", diff)
	}
}

// releaseExample matches the line of the README's release verification example that sets the
// version, and captures the version.
var releaseExample = regexp.MustCompile(`(?m)^version=(\S+)$`)

// releaseExampleProblems returns a problem for each version that the README's release
// verification example sets and that the changelog has no section for, and one when the README
// sets no version: a reader who copies the example gets that release from the GitHub release
// page, so it must be one that exists, or will exist with the release that holds the README.
func releaseExampleProblems(readme, changelog string) []string {
	matches := releaseExample.FindAllStringSubmatch(readme, -1)
	if len(matches) == 0 {
		return []string{"README.md has no version= line in its release verification example"}
	}
	var problems []string
	for _, match := range matches {
		heading := regexp.MustCompile(`(?m)^## ` + regexp.QuoteMeta(match[1]) + `(?: |$)`)
		if !heading.MatchString(changelog) {
			problems = append(problems, fmt.Sprintf("README.md verifies the release %s, which "+
				"CHANGELOG.md has no section for; use a version that it lists", match[1]))
		}
	}
	return problems
}

func TestReadmeReleaseExample(t *testing.T) {
	readme, err := os.ReadFile(readmeFile)
	if err != nil {
		t.Fatal(err)
	}
	changelog, err := os.ReadFile("CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, problem := range releaseExampleProblems(string(readme), string(changelog)) {
		t.Error(problem)
	}
}

func TestReleaseExampleProblems(t *testing.T) {
	const changelog = "# Changelog\n\n## v2.1.0 (unreleased)\n\n## v2.0.0 (2027-01-05)\n\n" +
		"## v1.3.0 (2026-10-13)\n"
	for _, tc := range []struct {
		name, readme string
		want         []string
	}{
		{name: "a version with a section", readme: "```sh\nversion=v2.0.0\ngh release\n```\n"},
		{name: "a version with an unreleased section", readme: "version=v2.1.0\n"},
		{
			name:   "a version without a section",
			readme: "version=v2.2.0\n",
			want: []string{"README.md verifies the release v2.2.0, which CHANGELOG.md has no " +
				"section for; use a version that it lists"},
		},
		{
			name:   "a version that only starts like a section",
			readme: "version=v2.0\n",
			want: []string{"README.md verifies the release v2.0, which CHANGELOG.md has no " +
				"section for; use a version that it lists"},
		},
		{
			name:   "no version line",
			readme: "Set the version to the one you use.\n",
			want:   []string{"README.md has no version= line in its release verification example"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := releaseExampleProblems(tc.readme, changelog)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("releaseExampleProblems differs (-want +got):\n%s", diff)
			}
		})
	}
}
