//go:build e2e

package e2e

import (
	"context"
	"maps"
	"slices"
	"testing"

	permit "github.com/permitio/permit-golang/v2"
)

// userPermissions checks the permissions of a user who has a role in two tenants and a resource
// role on an instance in the first: UserPermissions lists an entry for each, with the role and
// its permissions, and its filters of tenants and of resource types, with a context, keep the
// entries they name. It waits until each entry holds the role and a permission of it, as the
// cloud PDP can list the roles of the user before it has the permissions of those roles.
func userPermissions(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		s.seedReports(t)
		c := s.client(t, s.env.APIKey())
		who := permit.User{Key: reportEditor}
		const inA, inB, doc1 = "__tenant:" + tenantA, "__tenant:" + tenantB, "report:doc-1"

		granted := map[string]grant{
			inA:  {role: "report-writer", permission: "report:write"},
			inB:  {role: "report-writer", permission: "report:write"},
			doc1: {role: "report-owner", permission: "report:read"},
		}
		await(t, s, "the roles and the permissions of UserPermissions",
			slices.Sorted(maps.Keys(granted)), func(ctx context.Context) ([]string, error) {
				permissions, err := c.UserPermissions(ctx, who)
				return grantedEntries(permissions, granted), err
			})

		ctx := s.ctx(t)
		permissions, err := c.UserPermissions(ctx, who, permit.WithTenants(tenantA),
			permit.WithResourceTypes("__tenant", "report"),
			permit.WithDecisionContext(map[string]any{"request": 1}))
		if err != nil {
			t.Fatalf("UserPermissions of a tenant and two resource types: %v", err)
		}
		if got := slices.Sorted(maps.Keys(permissions)); !slices.Equal(got,
			[]string{inA, doc1}) {
			t.Errorf("UserPermissions of the tenant %s has the entries %q, want %s and %s",
				tenantA, got, inA, doc1)
		}
		if p := permissions[inA]; !slices.Contains(p.Roles, "report-writer") ||
			!slices.Contains(p.Permissions, "report:write") || p.Tenant == nil ||
			p.Tenant.Key != tenantA {
			t.Errorf("the entry %s is %+v, want the role report-writer and report:write", inA, p)
		}
		if p := permissions[doc1]; !slices.Contains(p.Roles, "report-owner") ||
			!slices.Contains(p.Permissions, "report:read") || p.Resource == nil ||
			p.Resource.Type != "report" || p.Resource.Key != "doc-1" {
			t.Errorf("the entry %s is %+v, want the role report-owner and report:read", doc1, p)
		}
		instances, err := c.UserPermissions(ctx, who, permit.WithTenants(tenantA),
			permit.WithResourceTypes("report"))
		if got := slices.Sorted(maps.Keys(instances)); err != nil || !slices.Equal(got,
			[]string{doc1}) {
			t.Errorf("UserPermissions of the resource type report has the entries %q, %v; want %s",
				got, err, doc1)
		}
	}
}

// grant is a role of a user on an object, and a permission that the role gives.
type grant struct {
	role, permission string
}

// grantedEntries returns the keys of want whose entry in permissions holds the role and the
// permission that want gives the key, sorted.
func grantedEntries(permissions map[string]permit.ObjectPermissions, want map[string]grant,
) []string {
	var keys []string
	for key, g := range want {
		p := permissions[key]
		if slices.Contains(p.Roles, g.role) && slices.Contains(p.Permissions, g.permission) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

// TestGrantedEntries checks the entries that userPermissions waits for: an entry counts once it
// holds the role and the permission that the seed gives under its key, so neither an entry with
// the role and no permission, as the cloud PDP answered before the permissions of the role
// reached it, nor one with the permission and another role does, nor an entry of another key.
func TestGrantedEntries(t *testing.T) {
	want := map[string]grant{
		"__tenant:a": {role: "editor", permission: "page:edit"},
		"page:home":  {role: "owner", permission: "page:read"},
	}
	for _, tc := range []struct {
		name        string
		permissions map[string]permit.ObjectPermissions
		want        []string
	}{
		{
			name: "the roles and the permissions",
			permissions: map[string]permit.ObjectPermissions{
				"__tenant:a": {
					Roles:       []string{"editor", "tenant-association"},
					Permissions: []string{"page:read", "page:edit"},
				},
				"page:home": {Roles: []string{"owner"}, Permissions: []string{"page:read"}},
			},
			want: []string{"__tenant:a", "page:home"},
		},
		{
			name: "the roles without the permissions",
			permissions: map[string]permit.ObjectPermissions{
				"__tenant:a": {Roles: []string{"editor"}, Permissions: []string{}},
				"page:home":  {Roles: []string{"owner"}, Permissions: []string{}},
			},
		},
		{
			name: "the permission with another role",
			permissions: map[string]permit.ObjectPermissions{
				"__tenant:a": {Roles: []string{"viewer"}, Permissions: []string{"page:edit"}},
			},
		},
		{
			name: "an entry of another key",
			permissions: map[string]permit.ObjectPermissions{
				"page:other": {Roles: []string{"owner"}, Permissions: []string{"page:read"}},
			},
		},
		{name: "no entry"},
	} {
		if got := grantedEntries(tc.permissions, want); !slices.Equal(got, tc.want) {
			t.Errorf("%s: grantedEntries = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// authorizedUsers checks the users that may read an instance in its tenant: those with a role in
// the tenant, with a resource role on the instance, and with both, the first two each with that
// role assignment, and not a user with the role in another tenant. Each PDP names the resource
// role <type>#<role>; the PDP container names the role in the tenant by its key, and the cloud
// PDP __tenant#<role>.
func authorizedUsers(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		s.seedReports(t)
		c := s.client(t, s.env.APIKey())
		doc1 := permit.Resource{Type: "report", Key: "doc-1", Tenant: tenantA}
		var result permit.AuthorizedUsersResult

		await(t, s, "the users of AuthorizedUsers",
			[]string{reportEditor, reportMember, reportOwner},
			func(ctx context.Context) ([]string, error) {
				var err error
				result, err = c.AuthorizedUsers(ctx, "read", doc1,
					permit.WithDecisionContext(map[string]any{"request": true}))
				return slices.Sorted(maps.Keys(result.Users)), err
			})

		if result.Resource != "report:doc-1" || result.Tenant != tenantA {
			t.Errorf("AuthorizedUsers is about %s in %s, want report:doc-1 in %s",
				result.Resource, result.Tenant, tenantA)
		}
		tenantRole := "report-reader"
		if s.pdp == cloudPDP {
			tenantRole = "__tenant#report-reader"
		}
		for user, want := range map[string]permit.AuthorizedUserAssignment{
			reportMember: {
				User: reportMember, Tenant: tenantA, Resource: "__tenant:" + tenantA,
				Role: tenantRole,
			},
			reportOwner: {
				User: reportOwner, Tenant: tenantA, Resource: "report:doc-1",
				Role: "report#report-owner",
			},
		} {
			if !slices.Contains(result.Users[user], want) {
				t.Errorf("the role assignments of %s are %+v, want one of %+v", user,
					result.Users[user], want)
			}
		}
	}
}

// userTenants checks UserTenants, which the PDP container and the cloud PDP both serve, for a
// user with a role in two of three tenants: it returns those two.
func userTenants(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		s.seedReports(t)
		c := s.client(t, s.env.APIKey())
		await(t, s, "the tenants of UserTenants", []string{tenantA, tenantB},
			func(ctx context.Context) ([]string, error) {
				tenants, err := c.UserTenants(ctx, permit.User{Key: reportMember})
				return sortedKeys(tenants, tenantKey), err
			})
	}
}
