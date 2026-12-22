//go:build e2e

package e2e

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"testing"

	permit "github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/models"
	"github.com/permitio/permit-golang/v2/tools/e2e/framework/seed"
)

// assigned is a role assignment as a scenario compares it: its user, its role and its tenant, and
// whether it is on a resource instance, whose form the reply of a list may give in its own way.
type assigned struct {
	user, role, tenant string
	onInstance         bool
}

// sortedAssignments returns the assigned of each of list, which key gives, sorted by role, and
// then by user.
func sortedAssignments[T any](list []T, key func(T) assigned) []assigned {
	got := make([]assigned, len(list))
	for i, a := range list {
		got[i] = key(a)
	}
	slices.SortFunc(got, func(a, b assigned) int {
		return cmp.Or(cmp.Compare(a.role, b.role), cmp.Compare(a.user, b.user))
	})
	return got
}

// plainAssigned returns a, a role assignment of List, as a scenario compares it.
func plainAssigned(a models.RoleAssignmentRead) assigned {
	return assigned{a.User, a.Role, a.Tenant, a.ResourceInstance != ""}
}

// detailedAssigned returns a, a role assignment of ListDetailed, as a scenario compares it.
func detailedAssigned(a models.RoleAssignmentDetailedRead) assigned {
	return assigned{a.User.Key, a.Role.Key, a.Tenant.Key, a.ResourceInstance != nil}
}

// roleAssignmentLifecycle checks the calls of the role assignments with the environment-level API
// key of the scratch environment, and no WithScope, on a user, a role, a tenant, and a role of a
// resource on one of its instances of its own seed, whose keys start with the run's prefix. A list
// of the role assignments of the user is an empty page before any. It assigns the role in the
// tenant and the role of the resource on the instance with Assign, each registered with the ledger
// before, and each twice, as the API accepts a role that the user has already and returns the same
// role assignment, and finds both once, the one on the instance too, in the lists of the user's
// role assignments of List, All, ListDetailed and AllDetailed, and only the one on the instance in
// those lists with the filter of its resource, alone and with the instance. List and ListDetailed
// with the filter of a resource that the environment does not have, and with that of an instance of
// the resource that it does not have, each return an error that matches ErrNotFound. It removes
// both with Unassign, after which List of the user is an empty page again. Then it assigns both
// again in one request with BulkAssign, as bulkAssign says, finds both in the lists again, and
// removes both in one request with BulkUnassign, whose report counts both, after which List of the
// user is an empty page.
func roleAssignmentLifecycle(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		user, tenant := s.cfg.prefix.Key("sdk-ra-user"), s.cfg.prefix.Key("sdk-ra-tenant")
		role, viewer := s.cfg.prefix.Key("sdk-ra-role"), s.cfg.prefix.Key("sdk-ra-viewer")
		resource, instance := s.cfg.prefix.Key("sdk-ra-doc"), "doc-1"
		s.seed(t, world{
			resources: []seed.Resource{{Key: resource, Actions: []string{"read"}}},
			roles:     []seed.Role{{Key: role}},
			resourceRoles: []seed.ResourceRole{
				{Resource: resource, Key: viewer, Permissions: []string{"read"}},
			},
			tenants:   []string{tenant},
			users:     []string{user},
			instances: []seed.Instance{{Resource: resource, Key: instance, Tenant: tenant}},
		})
		c := s.client(t, s.env.APIKey())
		ctx := s.ctx(t)
		mine := &permit.RoleAssignmentsListOptions{Users: []string{user}}
		expectNone(ctx, t, c, mine)
		assignments := []seed.RoleAssignment{
			{User: user, Role: role, Tenant: tenant},
			{User: user, Role: viewer, Tenant: tenant, ResourceInstance: resource + ":" + instance},
		}
		b := seed.New(s.api, s.ledger, s.env)
		for _, a := range assignments {
			if err := b.RegisterRoleAssignment(a); err != nil {
				t.Fatalf("setup: %v", err)
			}
			first := ""
			for range 2 {
				got, err := c.RoleAssignments.Assign(ctx, models.RoleAssignmentCreate{
					User: a.User, Role: a.Role, Tenant: a.Tenant,
					ResourceInstance: a.ResourceInstance,
				})
				if err != nil || got.ID == "" || plainAssigned(*got) != (assigned{
					a.User, a.Role, a.Tenant, a.ResourceInstance != "",
				}) || first != "" && got.ID != first {
					t.Fatalf("Assign of %+v returned %+v, %v; want the role assignment %s", a, got,
						err, first)
				}
				first = got.ID
			}
		}
		want := sortedAssignments(assignments, func(a seed.RoleAssignment) assigned {
			return assigned{a.User, a.Role, a.Tenant, a.ResourceInstance != ""}
		})
		listAssignments(ctx, t, c, mine, want)
		onInstance := slices.DeleteFunc(slices.Clone(want), func(a assigned) bool {
			return !a.onInstance
		})
		listAssignments(ctx, t, c, &permit.RoleAssignmentsListOptions{
			Users: []string{user}, Resource: resource,
		}, onInstance)
		listAssignments(ctx, t, c, &permit.RoleAssignmentsListOptions{
			Users: []string{user}, Resource: resource, ResourceInstance: resource + ":" + instance,
		}, onInstance)
		for _, unknown := range []*permit.RoleAssignmentsListOptions{
			{Resource: s.cfg.prefix.Key("sdk-ra-none")},
			{ResourceInstance: resource + ":doc-none"},
		} {
			if _, err := c.RoleAssignments.List(ctx, unknown); !errors.Is(err,
				permit.ErrNotFound) {
				t.Errorf("List with %+v returned %v, want an error that matches ErrNotFound",
					*unknown, err)
			}
			if _, err := c.RoleAssignments.ListDetailed(ctx, unknown); !errors.Is(err,
				permit.ErrNotFound) {
				t.Errorf("ListDetailed with %+v returned %v, want an error that matches "+
					"ErrNotFound", *unknown, err)
			}
		}
		removals := make([]models.RoleAssignmentRemove, len(assignments))
		for i, a := range assignments {
			removals[i] = models.RoleAssignmentRemove{
				User: a.User, Role: a.Role, Tenant: a.Tenant, ResourceInstance: a.ResourceInstance,
			}
			if err := c.RoleAssignments.Unassign(ctx, removals[i]); err != nil {
				t.Fatalf("Unassign of %+v: %v", removals[i], err)
			}
		}
		expectNone(ctx, t, c, mine)
		bulkAssign(ctx, t, c, b, assignments)
		listAssignments(ctx, t, c, mine, want)
		removed, err := c.RoleAssignments.BulkUnassign(ctx, removals)
		if err != nil || removed.AssignmentsRemoved != len(removals) {
			t.Fatalf("BulkUnassign of %+v returned %+v, %v; want the report of %d", removals,
				removed, err, len(removals))
		}
		expectNone(ctx, t, c, mine)
	}
}

// bulkAssign registers each of assignments with the ledger of b, and then assigns them in one
// request with BulkAssign and the policy fail for a missing user, whose report must count each,
// and once more, whose report must count none, as the users have the roles already.
func bulkAssign(ctx context.Context, t *testing.T, c *permit.Client, b *seed.Builder,
	assignments []seed.RoleAssignment,
) {
	t.Helper()
	creates := make([]models.RoleAssignmentCreate, len(assignments))
	for i, a := range assignments {
		if err := b.RegisterRoleAssignment(a); err != nil {
			t.Fatalf("setup: %v", err)
		}
		creates[i] = models.RoleAssignmentCreate{
			User: a.User, Role: a.Role, Tenant: a.Tenant, ResourceInstance: a.ResourceInstance,
		}
	}
	opts := &permit.RoleAssignmentsBulkAssignOptions{
		MissingUserPolicy: models.MissingUserPolicyFail,
	}
	for _, want := range []int{len(creates), 0} {
		created, err := c.RoleAssignments.BulkAssign(ctx, creates, opts)
		if err != nil || created.AssignmentsCreated != want {
			t.Fatalf("BulkAssign of %+v returned %+v, %v; want the report of %d", creates, created,
				err, want)
		}
	}
}

// expectNone checks that List with opts returns a page without role assignments, whose Data is
// empty and not nil.
func expectNone(ctx context.Context, t *testing.T, c *permit.Client,
	opts *permit.RoleAssignmentsListOptions,
) {
	t.Helper()
	page, err := c.RoleAssignments.List(ctx, opts)
	if err != nil || page.Data == nil || len(page.Data) != 0 {
		t.Fatalf("List with the users %q returned %#v, %v; want a page whose Data is empty and "+
			"not nil", opts.Users, page, err)
	}
}

// listAssignments checks that List and ListDetailed with opts, and All and AllDetailed, each
// return the role assignments of want, and no other.
func listAssignments(ctx context.Context, t *testing.T, c *permit.Client,
	opts *permit.RoleAssignmentsListOptions, want []assigned,
) {
	t.Helper()
	page, err := c.RoleAssignments.List(ctx, opts)
	if err != nil {
		t.Fatalf("List with %+v: %v", *opts, err)
	}
	detailed, err := c.RoleAssignments.ListDetailed(ctx, opts)
	if err != nil {
		t.Fatalf("ListDetailed with %+v: %v", *opts, err)
	}
	all, err := allOf(c.RoleAssignments.All(ctx, opts))
	if err != nil {
		t.Fatalf("All with %+v: %v", *opts, err)
	}
	allDetailed, err := allOf(c.RoleAssignments.AllDetailed(ctx, opts))
	if err != nil {
		t.Fatalf("AllDetailed with %+v: %v", *opts, err)
	}
	for name, got := range map[string][]assigned{
		"List":         sortedAssignments(page.Data, plainAssigned),
		"All":          sortedAssignments(all, plainAssigned),
		"ListDetailed": sortedAssignments(detailed.Data, detailedAssigned),
		"AllDetailed":  sortedAssignments(allDetailed, detailedAssigned),
	} {
		if !slices.Equal(got, want) {
			t.Errorf("%s with %+v returned %+v, want %+v", name, *opts, got, want)
		}
	}
}
