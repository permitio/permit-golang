package fake

import (
	"maps"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The operations of the access requests that a call makes with an API key, as a user of a
// tenant, which accessRequest answers.
const (
	opListAccessRequests          = "list_access_requests"
	opCreateAccessRequest         = "create_access_request"
	opGetAccessRequest            = "get_access_request"
	opApproveAccessRequest        = "approve_access_request"
	opDenyAccessRequest           = "deny_access_request"
	opCancelAccessRequest         = "cancel_access_request"
	opUpdateAccessRequestReviewer = "update_access_request_reviewer"
)

// accessRequestOps are the operations that accessRequest answers.
var accessRequestOps = []string{
	opListAccessRequests, opCreateAccessRequest, opGetAccessRequest, opApproveAccessRequest,
	opDenyAccessRequest, opCancelAccessRequest, opUpdateAccessRequestReviewer,
}

// The statuses of an access request that the fake gives one.
const (
	requestPending  = "pending"
	requestApproved = "approved"
	requestDenied   = "denied"
	requestCanceled = "canceled"
)

// requestTenantResource is the resource of an access request for a role in a tenant, as the fake
// answers it, as it keeps no ID of the resource of the tenants.
const requestTenantResource = "__tenant"

// actor is whom a request of the access requests acts as: the config of Permit Elements, the user
// and the tenant of its path, as objects of the environment, and level, the lowest permission
// level, such as 1 for LEVEL_1, that the config gives a role that the user has in the tenant, or 0
// when it gives none of them a level.
type actor struct {
	config, user, tenant object
	level                int
}

// accessRequest answers a request of the access requests to rt, whose path has segments, with IDs
// in place of the keys of the project and the environment, whose body holds fields, nil without
// a body, and whose query is query. Its path names the config of Permit Elements, the user and the
// tenant that it acts as, each by its key or its ID, as actorOf says, and the user's level in the
// config decides what the user may do, as the API decides it:
//
//   - a create, at any level, files a pending access request of the type access_request by the
//     user for the role of its body, by its key or its ID, in the path's tenant, which its body
//     names too, with its reason; with another tenant in its body it gets 403, and with a role
//     that the environment does not have 404;
//   - an update by the reviewer gets 403 and changes nothing, as the API refuses it with an API
//     key at every level;
//   - at level 4 or none, every other request gets 403;
//   - the list answers the access requests filed through the config in the tenant, as
//     heldRequests says, at level 1 or 2 every one, and at level 3 those that the user filed, that
//     the filters of the query keep, the filter status those with its status and the filter role
//     those for the role of the environment with its key or its ID, in the order in which they
//     were filed, each with the email address and the names that the user who filed it has, in
//     the paginated object of the page of the query, as envelope says;
//   - at level 3, an approval, a denial and a cancel get 403;
//   - a get answers an access request that the user may review, as mayReview says;
//   - an approval and a denial of a pending access request that another user filed and that the
//     user may review set the reviewer, the comment of the body, the status, approved or denied,
//     and the time of the review, and an approval assigns the request's role to the user who filed
//     it, in its tenant, as a POST to the role assignments does; the role of the body is ignored,
//     as the API ignores it;
//   - a cancel by the user who filed a pending access request sets its status to canceled.
//
// A get, an approval, a denial or a cancel of an access request that the config and the tenant do
// not hold gets 404; a get, an approval or a denial of one that the user may not review gets 403;
// an approval or a denial of the user's own request, or of one that is no longer pending, gets
// 403; and so does a cancel by another user or of a request that is no longer pending. A create
// for a role on a resource or a resource instance is a request that the fake does not implement,
// and the filters resource and resource_instance_id of the list are filters that it does not
// model. The fake records no origin of an access request, which Leftovers would report, as the
// API has no delete of one. The caller holds f.mu.
func (f *Fake) accessRequest(rt route, segments []string, fields object, query url.Values,
) (int, any) {
	who, status, refused := f.actorOf(segments)
	if status != 0 {
		return status, refused
	}
	reviewer := who.level == 1 || who.level == 2
	held := f.heldRequests(segments, who)
	switch {
	case rt.Op == opCreateAccessRequest && fields != nil:
		return f.fileAccessRequest(rt, segments, who, fields)
	case rt.Op == opCreateAccessRequest:
		return f.unsupported(rt)
	case rt.Op == opUpdateAccessRequestReviewer:
		return http.StatusForbidden, errorBody("FORBIDDEN", "the API refuses an update by the "+
			"reviewer of an access request with an API key")
	case !reviewer && who.level != 3:
		return http.StatusForbidden, errorBody("FORBIDDEN", "the user's level in the Elements "+
			"config does not let the user see the access requests")
	case rt.Op == opListAccessRequests:
		visible := slices.DeleteFunc(held, func(r object) bool {
			return !reviewer && text(r, "requesting_user_id") != text(who.user, "id")
		})
		listed := f.keep(rt.Op, segments, visible, query)
		return http.StatusOK, envelope(f.withRequesters(scopeOf(segments), listed), query)
	case !reviewer && rt.Op != opGetAccessRequest:
		return http.StatusForbidden, errorBody("FORBIDDEN", "the user's level in the Elements "+
			"config does not let the user review or cancel an access request")
	}
	request, ok := find(held, segments[11])
	switch {
	case !ok:
		return http.StatusNotFound, errorBody("NOT_FOUND", "no access request "+segments[11])
	case rt.Op == opCancelAccessRequest:
		return cancelAccessRequest(who, request)
	case !mayReview(who, request):
		return http.StatusForbidden, errorBody("FORBIDDEN", "the user may not review the access "+
			"request")
	case rt.Op == opGetAccessRequest:
		return http.StatusOK, request
	case fields != nil:
		return f.reviewAccessRequest(rt, segments, who, request, fields)
	}
	return f.unsupported(rt)
}

// actorOf returns whom the request of the access requests whose path has segments, with IDs in
// place of the keys of the project and the environment, acts as; or the status and the body of the
// error of a config of Permit Elements that the environment does not have, 404, or of a user or a
// tenant that it does not have, or a user who has no role in the tenant, 401, as rolesInTenant
// gives the roles of the user in the tenant. The caller holds f.mu.
func (f *Fake) actorOf(segments []string) (actor, int, any) {
	s := scopeOf(segments)
	configs := collectionOf([]string{"", "v2", "elements", s.project, s.environment, "config"})
	config, ok := find(f.store[configs], segments[6])
	if !ok {
		return actor{}, http.StatusNotFound, errorBody("NOT_FOUND", "no Elements config "+
			segments[6])
	}
	user, ok := find(f.objectsOf(s, "facts", "users"), segments[8])
	if !ok {
		return actor{}, http.StatusUnauthorized, errorBody("UNAUTHORIZED", "no user "+segments[8])
	}
	tenant, ok := find(f.objectsOf(s, "facts", "tenants"), segments[10])
	if !ok {
		return actor{}, http.StatusUnauthorized, errorBody("UNAUTHORIZED", "no tenant "+
			segments[10])
	}
	held := f.rolesInTenant(s, user, tenant)
	if len(held) == 0 {
		return actor{}, http.StatusUnauthorized, errorBody("UNAUTHORIZED", "the user "+
			segments[8]+" has no role in the tenant "+segments[10])
	}
	return actor{config: config, user: user, tenant: tenant, level: levelOf(config, held)}, 0, nil
}

// rolesInTenant returns the IDs of the roles that user has in tenant, objects of the environment
// of s: those of the role assignments of the environment, without a resource instance, that name
// the user, a role of the environment and the tenant, each by its key or its ID. The caller holds
// f.mu.
func (f *Fake) rolesInTenant(s scope, user, tenant object) []string {
	roles := f.objectsOf(s, "schema", "roles")
	var held []string
	for _, a := range f.objectsOf(s, "facts", "role_assignments") {
		role, found := find(roles, text(a, "role"))
		if found && text(a, "resource_instance") == "" && isNamed(user, text(a, "user")) &&
			isNamed(tenant, text(a, "tenant")) {
			held = append(held, text(role, "id"))
		}
	}
	return held
}

// isNamed reports whether ident is the ID or the identifier of o.
func isNamed(o object, ident string) bool {
	_, ok := find([]object{o}, ident)
	return ok
}

// levelOf returns the lowest permission level, such as 1 for LEVEL_1, under which the
// roles_to_levels of config lists one of the roles whose IDs are roleIDs, or 0 when it lists none
// of them.
func levelOf(config object, roleIDs []string) int {
	levels, _ := config["roles_to_levels"].(object)
	lowest := math.MaxInt
	for name, held := range levels {
		n, err := strconv.Atoi(strings.TrimPrefix(name, "LEVEL_"))
		list, _ := held.([]any)
		if err == nil && slices.ContainsFunc(list, func(r any) bool {
			entry, _ := r.(object)
			return slices.Contains(roleIDs, text(entry, "id"))
		}) {
			lowest = min(lowest, n)
		}
	}
	if lowest == math.MaxInt {
		return 0
	}
	return lowest
}

// heldRequests returns the access requests of the environment of segments, the path of a request
// of the access requests, that were filed through who's config in who's tenant, in the order in
// which they were filed. The caller holds f.mu.
func (f *Fake) heldRequests(segments []string, who actor) []object {
	held := slices.Clone(f.objectsOf(scopeOf(segments), "facts", "access_requests"))
	return slices.DeleteFunc(held, func(r object) bool {
		details, _ := r["access_request_details"].(object)
		return text(details, "element_config_id") != text(who.config, "id") ||
			text(details, "tenant") != text(who.tenant, "id")
	})
}

// mayReview reports whether who may review request, as a get, an approval and a denial need, as
// mayReviewRole says of the role of request.
func mayReview(who actor, request object) bool {
	details, _ := request["access_request_details"].(object)
	return mayReviewRole(who, text(details, "role"))
}

// mayReviewRole reports whether who may review a request for the role whose ID is roleID: the
// config of who gives the role a level, and who is at level 1, or at level 2 when that level is
// not 1.
func mayReviewRole(who actor, roleID string) bool {
	level := levelOf(who.config, []string{roleID})
	return level != 0 && (who.level == 1 || who.level == 2 && level != 1)
}

// withRequesters returns a copy of each access request of requests, of the environment of s, with
// the email address, the first name and the last name that the user who filed it has, as the list
// answers them. The caller holds f.mu.
func (f *Fake) withRequesters(s scope, requests []object) []object {
	users := f.objectsOf(s, "facts", "users")
	listed := make([]object, 0, len(requests))
	for _, r := range requests {
		item := maps.Clone(r)
		if user, ok := find(users, text(r, "requesting_user_id")); ok {
			for _, name := range []string{"email", "first_name", "last_name"} {
				if v, ok := user[name]; ok {
					item["requesting_user_"+name] = v
				}
			}
		}
		listed = append(listed, item)
	}
	return listed
}

// fileAccessRequest answers a create of an access request to rt, whose path has segments, with IDs
// in place of the keys of the project and the environment, by who, with fields, its body, as
// accessRequest says. The caller holds f.mu.
func (f *Fake) fileAccessRequest(rt route, segments []string, who actor, fields object,
) (int, any) {
	details, _ := fields["access_request_details"].(object)
	switch {
	case text(details, "resource") != "" || text(details, "resource_instance") != "":
		return f.unsupported(rt)
	case !isNamed(who.tenant, text(details, "tenant")):
		return http.StatusForbidden, errorBody("FORBIDDEN", "the access request names a tenant "+
			"other than the tenant of the path")
	}
	role, ok := find(f.objectsOf(scopeOf(segments), "schema", "roles"), text(details, "role"))
	if !ok {
		return http.StatusNotFound, errorBody("NOT_FOUND", "no role "+text(details, "role"))
	}
	now := timestamp()
	request := object{
		"id": f.newID(), "organization_id": f.org, "project_id": segments[3],
		"environment_id": segments[4], "created_at": now, "updated_at": now,
		"access_request_details": object{
			"tenant": text(who.tenant, "id"), "resource": requestTenantResource,
			"role": text(role, "id"), "element_config_id": text(who.config, "id"),
		},
		"type": "access_request", "status": requestPending,
		"requesting_user_id": text(who.user, "id"),
	}
	if reason, ok := fields["reason"]; ok {
		request["reason"] = reason
	}
	path := collectionIn(scopeOf(segments), "facts", "access_requests")
	f.store[path] = append(f.store[path], request)
	return http.StatusOK, request
}

// reviewAccessRequest answers an approval or a denial, to rt, whose path has segments, with IDs in
// place of the keys of the project and the environment, of request, an access request that who
// may review, with fields, its body, as accessRequest says. The caller holds f.mu.
func (f *Fake) reviewAccessRequest(rt route, segments []string, who actor, request,
	fields object,
) (int, any) {
	switch {
	case text(request, "requesting_user_id") == text(who.user, "id"):
		return http.StatusForbidden, errorBody("FORBIDDEN", "a user may not review an access "+
			"request of the user's own")
	case text(request, "status") != requestPending:
		return http.StatusForbidden, errorBody("FORBIDDEN", "the access request is "+
			text(request, "status")+", not pending")
	}
	s := scopeOf(segments)
	details, _ := request["access_request_details"].(object)
	if comment, ok := fields["reviewer_comment"]; ok {
		request["reviewer_comment"] = comment
	}
	now := timestamp()
	request["reviewer_user_id"], request["updated_at"] = text(who.user, "id"), now
	switch rt.Op {
	case opApproveAccessRequest, opApproveSessionAccessRequest:
		request["status"], request["reviewed_at"] = requestApproved, now
		user, _ := find(f.objectsOf(s, "facts", "users"), text(request, "requesting_user_id"))
		role, _ := find(f.objectsOf(s, "schema", "roles"), text(details, "role"))
		tenant, _ := find(f.objectsOf(s, "facts", "tenants"), text(details, "tenant"))
		f.create(assignRole, []string{
			"", "v2", "facts", s.project, s.environment, "role_assignments",
		}, object{
			"user": text(user, "key"), "role": text(role, "key"), "tenant": text(tenant, "key"),
		})
	case opDenyAccessRequest, opDenySessionAccessRequest:
		request["status"], request["reviewed_at"] = requestDenied, now
	}
	return http.StatusOK, request
}

// cancelAccessRequest answers a cancel by who of request, an access request or an operation
// approval, as accessRequest, sessionAccessRequest and operationApproval say.
func cancelAccessRequest(who actor, request object) (int, any) {
	switch {
	case text(request, "requesting_user_id") != text(who.user, "id"):
		return http.StatusForbidden, errorBody("FORBIDDEN", "only the user who filed a request "+
			"cancels it")
	case text(request, "status") != requestPending:
		return http.StatusForbidden, errorBody("FORBIDDEN", "the request is "+
			text(request, "status")+", not pending")
	}
	request["status"], request["updated_at"] = requestCanceled, timestamp()
	return http.StatusOK, request
}

// timestamp returns the time now as the API writes a timestamp, in RFC 3339, in UTC.
func timestamp() string {
	return time.Now().UTC().Format(time.RFC3339)
}

// requestedRole is the filter role of the list of the access requests: it keeps a request for the
// role of the environment of the list whose key or ID is the value.
func requestedRole(f *Fake, r listRequest, o object, values []string) bool {
	details, _ := o["access_request_details"].(object)
	role, ok := find(f.objectsOf(scopeOf(r.segments), "schema", "roles"), values[0])
	return ok && text(details, "role") == text(role, "id")
}
