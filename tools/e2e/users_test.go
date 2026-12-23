//go:build e2e

package e2e

import (
	"context"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	permit "github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/internal/testkit/concurrent"
	"github.com/permitio/permit-golang/v2/models"
	"github.com/permitio/permit-golang/v2/tools/e2e/framework/seed"
)

// userLifecycle checks the calls of the users with the environment-level API key of the scratch
// environment, and no WithScope, so that the client acts on the environment of its key, on users
// of its own, whose keys start with the run's prefix and which it registers with the ledger
// before it creates them. It creates a user with a role in a tenant of its seed, gets it by its
// key and by its ID, finds it in a page of List that searches for its email and filters by its
// role, and with All, changes it with Update, which removes its first name with null, assigns
// it a second role of its seed in the tenant and removes that role again, as assignAndUnassign
// says, and deletes it, as deleteTwice says. It syncs a second user twice, as syncTwice says.
func userLifecycle(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		key, synced := s.cfg.prefix.Key("sdk-user"), s.cfg.prefix.Key("sdk-synced-user")
		role, tenant := s.cfg.prefix.Key("sdk-user-role"), s.cfg.prefix.Key("sdk-user-tenant")
		assigned := s.cfg.prefix.Key("sdk-user-assigned-role")
		s.seed(t, world{
			roles: []seed.Role{{Key: role}, {Key: assigned}}, tenants: []string{tenant},
		})
		s.register("facts", "users", key)
		s.register("facts", "users", synced)
		c := s.client(t, s.env.APIKey())
		ctx := s.ctx(t)
		email := key + "@example.com"
		created, err := c.Users.Create(ctx, models.UserCreate{
			Key: key, Email: email, FirstName: "Ada",
			Attributes:      models.Attributes{"run": key},
			RoleAssignments: []models.UserRoleCreate{{Role: role, Tenant: tenant}},
		})
		if err != nil {
			t.Fatalf("Create of the user %s: %v", key, err)
		}
		if created.Key != key || created.ID == "" || created.EnvironmentID != s.env.ID ||
			created.Attributes["run"] != key {
			t.Fatalf("Create returned the user %q (ID %q) of the environment %q with the "+
				"attributes %v, want %s in %s with the attribute run", created.Key, created.ID,
				created.EnvironmentID, created.Attributes, key, s.env.ID)
		}
		for _, ref := range []string{key, created.ID} {
			got, getErr := c.Users.Get(ctx, ref)
			if getErr != nil {
				t.Fatalf("Get of the user %s: %v", ref, getErr)
			}
			if got.ID != created.ID || got.FirstName != "Ada" {
				t.Errorf("Get of %s returned the user %s named %q, want %s named Ada", ref, got.ID,
					got.FirstName, created.ID)
			}
		}
		listUser(ctx, t, c, &permit.UsersListOptions{
			ListOptions: permit.ListOptions{PerPage: 100}, Search: email, Role: role,
		}, created.ID)
		updated, err := c.Users.Update(ctx, key, models.UserUpdate{
			FirstName: models.Null[string](), LastName: models.Some("Lovelace"),
		})
		if err != nil || updated.FirstName != "" || updated.LastName != "Lovelace" ||
			updated.Email != email {
			t.Errorf("Update of the names of %s returned %+v, %v; want the first name removed, "+
				"the last name Lovelace and the email kept", key, updated, err)
		}
		assignAndUnassign(ctx, t, c, key, models.UserRoleCreate{Role: assigned, Tenant: tenant})
		syncTwice(ctx, t, c, synced)
		s.deleteTwice(ctx, t, "the user "+key,
			func(ctx context.Context) error { return c.Users.Delete(ctx, key) },
			func(ctx context.Context) error {
				_, err := c.Users.Get(ctx, created.ID)
				return err
			})
	}
}

// listUser checks that the page of List with opts, filters that the user whose ID is id matches,
// holds the user, and that All yields it once.
func listUser(ctx context.Context, t *testing.T, c *permit.Client, opts *permit.UsersListOptions,
	id string,
) {
	t.Helper()
	isUser := func(u models.UserRead) bool { return u.ID == id }
	page, err := c.Users.List(ctx, opts)
	if err != nil || !slices.ContainsFunc(page.Data, isUser) {
		t.Errorf("List with the search %q and the role %q returned %+v, %v; want a page with "+
			"the user %s", opts.Search, opts.Role, page, err, id)
	}
	all, err := allOf(c.Users.All(ctx, nil))
	found := slices.DeleteFunc(all, func(u models.UserRead) bool { return !isUser(u) })
	if err != nil || len(found) != 1 {
		t.Errorf("All yielded the user %s %d times, %v; want once", id, len(found), err)
	}
}

// assignAndUnassign assigns the role of assignment in its tenant to the user key with AssignRole,
// twice, as the API accepts a role that the user has already, checks that both return the same role
// assignment, and that a get of the user lists the role among its roles in the tenant; then removes
// the role with UnassignRole, and checks that a get of the user no longer lists it there.
func assignAndUnassign(ctx context.Context, t *testing.T, c *permit.Client, key string,
	assignment models.UserRoleCreate,
) {
	t.Helper()
	first := ""
	for range 2 {
		got, err := c.Users.AssignRole(ctx, key, assignment)
		if err != nil || got.User != key || got.Role != assignment.Role ||
			got.Tenant != assignment.Tenant || got.ID == "" || first != "" && got.ID != first {
			t.Fatalf("AssignRole of the role %s in the tenant %s to the user %s returned %+v, "+
				"%v; want the role assignment %s", assignment.Role, assignment.Tenant, key, got,
				err, first)
		}
		first = got.ID
	}
	if !hasRole(ctx, t, c, key, assignment) {
		t.Errorf("Get of the user %s after AssignRole lists no role %s in the tenant %s", key,
			assignment.Role, assignment.Tenant)
	}
	err := c.Users.UnassignRole(ctx, key,
		models.UserRoleRemove{Role: assignment.Role, Tenant: assignment.Tenant})
	if err != nil {
		t.Fatalf("UnassignRole of the role %s in the tenant %s from the user %s: %v",
			assignment.Role, assignment.Tenant, key, err)
	}
	if hasRole(ctx, t, c, key, assignment) {
		t.Errorf("Get of the user %s after UnassignRole still lists the role %s in the tenant %s",
			key, assignment.Role, assignment.Tenant)
	}
}

// hasRole reports whether a get of the user key lists the role of assignment among the user's
// roles in its tenant, in the user's AssociatedTenants. It fails t when the get fails.
func hasRole(ctx context.Context, t *testing.T, c *permit.Client, key string,
	assignment models.UserRoleCreate,
) bool {
	t.Helper()
	user, err := c.Users.Get(ctx, key)
	if err != nil {
		t.Fatalf("Get of the user %s: %v", key, err)
	}
	return slices.ContainsFunc(user.AssociatedTenants, func(in models.UserInTenant) bool {
		return in.Tenant == assignment.Tenant && slices.Contains(in.Roles, assignment.Role)
	})
}

// syncTwice syncs the user key twice: the first sync creates it, with its first name and its
// attributes, and the second, with another email and without them, updates it, so that a get
// returns the user with the new email and the first name and the attributes that it kept, as the
// API keeps each field that a sync leaves out.
func syncTwice(ctx context.Context, t *testing.T, c *permit.Client, key string) {
	t.Helper()
	first, err := c.Users.Sync(ctx, models.UserCreate{
		Key: key, Email: "grace@example.com", FirstName: "Grace",
		Attributes: models.Attributes{"run": key},
	})
	if err != nil || !first.Created || first.User.FirstName != "Grace" {
		t.Fatalf("the first Sync of the user %s returned %+v, %v; want it created with its "+
			"first name", key, first, err)
	}
	second, err := c.Users.Sync(ctx, models.UserCreate{Key: key, Email: "grace-2@example.com"})
	if err != nil || second.Created || second.User.ID != first.User.ID {
		t.Fatalf("the second Sync of the user %s returned %+v, %v; want %s updated", key,
			second, err, first.User.ID)
	}
	got, err := c.Users.Get(ctx, key)
	if err != nil || got.FirstName != "Grace" || got.Attributes["run"] != key ||
		got.Email != "grace-2@example.com" {
		t.Errorf("Get of the user %s after the second Sync returned %+v, %v; want the email "+
			"that it sent, and the first name and the attributes that it left out kept", key,
			got, err)
	}
}

// concurrentSyncs is the number of syncs of one new user that concurrentSyncOfANewUser sends at
// once.
const concurrentSyncs = 10

// concurrentSyncOfANewUser checks that concurrentSyncs syncs of one user that the environment
// does not have, sent at once from one client, all succeed, as each is one PUT that creates or
// replaces the user, and that a get then returns the user. The ledger holds the user before the
// first sync. Each sync's context carries the scenario's recorder, and is canceled when the
// context that concurrent.Run gives the call is, so that a sync still running when Run gives up
// stops.
func concurrentSyncOfANewUser(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		key := s.cfg.prefix.Key("sdk-concurrent-user")
		s.register("facts", "users", key)
		c := s.client(t, s.env.APIKey())
		ctx := s.ctx(t)
		var created atomic.Int32
		err := concurrent.Run(t, concurrentSyncs, 2*time.Minute,
			func(runCtx context.Context, i int) error {
				callCtx, cancel := context.WithCancel(ctx)
				defer cancel()
				stop := context.AfterFunc(runCtx, cancel)
				defer stop()
				result, err := c.Users.Sync(callCtx, models.UserCreate{
					Key: key, Attributes: models.Attributes{"sync": strconv.Itoa(i)},
				})
				if err == nil && result.Created {
					created.Add(1)
				}
				return err
			})
		if err != nil {
			t.Fatalf("%d syncs of the new user %s at once: %v", concurrentSyncs, key, err)
		}
		got, err := c.Users.Get(ctx, key)
		if err != nil || got.Key != key {
			t.Fatalf("Get of the user %s after the syncs returned %+v, %v", key, got, err)
		}
		t.Logf("%d of the %d syncs created the user", created.Load(), concurrentSyncs)
	}
}
