package permit

import (
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/models"
)

// The routes of the action groups of a resource whose requests have a body, as
// mockpermit.Server.Handle takes them.
const (
	createActionGroupRoute = "POST /v2/schema/{proj_id}/{env_id}/resources/{resource_id}/" +
		"action_groups"
	updateActionGroupRoute = "PATCH /v2/schema/{proj_id}/{env_id}/resources/{resource_id}/" +
		"action_groups/{action_group_id}"
)

// TestResourceActionGroupBodies checks the bodies of Create and Update byte for byte against the
// golden files in testdata/golden, with each state of the Optional fields: a create with the
// required fields only, one with empty actions and attributes, which send [] and {}, and one with
// every field; the zero update, which sends {}; an update of the name alone, which sends no
// actions; one that sends null for the description and the attributes; one that sends [] for the
// actions and {} for the attributes; and one that sets every field.
func TestResourceActionGroupBodies(t *testing.T) {
	create := func(group models.ResourceActionGroupCreate) func(c *Client) error {
		return func(c *Client) error {
			_, err := c.ResourceActionGroups.Create(t.Context(), "r", group)
			return err
		}
	}
	update := func(change models.ResourceActionGroupUpdate) func(c *Client) error {
		return func(c *Client) error {
			_, err := c.ResourceActionGroups.Update(t.Context(), "r", "g", change)
			return err
		}
	}
	attributes := models.Attributes{"n": fixtures.TwoPow53Plus1, "s": "<a> & b"}
	checkBodies(t, `{}`, []bodyCase{
		{
			"create_resource_action_group.required.golden", createActionGroupRoute,
			create(models.ResourceActionGroupCreate{Key: "g", Name: "G"}),
		},
		{
			"create_resource_action_group.empty.golden", createActionGroupRoute,
			create(models.ResourceActionGroupCreate{
				Key: "g", Name: "G", Attributes: models.Attributes{}, Actions: []string{},
			}),
		},
		{
			"create_resource_action_group.every-field.golden", createActionGroupRoute,
			create(models.ResourceActionGroupCreate{
				Key: "g", Name: "G", Description: "a" + fixtures.LineSeparator + "b",
				Attributes: attributes, Actions: []string{"read", "write"},
			}),
		},
		{
			"update_resource_action_group.unset.golden", updateActionGroupRoute,
			update(models.ResourceActionGroupUpdate{}),
		},
		{
			"update_resource_action_group.name.golden", updateActionGroupRoute,
			update(models.ResourceActionGroupUpdate{Name: "G"}),
		},
		{
			"update_resource_action_group.null.golden", updateActionGroupRoute,
			update(models.ResourceActionGroupUpdate{
				Description: models.Null[string](), Attributes: models.Null[models.Attributes](),
			}),
		},
		{
			"update_resource_action_group.empty.golden", updateActionGroupRoute,
			update(models.ResourceActionGroupUpdate{
				Attributes: models.Some(models.Attributes{}), Actions: []string{},
			}),
		},
		{
			"update_resource_action_group.values.golden", updateActionGroupRoute,
			update(models.ResourceActionGroupUpdate{
				Name: "G", Description: models.Some(""), Attributes: models.Some(attributes),
				Actions: []string{"read", "write"},
			}),
		},
	})
}
