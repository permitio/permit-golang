package main

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// repoRoot is the repository root, three directories above this package.
const repoRoot = "../../.."

// TestRepositoryMigration runs migration mode on the repository's committed files.
func TestRepositoryMigration(t *testing.T) {
	code, out := runTool(t, system{}, "-mode", "migration", "-root", repoRoot)
	wantRun(t, code, out, exitPassed)
}

// TestRepositoryV1Surface checks the committed v1 surface against the counts of the API of
// github.com/permitio/permit-golang v1.3.0, so that a surface written from another version, or
// read only in part, fails.
func TestRepositoryV1Surface(t *testing.T) {
	content, err := os.ReadFile(filepath.Join(repoRoot, surfaceFile))
	if err != nil {
		t.Fatal(err)
	}
	const header = "\n# module github.com/permitio/permit-golang v1.3.0 " +
		"h1:pzGr1DVrotTLDjsp8jXiEAhBP+/Z5UDgk9psYBuqI2U=\n"
	if !strings.Contains(string(content), header) {
		t.Errorf("%s does not name the module zip of v1.3.0: want the line %q", surfaceFile,
			strings.TrimSpace(header))
	}
	items, err := readSurface(strings.NewReader(string(content)))
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, it := range items {
		key := it.block
		switch it.block {
		case blockIdentifiers:
			pkg, _, _ := strings.Cut(it.id, ".")
			key += " " + pkg
		case blockOperations:
			key += " " + it.details[strings.LastIndex(it.details, " ")+1:]
		}
		counts[key]++
	}
	want := map[string]int{
		// The 298 exported identifiers of the hand-written packages, then pkg/enforcement's 54.
		"a api": 184, "a config": 50, "a errors": 53, "a permit": 11, "a enforcement": 54,
		// The 56 operations of the API spec that only the generated client sends, and the 30
		// generated operations whose route the spec does not have.
		"b in-spec": 56, "b not-in-spec": 30,
		"c": 384,
	}
	if !maps.Equal(counts, want) {
		t.Errorf("%s counts %v, want %v", surfaceFile, counts, want)
	}
}
