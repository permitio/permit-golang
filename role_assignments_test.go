package permit

import (
	"context"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/models"
)

// TestRoleAssignmentBodies checks the bodies of BulkAssign and BulkUnassign, whose items are those
// of Assign and Unassign, byte for byte: an item in a tenant, whose user an encoder may escape; one
// on a resource instance without a tenant, which leaves the tenant out, where v1 sent an empty one;
// the zero item, which holds the user and the role, and for an unassignment the tenant, empty; and
// nil items, which send [].
func TestRoleAssignmentBodies(t *testing.T) {
	assign := func(items ...models.RoleAssignmentCreate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.RoleAssignments.BulkAssign(ctx, items, nil)
			return err
		}
	}
	unassign := func(items ...models.RoleAssignmentRemove) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.RoleAssignments.BulkUnassign(ctx, items)
			return err
		}
	}
	checkGoldenBodies(t, map[string]goldenCall{
		"bulk_assign_role.items": assign(
			models.RoleAssignmentCreate{
				User: "idp|dave@example.com", Role: "editor", Tenant: "tenant-a",
			},
			models.RoleAssignmentCreate{
				User: "alice", Role: "owner", ResourceInstance: "document:doc-1",
			},
			models.RoleAssignmentCreate{},
		),
		"bulk_assign_role.empty": assign(),
		"bulk_unassign_role.items": unassign(
			models.RoleAssignmentRemove{
				User: "idp|dave@example.com", Role: "editor", Tenant: "tenant-a",
			},
			models.RoleAssignmentRemove{
				User: "alice", Role: "owner", Tenant: "tenant-a",
				ResourceInstance: "document:doc-1",
			},
			models.RoleAssignmentRemove{},
		),
		"bulk_unassign_role.empty": unassign(),
	})
}

// TestRoleAssignmentFilterLists checks that List sends the values of a filter in the order of the
// options, and an empty one as it is given.
func TestRoleAssignmentFilterLists(t *testing.T) {
	api := mockpermit.NewAPI(t)
	api.Handle("GET /v2/facts/{proj_id}/{env_id}/role_assignments", mockpermit.Reply{Body: `[]`})
	opts := &RoleAssignmentsListOptions{Users: []string{"b", "a", ""}}
	if _, err := resourceClient(t, api).RoleAssignments.List(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	if got := onlyRequest(t, api).RawQuery; got != "user=b&user=a&user=" {
		t.Errorf("List sent the query %q, want user=b&user=a&user=", got)
	}
}

// TestBulkAssignMissingUserPolicy checks the query of BulkAssign for policies that the wire cases
// do not send: the zero options leave missing_user_policy out, and a policy that the SDK does not
// know is sent as it is given.
func TestBulkAssignMissingUserPolicy(t *testing.T) {
	for policy, want := range map[models.MissingUserPolicy]string{
		"":              "",
		"added later&x": "missing_user_policy=added+later%26x",
	} {
		api := mockpermit.NewAPI(t)
		api.Handle("POST /v2/facts/{proj_id}/{env_id}/role_assignments/bulk",
			mockpermit.Reply{Body: `{}`})
		_, err := resourceClient(t, api).RoleAssignments.BulkAssign(t.Context(), nil,
			&RoleAssignmentsBulkAssignOptions{MissingUserPolicy: policy})
		if err != nil {
			t.Fatal(err)
		}
		if got := onlyRequest(t, api).RawQuery; got != want {
			t.Errorf("BulkAssign with the policy %q sent the query %q, want %q", policy, got, want)
		}
	}
}
