package permit

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/validate"
	"github.com/permitio/permit-golang/v2/models"
)

// TestBulkBodies checks the body of each bulk call of the users, the tenants and the resource
// instances byte for byte: the items of a create or a replace, where a field that is its zero value
// is left out, unless the item requires it, as the resource instance of a tenant alone shows; the
// keys of a delete as they are given; and nil items and keys, which send [].
func TestBulkBodies(t *testing.T) {
	users := []models.UserCreate{
		{
			Key: "idp|dave@example.com", Email: "dave@example.com", FirstName: "Dave",
			LastName: "Smith", Attributes: models.Attributes{"tier": "gold"},
			RoleAssignments: []models.UserRoleCreate{
				{Role: "editor", Tenant: "tenant-a"},
				{Role: "owner", ResourceInstance: "document:doc-1"},
			},
		},
		{Key: "alice"},
	}
	tenants := []models.TenantCreate{
		{
			Key: "tenant-a", Name: "Tenant A", Description: "The first tenant",
			Attributes: models.Attributes{},
		},
		{Key: "tenant-b", Name: "Tenant B"},
	}
	instances := []models.ResourceInstanceCreate{
		{
			Key: "doc-1", Tenant: "tenant-a", Resource: "document",
			Attributes: models.Attributes{"owner": "alice"},
		},
		{Tenant: "tenant-b"},
	}
	createUsers := func(users []models.UserCreate) goldenCall {
		return func(ctx context.Context, c *Client) error { return c.Users.BulkCreate(ctx, users) }
	}
	replaceUsers := func(users []models.UserCreate) goldenCall {
		return func(ctx context.Context, c *Client) error { return c.Users.BulkReplace(ctx, users) }
	}
	deleteUsers := func(keys ...string) goldenCall {
		return func(ctx context.Context, c *Client) error { return c.Users.BulkDelete(ctx, keys) }
	}
	createTenants := func(tenants []models.TenantCreate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			return c.Tenants.BulkCreate(ctx, tenants)
		}
	}
	deleteTenants := func(keys ...string) goldenCall {
		return func(ctx context.Context, c *Client) error { return c.Tenants.BulkDelete(ctx, keys) }
	}
	replaceInstances := func(instances []models.ResourceInstanceCreate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			return c.ResourceInstances.BulkReplace(ctx, instances)
		}
	}
	deleteInstances := func(instances ...string) goldenCall {
		return func(ctx context.Context, c *Client) error {
			return c.ResourceInstances.BulkDelete(ctx, instances)
		}
	}
	checkGoldenBodies(t, map[string]goldenCall{
		"bulk_create_users.items":               createUsers(users),
		"bulk_create_users.empty":               createUsers(nil),
		"bulk_replace_users.items":              replaceUsers(users),
		"bulk_replace_users.empty":              replaceUsers(nil),
		"bulk_delete_users.items":               deleteUsers("idp|dave@example.com", "alice"),
		"bulk_delete_users.empty":               deleteUsers(),
		"bulk_create_tenants.items":             createTenants(tenants),
		"bulk_create_tenants.empty":             createTenants(nil),
		"bulk_delete_tenants.items":             deleteTenants("tenant-a", "tenant-b"),
		"bulk_delete_tenants.empty":             deleteTenants(),
		"bulk_replace_resource_instances.items": replaceInstances(instances),
		"bulk_replace_resource_instances.empty": replaceInstances(nil),
		"bulk_delete_resource_instances.items": deleteInstances(
			"document:doc-1", "folder:doc-2"),
		"bulk_delete_resource_instances.empty": deleteInstances(),
	})
}

// TestBulkReplaceInstanceWithoutTenant checks that BulkReplace of resource instances, one of
// which has no tenant, is an error that matches ErrInvalidConfig with the rule
// resource-instance.tenant.empty and the index of the first such instance, as Create refuses one,
// and sends no request, not even the lookup of the scope of a client without WithScope, also
// through the PDP container and through a copy of WaitForSync.
func TestBulkReplaceInstanceWithoutTenant(t *testing.T) {
	instances := []models.ResourceInstanceCreate{
		{Key: "doc-1", Tenant: "tenant-a", Resource: "document"},
		{Key: "doc-2", Tenant: "tenant-a", Resource: "document"},
		{Key: "doc-3", Resource: "document", Attributes: models.Attributes{"a": 1}},
		{Key: "doc-4", Resource: "document"},
	}
	want := "permit: invalid configuration: bulk_replace_resource_instances: instances[2]: " +
		validate.ResourceInstanceTenantEmpty.Message
	for _, opts := range [][]Option{nil, {WithScope("p", "e")}, {WithFactsViaPDP()}} {
		api, pdp := mockpermit.NewAPI(t), mockpermit.NewPDP(t)
		s := decisionClient(t, api, pdp, opts...).ResourceInstances
		for _, s := range []*ResourceInstancesService{s, s.WaitForSync(time.Second)} {
			err := s.BulkReplace(t.Context(), instances)
			if !errors.Is(err, ErrInvalidConfig) || err.Error() != want {
				t.Errorf("BulkReplace of an instance without a tenant with %d options returned "+
					"%v; want %q", len(opts), err, want)
			}
		}
		api.AssertUntouched()
		pdp.AssertUntouched()
	}
}
