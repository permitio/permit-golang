package permit

import (
	"context"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/models"
)

// derivedFromFolderOwner grants a role to the owners of the parent folder of a resource.
var derivedFromFolderOwner = models.DerivedRoleBlockEdit{
	UsersWithRole: []models.DerivedRoleRuleCreate{{
		Role: "owner", OnResource: "folder", LinkedByRelation: "parent",
	}},
	When: &models.DerivationSettings{NoDirectRolesOnObject: true},
}

// TestRoleBodies checks the bodies of the calls of the roles byte for byte: a create and a bulk
// replace with the required fields only, with empty lists and attributes, which send [] and {}, and
// with every field, whose description holds characters that an encoder may change; the zero update,
// which sends {}, one whose lists are empty, which sends [] to clear each, one that sends null for
// each field that the API clears for null, and one that sets every field; and permissions and roles
// that are nil, which send [].
func TestRoleBodies(t *testing.T) {
	const description = "<a>&" + fixtures.LineSeparator + "b"
	attributes := models.Attributes{"seats": 10, "quota": map[string]any{"max": 2.5}}
	create := func(role models.RoleCreate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.Roles.Create(ctx, role)
			return err
		}
	}
	update := func(change models.RoleUpdate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.Roles.Update(ctx, "editor", change)
			return err
		}
	}
	bulkReplace := func(roles ...models.RoleCreateBulk) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.Roles.BulkReplace(ctx, roles)
			return err
		}
	}
	checkGoldenBodies(t, map[string]goldenCall{
		"create_role.required": create(models.RoleCreate{Key: "r", Name: "R"}),
		"create_role.empty-lists": create(models.RoleCreate{
			Key: "r", Name: "R", Permissions: []string{}, Attributes: models.Attributes{},
			Extends: []string{},
		}),
		"create_role.every-field": create(models.RoleCreate{
			Key: "r", Name: "R", Description: description,
			Permissions: []string{"document:read"}, Attributes: attributes,
			Extends: []string{"viewer"}, GrantedTo: &derivedFromFolderOwner,
		}),
		"update_role.unset": update(models.RoleUpdate{}),
		"update_role.empty-lists": update(models.RoleUpdate{
			Permissions: []string{}, Extends: []string{},
		}),
		"update_role.null": update(models.RoleUpdate{
			Description: models.Null[string](), Attributes: models.Null[models.Attributes](),
			GrantedTo: models.Null[models.DerivedRoleBlockEdit](),
		}),
		"update_role.values": update(models.RoleUpdate{
			Name: "R", Description: models.Some(description),
			Permissions: []string{"document:read"}, Attributes: models.Some(models.Attributes{}),
			Extends: []string{"viewer"}, GrantedTo: models.Some(derivedFromFolderOwner),
		}),
		"assign_permissions_to_role.nil": func(ctx context.Context, c *Client) error {
			_, err := c.Roles.AssignPermissions(ctx, "editor", nil)
			return err
		},
		"remove_permissions_from_role.nil": func(ctx context.Context, c *Client) error {
			_, err := c.Roles.RemovePermissions(ctx, "editor", nil)
			return err
		},
		"bulk_create_or_replace_roles.nil": bulkReplace(),
		"bulk_create_or_replace_roles.empty-lists": bulkReplace(models.RoleCreateBulk{
			Key: "r", Name: "R", Permissions: []string{}, Attributes: models.Attributes{},
			Extends: []string{},
		}),
		"bulk_create_or_replace_roles.every-field": bulkReplace(
			models.RoleCreateBulk{
				Key: "auditor", Name: "Auditor", Description: description,
				Permissions: []string{"document:read"}, Attributes: attributes,
				Extends: []string{"viewer"}, GrantedTo: &derivedFromFolderOwner,
				Resource: "document",
			},
			models.RoleCreateBulk{Key: "viewer", Name: "Viewer"},
		),
	})
}
