package permit

import (
	"context"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/models"
)

// TestResourceRoleBodies checks the bodies of the calls of the roles of a resource byte for byte, as
// TestRoleBodies does for the roles of an environment.
func TestResourceRoleBodies(t *testing.T) {
	const description = "<a>&" + fixtures.LineSeparator + "b"
	create := func(role models.ResourceRoleCreate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.ResourceRoles.Create(ctx, "document", role)
			return err
		}
	}
	update := func(change models.ResourceRoleUpdate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.ResourceRoles.Update(ctx, "document", "editor", change)
			return err
		}
	}
	checkGoldenBodies(t, map[string]goldenCall{
		"create_resource_role.required": create(models.ResourceRoleCreate{Key: "r", Name: "R"}),
		"create_resource_role.empty-lists": create(models.ResourceRoleCreate{
			Key: "r", Name: "R", Permissions: []string{}, Attributes: models.Attributes{},
			Extends: []string{},
		}),
		"create_resource_role.every-field": create(models.ResourceRoleCreate{
			Key: "r", Name: "R", Description: description, Permissions: []string{"read"},
			Attributes: models.Attributes{"seats": 10, "quota": map[string]any{"max": 2.5}},
			Extends:    []string{"viewer"}, GrantedTo: &derivedFromFolderOwner,
		}),
		"update_resource_role.unset": update(models.ResourceRoleUpdate{}),
		"update_resource_role.empty-lists": update(models.ResourceRoleUpdate{
			Permissions: []string{}, Extends: []string{},
		}),
		"update_resource_role.null": update(models.ResourceRoleUpdate{
			Description: models.Null[string](), Attributes: models.Null[models.Attributes](),
			GrantedTo: models.Null[models.DerivedRoleBlockEdit](),
		}),
		"update_resource_role.values": update(models.ResourceRoleUpdate{
			Name: "R", Description: models.Some(description), Permissions: []string{"read"},
			Attributes: models.Some(models.Attributes{}), Extends: []string{"viewer"},
			GrantedTo: models.Some(derivedFromFolderOwner),
		}),
		"assign_permissions_to_resource_role.nil": func(ctx context.Context, c *Client) error {
			_, err := c.ResourceRoles.AssignPermissions(ctx, "document", "editor", nil)
			return err
		},
		"remove_permissions_from_resource_role.nil": func(ctx context.Context, c *Client) error {
			_, err := c.ResourceRoles.RemovePermissions(ctx, "document", "editor", nil)
			return err
		},
	})
}
