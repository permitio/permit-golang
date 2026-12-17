package permit

import (
	"context"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/models"
)

// TestResourceActionGroupBodies checks the bodies of Create and Update byte for byte against the
// golden files in testdata/golden, with each state of the Optional fields: a create with the
// required fields only, one with empty actions and attributes, which send [] and {}, and one with
// every field; the zero update, which sends {}; an update of the name alone, which sends no
// actions; one that sends null for the description and the attributes; one that sends [] for the
// actions and {} for the attributes; and one that sets every field.
func TestResourceActionGroupBodies(t *testing.T) {
	create := func(group models.ResourceActionGroupCreate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.ResourceActionGroups.Create(ctx, "r", group)
			return err
		}
	}
	update := func(change models.ResourceActionGroupUpdate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.ResourceActionGroups.Update(ctx, "r", "g", change)
			return err
		}
	}
	attributes := models.Attributes{"n": fixtures.TwoPow53Plus1, "s": "<a> & b"}
	checkGoldenBodies(t, map[string]goldenCall{
		"create_resource_action_group.required": create(models.ResourceActionGroupCreate{
			Key: "g", Name: "G",
		}),
		"create_resource_action_group.empty": create(models.ResourceActionGroupCreate{
			Key: "g", Name: "G", Attributes: models.Attributes{}, Actions: []string{},
		}),
		"create_resource_action_group.every-field": create(models.ResourceActionGroupCreate{
			Key: "g", Name: "G", Description: "a" + fixtures.LineSeparator + "b",
			Attributes: attributes, Actions: []string{"read", "write"},
		}),
		"update_resource_action_group.unset": update(models.ResourceActionGroupUpdate{}),
		"update_resource_action_group.name":  update(models.ResourceActionGroupUpdate{Name: "G"}),
		"update_resource_action_group.null": update(models.ResourceActionGroupUpdate{
			Description: models.Null[string](), Attributes: models.Null[models.Attributes](),
		}),
		"update_resource_action_group.empty": update(models.ResourceActionGroupUpdate{
			Attributes: models.Some(models.Attributes{}), Actions: []string{},
		}),
		"update_resource_action_group.values": update(models.ResourceActionGroupUpdate{
			Name: "G", Description: models.Some(""), Attributes: models.Some(attributes),
			Actions: []string{"read", "write"},
		}),
	})
}
