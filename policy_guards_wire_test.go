package permit_test

import (
	"context"
	"net/http"
	"time"

	"github.com/permitio/permit-golang/v2"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/models"
)

// The error bodies of the Permit API in the wire cases of the policy guards: a key that may not
// act on the policy guards of the organization, a scope that does not exist, a key that another
// scope has already, and a field that the API rejects.
const (
	policyGuardForbiddenBody = `{"error_code":"FORBIDDEN","title":"Forbidden",` +
		`"message":"the API key may not act on the policy guards of the organization",` +
		`"id":"req-21"}`
	policyGuardNotFoundBody = `{"error_code":"NOT_FOUND","title":"Not Found",` +
		`"message":"the policy guard scope does not exist","id":"req-22"}`
	policyGuardConflictBody = `{"error_code":"CONFLICT","title":"Conflict",` +
		`"message":"a policy guard scope with the key new-scope exists already","id":"req-23"}`
	policyGuardInvalidBody = `{"detail":[{"loc":["body","is_allowed"],` +
		`"msg":"field required","type":"value_error.missing"}]}`
)

// The IDs of the scope production of the reply fixtures of the policy guards, and of the scope
// that the wire case of PolicyGuardsService.CreateScope creates.
const (
	productionScopeID = "00000000-0000-4000-8000-000000000021"
	newScopeID        = "00000000-0000-4000-8000-000000000023"
)

// fixtureScope is the scope of the reply fixture get_policy_guard_scope.200.json, which guards
// two projects.
func fixtureScope() *models.PolicyGuardScopeRead {
	return &models.PolicyGuardScopeRead{
		Key: "production", ID: productionScopeID, OrganizationID: exampleOrganizationID,
		Details: []models.PolicyGuardScopeDetail{
			{ProjectID: exampleProjectID}, {ProjectID: stagingProjectID},
		},
	}
}

// listedScopes are the scopes of the reply fixture list_policy_guard_scopes.200.json: production,
// which guards one project, and staging, which guards none.
func listedScopes() []models.PolicyGuardScopeRead {
	return []models.PolicyGuardScopeRead{
		{
			Key: "production", ID: productionScopeID, OrganizationID: exampleOrganizationID,
			Details: []models.PolicyGuardScopeDetail{{ProjectID: exampleProjectID}},
		},
		{
			Key: "staging", ID: "00000000-0000-4000-8000-000000000022",
			OrganizationID: exampleOrganizationID, Details: []models.PolicyGuardScopeDetail{},
		},
	}
}

// listedPolicyGuardRules are the rules of the reply fixture list_policy_guard_rules.200.json: one
// that allows a role, and one that denies an action to a user set on a resource set.
func listedPolicyGuardRules() []models.PolicyGuardRuleRead {
	return []models.PolicyGuardRuleRead{
		{
			IsAllowed: true, ResourceKey: "document", RoleKey: "viewer", ActionKey: "read",
			ScopeID: productionScopeID, OrganizationID: exampleOrganizationID,
			ID: "00000000-0000-4000-8000-000000000025",
		},
		{
			ResourceKey: "document", ActionKey: "delete",
			ResourceSet: &models.PolicyGuardConditionSet{
				Key: "finance_docs", Attribute: "department", Operator: "equals", Value: "finance",
			},
			UserSet: &models.PolicyGuardConditionSet{
				Key: "finance_users", Attribute: "department", Operator: "equals",
				Value: "finance",
			},
			ScopeID: productionScopeID, OrganizationID: exampleOrganizationID,
			ID: "00000000-0000-4000-8000-000000000026",
		},
	}
}

// policyGuardCases returns the wire cases of the policy guards of the organization. Each sends
// one request to the API, and none needs the scope of the client, as the routes name no project
// and no environment. The keys of the scopes hold characters that the path escapes, a slash, a
// percent sign and a letter outside ASCII, as a/b and 50%é do, and one key has a leading dot,
// .hidden, which the path sends as it is.
func policyGuardCases() []wireCase {
	const (
		scopes = "/v2/policy_guards/scopes"
		scope  = scopes + "/{policy_guard_scope_id}"
		rules  = scope + "/rules"
	)
	forbidden := func(op, method, route string) *permit.Error {
		e := projectError(op, method, route, http.StatusForbidden, policyGuardForbiddenBody)
		e.Code, e.Title, e.RequestID = "FORBIDDEN", "Forbidden", "req-21"
		e.Detail = "the API key may not act on the policy guards of the organization"
		return e
	}
	notFound := func(op, method, route string) *permit.Error {
		e := projectError(op, method, route, http.StatusNotFound, policyGuardNotFoundBody)
		e.Code, e.Title, e.RequestID = "NOT_FOUND", "Not Found", "req-22"
		e.Detail = "the policy guard scope does not exist"
		return e
	}
	listErr := projectError("list_policy_guard_scopes", http.MethodGet, scopes,
		http.StatusUnprocessableEntity, perPageBody)
	listErr.Detail = "query.per_page: ensure this value is less than or equal to 100"
	createErr := projectError("create_policy_guard_scope", http.MethodPost, scopes,
		http.StatusConflict, policyGuardConflictBody)
	createErr.Code, createErr.Title, createErr.RequestID = "CONFLICT", "Conflict", "req-23"
	createErr.Detail = "a policy guard scope with the key new-scope exists already"
	ruleErr := projectError("create_policy_guard_rule", http.MethodPost, rules,
		http.StatusUnprocessableEntity, policyGuardInvalidBody)
	ruleErr.Detail = "body.is_allowed: field required"
	project := models.PolicyGuardScopeAssociate{ProjectID: "my-project"}
	return []wireCase{
		{
			Method: "PolicyGuardsService.ListScopes",
			Op:     "list_policy_guard_scopes",
			Route:  "GET " + scopes,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.PolicyGuards.ListScopes(ctx, &permit.ListOptions{Page: 2, PerPage: 10})
			},
			Request: wireRequest{RawPath: scopes, RawQuery: "page=2&per_page=10"},
			Reply:   mockpermit.Reply{Body: replyFixture("list_policy_guard_scopes.200.json")},
			WantResult: &permit.Page[models.PolicyGuardScopeRead]{
				Data: listedScopes(), Page: 2, PerPage: 10,
			},
			ErrorReply: mockpermit.Reply{Status: http.StatusUnprocessableEntity, Body: perPageBody},
			WantErr:    listErr,
		},
		{
			Method: "PolicyGuardsService.AllScopes",
			Op:     "list_policy_guard_scopes",
			Route:  "GET " + scopes,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return firstOf(c.PolicyGuards.AllScopes(ctx, nil), 2)
			},
			Request:    wireRequest{RawPath: scopes, RawQuery: "page=1&per_page=100"},
			Reply:      mockpermit.Reply{Body: replyFixture("list_policy_guard_scopes.200.json")},
			WantResult: listedScopes(),
			ErrorReply: mockpermit.Reply{
				Status: http.StatusForbidden, Body: policyGuardForbiddenBody,
			},
			WantErr: forbidden("list_policy_guard_scopes", http.MethodGet, scopes),
		},
		{
			Method: "PolicyGuardsService.GetScope",
			Op:     "get_policy_guard_scope",
			Route:  "GET " + scope,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.PolicyGuards.GetScope(ctx, "a/b")
			},
			Request:    wireRequest{RawPath: scopes + "/a%2Fb"},
			Reply:      mockpermit.Reply{Body: replyFixture("get_policy_guard_scope.200.json")},
			WantResult: fixtureScope(),
			ErrorReply: mockpermit.Reply{
				Status: http.StatusNotFound, Body: policyGuardNotFoundBody,
			},
			WantErr: notFound("get_policy_guard_scope", http.MethodGet, scope),
		},
		{
			Method: "PolicyGuardsService.CreateScope",
			Op:     "create_policy_guard_scope",
			Route:  "POST " + scopes,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.PolicyGuards.CreateScope(ctx, models.PolicyGuardScopeCreate{
					Key:     "new-scope",
					Details: []models.PolicyGuardScopeDetailCreate{{ProjectID: "my-project"}},
				})
			},
			Request: wireRequest{
				RawPath: scopes,
				Body: `{"key":"new-scope",` +
					`"policy_guard_scope_details":[{"project_id":"my-project"}]}`,
			},
			Reply: mockpermit.Reply{Body: replyFixture("create_policy_guard_scope.200.json")},
			WantResult: &models.PolicyGuardScopeRead{
				Key: "new-scope", ID: newScopeID, OrganizationID: exampleOrganizationID,
				Details: []models.PolicyGuardScopeDetail{{ProjectID: exampleProjectID}},
			},
			ErrorReply: mockpermit.Reply{
				Status: http.StatusConflict, Body: policyGuardConflictBody,
			},
			WantErr: createErr,
		},
		{
			Method: "PolicyGuardsService.DeleteScope",
			Op:     "delete_policy_guard_scope",
			Route:  "DELETE " + scope,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return wireNoResult{}, c.PolicyGuards.DeleteScope(ctx, ".hidden")
			},
			Request:    wireRequest{RawPath: scopes + "/.hidden"},
			Reply:      mockpermit.Reply{Status: http.StatusNoContent},
			WantResult: wireNoResult{},
			ErrorReply: mockpermit.Reply{
				Status: http.StatusForbidden, Body: policyGuardForbiddenBody,
			},
			WantErr: forbidden("delete_policy_guard_scope", http.MethodDelete, scope),
		},
		{
			Method: "PolicyGuardsService.AssociateProject",
			Op:     "associate_policy_guard_scope",
			Route:  "POST " + scope + "/associate",
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.PolicyGuards.AssociateProject(ctx, "50%é", project,
					&permit.TaskOptions{Wait: 1500 * time.Millisecond})
			},
			Request: wireRequest{
				RawPath: scopes + "/50%25%C3%A9/associate", RawQuery: "wait=1.5",
				Body: `{"project_id":"my-project"}`,
			},
			Reply: mockpermit.Reply{Body: replyFixture("associate_policy_guard_scope.200.json")},
			WantResult: &models.TaskResultPolicyGuardScopeRead{
				TaskID: "00000000-0000-4000-8000-000000000024", Status: models.TaskStatusSuccess,
				Result: &models.PolicyGuardScopeRead{
					Key: "production", ID: productionScopeID,
					OrganizationID: exampleOrganizationID,
					Details:        []models.PolicyGuardScopeDetail{{ProjectID: exampleProjectID}},
				},
			},
			ErrorReply: mockpermit.Reply{
				Status: http.StatusNotFound, Body: policyGuardNotFoundBody,
			},
			WantErr: notFound("associate_policy_guard_scope", http.MethodPost,
				scope+"/associate"),
		},
		{
			Method: "PolicyGuardsService.DisassociateProject",
			Op:     "disassociate_policy_guard_scope",
			Route:  "DELETE " + scope + "/disassociate",
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return wireNoResult{}, c.PolicyGuards.DisassociateProject(ctx, "production",
					project)
			},
			Request: wireRequest{
				RawPath: scopes + "/production/disassociate", Body: `{"project_id":"my-project"}`,
			},
			Reply:      mockpermit.Reply{Status: http.StatusNoContent},
			WantResult: wireNoResult{},
			ErrorReply: mockpermit.Reply{
				Status: http.StatusNotFound, Body: policyGuardNotFoundBody,
			},
			WantErr: notFound("disassociate_policy_guard_scope", http.MethodDelete,
				scope+"/disassociate"),
		},
		{
			Method: "PolicyGuardsService.ListRules",
			Op:     "list_policy_guard_rules",
			Route:  "GET " + rules,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.PolicyGuards.ListRules(ctx, "production", &permit.ListOptions{Page: 1})
			},
			Request: wireRequest{RawPath: scopes + "/production/rules", RawQuery: "page=1"},
			Reply:   mockpermit.Reply{Body: replyFixture("list_policy_guard_rules.200.json")},
			WantResult: &permit.Page[models.PolicyGuardRuleRead]{
				Data: listedPolicyGuardRules(), Page: 1,
			},
			ErrorReply: mockpermit.Reply{
				Status: http.StatusNotFound, Body: policyGuardNotFoundBody,
			},
			WantErr: notFound("list_policy_guard_rules", http.MethodGet, rules),
		},
		{
			Method: "PolicyGuardsService.AllRules",
			Op:     "list_policy_guard_rules",
			Route:  "GET " + rules,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return firstOf(c.PolicyGuards.AllRules(ctx, "a/b", nil), 2)
			},
			Request: wireRequest{
				RawPath: scopes + "/a%2Fb/rules", RawQuery: "page=1&per_page=100",
			},
			Reply:      mockpermit.Reply{Body: replyFixture("list_policy_guard_rules.200.json")},
			WantResult: listedPolicyGuardRules(),
			ErrorReply: mockpermit.Reply{
				Status: http.StatusForbidden, Body: policyGuardForbiddenBody,
			},
			WantErr: forbidden("list_policy_guard_rules", http.MethodGet, rules),
		},
		{
			Method: "PolicyGuardsService.CreateRule",
			Op:     "create_policy_guard_rule",
			Route:  "POST " + rules,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return c.PolicyGuards.CreateRule(ctx, "production", models.PolicyGuardRuleCreate{
					IsAllowed: true, ResourceKey: "document", RoleKey: "viewer",
					ActionKey: "read",
				}, nil)
			},
			Request: wireRequest{
				RawPath: scopes + "/production/rules",
				Body: `{"is_allowed":true,"resource_key":"document","role_key":"viewer",` +
					`"action_key":"read"}`,
			},
			Reply: mockpermit.Reply{Body: replyFixture("create_policy_guard_rule.200.json")},
			WantResult: &models.TaskResultPolicyGuardScopeRead{
				TaskID: "00000000-0000-4000-8000-000000000027",
				Status: models.TaskStatusProcessing,
			},
			ErrorReply: mockpermit.Reply{
				Status: http.StatusUnprocessableEntity, Body: policyGuardInvalidBody,
			},
			WantErr: ruleErr,
		},
		{
			Method: "PolicyGuardsService.DeleteRule",
			Op:     "delete_policy_guard_rule",
			Route:  "DELETE " + rules,
			Modes:  []wireMode{apiMode},
			Call: func(ctx context.Context, c *permit.Client) (any, error) {
				return wireNoResult{}, c.PolicyGuards.DeleteRule(ctx, "production",
					models.PolicyGuardRuleItem{
						ResourceKey: "document", RoleKey: "viewer", ActionKey: "read",
					})
			},
			Request: wireRequest{
				RawPath: scopes + "/production/rules",
				Body:    `{"resource_key":"document","role_key":"viewer","action_key":"read"}`,
			},
			Reply:      mockpermit.Reply{Status: http.StatusNoContent},
			WantResult: wireNoResult{},
			ErrorReply: mockpermit.Reply{
				Status: http.StatusForbidden, Body: policyGuardForbiddenBody,
			},
			WantErr: forbidden("delete_policy_guard_rule", http.MethodDelete, rules),
		},
	}
}
