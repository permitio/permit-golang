package permit

import (
	"context"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/models"
)

// TestConditionSetRuleBodies checks the bodies of Create and Delete byte for byte against the
// golden files in testdata/golden: with the required fields alone, which the body always holds,
// also when they are empty; and with every field, the flags set, and keys that an encoder may
// change, a line separator and <, > and &.
func TestConditionSetRuleBodies(t *testing.T) {
	odd := "<a>&" + fixtures.LineSeparator + "b"
	checkGoldenBodies(t, map[string]goldenCall{
		"assign_set_permissions.required": func(ctx context.Context, c *Client) error {
			_, err := c.ConditionSetRules.Create(ctx, models.ConditionSetRuleCreate{
				UserSet: "adults", Permission: "document:read", ResourceSet: "public_docs",
			})
			return err
		},
		"assign_set_permissions.empty": func(ctx context.Context, c *Client) error {
			_, err := c.ConditionSetRules.Create(ctx, models.ConditionSetRuleCreate{})
			return err
		},
		"assign_set_permissions.every-field": func(ctx context.Context, c *Client) error {
			_, err := c.ConditionSetRules.Create(ctx, models.ConditionSetRuleCreate{
				UserSet: "member", Permission: odd, ResourceSet: "document", IsRole: true,
				IsResource: true,
			})
			return err
		},
		"unassign_set_permissions.required": func(ctx context.Context, c *Client) error {
			return c.ConditionSetRules.Delete(ctx, models.ConditionSetRuleRemove{
				UserSet: "adults", Permission: "document:read", ResourceSet: "public_docs",
			})
		},
		"unassign_set_permissions.every-field": func(ctx context.Context, c *Client) error {
			return c.ConditionSetRules.Delete(ctx, models.ConditionSetRuleRemove{
				UserSet: "member", Permission: odd, ResourceSet: "document", IsRole: true,
				IsResource: true,
			})
		},
	})
}
