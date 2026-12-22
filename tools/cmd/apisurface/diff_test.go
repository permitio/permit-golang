package main

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/permitio/permit-golang/v2/tools/internal/execfile"
)

// fixtureSDK returns the files of a v2 module that diff mode compares.
func fixtureSDK() map[string]string {
	return map[string]string{
		"go.mod": "module example.com/sdk/v2\n\ngo 1.26.0\n",
		"doc.go": "// Package sdk is a fixture.\npackage sdk\n\n// F does nothing.\n" +
			"func F(a int) {}\n",
		"models/models.go": "// Package models is a fixture.\npackage models\n\n" +
			"// User is a user.\ntype User struct{ Key string }\n",
		"internal/x/x.go": "// Package x is a fixture.\npackage x\n\n// I does nothing.\n" +
			"func I() {}\n",
		rulesFile:     "# The rules.\nconfig.api-key.missing give an API key\n",
		behaviourFile: behaviourTXT,
		operationMapFile: `{"methods": {"UsersService.List": ["list_users"],
			"UsersService.Sync": ["replace_user", "update_user"]},
			"facts_via_pdp": {"UsersService.List": ["GET /facts/users"]}}`,
		migrationFile: "# Migrating\n\n<a id=\"M-module-1\"></a>\n### M-module-1: The path\n",
	}
}

// changedF is the doc.go of fixtureSDK with another signature of F.
var changedF = strings.Replace(fixtureSDK()["doc.go"], "F(a int)", "F(a string)", 1)

// behaviourTXT holds two facts of each kind.
const behaviourTXT = "# The facts.\n" +
	"default.max-retries 3\n" +
	"default.pdp-timeout 30s\n" +
	"max-per-page.list_roles 100\n" +
	"max-per-page.list_users 100\n" +
	"request.list_roles GET /v2/roles\n" +
	"request.list_users GET /v2/users\n" +
	"resent-after.list_roles 429\n" +
	"resent-after.list_users 429 503 no-reply\n" +
	"sentinel.404 ErrNotFound\n" +
	"sentinel.409 ErrConflict\n"

// modelMapYAML is a model map in which models.User has the fields id and key, required, email,
// optional, and name, without the flag.
const modelMapYAML = "# The map.\n" +
	"models:\n" +
	"  User:\n" +
	"    schema: UserRead\n" +
	"    fields:\n" +
	"      id: {required: true, null_policy: rejects}\n" +
	"      key: {required: true, null_policy: rejects}\n" +
	"      email: {required: false, null_policy: accepts}\n" +
	"      name: {null_policy: accepts}\n"

// fakeAPIDiff writes a script that takes the place of apidiff and returns its path: it writes
// export, when it is not "", as the export data of the base, and prints out for the comparison.
func fakeAPIDiff(t *testing.T, export, out string) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "apidiff")
	script := fmt.Sprintf("#!/bin/sh\nif [ \"$2\" = -w ]; then printf '%%s' '%s' >\"$3\"; "+
		"exit 0; fi\nprintf '%%s' '%s'\n", export, out)
	if err := execfile.WriteFile(name, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return name
}

// diffCase is a change to the working tree of a repository whose base is fixtureSDK with base.
type diffCase struct {
	// base is added to fixtureSDK in the base commit; an empty content removes a file.
	base map[string]string
	// head is written into the working tree; an empty content removes a file.
	head  map[string]string
	label bool
}

// runDiffCase commits fixtureSDK with tc.base, applies tc.head to the working tree and runs diff
// mode with the apidiff binary.
func runDiffCase(t *testing.T, apidiff string, tc diffCase) (int, string) {
	t.Helper()
	files := fixtureSDK()
	maps.Copy(files, tc.base)
	maps.DeleteFunc(files, func(_, content string) bool { return content == "" })
	dir := newRepo(t, files)
	base := gitIn(t, dir, "rev-parse", "HEAD")
	writeFiles(t, dir, tc.head)
	args := []string{"-mode", "diff", "-root", dir, "-base", base, "-apidiff", apidiff}
	if tc.label {
		args = append(args, "-breaking-label")
	}
	return runTool(t, system{}, args...)
}

// TestAPIDiff runs diff mode with the real apidiff.
func TestAPIDiff(t *testing.T) {
	t.Parallel()
	apidiff := buildTool(t, "golang.org/x/exp/cmd/apidiff")
	for name, tc := range map[string]struct {
		diffCase
		code int
		want []string
	}{
		"incompatible changes, beside a compatible one and one to an internal package": {
			diffCase: diffCase{head: map[string]string{
				"doc.go":           changedF + "\n// G does nothing.\nfunc G() {}\n",
				"models/models.go": "// Package models is a fixture.\npackage models\n",
				"internal/x/x.go":  "// Package x is a fixture.\npackage x\n",
			}},
			code: exitFailed,
			want: []string{
				"  apidiff: F: changed from func(int) to func(string)\n",
				"  apidiff: ./models.User: removed\n",
				"- 2 breaking changes, and the pull request does not have the breaking label: " +
					"add the label when the change is intended, and describe it in CHANGELOG.md\n",
				"FAIL: 1 problem\n",
			},
		},
		"another version": {
			diffCase: diffCase{
				base: map[string]string{"version.go": versionGo("v2.0.0")},
				head: map[string]string{"version.go": versionGo("v2.0.1")},
			},
			code: exitPassed,
			want: []string{"PASS: "},
		},
		"a version that is no longer a constant": {
			diffCase: diffCase{
				base: map[string]string{"version.go": versionGo("v2.0.0")},
				head: map[string]string{
					"version.go": "package sdk\n\n// Version is the version.\n" +
						"var Version = \"2.0.1\"\n",
				},
			},
			code: exitFailed,
			want: []string{"  apidiff: Version: changed from const to var\n", "FAIL: 1 problem\n"},
		},
		"compatible additions": {
			diffCase: diffCase{head: map[string]string{
				"doc.go": fixtureSDK()["doc.go"] + "\n// G does nothing.\nfunc G() {}\n",
			}},
			code: exitPassed,
			want: []string{"PASS: no breaking change since "},
		},
		"a working tree that does not build": {
			diffCase: diffCase{head: map[string]string{"doc.go": "package sdk\n\nfunc F( {}\n"}},
			code:     exitDidNotRun,
			want:     []string{"DID NOT RUN: apidiff could not compare example.com/sdk/v2 with "},
		},
		"a base that does not build": {
			diffCase: diffCase{base: map[string]string{"doc.go": "package sdk\n\nfunc F( {}\n"}},
			code:     exitDidNotRun,
			want:     []string{"DID NOT RUN: apidiff could not load example.com/sdk/v2 at "},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			code, out := runDiffCase(t, apidiff, tc.diffCase)
			wantRun(t, code, out, tc.code, tc.want...)
		})
	}
}

// TestDiff checks what diff mode finds beside apidiff, and the breaking label.
func TestDiff(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		diffCase
		// apidiff is what apidiff prints.
		apidiff string
		code    int
		want    []string
	}{
		"no change": {
			code: exitPassed,
			want: []string{
				"no tools/drift/model-map.yaml yet: no field can turn required\n",
				"PASS: no breaking change since ",
			},
		},
		"a breaking change with the label": {
			diffCase: diffCase{label: true},
			apidiff:  "Incompatible changes:\n- F: removed\n",
			code:     exitPassed,
			want: []string{
				"  apidiff: F: removed\n",
				"PASS: 1 breaking change, and the pull request has the breaking label\n",
			},
		},
		"a validation rule added and one removed": {
			diffCase: diffCase{head: map[string]string{
				rulesFile: "path.segment.empty a path parameter is empty\n",
			}},
			code: exitFailed,
			want: []string{
				"  testdata/validation-rules.txt: validation rule path.segment.empty: " +
					"added; it rejects input that was accepted\n",
				"- 1 breaking change, and the pull request does not have the breaking label",
			},
		},
		"facts of each kind that change in the direction that breaks a caller, or go": {
			diffCase: diffCase{head: map[string]string{
				behaviourFile: "default.max-retries 4\n" +
					"max-per-page.list_users 99\n" +
					"request.list_users POST /v2/users\n" +
					"resent-after.list_users 429 no-reply 500\n" +
					"sentinel.404 ErrGone\n",
			}},
			code: exitFailed,
			want: []string{
				"  testdata/behaviour.txt: default.max-retries: changed from 3 to 4\n",
				"  testdata/behaviour.txt: default.pdp-timeout: removed; it was 30s\n",
				"  testdata/behaviour.txt: max-per-page.list_roles: removed; it was 100\n",
				"  testdata/behaviour.txt: max-per-page.list_users: changed from 100 to 99\n",
				"  testdata/behaviour.txt: request.list_roles: removed; it was GET /v2/roles\n",
				"  testdata/behaviour.txt: request.list_users: changed from GET /v2/users to " +
					"POST /v2/users\n",
				"  testdata/behaviour.txt: resent-after.list_roles: removed; it was 429\n",
				"  testdata/behaviour.txt: resent-after.list_users: changed from " +
					"429 503 no-reply to 429 no-reply 500\n",
				"  testdata/behaviour.txt: sentinel.404: changed from ErrNotFound to ErrGone\n",
				"  testdata/behaviour.txt: sentinel.409: removed; it was ErrConflict\n",
				"- 10 breaking changes, and the pull request does not have the breaking label",
			},
		},
		"facts that change in the other direction, and new ones": {
			diffCase: diffCase{head: map[string]string{
				behaviourFile: strings.NewReplacer(
					"list_users 100", "list_users 1000",
					"list_roles 429", "list_roles 429 503 no-reply",
					"ErrNotFound", "ErrGone ErrNotFound",
				).Replace(behaviourTXT) + "default.tenant default\nsentinel.401 ErrUnauthorized\n",
			}},
			code: exitPassed,
			want: []string{"PASS: no breaking change since "},
		},
		"page sizes that are not numbers": {
			diffCase: diffCase{
				base: map[string]string{
					behaviourFile: "max-per-page.a 1\nmax-per-page.b x\nmax-per-page.c x\n",
				},
				head: map[string]string{
					behaviourFile: "max-per-page.a x\nmax-per-page.b 1\nmax-per-page.c x\n",
				},
			},
			code: exitFailed,
			want: []string{
				"  testdata/behaviour.txt: max-per-page.a: changed from 1 to x\n",
				"  testdata/behaviour.txt: max-per-page.b: changed from x to 1\n",
				"- 2 breaking changes, and the pull request does not have the breaking label",
			},
		},
		"a behaviour file that is new": {
			diffCase: diffCase{
				base: map[string]string{behaviourFile: ""},
				head: map[string]string{behaviourFile: behaviourTXT},
			},
			code: exitPassed,
			want: []string{
				"testdata/behaviour.txt is new: no fact of the behaviour was compared\n",
				"PASS: ",
			},
		},
		"requests that methods no longer send, beside new ones": {
			diffCase: diffCase{head: map[string]string{
				operationMapFile: `{"methods": {"RolesService.List": ["list_roles"],
					"UsersService.Sync": ["create_user", "replace_user"]}}`,
			}},
			code: exitFailed,
			want: []string{
				"  testdata/operation-map.json: UsersService.List: no longer sends list_users\n",
				"  testdata/operation-map.json: UsersService.Sync: no longer sends update_user\n",
				"  testdata/operation-map.json: UsersService.List: no longer sends " +
					"GET /facts/users\n",
				"- 3 breaking changes, and the pull request does not have the breaking label",
			},
		},
		"requests of a section of the operation map that apisurface does not name": {
			diffCase: diffCase{
				base: map[string]string{
					operationMapFile: `{"methods": {"UsersService.List": ["list_users"]},
						"via_proxy": {"UsersService.List": ["GET /proxy/a", "GET /proxy/b"]}}`,
				},
				head: map[string]string{
					operationMapFile: `{"methods": {"UsersService.List": ["list_users"]},
						"via_proxy": {"UsersService.List": ["GET /proxy/b"]}}`,
				},
			},
			code: exitFailed,
			want: []string{
				"  testdata/operation-map.json: UsersService.List: no longer sends GET /proxy/a\n",
				"- 1 breaking change, and the pull request does not have the breaking label",
			},
		},
		"fields that turn required, beside an optional one, one made optional and a new model": {
			diffCase: diffCase{
				base: map[string]string{modelMapFile: modelMapYAML},
				head: map[string]string{modelMapFile: "models:\n" +
					"  Role:\n    fields:\n      key: {required: true}\n" +
					"  User:\n    fields:\n      id: {required: true}\n" +
					"      key: {required: false}\n" +
					"      email: {required: true}\n      name: {required: true}\n" +
					"      phone: {required: true}\n      title: {required: false}\n"},
			},
			code: exitFailed,
			want: []string{
				"  tools/drift/model-map.yaml: models.User field email: turned required\n",
				"  tools/drift/model-map.yaml: models.User field name: turned required\n",
				"  tools/drift/model-map.yaml: models.User field phone: added as required\n",
				"- 3 breaking changes, and the pull request does not have the breaking label",
			},
		},
		"a model map that is new": {
			diffCase: diffCase{head: map[string]string{modelMapFile: modelMapYAML}},
			code:     exitPassed,
			want: []string{
				"tools/drift/model-map.yaml is new: no field turned required\n",
				"PASS: ",
			},
		},
		"an entry ID dropped by the working tree": {
			diffCase: diffCase{head: map[string]string{migrationFile: "# Migrating\n"}},
			code:     exitFailed,
			want: []string{
				"- the working tree removes the entry M-module-1 from MIGRATION.md",
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			code, out := runDiffCase(t, fakeAPIDiff(t, "data", tc.apidiff), tc.diffCase)
			wantRun(t, code, out, tc.code, tc.want...)
		})
	}
}

func TestDiffDidNotRun(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		diffCase
		// noExport makes apidiff write no export data for the base, and apidiff is what it prints.
		noExport bool
		apidiff  string
		want     string
	}{
		"an apidiff that writes no export data": {
			noExport: true,
			want:     "DID NOT RUN: apidiff wrote no export data for example.com/sdk/v2 at ",
		},
		"an apidiff that prints a line apisurface does not know": {
			apidiff: "Breaking changes:\n",
			want: "DID NOT RUN: apidiff printed a line apisurface does not know: " +
				"\"Breaking changes:\"",
		},
		"a base without validation rules": {
			diffCase: diffCase{base: map[string]string{rulesFile: ""}},
			want:     " has no testdata/validation-rules.txt",
		},
		"a working tree without validation rules": {
			diffCase: diffCase{head: map[string]string{rulesFile: ""}},
			want:     "testdata/validation-rules.txt: no such file",
		},
		"a malformed rule": {
			diffCase: diffCase{head: map[string]string{rulesFile: "config.api-key.missing\n"}},
			want: "DID NOT RUN: testdata/validation-rules.txt: line 1, " +
				"\"config.api-key.missing\", is not <ID> <text>",
		},
		"a base with a malformed rule": {
			diffCase: diffCase{base: map[string]string{rulesFile: "x\n"}},
			want:     ":testdata/validation-rules.txt: line 1, \"x\", is not <ID> <text>",
		},
		"a working tree without the behaviour file": {
			diffCase: diffCase{head: map[string]string{behaviourFile: ""}},
			want:     "testdata/behaviour.txt: no such file",
		},
		"a malformed fact": {
			diffCase: diffCase{head: map[string]string{behaviourFile: "x\n"}},
			want:     "DID NOT RUN: testdata/behaviour.txt: line 1, \"x\", is not <ID> <text>",
		},
		"a base with a malformed fact": {
			diffCase: diffCase{
				base: map[string]string{behaviourFile: "x\n"},
				head: map[string]string{behaviourFile: behaviourTXT},
			},
			want: ":testdata/behaviour.txt: line 1, \"x\", is not <ID> <text>",
		},
		"a base with a behaviour file without facts": {
			diffCase: diffCase{
				base: map[string]string{behaviourFile: "# The facts.\n"},
				head: map[string]string{behaviourFile: behaviourTXT},
			},
			want: ":testdata/behaviour.txt: it has no line <ID> <text>",
		},
		"a fact of an unknown kind": {
			diffCase: diffCase{head: map[string]string{behaviourFile: "color.sky blue\n"}},
			want: "DID NOT RUN: testdata/behaviour.txt: apisurface does not know the kind of " +
				"the fact color.sky",
		},
		"a base without an operation map": {
			diffCase: diffCase{base: map[string]string{operationMapFile: ""}},
			want:     " has no testdata/operation-map.json",
		},
		"an operation map that is not JSON": {
			diffCase: diffCase{head: map[string]string{operationMapFile: "{\n"}},
			want:     "DID NOT RUN: testdata/operation-map.json: unexpected end of JSON input",
		},
		"a base with an operation map without methods": {
			diffCase: diffCase{base: map[string]string{operationMapFile: "{}\n"}},
			want:     ":testdata/operation-map.json: its methods key maps no method",
		},
		"a model map that the working tree removes": {
			diffCase: diffCase{
				base: map[string]string{modelMapFile: modelMapYAML},
				head: map[string]string{modelMapFile: ""},
			},
			want: "DID NOT RUN: tools/drift/model-map.yaml is in ",
		},
		"a model map without models": {
			diffCase: diffCase{
				base: map[string]string{modelMapFile: modelMapYAML},
				head: map[string]string{modelMapFile: "models: {}\n"},
			},
			want: "DID NOT RUN: tools/drift/model-map.yaml: its models key maps no models type",
		},
		"a base model map that is not YAML": {
			diffCase: diffCase{
				base: map[string]string{modelMapFile: "models: [\n"},
				head: map[string]string{modelMapFile: modelMapYAML},
			},
			want: ":tools/drift/model-map.yaml: yaml:",
		},
		"no MIGRATION.md": {
			diffCase: diffCase{head: map[string]string{migrationFile: ""}},
			want:     "MIGRATION.md: no such file",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			export := "data"
			if tc.noExport {
				export = ""
			}
			code, out := runDiffCase(t, fakeAPIDiff(t, export, tc.apidiff), tc.diffCase)
			wantRun(t, code, out, exitDidNotRun, tc.want)
			if got := lastLine(out); !strings.HasPrefix(got, "DID NOT RUN: ") {
				t.Errorf("the last line is %q, want the verdict", got)
			}
		})
	}
	t.Run("an unknown base", func(t *testing.T) {
		t.Parallel()
		code, out := runTool(t, system{}, "-mode", "diff", "-root", newRepo(t, fixtureSDK()),
			"-base", "nope", "-apidiff", fakeAPIDiff(t, "data", ""))
		wantRun(t, code, out, exitDidNotRun, "DID NOT RUN: git archive --format=tar nope:")
	})
}

func TestParseAPIDiff(t *testing.T) {
	got, err := parseAPIDiff([]byte("Ignoring internal package example.com/m/internal/x\n" +
		"Incompatible changes:\n- F: changed from func(int) to func(string)\n" +
		"- ./models.U: removed\nCompatible changes:\n- G: added\n"))
	want := []string{"F: changed from func(int) to func(string)", "./models.U: removed"}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("parseAPIDiff = %q, %v, want %q", got, err, want)
	}
	for _, out := range []string{
		"- F: changed before any section\n",
		"Incompatible changes:\n* F: changed\n",
	} {
		if _, err := parseAPIDiff([]byte(out)); err == nil ||
			!strings.Contains(err.Error(), "apidiff printed a line apisurface does not know") {
			t.Errorf("parseAPIDiff(%q) error = %v, want an unknown line", out, err)
		}
	}
}

func TestTextByID(t *testing.T) {
	texts, err := textByID([]byte("# c\n\na.b one\nc.d two words\n  e.f  indented\n"))
	want := map[string]string{"a.b": "one", "c.d": "two words", "e.f": "indented"}
	if err != nil || !maps.Equal(texts, want) {
		t.Errorf("textByID = %q, %v, want %q", texts, err, want)
	}
	for content, want := range map[string]string{
		"a.b\n":                   `line 1, "a.b", is not <ID> <text>`,
		"a.b one\na.b two\n":      "line 2 repeats the ID a.b",
		"a.b one\nc.d\na.b two\n": `line 2, "c.d", is not <ID> <text>`,
		"# c\n\n":                 "it has no line <ID> <text>",
	} {
		if _, err := textByID([]byte(content)); err == nil || err.Error() != want {
			t.Errorf("textByID(%q) error = %v, want %q", content, err, want)
		}
	}
}
