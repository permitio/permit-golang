package permit

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/permitio/permit-golang/v2/internal/testkit/fixtures"
	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
	"github.com/permitio/permit-golang/v2/models"
)

// The routes of the policy guards, as mockpermit.Server.Handle takes them.
const (
	listPolicyGuardScopesRoute       = "GET /v2/policy_guards/scopes"
	createPolicyGuardScopeRoute      = "POST /v2/policy_guards/scopes"
	getPolicyGuardScopeRoute         = "GET /v2/policy_guards/scopes/{policy_guard_scope_id}"
	deletePolicyGuardScopeRoute      = "DELETE /v2/policy_guards/scopes/{policy_guard_scope_id}"
	associatePolicyGuardProjectRoute = "POST /v2/policy_guards/scopes/{policy_guard_scope_id}/" +
		"associate"
	disassociatePolicyGuardProjectRoute = "DELETE /v2/policy_guards/scopes/" +
		"{policy_guard_scope_id}/disassociate"
	listPolicyGuardRulesRoute  = "GET /v2/policy_guards/scopes/{policy_guard_scope_id}/rules"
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

// policyGuardCall is a call of a method of PolicyGuardsService: the route that it sends, a reply
// of the route that the call accepts, and whether the route names a scope, whose key the call
// takes.
type policyGuardCall struct {
	name  string
	route string
	reply mockpermit.Reply
	keyed bool
	call  func(ctx context.Context, c *Client, scopeKey string) error
}

// policyGuardCalls returns a call of each method of PolicyGuardsService.
func policyGuardCalls() []policyGuardCall {
	scope := mockpermit.Reply{Body: policyGuardScopeBody}
	task := mockpermit.Reply{Body: policyGuardTaskBody}
	empty := mockpermit.Reply{Body: `[]`}
	gone := mockpermit.Reply{Status: http.StatusNoContent}
	return []policyGuardCall{
		{
			name: "ListScopes", route: listPolicyGuardScopesRoute, reply: empty,
			call: func(ctx context.Context, c *Client, _ string) error {
				_, err := c.PolicyGuards.ListScopes(ctx, nil)
				return err
			},
		},
		{
			name: "AllScopes", route: listPolicyGuardScopesRoute, reply: empty,
			call: func(ctx context.Context, c *Client, _ string) error {
				return firstError(c.PolicyGuards.AllScopes(ctx, nil))
			},
		},
		{
			name: "CreateScope", route: createPolicyGuardScopeRoute, reply: scope,
			call: func(ctx context.Context, c *Client, _ string) error {
				_, err := c.PolicyGuards.CreateScope(ctx,
					models.PolicyGuardScopeCreate{Key: "production"})
				return err
			},
		},
		{
			name: "GetScope", route: getPolicyGuardScopeRoute, reply: scope, keyed: true,
			call: func(ctx context.Context, c *Client, key string) error {
				_, err := c.PolicyGuards.GetScope(ctx, key)
				return err
			},
		},
		{
			name: "DeleteScope", route: deletePolicyGuardScopeRoute, reply: gone, keyed: true,
			call: func(ctx context.Context, c *Client, key string) error {
				return c.PolicyGuards.DeleteScope(ctx, key)
			},
		},
		{
			name: "AssociateProject", route: associatePolicyGuardProjectRoute, reply: task,
			keyed: true,
			call: func(ctx context.Context, c *Client, key string) error {
				_, err := c.PolicyGuards.AssociateProject(ctx, key, policyGuardProject,
					nil)
				return err
			},
		},
		{
			name: "DisassociateProject", route: disassociatePolicyGuardProjectRoute, reply: gone,
			keyed: true,
			call: func(ctx context.Context, c *Client, key string) error {
				return c.PolicyGuards.DisassociateProject(ctx, key, policyGuardProject)
			},
		},
		{
			name: "ListRules", route: listPolicyGuardRulesRoute, reply: empty, keyed: true,
			call: func(ctx context.Context, c *Client, key string) error {
				_, err := c.PolicyGuards.ListRules(ctx, key, nil)
				return err
			},
		},
		{
			name: "AllRules", route: listPolicyGuardRulesRoute, reply: empty, keyed: true,
			call: func(ctx context.Context, c *Client, key string) error {
				return firstError(c.PolicyGuards.AllRules(ctx, key, nil))
			},
		},
		{
			name: "CreateRule", route: createPolicyGuardRuleRoute, reply: task, keyed: true,
			call: func(ctx context.Context, c *Client, key string) error {
				_, err := c.PolicyGuards.CreateRule(ctx, key, policyGuardRule, nil)
				return err
			},
		},
		{
			name: "DeleteRule", route: deletePolicyGuardRuleRoute, reply: gone, keyed: true,
			call: func(ctx context.Context, c *Client, key string) error {
				return c.PolicyGuards.DeleteRule(ctx, key, policyGuardRuleItem)
			},
		},
	}
}

// policyGuardScopesOf returns the scopes s<from> to s<to-1>, with only a key: an empty list when
// to is from.
func policyGuardScopesOf(from, to int) []models.PolicyGuardScopeRead {
	items := make([]models.PolicyGuardScopeRead, 0, to-from)
	for i := from; i < to; i++ {
		items = append(items, models.PolicyGuardScopeRead{Key: "s" + strconv.Itoa(i)})
	}
	return items
}

// policyGuardRulesOf returns the rules of the actions a<from> to a<to-1>, with only a resource
// and an action: an empty list when to is from.
func policyGuardRulesOf(from, to int) []models.PolicyGuardRuleRead {
	items := make([]models.PolicyGuardRuleRead, 0, to-from)
	for i := from; i < to; i++ {
		items = append(items, models.PolicyGuardRuleRead{
			ResourceKey: "document", ActionKey: "a" + strconv.Itoa(i),
		})
	}
	return items
}

// TestPolicyGuardsAllReadEveryPage checks that AllScopes and AllRules read the 31 items of a
// list, in order, asking for each page in turn: at a per_page of 30, two pages of items and the
// empty page after them; at the default per_page of 100, the most that the API gives on a page,
// one page of 31 and the empty page after it. AllRules sends the key of its scope in the path of
// each page.
func TestPolicyGuardsAllReadEveryPage(t *testing.T) {
	for _, tc := range []struct {
		name    string
		opts    *ListOptions
		queries []string
	}{
		{
			name: "per_page 30", opts: &ListOptions{PerPage: 30},
			queries: []string{"page=1&per_page=30", "page=2&per_page=30", "page=3&per_page=30"},
		},
		{
			name:    "the default per_page",
			queries: []string{"page=1&per_page=100", "page=2&per_page=100"},
		},
	} {
		t.Run("scopes, "+tc.name, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			var replies []mockpermit.Reply
			if tc.opts == nil {
				replies = append(replies, arrayOf(t, policyGuardScopesOf(0, 31)))
			} else {
				replies = append(replies, arrayOf(t, policyGuardScopesOf(0, 30)),
					arrayOf(t, policyGuardScopesOf(30, 31)))
			}
			api.Handle(listPolicyGuardScopesRoute,
				append(replies, arrayOf(t, []models.PolicyGuardScopeRead{}))...)
			items, errs := collect(t, projectClient(t, api).PolicyGuards.AllScopes(t.Context(),
				tc.opts))
			if diff := cmp.Diff(policyGuardScopesOf(0, 31), items); diff != "" || errs != nil {
				t.Errorf("AllScopes yielded the errors %v and scopes that differ "+
					"(-want +got):\n%s", errs, diff)
			}
			if diff := cmp.Diff(tc.queries, queries(api)); diff != "" {
				t.Errorf("the queries differ (-want +got):\n%s", diff)
			}
		})
		t.Run("rules, "+tc.name, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			var replies []mockpermit.Reply
			if tc.opts == nil {
				replies = append(replies, arrayOf(t, policyGuardRulesOf(0, 31)))
			} else {
				replies = append(replies, arrayOf(t, policyGuardRulesOf(0, 30)),
					arrayOf(t, policyGuardRulesOf(30, 31)))
			}
			api.Handle(listPolicyGuardRulesRoute,
				append(replies, arrayOf(t, []models.PolicyGuardRuleRead{}))...)
			items, errs := collect(t, projectClient(t, api).PolicyGuards.AllRules(t.Context(),
				"a/b", tc.opts))
			if diff := cmp.Diff(policyGuardRulesOf(0, 31), items); diff != "" || errs != nil {
				t.Errorf("AllRules yielded the errors %v and rules that differ "+
					"(-want +got):\n%s", errs, diff)
			}
			if diff := cmp.Diff(tc.queries, queries(api)); diff != "" {
				t.Errorf("the queries differ (-want +got):\n%s", diff)
			}
			for _, r := range api.Requests() {
				if r.RawPath != "/v2/policy_guards/scopes/a%2Fb/rules" {
					t.Errorf("AllRules sent the path %s, want the scope a/b escaped", r.RawPath)
				}
			}
		})
	}
}

// TestPolicyGuardsAllYieldAnErrorOnce checks that a page that fails ends AllScopes and AllRules
// with its error, once, after the items of the pages before it.
func TestPolicyGuardsAllYieldAnErrorOnce(t *testing.T) {
	forbidden := mockpermit.Reply{
		Status: http.StatusForbidden,
		Body:   `{"error_code":"FORBIDDEN","title":"Forbidden","message":"no"}`,
	}
	opts := &ListOptions{PerPage: 30}
	api := mockpermit.NewAPI(t)
	api.Handle(listPolicyGuardScopesRoute, arrayOf(t, policyGuardScopesOf(0, 30)), forbidden)
	api.Handle(listPolicyGuardRulesRoute, arrayOf(t, policyGuardRulesOf(0, 30)), forbidden)
	c := projectClient(t, api)
	scopes, scopeErrs := collect(t, c.PolicyGuards.AllScopes(t.Context(), opts))
	rules, ruleErrs := collect(t, c.PolicyGuards.AllRules(t.Context(), "production", opts))
	for name, got := range map[string]struct {
		items int
		errs  []error
	}{
		"AllScopes": {len(scopes), scopeErrs},
		"AllRules":  {len(rules), ruleErrs},
	} {
		if got.items != 30 || len(got.errs) != 1 || !errors.Is(got.errs[0], ErrForbidden) {
			t.Errorf("%s yielded %d items and the errors %v, want 30 and one error that matches "+
				"ErrForbidden", name, got.items, got.errs)
		}
	}
}

// TestPolicyGuardsListReturnsAPage checks the pages that ListScopes and ListRules return: the
// items of the reply in its order, the page and the per_page that the call asked for, page 1 and
// no query for nil options, and no counts, as the reply is an array. A page without items has an
// empty list, not nil.
func TestPolicyGuardsListReturnsAPage(t *testing.T) {
	api := mockpermit.NewAPI(t)
	api.Handle(listPolicyGuardScopesRoute, arrayOf(t, policyGuardScopesOf(0, 2)))
	api.Handle(listPolicyGuardRulesRoute, arrayOf(t, []models.PolicyGuardRuleRead{}))
	c := projectClient(t, api)
	scopes, err := c.PolicyGuards.ListScopes(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListScopes returned %v", err)
	}
	wantScopes := &Page[models.PolicyGuardScopeRead]{Data: policyGuardScopesOf(0, 2), Page: 1}
	if diff := cmp.Diff(wantScopes, scopes); diff != "" {
		t.Errorf("ListScopes returned a page that differs (-want +got):\n%s", diff)
	}
	rules, err := c.PolicyGuards.ListRules(t.Context(), "production",
		&ListOptions{Page: 3, PerPage: 30})
	if err != nil {
		t.Fatalf("ListRules returned %v", err)
	}
	wantRules := &Page[models.PolicyGuardRuleRead]{
		Data: []models.PolicyGuardRuleRead{}, Page: 3, PerPage: 30,
	}
	if diff := cmp.Diff(wantRules, rules); diff != "" || rules.Data == nil {
		t.Errorf("ListRules returned a page that differs (-want +got), or nil Data:\n%s", diff)
	}
	if diff := cmp.Diff([]string{"", "page=3&per_page=30"}, queries(api)); diff != "" {
		t.Errorf("the queries differ (-want +got):\n%s", diff)
	}
}

// TestInvalidPolicyGuardListOptions checks that a Page or a PerPage less than zero is an error
// that matches ErrInvalidConfig from each list of the policy guards, and that none sends a
// request.
func TestInvalidPolicyGuardListOptions(t *testing.T) {
	for _, opts := range []*ListOptions{{Page: -1}, {PerPage: -1}} {
		api := mockpermit.NewAPI(t)
		c := projectClient(t, api)
		ctx := t.Context()
		_, scopesErr := c.PolicyGuards.ListScopes(ctx, opts)
		_, rulesErr := c.PolicyGuards.ListRules(ctx, "production", opts)
		_, allScopes := collect(t, c.PolicyGuards.AllScopes(ctx, opts))
		_, allRules := collect(t, c.PolicyGuards.AllRules(ctx, "production", opts))
		if len(allScopes) != 1 || len(allRules) != 1 {
			t.Errorf("%+v: AllScopes yielded %v and AllRules %v, want one error each", *opts,
				allScopes, allRules)
		}
		for _, err := range append(append([]error{scopesErr, rulesErr}, allScopes...),
			allRules...) {
			if !errors.Is(err, ErrInvalidConfig) {
				t.Errorf("%+v: the call returned %v, want an error that matches ErrInvalidConfig",
					*opts, err)
			}
		}
		api.AssertUntouched()
	}
}

// TestPolicyGuardsNeedNoScope checks that the calls of the policy guards look up no scope and
// check none: a client without WithScope, as one with an organization-level API key, whose
// scope has no project and no environment, sends no request but the call's, as the API fails
// each request to a route that the test did not register, such as the lookup of the scope. With
// an environment's scope from WithScope, each call sends its request as it is too, with no
// project and no environment in its path.
func TestPolicyGuardsNeedNoScope(t *testing.T) {
	for _, opts := range [][]Option{nil, {WithScope("p", "e")}} {
		for _, m := range policyGuardCalls() {
			api := mockpermit.NewAPI(t)
			api.Handle(m.route, m.reply)
			c := projectClient(t, api, opts...)
			if err := m.call(t.Context(), c, "production"); err != nil {
				t.Errorf("%s with %d options returned %v", m.name, len(opts), err)
			}
			if n := len(api.Requests()); n != 1 {
				t.Errorf("%s with %d options sent %d requests, want 1", m.name, len(opts), n)
			}
		}
	}
}

// TestPolicyGuardScopeKeysInThePath checks that each method that names a scope sends its key as
// one segment of the path, escaped, whatever the key holds: a slash, a percent sign, a space, a
// question mark and a hash, a letter outside ASCII, the shape of a UUID and a leading dot. A key
// that is empty, . or .. would change the route, so it is an error that matches
// ErrInvalidConfig and names the placeholder, and no request.
func TestPolicyGuardScopeKeysInThePath(t *testing.T) {
	for key, escaped := range map[string]string{
		"a/b":            "a%2Fb",
		"50%":            "50%25",
		"a b?c#d":        "a%20b%3Fc%23d",
		"é":              "%C3%A9",
		fixtures.UUIDKey: fixtures.UUIDKey,
		".hidden":        ".hidden",
	} {
		for _, m := range policyGuardCalls() {
			if !m.keyed {
				continue
			}
			api := mockpermit.NewAPI(t)
			api.Handle(m.route, m.reply)
			if err := m.call(t.Context(), projectClient(t, api), key); err != nil {
				t.Errorf("%s(%q) returned %v", m.name, key, err)
			}
			_, template, _ := strings.Cut(m.route, " ")
			want := strings.Replace(template, "{policy_guard_scope_id}", escaped, 1)
			if requests := api.Requests(); len(requests) != 1 || requests[0].RawPath != want {
				t.Errorf("%s(%q) sent %+v, want one request to %s", m.name, key, requests, want)
			}
		}
	}
	for _, key := range []string{"", ".", ".."} {
		for _, m := range policyGuardCalls() {
			if !m.keyed {
				continue
			}
			api := mockpermit.NewAPI(t)
			err := m.call(t.Context(), projectClient(t, api), key)
			if !errors.Is(err, ErrInvalidConfig) ||
				!strings.Contains(err.Error(), "{policy_guard_scope_id}") {
				t.Errorf("%s(%q) returned %v, want an error that matches ErrInvalidConfig and "+
					"names {policy_guard_scope_id}", m.name, key, err)
			}
			api.AssertUntouched()
		}
	}
}

// TestDeletePolicyGuardScopeThatIsGone checks that DeleteScope returns nil for a 404, with or
// without a body, as the scope that the path names is gone already, after one request; and an
// *Error with the status for any other error status, such as 403 or 422.
func TestDeletePolicyGuardScopeThatIsGone(t *testing.T) {
	for _, body := range []string{
		`{"error_code":"NOT_FOUND","title":"Not Found","message":"no such scope"}`, "",
	} {
		api := mockpermit.NewAPI(t)
		api.Handle(deletePolicyGuardScopeRoute,
			mockpermit.Reply{Status: http.StatusNotFound, Body: body})
		if err := projectClient(t, api).PolicyGuards.DeleteScope(t.Context(), "gone"); err != nil {
			t.Errorf("DeleteScope of a scope that the API answers with 404 and the body %q "+
				"returned %v, want nil", body, err)
		}
		if n := len(api.Requests()); n != 1 {
			t.Errorf("DeleteScope sent %d requests, want 1", n)
		}
	}
	for _, status := range []int{http.StatusForbidden, http.StatusUnprocessableEntity} {
		api := mockpermit.NewAPI(t)
		api.Handle(deletePolicyGuardScopeRoute,
			mockpermit.Reply{Status: status, Body: `{"detail":"no"}`})
		err := projectClient(t, api).PolicyGuards.DeleteScope(t.Context(), "production")
		if e := mustError(t, err); e.StatusCode != status || e.Op != opDeletePolicyGuardScope ||
			e.Detail != "no" {
			t.Errorf("DeleteScope of a reply with status %d returned %v, want the *Error of %s "+
				"with the status and the detail", status, err, opDeletePolicyGuardScope)
		}
	}
}

// TestNotFoundOfOtherPolicyGuardCalls checks that every call of the policy guards but
// DeleteScope returns a 404 as an *Error that matches ErrNotFound, never nil: DisassociateProject
// and DeleteRule name what they remove in their bodies, so a 404 can mean a mistyped key.
func TestNotFoundOfOtherPolicyGuardCalls(t *testing.T) {
	notFound := mockpermit.Reply{
		Status: http.StatusNotFound,
		Body:   `{"error_code":"NOT_FOUND","title":"Not Found","message":"no such rule"}`,
	}
	for _, m := range policyGuardCalls() {
		if m.name == "DeleteScope" {
			continue
		}
		api := mockpermit.NewAPI(t)
		api.Handle(m.route, notFound)
		err := m.call(t.Context(), projectClient(t, api), "production")
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("%s of a 404 returned %v, want an error that matches ErrNotFound", m.name,
				err)
		}
	}
}

// TestPolicyGuardBodies checks the bodies of the calls that send one byte for byte against the
// golden files in testdata/golden: a scope with its key only, and one with the projects that it
// guards; a project to associate and to disassociate; a rule with its required fields only,
// which sends is_allowed false, and one with every field, with text that an encoder may escape;
// and the same two forms of a rule to delete.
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
	for _, tc := range []struct {
		golden string
		route  string
		reply  mockpermit.Reply
		call   func(c *Client) error
	}{
		{
			"create_policy_guard_scope.required.golden", createPolicyGuardScopeRoute,
			mockpermit.Reply{Body: policyGuardScopeBody},
			func(c *Client) error {
				_, err := c.PolicyGuards.CreateScope(t.Context(),
					models.PolicyGuardScopeCreate{Key: "production"})
				return err
			},
		},
		{
			"create_policy_guard_scope.every-field.golden", createPolicyGuardScopeRoute,
			mockpermit.Reply{Body: policyGuardScopeBody},
			func(c *Client) error {
				_, err := c.PolicyGuards.CreateScope(t.Context(), models.PolicyGuardScopeCreate{
					Key: "production", Details: []models.PolicyGuardScopeDetailCreate{
						{ProjectID: "my-project"}, {ProjectID: fixtures.UUIDKey},
					},
				})
				return err
			},
		},
		{
			"associate_policy_guard_scope.golden", associatePolicyGuardProjectRoute,
			mockpermit.Reply{Body: policyGuardTaskBody},
			func(c *Client) error {
				_, err := c.PolicyGuards.AssociateProject(t.Context(), "production",
					policyGuardProject, nil)
				return err
			},
		},
		{
			"disassociate_policy_guard_scope.golden", disassociatePolicyGuardProjectRoute,
			mockpermit.Reply{Status: http.StatusNoContent},
			func(c *Client) error {
				return c.PolicyGuards.DisassociateProject(t.Context(), "production",
					policyGuardProject)
			},
		},
		{
			"create_policy_guard_rule.required.golden", createPolicyGuardRuleRoute,
			mockpermit.Reply{Body: policyGuardTaskBody},
			func(c *Client) error {
				_, err := c.PolicyGuards.CreateRule(t.Context(), "production",
					models.PolicyGuardRuleCreate{ResourceKey: "document", ActionKey: "read"}, nil)
				return err
			},
		},
		{
			"create_policy_guard_rule.every-field.golden", createPolicyGuardRuleRoute,
			mockpermit.Reply{Body: policyGuardTaskBody},
			func(c *Client) error {
				_, err := c.PolicyGuards.CreateRule(t.Context(), "production", every, nil)
				return err
			},
		},
		{
			"delete_policy_guard_rule.required.golden", deletePolicyGuardRuleRoute,
			mockpermit.Reply{Status: http.StatusNoContent},
			func(c *Client) error {
				return c.PolicyGuards.DeleteRule(t.Context(), "production", policyGuardRuleItem)
			},
		},
		{
			"delete_policy_guard_rule.every-field.golden", deletePolicyGuardRuleRoute,
			mockpermit.Reply{Status: http.StatusNoContent},
			func(c *Client) error {
				return c.PolicyGuards.DeleteRule(t.Context(), "production",
					models.PolicyGuardRuleItem{
						ResourceKey: every.ResourceKey, RoleKey: every.RoleKey,
						ActionKey: every.ActionKey, ResourceSet: every.ResourceSet,
						UserSet: every.UserSet,
					})
			},
		},
	} {
		t.Run(tc.golden, func(t *testing.T) {
			api := mockpermit.NewAPI(t)
			api.Handle(tc.route, tc.reply)
			if err := tc.call(projectClient(t, api)); err != nil {
				t.Fatalf("the call returned %v", err)
			}
			onlyAPIRequest(t, api).ExpectBytes(t, filepath.Join("testdata", "golden", tc.golden))
		})
	}
}

// TestPolicyGuardTaskWait checks the query of AssociateProject and of CreateRule: none for nil
// options, for the zero options and for a zero Wait; and the Wait in seconds otherwise, a
// fraction of a second too, and a Wait above the 60 seconds of the API's spec, which the client
// sends as it is. A Wait less than zero is an error that matches ErrInvalidConfig and names the
// operation, and no request.
func TestPolicyGuardTaskWait(t *testing.T) {
	calls := []struct {
		name, op, route string
		call            func(c *Client, opts *TaskOptions) error
	}{
		{
			"AssociateProject", opAssociatePolicyGuardScope, associatePolicyGuardProjectRoute,
			func(c *Client, opts *TaskOptions) error {
				_, err := c.PolicyGuards.AssociateProject(t.Context(), "production",
					policyGuardProject, opts)
				return err
			},
		},
		{
			"CreateRule", opCreatePolicyGuardRule, createPolicyGuardRuleRoute,
			func(c *Client, opts *TaskOptions) error {
				_, err := c.PolicyGuards.CreateRule(t.Context(), "production", policyGuardRule,
					opts)
				return err
			},
		},
	}
	for _, m := range calls {
		for _, tc := range []struct {
			opts  *TaskOptions
			query string
		}{
			{nil, ""},
			{&TaskOptions{}, ""},
			{&TaskOptions{Wait: 250 * time.Millisecond}, "wait=0.25"},
			{&TaskOptions{Wait: time.Minute}, "wait=60"},
			{&TaskOptions{Wait: 90 * time.Second}, "wait=90"},
		} {
			api := mockpermit.NewAPI(t)
			api.Handle(m.route, mockpermit.Reply{Body: policyGuardTaskBody})
			if err := m.call(projectClient(t, api), tc.opts); err != nil {
				t.Errorf("%s with %+v returned %v", m.name, tc.opts, err)
			}
			if r := onlyAPIRequest(t, api); r.RawQuery != tc.query {
				t.Errorf("%s with %+v sent the query %q, want %q", m.name, tc.opts, r.RawQuery,
					tc.query)
			}
		}
		for _, wait := range []time.Duration{-1, -time.Second} {
			api := mockpermit.NewAPI(t)
			err := m.call(projectClient(t, api), &TaskOptions{Wait: wait})
			want := m.op + ": TaskOptions: Wait is less than zero"
			if !errors.Is(err, ErrInvalidConfig) || !strings.Contains(err.Error(), want) {
				t.Errorf("%s with a Wait of %s returned %v, want an error that matches "+
					"ErrInvalidConfig and says %q", m.name, wait, err, want)
			}
			api.AssertUntouched()
		}
	}
}

// TestPolicyGuardTasks checks the tasks that AssociateProject and CreateRule return: a task that
// is still processing, without a scope, and a task that failed, with the error that ended it and
// no scope.
func TestPolicyGuardTasks(t *testing.T) {
	for _, tc := range []struct {
		body string
		want *models.TaskResultPolicyGuardScopeRead
	}{
		{
			body: policyGuardTaskBody,
			want: &models.TaskResultPolicyGuardScopeRead{
				TaskID: "t1", Status: models.TaskStatusProcessing,
			},
		},
		{
			body: `{"task_id":"t2","status":"failure","error":{"id":"err-1",` +
				`"title":"Unexpected error","error_code":"UNEXPECTED_ERROR"}}`,
			want: &models.TaskResultPolicyGuardScopeRead{
				TaskID: "t2", Status: models.TaskStatusFailure,
				Error: &models.ErrorDetails{
					ID: "err-1", Title: "Unexpected error",
					ErrorCode: models.ErrorCodeUnexpectedError,
				},
			},
		},
	} {
		api := mockpermit.NewAPI(t)
		api.Handle(associatePolicyGuardProjectRoute, mockpermit.Reply{Body: tc.body})
		api.Handle(createPolicyGuardRuleRoute, mockpermit.Reply{Body: tc.body})
		c := projectClient(t, api)
		associated, err := c.PolicyGuards.AssociateProject(t.Context(), "production",
			policyGuardProject, nil)
		if diff := cmp.Diff(tc.want, associated); diff != "" || err != nil {
			t.Errorf("AssociateProject returned %v and a task that differs (-want +got):\n%s",
				err, diff)
		}
		created, err := c.PolicyGuards.CreateRule(t.Context(), "production", policyGuardRule,
			nil)
		if diff := cmp.Diff(tc.want, created); diff != "" || err != nil {
			t.Errorf("CreateRule returned %v and a task that differs (-want +got):\n%s", err,
				diff)
		}
	}
}

// TestPolicyGuardRetries checks when a call of the policy guards sends its request again:
// CreateScope, AssociateProject and CreateRule, which the API may have acted on, after a 429
// only, so a 503 ends each after one request; the other calls, which do the same when sent
// twice, after a 503 too.
func TestPolicyGuardRetries(t *testing.T) {
	again := http.Header{"Retry-After": {"0"}}
	limited := mockpermit.Reply{Status: http.StatusTooManyRequests, Header: again, Body: `{}`}
	unavailable := mockpermit.Reply{
		Status: http.StatusServiceUnavailable, Header: again, Body: `{}`,
	}
	onlyAfter429 := map[string]bool{
		"CreateScope": true, "AssociateProject": true, "CreateRule": true,
	}
	for _, m := range policyGuardCalls() {
		t.Run(m.name, func(t *testing.T) {
			first := unavailable
			if onlyAfter429[m.name] {
				first = limited
			}
			retry := WithRetry(RetryPolicy{MaxRetries: 1})
			api := mockpermit.NewAPI(t)
			api.Handle(m.route, first, m.reply)
			if err := m.call(t.Context(), projectClient(t, api, retry), "production"); err != nil {
				t.Errorf("the call returned %v, want the result of the second request", err)
			}
			if !onlyAfter429[m.name] {
				return
			}
			api = mockpermit.NewAPI(t)
			api.Handle(m.route, unavailable)
			err := m.call(t.Context(), projectClient(t, api, retry), "production")
			if e := mustError(t, err); e.StatusCode != http.StatusServiceUnavailable {
				t.Errorf("the call after a 503 returned %v, want the error of status 503", err)
			}
		})
	}
}

// TestMalformedPolicyGuardReplies checks that a reply in 200-299 that is not a scope, not a task,
// or for a list not a JSON array, is an *Error that names the model, and no value.
func TestMalformedPolicyGuardReplies(t *testing.T) {
	const prefix = "permit: "
	for _, body := range []string{``, `null`, `[]`, `"s"`, `{"key":1}`, `{} {}`} {
		api := mockpermit.NewAPI(t)
		api.Handle(getPolicyGuardScopeRoute, mockpermit.Reply{Body: body})
		api.Handle(createPolicyGuardRuleRoute, mockpermit.Reply{Body: body})
		c := projectClient(t, api)
		scope, err := c.PolicyGuards.GetScope(t.Context(), "production")
		want := prefix + "get_policy_guard_scope: GET " +
			"/v2/policy_guards/scopes/{policy_guard_scope_id}: status 200: the reply is not a " +
			"valid models.PolicyGuardScopeRead"
		if e := mustError(t, err); scope != nil || e.Error() != want {
			t.Errorf("GetScope of the reply %q returned %+v and\n%v\nwant no scope and\n%s", body,
				scope, err, want)
		}
		task, err := c.PolicyGuards.CreateRule(t.Context(), "production", policyGuardRule, nil)
		want = prefix + "create_policy_guard_rule: POST " +
			"/v2/policy_guards/scopes/{policy_guard_scope_id}/rules: status 200: the reply is " +
			"not a valid models.TaskResultPolicyGuardScopeRead"
		if body != `{"key":1}` {
			if e := mustError(t, err); task != nil || e.Error() != want {
				t.Errorf("CreateRule of the reply %q returned %+v and\n%v\nwant no task and\n%s",
					body, task, err, want)
			}
		}
	}
	for _, body := range []string{``, `null`, `{}`, `{"data":[]}`, `[1]`, `[{"key":1}]`} {
		api := mockpermit.NewAPI(t)
		api.Handle(listPolicyGuardScopesRoute, mockpermit.Reply{Body: body})
		page, err := projectClient(t, api).PolicyGuards.ListScopes(t.Context(), nil)
		want := prefix + "list_policy_guard_scopes: GET /v2/policy_guards/scopes: status 200: " +
			"the reply is not a valid list of models.PolicyGuardScopeRead"
		if e := mustError(t, err); page != nil || e.Error() != want {
			t.Errorf("ListScopes of the reply %q returned %+v and\n%v\nwant no page and\n%s",
				body, page, err, want)
		}
	}
}

// TestPolicyGuardsAfterClose checks that each method returns ErrClosed after Close, and sends
// nothing, also with a Wait less than zero, which it would reject otherwise.
func TestPolicyGuardsAfterClose(t *testing.T) {
	api := mockpermit.NewAPI(t)
	c := projectClient(t, api)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	for _, m := range policyGuardCalls() {
		if err := m.call(t.Context(), c, "production"); !errors.Is(err, ErrClosed) {
			t.Errorf("%s after Close returned %v, want ErrClosed", m.name, err)
		}
	}
	negative := &TaskOptions{Wait: -time.Second}
	_, associateErr := c.PolicyGuards.AssociateProject(t.Context(), "production",
		policyGuardProject, negative)
	_, createErr := c.PolicyGuards.CreateRule(t.Context(), "production", policyGuardRule,
		negative)
	for _, err := range []error{associateErr, createErr} {
		if !errors.Is(err, ErrClosed) {
			t.Errorf("a call with a negative Wait after Close returned %v, want ErrClosed", err)
		}
	}
	api.AssertUntouched()
}
