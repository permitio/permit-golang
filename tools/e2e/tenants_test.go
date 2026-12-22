//go:build e2e

package e2e

import (
	"context"
	"slices"
	"testing"

	permit "github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/models"
)

// tenantLifecycle checks the calls of the tenants with the environment-level API key of the
// scratch environment, and no WithScope, so that the client acts on the environment of its key,
// on a tenant of its own, whose key starts with the run's prefix and which it registers with the
// ledger before it creates it. It creates the tenant with a description and attributes, gets it
// by its key and by its ID, lists it as a page and with All, with an attribute filter that only it
// matches and with those of a small and a large float64, which JSON writes with an exponent and the
// API compares in digits, replaces its attributes, sets them to {} and then to null, adds a user
// to it and removes the user again, as tenantMembership says, and deletes it, as deleteTwice says.
func tenantLifecycle(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		key := s.cfg.prefix.Key("sdk-tenant")
		s.register("facts", "tenants", key)
		c := s.client(t, s.env.APIKey())
		ctx := s.ctx(t)
		created, err := c.Tenants.Create(ctx, models.TenantCreate{
			Key: key, Name: key, Description: "A tenant of the Go SDK's tests",
			Attributes: models.Attributes{"run": key, "tier": "gold", "rate": 1e-7, "quota": 1e21},
		})
		if err != nil {
			t.Fatalf("Create of the tenant %s: %v", key, err)
		}
		if created.Key != key || created.ID == "" || created.EnvironmentID != s.env.ID ||
			created.Attributes["run"] != key {
			t.Fatalf("Create returned the tenant %q (ID %q) of the environment %q with the "+
				"attributes %v, want %s in %s with the attribute run", created.Key, created.ID,
				created.EnvironmentID, created.Attributes, key, s.env.ID)
		}
		for _, ref := range []string{key, created.ID} {
			got, getErr := c.Tenants.Get(ctx, ref)
			if getErr != nil {
				t.Fatalf("Get of the tenant %s: %v", ref, getErr)
			}
			if got.ID != created.ID || got.Attributes["tier"] != "gold" {
				t.Errorf("Get of %s returned the tenant %s with the attributes %v, want %s with "+
					"tier gold", ref, got.ID, got.Attributes, created.ID)
			}
		}
		filter := &permit.TenantsListOptions{
			ListOptions: permit.ListOptions{PerPage: 10},
			Attributes: []permit.AttributeFilter{
				permit.AttributeEquals("run", key), permit.AttributeEquals("rate", 1e-7),
				permit.AttributeEquals("quota", 1e21),
			},
		}
		page, err := c.Tenants.List(ctx, filter)
		if err != nil || len(page.Data) != 1 || page.Data[0].ID != created.ID {
			t.Errorf("List with the filters run=%s, rate=1e-7 and quota=1e21 returned %+v, %v; "+
				"want the tenant alone", key, page, err)
		}
		all, err := allOf(c.Tenants.All(ctx, filter))
		if err != nil || len(all) != 1 || all[0].ID != created.ID {
			t.Errorf("All with the filters run=%s, rate=1e-7 and quota=1e21 yielded %+v, %v; "+
				"want %s alone", key, all, err, created.ID)
		}
		// updateAttributes sets the attributes of the tenant to attributes with Update, and
		// checks that the tenant that it returns has want attributes: -1 for nil, as after null,
		// and else that many, an empty map that is not nil for 0.
		updateAttributes := func(attributes models.Optional[models.Attributes], want int) {
			t.Helper()
			updated, err := c.Tenants.Update(ctx, key, models.TenantUpdate{Attributes: attributes})
			if err != nil {
				t.Fatalf("Update of the attributes of the tenant %s: %v", key, err)
			}
			got := len(updated.Attributes)
			if updated.Attributes == nil {
				got = -1
			}
			if got != want {
				t.Errorf("Update returned the attributes %#v, want %d of them (-1 for nil)",
					updated.Attributes, want)
			}
		}
		updateAttributes(models.Some(models.Attributes{"run": key}), 1)
		updateAttributes(models.Some(models.Attributes{}), 0)
		updateAttributes(models.Null[models.Attributes](), -1)
		tenantMembership(ctx, t, s, c, key)
		s.deleteTwice(ctx, t, "the tenant "+key,
			func(ctx context.Context) error { return c.Tenants.Delete(ctx, key) },
			func(ctx context.Context) error {
				_, err := c.Tenants.Get(ctx, created.ID)
				return err
			})
	}
}

// tenantMembership adds a user of its own, whose key starts with the run's prefix and which it
// registers with the ledger before AddUser creates it, to the tenant with AddUser, without a
// role; finds it in a page of ListUsers and once in AllUsers of the tenant; removes it from the
// tenant with RemoveUser; and removes it again, which returns nil.
func tenantMembership(ctx context.Context, t *testing.T, s *suite, c *permit.Client,
	tenant string,
) {
	t.Helper()
	key := s.cfg.prefix.Key("sdk-tenant-user")
	s.register("facts", "users", key)
	added, err := c.Tenants.AddUser(ctx, tenant, models.UserCreate{Key: key})
	if err != nil {
		t.Fatalf("AddUser of the user %s to the tenant %s: %v", key, tenant, err)
	}
	if added.Key != key || added.ID == "" || added.EnvironmentID != s.env.ID {
		t.Fatalf("AddUser returned the user %q (ID %q) of the environment %q, want %s in %s",
			added.Key, added.ID, added.EnvironmentID, key, s.env.ID)
	}
	isAdded := func(u models.UserRead) bool { return u.ID == added.ID }
	page, err := c.Tenants.ListUsers(ctx, tenant,
		&permit.TenantUsersListOptions{ListOptions: permit.ListOptions{PerPage: 100}})
	if err != nil || !slices.ContainsFunc(page.Data, isAdded) {
		t.Errorf("ListUsers of the tenant %s returned %+v, %v; want a page with the user %s",
			tenant, page, err, added.ID)
	}
	all, err := allOf(c.Tenants.AllUsers(ctx, tenant, nil))
	if err != nil || len(all) != 1 || !isAdded(all[0]) {
		t.Errorf("AllUsers of the tenant %s yielded %+v, %v; want the user %s alone", tenant, all,
			err, added.ID)
	}
	if err := c.Tenants.RemoveUser(ctx, tenant, key); err != nil {
		t.Fatalf("RemoveUser of the user %s from the tenant %s: %v", key, tenant, err)
	}
	if err := c.Tenants.RemoveUser(ctx, tenant, key); err != nil {
		t.Errorf("RemoveUser of the user %s that the tenant %s no longer holds returned %v, "+
			"want nil", key, tenant, err)
	}
}
