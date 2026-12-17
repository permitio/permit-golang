package main

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// TestResolve parses testdata/guide.md, with LF and with CRLF line ends, and resolves names of v1
// with it. A row whose ids and v2 are unset is a name that the guide maps to nothing.
func TestResolve(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("testdata/guide.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, lineEnd := range []string{"\n", "\r\n"} {
		g, err := parseGuide(strings.ReplaceAll(string(data), "\n", lineEnd))
		if err != nil {
			t.Fatalf("parseGuide(testdata/guide.md) with the line end %q: %v", lineEnd, err)
		}
		for _, test := range []struct {
			v1, typ string
			ids     []string
			v2      string
		}{
			{v1: "permit.New", ids: []string{"M-client-1"}},
			{v1: "config.PermitConfig.WithApiUrl", ids: []string{"M-client-1"}},
			{v1: "config.PermitBuilder"},
			// Two lines of the entry match.
			{v1: "config.PermitConfig.Build", ids: []string{"M-client-1"}},
			{v1: "api.Users.SyncUser", ids: []string{"M-users-1", "M-users-2"}},
			{v1: "api.Users.Create", ids: []string{"M-users-2"}},
			{v1: "errors.NotFound", ids: []string{"M-errors-1"}},
			{v1: "errors.Conflict"},
			// The entry has no heading.
			{v1: "api.Users.List", ids: []string{"M-users-3"}},
			// The anchor before the line has no ID of an entry.
			{v1: "api.Users.UnassignRole", ids: []string{"M-users-3"}},
			// A name is the text between the first two backquotes, when the line starts with one.
			{v1: "api.Users.All"},
			{v1: "api.Users.Update"},
			{v1: ""},
			{v1: "go 1.19"},
			// The lines are outside an entry: before the first one, in prose, after another heading
			// or section, after an anchor that starts none, and after the appendix.
			{v1: "api.Users.Delete"},
			{v1: "api.Users.Get"},
			{v1: "api.Tenants.Create"},
			{v1: "api.Roles.Create"},
			{v1: "api.Users.AssignRole"},
			{v1: "api.Users.GetAssignedRoles"},
			{v1: "api.Roles.List"},
			// The entry that names the type comes before its row in the appendix.
			{v1: "models.ResourceCreate", ids: []string{"M-models-1"}},
			{
				v1: "models.NewResourceCreate", typ: "models.ResourceCreate",
				ids: []string{"M-models-1"},
			},
			{v1: "models.TenantCreate", v2: "models.TenantCreate"},
			{v1: "models.UserCreate.SetEmail", typ: "models.UserCreate", v2: "models.UserCreate"},
			{v1: "models.ResourceId", ids: []string{"M-models-1"}},
			{v1: "models.ResourceId.Get", typ: "models.ResourceId", ids: []string{"M-models-1"}},
			// The row links one of its entries twice.
			{v1: "models.RoleUpdate", ids: []string{"M-users-1", "M-users-2"}},
			// The row names another type of v2.
			{v1: "models.RoleRead"},
			// The rows are before and after the appendix.
			{v1: "models.TenantRead"},
			{v1: "models.RoleCreate"},
			// Only the type that scan found counts, not the name.
			{v1: "models.NewTenantCreate"},
			{v1: "models.TenantCreate.Key", typ: "models.UserRead"},
		} {
			ids, v2 := g.resolve(test.v1, test.typ)
			if !slices.Equal(ids, test.ids) || v2 != test.v2 {
				t.Errorf("line end %q: resolve(%q, %q) = %q, %q; want %q, %q", lineEnd, test.v1,
					test.typ, ids, v2, test.ids, test.v2)
			}
		}
		if want := []string{"M-module-1", "M-module-3"}; !slices.Equal(g.module, want) {
			t.Errorf("line end %q: the entries of the module path are %q, want %q", lineEnd,
				g.module, want)
		}
	}
}

func TestParseGuideRejects(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"# Migrating\n\n- v1: `api.Users.Get`\n": "has no entry, an anchor such as " +
			"<a id=\"M-module-1\"></a>",
		"<a id=\"M-users-1\"></a>\n\n- v1: `api.Users.[Get`\n": "line 3: the v1: line of " +
			"M-users-1 names api.Users.[Get, which is not a valid pattern",
	} {
		if _, err := parseGuide(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("parseGuide(%q) = %v, want an error with %q", text, err, want)
		}
	}
}
