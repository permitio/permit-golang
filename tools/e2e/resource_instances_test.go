//go:build e2e

package e2e

import (
	"context"
	"testing"

	permit "github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/models"
	"github.com/permitio/permit-golang/v2/tools/e2e/framework/seed"
)

// resourceInstanceLifecycle checks the calls of the resource instances with the
// environment-level API key of the scratch environment, and no WithScope, so that the client acts
// on the environment of its key, on an instance of its own in a resource and a tenant of its
// seed, whose keys start with the run's prefix. It registers the instance with the ledger before
// it creates it, creates it with an attribute, gets it as <resource>:<key> and by its ID,
// replaces its attributes and then removes them with {}, finds it in a page of List that filters
// by its resource, its tenant and a search for its key, and with All, and in a page of
// ListDetailed and with AllDetailed, each with a list of relationships, and deletes it, as
// deleteTwice says. The lists never hold an instance of its seed of the same resource in another
// tenant, whose key holds its key, so that only the filter of its tenant leaves that one out.
func resourceInstanceLifecycle(s *suite) func(t *testing.T) {
	return func(t *testing.T) { //nolint:thelper // A subtest that runCloud runs.
		resource := s.cfg.prefix.Key("sdk-instance-resource")
		tenant := s.cfg.prefix.Key("sdk-instance-tenant")
		key := s.cfg.prefix.Key("sdk-instance")
		other := seed.Instance{
			Resource: resource, Key: s.cfg.prefix.Key("sdk-instance-other"),
			Tenant: s.cfg.prefix.Key("sdk-instance-other-tenant"),
		}
		s.seed(t, world{
			resources: []seed.Resource{{Key: resource, Actions: []string{"read"}}},
			tenants:   []string{tenant, other.Tenant},
			instances: []seed.Instance{other},
		})
		name := resource + ":" + key
		s.register("facts", "resource_instances", name)
		c := s.client(t, s.env.APIKey())
		ctx := s.ctx(t)
		created, err := c.ResourceInstances.Create(ctx, models.ResourceInstanceCreate{
			Key: key, Tenant: tenant, Resource: resource,
			Attributes: models.Attributes{"run": key},
		})
		if err != nil {
			t.Fatalf("Create of the instance %s: %v", name, err)
		}
		if created.Key != key || created.Resource != resource || created.Tenant != tenant ||
			created.ID == "" || created.EnvironmentID != s.env.ID ||
			created.Attributes["run"] != key {
			t.Fatalf("Create returned the instance %s:%s (ID %q) of the tenant %q and the "+
				"environment %q with the attributes %v, want %s in %s and %s with the attribute "+
				"run", created.Resource, created.Key, created.ID, created.Tenant,
				created.EnvironmentID, created.Attributes, name, tenant, s.env.ID)
		}
		for _, ref := range []string{name, created.ID} {
			got, getErr := c.ResourceInstances.Get(ctx, ref)
			if getErr != nil {
				t.Fatalf("Get of the instance %s: %v", ref, getErr)
			}
			if got.ID != created.ID || got.Attributes["run"] != key {
				t.Errorf("Get of %s returned the instance %s with the attributes %v, want %s "+
					"with the attribute run", ref, got.ID, got.Attributes, created.ID)
			}
		}
		updateInstanceAttributes(ctx, t, c, name, models.Attributes{"stage": "updated"})
		updateInstanceAttributes(ctx, t, c, name, models.Attributes{})
		filters := &permit.ResourceInstancesListOptions{
			ListOptions: permit.ListOptions{PerPage: 100}, Tenant: tenant, Resource: resource,
			Search: []string{key},
		}
		listInstance(ctx, t, c, filters, created.ID, other.Key)
		s.deleteTwice(ctx, t, "the instance "+name,
			func(ctx context.Context) error { return c.ResourceInstances.Delete(ctx, name) },
			func(ctx context.Context) error {
				_, err := c.ResourceInstances.Get(ctx, created.ID)
				return err
			})
	}
}

// updateInstanceAttributes replaces the attributes of the instance name with attributes, and
// checks that Update returns the instance with them, an empty map for {}.
func updateInstanceAttributes(ctx context.Context, t *testing.T, c *permit.Client,
	name string, attributes models.Attributes,
) {
	t.Helper()
	updated, err := c.ResourceInstances.Update(ctx, name,
		models.ResourceInstanceUpdate{Attributes: models.Some(attributes)})
	if err != nil {
		t.Fatalf("Update of the attributes of the instance %s: %v", name, err)
	}
	if len(updated.Attributes) != len(attributes) ||
		updated.Attributes["stage"] != attributes["stage"] {
		t.Errorf("Update of %s to the attributes %v returned the attributes %v", name,
			attributes, updated.Attributes)
	}
}

// listInstance checks that the page of List and that of ListDetailed with opts, filters that the
// instance whose ID is id matches, and All and AllDetailed with opts, each hold the instance
// alone, the detailed ones with a list of relationships, and so not the instance whose key is
// excluded, which the filters leave out.
func listInstance(ctx context.Context, t *testing.T, c *permit.Client,
	opts *permit.ResourceInstancesListOptions, id, excluded string,
) {
	t.Helper()
	page, err := c.ResourceInstances.List(ctx, opts)
	if err != nil {
		t.Fatalf("List with the filters %+v: %v", opts, err)
	}
	all, err := allOf(c.ResourceInstances.All(ctx, opts))
	if err != nil {
		t.Fatalf("All with the filters %+v: %v", opts, err)
	}
	for call, got := range map[string][]models.ResourceInstanceRead{
		"List": page.Data, "All": all,
	} {
		if len(got) != 1 || got[0].ID != id {
			t.Errorf("%s with the filters %+v returned %+v, want the instance %s alone, and not %s",
				call, opts, got, id, excluded)
		}
	}
	detailedPage, err := c.ResourceInstances.ListDetailed(ctx, opts)
	if err != nil {
		t.Fatalf("ListDetailed with the filters %+v: %v", opts, err)
	}
	allDetailed, err := allOf(c.ResourceInstances.AllDetailed(ctx, opts))
	if err != nil {
		t.Fatalf("AllDetailed with the filters %+v: %v", opts, err)
	}
	for call, got := range map[string][]models.ResourceInstanceDetailedRead{
		"ListDetailed": detailedPage.Data, "AllDetailed": allDetailed,
	} {
		if len(got) != 1 || got[0].ID != id || got[0].Relationships == nil {
			t.Errorf("%s with the filters %+v returned %+v, want the instance %s alone, with its "+
				"relationships, and not %s", call, opts, got, id, excluded)
		}
	}
}
