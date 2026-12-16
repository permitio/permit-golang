package fake

import (
	"net/http"
	"net/url"
	"slices"
)

// sessionRequestsOp is the part of the IDs of the operations of the access requests of a login of
// Permit Elements between the name of the operation and the rest of its route.
const sessionRequestsOp = "_v2_elements__proj_id___env_id__config__elements_config_id__" +
	"access_requests"

// The operations of the access requests that a call makes with the token of a login of Permit
// Elements, which sessionAccessRequest answers.
const (
	opListSessionAccessRequests  = "list_access_requests" + sessionRequestsOp + "_get"
	opCreateSessionAccessRequest = "create_access_request" + sessionRequestsOp + "_post"
	opGetSessionAccessRequest    = "get_access_request" + sessionRequestsOp +
		"__access_request_id__get"
	opApproveSessionAccessRequest = "approve_access_request" + sessionRequestsOp +
		"__access_request_id__approve_put"
	opDenySessionAccessRequest = "deny_access_request" + sessionRequestsOp +
		"__access_request_id__deny_put"
	opCancelSessionAccessRequest = "cancel_access_request" + sessionRequestsOp +
		"__access_request_id__cancel_put"
	opUpdateSessionAccessRequestReviewer = "update_access_request_reviewer" + sessionRequestsOp +
		"__access_request_id__reviewer_patch"
)

// sessionAccessRequestOps are the operations that sessionAccessRequest answers.
var sessionAccessRequestOps = []string{
	opListSessionAccessRequests, opCreateSessionAccessRequest, opGetSessionAccessRequest,
	opApproveSessionAccessRequest, opDenySessionAccessRequest, opCancelSessionAccessRequest,
	opUpdateSessionAccessRequestReviewer,
}

// The operations of the operation approvals, which a call makes with the token of a login of
// Permit Elements, and which operationApproval answers.
const (
	opListOperationApprovals          = "list_operation_approvals"
	opCreateOperationApproval         = "create_operation_approval"
	opGetOperationApproval            = "get_operation_approval"
	opApproveOperationApproval        = "approve_operation_approval"
	opDenyOperationApproval           = "deny_operation_approval"
	opCancelOperationApproval         = "cancel_operation_approval"
	opUpdateOperationApprovalReviewer = "update_operation_approval_reviewer"
)

// operationApprovalOps are the operations that operationApproval answers.
var operationApprovalOps = []string{
	opListOperationApprovals, opCreateOperationApproval, opGetOperationApproval,
	opApproveOperationApproval, opDenyOperationApproval, opCancelOperationApproval,
	opUpdateOperationApprovalReviewer,
}

// The keys of the roles of a resource that the operation approvals of its instances read: a user
// who has the reviewer role on an instance reviews its approvals, and an approval assigns the
// approved role on the instance to the user who filed it.
const (
	reviewerRole = "_Reviewer_"
	approvedRole = "_Approved_"
)

// login is a login of Permit Elements that the fake issued: the scope of the API key that asked
// for it, and the user and the tenant that it logged in, as objects of that environment.
type login struct {
	scope        scope
	user, tenant object
}

// sessionActor returns whom a request of the login f.viewer, whose path has segments, with IDs in
// place of the keys of the project and the environment, acts as: the config of Permit Elements of
// its path, by its key or its ID, and the user and the tenant of the login, at the lowest level
// that the config gives a role that the user has in the tenant, as levelOf and rolesInTenant say;
// or the status and the body of the error of a config that the environment does not have, 404.
// The caller holds f.mu.
func (f *Fake) sessionActor(segments []string) (actor, int, any) {
	s := scopeOf(segments)
	config, ok := find(f.objectsOf(s, "elements", "config"), segments[6])
	if !ok {
		return actor{}, http.StatusNotFound, errorBody("NOT_FOUND", "no Elements config "+
			segments[6])
	}
	who := actor{config: config, user: f.viewer.user, tenant: f.viewer.tenant}
	who.level = levelOf(config, f.rolesInTenant(s, who.user, who.tenant))
	return who, 0, nil
}

// sessionAccessRequest answers a request of the access requests of the login f.viewer to rt, whose
// path has segments, with IDs in place of the keys of the project and the environment, whose body
// holds fields, nil without a body, and whose query is query. The user's level in the config of
// the path, as sessionActor gives it, decides what the user may do, as the API decides it:
//
//   - a create, at any level, files an access request in the tenant of the login, as accessRequest
//     says;
//   - at level 4 or none, every other request gets 403;
//   - the list answers the access requests of the tenant of the login, those filed through any
//     config, at level 1 or 2 every one, and at level 3 those that the user filed, that the
//     filters of the query keep, the filters status and role as accessRequest says and the filter
//     tenant those of the tenant with its key or its ID, as requestedTenant says, each with the
//     email address and the names of the user who filed it, in the paginated object of the page of
//     the query, as envelope says;
//   - a get answers an access request that the user may review, as mayReview says;
//   - an approval and a denial of a pending request that another user filed, and that the user
//     may review, review it, as accessRequest says, and an approval assigns its role in its
//     tenant;
//   - a cancel by the user who filed a pending request sets its status to canceled, at level 3
//     too;
//   - an update by the reviewer of a pending request, which the user may review for the request's
//     role and, when the body has a role, by its key or its ID, for that role too, the fake's own
//     rule, sets the role of the body when it has one, the comment of the body when it has one,
//     and the time of the change.
//
// The list holds only the access requests of the tenant of the login, and a get, an approval, a
// denial, a cancel or an update of an access request that the tenant of the login does not hold
// gets 404, as one that the environment does not hold does: this scoping to the tenant of the
// login, of the list too, and its 404 are the fake's own. An update with a role that the
// environment does not have gets 404 too; every other request that the user may not make, as the
// list above says, gets 403. The filters resource and resource_instance_id of the
// list are filters that the fake does not model. The caller holds f.mu.
func (f *Fake) sessionAccessRequest(rt route, segments []string, fields object, query url.Values,
) (int, any) {
	who, status, refused := f.sessionActor(segments)
	switch {
	case status != 0:
		return status, refused
	case rt.Op == opCreateSessionAccessRequest && fields != nil:
		return f.fileAccessRequest(rt, segments, who, fields)
	case rt.Op == opCreateSessionAccessRequest:
		return f.unsupported(rt)
	case who.level < 1 || who.level > 3:
		return http.StatusForbidden, errorBody("FORBIDDEN", "the user's level in the Elements "+
			"config does not let the user see the access requests")
	}
	s := scopeOf(segments)
	held := ofLoginTenant(who, f.objectsOf(s, "facts", "access_requests"))
	if rt.Op == opListSessionAccessRequests {
		visible := slices.DeleteFunc(held, func(r object) bool {
			return who.level == 3 && text(r, "requesting_user_id") != text(who.user, "id")
		})
		listed := f.keep(rt.Op, segments, visible, query)
		return http.StatusOK, envelope(f.withRequesters(s, listed), query)
	}
	request, ok := find(held, segments[8])
	switch {
	case !ok:
		return http.StatusNotFound, errorBody("NOT_FOUND", "no access request "+segments[8])
	case rt.Op == opCancelSessionAccessRequest:
		return cancelAccessRequest(who, request)
	case rt.Op == opGetSessionAccessRequest && mayReview(who, request):
		return http.StatusOK, request
	case rt.Op == opGetSessionAccessRequest:
		return http.StatusForbidden, errorBody("FORBIDDEN", "the user may not review the access "+
			"request")
	case fields == nil:
		return f.unsupported(rt)
	case rt.Op == opUpdateSessionAccessRequestReviewer:
		return f.updateAccessRequest(s, who, request, fields)
	case !mayReview(who, request):
		return http.StatusForbidden, errorBody("FORBIDDEN", "the user may not review the access "+
			"request")
	}
	return f.reviewAccessRequest(rt, segments, who, request, fields)
}

// updateAccessRequest answers an update by who, its reviewer, of request, an access request of the
// environment of s, with fields, its body, as sessionAccessRequest says. The caller holds f.mu.
func (f *Fake) updateAccessRequest(s scope, who actor, request, fields object) (int, any) {
	details, _ := request["access_request_details"].(object)
	role := text(details, "role")
	allowed := mayReviewRole(who, role)
	if ident, ok := fields["role"].(string); ok {
		found, ok := find(f.objectsOf(s, "schema", "roles"), ident)
		if !ok {
			return http.StatusNotFound, errorBody("NOT_FOUND", "no role "+ident)
		}
		role = text(found, "id")
		allowed = allowed && mayReviewRole(who, role)
	}
	switch {
	case !allowed:
		return http.StatusForbidden, errorBody("FORBIDDEN", "the user may not review the access "+
			"request")
	case text(request, "status") != requestPending:
		return http.StatusForbidden, errorBody("FORBIDDEN", "the access request is "+
			text(request, "status")+", not pending")
	}
	details["role"] = role
	if comment, ok := fields["reviewer_comment"]; ok {
		request["reviewer_comment"] = comment
	}
	request["updated_at"] = timestamp()
	return http.StatusOK, request
}

// requestedTenant is the filter tenant of the list of the access requests of a login of Permit
// Elements: it keeps a request in the tenant of the environment of the list whose key or ID is
// the value, and none for a tenant that the environment does not have.
func requestedTenant(f *Fake, r listRequest, o object, values []string) bool {
	details, _ := o["access_request_details"].(object)
	tenant, ok := find(f.objectsOf(scopeOf(r.segments), "facts", "tenants"), values[0])
	return ok && text(details, "tenant") == text(tenant, "id")
}

// ofLoginTenant returns a new slice of the access requests or the operation approvals of requests
// that are in the tenant of who, a login, in their order: the fake's own scoping of the routes of
// a login.
func ofLoginTenant(who actor, requests []object) []object {
	return slices.DeleteFunc(slices.Clone(requests), func(r object) bool {
		details, _ := r["access_request_details"].(object)
		return text(details, "tenant") != text(who.tenant, "id")
	})
}

// operationApproval answers a request of the operation approvals of the login f.viewer to rt,
// whose path has segments, with IDs in place of the keys of the project and the environment,
// whose body holds fields, nil without a body, and whose query is query. Its path names a config
// of Permit Elements, by its key or its ID, that the environment must have, and the roles of the
// login's user on the resource instance of an approval decide what the user may do, whatever the
// user's level in the config, as mayReviewApproval says:
//
//   - a create files a pending operation approval of the type operation_approval by the user, on
//     the resource instance of its body, by its ID, or by its key among the instances of the
//     resource of its body, in the tenant of its body, through the path's config, with its reason;
//     with a resource or a tenant that the environment does not have it gets 404, and with a
//     tenant other than that of the login it gets 403, the fake's own answer: the SDK's docs tell
//     the caller to give the tenant of the login, and no scenario files in another;
//   - the list answers the approvals of the environment in the tenant of the login that the
//     filters of the query keep, the filter status those with its status and the filters resource
//     and resource_instance those of the resource and of the instance with its key or its ID, in
//     the order in which they were filed, in the paginated object of the page of the query, as
//     envelope says, but with only the approvals of the page that the user may review in the
//     tenant of the login in data, each with the email address and the names of the user who filed
//     it and the keys of its resource and of its instance, as listedApprovals says, and with the
//     number of those in page_count;
//   - a get answers an approval that the user filed or may review in its tenant;
//   - an update by the reviewer of a pending approval that the user may review in its tenant sets
//     the comment of the body when it has one and the time of the change;
//   - an approval and a denial of a pending approval that another user filed and that the user may
//     approve or deny in the tenant of the login decide it, as decideApproval says;
//   - a cancel by the user who filed a pending approval sets its status to canceled.
//
// A get, an update, an approval, a denial or a cancel of an approval that the tenant of the login
// does not hold gets 404, as one that the environment does not hold does: this scoping to the
// tenant of the login and its 404 are the fake's own. One that the user may not make, as the list
// above says, gets 403. A create whose resource instance the environment does not have is a request
// that the fake does not implement, as the API then creates the instance. The fake records no
// origin of an approval, which Leftovers would report, as the API has no delete of one. The caller
// holds f.mu.
func (f *Fake) operationApproval(rt route, segments []string, fields object, query url.Values,
) (int, any) {
	who, status, refused := f.sessionActor(segments)
	switch {
	case status != 0:
		return status, refused
	case rt.Op == opCreateOperationApproval && fields != nil:
		return f.fileOperationApproval(rt, segments, who, fields)
	case rt.Op == opCreateOperationApproval:
		return f.unsupported(rt)
	case rt.Op == opListOperationApprovals:
		return http.StatusOK, f.listOperationApprovals(segments, who, query)
	}
	s := scopeOf(segments)
	approval, ok := find(ofLoginTenant(who, f.objectsOf(s, "facts", "operation_approvals")),
		segments[8])
	details, _ := approval["access_request_details"].(object)
	filed := text(approval, "requesting_user_id") == text(who.user, "id")
	switch {
	case !ok:
		return http.StatusNotFound, errorBody("NOT_FOUND", "no operation approval "+segments[8])
	case rt.Op == opCancelOperationApproval:
		return cancelAccessRequest(who, approval)
	case rt.Op == opGetOperationApproval &&
		(filed || f.mayReviewApproval(s, who.user, text(details, "tenant"), approval, "")):
		return http.StatusOK, approval
	case rt.Op == opGetOperationApproval:
		return http.StatusForbidden, errorBody("FORBIDDEN", "the user may not read the operation "+
			"approval")
	case fields == nil:
		return f.unsupported(rt)
	case rt.Op == opUpdateOperationApprovalReviewer:
		return f.commentOnApproval(s, who, approval, fields)
	}
	return f.decideApproval(rt, s, who, approval, fields)
}

// fileOperationApproval answers a create of an operation approval to rt, whose path has segments,
// with IDs in place of the keys of the project and the environment, by who, with fields, its
// body, as operationApproval says. The caller holds f.mu.
func (f *Fake) fileOperationApproval(rt route, segments []string, who actor, fields object,
) (int, any) {
	s := scopeOf(segments)
	details, _ := fields["access_request_details"].(object)
	resource, ok := find(f.objectsOf(s, "schema", "resources"), text(details, "resource"))
	if !ok {
		return http.StatusNotFound, errorBody("NOT_FOUND", "no resource "+
			text(details, "resource"))
	}
	tenant, ok := find(f.objectsOf(s, "facts", "tenants"), text(details, "tenant"))
	if !ok {
		return http.StatusNotFound, errorBody("NOT_FOUND", "no tenant "+text(details, "tenant"))
	}
	if text(tenant, "id") != text(who.tenant, "id") {
		return http.StatusForbidden, errorBody("FORBIDDEN", "the operation approval names a "+
			"tenant other than the tenant of the login")
	}
	instances := f.objectsOf(s, "facts", "resource_instances")
	ident := text(details, "resource_instance")
	instance, ok := find(instances, ident)
	if !ok {
		instance, ok = find(instances, text(resource, "key")+":"+ident)
	}
	if !ok {
		return f.unsupported(rt)
	}
	now := timestamp()
	approval := object{
		"id": f.newID(), "organization_id": f.org, "project_id": segments[3],
		"environment_id": segments[4], "created_at": now, "updated_at": now,
		"access_request_details": object{
			"tenant": text(tenant, "id"), "resource": text(resource, "id"),
			"resource_instance": text(instance, "id"), "element_config_id": text(who.config, "id"),
		},
		"type": "operation_approval", "status": requestPending,
		"requesting_user_id": text(who.user, "id"),
	}
	if reason, ok := fields["reason"]; ok {
		approval["reason"] = reason
	}
	path := collectionIn(s, "facts", "operation_approvals")
	f.store[path] = append(f.store[path], approval)
	return http.StatusOK, approval
}

// listOperationApprovals returns the paginated object of the list of the operation approvals of
// who, a login of the environment of segments, the path of the list, whose query is query, as
// operationApproval says. The caller holds f.mu.
func (f *Fake) listOperationApprovals(segments []string, who actor, query url.Values) object {
	s := scopeOf(segments)
	inTenant := ofLoginTenant(who, f.objectsOf(s, "facts", "operation_approvals"))
	page := envelope(f.keep(opListOperationApprovals, segments, inTenant, query), query)
	data, _ := page["data"].([]object)
	reviewed := slices.DeleteFunc(data, func(a object) bool {
		return !f.mayReviewApproval(s, who.user, text(who.tenant, "id"), a, "")
	})
	page["data"], page["page_count"] = f.listedApprovals(s, reviewed), len(reviewed)
	return page
}

// listedApprovals returns a copy of each operation approval of approvals, of the environment of
// s, with the email address, the first name and the last name of the user who filed it, as
// withRequesters gives them, and the keys of its resource and of its resource instance, in
// resource_key and resource_instance_key, as the list answers them. The caller holds f.mu.
func (f *Fake) listedApprovals(s scope, approvals []object) []object {
	listed := f.withRequesters(s, approvals)
	for _, a := range listed {
		details, _ := a["access_request_details"].(object)
		resource, _ := find(f.objectsOf(s, "schema", "resources"), text(details, "resource"))
		instance, _ := find(f.objectsOf(s, "facts", "resource_instances"),
			text(details, "resource_instance"))
		a["resource_key"], a["resource_instance_key"] = text(resource, "key"), text(instance, "key")
	}
	return listed
}

// mayReviewApproval reports whether user may review approval, an operation approval of the
// environment of s, in the tenant whose ID is tenantID, and, unless action is empty, approve or
// deny it, as action, approve or deny, names: the resource of approval has the role _Reviewer_,
// which grants review and action, each named with the key of the resource or without it, and a
// role assignment of the environment names the user, that role, the tenant and the resource
// instance of approval, each by its key or its ID. The caller holds f.mu.
func (f *Fake) mayReviewApproval(s scope, user object, tenantID string, approval object,
	action string,
) bool {
	details, _ := approval["access_request_details"].(object)
	resource, _ := find(f.objectsOf(s, "schema", "resources"), text(details, "resource"))
	role, ok := find(f.resourceRolesOf(s, resource), reviewerRole)
	if !ok || !grants(role, resource, "review") || action != "" && !grants(role, resource, action) {
		return false
	}
	tenant, _ := find(f.objectsOf(s, "facts", "tenants"), tenantID)
	instance, _ := find(f.objectsOf(s, "facts", "resource_instances"),
		text(details, "resource_instance"))
	return slices.ContainsFunc(f.objectsOf(s, "facts", "role_assignments"), func(a object) bool {
		return isNamed(user, text(a, "user")) && isNamed(role, text(a, "role")) &&
			isNamed(tenant, text(a, "tenant")) && isNamed(instance, text(a, "resource_instance"))
	})
}

// resourceRolesOf returns the roles of resource, a resource of the environment of s. The caller
// holds f.mu.
func (f *Fake) resourceRolesOf(s scope, resource object) []object {
	return f.store[collectionOf([]string{
		"", "v2", "schema", s.project, s.environment, "resources", text(resource, "id"), "roles",
	})]
}

// grants reports whether role, a role of resource, grants action, named with the key of the
// resource, such as document:review, or without it.
func grants(role, resource object, action string) bool {
	permissions, _ := role["permissions"].([]any)
	return slices.ContainsFunc(permissions, func(p any) bool {
		return p == action || p == text(resource, "key")+":"+action
	})
}

// commentOnApproval answers an update by who, its reviewer, of approval, an operation approval of
// the environment of s, with fields, its body, as operationApproval says. The caller holds f.mu.
func (f *Fake) commentOnApproval(s scope, who actor, approval, fields object) (int, any) {
	details, _ := approval["access_request_details"].(object)
	switch {
	case !f.mayReviewApproval(s, who.user, text(details, "tenant"), approval, ""):
		return http.StatusForbidden, errorBody("FORBIDDEN", "the user may not review the "+
			"operation approval")
	case text(approval, "status") != requestPending:
		return http.StatusForbidden, errorBody("FORBIDDEN", "the operation approval is "+
			text(approval, "status")+", not pending")
	}
	if comment, ok := fields["reviewer_comment"]; ok {
		approval["reviewer_comment"] = comment
	}
	approval["updated_at"] = timestamp()
	return http.StatusOK, approval
}

// decideApproval answers an approval or a denial, to rt, by who of approval, an operation approval
// of the environment of s, with fields, its body. Unless approval is pending, another user filed
// it and who may approve or deny it in the tenant of the login, as mayReviewApproval says, it gets
// 403. Else it sets the reviewer, the comment of the body when it has one, the status, approved or
// denied, and the time of the change, but not the time of the review, which the API leaves unset;
// and an approval assigns the role _Approved_ of the resource of approval on its instance to the
// user who filed it, in its tenant, as a POST to the role assignments does. An approval gets 404
// and changes nothing when the resource has no role _Approved_, and 403 when the user who filed it
// has no role in its tenant, in the tenant or on an instance. The caller holds f.mu.
func (f *Fake) decideApproval(rt route, s scope, who actor, approval, fields object) (int, any) {
	action, decided := "deny", requestDenied
	if rt.Op == opApproveOperationApproval {
		action, decided = "approve", requestApproved
	}
	if text(approval, "status") != requestPending ||
		text(approval, "requesting_user_id") == text(who.user, "id") ||
		!f.mayReviewApproval(s, who.user, text(who.tenant, "id"), approval, action) {
		return http.StatusForbidden, errorBody("FORBIDDEN", "the user may not "+action+
			" the operation approval")
	}
	if decided == requestApproved {
		if status, refused := f.grantApproval(s, approval); status != 0 {
			return status, refused
		}
	}
	if comment, ok := fields["reviewer_comment"]; ok {
		approval["reviewer_comment"] = comment
	}
	approval["status"], approval["reviewer_user_id"] = decided, text(who.user, "id")
	approval["updated_at"] = timestamp()
	return http.StatusOK, approval
}

// grantApproval assigns the role _Approved_ of the resource of approval, an operation approval of
// the environment of s, on its instance to the user who filed it, in its tenant, as decideApproval
// says; or returns the status and the body of its error. The caller holds f.mu.
func (f *Fake) grantApproval(s scope, approval object) (int, any) {
	details, _ := approval["access_request_details"].(object)
	resource, _ := find(f.objectsOf(s, "schema", "resources"), text(details, "resource"))
	if _, ok := find(f.resourceRolesOf(s, resource), approvedRole); !ok {
		return http.StatusNotFound, errorBody("NOT_FOUND", "the resource "+
			text(resource, "key")+" has no role "+approvedRole)
	}
	user, _ := find(f.objectsOf(s, "facts", "users"), text(approval, "requesting_user_id"))
	tenant, _ := find(f.objectsOf(s, "facts", "tenants"), text(details, "tenant"))
	if !slices.ContainsFunc(f.objectsOf(s, "facts", "role_assignments"), func(a object) bool {
		return isNamed(user, text(a, "user")) && isNamed(tenant, text(a, "tenant"))
	}) {
		return http.StatusForbidden, errorBody("FORBIDDEN", "the user who filed the operation "+
			"approval has no role in its tenant")
	}
	instance, _ := find(f.objectsOf(s, "facts", "resource_instances"),
		text(details, "resource_instance"))
	name, _ := identOf(instance)
	f.create(assignRole, []string{"", "v2", "facts", s.project, s.environment, "role_assignments"},
		object{
			"user": text(user, "key"), "role": approvedRole, "tenant": text(tenant, "key"),
			"resource_instance": name,
		})
	return 0, nil
}

// approvalResource is the filter resource of the list of the operation approvals: it keeps an
// approval of an operation on an instance of the resource of the environment of the list whose key
// or ID is the value.
func approvalResource(f *Fake, r listRequest, o object, values []string) bool {
	details, _ := o["access_request_details"].(object)
	resource, _ := find(f.objectsOf(scopeOf(r.segments), "schema", "resources"),
		text(details, "resource"))
	return isNamed(resource, values[0])
}

// approvalInstance is the filter resource_instance of the list of the operation approvals: it
// keeps an approval of an operation on the resource instance of the environment of the list whose
// key or ID is the value.
func approvalInstance(f *Fake, r listRequest, o object, values []string) bool {
	details, _ := o["access_request_details"].(object)
	instance, ok := find(f.objectsOf(scopeOf(r.segments), "facts", "resource_instances"),
		text(details, "resource_instance"))
	return ok && (text(instance, "id") == values[0] || text(instance, "key") == values[0])
}
