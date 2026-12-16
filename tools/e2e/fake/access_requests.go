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
// tenant that it acts as, each by its key or its ID, as actorOf says:
//
//   - the list answers the access requests that the user may see, as visibleRequests says, that
//     the filters of the query keep, the filter status those with its status and the filter role
//     those for the role of the environment with its key or its ID, in the order in which they
//     were filed, each with the email address and the names that the user who filed it has, in
//     the paginated object of the page of the query, as envelope says;
//   - a create, at level 1 or 2, files a pending access request of the type access_request by the
//     user for the role of its body, by its key or its ID, in the path's tenant, which its body
//     names too, with its reason; at another level, or with another tenant in its body, it gets
//     403, and with a role that the environment does not have 404;
//   - a get answers an access request that the user may see;
//   - an approval, a denial and an update by the reviewer, at level 1, of a pending access request
//     that another user filed, set the reviewer and the comment of the body, and the role of the
//     body, by its key or its ID, in place of the request's; an approval and a denial also set the
//     status, approved or denied, and the time of the review, and an approval assigns the
//     request's role to the user who filed it, in its tenant, as a POST to the role assignments
//     does. At another level, or for the user's own request, they get 403, and with a role that
//     the environment does not have 404;
//   - a cancel by the user who filed a pending access request sets its status to canceled, and a
//     cancel by another user gets 403.
//
// An access request that the user may not see, or that the config and the tenant do not hold, gets
// 404, and a review or a cancel of one that is no longer pending 400. A create for a role on a
// resource or a resource instance is a request that the fake does not implement, and the filters
// resource and resource_instance_id of the list are filters that it does not model. The fake
// records no origin of an access request, which Leftovers would report, as the API has no delete
// of one. The caller holds f.mu.
func (f *Fake) accessRequest(rt route, segments []string, fields object, query url.Values,
) (int, any) {
	who, status, refused := f.actorOf(segments)
	if status != 0 {
		return status, refused
	}
	visible := f.visibleRequests(segments, who)
	switch {
	case rt.Op == opListAccessRequests:
		listed := f.keep(rt.Op, segments, visible, query)
		return http.StatusOK, envelope(f.withRequesters(scopeOf(segments), listed), query)
	case rt.Op == opCreateAccessRequest && fields != nil:
		return f.fileAccessRequest(rt, segments, who, fields)
	case rt.Op == opCreateAccessRequest:
		return f.unsupported(rt)
	}
	request, ok := find(visible, segments[11])
	switch {
	case !ok:
		return http.StatusNotFound, errorBody("NOT_FOUND", "no access request "+segments[11])
	case rt.Op == opGetAccessRequest:
		return http.StatusOK, request
	case rt.Op == opCancelAccessRequest:
		return cancelAccessRequest(who, request)
	case fields != nil && slices.Contains([]string{
		opApproveAccessRequest, opDenyAccessRequest, opUpdateAccessRequestReviewer,
	}, rt.Op):
		return f.reviewAccessRequest(rt, segments, who, request, fields)
	}
	return f.unsupported(rt)
}

// actorOf returns whom the request of the access requests whose path has segments, with IDs in
// place of the keys of the project and the environment, acts as; or the status and the body of the
// error of a config of Permit Elements, a user or a tenant that the environment does not have,
// 404, or of a user who has no role in the tenant, 401. A role of the user in the tenant is a role
// assignment of the environment, without a resource instance, that names the user, the role and
// the tenant, each by its key or its ID. The caller holds f.mu.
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
		return actor{}, http.StatusNotFound, errorBody("NOT_FOUND", "no user "+segments[8])
	}
	tenant, ok := find(f.objectsOf(s, "facts", "tenants"), segments[10])
	if !ok {
		return actor{}, http.StatusNotFound, errorBody("NOT_FOUND", "no tenant "+segments[10])
	}
	roles := f.objectsOf(s, "schema", "roles")
	var held []string
	for _, a := range f.objectsOf(s, "facts", "role_assignments") {
		role, found := find(roles, text(a, "role"))
		if found && text(a, "resource_instance") == "" && isNamed(user, text(a, "user")) &&
			isNamed(tenant, text(a, "tenant")) {
			held = append(held, text(role, "id"))
		}
	}
	if len(held) == 0 {
		return actor{}, http.StatusUnauthorized, errorBody("UNAUTHORIZED", "the user "+
			segments[8]+" has no role in the tenant "+segments[10])
	}
	return actor{config: config, user: user, tenant: tenant, level: levelOf(config, held)}, 0, nil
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

// visibleRequests returns the access requests of the environment of segments, the path of a
// request of the access requests, that who may see, in the order in which they were filed: those
// filed through who's config in who's tenant, by any user at level 1, and else those that who's
// user filed. The caller holds f.mu.
func (f *Fake) visibleRequests(segments []string, who actor) []object {
	return slices.DeleteFunc(slices.Clone(f.store[collectionOf(segments[:6])]),
		func(r object) bool {
			details, _ := r["access_request_details"].(object)
			return text(details, "element_config_id") != text(who.config, "id") ||
				text(details, "tenant") != text(who.tenant, "id") ||
				who.level != 1 && text(r, "requesting_user_id") != text(who.user, "id")
		})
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
	case who.level != 1 && who.level != 2:
		return http.StatusForbidden, errorBody("FORBIDDEN", "the user's level in the Elements "+
			"config does not let the user file an access request")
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
	path := collectionOf(segments[:6])
	f.store[path] = append(f.store[path], request)
	return http.StatusOK, request
}

// reviewAccessRequest answers an approval, a denial or an update by the reviewer, to rt, whose
// path has segments, with IDs in place of the keys of the project and the environment, of
// request, an access request that who may see, with fields, its body, as accessRequest says. The
// caller holds f.mu.
func (f *Fake) reviewAccessRequest(rt route, segments []string, who actor, request,
	fields object,
) (int, any) {
	switch {
	case who.level != 1:
		return http.StatusForbidden, errorBody("FORBIDDEN", "only a user at LEVEL_1 of the "+
			"Elements config reviews an access request")
	case text(request, "requesting_user_id") == text(who.user, "id"):
		return http.StatusForbidden, errorBody("FORBIDDEN", "a user may not review an access "+
			"request of the user's own")
	case text(request, "status") != requestPending:
		return http.StatusBadRequest, errorBody("BAD_REQUEST", "the access request is "+
			text(request, "status")+", not pending")
	}
	s := scopeOf(segments)
	details, _ := request["access_request_details"].(object)
	if ident := text(fields, "role"); ident != "" {
		role, ok := find(f.objectsOf(s, "schema", "roles"), ident)
		if !ok {
			return http.StatusNotFound, errorBody("NOT_FOUND", "no role "+ident)
		}
		details["role"] = text(role, "id")
	}
	if comment, ok := fields["reviewer_comment"]; ok {
		request["reviewer_comment"] = comment
	}
	now := timestamp()
	request["reviewer_user_id"], request["updated_at"] = text(who.user, "id"), now
	switch rt.Op {
	case opApproveAccessRequest:
		request["status"], request["reviewed_at"] = requestApproved, now
		user, _ := find(f.objectsOf(s, "facts", "users"), text(request, "requesting_user_id"))
		role, _ := find(f.objectsOf(s, "schema", "roles"), text(details, "role"))
		f.create(assignRole, append(slices.Clone(segments[:5]), "role_assignments"), object{
			"user": text(user, "key"), "role": text(role, "key"), "tenant": text(who.tenant, "key"),
		})
	case opDenyAccessRequest:
		request["status"], request["reviewed_at"] = requestDenied, now
	}
	return http.StatusOK, request
}

// cancelAccessRequest answers a cancel of request, an access request that who may see, as
// accessRequest says.
func cancelAccessRequest(who actor, request object) (int, any) {
	switch {
	case text(request, "requesting_user_id") != text(who.user, "id"):
		return http.StatusForbidden, errorBody("FORBIDDEN", "only the user who filed an access "+
			"request cancels it")
	case text(request, "status") != requestPending:
		return http.StatusBadRequest, errorBody("BAD_REQUEST", "the access request is "+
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
