package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The tests below read files of the repository outside this module: MIGRATION.md, SKILL.md,
// tools/migration and tools/upgrade. Their names start with TestRepository, as the mutation tests
// skip such tests, which fail in the copy of the module that each mutant is tested in.

// repositoryRoot is the root of the repository, from the directory of this package.
var repositoryRoot = filepath.Join("..", "..", "..")

// dataLines returns the lines of text that are neither blank nor comments, which start with #.
func dataLines(text string) []string {
	return slices.DeleteFunc(strings.Split(text, "\n"), func(line string) bool {
		return line == "" || strings.HasPrefix(line, "#")
	})
}

// TestRepositoryV1API checks that v1-api.txt holds the lines of blocks a and c of
// tools/migration/v1-surface.txt, in their order, and nothing else.
func TestRepositoryV1API(t *testing.T) {
	t.Parallel()
	surface, err := os.ReadFile(filepath.Join(repositoryRoot, "tools", "migration",
		"v1-surface.txt"))
	if err != nil {
		t.Fatal(err)
	}
	want := slices.DeleteFunc(strings.Split(string(surface), "\n"), func(line string) bool {
		return !strings.HasPrefix(line, "a ") && !strings.HasPrefix(line, "c ")
	})
	if got := dataLines(v1API); len(want) == 0 || !slices.Equal(got, want) {
		t.Errorf("v1-api.txt has %d lines of the v1 API, and blocks a and c of "+
			"tools/migration/v1-surface.txt %d; copy those blocks into v1-api.txt as they are",
			len(got), len(want))
	}
}

// TestRepositoryModelsConsts checks that v1-models-consts.txt lists each exported constant of
// pkg/models, with its type, of the v1 version that tools/upgrade requires, and nothing else. It
// reads that version's source in the module cache.
func TestRepositoryModelsConsts(t *testing.T) {
	t.Parallel()
	cmd := exec.CommandContext(t.Context(), "go", "list", "-f", "{{.Dir}}", modelsPath)
	cmd.Dir = filepath.Join(repositoryRoot, "tools", "upgrade")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("find the source of the v1 that tools/upgrade requires: %v; run "+
			"go -C tools/upgrade mod download first", err)
	}
	dir := strings.TrimSpace(string(out))
	names, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, name := range names {
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				value, isValue := spec.(*ast.ValueSpec)
				if !isValue {
					continue
				}
				for _, constant := range value.Names {
					if constant.IsExported() {
						want = append(want, fmt.Sprintf("models.%s models.%v", constant.Name,
							value.Type))
					}
				}
			}
		}
	}
	slices.Sort(want)
	if len(want) == 0 || !slices.Equal(dataLines(v1Consts), want) {
		t.Errorf("v1-models-consts.txt differs from the constants of %s; write these lines "+
			"below its comments:\n%s", dir, strings.Join(want, "\n"))
	}
}

// TestRepositorySkill checks that MIGRATION.md has each entry that SKILL.md links.
func TestRepositorySkill(t *testing.T) {
	t.Parallel()
	skill, err := os.ReadFile(filepath.Join("..", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	anchors := guideIDs(t)
	links := regexp.MustCompile(`#(M-[A-Za-z0-9-]+)`).FindAllStringSubmatch(string(skill), -1)
	if len(links) == 0 {
		t.Fatal("SKILL.md links no entry")
	}
	for _, link := range links {
		if !anchors[link[1]] {
			t.Errorf("SKILL.md links %s, which MIGRATION.md does not have", link[1])
		}
	}
}

// guideIDs returns the IDs of the entries of MIGRATION.md, from their anchors.
func guideIDs(t *testing.T) map[string]bool {
	t.Helper()
	guide, err := os.ReadFile(filepath.Join(repositoryRoot, "MIGRATION.md"))
	if err != nil {
		t.Fatal(err)
	}
	anchors := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^<a id="(M-[^"]+)"></a>$`).FindAllSubmatch(guide,
		-1) {
		anchors[string(m[1])] = true
	}
	if len(anchors) == 0 {
		t.Fatal("MIGRATION.md has no entry")
	}
	return anchors
}

// TestRepositoryGuide runs the scanner with the repository's MIGRATION.md on each fixture, and on
// tools/upgrade, whose test uses v1.3.0 as an application does. The guide must map each use of
// v1, but the two of testdata/rules that no entry names, to IDs that it has as anchors.
func TestRepositoryGuide(t *testing.T) {
	t.Parallel()
	guide := filepath.Join(repositoryRoot, "MIGRATION.md")
	anchors := guideIDs(t)
	for _, dir := range append(slices.Clone(fixtureDirs),
		filepath.Join(repositoryRoot, "tools", "upgrade")) {
		t.Run(dir, func(t *testing.T) {
			t.Parallel()
			_, stdout, stderr := runScanner("-guide", guide, dir)
			var out report
			if err := json.Unmarshal([]byte(stdout), &out); err != nil {
				t.Fatalf("stdout is not a report: %v\n%s\nstderr:\n%s", err, stdout, stderr)
			}
			if len(out.Hits) == 0 {
				t.Error("the scanner found no use of v1")
			}
			var unmapped []string
			for _, h := range out.Hits {
				if !h.Mapped {
					unmapped = append(unmapped, h.V1)
				}
				for _, id := range h.IDs {
					if !anchors[id] {
						t.Errorf("%s:%d: %s maps to %s, which is no anchor of MIGRATION.md",
							h.File, h.Line, h.V1, id)
					}
				}
			}
			var want []string
			if dir == "testdata/rules" {
				want = []string{"permit.Missing", "models.PtrString"}
			}
			if !slices.Equal(unmapped, want) {
				t.Errorf("the uses without an entry are %q, want %q", unmapped, want)
			}
		})
	}
}
