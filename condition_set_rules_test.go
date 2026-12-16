package permit

import (
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/models"
)

// The routes of the condition set rules whose requests have a body, as mockpermit.Server.Handle
// takes them.
const (
	createSetRuleRoute = "POST /v2/facts/{proj_id}/{env_id}/set_rules"
	deleteSetRuleRoute = "DELETE /v2/facts/{proj_id}/{env_id}/set_rules"
)

// TestConditionSetRuleBodies checks the bodies of Create and Delete byte for byte against the
// golden files in testdata/golden: with the required fields alone, which the body always holds,
// also when they are empty; and with every field, the flags set, and keys that an encoder may
// change, a line separator and <, > and &.
func TestConditionSetRuleBodies(t *testing.T) {
	odd := "<a>&" + fixtures.LineSeparator + "b"
	checkBodies(t, `[]`, []bodyCase{
		{
			"assign_set_permissions.required.golden", createSetRuleRoute,
			func(c *Client) error {
				_, err := c.ConditionSetRules.Create(t.Context(), models.ConditionSetRuleCreate{
					UserSet: "adults", Permission: "document:read", ResourceSet: "public_docs",
				})
				return err
			},
		},
		{
			"assign_set_permissions.empty.golden", createSetRuleRoute,
			func(c *Client) error {
				_, err := c.ConditionSetRules.Create(t.Context(), models.ConditionSetRuleCreate{})
				return err
			},
		},
		{
			"assign_set_permissions.every-field.golden", createSetRuleRoute,
			func(c *Client) error {
				_, err := c.ConditionSetRules.Create(t.Context(), models.ConditionSetRuleCreate{
					UserSet: "member", Permission: odd, ResourceSet: "document", IsRole: true,
					IsResource: true,
				})
				return err
			},
		},
		{
			"unassign_set_permissions.required.golden", deleteSetRuleRoute,
			func(c *Client) error {
				return c.ConditionSetRules.Delete(t.Context(), models.ConditionSetRuleRemove{
					UserSet: "adults", Permission: "document:read", ResourceSet: "public_docs",
				})
			},
		},
		{
			"unassign_set_permissions.every-field.golden", deleteSetRuleRoute,
			func(c *Client) error {
				return c.ConditionSetRules.Delete(t.Context(), models.ConditionSetRuleRemove{
					UserSet: "member", Permission: odd, ResourceSet: "document", IsRole: true,
					IsResource: true,
				})
			},
		},
	})
}
