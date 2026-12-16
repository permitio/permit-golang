package permit

import (
	"context"
	"testing"

	"github.com/permitio/permit-golang/v2/models"
)

// TestGroupBodies checks, byte for byte against golden files, the bodies of a zero group, a zero
// membership of a user, a zero role and a zero group of a group, which the wire cases do not send:
// each field that the API requires is there, empty, and the resource type of a group, which it
// does not require, is not.
func TestGroupBodies(t *testing.T) {
	checkGoldenBodies(t, map[string]goldenCall{
		"create_group.zero": func(ctx context.Context, c *Client) error {
			_, err := c.Groups.Create(ctx, models.GroupCreate{})
			return err
		},
		"assign_user_to_group.zero": func(ctx context.Context, c *Client) error {
			_, err := c.Groups.AssignUser(ctx, "engineering", "alice", models.GroupAssignUser{})
			return err
		},
		"assign_role_to_group.zero": func(ctx context.Context, c *Client) error {
			_, err := c.Groups.AssignRole(ctx, "engineering", models.GroupAddRole{})
			return err
		},
		"assign_group_to_group.zero": func(ctx context.Context, c *Client) error {
			_, err := c.Groups.AssignGroup(ctx, "engineering", models.GroupAssignment{})
			return err
		},
	})
}
