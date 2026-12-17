package permit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/internal/wire"
	"github.com/permitio/permit-golang/v2/models"
)

// The routes of the environments that the tests use, as mockpermit.Server.Handle takes them.
const (
	createEnvironmentRoute = "POST /v2/projects/{proj_id}/envs"
	updateEnvironmentRoute = "PATCH /v2/projects/{proj_id}/envs/{env_id}"
	statsEnvironmentRoute  = "GET /v2/projects/{proj_id}/envs/{env_id}/stats"
	copyEnvironmentRoute   = "POST /v2/projects/{proj_id}/envs/{env_id}/copy"
	copyAsyncRoute         = "POST /v2/projects/{proj_id}/envs/{env_id}/copy/async"
	copyResultRoute        = "GET /v2/projects/{proj_id}/envs/{env_id}/copy/async/{task_id}/result"
)

// environmentBody is the body of a reply of the API that holds the environment production.
const environmentBody = `{"key":"production","id":"00000000-0000-4000-8000-000000000003",` +
	`"organization_id":"00000000-0000-4000-8000-000000000001",` +
	`"project_id":"00000000-0000-4000-8000-000000000002","created_at":"2026-10-14T09:30:00Z",` +
	`"updated_at":"2026-10-14T09:30:00Z","name":"Production",` +
	`"email_configuration":"00000000-0000-4000-8000-000000000007"}`

// TestEnvironmentBodies checks the bodies of Create and Update byte for byte against the golden
// files in testdata/golden: an environment with the required fields only, and one with empty
// settings, which sends {}; the zero update, which changes nothing; an update that sends null for
// each field that takes null; and one that sets each field, the empty description, empty settings
// and an empty list of audiences among them.
// Each update body decodes back into an EnvironmentUpdate, which encodes as the same body. The
// wire case of Create sends every field, and the tests of models.JwksConfig check its own fields
// that take null.
func TestEnvironmentBodies(t *testing.T) {
	for golden, environment := range map[string]models.EnvironmentCreate{
		"create_environment.required.golden": {Key: "e", Name: "E"},
		"create_environment.empty-settings.golden": {
			Key: "e", Name: "E", Settings: models.Attributes{},
		},
	} {
		t.Run(golden, func(t *testing.T) {
			checkGolden(t, golden, createEnvironmentRoute, mockpermit.Reply{Body: environmentBody},
				func(c *Client) error {
					_, err := c.Environments.Create(t.Context(), "p", environment)
					return err
				})
		})
	}
	for golden, update := range map[string]models.EnvironmentUpdate{
		"update_environment.unset.golden": {},
		"update_environment.null.golden": {
			Description: models.Null[string](), CustomBranchName: models.Null[string](),
			JWKS: models.Null[models.JwksConfig](), Settings: models.Null[models.Attributes](),
		},
		"update_environment.values.golden": {
			Name: "E", Description: models.Some(""), CustomBranchName: models.Some("b"),
			JWKS: models.Some(models.JwksConfig{
				Audience: models.Some(models.StringList()), URL: "https://example.com/jwks",
			}),
			Settings: models.Some(models.Attributes{}),
		},
	} {
		t.Run(golden, func(t *testing.T) {
			checkGolden(t, golden, updateEnvironmentRoute, mockpermit.Reply{Body: environmentBody},
				func(c *Client) error {
					_, err := c.Environments.Update(t.Context(), "p", "e", update)
					return err
				})
			checkRoundTrip[models.EnvironmentUpdate](t, golden)
		})
	}
}

// checkRoundTrip checks that the body in the golden file testdata/golden/<golden> decodes into a
// T, which encodes back as the same body.
func checkRoundTrip[T any](t *testing.T, golden string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "golden", golden))
	if err != nil {
		t.Fatal(err)
	}
	body := strings.TrimSpace(string(data))
	var decoded T
	if err := wire.Decode([]byte(body), &decoded); err != nil {
		t.Fatalf("the body %s does not decode into a %T: %v", body, decoded, err)
	}
	if again, err := wire.Encode(decoded); err != nil || string(again) != body {
		t.Errorf("%s decodes and encodes back as %s, %v", body, again, err)
	}
}

// copyIntoQA is a copy into the existing environment qa, with nothing else set.
var copyIntoQA = models.EnvironmentCopy{TargetEnv: models.EnvironmentCopyTarget{Existing: "qa"}}

// onlyAPIRequest returns the one request that api got, and fails the test when it got another
// number of requests.
func onlyAPIRequest(t *testing.T, api *mockpermit.Server) mockpermit.Request {
	t.Helper()
	requests := api.Requests()
	if len(requests) != 1 {
		t.Fatalf("the API got %d requests, want 1", len(requests))
	}
	return requests[0]
}

// TestEnvironmentCopyBodies checks the body of a copy byte for byte against the golden files in
// testdata/golden, from Copy and from CopyAsync, which send the same body: a copy into an
// existing environment only, which leaves out the zero conflict strategy, the zero scope and
// false for the deletion of the condition sets that only the target has; and one with every
// field, a new environment and text that an encoder may escape among them, an empty list of a
// filter, which sends [], and a nil one, which it leaves out. Each body decodes back into an
// EnvironmentCopy, which encodes as the same body.
func TestEnvironmentCopyBodies(t *testing.T) {
	every := models.EnvironmentCopy{
		TargetEnv: models.EnvironmentCopyTarget{
			Existing: "qa",
			New: &models.EnvironmentCreate{
				Key: "e", Name: "<E> & F", Description: "a" + fixtures.LineSeparator + "b",
				CustomBranchName: "b", Settings: models.Attributes{"n": fixtures.TwoPow53Plus1},
			},
		},
		ConflictStrategy: models.EnvironmentCopyConflictStrategyOverwrite,
		Scope: models.EnvironmentCopyScope{
			Resources: models.EnvironmentCopyScopeFilters{
				Include: []string{"doc-*"}, Exclude: []string{"doc-old"},
			},
			Roles: models.EnvironmentCopyScopeFilters{
				Include: []string{}, Exclude: []string{"admin"},
			},
			UserSets:     models.EnvironmentCopyScopeFilters{Include: []string{"*"}},
			ResourceSets: models.EnvironmentCopyScopeFilters{Exclude: []string{"rs"}},
			CustomPolicies: models.EnvironmentCopyScopeFilters{
				Include: []string{"p<1>"}, Exclude: []string{},
			},
		},
		DeleteTargetOnlyConditionSets: true,
	}
	for golden, environmentCopy := range map[string]models.EnvironmentCopy{
		"copy_environment.existing.golden":    copyIntoQA,
		"copy_environment.every-field.golden": every,
	} {
		t.Run(golden, func(t *testing.T) {
			checkGolden(t, golden, copyEnvironmentRoute, mockpermit.Reply{Body: environmentBody},
				func(c *Client) error {
					_, err := c.Environments.Copy(t.Context(), "p", "e", environmentCopy)
					return err
				})
			checkGolden(t, golden, copyAsyncRoute, mockpermit.Reply{Body: policyGuardTaskBody},
				func(c *Client) error {
					_, err := c.Environments.CopyAsync(t.Context(), "p", "e", environmentCopy, nil)
					return err
				})
			checkRoundTrip[models.EnvironmentCopy](t, golden)
		})
	}
}
