package permit

import (
	"context"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/models"
)

// TestUserInviteBodies checks, byte for byte against golden files, the bodies that the wire cases
// do not send: a create and an update whose Optional fields are null, and empty; the zero create
// and update, which send each field that is no Optional, empty, as the API requires it, and leave
// out the others; and the zero approval, which sends the email address and the key, empty, and {}
// for its attributes.
func TestUserInviteBodies(t *testing.T) {
	null := models.ElementsUserInviteCreate{
		Key: models.Null[string](), Status: models.UserInviteStatusApproved,
		Email: "alice+invites@example.com", RoleID: fixtures.UUIDKey, TenantID: "tenant-a",
		FirstName: models.Null[string](), LastName: models.Null[string](),
		ResourceInstanceID: models.Null[string](),
	}
	empty := models.ElementsUserInviteCreate{
		Key: models.Some(""), FirstName: models.Some(""), LastName: models.Some(""),
		ResourceInstanceID: models.Some(""),
	}
	create := func(invite models.ElementsUserInviteCreate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.UserInvites.Create(ctx, invite)
			return err
		}
	}
	update := func(invite models.ElementsUserInviteUpdate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.UserInvites.Update(ctx, "invite-1", invite)
			return err
		}
	}
	checkGoldenBodies(t, map[string]goldenCall{
		"create_user_invite.null":  create(null),
		"create_user_invite.empty": create(empty),
		"create_user_invite.zero":  create(models.ElementsUserInviteCreate{}),
		"update_user_invite.null":  update(models.ElementsUserInviteUpdate(null)),
		"update_user_invite.empty": update(models.ElementsUserInviteUpdate(empty)),
		"update_user_invite.zero":  update(models.ElementsUserInviteUpdate{}),
		"approve_user_invite.zero": func(ctx context.Context, c *Client) error {
			_, err := c.UserInvites.Approve(ctx, "invite-1", models.ElementsUserInviteApprove{})
			return err
		},
	})
}
