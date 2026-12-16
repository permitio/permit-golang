//go:build e2e

package e2e

import (
	"context"
	"maps"
	"slices"
	"testing"

	permit "github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/tools/e2e/framework/seed"
)

// userPermissions checks the permissions of a user who has a role in two tenants and a resource
// role on an instance in the first: UserPermissions lists an entry for each, with the role and
// its permissions, and its filters of tenants and of resource types, with a context, keep the
// entries they name. It waits until each entry holds the role and a permission of it, as the
// cloud PDP can list the roles of the user before it has the permissions of those roles.
func userPermissions(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		const user = "permissions-user"
		s.seed(t, world{
			resources: []seed.Resource{{Key: "page", Actions: []string{"read", "edit"}}},
			roles: []seed.Role{
				{Key: "page-editor", Permissions: []string{"page:read", "page:edit"}},
			},
			resourceRoles: []seed.ResourceRole{
				{Resource: "page", Key: "page-owner", Permissions: []string{"read", "edit"}},
			},
			tenants:   []string{"permissions-a", "permissions-b"},
			users:     []string{user},
			instances: []seed.Instance{{Resource: "page", Key: "home", Tenant: "permissions-a"}},
			assignments: []seed.RoleAssignment{
				{User: user, Role: "page-editor", Tenant: "permissions-a"},
				{User: user, Role: "page-editor", Tenant: "permissions-b"},
				{
					User: user, Role: "page-owner", Tenant: "permissions-a",
					ResourceInstance: "page:home",
				},
			},
		})
		c := s.client(t, s.env.APIKey())
		who := permit.User{Key: user}
		const tenantA, tenantB, home = "__tenant:permissions-a", "__tenant:permissions-b",
			"page:home"

		granted := map[string]grant{
			tenantA: {role: "page-editor", permission: "page:edit"},
			tenantB: {role: "page-editor", permission: "page:edit"},
			home:    {role: "page-owner", permission: "page:read"},
		}
		await(t, s, "the roles and the permissions of UserPermissions",
			slices.Sorted(maps.Keys(granted)), func(ctx context.Context) ([]string, error) {
				permissions, err := c.UserPermissions(ctx, who)
				return grantedEntries(permissions, granted), err
			})

		ctx := s.ctx(t)
		permissions, err := c.UserPermissions(ctx, who, permit.WithTenants("permissions-a"),
			permit.WithResourceTypes("__tenant", "page"),
			permit.WithDecisionContext(map[string]any{"request": 1}))
		if err != nil {
			t.Fatalf("UserPermissions of a tenant and two resource types: %v", err)
		}
		if got := slices.Sorted(maps.Keys(permissions)); !slices.Equal(got,
			[]string{tenantA, home}) {
			t.Errorf("UserPermissions of the tenant permissions-a has the entries %q, want %s "+
				"and %s", got, tenantA, home)
		}
		if p := permissions[tenantA]; !slices.Contains(p.Roles, "page-editor") ||
			!slices.Contains(p.Permissions, "page:edit") || p.Tenant == nil ||
			p.Tenant.Key != "permissions-a" {
			t.Errorf("the entry %s is %+v, want the role page-editor and page:edit", tenantA, p)
		}
		if p := permissions[home]; !slices.Contains(p.Roles, "page-owner") ||
			!slices.Contains(p.Permissions, "page:read") || p.Resource == nil ||
			p.Resource.Type != "page" || p.Resource.Key != "home" {
			t.Errorf("the entry %s is %+v, want the role page-owner and page:read", home, p)
		}
		pages, err := c.UserPermissions(ctx, who, permit.WithTenants("permissions-a"),
			permit.WithResourceTypes("page"))
		if got := slices.Sorted(maps.Keys(pages)); err != nil || !slices.Equal(got,
			[]string{home}) {
			t.Errorf("UserPermissions of the resource type page has the entries %q, %v; want %s",
				got, err, home)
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

// authorizedUsers checks the users that may view an instance in its tenant: a user with a role
// in the tenant and one with a resource role on the instance, each with that role assignment,
// and not a user with the role in another tenant. Each PDP names the resource role
// <type>#<role>; the PDP container names the role in the tenant by its key, and the cloud PDP
// __tenant#<role>.
func authorizedUsers(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		const tenant, tenantUser, owner, outsider = "photos", "photos-viewer", "summer-owner",
			"archive-viewer"
		s.seed(t, world{
			resources: []seed.Resource{{Key: "album", Actions: []string{"view"}}},
			roles:     []seed.Role{{Key: "album-viewer", Permissions: []string{"album:view"}}},
			resourceRoles: []seed.ResourceRole{
				{Resource: "album", Key: "album-owner", Permissions: []string{"view"}},
			},
			tenants:   []string{tenant, "archive"},
			users:     []string{tenantUser, owner, outsider},
			instances: []seed.Instance{{Resource: "album", Key: "summer", Tenant: tenant}},
			assignments: []seed.RoleAssignment{
				{User: tenantUser, Role: "album-viewer", Tenant: tenant},
				{
					User: owner, Role: "album-owner", Tenant: tenant,
					ResourceInstance: "album:summer",
				},
				{User: outsider, Role: "album-viewer", Tenant: "archive"},
			},
		})
		c := s.client(t, s.env.APIKey())
		summer := permit.Resource{Type: "album", Key: "summer", Tenant: tenant}
		var result permit.AuthorizedUsersResult

		await(t, s, "the users of AuthorizedUsers", []string{tenantUser, owner},
			func(ctx context.Context) ([]string, error) {
				var err error
				result, err = c.AuthorizedUsers(ctx, "view", summer,
					permit.WithDecisionContext(map[string]any{"request": true}))
				return slices.Sorted(maps.Keys(result.Users)), err
			})

		if result.Resource != "album:summer" || result.Tenant != tenant {
			t.Errorf("AuthorizedUsers is about %s in %s, want album:summer in %s",
				result.Resource, result.Tenant, tenant)
		}
		tenantRole := "album-viewer"
		if s.pdp == cloudPDP {
			tenantRole = "__tenant#album-viewer"
		}
		for user, want := range map[string]permit.AuthorizedUserAssignment{
			tenantUser: {
				User: tenantUser, Tenant: tenant, Resource: "__tenant:" + tenant,
				Role: tenantRole,
			},
			owner: {
				User: owner, Tenant: tenant, Resource: "album:summer", Role: "album#album-owner",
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
		const user, role = "club-member", "roster-reader"
		s.seed(t, world{
			resources: []seed.Resource{{Key: "roster", Actions: []string{"read"}}},
			roles:     []seed.Role{{Key: role, Permissions: []string{"roster:read"}}},
			tenants:   []string{"club-1", "club-2", "club-3"},
			users:     []string{user},
			assignments: []seed.RoleAssignment{
				{User: user, Role: role, Tenant: "club-1"},
				{User: user, Role: role, Tenant: "club-2"},
			},
		})
		c := s.client(t, s.env.APIKey())
		await(t, s, "the tenants of UserTenants", []string{"club-1", "club-2"},
			func(ctx context.Context) ([]string, error) {
				tenants, err := c.UserTenants(ctx, permit.User{Key: user})
				return sortedKeys(tenants, tenantKey), err
			})
	}
}
