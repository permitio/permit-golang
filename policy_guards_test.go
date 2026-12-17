package permit

import (
	"net/http"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/models"
)

// The routes of the policy guards that the tests use, as mockpermit.Server.Handle takes them.
const (
	createPolicyGuardScopeRoute      = "POST /v2/policy_guards/scopes"
	associatePolicyGuardProjectRoute = "POST /v2/policy_guards/scopes/{policy_guard_scope_id}/" +
		"associate"
	createPolicyGuardRuleRoute = "POST /v2/policy_guards/scopes/{policy_guard_scope_id}/rules"
	deletePolicyGuardRuleRoute = "DELETE /v2/policy_guards/scopes/{policy_guard_scope_id}/rules"
)

// The bodies of the replies of the API that hold the scope production and a task that applies
// its rules.
const (
	policyGuardScopeBody = `{"key":"production","id":"00000000-0000-4000-8000-000000000021",` +
		`"organization_id":"00000000-0000-4000-8000-000000000001",` +
		`"policy_guard_scope_details":[{"project_id":"00000000-0000-4000-8000-000000000002"}]}`
	policyGuardTaskBody = `{"task_id":"t1","status":"processing"}`
)

// The arguments of the calls of the tests of the policy guards that send a body.
var (
	policyGuardProject = models.PolicyGuardScopeAssociate{ProjectID: "my-project"}
	policyGuardRule    = models.PolicyGuardRuleCreate{
		IsAllowed: true, ResourceKey: "document", ActionKey: "read",
	}
	policyGuardRuleItem = models.PolicyGuardRuleItem{ResourceKey: "document", ActionKey: "read"}
)

// TestPolicyGuardBodies checks the bodies that the wire cases do not send byte for byte against
// the golden files in testdata/golden: a scope with its key only, and one with an empty list of
// projects, which sends []; a rule with its required fields only, which sends is_allowed false,
// and one with every field, with text that an encoder may escape; and the same two forms of a rule
// to delete.
func TestPolicyGuardBodies(t *testing.T) {
	set := func(key string) *models.PolicyGuardConditionSet {
		return &models.PolicyGuardConditionSet{
			Key: key, Attribute: "department", Operator: "equals", Value: "<R&D>",
		}
	}
	every := models.PolicyGuardRuleCreate{
		IsAllowed: true, ResourceKey: "document", RoleKey: "viewer", ActionKey: "read",
		ResourceSet: set("finance_docs"), UserSet: set("finance" + fixtures.LineSeparator),
	}
	createScope := func(scope models.PolicyGuardScopeCreate) func(c *Client) error {
		return func(c *Client) error {
			_, err := c.PolicyGuards.CreateScope(t.Context(), scope)
			return err
		}
	}
	createRule := func(rule models.PolicyGuardRuleCreate) func(c *Client) error {
		return func(c *Client) error {
			_, err := c.PolicyGuards.CreateRule(t.Context(), "production", rule, nil)
			return err
		}
	}
	deleteRule := func(rule models.PolicyGuardRuleItem) func(c *Client) error {
		return func(c *Client) error {
			return c.PolicyGuards.DeleteRule(t.Context(), "production", rule)
		}
	}
	scope := mockpermit.Reply{Body: policyGuardScopeBody}
	task := mockpermit.Reply{Body: policyGuardTaskBody}
	gone := mockpermit.Reply{Status: http.StatusNoContent}
	for _, tc := range []struct {
		golden string
		route  string
		reply  mockpermit.Reply
		call   func(c *Client) error
	}{
		{
			"create_policy_guard_scope.required.golden", createPolicyGuardScopeRoute, scope,
			createScope(models.PolicyGuardScopeCreate{Key: "production"}),
		},
		{
			"create_policy_guard_scope.no-projects.golden", createPolicyGuardScopeRoute, scope,
			createScope(models.PolicyGuardScopeCreate{
				Key: "production", Details: []models.PolicyGuardScopeDetailCreate{},
			}),
		},
		{
			"create_policy_guard_rule.required.golden", createPolicyGuardRuleRoute, task,
			createRule(models.PolicyGuardRuleCreate{ResourceKey: "document", ActionKey: "read"}),
		},
		{
			"create_policy_guard_rule.every-field.golden", createPolicyGuardRuleRoute, task,
			createRule(every),
		},
		{
			"delete_policy_guard_rule.required.golden", deletePolicyGuardRuleRoute, gone,
			deleteRule(policyGuardRuleItem),
		},
		{
			"delete_policy_guard_rule.every-field.golden", deletePolicyGuardRuleRoute, gone,
			deleteRule(models.PolicyGuardRuleItem{
				ResourceKey: every.ResourceKey, RoleKey: every.RoleKey, ActionKey: every.ActionKey,
				ResourceSet: every.ResourceSet, UserSet: every.UserSet,
			}),
		},
	} {
		t.Run(tc.golden, func(t *testing.T) {
			checkGolden(t, tc.golden, tc.route, tc.reply, tc.call)
		})
	}
}
