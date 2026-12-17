package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// readFixture reads a file under testdata.
func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// mustParse parses a spec or fails the test.
func mustParse(t *testing.T, data []byte) map[string]any {
	t.Helper()
	doc, err := parse(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return doc
}

// mustCanonical returns a spec's canonical form or fails the test.
func mustCanonical(t *testing.T, doc map[string]any) []byte {
	t.Helper()
	data, err := canonical(doc)
	if err != nil {
		t.Fatalf("canonical: %v", err)
	}
	return data
}

// TestCanonical checks the canonical form against a golden file: prose and examples go where
// they are keywords and stay where they are names or data, also in a security requirement that is
// not an array, numbers keep their text, and HTML characters are not escaped.
func TestCanonical(t *testing.T) {
	got := mustCanonical(t, mustParse(t, readFixture(t, "canonical-in.json")))
	want := readFixture(t, "canonical-want.json")
	if !bytes.Equal(got, want) {
		t.Errorf("canonical form differs from testdata/canonical-want.json:\n%s", got)
	}
}

func TestCountOperations(t *testing.T) {
	for name, tc := range map[string]struct {
		spec string
		want int
	}{
		"every method, beside keys that are not operations": {`{"paths": {"/a": {"get": {},
			"put": {}, "post": {}, "delete": {}, "options": {}, "head": {}, "patch": {},
			"trace": {}, "GET": {}, "summary": "x", "parameters": []}}}`, 8},
		"a path that is not an object": {`{"paths": {"/a": [], "/b": {"get": {}}}}`, 1},
		"paths that are not an object": {`{"paths": []}`, 0},
	} {
		if got := countOperations(mustParse(t, []byte(tc.spec))); got != tc.want {
			t.Errorf("%s: countOperations = %d, want %d", name, got, tc.want)
		}
	}
}
