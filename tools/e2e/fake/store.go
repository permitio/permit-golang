package fake

import (
	"cmp"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// The operations that the fake answers with more than its store.
const (
	opScope          = "get_api_key_scope"
	opEnvironmentKey = "get_environment_api_key"
	opStats          = "stats_environments"
	opCopy           = "copy_environment"
	opCopyAsync      = "copy_environment_async"
	opCopyResult     = "get_copy_environment_async_result"

	opAssignRolePermissions = "assign_permissions_to_role"
	opRemoveRolePermissions = "remove_permissions_from_role"
	opRoleAncestors         = "get_role_ancestors"
	opRoleDescendants       = "get_role_descendants"
	opBulkReplaceRoles      = "bulk_create_or_replace_roles"

	opAssignResourceRolePermissions = "assign_permissions_to_resource_role"
	opRemoveResourceRolePermissions = "remove_permissions_from_resource_role"
	opResourceRoleAncestors         = "get_resource_role_ancestors"
	opResourceRoleDescendants       = "get_resource_role_descendants"

	opCreateImplicitGrant           = "create_implicit_grant"
	opDeleteImplicitGrant           = "delete_implicit_grant"
	opUpdateImplicitGrantConditions = "update_implicit_grants_conditions"

	opConditionSetAncestors   = "get_condition_set_ancestors"
	opConditionSetDescendants = "get_condition_set_descendants"

	opListSetPermissions   = "list_set_permissions"
	opAssignSetPermissions = "assign_set_permissions" //nolint:gosec // G101: an operation ID

	opReplaceUser      = "replace_user"
	opAssignUserRole   = "assign_role_to_user" //nolint:gosec // G101: an operation ID
	opUnassignUserRole = "unassign_role_from_user"

	opAssignRole                  = "assign_role"
	opListRoleAssignments         = "list_role_assignments"
	opListRoleAssignmentsDetailed = "list_role_assignments_detailed"
	opBulkAssignRole              = "bulk_assign_role"
	opBulkUnassignRole            = "bulk_unassign_role"

	opDetailedInstances = "list_resource_instances_detailed"

	opCreateRelationshipTuple        = "create_relationship_tuple"
	opDeleteRelationshipTuple        = "delete_relationship_tuple"
	opListRelationshipTuples         = "list_relationship_tuples"
	opListRelationshipTuplesDetailed = "list_relationship_tuples_detailed"
	opBulkCreateRelationshipTuples   = "bulk_create_relationship_tuples"
	opBulkDeleteRelationshipTuples   = "bulk_delete_relationship_tuples"

	opBulkCreateUsers              = "bulk_create_users"
	opBulkReplaceUsers             = "bulk_replace_users"
	opBulkDeleteUsers              = "bulk_delete_users"
	opBulkCreateTenants            = "bulk_create_tenants"
	opBulkDeleteTenants            = "bulk_delete_tenants"
	opBulkReplaceResourceInstances = "bulk_replace_resource_instances"
	opBulkDeleteResourceInstances  = "bulk_delete_resource_instances"

	opListPDPConfigs = "list_pdp_configs"
	opRefreshPDPs    = "refresh_environment_pdp_data"
	opRefreshPDP     = "refresh_pdp_data"

	opCreateActionGroup  = "create_resource_action_group"
	opCreateEnvironment  = "create_environment"
	opUpdateEnvironment  = "update_environment"
	opCreateConditionSet = "create_condition_set"
	opCreateUserInvite   = "create_user_invite"
	opUpdateUserInvite   = "update_user_invite"
	opElementsLoginAs    = "elements_login_as"
	opGetAuditLog        = "get_detailed_audit_log"
)

// arrayBodies are the operations whose request body is a JSON array of objects, which the fake
// answers as bulkRoleAssignments says.
var arrayBodies = map[string]bool{opBulkAssignRole: true, opBulkUnassignRole: true}

// answer returns the status and the body of the reply to a request to rt, whose path has
// segments, with IDs in place of keys, whose query is query, and whose body holds fields, nil
// without a body, sent with an API key of the scope key. The caller holds f.mu.
func (f *Fake) answer(rt route, segments []string, fields object, key scope,
	query url.Values,
) (int, any) {
	if slices.Contains(groupOps, rt.Op) {
		return f.group(rt, segments, fields, query)
	}
	if slices.Contains(userInviteOps, rt.Op) {
		return f.userInvite(rt, segments, fields, query)
	}
	if slices.Contains(elementsConfigOps, rt.Op) {
		return f.elementsConfig(rt, segments, fields, query)
	}
	if slices.Contains(accessRequestOps, rt.Op) {
		return f.accessRequest(rt, segments, fields, query)
	}
	if slices.Contains(sessionAccessRequestOps, rt.Op) {
		return f.sessionAccessRequest(rt, segments, fields, query)
	}
	if slices.Contains(operationApprovalOps, rt.Op) {
		return f.operationApproval(rt, segments, fields, query)
	}
	if status, body, refused := refusedBody(rt.Op, fields); refused {
		return status, body
	}
	if status, body, unknown := f.unknownFiltered(rt.Op, segments, query); unknown {
		return status, body
	}
	if rt.Op == opCreateActionGroup && fields != nil && f.isActionKey(segments, fields) {
		return http.StatusConflict, nil
	}
	if rt.Op == opUpdateEnvironment {
		f.keepJWKSClaims(segments, fields)
	}
	switch rt.Op {
	case opElementsLoginAs:
		if fields != nil {
			return f.elementsLogin(key, fields)
		}
		return f.unsupported(rt)
	case opScope:
		body := object{"organization_id": f.org, "project_id": key.project}
		if key.environment != "" {
			body["environment_id"] = key.environment
		}
		return http.StatusOK, body
	case opEnvironmentKey:
		return http.StatusOK, f.issue(scope{project: segments[3], environment: segments[4]})
	case opStats:
		return f.stats(segments)
	case opCopy, opCopyAsync:
		if rt.Method == http.MethodPost && fields != nil {
			return f.copyEnvironment(rt.Op, segments, fields, query)
		}
		return f.unsupported(rt)
	case opCopyResult:
		return f.copyResult(segments)
	case opAssignRolePermissions, opRemoveRolePermissions, opAssignResourceRolePermissions,
		opRemoveResourceRolePermissions:
		if fields != nil {
			return f.rolePermissions(rt.Op, segments, fields)
		}
		return f.unsupported(rt)
	case opRoleAncestors, opRoleDescendants, opResourceRoleAncestors, opResourceRoleDescendants:
		return f.roleRelatives(rt.Op, segments)
	case opCreateImplicitGrant, opDeleteImplicitGrant, opUpdateImplicitGrantConditions:
		if fields != nil {
			return f.implicitGrant(rt.Op, segments, fields)
		}
		return f.unsupported(rt)
	case opBulkReplaceRoles:
		if fields != nil {
			return f.bulkRoles(segments, fields)
		}
		return f.unsupported(rt)
	case opConditionSetAncestors, opConditionSetDescendants:
		return f.conditionSetRelatives(rt.Op, segments, query)
	case opAssignSetPermissions:
		if fields != nil {
			return f.assignSetRule(rt, segments, fields)
		}
		return f.unsupported(rt)
	case opReplaceUser:
		if fields != nil {
			return f.replaceUser(rt, segments, fields)
		}
		return f.unsupported(rt)
	case opAssignUserRole, opUnassignUserRole:
		if fields != nil {
			return f.userRole(rt, segments, fields)
		}
		return f.unsupported(rt)
	case opListRoleAssignmentsDetailed:
		return f.detailedRoleAssignments(segments, query)
	case opDetailedInstances:
		return http.StatusOK, f.detailedInstances(segments, query)
	case opListRelationshipTuplesDetailed:
		tuples := f.store[collectionOf(segments[:len(segments)-1])]
		return http.StatusOK, envelope(f.keep(rt.Op, segments, tuples, query), query)
	case opBulkCreateRelationshipTuples, opBulkDeleteRelationshipTuples:
		if fields != nil {
			return f.bulkRelationshipTuples(rt, segments, fields)
		}
		return f.unsupported(rt)
	case opBulkCreateUsers, opBulkReplaceUsers, opBulkCreateTenants,
		opBulkReplaceResourceInstances:
		if fields != nil {
			return f.bulkWrite(rt, segments, fields)
		}
		return f.unsupported(rt)
	case opBulkDeleteUsers, opBulkDeleteTenants, opBulkDeleteResourceInstances:
		if fields != nil {
			return f.bulkDelete(rt, segments, fields)
		}
		return f.unsupported(rt)
	case opListPDPConfigs:
		return http.StatusOK, listed([]object{f.pdpConfig(segments[3], segments[4])}, query)
	case opRefreshPDPs:
		return f.refreshPDPs(segments, fields)
	case opRefreshPDP:
		return f.refreshPDP(segments)
	case opGetAuditLog:
		return f.getAuditLog(rt, segments)
	}
	if !isParam(rt.segments[len(rt.segments)-1]) {
		return f.collection(rt, segments, fields, query)
	}
	return f.item(rt, segments, fields)
}

// refusedBody returns the status and the body with which the API refuses fields, the body of a
// request of the operation op, and true; or false when it takes it. It refuses a create or an
// update of an environment whose JWKS configuration has neither a URL nor a key, as it verifies
// no token, with 422, a create or an update of a user invite whose key is the empty string, which
// fails the pattern of a key, with 422, though it takes null for the key, and a create of a
// condition set without conditions with 400.
func refusedBody(op string, fields object) (int, any, bool) {
	switch jwks, isObject := fields["jwks"].(object); {
	case (op == opCreateUserInvite || op == opUpdateUserInvite) && fields["key"] == "":
		return http.StatusUnprocessableEntity, errorBody("VALIDATION_ERROR",
			"body.key: the key does not match the pattern of a user key"), true
	case (op == opCreateEnvironment || op == opUpdateEnvironment) && isObject:
		keySet, _ := jwks["jwks"].(object)
		keys, _ := keySet["keys"].([]any)
		if text(jwks, "url") == "" && len(keys) == 0 {
			return http.StatusUnprocessableEntity, errorBody("VALIDATION_ERROR",
				"body.jwks: set `url` or a non-empty `jwks.keys`"), true
		}
	case op == opCreateConditionSet && fields != nil && fields["conditions"] == nil:
		return http.StatusBadRequest, errorBody("BAD_REQUEST", "the condition set has no "+
			"conditions"), true
	}
	return 0, nil, false
}

// jwksClaims are the fields of the JWKS configuration of an environment that an update keeps
// when its configuration leaves them out, as keepJWKSClaims says.
var jwksClaims = []string{"issuer", "audience", "user_key_claim"}

// keepJWKSClaims fills in each field of jwksClaims that the JWKS configuration of fields, the
// body of an update of the environment of the path of segments, with IDs in place of keys, leaves
// out, from the stored configuration of the environment, when it holds a value that is not null,
// as the API does: the configuration of an update replaces the stored one as a whole but for
// these fields, and null clears one. The caller holds f.mu.
func (f *Fake) keepJWKSClaims(segments []string, fields object) {
	jwks, sent := fields["jwks"].(object)
	if !sent {
		return
	}
	env, _ := find(f.store[collectionOf(segments[:len(segments)-1])], segments[len(segments)-1])
	stored, _ := env["jwks"].(object)
	for _, claim := range jwksClaims {
		if _, held := jwks[claim]; !held && stored[claim] != nil {
			jwks[claim] = stored[claim]
		}
	}
}

// isActionKey reports whether fields, the body of a create of an action group of the resource of
// segments, the path of the create with the resource's ID, gives the group the key of an action of
// the resource: one that the resource was created with, or one created on its own. The API
// refuses such a group with 409 and a body without an error code, as the actions and the action
// groups of a resource share the keys of the permissions of its roles. The caller holds f.mu.
func (f *Fake) isActionKey(segments []string, fields object) bool {
	self := segments[:len(segments)-1]
	key := text(fields, "key")
	resource, _ := find(f.store[collectionOf(self[:len(self)-1])], self[len(self)-1])
	actions, _ := resource["actions"].(object)
	if _, ok := actions[key]; ok {
		return true
	}
	_, ok := find(f.store[collectionOf(append(slices.Clone(self), "actions"))], key)
	return ok
}

// elementsLogin answers a login of Permit Elements, sent with an API key of the scope key, as the
// user of fields in the tenant of fields, each by its key or its ID, as the API answers it: with a
// token, a bearer token and a redirect URL that holds the token, for a user with a role in the
// tenant, by a role assignment that names each by its key or its ID, as isNamed says, and a key
// of their environment, and the fake keeps the login of the bearer token, with
// the scope of key, the user and the tenant, so that a request of the login sends the token; and
// else with 200 and the error of the login, its code
// and a redirect URL to an error page, without a token: Forbidden access, 403, for a key of a
// wider level, User not found, 404, for a user that the environment does not have or that has no
// role in the tenant, and Tenant not found, 404, for a tenant that it does not have. The caller
// holds f.mu.
func (f *Fake) elementsLogin(key scope, fields object) (int, any) {
	failed := func(message string, code int) (int, any) {
		return http.StatusOK, object{
			"error": message, "error_code": code,
			"redirect_url": f.server.URL + "/static/embed_error.html",
		}
	}
	if key.environment == "" {
		return failed("Forbidden access", http.StatusForbidden)
	}
	user, hasUser := find(f.objectsOf(key, "facts", "users"), text(fields, "user_id"))
	tenant, hasTenant := find(f.objectsOf(key, "facts", "tenants"), text(fields, "tenant_id"))
	switch {
	case !hasUser:
		return failed("User not found", http.StatusNotFound)
	case !hasTenant:
		return failed("Tenant not found", http.StatusNotFound)
	case !slices.ContainsFunc(f.assignments(key), func(a assignment) bool {
		return isNamed(user, a.user) && isNamed(tenant, a.tenant)
	}):
		return failed("User not found", http.StatusNotFound)
	}
	token, bearer := "fake-elements-token-"+f.newID(), "fake-elements-bearer-"+f.newID()
	f.logins[bearer] = login{scope: key, user: user, tenant: tenant}
	return http.StatusOK, object{
		"token": token, "element_bearer_token": bearer,
		"redirect_url": f.server.URL + "/v2/auth/login_elements?token=" + token,
	}
}

// refreshPDPs answers a refresh of the data of every PDP of an environment, whose path has
// segments, with IDs in place of keys, and whose body holds fields, nil without a body: an update
// with a new ID, of the one PDP that pdpOf gives the environment; or 422 for a body with shard_id,
// which the API rejects on this route. The caller holds f.mu.
func (f *Fake) refreshPDPs(segments []string, fields object) (int, any) {
	if _, ok := fields["shard_id"]; ok {
		return http.StatusUnprocessableEntity, errorBody("VALIDATION_ERROR",
			"shard_id is not supported for an environment-wide refresh")
	}
	pdps := []string{f.pdpOf(segments[4])}
	return http.StatusOK, object{"update_id": f.newID(), "pdp_ids": pdps}
}

// refreshPDP answers a refresh of the data of one PDP, by the ID in its path, which has segments,
// with IDs in place of keys: an update with a new ID, of that PDP, when it is the one PDP that
// pdpOf gives the environment, with a shard_id or without; or 404 for any other ID. The caller
// holds f.mu.
func (f *Fake) refreshPDP(segments []string) (int, any) {
	pdp := segments[6]
	if pdp != f.pdpOf(segments[4]) {
		return http.StatusNotFound, errorBody("NOT_FOUND", "no PDP "+pdp+" in the environment")
	}
	return http.StatusOK, object{"update_id": f.newID(), "pdp_ids": []string{pdp}}
}

// pdpConfig returns the configuration of the one PDP of the environment whose ID is env, of the
// project whose ID is project, as the list of the PDP configs and the statistics of the
// environment hold it: the PDP that pdpOf gives the environment, whose client secret is the
// environment's API key, as a PDP authenticates with it, and whose OPAL token is a fake key of the
// environment that no other reply holds. The caller holds f.mu.
func (f *Fake) pdpConfig(project, env string) object {
	key := f.issue(scope{project: project, environment: env})
	return object{
		"id": f.pdpOf(env), "organization_id": f.org, "project_id": project,
		"environment_id": env, "client_secret": key["secret"],
		"opal_server_access_token": "permit_key_FAKEopal" + strings.ReplaceAll(env, "-", ""),
	}
}

// pdpOf returns the ID of the one PDP of the environment whose ID is env, which it gives the
// environment the first time. The caller holds f.mu.
func (f *Fake) pdpOf(env string) string {
	if _, ok := f.pdps[env]; !ok {
		f.pdps[env] = f.newID()
	}
	return f.pdps[env]
}

// issue returns the API key of the environment of s, which it issues once, as the Permit API's
// reply describes an API key. The caller holds f.mu.
func (f *Fake) issue(s scope) object {
	secret := ""
	for k, ks := range f.keys {
		if ks == s {
			secret = k
		}
	}
	if secret == "" {
		secret = "permit_key_FAKEfakeenv" + strings.ReplaceAll(f.newID(), "-", "")
		f.keys[secret] = s
	}
	return object{
		"id": f.newID(), "organization_id": f.org, "project_id": s.project,
		"environment_id": s.environment, "object_type": "env", "owner_type": "member",
		"secret": secret,
	}
}

// collection answers a request to a route whose path ends with a literal segment: a POST
// creates an object; a GET lists the objects of the collection that the filters of its query
// keep, as keep says, as listed says, or as envelope says for an operation that f.paged names;
// and a DELETE with a body, of an operation of bodyIdentities, removes the object that the body
// names, as names says, or answers 404 when there is none, but 204 for a relationship tuple, as
// the API answers the delete of a relationship tuple that does not exist. The caller holds f.mu.
func (f *Fake) collection(rt route, segments []string, fields object, query url.Values,
) (int, any) {
	path := collectionOf(segments)
	identity, named := bodyIdentities[rt.Op]
	switch {
	case rt.Method == http.MethodGet:
		objects := f.keep(rt.Op, segments, f.store[path], query)
		if f.paged != nil && f.paged(rt.Op) {
			return http.StatusOK, envelope(objects, query)
		}
		return http.StatusOK, listed(objects, query)
	case rt.Method == http.MethodPost && fields != nil:
		return f.create(rt, segments, fields)
	case rt.Method == http.MethodDelete && fields != nil && named:
		kept := slices.DeleteFunc(slices.Clone(f.store[path]), func(o object) bool {
			return names(o, fields, identity)
		})
		if len(kept) == len(f.store[path]) && rt.Op != opDeleteRelationshipTuple {
			return http.StatusNotFound, errorBody("NOT_FOUND", "no object has the identity that "+
				"the body names")
		}
		f.store[path] = kept
		return http.StatusNoContent, nil
	}
	return f.unsupported(rt)
}

// bodyIdentities are the fields that name the object of a DELETE of a collection with a body, by
// the operation of the DELETE, the fields of the schema of its body: of the unassignment of a
// role, also under /facts of the PDP, of the delete of a relationship tuple and of the
// unassignment of a condition set rule. The bulk deletes of the role assignments and of the
// relationship tuples name each of their items so too.
var bodyIdentities = map[string][]string{
	"unassign_role":           {"user", "role", "tenant", "resource_instance"},
	opDeleteRelationshipTuple: {"subject", "relation", "object"},
	"unassign_set_permissions": {
		"user_set", "permission", "resource_set", "is_role", "is_resource",
	},
}

// createIdentities are the fields that tell whether a collection holds the object of a create
// already, by the operation of a create that the API accepts a second time: the assignment of a
// role and the create of a relationship tuple, by the fields that name the object of its DELETE.
// The fake compares the text of the fields: a body that names the same objects in another way, such
// as a user by its ID and not its key, or a role on an instance without the tenant, creates another
// object in the fake, and none at the API.
var createIdentities = map[string][]string{
	opAssignRole:              bodyIdentities["unassign_role"],
	opCreateRelationshipTuple: bodyIdentities[opDeleteRelationshipTuple],
}

// falseByDefault are the fields of an identity that the API reads as false when a body leaves
// them out.
var falseByDefault = []string{"is_role", "is_resource"}

// names reports whether body names o by the fields of identity: o holds each of them that body
// holds, with the same value, and none that body leaves out, so a body without a resource
// instance never names a role on an instance. A field whose value is null counts as left out,
// and a field of falseByDefault that is left out counts as false.
func names(o, body object, identity []string) bool {
	for _, name := range identity {
		want, got := body[name], o[name]
		if slices.Contains(falseByDefault, name) {
			want, got = cmp.Or(want, any(false)), cmp.Or(got, any(false))
		}
		if !reflect.DeepEqual(got, want) {
			return false
		}
	}
	return true
}

// listed returns a copy of objects, the objects of a collection that a GET with query lists, in
// their order, which is empty, not nil, without any: all of them when query holds neither page
// nor per_page, and else the page of page and per_page, the first page of 30 by default, as the
// Permit API pages a list.
func listed(objects []object, query url.Values) []object {
	objects = append([]object{}, objects...)
	if !query.Has("page") && !query.Has("per_page") {
		return objects
	}
	page, perPage := positive(query, "page", 1), positive(query, "per_page", defaultPerPage)
	start := min((page-1)*perPage, len(objects))
	return objects[start:min(start+perPage, len(objects))]
}

// envelope returns the paginated object that the Permit API answers a GET of a collection with
// query, on a route that answers no JSON array, of objects, the objects that the GET lists: in
// data, a copy of those of the page of page and per_page, in their order, the first page of 30
// by default, also when query holds neither, which is empty, not null, without any; in
// total_count, the number of objects; and in page_count, as the Permit API sends it, the number
// of the objects in data.
func envelope(objects []object, query url.Values) object {
	objects = append([]object{}, objects...)
	page, perPage := positive(query, "page", 1), positive(query, "per_page", defaultPerPage)
	start := min((page-1)*perPage, len(objects))
	data := objects[start:min(start+perPage, len(objects))]
	return object{"data": data, "total_count": len(objects), "page_count": len(data)}
}

// holds reports whether o holds each field of fields with the same value.
func holds(o, fields object) bool {
	for k, v := range fields {
		if !reflect.DeepEqual(o[k], v) {
			return false
		}
	}
	return true
}

// create adds an object with fields to the collection of a POST to rt, whose path has segments,
// with a new ID and the IDs of the organization, the project and the environment of the path,
// and records its origin: f.request, the request that created it, and the environment of the
// path. An object of the collection with the identifier of fields is a conflict, and a role
// assignment or a relationship tuple that the collection holds already, as createIdentities says,
// is the answer, as the API accepts it a second time. The caller holds f.mu.
func (f *Fake) create(rt route, segments []string, fields object) (int, any) {
	path := collectionOf(segments)
	if n, ok := identOf(fields); ok {
		if _, taken := find(f.store[path], n); taken {
			return http.StatusConflict, errorBody("CONFLICT", "an object has the key "+n)
		}
	}
	if identity, ok := createIdentities[rt.Op]; ok {
		i := slices.IndexFunc(f.store[path], func(o object) bool {
			return names(o, fields, identity)
		})
		if i >= 0 {
			return http.StatusOK, f.store[path][i]
		}
	}
	o := maps.Clone(fields)
	o["id"] = f.newID()
	created := origin{request: f.request}
	for i, s := range rt.segments {
		switch s {
		case "{proj_id}":
			o["organization_id"], o["project_id"] = f.org, segments[i]
		case "{env_id}":
			o["environment_id"], created.environment = segments[i], segments[i]
		}
	}
	f.store[path] = append(f.store[path], o)
	f.origins[text(o, "id")] = created
	return http.StatusOK, o
}

// item answers a request to a route whose path ends with a parameter, which names an object of
// the collection before it: a GET reads it, a PATCH or a PUT with a body sets its fields, and a
// DELETE deletes it, as remove says, and revokes the API keys of an environment. The caller holds
// f.mu.
func (f *Fake) item(rt route, segments []string, fields object) (int, any) {
	path := collectionOf(segments[:len(segments)-1])
	o, ok := find(f.store[path], segments[len(segments)-1])
	if !ok {
		return http.StatusNotFound, errorBody("NOT_FOUND", "no object "+
			segments[len(segments)-1])
	}
	id, _ := o["id"].(string)
	switch {
	case rt.Method == http.MethodGet:
		return http.StatusOK, o
	case (rt.Method == http.MethodPatch || rt.Method == http.MethodPut) && fields != nil:
		maps.Copy(o, fields)
		o["id"] = id
		return http.StatusOK, o
	case rt.Method == http.MethodDelete:
		f.remove(segments[:len(segments)-1], o)
		maps.DeleteFunc(f.keys, func(_ string, s scope) bool { return s.environment == id })
		return http.StatusNoContent, nil
	}
	return f.unsupported(rt)
}

// assignmentFields are the fields of a role assignment that name an object that remove deletes, by
// the last segment of the path of the object's collection.
var assignmentFields = map[string]string{
	"users": "user", "tenants": "tenant", "resource_instances": "resource_instance",
}

// remove deletes o from the collection whose path has segments, and with a user, a tenant or a
// resource instance the role assignments that name it, by its key or its ID, as the API does. The
// API does so with a role too, whose role assignments the fake keeps. The caller holds f.mu.
func (f *Fake) remove(segments []string, o object) {
	path := collectionOf(segments)
	f.store[path] = slices.DeleteFunc(f.store[path], func(other object) bool {
		return other["id"] == o["id"]
	})
	field, ok := assignmentFields[segments[len(segments)-1]]
	if !ok {
		return
	}
	assignments := collectionIn(scopeOf(segments), "facts", "role_assignments")
	f.store[assignments] = slices.DeleteFunc(f.store[assignments], func(a object) bool {
		return isNamed(o, text(a, field))
	})
}

// detailedInstances answers GET /v2/facts/{proj_id}/{env_id}/resource_instances/detailed, whose
// path has segments, with IDs in place of keys, and whose query is query, as the Permit API
// answers the detailed list of the resource instances: the paginated object of the instances of
// the collection of the path without its last segment that the filters of query keep, as keep
// says, as envelope gives it, each with its relationships. The fake keeps no relationship of an
// instance, so each holds an empty list. The instances that the fake stores stay as they are.
// The caller holds f.mu.
func (f *Fake) detailedInstances(segments []string, query url.Values) object {
	instances := f.store[collectionOf(segments[:len(segments)-1])]
	page := envelope(f.keep(opDetailedInstances, segments, instances, query), query)
	data, _ := page["data"].([]object)
	detailed := make([]object, 0, len(data))
	for _, o := range data {
		instance := maps.Clone(o)
		instance["relationships"] = []any{}
		detailed = append(detailed, instance)
	}
	page["data"] = detailed
	return page
}

// replaceUser answers PUT /v2/facts/{proj_id}/{env_id}/users/{user_id}, whose path has segments,
// with IDs in place of keys, as the Permit API replaces a user: the user of the path takes each
// field of fields, and keeps its ID, the IDs of its scope and each field that fields leaves out,
// with 200; or, when the environment has no such user, the user of fields is created as a POST to
// the users creates it, with 201. A PUT that finds no user creates it after f.beforeCreate, which
// it runs with f.mu released, as the API's create takes time; a PUT of the same user that comes
// in between, and finds no user either, loses the race to create it, as at the API: once the
// user exists, it answers 409 DUPLICATE_ENTITY and changes nothing, and a PUT after it replaces
// the user. The caller holds f.mu.
func (f *Fake) replaceUser(rt route, segments []string, fields object) (int, any) {
	users := segments[:len(segments)-1]
	path := collectionOf(users)
	i := slices.IndexFunc(f.store[path], func(o object) bool {
		return o["id"] == segments[len(segments)-1]
	})
	if i < 0 {
		return f.createUser(rt, segments, fields)
	}
	replaced := maps.Clone(f.store[path][i])
	maps.Copy(replaced, fields)
	for _, kept := range []string{"id", "organization_id", "project_id", "environment_id"} {
		replaced[kept] = f.store[path][i][kept]
	}
	f.store[path][i] = replaced
	return http.StatusOK, replaced
}

// createUser creates the user of fields for a PUT to the path of segments, which names a user
// that the environment does not have, as replaceUser says. The caller holds f.mu, which createUser
// releases while it waits, and holds again when it returns.
func (f *Fake) createUser(rt route, segments []string, fields object) (int, any) {
	self := collectionOf(segments)
	if pending, racing := f.creates[self]; racing {
		pending.losers++
		f.mu.Unlock()
		<-pending.done
		f.mu.Lock()
		return http.StatusConflict, errorBody("DUPLICATE_ENTITY", "the key "+
			segments[len(segments)-1]+" is in use already; your data was not changed")
	}
	pending := &pendingCreate{done: make(chan struct{})}
	f.creates[self] = pending
	request := f.request
	f.mu.Unlock()
	f.beforeCreate()
	f.mu.Lock()
	delete(f.creates, self)
	defer close(pending.done)
	f.request = request
	status, created := f.create(rt, segments[:len(segments)-1], fields)
	if status == http.StatusOK {
		status = http.StatusCreated
	}
	return status, created
}

// userRole answers an assignment, op assign_role_to_user, or an unassignment, op
// unassign_role_from_user, of the role of fields in the tenant of fields to or from the user of
// the path, which has segments, with IDs in place of keys, as resolve found it. The fake keeps the
// roles of a user in its associated_tenants, which a get of the user returns, as the Permit API
// lists them: an entry for each tenant, with the keys of the user's roles in it. The role and the
// tenant are those of the environment, by their keys or IDs, or the request gets 404. An
// assignment adds the role to the tenant's entry, which it adds when the user has none, and
// answers the role assignment, whose ID f.userRoles keeps, so that the assignment of a role that
// the user has already answers the same one, as the API does; an unassignment removes the role
// from the entry, and answers 204, or 404 when the user does not have the role in the tenant, as
// the API's documentation says. A role on a resource instance and a role without a tenant, whose
// replies are not confirmed, are requests that the fake does not implement. The caller holds f.mu.
func (f *Fake) userRole(rt route, segments []string, fields object) (int, any) {
	if _, onInstance := fields["resource_instance"]; onInstance || text(fields, "tenant") == "" {
		return f.unsupported(rt)
	}
	project, environment := segments[3], segments[4]
	roles := collectionOf([]string{"", "v2", "schema", project, environment, "roles"})
	role, ok := find(f.store[roles], text(fields, "role"))
	if !ok {
		return http.StatusNotFound, errorBody("NOT_FOUND", "no role "+text(fields, "role"))
	}
	tenants := collectionOf([]string{"", "v2", "facts", project, environment, "tenants"})
	tenant, ok := find(f.store[tenants], text(fields, "tenant"))
	if !ok {
		return http.StatusNotFound, errorBody("NOT_FOUND", "no tenant "+text(fields, "tenant"))
	}
	user, _ := find(f.store[collectionOf(segments[:6])], segments[6])
	entries, _ := user["associated_tenants"].([]any)
	i := slices.IndexFunc(entries, func(e any) bool {
		entry, _ := e.(object)
		return entry["tenant"] == tenant["key"]
	})
	entry := object{"tenant": tenant["key"], "roles": []any{}, "status": "active"}
	if i >= 0 {
		entry, _ = entries[i].(object)
	}
	held, _ := entry["roles"].([]any)
	has := slices.Contains(held, role["key"])
	assigned := heldRole{text(user, "id"), text(role, "id"), text(tenant, "id")}
	switch {
	case rt.Op == opUnassignUserRole && !has:
		return http.StatusNotFound, errorBody("NOT_FOUND", "the user does not have the role "+
			text(role, "key")+" in the tenant "+text(tenant, "key"))
	case rt.Op == opUnassignUserRole:
		entry["roles"] = slices.DeleteFunc(slices.Clone(held), func(r any) bool {
			return r == role["key"]
		})
		delete(f.userRoles, assigned)
		return http.StatusNoContent, nil
	case !has:
		entry["roles"] = append(held, role["key"])
	}
	if i < 0 {
		user["associated_tenants"] = append(entries, entry)
	}
	if _, ok := f.userRoles[assigned]; !ok {
		f.userRoles[assigned] = f.newID()
	}
	return http.StatusOK, object{
		"id": f.userRoles[assigned], "user": user["key"], "role": role["key"],
		"tenant": tenant["key"], "user_id": user["id"], "role_id": role["id"],
		"tenant_id": tenant["id"], "organization_id": f.org, "project_id": project,
		"environment_id": environment,
	}
}

// detailedRoleAssignments answers GET /v2/facts/{proj_id}/{env_id}/role_assignments/detailed,
// whose path has segments, with IDs in place of keys: the role assignments of the environment
// that the filters of query keep, as keep says, each with its user, its role, its tenant and its
// resource instance as the objects of the environment that it names, with the fields of the
// detailed list, in the paginated object of the page of query, as envelope says, the only form
// of the route's reply. A role assignment that names an object that the environment does not
// have holds an empty object for it. The caller holds f.mu.
func (f *Fake) detailedRoleAssignments(segments []string, query url.Values) (int, any) {
	s := scopeOf(segments)
	kept := f.keep(opListRoleAssignmentsDetailed, segments,
		f.store[collectionOf(segments[:len(segments)-1])], query)
	detailed := make([]object, 0, len(kept))
	for _, a := range kept {
		d := object{"role": fieldsOf(f.assignedRole(s, a), "id", "key", "name", "permissions")}
		for _, name := range []string{"id", "organization_id", "project_id", "environment_id"} {
			d[name] = a[name]
		}
		user, _ := find(f.objectsOf(s, "facts", "users"), text(a, "user"))
		d["user"] = fieldsOf(user, "id", "key", "email", "first_name", "last_name", "attributes")
		tenant, _ := find(f.objectsOf(s, "facts", "tenants"), text(a, "tenant"))
		d["tenant"] = fieldsOf(tenant, "id", "key", "name", "attributes")
		if instance := text(a, "resource_instance"); instance != "" {
			o, _ := find(f.objectsOf(s, "facts", "resource_instances"), instance)
			d["resource_instance"] = fieldsOf(o, "id", "key", "resource", "attributes")
		}
		detailed = append(detailed, d)
	}
	return http.StatusOK, envelope(detailed, query)
}

// assignedRole returns the role of a, a role assignment of the environment of s: a role of the
// environment, for a role in a tenant, or a role of the resource of its instance, for a role on
// an instance; nil when the environment has no such role. The caller holds f.mu.
func (f *Fake) assignedRole(s scope, a object) object {
	roles := f.objectsOf(s, "schema", "roles")
	if resourceType, _, ok := strings.Cut(text(a, "resource_instance"), ":"); ok {
		resource, _ := find(f.objectsOf(s, "schema", "resources"), resourceType)
		roles = f.store[collectionOf([]string{
			"", "v2", "schema", s.project, s.environment, "resources", text(resource, "id"),
			"roles",
		})]
	}
	role, _ := find(roles, text(a, "role"))
	return role
}

// assignRole is the route of the assignment of a role, as which a bulk assignment creates each of
// its role assignments.
var assignRole = route{
	Route: Route{
		Method: http.MethodPost, Template: "/v2/facts/{proj_id}/{env_id}/role_assignments",
		Op: opAssignRole,
	},
	segments: []string{"", "v2", "facts", "{proj_id}", "{env_id}", "role_assignments"},
}

// bulkRoleAssignments answers POST and DELETE
// /v2/facts/{proj_id}/{env_id}/role_assignments/bulk, whose path has segments, with IDs in place
// of keys, and whose body holds items, the role assignments: a POST creates each, in order, as an
// assignment of one does, and answers the report of the number that it created, to which a role
// assignment that the environment holds already adds nothing, as at the API; a DELETE removes
// the role assignment that each item names, as an unassignment of one does, and answers the
// report of the number that it removed, to which an item that names no role assignment adds
// nothing, as the Permit API accepts such an item. The fake reads no missing_user_policy. The
// caller holds f.mu.
func (f *Fake) bulkRoleAssignments(rt route, segments []string, items []object) (int, any) {
	assignments := segments[:len(segments)-1]
	path := collectionOf(assignments)
	before := len(f.store[path])
	switch rt.Method {
	case http.MethodPost:
		for _, item := range items {
			f.create(assignRole, assignments, item) // A role assignment has no key to conflict.
		}
		return http.StatusOK, object{"assignments_created": len(f.store[path]) - before}
	case http.MethodDelete:
		for _, item := range items {
			f.store[path] = slices.DeleteFunc(f.store[path], func(o object) bool {
				return names(o, item, bodyIdentities["unassign_role"])
			})
		}
		return http.StatusOK, object{"assignments_removed": before - len(f.store[path])}
	}
	return f.unsupported(rt)
}

// createRelationshipTuple is the route of the create of a relationship tuple, as which a bulk
// create creates each of its tuples.
var createRelationshipTuple = route{
	Route: Route{
		Method: http.MethodPost, Template: "/v2/facts/{proj_id}/{env_id}/relationship_tuples",
		Op: opCreateRelationshipTuple,
	},
	segments: []string{"", "v2", "facts", "{proj_id}", "{env_id}", "relationship_tuples"},
}

// bulkRelationshipTuples answers POST and DELETE
// /v2/facts/{proj_id}/{env_id}/relationship_tuples/bulk, whose path has segments, with IDs in
// place of keys, and whose body holds fields, which the check of its operation accepted: a POST
// creates each relationship tuple of its operations, in order, as a create of one does, and a
// DELETE removes the relationship tuple that each item of its idents names, as a delete of one
// does, to which an item that names no relationship tuple adds nothing, as the Permit API
// accepts such an item. Each answers an empty object, as the spec gives the reply no field. The
// caller holds f.mu.
func (f *Fake) bulkRelationshipTuples(rt route, segments []string, fields object) (int, any) {
	tuples := segments[:len(segments)-1]
	switch rt.Method {
	case http.MethodPost:
		items, _ := fields["operations"].([]any)
		for _, item := range items {
			if tuple, ok := item.(object); ok {
				f.create(createRelationshipTuple, tuples, tuple) // A relationship tuple has no key.
			}
		}
		return http.StatusOK, object{}
	case http.MethodDelete:
		path := collectionOf(tuples)
		items, _ := fields["idents"].([]any)
		for _, item := range items {
			if key, ok := item.(object); ok {
				f.store[path] = slices.DeleteFunc(f.store[path], func(o object) bool {
					return names(o, key, bodyIdentities["delete_relationship_tuple"])
				})
			}
		}
		return http.StatusOK, object{}
	}
	return f.unsupported(rt)
}

// fieldsOf returns the fields of o whose names are among names, those that o holds; an empty
// object for a nil o.
func fieldsOf(o object, names ...string) object {
	fields := object{}
	for _, name := range names {
		if v, ok := o[name]; ok {
			fields[name] = v
		}
	}
	return fields
}

// createEnvironment is the route of the create of an environment, as which a copy into a new
// environment creates it.
var createEnvironment = route{
	Route:    Route{Method: http.MethodPost, Template: "/v2/projects/{proj_id}/envs"},
	segments: []string{"", "v2", "projects", "{proj_id}", "envs"},
}

// environmentsOf returns the key of the collection of the environments of the project whose ID
// is project.
func environmentsOf(project string) string {
	return collectionOf([]string{"", "v2", "projects", project, "envs"})
}

// stats answers GET /v2/projects/{proj_id}/envs/{env_id}/stats, whose path has segments, with
// IDs in place of keys: the environment, with statistics of zero and the one PDP configuration
// that pdpConfig gives the environment. The caller holds f.mu.
func (f *Fake) stats(segments []string) (int, any) {
	project, id := segments[3], segments[5]
	env, _ := find(f.store[environmentsOf(project)], id)
	o := maps.Clone(env)
	o["pdp_configs"] = []object{f.pdpConfig(project, id)}
	o["stats"] = object{
		"roles": 0, "users": 0, "policies": 0, "resources": 0, "tenants": 0,
		"has_decision_logs": false, "members": []object{}, "mau": 0,
	}
	return http.StatusOK, o
}

// copyEnvironment answers a copy of the environment of the path, which has segments, with IDs in
// place of keys, into the target_env of fields: a new environment, which it creates in the
// project as a POST to its environments does, or an existing one, by its key or its ID. It copies
// no object, as the fake keeps none that a scenario reads from a copy. A copy, op copy_environment,
// answers 201 with the environment of the target; a copy in the background, op
// copy_environment_async, answers 202 with a task that is processing, whose result the fake keeps
// for copyResult, as having succeeded, or, when query holds a wait that is a number more than 0,
// with that result, as the copy ends at once, within the wait. A target that names neither, a new
// environment whose key the project has, and an existing environment that it does not have get
// 422, 409 and 404. The caller holds f.mu.
func (f *Fake) copyEnvironment(op string, segments []string, fields object, query url.Values,
) (int, any) {
	project := segments[3]
	target, _ := fields["target_env"].(object)
	var env object
	switch created, existing := target["new"], target["existing"]; {
	case created != nil:
		attrs, _ := created.(object)
		status, answer := f.create(createEnvironment, segments[:5], attrs)
		if status != http.StatusOK {
			return status, answer
		}
		env, _ = answer.(object)
	case existing != nil:
		ident, _ := existing.(string)
		found, ok := find(f.store[environmentsOf(project)], ident)
		if !ok {
			return http.StatusNotFound, errorBody("NOT_FOUND", "no environment "+ident)
		}
		env = found
	default:
		return http.StatusUnprocessableEntity, errorBody("VALIDATION_ERROR",
			"the target names no environment")
	}
	if op == opCopy {
		return http.StatusCreated, env
	}
	tasks := collectionOf(segments) + "/tasks"
	id := f.newID()
	ended := object{"task_id": id, "status": "success", "result": env}
	f.store[tasks] = append(f.store[tasks], ended)
	if wait, err := strconv.ParseFloat(query.Get("wait"), 64); err == nil && wait > 0 {
		return http.StatusAccepted, ended
	}
	return http.StatusAccepted, object{"task_id": id, "status": "processing"}
}

// copyResult answers GET /v2/projects/{proj_id}/envs/{env_id}/copy/async/{task_id}/result, whose
// path has segments: the task of a copy in the background of the environment of the path, or 404
// for a task that it does not have. The caller holds f.mu.
func (f *Fake) copyResult(segments []string) (int, any) {
	tasks := collectionOf(segments[:len(segments)-2]) + "/tasks"
	for _, task := range f.store[tasks] {
		if task["task_id"] == segments[len(segments)-2] {
			return http.StatusOK, task
		}
	}
	return http.StatusNotFound, errorBody("NOT_FOUND", "no task "+segments[len(segments)-2])
}

// rolePermissions answers a grant, op assign_permissions_to_role or
// assign_permissions_to_resource_role, or a removal, op remove_permissions_from_role or
// remove_permissions_from_resource_role, of the permissions of fields to or from the role of the
// path, which has segments, with IDs in place of keys, as resolve found it: the role with the
// permissions that it did not have added, or with those of fields left out, as the Permit API
// skips a permission that the role has already, or does not have. A permission of a role of a
// resource is the bare key of an action, as the API adds the resource to it: a grant of one given
// as <resource>:<action> gets 404 and grants nothing, and its removal removes nothing. The caller
// holds f.mu.
func (f *Fake) rolePermissions(op string, segments []string, fields object) (int, any) {
	role, _ := find(f.store[collectionOf(segments[:len(segments)-2])], segments[len(segments)-2])
	have, _ := role["permissions"].([]any)
	given, _ := fields["permissions"].([]any)
	if op == opAssignResourceRolePermissions {
		for _, p := range given {
			if s, _ := p.(string); strings.Contains(s, ":") {
				return http.StatusNotFound, errorBody("MISSING_PERMISSIONS",
					"the resource has no action "+s)
			}
		}
	}
	remove := op == opRemoveRolePermissions || op == opRemoveResourceRolePermissions
	kept := slices.DeleteFunc(append([]any{}, have...), func(p any) bool {
		return remove && slices.Contains(given, p)
	})
	if !remove {
		for _, p := range given {
			if !slices.Contains(kept, p) {
				kept = append(kept, p)
			}
		}
	}
	role["permissions"] = kept
	return http.StatusOK, role
}

// roleRelatives answers the ancestors, op get_role_ancestors or get_resource_role_ancestors, or
// the descendants, op get_role_descendants or get_resource_role_descendants, of the role of the
// path, which has segments, with IDs in place of keys, as resolve found it: the roles of its
// collection that it extends, or that extend it, directly or through other roles, in the order
// in which the fake finds them, as a JSON array in the roles of an object. The caller holds f.mu.
func (f *Fake) roleRelatives(op string, segments []string) (int, any) {
	roles := f.store[collectionOf(segments[:len(segments)-2])]
	start, _ := find(roles, segments[len(segments)-2])
	ancestors := op == opRoleAncestors || op == opResourceRoleAncestors
	found := []object{}
	queue := []object{start}
	for len(queue) > 0 {
		role := queue[0]
		queue = queue[1:]
		for _, other := range roles {
			step := ancestors && extends(role, other) || !ancestors && extends(other, role)
			known := other["id"] == start["id"] || slices.ContainsFunc(found, func(o object) bool {
				return o["id"] == other["id"]
			})
			if step && !known {
				found = append(found, other)
				queue = append(queue, other)
			}
		}
	}
	return http.StatusOK, object{"roles": found}
}

// implicitGrant answers a create, op create_implicit_grant, or a delete, op
// delete_implicit_grant, of the implicit grant of the rule of fields of the role of the path,
// which has segments, with IDs in place of keys, as resolve found it, or a change of the
// conditions of its implicit grants, op update_implicit_grants_conditions, to fields. The fake
// keeps the rules in the users_with_role of the granted_to of the role, and the conditions in its
// when, as the Permit API describes a role of a resource. A create finds the resource, its role
// and the relation of the resource of the path that the rule names, by their keys or IDs, or gets
// 404, adds the rule with their IDs, and answers it. The Permit API does not keep the when of the
// rule that a create sends: a run against it listed the rule in the role's granted_to with
// no_direct_roles_on_object false after a create that sent true, so the fake keeps the when of
// such a rule as that default, and answers the rule as it keeps it. A delete removes each rule
// that names the role, the resource and the relation of fields as they are given, and answers
// 204, or 404 when there is none. A change of the conditions sets them to fields, and answers
// them. The caller holds f.mu.
func (f *Fake) implicitGrant(op string, segments []string, fields object) (int, any) {
	role, _ := find(f.store[collectionOf(segments[:8])], segments[8])
	grantedTo, ok := role["granted_to"].(object)
	if !ok {
		grantedTo = object{}
		role["granted_to"] = grantedTo
	}
	rules, _ := grantedTo["users_with_role"].([]any)
	switch op {
	case opUpdateImplicitGrantConditions:
		grantedTo["when"] = fields
		return http.StatusOK, fields
	case opDeleteImplicitGrant:
		kept := slices.DeleteFunc(slices.Clone(rules), func(r any) bool {
			rule, _ := r.(object)
			return rule["role"] == fields["role"] && rule["on_resource"] == fields["on_resource"] &&
				rule["linked_by_relation"] == fields["linked_by_relation"]
		})
		if len(kept) == len(rules) {
			return http.StatusNotFound, errorBody("NOT_FOUND", "the role has no such rule")
		}
		grantedTo["users_with_role"] = kept
		return http.StatusNoContent, nil
	}
	resources := segments[:6]
	related, ok := find(f.store[collectionOf(resources)], text(fields, "on_resource"))
	if !ok {
		return http.StatusNotFound, errorBody("NOT_FOUND", "no resource "+
			text(fields, "on_resource"))
	}
	relatedRoles := collectionOf(append(slices.Clone(resources), text(related, "id"), "roles"))
	relatedRole, ok := find(f.store[relatedRoles], text(fields, "role"))
	if !ok {
		return http.StatusNotFound, errorBody("NOT_FOUND", "no role "+text(fields, "role"))
	}
	relations := collectionOf(append(slices.Clone(segments[:7]), "relations"))
	relation, ok := find(f.store[relations], text(fields, "linked_by_relation"))
	if !ok {
		return http.StatusNotFound, errorBody("NOT_FOUND", "no relation "+
			text(fields, "linked_by_relation"))
	}
	rule := maps.Clone(fields)
	if _, sent := rule["when"]; sent {
		rule["when"] = object{"no_direct_roles_on_object": false}
	}
	rule["role_id"], rule["resource_id"] = relatedRole["id"], related["id"]
	rule["relation_id"] = relation["id"]
	grantedTo["users_with_role"] = append(rules, rule)
	return http.StatusOK, rule
}

// extends reports whether role extends the role other: whether the extends of role hold the key
// of other.
func extends(role, other object) bool {
	keys, _ := role["extends"].([]any)
	return slices.Contains(keys, other["key"])
}

// conditionSetRelatives answers the ancestors, op get_condition_set_ancestors, or the
// descendants, op get_condition_set_descendants, of the condition set of the path, which has
// segments, with IDs in place of keys, as resolve found it: the sets that its parent_id leads to,
// its parent first, or the sets whose parent_id leads to it, in the order in which the fake finds
// them, as a JSON array of the first page of query, as listed says, whatever page the query asks
// for, as the Permit API reads no page on these routes: page 2 and page 50 hold the same sets as
// page 1, as measured. The caller holds f.mu.
func (f *Fake) conditionSetRelatives(op string, segments []string, query url.Values,
) (int, any) {
	sets := f.store[collectionOf(segments[:6])]
	start, _ := find(sets, segments[6])
	found := []object{}
	queue := []object{start}
	for len(queue) > 0 {
		set := queue[0]
		queue = queue[1:]
		for _, other := range sets {
			step := op == opConditionSetAncestors && set["parent_id"] == other["id"] ||
				op == opConditionSetDescendants && other["parent_id"] == set["id"]
			known := other["id"] == start["id"] || slices.ContainsFunc(found, func(o object) bool {
				return o["id"] == other["id"]
			})
			if step && !known {
				found = append(found, other)
				queue = append(queue, other)
			}
		}
	}
	firstPage := maps.Clone(query)
	if firstPage.Has("page") {
		firstPage.Set("page", "1")
	}
	return http.StatusOK, listed(found, firstPage)
}

// setRuleFields are the fields of a condition set rule that say what it grants: a create of a
// rule whose three fields another rule has grants nothing new.
var setRuleFields = []string{"user_set", "permission", "resource_set"}

// assignSetRule answers POST /v2/facts/{proj_id}/{env_id}/set_rules, whose path has segments,
// with IDs in place of keys: it creates the rule of fields, as a POST to a collection creates an
// object, and answers with a JSON array of the rule, as the Permit API answers. The API answers a
// create of a rule that grants what a rule that it holds grants already with 409, though its
// documentation says that it skips it, and the fake does not implement such a create. The caller
// holds f.mu.
func (f *Fake) assignSetRule(rt route, segments []string, fields object) (int, any) {
	granted := fieldsOf(fields, setRuleFields...)
	if slices.ContainsFunc(f.store[collectionOf(segments)], func(o object) bool {
		return holds(o, granted)
	}) {
		return f.unsupported(rt)
	}
	status, rule := f.create(rt, segments, fields)
	return status, []any{rule}
}

// createRole is the route of the create of a role, as which a bulk replace creates a role.
var createRole = route{
	Route:    Route{Method: http.MethodPost, Template: "/v2/schema/{proj_id}/{env_id}/roles"},
	segments: []string{"", "v2", "schema", "{proj_id}", "{env_id}", "roles"},
}

// bulkRoles answers PUT /v2/schema/{proj_id}/{env_id}/bulk/roles, whose path has segments, with
// IDs in place of keys: it creates each role of the operations of fields whose key the
// environment does not have, as a POST to its roles does, and replaces the definition of each
// that it has, keeping its ID, and answers with the keys of the roles that it created and of
// those that it replaced. A create that the POST would answer with an error, such as 409 for a
// key that is the ID of another role, ends the bulk replace with that answer, after the
// operations before it. The caller holds f.mu.
func (f *Fake) bulkRoles(segments []string, fields object) (int, any) {
	scope := append(slices.Clone(segments[:5]), "roles")
	roles := collectionOf(scope)
	created, updated := []any{}, []any{}
	operations, _ := fields["operations"].([]any)
	for _, operation := range operations {
		definition, _ := operation.(object)
		key, _ := definition["key"].(string)
		i := slices.IndexFunc(f.store[roles], func(o object) bool { return o["key"] == key })
		if i < 0 {
			if status, body := f.create(createRole, scope, definition); status != http.StatusOK {
				return status, body
			}
			created = append(created, key)
			continue
		}
		replaced := maps.Clone(definition)
		for _, kept := range []string{"id", "organization_id", "project_id", "environment_id"} {
			replaced[kept] = f.store[roles][i][kept]
		}
		f.store[roles][i] = replaced
		updated = append(updated, key)
	}
	return http.StatusOK, object{"created": created, "updated": updated}
}

// bulkCollection returns the collection that a bulk route of the facts writes, whose path has
// segments, such as /v2/facts/{proj_id}/{env_id}/bulk/users with IDs in place of keys: the route
// of the create of one of its objects, and the segments of its path, those of the bulk route
// without bulk.
func bulkCollection(segments []string) (route, []string) {
	name := segments[len(segments)-1]
	create := route{
		Route: Route{
			Method: http.MethodPost, Template: "/v2/facts/{proj_id}/{env_id}/" + name,
		},
		segments: []string{"", "v2", "facts", "{proj_id}", "{env_id}", name},
	}
	return create, append(slices.Clone(segments[:5]), name)
}

// bulkWrite answers POST /v2/facts/{proj_id}/{env_id}/bulk/users and .../bulk/tenants, and PUT
// .../bulk/users and .../bulk/resource_instances, whose path has segments, with IDs in place of
// keys: it creates each object of the operations of fields, in order, as a POST to its collection
// does; a PUT replaces each object that the collection has, by its identifier, with the object of
// its operation, which keeps its ID and the IDs of its scope, and, for a user, each field that the
// operation leaves out, as the PUT of one user does, while an instance loses them, as the API
// answers it. A create that the POST would answer with an error, such as 409 for a key that the
// collection has, ends the call with that answer and puts the collection back as it was before the
// call, so the call writes nothing, as the API's documentation says that a bulk create of users
// writes none of them for a 409. The collection is all that the call writes: the fake stores the
// inline role assignments of a user as a field of the user, and assigns no role for them. It
// answers the JSON object without fields of the spec. The caller holds f.mu.
func (f *Fake) bulkWrite(rt route, segments []string, fields object) (int, any) {
	create, collection := bulkCollection(segments)
	path := collectionOf(collection)
	before := slices.Clone(f.store[path])
	operations, _ := fields["operations"].([]any)
	for _, operation := range operations {
		o, _ := operation.(object)
		ident, _ := identOf(o)
		i := slices.IndexFunc(f.store[path], func(stored object) bool {
			n, ok := identOf(stored)
			return ok && n == ident
		})
		if rt.Method == http.MethodPut && i >= 0 {
			replaced := maps.Clone(o)
			if rt.Op == opBulkReplaceUsers {
				replaced = maps.Clone(f.store[path][i])
				maps.Copy(replaced, o)
			}
			for _, kept := range []string{"id", "organization_id", "project_id", "environment_id"} {
				replaced[kept] = f.store[path][i][kept]
			}
			f.store[path][i] = replaced
			continue
		}
		if status, body := f.create(create, collection, o); status != http.StatusOK {
			f.store[path] = before
			return status, body
		}
	}
	return http.StatusOK, object{}
}

// bulkDelete answers DELETE /v2/facts/{proj_id}/{env_id}/bulk/users, .../bulk/tenants and
// .../bulk/resource_instances, whose path has segments, with IDs in place of keys: it deletes
// each object of the collection that an ident of fields names, by its ID or its identifier, but an
// instance by <resource>:<key> alone, as remove says, and answers the JSON object without fields
// of the spec. An ident that names no object deletes nothing, and the API accepts it, but for a
// tenant, which gets 404; an ident of an instance without a colon, such as its ID, gets 422, and
// the call deletes nothing then, as the API answers them. The caller holds f.mu.
func (f *Fake) bulkDelete(rt route, segments []string, fields object) (int, any) {
	_, collection := bulkCollection(segments)
	path := collectionOf(collection)
	idents, _ := fields["idents"].([]any)
	for _, ident := range idents {
		s, _ := ident.(string)
		_, found := find(f.store[path], s)
		switch {
		case rt.Op == opBulkDeleteResourceInstances && !strings.Contains(s, ":"):
			return http.StatusUnprocessableEntity, errorBody("VALIDATION_ERROR",
				"Resource instance ident must be in the format 'resource:key'")
		case rt.Op == opBulkDeleteTenants && !found:
			return http.StatusNotFound, errorBody("NOT_FOUND", "no tenant "+s)
		}
	}
	for _, ident := range idents {
		s, _ := ident.(string)
		if o, ok := find(f.store[path], s); ok {
			f.remove(collection, o)
		}
	}
	return http.StatusOK, object{}
}

// unsupported fails the test for a request that the fake does not implement, such as a POST
// without a body, and answers it with 501.
func (f *Fake) unsupported(rt route) (int, any) {
	f.tb.Errorf("fake: %s %s (%s): the fake does not implement this request", rt.Method,
		rt.Template, rt.Op)
	return http.StatusNotImplemented, errorBody("NOT_IMPLEMENTED", "the fake does not implement "+
		"this request")
}
