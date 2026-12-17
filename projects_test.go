package permit

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/canary"
	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/models"
)

// The routes of the projects that the tests use, as mockpermit.Server.Handle takes them.
const (
	createProjectRoute = "POST /v2/projects"
	getProjectRoute    = "GET /v2/projects/{proj_id}"
	updateProjectRoute = "PATCH /v2/projects/{proj_id}"
)

// projectBody is the body of a reply of the API that holds the project my-project.
const projectBody = `{"key":"my-project","id":"00000000-0000-4000-8000-000000000002",` +
	`"organization_id":"00000000-0000-4000-8000-000000000001",` +
	`"created_at":"2026-10-14T09:30:00Z","updated_at":"2026-10-14T09:30:00Z","name":"My project"}`

// projectClient returns a client of api without WithScope and with opts, whose PDP is a server
// that fails the test when anything reaches it.
func projectClient(t *testing.T, api *mockpermit.Server, opts ...Option) *Client {
	t.Helper()
	pdp := mockpermit.NewPDP(t)
	t.Cleanup(pdp.AssertUntouched)
	return decisionClient(t, api, pdp, opts...)
}

// checkGolden checks that call, whose request to route the API answers with reply, returns no
// error and sends one request, whose body is the golden file testdata/golden/<golden> byte for
// byte. The client has the scope p and e.
func checkGolden(t *testing.T, golden, route string, reply mockpermit.Reply,
	call func(c *Client) error,
) {
	t.Helper()
	api := mockpermit.NewAPI(t)
	api.Handle(route, reply)
	if err := call(resourceClient(t, api)); err != nil {
		t.Fatalf("the call returned %v", err)
	}
	onlyAPIRequest(t, api).ExpectBytes(t, filepath.Join("testdata", "golden", golden))
}

// TestProjectBodies checks the bodies of Create and Update byte for byte against the golden
// files in testdata/golden: a project with the required fields only; one with an empty list of
// initial environments, which the API reads as no environments; the zero update, which changes
// nothing; an update that sends null for the description, the settings and the policy
// repository; and one that sets each field, the empty description and empty settings among them.
// The wire case of Create sends every field.
func TestProjectBodies(t *testing.T) {
	create := func(project models.ProjectCreate) func(c *Client) error {
		return func(c *Client) error {
			_, err := c.Projects.Create(t.Context(), project)
			return err
		}
	}
	update := func(change models.ProjectUpdate) func(c *Client) error {
		return func(c *Client) error {
			_, err := c.Projects.Update(t.Context(), "p", change)
			return err
		}
	}
	for _, tc := range []struct {
		golden string
		route  string
		call   func(c *Client) error
	}{
		{
			"create_project.required.golden", createProjectRoute,
			create(models.ProjectCreate{Key: "p", Name: "P"}),
		},
		{
			"create_project.no-environments.golden", createProjectRoute,
			create(models.ProjectCreate{
				Key: "p", Name: "P", InitialEnvironments: []models.EnvironmentCreate{},
			}),
		},
		{"update_project.unset.golden", updateProjectRoute, update(models.ProjectUpdate{})},
		{
			"update_project.null.golden", updateProjectRoute,
			update(models.ProjectUpdate{
				Description: models.Null[string](), Settings: models.Null[models.Attributes](),
				ActivePolicyRepoID: models.Null[string](),
			}),
		},
		{
			"update_project.values.golden", updateProjectRoute,
			update(models.ProjectUpdate{
				Name: "P", Description: models.Some(""), Settings: models.Some(models.Attributes{}),
				ActivePolicyRepoID: models.Some(fixtures.UUIDKey),
			}),
		},
	} {
		t.Run(tc.golden, func(t *testing.T) {
			checkGolden(t, tc.golden, tc.route, mockpermit.Reply{Body: projectBody}, tc.call)
		})
	}
}

// TestClientEncodesNoService checks that a Client, whose fields hold its services, encodes as
// the empty JSON object, as its doc says.
func TestClientEncodesNoService(t *testing.T) {
	clearEnv(t)
	c := mustNew(t, WithAPIKey(canary.Key("json")))
	if data, err := json.Marshal(c); err != nil || string(data) != "{}" {
		t.Errorf("json.Marshal of a Client returned %s and %v, want {}", data, err)
	}
}
