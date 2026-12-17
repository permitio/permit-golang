package permit

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/rest"
	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/validate"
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
			Permissions: []string{"document:write", "document:read"},
			Attributes:  models.Some(models.Attributes{}),
			Extends:     []string{"viewer", "commenter"},
			GrantedTo:   models.Some(derivedFromFolderOwner),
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

// TestRolesRejectAnInvalidFilter checks that List and All return the error of an attribute filter
// that is not valid, which All yields once, and send nothing, not even the lookup of the scope.
func TestRolesRejectAnInvalidFilter(t *testing.T) {
	api := mockpermit.NewAPI(t)
	s := projectClient(t, api).Roles
	opts := &RolesListOptions{Attributes: []AttributeFilter{AttributeEquals("a", "b"), {}}}
	page, err := s.List(t.Context(), opts)
	items, errs := collect(t, s.All(t.Context(), opts))
	if page != nil || items != nil || len(errs) != 1 {
		t.Errorf("List returned %+v, and All yielded %v and the errors %v, want one error", page,
			items, errs)
	}
	want := (&configError{
		setting: "list_roles: attribute filter 2", rule: validate.ListAttributeFilterNameEmpty,
	}).Error()
	for _, err := range append(errs, err) {
		if !errors.Is(err, ErrInvalidConfig) || err.Error() != want {
			t.Errorf("the call returned %v, want %s", err, want)
		}
	}
	api.AssertUntouched()
}

// TestRolesHaveNoParentRoute checks that the registry holds no route of the parents of a role,
// which v1's AddParentRole and RemoveParentRole, and AddParent and RemoveParent of the roles of a
// resource, sent and the API's documentation does not list. A role's parents are the roles that it
// extends, which its update sets. The parents of another object, such as a group, are not a role's.
func TestRolesHaveNoParentRoute(t *testing.T) {
	for _, op := range rest.Default().Ops() {
		_, rolePath, isRole := strings.Cut(op.Route, "/roles/")
		if isRole && strings.Contains(rolePath, "/parents") {
			t.Errorf("the registry holds %s %s, a route of the parents of a role", op.Method,
				op.Route)
		}
	}
}
