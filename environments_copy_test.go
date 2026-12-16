package permit

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/models"
)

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

// TestCopyResultTaskInThePath checks that CopyResult sends the ID of the task as one segment of
// the path, escaped; and that an ID that is empty, . or .., or holds a character that no escaping
// keeps in one segment, such as a / or a %, which would change the route, is an error that
// matches ErrInvalidConfig and names {task_id}, and no request.
func TestCopyResultTaskInThePath(t *testing.T) {
	for taskID, escaped := range map[string]string{
		"a b": "a%20b", "50|é": "50%7C%C3%A9", ".hidden": ".hidden",
		fixtures.UUIDKey: fixtures.UUIDKey,
	} {
		api := mockpermit.NewAPI(t)
		api.Handle(copyResultRoute, mockpermit.Reply{Body: `{"task_id":"t","status":"success"}`})
		if _, err := projectClient(t, api).Environments.CopyResult(t.Context(), "p", "e", taskID,
			nil); err != nil {
			t.Errorf("CopyResult of the task %q returned %v", taskID, err)
		}
		want := "/v2/projects/p/envs/e/copy/async/" + escaped + "/result"
		if r := onlyAPIRequest(t, api); r.RawPath != want {
			t.Errorf("CopyResult of the task %q sent %s, want %s", taskID, r.RawPath, want)
		}
	}
	for _, taskID := range []string{"", ".", "..", "a/b", "50%", "a b?c#d"} {
		api := mockpermit.NewAPI(t)
		_, err := projectClient(t, api).Environments.CopyResult(t.Context(), "p", "e", taskID,
			nil)
		if !errors.Is(err, ErrInvalidConfig) || !strings.Contains(err.Error(), "{task_id}") {
			t.Errorf("CopyResult of the task %q returned %v, want an error that matches "+
				"ErrInvalidConfig and names {task_id}", taskID, err)
		}
		api.AssertUntouched()
	}
}

// TestMalformedStatsAndCopyReplies checks that a reply in 200-299 that is not the statistics of
// an environment, an environment or a task is an *Error that names the model, and no value: a
// credential of a PDP that is not a string, whose error does not hold it, and the environment of
// a task whose audience is neither a string nor a list of strings among them.
func TestMalformedStatsAndCopyReplies(t *testing.T) {
	const prefix = "permit: "
	malformed := []string{``, `null`, `[]`, `"e"`, `{} {}`}
	for _, tc := range []struct {
		route, op, model string
		bodies           []string
		call             func(c *Client) (any, error)
	}{
		{
			statsEnvironmentRoute,
			"stats_environments: GET /v2/projects/{proj_id}/envs/{env_id}/stats",
			"models.EnvironmentStats",
			[]string{
				`{"pdp_configs":[{"client_secret":5}]}`,
				`{"pdp_configs":[{"opal_server_access_token":["opaque-listed-value"]}]}`,
				`{"stats":{"users":"many"}}`,
			},
			func(c *Client) (any, error) { return c.Environments.Stats(t.Context(), "p", "e") },
		},
		{
			copyEnvironmentRoute,
			"copy_environment: POST /v2/projects/{proj_id}/envs/{env_id}/copy",
			"models.EnvironmentRead",
			[]string{`{"key":1}`, `{"jwks":{"audience":7}}`},
			func(c *Client) (any, error) {
				return c.Environments.Copy(t.Context(), "p", "e", copyIntoQA)
			},
		},
		{
			copyAsyncRoute,
			"copy_environment_async: POST /v2/projects/{proj_id}/envs/{env_id}/copy/async",
			"models.TaskResultEnvironmentRead",
			[]string{`{"task_id":1}`, `{"result":{"jwks":{"issuer":[null]}}}`},
			func(c *Client) (any, error) {
				return c.Environments.CopyAsync(t.Context(), "p", "e", copyIntoQA, nil)
			},
		},
		{
			copyResultRoute, "get_copy_environment_async_result: GET " +
				"/v2/projects/{proj_id}/envs/{env_id}/copy/async/{task_id}/result",
			"models.TaskResultEnvironmentRead",
			[]string{`{"status":["success"]}`, `{"error":{"title":2}}`},
			func(c *Client) (any, error) {
				return c.Environments.CopyResult(t.Context(), "p", "e", "t", nil)
			},
		},
	} {
		for _, body := range append(malformed, tc.bodies...) {
			api := mockpermit.NewAPI(t)
			api.Handle(tc.route, mockpermit.Reply{Body: body})
			got, err := tc.call(projectClient(t, api))
			want := prefix + tc.op + ": status 200: the reply is not a valid " + tc.model
			if e := mustError(t, err); !isNilResult(got) || e.Error() != want ||
				strings.Contains(fmt.Sprintf("%+v", e), "opaque") {
				t.Errorf("the reply %q returned %+v and\n%v\nwant no value and\n%s", body, got,
					err, want)
			}
		}
	}
}
