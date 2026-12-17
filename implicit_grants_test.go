package permit

import (
	"context"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/models"
)

// TestImplicitGrantBodies checks the bodies of the calls of the implicit grants byte for byte: a
// create and a delete of a rule with the required fields only, whose nil When is left out; a create
// whose When is the zero DerivationSettings, which sends no_direct_roles_on_object false; a create
// and a delete with every field, whose role holds characters that an encoder may change; and
// conditions whose NoDirectRolesOnObject is false and true, which both send it.
func TestImplicitGrantBodies(t *testing.T) {
	required := models.DerivedRoleRuleCreate{
		Role: "owner", OnResource: "folder", LinkedByRelation: "parent",
	}
	emptyWhen, every := required, required
	emptyWhen.When = &models.DerivationSettings{}
	every.Role = "<owner>&" + fixtures.LineSeparator
	every.When = &models.DerivationSettings{NoDirectRolesOnObject: true}
	create := func(rule models.DerivedRoleRuleCreate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.ImplicitGrants.Create(ctx, "document", "viewer", rule)
			return err
		}
	}
	remove := func(rule models.DerivedRoleRuleCreate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			return c.ImplicitGrants.Delete(ctx, "document", "viewer",
				models.DerivedRoleRuleDelete(rule))
		}
	}
	conditions := func(noDirectRoles bool) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.ImplicitGrants.UpdateConditions(ctx, "document", "viewer",
				models.DerivationSettings{NoDirectRolesOnObject: noDirectRoles})
			return err
		}
	}
	checkGoldenBodies(t, map[string]goldenCall{
		"create_implicit_grant.required":          create(required),
		"create_implicit_grant.empty-when":        create(emptyWhen),
		"create_implicit_grant.every-field":       create(every),
		"delete_implicit_grant.required":          remove(required),
		"delete_implicit_grant.every-field":       remove(every),
		"update_implicit_grants_conditions.false": conditions(false),
		"update_implicit_grants_conditions.true":  conditions(true),
	})
}
