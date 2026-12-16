package permit

import (
	"context"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/transport"
	"github.com/permitio/permit-golang/v2/internal/wire"
	"github.com/permitio/permit-golang/v2/models"
)

// The routes of the users on the API, as mockpermit.Server.Handle takes them.
const (
	listUsersRoute = "GET /v2/facts/{proj_id}/{env_id}/users"
	getUserRoute   = "GET /v2/facts/{proj_id}/{env_id}/users/{user_id}"
)

// assignmentBody is the body of a reply of the API that holds a role assignment: the role
// editor of alice in the tenant tenant-a.
const assignmentBody = `{"id":"00000000-0000-4000-8000-000000000035","user":"alice",` +
	`"role":"editor","tenant":"tenant-a","user_id":"00000000-0000-4000-8000-000000000031",` +
	`"role_id":"00000000-0000-4000-8000-000000000036",` +
	`"tenant_id":"00000000-0000-4000-8000-000000000037",` +
	`"organization_id":"00000000-0000-4000-8000-000000000001",` +
	`"project_id":"00000000-0000-4000-8000-000000000002",` +
	`"environment_id":"00000000-0000-4000-8000-000000000003",` +
	`"created_at":"2026-10-15T14:00:00Z"}`

// userBody is the body of a reply of the API that holds the user alice.
const userBody = `{"key":"alice","id":"00000000-0000-4000-8000-000000000031",` +
	`"organization_id":"00000000-0000-4000-8000-000000000001",` +
	`"project_id":"00000000-0000-4000-8000-000000000002",` +
	`"environment_id":"00000000-0000-4000-8000-000000000003",` +
	`"created_at":"2026-10-14T09:30:00Z","updated_at":"2026-10-14T09:30:00Z",` +
	`"attributes":{},"associated_tenants":[]}`

// userClient returns a client of api with the scope p and e and opts, whose PDP is a server that
// fails the test when anything reaches it.
func userClient(t *testing.T, api *mockpermit.Server, opts ...Option) *Client {
	t.Helper()
	pdp := mockpermit.NewPDP(t)
	t.Cleanup(pdp.AssertUntouched)
	return decisionClient(t, api, pdp, append([]Option{WithScope("p", "e")}, opts...)...)
}

// unassignNotFoundBody is the body of a 404 of the API to an unassignment of a role that the
// user does not have.
const unassignNotFoundBody = `{"error_code":"NOT_FOUND","title":"Not Found",` +
	`"message":"the user does not have the role in the tenant"}`

// TestUserBodies checks, byte for byte against golden files, the bodies that the wire cases do not
// send: a user with the key only, which leaves every other field out; one with the empty
// attributes {} and an empty list of roles, which it sends as [], not nil; the zero update, which
// changes nothing; an update that sends null for each field; one that sets each field, the
// attributes to {}; the zero assignment, which holds the role alone, empty; and the zero
// unassignment, which holds the role and the tenant, empty.
func TestUserBodies(t *testing.T) {
	create := func(user models.UserCreate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.Users.Create(ctx, user)
			return err
		}
	}
	update := func(change models.UserUpdate) goldenCall {
		return func(ctx context.Context, c *Client) error {
			_, err := c.Users.Update(ctx, "alice", change)
			return err
		}
	}
	checkGoldenBodies(t, map[string]goldenCall{
		"create_user.required": create(models.UserCreate{Key: "alice"}),
		"create_user.empty": create(models.UserCreate{
			Key: "alice", Attributes: models.Attributes{},
			RoleAssignments: []models.UserRoleCreate{},
		}),
		"update_user.unset": update(models.UserUpdate{}),
		"update_user.null": update(models.UserUpdate{
			Email: models.Null[string](), FirstName: models.Null[string](),
			LastName: models.Null[string](), Attributes: models.Null[models.Attributes](),
		}),
		"update_user.values": update(models.UserUpdate{
			Email: models.Some("alice@example.com"), FirstName: models.Some("Alice"),
			LastName: models.Some(""), Attributes: models.Some(models.Attributes{}),
		}),
		"assign_role_to_user.empty": func(ctx context.Context, c *Client) error {
			_, err := c.Users.AssignRole(ctx, "alice", models.UserRoleCreate{})
			return err
		},
		"unassign_role_from_user.empty": func(ctx context.Context, c *Client) error {
			return c.Users.UnassignRole(ctx, "alice", models.UserRoleRemove{})
		},
	})
}

// FuzzUserRead checks the reader of a reply that holds a user on any body: it returns a user or
// an *Error that names models.UserRead, never both and never a panic, and a user that it returns
// encodes to a body that it reads back as the same user. go test runs the seeds.
func FuzzUserRead(f *testing.F) {
	for _, body := range []string{
		userBody, replyFixtureOf(f, "get_user.200.json"), ``, `null`, `[]`, `{}`, `{"key":1}`,
		`{} {}`, `{"associated_tenants":null,"attributes":null}`,
		`{"associated_tenants":[{"tenant":"t","roles":null,"status":"added_later"}]}`,
		`{"created_at":"not a time"}`, `{"attributes":{"n":1e400}}`,
	} {
		f.Add([]byte(body))
	}
	op := defaultOp(f, opGetUser)
	f.Fuzz(func(t *testing.T, body []byte) {
		user, err := decodeObject[models.UserRead](op, transport.Reply{Status: 200, Body: body})
		if (user == nil) == (err == nil) {
			t.Fatalf("the reply %q returned the user %+v and the error %v, want one of them",
				body, user, err)
		}
		if err != nil {
			if !strings.HasSuffix(err.Error(), "the reply is not a valid models.UserRead") {
				t.Fatalf("the reply %q returned %v, want the error that names the model", body,
					err)
			}
			return
		}
		encoded, err := wire.Encode(user)
		if err != nil {
			t.Fatalf("the user of the reply %q does not encode: %v", body, err)
		}
		again, err := decodeObject[models.UserRead](op, transport.Reply{Status: 200, Body: encoded})
		if err != nil {
			t.Fatalf("the user of the reply %q encodes as %s, which does not decode: %v", body,
				encoded, err)
		}
		if diff := cmp.Diff(user, again); diff != "" {
			t.Fatalf("the user of the reply %q encodes as %s, which decodes to another user "+
				"(-first +second):\n%s", body, encoded, diff)
		}
	})
}
