package permit

import (
	"context"
	"iter"

	"github.com/permitio/permit-golang/v2/models"
)

// The IDs of the operations of the policy guards of the organization.
const (
	opListPolicyGuardScopes        = "list_policy_guard_scopes"
	opCreatePolicyGuardScope       = "create_policy_guard_scope"
	opGetPolicyGuardScope          = "get_policy_guard_scope"
	opDeletePolicyGuardScope       = "delete_policy_guard_scope"
	opAssociatePolicyGuardScope    = "associate_policy_guard_scope"
	opDisassociatePolicyGuardScope = "disassociate_policy_guard_scope"
	opListPolicyGuardRules         = "list_policy_guard_rules"
	opCreatePolicyGuardRule        = "create_policy_guard_rule"
	opDeletePolicyGuardRule        = "delete_policy_guard_rule"
)

// PolicyGuardsService lists, reads, creates and deletes the policy guard scopes of the
// organization of the client's API key, associates projects with them, and lists, creates and
// deletes their rules; [Client.PolicyGuards] holds it. A scope guards the projects associated
// with it: each rule of the scope sets whether a role or a user set may do an action on a resource
// in every environment of those projects, and the API applies the rules to the environments in a
// task that runs in the background.
//
// Policy guards are in early access: the API marks their routes as early access (EAP), and may
// change them before they are generally available, as the Early access section of the README
// says. A call that the API no longer accepts returns the API's error.
//
// A method that acts on one scope takes its key or its ID, such as production, and sends it as one
// segment of the path, escaped; a key that holds a /, a ?, a #, a %, a backslash or an ASCII
// control character, which no escaping keeps in one segment, is an error that matches
// [ErrInvalidConfig], and the call sends no request. Its calls need no scope of the client: they
// send no lookup of the scope of the API key, and fill in no project and no environment from
// [WithScope], so they work with an organization-level API key, whose scope has neither. Each
// method needs an organization-level API key; the API answers a key of a narrower level with an
// error status, 403 or 404, which the call returns as an [Error] that matches [ErrForbidden] or
// [ErrNotFound]. The lists of the scopes are the exception: with such a key,
// [PolicyGuardsService.ListScopes] and [PolicyGuardsService.AllScopes] return no scopes and no
// error, also when the organization has a scope.
type PolicyGuardsService struct {
	client *Client
}

// ListScopes returns one page of the policy guard scopes of the organization, in the order of
// the API's reply, with GET /v2/policy_guards/scopes, which is in early access, as
// [PolicyGuardsService] says. A nil opts, like the zero ListOptions, asks for the first page,
// with the API's default of 30 scopes on it; the API gives at most 100 on a page. The reply
// reports no counts, so the TotalCount and the PageCount of the page are nil.
// [PolicyGuardsService.AllScopes] reads every page.
//
// ListScopes needs an organization-level API key, and no scope. With a key of a narrower level it
// returns a page without scopes and no error, also when the organization has a scope. The call
// changes nothing, so it sends its request again after a 500, 502, 503 or 504 reply or a failed
// connection, as after a 429.
//
// ListScopes returns every failure as an error, and never a page with it:
//
//   - a Page or a PerPage less than zero: an error that matches [ErrInvalidConfig], and no
//     request;
//   - a reply with an error status, such as 422 for a PerPage above 100: an [Error] with the
//     status and the body of the reply;
//   - a reply in 200-299 that is not a JSON array of scopes: an Error that says so;
//   - a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *PolicyGuardsService) ListScopes(ctx context.Context, opts *ListOptions,
) (*Page[models.PolicyGuardScopeRead], error) {
	r := request{op: opListPolicyGuardScopes, target: apiTarget}
	return listPage[models.PolicyGuardScopeRead](ctx, s.client, r, arrayShape, listOptions(opts))
}

// AllScopes returns an iterator over the policy guard scopes of the organization, for a range
// loop, from a route in early access, as [PolicyGuardsService] says. It reads the pages in turn,
// as [PolicyGuardsService.ListScopes] reads one, from the page of opts.Page on, or the first,
// each of opts.PerPage scopes, or else of 100, the most that the API gives on a page. It stops
// after the first page without scopes, and never after a page with fewer scopes than it asked
// for. It yields nothing from a page that holds the same items as the page before it, and it
// stops at the second such page in a row, which is how a route that ignores the page number
// answers. It asks for the next page only when the loop wants a scope past the last of a page,
// so a loop that stops early sends no other request. It reads opts when it is called: a later
// change to opts does not change the iterator. Each loop over the iterator reads the scopes
// again, from the first page that opts asks for. The pages are requests of their own, so a scope
// created or deleted during a loop can move the others from one page to the next.
//
// AllScopes needs an organization-level API key, and no scope, as ListScopes does: with a key of
// a narrower level it yields nothing, and no error. Each page is a call of its own, with its own
// timeout and retries. When a page fails, with one of the errors that ListScopes returns, the
// iterator yields its error once, with the zero PolicyGuardScopeRead, and stops.
func (s *PolicyGuardsService) AllScopes(ctx context.Context, opts *ListOptions,
) iter.Seq2[models.PolicyGuardScopeRead, error] {
	r := request{op: opListPolicyGuardScopes, target: apiTarget}
	return all[models.PolicyGuardScopeRead](ctx, s.client, r, arrayShape, listOptions(opts))
}

// GetScope returns the policy guard scope whose key or ID is policyGuardScopeKey, with
// GET /v2/policy_guards/scopes/{policy_guard_scope_id}, which is in early access, as
// [PolicyGuardsService] says: its key, its ID and the projects that it guards.
//
// GetScope needs an organization-level API key, and no scope. The call changes nothing, so it
// sends its request again after a 500, 502, 503 or 504 reply or a failed connection, as after a
// 429.
//
// GetScope returns an error, and no scope:
//
//   - for a policyGuardScopeKey that is empty, . or .., or holds a /, a ?, a #, a %, a backslash or
//     an ASCII control character: an error that matches [ErrInvalidConfig], and no request;
//   - for a reply with an error status: an [Error] with the status and the body of the reply,
//     which matches [ErrNotFound] when the organization has no such scope;
//   - for a reply in 200-299 that is not a JSON object of a scope: an Error that says so;
//   - for a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *PolicyGuardsService) GetScope(ctx context.Context, policyGuardScopeKey string,
) (*models.PolicyGuardScopeRead, error) {
	r := request{
		op: opGetPolicyGuardScope, target: apiTarget, params: []string{policyGuardScopeKey},
	}
	return do[models.PolicyGuardScopeRead](ctx, s.client, r)
}

// CreateScope creates a policy guard scope in the organization with
// POST /v2/policy_guards/scopes, which is in early access, as [PolicyGuardsService] says, and
// returns it as the API stores it, with its ID. The request holds the key of scope and the
// projects that it guards from its creation, as [models.PolicyGuardScopeCreate] says; a scope
// created without them guards no project until [PolicyGuardsService.AssociateProject] adds one.
// The API holds at most one scope in an organization, so it refuses a second scope with a
// conflict, an [Error] that matches [ErrConflict].
//
// CreateScope needs an organization-level API key, and no scope. It is sent again only after a
// 429, which the API did not act on: after a 500, 502, 503 or 504 reply or a failed connection,
// the API may have created the scope, so CreateScope returns that error, and
// [PolicyGuardsService.GetScope] of the key tells whether the scope exists.
//
// CreateScope returns an error, and no scope:
//
//   - for a reply with an error status: an [Error] with the status and the body of the reply,
//     such as one that matches [ErrConflict] when the organization has a scope already, with
//     this key or another, and whose Detail names each field that the API rejects for a 422;
//   - for a reply in 200-299 that is not a JSON object of a scope: an Error that says so;
//   - for a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *PolicyGuardsService) CreateScope(ctx context.Context,
	scope models.PolicyGuardScopeCreate,
) (*models.PolicyGuardScopeRead, error) {
	r := request{op: opCreatePolicyGuardScope, target: apiTarget, body: scope}
	return do[models.PolicyGuardScopeRead](ctx, s.client, r)
}

// DeleteScope deletes the policy guard scope whose key or ID is policyGuardScopeKey, with
// DELETE /v2/policy_guards/scopes/{policy_guard_scope_id}, which is in early access, as
// [PolicyGuardsService] says. It returns nil when the API answers 404, as the scope is gone
// already, such as when an earlier attempt of the call deleted it; so a mistyped key returns nil
// too, and deletes nothing.
//
// DeleteScope needs an organization-level API key, and no scope. Deleting a scope twice leaves
// it deleted, so the call sends its request again after a 500, 502, 503 or 504 reply or a failed
// connection, as after a 429.
//
// DeleteScope returns an error:
//
//   - for a policyGuardScopeKey that is empty, . or .., or holds a /, a ?, a #, a %, a backslash or
//     an ASCII control character: an error that matches [ErrInvalidConfig], and no request;
//   - for a reply with an error status other than 404: an [Error] with the status and the body
//     of the reply, such as one that matches [ErrForbidden] for a key that may not delete the
//     scope;
//   - for a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *PolicyGuardsService) DeleteScope(ctx context.Context, policyGuardScopeKey string) error {
	r := request{
		op: opDeletePolicyGuardScope, target: apiTarget, params: []string{policyGuardScopeKey},
	}
	return s.client.doNoValue(ctx, r)
}

// AssociateProject adds the project that association names to the projects that the policy
// guard scope whose key or ID is policyGuardScopeKey guards, with
// POST /v2/policy_guards/scopes/{policy_guard_scope_id}/associate, which is in early access, as
// [PolicyGuardsService] says. The API then applies the rules of the scope to the environments of
// the project in a task that runs in the background, and AssociateProject returns the task: its
// ID and its status, and the scope, or the error that ended the task, when the reply holds them.
// The scope of a task lists no projects: [PolicyGuardsService.GetScope] returns them. A nil opts,
// like the zero [TaskOptions], sends no wait, and the Wait of opts sends one, as TaskOptions says.
//
// AssociateProject needs an organization-level API key, and no scope. It is sent again only
// after a 429, which the API did not act on: after a 500, 502, 503 or 504 reply or a failed
// connection, the API may have associated the project, so AssociateProject returns that error,
// and [PolicyGuardsService.GetScope] tells whether the scope guards the project.
//
// AssociateProject returns an error, and no task:
//
//   - for a policyGuardScopeKey that is empty, . or .., or holds a /, a ?, a #, a %, a backslash or
//     an ASCII control character: an error that matches [ErrInvalidConfig], and no request;
//   - for a Wait of opts less than zero: an error that matches ErrInvalidConfig, and no request;
//   - for a reply with an error status: an [Error] with the status and the body of the reply,
//     which matches [ErrNotFound] for a 404, such as for a scope or a project that the
//     organization does not have, and [ErrConflict] when a scope guards the project already;
//   - for a reply in 200-299 that is not a JSON object of a task: an Error that says so;
//   - for a request that got no reply, such as one whose wait outlasts the timeout of the call:
//     an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *PolicyGuardsService) AssociateProject(ctx context.Context, policyGuardScopeKey string,
	association models.PolicyGuardScopeAssociate, opts *TaskOptions,
) (*models.TaskResultPolicyGuardScopeRead, error) {
	query, err := s.client.taskQuery(opAssociatePolicyGuardScope, opts)
	if err != nil {
		return nil, err
	}
	r := request{
		op: opAssociatePolicyGuardScope, target: apiTarget, params: []string{policyGuardScopeKey},
		query: query, body: association,
	}
	return do[models.TaskResultPolicyGuardScopeRead](ctx, s.client, r)
}

// DisassociateProject removes the project that association names from the projects that the
// policy guard scope whose key or ID is policyGuardScopeKey guards, with
// DELETE /v2/policy_guards/scopes/{policy_guard_scope_id}/disassociate, which is in early access,
// as [PolicyGuardsService] says, and a body that holds the project. The body, not the path, names
// the project, so a 404 can mean a mistyped key: DisassociateProject returns it as an [Error]
// that matches [ErrNotFound], never nil.
//
// DisassociateProject needs an organization-level API key, and no scope. Removing a project
// twice leaves it removed, so the call sends its request again after a 500, 502, 503 or 504
// reply or a failed connection, as after a 429; when an attempt that got no complete reply
// removed the project, the next attempt can get an error status, such as a 404, which
// DisassociateProject returns.
//
// DisassociateProject returns an error:
//
//   - for a policyGuardScopeKey that is empty, . or .., or holds a /, a ?, a #, a %, a backslash or
//     an ASCII control character: an error that matches [ErrInvalidConfig], and no request;
//   - for a reply with an error status: an Error with the status and the body of the reply,
//     such as one that matches ErrNotFound for a 404, which a key of a narrower level gets too;
//   - for a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *PolicyGuardsService) DisassociateProject(ctx context.Context, policyGuardScopeKey string,
	association models.PolicyGuardScopeAssociate,
) error {
	r := request{
		op: opDisassociatePolicyGuardScope, target: apiTarget,
		params: []string{policyGuardScopeKey}, body: association,
	}
	return s.client.doNoValue(ctx, r)
}

// ListRules returns one page of the rules of the policy guard scope whose key or ID is
// policyGuardScopeKey, in the order of the API's reply, with
// GET /v2/policy_guards/scopes/{policy_guard_scope_id}/rules, which is in early access, as
// [PolicyGuardsService] says. A nil opts, like the zero ListOptions, asks for the first page,
// with the API's default of 30 rules on it; the API gives at most 100 on a page. The reply
// reports no counts, so the TotalCount and the PageCount of the page are nil.
// [PolicyGuardsService.AllRules] reads every page.
//
// ListRules needs an organization-level API key, and no scope. The call changes nothing, so it
// sends its request again after a 500, 502, 503 or 504 reply or a failed connection, as after a
// 429.
//
// ListRules returns every failure as an error, and never a page with it:
//
//   - a policyGuardScopeKey that is empty, . or .., or holds a /, a ?, a #, a %, a backslash or an
//     ASCII control character: an error that matches [ErrInvalidConfig], and no request;
//   - a Page or a PerPage less than zero: an error that matches ErrInvalidConfig, and no
//     request;
//   - a reply with an error status, such as 404 for a scope that the organization does not
//     have, or 422 for a PerPage above 100: an [Error] with the status and the body of the reply;
//   - a reply in 200-299 that is not a JSON array of rules: an Error that says so;
//   - a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *PolicyGuardsService) ListRules(ctx context.Context, policyGuardScopeKey string,
	opts *ListOptions,
) (*Page[models.PolicyGuardRuleRead], error) {
	r := request{
		op: opListPolicyGuardRules, target: apiTarget, params: []string{policyGuardScopeKey},
	}
	return listPage[models.PolicyGuardRuleRead](ctx, s.client, r, arrayShape, listOptions(opts))
}

// AllRules returns an iterator over the rules of the policy guard scope whose key or ID is
// policyGuardScopeKey, for a range loop, from a route in early access, as [PolicyGuardsService]
// says. It reads the pages in turn, as [PolicyGuardsService.ListRules] reads one, from the page of
// opts.Page on, or the first, each of opts.PerPage rules, or else of 100, the most that the API
// gives on a page. It stops after the first page without rules, and never after a page with fewer
// rules than it asked for. It yields nothing from a page that holds the same items as the page
// before it, and it stops at the second such page in a row, which is how a route that ignores the
// page number answers. It asks for the next page only when the loop wants a rule past the last of a
// page, so a loop that stops early sends no other request. It reads opts when it is called: a later
// change to opts does not change the iterator. Each loop over the iterator reads the rules again,
// from the first page that opts asks for. The pages are requests of their own, so a rule created or
// deleted during a loop can move the others from one page to the next.
//
// AllRules needs an organization-level API key, and no scope, as ListRules does. Each page is a
// call of its own, with its own timeout and retries. When a page fails, with one of the errors
// that ListRules returns, the iterator yields its error once, with the zero PolicyGuardRuleRead,
// and stops.
func (s *PolicyGuardsService) AllRules(ctx context.Context, policyGuardScopeKey string,
	opts *ListOptions,
) iter.Seq2[models.PolicyGuardRuleRead, error] {
	r := request{
		op: opListPolicyGuardRules, target: apiTarget, params: []string{policyGuardScopeKey},
	}
	return all[models.PolicyGuardRuleRead](ctx, s.client, r, arrayShape, listOptions(opts))
}

// CreateRule creates rule in the policy guard scope whose key or ID is policyGuardScopeKey, with
// POST /v2/policy_guards/scopes/{policy_guard_scope_id}/rules, which is in early access, as
// [PolicyGuardsService] says. The request holds the fields of rule, as
// [models.PolicyGuardRuleCreate] says. The API then applies the rule to every environment that
// the scope guards in a task that runs in the background, and CreateRule returns the task: its ID
// and its status, and the scope, without its projects, or the error that ended the task, when the
// reply holds them. A nil opts, like the zero [TaskOptions], sends no wait, and the Wait of opts
// sends one, as TaskOptions says.
//
// CreateRule needs an organization-level API key, and no scope. It is sent again only after a
// 429, which the API did not act on: after a 500, 502, 503 or 504 reply or a failed connection,
// the API may have created the rule, so CreateRule returns that error, and
// [PolicyGuardsService.ListRules] tells whether the scope holds the rule.
//
// CreateRule returns an error, and no task:
//
//   - for a policyGuardScopeKey that is empty, . or .., or holds a /, a ?, a #, a %, a backslash or
//     an ASCII control character: an error that matches [ErrInvalidConfig], and no request;
//   - for a Wait of opts less than zero: an error that matches ErrInvalidConfig, and no request;
//   - for a reply with an error status: an [Error] with the status and the body of the reply,
//     such as one that matches [ErrNotFound] for a scope that the organization does not have,
//     one that matches [ErrConflict] for a rule that the scope holds already, also when its
//     IsAllowed differs, so delete that rule first, one with the status 400 for a rule with
//     neither a role nor a user set, or with both, or one whose Detail names each field that the
//     API rejects for a 422;
//   - for a reply in 200-299 that is not a JSON object of a task: an Error that says so;
//   - for a request that got no reply, such as one whose wait outlasts the timeout of the call:
//     an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *PolicyGuardsService) CreateRule(ctx context.Context, policyGuardScopeKey string,
	rule models.PolicyGuardRuleCreate, opts *TaskOptions,
) (*models.TaskResultPolicyGuardScopeRead, error) {
	query, err := s.client.taskQuery(opCreatePolicyGuardRule, opts)
	if err != nil {
		return nil, err
	}
	r := request{
		op: opCreatePolicyGuardRule, target: apiTarget, params: []string{policyGuardScopeKey},
		query: query, body: rule,
	}
	return do[models.TaskResultPolicyGuardScopeRead](ctx, s.client, r)
}

// DeleteRule deletes the rule that rule names from the policy guard scope whose key or ID is
// policyGuardScopeKey, with DELETE /v2/policy_guards/scopes/{policy_guard_scope_id}/rules, which is
// in early access, as [PolicyGuardsService] says, and a body that holds the fields of rule, as
// [models.PolicyGuardRuleItem] says. The body, not the path, names the rule, so a 404 can mean a
// mistyped key: DeleteRule returns it as an [Error] that matches [ErrNotFound], never nil, also for
// a rule that the scope does not hold.
//
// DeleteRule needs an organization-level API key, and no scope. Deleting a rule twice leaves it
// deleted, so the call sends its request again after a 500, 502, 503 or 504 reply or a failed
// connection, as after a 429; when an attempt that got no complete reply deleted the rule, the
// next attempt can get an error status, such as a 404, which DeleteRule returns.
//
// DeleteRule returns an error:
//
//   - for a policyGuardScopeKey that is empty, . or .., or holds a /, a ?, a #, a %, a backslash or
//     an ASCII control character: an error that matches [ErrInvalidConfig], and no request;
//   - for a reply with an error status: an Error with the status and the body of the reply,
//     such as one that matches ErrNotFound for a 404, which a key of a narrower level gets too;
//   - for a request that got no reply: an Error whose Err wraps the cause.
//
// After [Client.Close], it returns an error that matches [ErrClosed] and sends no request.
func (s *PolicyGuardsService) DeleteRule(ctx context.Context, policyGuardScopeKey string,
	rule models.PolicyGuardRuleItem,
) error {
	r := request{
		op: opDeletePolicyGuardRule, target: apiTarget, params: []string{policyGuardScopeKey},
		body: rule,
	}
	return s.client.doNoValue(ctx, r)
}
