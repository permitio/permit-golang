package main

import (
	"cmp"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fixtureAppendix is the models appendix of fixtureGuide.
const fixtureAppendix = "<!-- apisurface:models:begin -->\n" +
	"<!-- apisurface -mode migration -write writes this table; do not edit it. -->\n" +
	"\n" +
	"| v1 | v2 |\n" +
	"| --- | --- |\n" +
	"| `models.NullableUser` | replaced by `permit.UsersService` ([M-models-1](#M-models-1)) |\n" +
	"| `models.User` | `models.User` |\n" +
	"\n" +
	"<!-- apisurface:models:end -->"

// fixtureGuide is a MIGRATION.md that passes with the other fixture files.
const fixtureGuide = `# Migrating

## Staying on v1

Pin v1.

## Compatibility

<a id="M-module-1"></a>
### M-module-1: The module path ends in /v2

- v1: the module path example.com/sdk
- v2: the module path ` + "`example.com/sdk/v2`" + `

Prose about the module.

## API

<a id="M-users-1"></a>
### M-users-1: Users.Create moves to UsersService.Create

- v1: ` + "`api.Users.Create`" + `, now a method of the users service
- v2: ` + "`permit.UsersService.Create`" + `, which returns the user
- Bug fix: could never work before

<a id="M-members-1"></a>
### M-members-1: Members are not in v2

- v1: ` + "`openapi.MembersApiService.*`" + `
- v2: not exposed in v2: account administration

<a id="M-models-1"></a>
### M-models-1: Nullable types

- v1: ` + "`models.Nullable*`" + `
- v2: replaced by ` + "`permit.UsersService`" + `

## Wire behaviour

No entries yet.

## Calls that could never work in v1

- Users.Create ([M-users-1](#M-users-1)), as [v1.3.0](CHANGELOG.md#v130-2026-10-13) says.

## Appendix

` + fixtureAppendix + "\n"

// fixtureChangelog is a CHANGELOG.md whose links resolve in fixtureGuide.
const fixtureChangelog = `# Changelog

## v2.0.0 (unreleased)

[MIGRATION.md](MIGRATION.md) starts with [M-module-1](MIGRATION.md#M-module-1) and lists
[the calls that could never work in v1](MIGRATION.md#calls-that-could-never-work-in-v1).

## v1.3.0 (2026-10-13)

Fixes.
`

// fixtureMigration returns the files of a repository that migration mode passes: the v1
// surface, MIGRATION.md, CHANGELOG.md, README.md and the v2 packages.
func fixtureMigration() map[string]string {
	return map[string]string{
		surfaceFile: "# The surface.\na api.Users.Create method\n" +
			"b openapi.MembersApiService.ListMembers GET /v2/members in-spec\n" +
			"c models.NullableUser type\nc models.User type\n",
		migrationFile: fixtureGuide,
		changelogFile: fixtureChangelog,
		readmeFile: "# SDK\n\nSee [M-users-1](MIGRATION.md#M-users-1) and [Status](#status).\n\n" +
			"## Status\n\nv2.\n",
		"go.mod": "module example.com/sdk/v2\n\ngo 1.26.0\n",
		v2SurfaceFile: "# The surface.\nmodels: type User struct\n" +
			"models: type User struct, Key string\npermit: const Version = \"2.0.0\"\n" +
			"permit: method (*UsersService) Create()\npermit: type UsersService struct\n",
	}
}

// migrationRepo writes the fixture with the changes, where an empty content removes a file, into
// a temporary directory and returns it.
func migrationRepo(t *testing.T, changes map[string]string) string {
	t.Helper()
	files := fixtureMigration()
	maps.Copy(files, changes)
	maps.DeleteFunc(files, func(_, content string) bool { return content == "" })
	dir := t.TempDir()
	writeFiles(t, dir, files)
	return dir
}

// replaced returns s with the first old replaced by with, and fails the test when s does not
// hold old.
func replaced(t *testing.T, s, old, with string) string {
	t.Helper()
	if !strings.Contains(s, old) {
		t.Fatalf("the fixture does not hold %q", old)
	}
	return strings.Replace(s, old, with, 1)
}

func TestMigrationPasses(t *testing.T) {
	dir := migrationRepo(t, nil)
	code, out := runTool(t, system{}, "-mode", "migration", "-root", dir)
	wantRun(t, code, out, exitPassed, "v1 surface: 1 identifiers (a), 1 operations (b), 2 "+
		"models types (c); 3 in entries, 1 by a v2 models type of the same name; 4 entries\n",
		"PASS: each of the 4 v1 items is covered once, every entry is well formed, and every "+
			"link to an anchor resolves\n")
	if got := lastLine(out); !strings.HasPrefix(got, "PASS: ") {
		t.Errorf("the last line is %q, want the verdict", got)
	}
}

func TestMigrationFails(t *testing.T) {
	const memberHeading = "M-members-1\"></a>\n### M-members-1: Members are not in v2\n"
	for name, tc := range map[string]struct {
		// file is the file of the fixture to change, MIGRATION.md unless it is set.
		file string
		// edits are pairs of a text of the file and what replaces it.
		edits []string
		want  []string
	}{
		"an identifier without an entry": {
			file:  surfaceFile,
			edits: []string{"b openapi.", "a api.Users.Delete method\nb openapi."},
			want: []string{
				"- api.Users.Delete (method) is in no entry of MIGRATION.md; write its entry\n",
				"; 3 in entries, 1 by a v2 models type of the same name, 1 covered by nothing; " +
					"4 entries\n",
			},
		},
		"an identifier in two entries": {
			edits: []string{
				"- v1: `models.Nullable*`\n",
				"- v1: `models.Nullable*`\n- v1: `models.NullableUser`\n",
			},
			want: []string{"- models.NullableUser is listed 2 times: MIGRATION.md:32 " +
				"(M-models-1), MIGRATION.md:32 (M-models-1); keep it in one entry"},
		},
		"a v1: reference that matches nothing": {
			edits: []string{"`api.Users.Create`", "`api.Users.Gone`"},
			want: []string{
				"- MIGRATION.md:19 (M-users-1): the v1: line `api.Users.Gone` matches " +
					"nothing in tools/migration/v1-surface.txt",
				"- api.Users.Create (method) is in no entry",
			},
		},
		"a malformed v1: pattern": {
			edits: []string{"`models.Nullable*`", "`models.[`"},
			want:  []string{"the v1: line `models.[` is not a valid pattern"},
		},
		"an unclosed backquote on a v1: line": {
			edits: []string{"`api.Users.Create`,", "`api.Users.Create,"},
			want: []string{
				"- MIGRATION.md:19 (M-users-1): the v1: line \"`api.Users.Create, now a method " +
					"of the users service\" starts with a backquote that does not enclose a " +
					"reference; name an id in backquotes, or write prose that does not start " +
					"with a backquote",
				"- api.Users.Create (method) is in no entry",
			},
		},
		"an exclusion reason that exposes secrets": {
			edits: []string{
				"- v2: not exposed in v2: account administration",
				"- v2: not exposed in v2: exposes secrets",
			},
			want: []string{
				"- MIGRATION.md:30: the entry M-members-1 contains \"secret\"; MIGRATION.md is " +
					"public, so an entry must not describe a weakness of the API",
				"- MIGRATION.md:30: the entry M-members-1 contains \"exposes\"",
				"- MIGRATION.md:30 (M-members-1): the v2: line \"not exposed in v2: exposes " +
					"secrets\" is not a v2 declaration in backquotes, optionally after " +
					"\"replaced by \", and not a reason from the vocabulary: \"not exposed in " +
					"v2\", \"not exposed in v2: account administration\", \"not exposed in v2: " +
					"dashboard or CLI helper\", \"not exposed in v2: Elements back-end\", \"not " +
					"exposed in v2: operator route\", \"not exposed in v2: deprecated " +
					"upstream\", \"not exposed in v2: EAP\"",
			},
		},
		"forbidden words in each part of an entry": {
			edits: []string{
				"### M-members-1: Members are not in v2", "### M-members-1: Member secrets",
				"- v2: the module path", "- v2: the module path, whose SECRET",
				"Prose about the module.", "Prose about the module, which exposes a key.",
				"now a method of the users service", "which Exposes the key",
				", which returns the user", ", which fixes a Vulnerability",
			},
			want: []string{
				"- MIGRATION.md:27: the entry M-members-1 contains \"secret\"",
				"- MIGRATION.md:13: the entry M-module-1 contains \"secret\"",
				"- MIGRATION.md:15: the entry M-module-1 contains \"exposes\"",
				"- MIGRATION.md:22: the entry M-users-1 contains \"exposes\"",
				"- MIGRATION.md:23: the entry M-users-1 contains \"vulnerab\"",
			},
		},
		"prose on the v2: line of an entry that covers identifiers": {
			edits: []string{
				"- v2: not exposed in v2: account administration", "- v2: use the dashboard",
			},
			want: []string{"the v2: line \"use the dashboard\" is not a v2 declaration"},
		},
		"a v2 declaration that v2 does not export": {
			edits: []string{"`permit.UsersService.Create`", "`permit.UsersService.Gone`"},
			want: []string{"- MIGRATION.md:23 (M-users-1): the v2: line names " +
				"`permit.UsersService.Gone`, which v2 does not export; name a declaration of the " +
				"permit or models package"},
		},
		"an unexported v2 declaration in a prose entry": {
			edits: []string{
				"- v2: the module path `example.com/sdk/v2`", "- v2: `permit.Client`",
			},
			want: []string{"- MIGRATION.md:13 (M-module-1): the v2: line names `permit.Client`"},
		},
		"an empty reference on a v2: line": {
			edits: []string{"- v2: `permit.UsersService.Create`", "- v2: ``"},
			want: []string{"- MIGRATION.md:23 (M-users-1): the v2: line \"``, which returns the " +
				"user\" starts with a backquote that does not enclose a reference"},
		},
		"a malformed entry ID": {
			edits: []string{memberHeading, strings.ReplaceAll(memberHeading, "members", "Members")},
			want: []string{"- MIGRATION.md:26: the entry ID \"M-Members-1\" is not " +
				"M-<area>-<n>, with an area in lower case, such as M-users-1"},
		},
		"an entry outside the bucket sections": {
			edits: []string{"Pin v1.\n", "Pin v1.\n\n<a id=\"M-pin-1\"></a>\n### M-pin-1: Pin\n\n" +
				"- v1: x\n- v2: y\n"},
			want: []string{
				"- MIGRATION.md:7: the entry M-pin-1 is outside the bucket " +
					"sections; put it under ## Compatibility, ## API or ## Wire behaviour",
				"- MIGRATION.md:10: \"- v1: x\" is outside an entry",
			},
		},
		"a heading without its anchor": {
			edits: []string{"<a id=\"M-members-1\"></a>\n", ""},
			want: []string{
				"- MIGRATION.md:26: the heading \"### M-members-1: Members are not " +
					"in v2\" has no anchor before it; start the entry with <a id=\"<ID>\"></a>",
				"- MIGRATION.md:28: \"- v1: `openapi.MembersApiService.*`\" is outside an entry; " +
					"put it under an entry's heading",
			},
		},
		"an anchor whose heading names another ID": {
			edits: []string{"### M-members-1:", "### M-members-2:"},
			want: []string{"- MIGRATION.md:26: the anchor of M-members-1 is not followed by its " +
				"heading, \"### M-members-1: \" and a title"},
		},
		"an anchor whose heading has no title": {
			edits: []string{"### M-members-1: Members are not in v2", "### M-members-1: "},
			want:  []string{"the anchor of M-members-1 is not followed by its heading"},
		},
		"an anchor at the end of the file": {
			edits: []string{
				fixtureAppendix + "\n", fixtureAppendix + "\n## API\n\n<a id=\"M-end-1\"></a>\n",
			},
			want: []string{"the anchor of M-end-1 is not followed by its heading"},
		},
		"a malformed anchor": {
			edits: []string{"<a id=\"M-members-1\"></a>", "<a id=\"M-members-1\">"},
			want: []string{"- MIGRATION.md:26: \"<a id=\\\"M-members-1\\\">\" is not an entry " +
				"anchor, <a id=\"M-<area>-<n>\"></a>, alone on its line"},
		},
		"an anchor with another prefix": {
			edits: []string{"Prose about the module.", "<a id=\"other\"></a>"},
			want:  []string{"the entry ID \"other\" is not M-<area>-<n>"},
		},
		"an entry ID used twice": {
			edits: []string{
				"M-models-1\"></a>\n### M-models-1:", "M-users-1\"></a>\n### M-users-1:",
			},
			want: []string{"- MIGRATION.md:32: the entry ID M-users-1 is used on line 19 too; " +
				"give each entry its own ID"},
		},
		"an entry without a v1: line": {
			edits: []string{"- v1: the module path example.com/sdk\n", ""},
			want: []string{"- MIGRATION.md:9 (M-module-1): the entry has no v1: line; name what " +
				"it changes in v1"},
		},
		"an empty v1: line": {
			edits: []string{"- v1: the module path example.com/sdk\n", "- v1: the module\n- v1:\n"},
			want:  []string{"- MIGRATION.md:9 (M-module-1): a v1: line is empty"},
		},
		"an entry with two v2: lines": {
			edits: []string{
				"- v2: not exposed in v2: account administration\n",
				"- v2: not exposed in v2: account administration\n- v2: not exposed in v2\n",
			},
			want: []string{"- MIGRATION.md:26 (M-members-1): the entry needs exactly one v2: " +
				"line, not empty, and has 2"},
		},
		"an entry without a v2: line": {
			edits: []string{"- v2: not exposed in v2: account administration\n", ""},
			want:  []string{"the entry needs exactly one v2: line, not empty, and has 0"},
		},
		"an empty v2: line": {
			edits: []string{"- v2: not exposed in v2: account administration\n", "- v2: \n"},
			want:  []string{"the entry needs exactly one v2: line, not empty, and has 1"},
		},
		"a malformed bug fix mark": {
			edits: []string{"- Bug fix: could never work before", "- Bug fix: yes"},
			want: []string{"- MIGRATION.md:19 (M-users-1): line 24, \"- Bug fix: yes\", is not " +
				"the bug fix mark, which reads exactly \"- Bug fix: could never work before\", " +
				"once"},
		},
		"a bug fix mark given twice": {
			edits: []string{fixMark, fixMark + "\n" + fixMark},
			want: []string{"line 25, \"- Bug fix: could never work before\", is not the bug fix " +
				"mark"},
		},
		"a field line under a section that is not a bucket, after an entry": {
			edits: []string{"## Wire behaviour\n", "## Notes\n\n- v1: notes\n"},
			want: []string{"- MIGRATION.md:40: \"- v1: notes\" is outside an entry; put it under " +
				"an entry's heading"},
		},
		"a field line right after the start of the appendix": {
			edits: []string{"## Wire behaviour\n", appendixBegin + "\n- v1: notes\n"},
			want:  []string{"- MIGRATION.md:39: \"- v1: notes\" is outside an entry"},
		},
		"a models type that v2 no longer exports": {
			file: v2SurfaceFile,
			edits: []string{
				"models: type User struct\nmodels: type User struct, Key string\n", "",
			},
			want: []string{
				"- models.User (type) is in no entry",
				"- the models appendix of MIGRATION.md is not up to date; run apisurface -mode " +
					"migration -write",
			},
		},
		"no appendix": {
			edits: []string{fixtureAppendix, ""},
			want: []string{"- MIGRATION.md has no models appendix: add a line " + appendixBegin +
				" and, after it, a line " + appendixEnd + ", then run apisurface -mode " +
				"migration -write"},
		},
		"an appendix without its end": {
			edits: []string{appendixEnd, ""},
			want:  []string{"- MIGRATION.md has no models appendix"},
		},
		"two appendixes, the first on the first line": {
			edits: []string{"# Migrating\n", fixtureAppendix + "\n# Migrating\n"},
			want: []string{
				"- MIGRATION.md:57: a second <!-- apisurface:models:begin -->; keep one models " +
					"appendix",
				"- MIGRATION.md:65: a second <!-- apisurface:models:end -->; keep one models " +
					"appendix",
			},
		},
		"an appendix end before its begin": {
			edits: []string{"## Appendix\n", "## Appendix\n" + appendixEnd + "\n"},
			want:  []string{appendixEnd + " before " + appendixBegin},
		},
		"a link to an entry ID that the guide does not have": {
			edits: []string{"(#M-users-1)", "(#M-users-9)"},
			want: []string{
				"- MIGRATION.md:44: the link #M-users-9 names no anchor of MIGRATION.md;",
				"- MIGRATION.md:19 (M-users-1): the entry is marked \"- Bug fix: could never " +
					"work before\", and the section \"Calls that could never work in v1\" does " +
					"not link it; add a list item with [M-users-1](#M-users-1)",
			},
		},
		"a link in CHANGELOG.md to an entry ID that the guide does not have": {
			file:  changelogFile,
			edits: []string{"MIGRATION.md#M-module-1", "MIGRATION.md#M-module-9"},
			want: []string{"- CHANGELOG.md:5: the link MIGRATION.md#M-module-9 names no anchor " +
				"of MIGRATION.md;"},
		},
		"a link in README.md to a heading that it does not have": {
			file: readmeFile, edits: []string{"(#status)", "(#state)"},
			want: []string{"- README.md:3: the link #state names no anchor of README.md;"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			file := cmp.Or(tc.file, migrationFile)
			content := fixtureMigration()[file]
			for edit := range slices.Chunk(tc.edits, 2) {
				content = replaced(t, content, edit[0], edit[1])
			}
			dir := migrationRepo(t, map[string]string{file: content})
			code, out := runTool(t, system{}, "-mode", "migration", "-root", dir)
			wantRun(t, code, out, exitFailed, tc.want...)
			if got := lastLine(out); !strings.HasPrefix(got, "FAIL: ") {
				t.Errorf("the last line is %q, want the verdict", got)
			}
		})
	}
}

func TestMigrationAccepts(t *testing.T) {
	guide := replaced(t, fixtureGuide, "<a id=\"M-members-1\"></a>\n",
		"<a id=\"M-members-1\"></a>\n\n \n") // blank lines between an anchor and its heading
	guide = replaced(t, guide, "No entries yet.", "No entries yet; no secrets.")
	dir := migrationRepo(t, map[string]string{migrationFile: guide})
	code, out := runTool(t, system{}, "-mode", "migration", "-root", dir)
	wantRun(t, code, out, exitPassed, "PASS: each of the 4 v1 items is covered once")
}

func TestMigrationDidNotRun(t *testing.T) {
	for name, tc := range map[string]struct {
		changes map[string]string
		want    string
	}{
		"no v1 surface": {map[string]string{surfaceFile: ""}, "v1-surface.txt: no such file"},
		"no guide":      {map[string]string{migrationFile: ""}, "MIGRATION.md: no such file"},
		"no CHANGELOG.md": {
			map[string]string{changelogFile: ""}, "CHANGELOG.md: no such file",
		},
		"no README.md": {map[string]string{readmeFile: ""}, "README.md: no such file"},
		"a malformed v1 surface": {
			changes: map[string]string{surfaceFile: "a api.Users\n"},
			want: "DID NOT RUN: tools/migration/v1-surface.txt: line 1 is not <block> <id> " +
				"<details>",
		},
		"a v2 surface line apisurface does not know": {
			changes: map[string]string{v2SurfaceFile: "permit: type Client struct\n" +
				"permit: interface Client\n"},
			want: "DID NOT RUN: reading v2's surface: testdata/api-surface.txt:2: \"permit: " +
				"interface Client\" is not <package>: <declaration> as internal/surface writes it",
		},
		"no v2 surface": {
			changes: map[string]string{v2SurfaceFile: ""},
			want:    "DID NOT RUN: reading v2's surface: open ",
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := migrationRepo(t, tc.changes)
			code, out := runTool(t, system{}, "-mode", "migration", "-root", dir)
			wantRun(t, code, out, exitDidNotRun, tc.want)
			if got := lastLine(out); !strings.HasPrefix(got, "DID NOT RUN: ") {
				t.Errorf("the last line is %q, want the verdict", got)
			}
		})
	}
}

func TestMigrationWrite(t *testing.T) {
	stale := replaced(t, fixtureGuide, fixtureAppendix, appendixBegin+"\nold\n"+appendixEnd)
	dir := migrationRepo(t, map[string]string{migrationFile: stale})
	code, out := runTool(t, system{}, "-mode", "migration", "-root", dir, "-write")
	wantRun(t, code, out, exitPassed, "wrote the models appendix of MIGRATION.md\n", "PASS: ")
	got, err := os.ReadFile(filepath.Join(dir, migrationFile))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != fixtureGuide {
		t.Errorf("-write wrote\n%s\nwant\n%s", got, fixtureGuide)
	}
	code, out = runTool(t, system{}, "-mode", "migration", "-root", dir, "-write")
	wantRun(t, code, out, exitPassed)
	if strings.Contains(out, "wrote") {
		t.Errorf("-write rewrote an appendix that was up to date:\n%s", out)
	}

	// An appendix on the first line.
	rest := replaced(t, fixtureGuide, fixtureAppendix, "")
	dir = migrationRepo(t, map[string]string{
		migrationFile: appendixBegin + "\nold\n" + appendixEnd + "\n" + rest,
	})
	code, out = runTool(t, system{}, "-mode", "migration", "-root", dir, "-write")
	wantRun(t, code, out, exitPassed, "wrote the models appendix of MIGRATION.md\n")
	got, err = os.ReadFile(filepath.Join(dir, migrationFile))
	if err != nil {
		t.Fatal(err)
	}
	if want := fixtureAppendix + "\n" + rest; string(got) != want {
		t.Errorf("-write wrote\n%s\nwant\n%s", got, want)
	}

	// -write fixes the appendix even when another problem fails the check.
	dir = migrationRepo(t, map[string]string{
		migrationFile: replaced(t, stale, "`api.Users.Create`", "`api.Gone`"),
	})
	code, out = runTool(t, system{}, "-mode", "migration", "-root", dir, "-write")
	wantRun(t, code, out, exitFailed, "wrote the models appendix", "`api.Gone` matches nothing")
	if strings.Contains(out, "not up to date") {
		t.Errorf("-write reported the appendix it wrote as stale:\n%s", out)
	}
}

func TestAppendix(t *testing.T) {
	items := []item{
		{block: blockIdentifiers, id: "api.Users", details: "type"},
		{block: blockModels, id: "models.A", details: "type"},
		{block: blockModels, id: "models.B", details: "type"},
		{block: blockModels, id: "models.C", details: "type"},
		{block: blockModels, id: "models.D", details: "type"},
	}
	cov := coverage{
		"models.A": {{id: "M-models-2", v2: []string{"`models.X` | or `models.Y`"}}},
		"models.C": {{id: "M-models-3", v2: []string{notExposed}}},
	}
	v2 := v2Surface{models: map[string]bool{"models.A": true, "models.B": true}}
	want := []string{
		appendixBegin,
		"<!-- apisurface -mode migration -write writes this table; do not edit it. -->",
		"",
		"| v1 | v2 |",
		"| --- | --- |",
		"| `models.A` | `models.X` \\| or `models.Y` ([M-models-2](#M-models-2)) |",
		"| `models.B` | `models.B` |",
		"| `models.C` | not exposed in v2 ([M-models-3](#M-models-3)) |",
		"",
		appendixEnd,
	}
	if got := appendix(items, cov, v2); !slices.Equal(got, want) {
		t.Errorf("appendix =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestReference(t *testing.T) {
	for value, want := range map[string]string{
		"`api.Users.Create`":               "api.Users.Create",
		"`api.Users.*`, and more":          "api.Users.*",
		"replaced by `permit.Client`":      "permit.Client",
		"replaced by `permit.Client` soon": "permit.Client",
		"the module `example.com/sdk`":     "",
		"replaced by the client":           "",
		"not exposed in v2":                "",
		"`unterminated":                    "`",
		"``":                               "`",
		"":                                 "",
	} {
		if got := reference(value); got != want {
			t.Errorf("reference(%q) = %q, want %q", value, got, want)
		}
	}
}

func TestIsExclusionReason(t *testing.T) {
	for _, reason := range append([]string{notExposed}, exclusionReasons...) {
		s := reason
		if reason != notExposed {
			s = notExposed + ": " + reason
		}
		if !isExclusionReason(s) {
			t.Errorf("isExclusionReason(%q) = false, want true", s)
		}
	}
	for _, s := range []string{
		"", "account administration", "not exposed in v2:", "not exposed in v2: ",
		"not exposed in v2:account administration", "Not exposed in v2", "not exposed in v2.",
		"not exposed in v2: EAP.", "not exposed in v2: eap",
	} {
		if isExclusionReason(s) {
			t.Errorf("isExclusionReason(%q) = true, want false", s)
		}
	}
}

func TestIDsKept(t *testing.T) {
	t.Parallel()
	dir := newRepo(t, fixtureMigration())
	base := gitIn(t, dir, "rev-parse", "HEAD")
	withEntry := func(id string) map[string]string {
		return map[string]string{migrationFile: replaced(t, fixtureGuide, "## Wire behaviour\n",
			"## Wire behaviour\n\n<a id=\""+id+"\"></a>\n### "+id+": A change\n\n- v1: retries\n"+
				"- v2: retries\n\n")}
	}
	writeFiles(t, dir, withEntry("M-retry-1"))
	commitAll(t, dir, "add M-retry-1")
	code, out := runTool(t, system{}, "-mode", "migration", "-root", dir, "-ids-base", base)
	wantRun(t, code, out, exitPassed)

	// A commit that renumbers an entry drops its old ID.
	writeFiles(t, dir, withEntry("M-retry-2"))
	renumbered := commitAll(t, dir, "renumber M-retry-1")
	code, out = runTool(t, system{}, "-mode", "migration", "-root", dir, "-ids-base", base)
	wantRun(t, code, out, exitFailed, "- commit "+renumbered[:12]+" removes the entry M-retry-1 "+
		"from MIGRATION.md; an entry ID is never removed or renumbered: restore it, and give a "+
		"new entry a new ID\n", "FAIL: 1 problem\n")
	code, out = runTool(t, system{}, "-mode", "migration", "-root", dir)
	wantRun(t, code, out, exitPassed)

	// A history that starts without MIGRATION.md, as the pull request that adds it does.
	empty := newRepo(t, map[string]string{"README.md": "v1\n"})
	first := gitIn(t, empty, "rev-parse", "HEAD")
	writeFiles(t, empty, fixtureMigration())
	commitAll(t, empty, "add the migration files")
	code, out = runTool(t, system{}, "-mode", "migration", "-root", empty, "-ids-base", first)
	wantRun(t, code, out, exitPassed)

	// A range that holds a root commit, which has no MIGRATION.md before it: the base is on a
	// history of its own.
	gitIn(t, empty, "checkout", "--quiet", "--orphan", "other")
	gitIn(t, empty, "rm", "--quiet", "-r", "--cached", ".")
	commitAll(t, empty, "an unrelated history")
	other := gitIn(t, empty, "rev-parse", "HEAD")
	gitIn(t, empty, "checkout", "--quiet", "--force", "main")
	code, out = runTool(t, system{}, "-mode", "migration", "-root", empty, "-ids-base", other)
	wantRun(t, code, out, exitPassed)

	code, out = runTool(t, system{}, "-mode", "migration", "-root", dir, "-ids-base", "nope")
	wantRun(t, code, out, exitDidNotRun, "DID NOT RUN: git rev-list --reverse nope..HEAD")
}

func TestEntryIDs(t *testing.T) {
	const content = "<a id=\"M-users-1\"></a>\n### M-users-1: A\n<a id=\"top\"></a>\n" +
		"See <a id=\"M-users-2\"></a>\n<a id=\"M-users-0\"></a>\n" +
		"<a id=\"M-users\"></a>\n<a id=\"M-api-keys-12\"></a>"
	want := []string{"M-users-1", "M-api-keys-12"}
	if got := entryIDs([]byte(content)); !slices.Equal(got, want) {
		t.Errorf("entryIDs = %q, want %q", got, want)
	}
}
