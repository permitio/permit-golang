package fake

import (
	"runtime"
	"testing"
)

// The role assignments of alice of the role editor in the tenant t1, and on the instance
// document:d1 in t1, as a body sends them and as nameOf names them.
const (
	tenantRole   = `{"user": "alice", "role": "editor", "tenant": "t1"}`
	instanceRole = `{"user": "alice", "role": "editor", "tenant": "t1", ` +
		`"resource_instance": "document:d1"}`
	tenantRoleName   = "user=alice role=editor tenant=t1"
	instanceRoleName = tenantRoleName + " resource_instance=document:d1"
)

// TestResourceInstances checks that the fake finds a resource instance by <resource>:<key> and by
// its ID, and not by its key alone, and that its detailed list gives each instance with no
// relationships, which the instance itself does not hold.
func TestResourceInstances(t *testing.T) {
	h := newEnvironment(t)
	const instances = "$facts/resource_instances"
	h.run(steps{
		{"POST " + instances + " as doc", `{"resource": "document", "key": "a"}`, "200"},
		{"POST " + instances, `{"resource": "folder", "key": "a"}`, "200"},
		{
			"POST " + instances, `{"resource": "document", "key": "a"}`,
			"409 an object has the key document:a",
		},
		{"GET " + instances + "/detailed?per_page=1&page=2", "", pageOf(2, "folder:a")},
		{
			"GET " + instances + "/detailed?per_page=1&page=1",
			"",
			`200 {"data": [{"id": "$doc", ` +
				`"key": "a", "relationships": []}], "total_count": 2, "page_count": 1}`,
		},
		{"GET " + instances + "/document:a", "", `200 {"id": "$doc", "relationships": "-"}`},
		{"GET " + instances + "/$doc", "", `200 "document:a"`},
		{"GET " + instances + "/a", "", "404"},
		{"DELETE " + instances + "/document:a", "", "204"},
		{"GET " + instances + "/document:a", "", "404"},
		{"GET " + instances + "/folder:a", "", `200 "folder:a"`},
	})
}

// TestReplaceUser checks the PUT of a user, which creates a user that the environment does not
// have, with 201, and sets the fields of its body on one that it has, which keeps its ID, its
// scope and the fields that the body leaves out.
func TestReplaceUser(t *testing.T) {
	h := newEnvironment(t)
	const (
		scope = `"organization_id": "$org", "project_id": "$project", "environment_id": "$dev"`
		moved = `{"key": "alice", "email": "a@example.com", "id": "x", "environment_id": "y"}`
		kept  = `200 {"id": "$alice", "email": "a@example.com", "first_name": "Alice", ` +
			`"attributes": {"tier": "gold"}, ` + scope + `}`
	)
	h.run(steps{
		{
			"PUT $facts/users/alice as alice",
			`{"key": "alice", "first_name": "Alice", "attributes": {"tier": "gold"}}`,
			`201 {"first_name": "Alice", ` + scope + `}`,
		},
		{"PUT $facts/users/alice", moved, kept},
		{"PUT $facts/users/$alice", moved, kept},
		{"GET $facts/users/alice", "", kept},
		{"GET $facts/users", "", list("alice")},
	})
}

// TestReplaceUserRace checks two PUTs of a user that the environment does not have at once: the
// one that comes while the other creates the user gets 409 once the user exists, and changes
// nothing, and a PUT after them replaces the user.
func TestReplaceUserRace(t *testing.T) {
	h := newEnvironment(t)
	creating, release := make(chan struct{}), make(chan struct{})
	h.fake.beforeCreate = func() {
		close(creating)
		<-release
	}
	ended := make(chan struct{}, 2)
	put := func(name, want string) {
		h.run(steps{{"PUT $facts/users/alice", `{"key": "alice", "name": "` + name + `"}`, want}})
		ended <- struct{}{}
	}
	go put("First", `201 {"name": "First"}`)
	<-creating
	go put("Second", `409 {"error_code": "DUPLICATE_ENTITY"}`)
	self := collectionOf([]string{
		"", "v2", "facts", h.names["project"], h.names["dev"], "users", "alice",
	})
	for losers := 0; losers == 0; runtime.Gosched() {
		h.fake.mu.Lock()
		losers = h.fake.creates[self].losers
		h.fake.mu.Unlock()
	}
	close(release)
	<-ended
	<-ended
	h.run(steps{
		{"GET $facts/users/alice as alice", "", `200 {"name": "First"}`},
		{
			"PUT $facts/users/alice", `{"key": "alice", "name": "Third"}`,
			`200 {"id": "$alice", "name": "Third"}`,
		},
	})
}

// TestUserRoles checks the roles of a user in a tenant, which the fake keeps in the
// associated_tenants of the user: the assignment and the unassignment of one, by keys or IDs, and
// their errors, and that the assignment of a role that the user has already changes nothing and
// answers the same role assignment, while one after an unassignment answers a new one. A role on
// an instance and one without a tenant are requests that the fake does not implement.
func TestUserRoles(t *testing.T) {
	h := newEnvironment(t)
	const roles = "$facts/users/alice/roles"
	holds := func(roles string) string {
		return `200 {"associated_tenants": [{"tenant": "t1", "status": "active", "roles": ` +
			roles + `}]}`
	}
	h.run(steps{
		{"POST $facts/users as alice", `{"key": "alice"}`, "200"},
		{"POST $schema/roles as editor", `{"key": "editor"}`, "200"},
		{"POST $schema/roles as viewer", `{"key": "viewer"}`, "200"},
		{"POST $facts/tenants as t1", `{"key": "t1"}`, "200"},
		{"POST $facts/tenants", `{"key": "t2"}`, "200"},
		{
			"POST " + roles + " as assigned", `{"role": "editor", "tenant": "t1"}`,
			`200 {"user": "alice", "role": "editor", "tenant": "t1", "user_id": "$alice", ` +
				`"role_id": "$editor", "tenant_id": "$t1", "organization_id": "$org", ` +
				`"project_id": "$project", "environment_id": "$dev"}`,
		},
		{"POST " + roles + " as held", `{"role": "$viewer", "tenant": "$t1"}`, "200"},
		{"GET $facts/users/alice", "", holds(`["editor", "viewer"]`)},
		{"DELETE " + roles, `{"role": "editor", "tenant": "t1"}`, "204"},
		{"GET $facts/users/$alice", "", holds(`["viewer"]`)},
		{
			"DELETE " + roles, `{"role": "editor", "tenant": "t1"}`,
			"404 the user does not have the role editor in the tenant t1",
		},
		{
			"DELETE " + roles, `{"role": "viewer", "tenant": "t2"}`,
			"404 the user does not have the role viewer in the tenant t2",
		},
		{"DELETE " + roles, `{"role": "admin", "tenant": "t1"}`, "404 no role admin"},
		{"POST " + roles, `{"role": "viewer", "tenant": "t3"}`, "404 no tenant t3"},
		{"POST " + roles, `{"role": "viewer", "tenant": "t1"}`, `200 {"id": "$held"}`},
		{"POST " + roles, `{"role": "editor"}`, "501"},
		{"POST " + roles, instanceRole, "501"},
		{"DELETE " + roles, instanceRole, "501"},
		{"GET $facts/users/alice", "", holds(`["viewer"]`)},
		{"POST " + roles + " as again", `{"role": "editor", "tenant": "t1"}`, "200"},
	})
	if h.names["assigned"] == h.names["alice"] {
		t.Error("the assignment of a role has the ID of its user")
	}
	if h.names["assigned"] == h.names["again"] {
		t.Error("the assignment of a role after its unassignment has the ID of the one before it")
	}
}

// TestDetailedRoleAssignments checks that the detailed list of the role assignments gives each
// with its user, role, tenant and instance as the environment has them, the role of the resource
// for a role on an instance, and with an empty object for each that the environment does not have;
// and that both lists get 404 for a filter that names a resource or an instance that it does not
// have.
func TestDetailedRoleAssignments(t *testing.T) {
	h := newEnvironment(t)
	const (
		assignments = "$facts/role_assignments"
		of          = `"id": "*", "environment_id": "$dev", "user": {"id": "$alice", ` +
			`"key": "alice", "email": "a@example.com", "environment_id": "-"}, ` +
			`"tenant": {"id": "$t1", "key": "t1", "name": "T1", "environment_id": "-"}, `
	)
	h.run(steps{
		{
			"POST $schema/roles as editor",
			`{"key": "editor", "name": "Editor", "permissions": ["document:read"]}`, "200",
		},
		{"POST $schema/resources as document", `{"key": "document"}`, "200"},
		{
			"POST $schema/resources/document/roles as docEditor",
			`{"key": "editor", "name": "Document editor"}`, "200",
		},
		{"POST $facts/tenants as t1", `{"key": "t1", "name": "T1"}`, "200"},
		{"POST $facts/users as alice", `{"key": "alice", "email": "a@example.com"}`, "200"},
		{
			"POST $facts/resource_instances as d1",
			`{"resource": "document", "key": "d1", "tenant": "t1"}`, "200",
		},
		{"POST " + assignments, tenantRole, "200"},
		{"POST " + assignments, instanceRole, "200"},
		{"POST " + assignments, `{"user": "bob", "role": "viewer", "tenant": "t2"}`, "200"},
		{
			"GET " + assignments + "/detailed?user=alice&user=bob", "", `200 {"data": [{` + of +
				`"role": {"id": "$editor", "key": "editor", "name": "Editor", ` +
				`"permissions": ["document:read"], "environment_id": "-"}, ` +
				`"resource_instance": "-"}, {` + of +
				`"role": {"id": "$docEditor", "key": "editor", "name": "Document editor"}, ` +
				`"resource_instance": {"id": "$d1", "key": "d1", "resource": "document", ` +
				`"tenant": "-"}}, {"user": {"id": "-", "key": "-"}, "role": {"id": "-", ` +
				`"key": "-"}, "tenant": {"id": "-", "key": "-"}, "resource_instance": "-"}], ` +
				`"total_count": 3, "page_count": 3}`,
		},
		{"GET " + assignments + "?resource=$document", "", list(instanceRoleName)},
	})
	for _, path := range []string{assignments, assignments + "/detailed"} {
		h.run(steps{{"GET " + path + "?resource=folder", "", "404 no resource folder"}})
		for _, instance := range []string{"document:d9", "folder:d1", "$dev"} {
			h.run(steps{{
				"GET " + path + "?resource_instance=" + instance, "",
				"404 no resource instance " + instance,
			}})
		}
	}
}

// TestExactDeletes checks that the delete of a role assignment, of a relationship tuple and of a
// condition set rule, which its body names, removes that object alone, and that an item of a bulk
// delete removes the object that it would remove on its own: never the role on an instance for
// the role in its tenant or the other way round, and nothing for a body that leaves out a part of
// the identity. One that names no object gets 404, and 204 for a relationship tuple. A role
// assignment and a relationship tuple that the environment holds already are not created again.
func TestExactDeletes(t *testing.T) {
	h := newEnvironment(t)
	const (
		assignments = "$facts/role_assignments"
		missing     = "404 no object has the identity that the body names"
		created     = `200 = {"assignments_created": `
		removed     = `200 = {"assignments_removed": `
	)
	h.run(steps{
		{
			"POST " + assignments + " as held", tenantRole,
			`200 {"id": "*", "environment_id": "$dev"}`,
		},
		{"POST " + assignments, instanceRole, "200"},
		{"POST " + assignments, tenantRole, `200 {"id": "$held"}`},
		{"GET " + assignments, "", list(tenantRoleName, instanceRoleName)},
		{
			"DELETE " + assignments, `{"user": "alice", "role": "editor", "tenant": "t1", ` +
				`"resource_instance": null}`, "204",
		},
		{"GET " + assignments, "", list(instanceRoleName)},
		{"DELETE " + assignments, tenantRole, missing},
		{
			"DELETE " + assignments, `{"user": "alice", "role": "editor", "tenant": "t1", ` +
				`"resource_instance": "document:d2"}`, missing,
		},
		{
			"DELETE " + assignments, `{"user": "alice", "role": "editor", "tenant": "t2", ` +
				`"resource_instance": "document:d1"}`, missing,
		},
		{"POST " + assignments, tenantRole, "200"},
		{"DELETE " + assignments, instanceRole, "204"},
		{"GET " + assignments, "", list(tenantRoleName)},
		{"DELETE " + assignments, tenantRole, "204"},

		{"POST " + assignments + "/bulk", `[]`, created + `0}`},
		{"POST " + assignments + "/bulk", `[` + tenantRole + `]`, created + `1}`},
		{
			"POST " + assignments + "/bulk",
			`[` + tenantRole + `,` + instanceRole + `]`,
			created + `1}`,
		},
		{"GET " + assignments, "", list(tenantRoleName, instanceRoleName)},
		{
			"DELETE " + assignments + "/bulk",
			`[` + tenantRole + `, {"user": "carol", "role": "editor", "tenant": "t1"}]`,
			removed + `1}`,
		},
		{
			"GET " + assignments, "", `200 [{"id": "*", "environment_id": "$dev", ` +
				`"resource_instance": "document:d1"}]`,
		},
		{"DELETE " + assignments + "/bulk", `[` + instanceRole + `]`, removed + `1}`},
		{"GET " + assignments, "", list()},
	})

	const (
		tuples  = "$facts/relationship_tuples"
		partial = `{"subject": "folder:f1", "relation": "parent"}`
		d1      = `{"subject": "folder:f1", "relation": "parent", "object": "document:d1"}`
		d2      = `{"subject": "folder:f1", "relation": "parent", "object": "document:d2"}`
		d1Name  = "subject=folder:f1 relation=parent object=document:d1"
		d2Name  = "subject=folder:f1 relation=parent object=document:d2"
	)
	h.run(steps{
		{
			"POST " + tuples, `{"subject": "folder:f1", "relation": "parent", ` +
				`"object": "document:d1", "tenant": "t1"}`, "200",
		},
		{"DELETE " + tuples, partial, "204"},
		{"GET " + tuples, "", list("tenant=t1 " + d1Name)},
		{"DELETE " + tuples, d1, "204"},
		{"GET " + tuples, "", list()},
		{"DELETE " + tuples, d1, "204"},

		{"POST " + tuples + "/bulk", `{"operations": []}`, "200 = {}"},
		{"POST " + tuples, d1, "200"},
		{"POST " + tuples + "/bulk", `{"operations": [` + d1 + `, 1, ` + d2 + `]}`, "200 = {}"},
		{"DELETE " + tuples + "/bulk", `{"idents": [` + partial + `, "x"]}`, "200 = {}"},
		{"GET " + tuples, "", list(d1Name, d2Name)},
		{"DELETE " + tuples + "/bulk", `{"idents": [` + d1 + `]}`, "200 = {}"},
		{
			"GET " + tuples, "",
			`200 [{"id": "*", "environment_id": "$dev", "object": "document:d2"}]`,
		},
	})

	rule := func(userSet, flags string) string {
		return `{"user_set": "` + userSet + `", "permission": "doc:read", "resource_set": ` +
			`"public"` + flags + `}`
	}
	h.run(steps{
		{"POST $facts/set_rules", rule("adults", `, "is_role": false`), "200"},
		{"POST $facts/set_rules", rule("admin", `, "is_role": true`), "200"},
		{"POST $facts/set_rules", rule("docs", ""), "200"},
		{"DELETE $facts/set_rules", rule("admin", ""), missing},
		{"DELETE $facts/set_rules", rule("docs", `, "is_resource": true`), missing},
		{"DELETE $facts/set_rules", rule("adults", ""), "204"},
		{"DELETE $facts/set_rules", rule("admin", `, "is_role": true`), "204"},
		{
			"DELETE $facts/set_rules", rule("docs", `, "is_role": false, "is_resource": false`),
			"204",
		},
		{"GET $facts/set_rules", "", list()},
	})
}

// TestDeletedAssignments checks that the delete of a user, a tenant or a resource instance, one or
// in bulk, deletes the role assignments that name it, by its key or its ID, and no other, so that
// the new object with its key has none of them.
func TestDeletedAssignments(t *testing.T) {
	const (
		byKeys = `{"user": "alice", "role": "editor", "tenant": "t1", ` +
			`"resource_instance": "document:d1"}`
		byIDs = `{"user": "$users", "role": "editor", "tenant": "$tenants", ` +
			`"resource_instance": "$resource_instances"}`
		other = `{"user": "bob", "role": "editor", "tenant": "t2"}`
	)
	for _, deleted := range []struct{ collection, ident, body string }{
		{"users", "alice", `{"key": "alice"}`},
		{"tenants", "t1", `{"key": "t1"}`},
		{"resource_instances", "document:d1", `{"resource": "document", "key": "d1"}`},
	} {
		path := "$facts/" + deleted.collection
		for _, del := range []step{
			{"DELETE " + path + "/" + deleted.ident, "", "204"},
			{
				"DELETE $facts/bulk/" + deleted.collection,
				`{"idents": ["` + deleted.ident + `"]}`, "200",
			},
		} {
			h := newEnvironment(t)
			h.run(steps{
				{"POST $facts/users as users", `{"key": "alice"}`, "200"},
				{"POST $facts/tenants as tenants", `{"key": "t1"}`, "200"},
				{
					"POST $facts/resource_instances as resource_instances",
					`{"resource": "document", "key": "d1"}`, "200",
				},
				{
					"POST $facts/role_assignments/bulk",
					`[` + byKeys + `, ` + byIDs + `, ` + other + `]`,
					`200 {"assignments_created": 3}`,
				},
				del,
				{"POST " + path, deleted.body, "200"},
				{"GET $facts/role_assignments", "", list("user=bob role=editor tenant=t2")},
			})
		}
	}
}

// TestBulkFacts checks the bulk writes of the users, the tenants and the resource instances: a
// create writes nothing when one of its keys is taken; a replace keeps the ID and the scope of an
// object, and of a user the fields that it leaves out, which an instance loses; and a delete
// finds an object by its key or its ID, an instance by <resource>:<key> alone, and skips one that
// the environment does not have, but for a tenant, which gets 404.
func TestBulkFacts(t *testing.T) {
	h := newEnvironment(t)
	const (
		bulk  = "$facts/bulk"
		scope = `"organization_id": "$org", "project_id": "$project", "environment_id": "$dev"`
		d1    = "$facts/resource_instances/document:d1"
	)
	h.run(steps{
		{"POST " + bulk + "/tenants", `{"operations": [{"key": "t1"}, {"key": "t2"}]}`, "200 = {}"},
		{"GET $facts/tenants", "", list("t1", "t2")},
		{
			"POST " + bulk + "/users",
			`{"operations": [{"key": "alice", "email": "alice@example.com"}, {"key": "bob"}]}`,
			"200 = {}",
		},
		{
			"POST " + bulk + "/users",
			`{"operations": [{"key": "carol"}, {"key": "alice"}, {"key": "dave"}]}`,
			"409 an object has the key alice",
		},
		{"GET $facts/users", "", list("alice", "bob")},
		{"GET $facts/users/alice as alice", "", `200 {` + scope + `}`},
		{"GET $facts/users/bob as bob", "", "200"},
		{
			"PUT " + bulk + "/users",
			`{"operations": [{"key": "alice", "first_name": "Alice", "id": "x"}, {"key": "erin"}]}`,
			"200 = {}",
		},
		{
			"GET $facts/users/alice", "", `200 {"id": "$alice", "first_name": "Alice", ` +
				`"email": "alice@example.com", ` + scope + `}`,
		},
		{
			"PUT " + bulk + "/resource_instances", `{"operations": [{"key": "d1", ` +
				`"tenant": "t1", "resource": "document", "attributes": {"tier": "gold"}}]}`,
			"200 = {}",
		},
		{"GET " + d1 + " as d1", "", `200 {"attributes": {"tier": "gold"}, ` + scope + `}`},
		{
			"PUT " + bulk + "/resource_instances",
			`{"operations": [{"key": "d1", "tenant": "t2", "resource": "document"}]}`, "200 = {}",
		},
		{"GET " + d1, "", `200 {"id": "$d1", "tenant": "t2", "attributes": "-", ` + scope + `}`},
		{"DELETE " + bulk + "/resource_instances", `{"idents": ["$d1"]}`, "422"},
		{
			"DELETE " + bulk + "/resource_instances",
			`{"idents": ["document:d1", "document:none"]}`, "200 = {}",
		},
		{"GET " + d1, "", "404"},
		{
			"DELETE " + bulk + "/users", `{"idents": ["alice", "$bob", "nobody"]}`, "200 = {}",
		},
		{"GET $facts/users", "", list("erin")},
		{"DELETE " + bulk + "/tenants", `{"idents": ["t1", "none"]}`, "404 no tenant none"},
		{"GET $facts/tenants", "", list("t1", "t2")},
		{"DELETE " + bulk + "/tenants", `{"idents": ["t1", "t2"]}`, "200 = {}"},
		{"GET $facts/tenants", "", list()},
	})
}

// TestRolePermissions checks the grants and the removals of the permissions of a role, which skip
// one that the role has or does not have, and change that role alone. The permission of a role of
// a resource is the bare key of an action: a grant of one as <resource>:<action> gets 404, and its
// removal removes nothing.
func TestRolePermissions(t *testing.T) {
	h := newEnvironment(t)
	const (
		role    = "$schema/roles/editor"
		docRole = "$schema/resources/doc/roles/editor"
	)
	h.run(steps{
		{"POST $schema/resources", `{"key": "doc"}`, "200"},
		{"POST $schema/resources", `{"key": "folder"}`, "200"},
		{"POST $schema/roles as editor", `{"key": "editor"}`, "200"},
		{"POST $schema/resources/doc/roles", `{"key": "editor", "permissions": ["read"]}`, "200"},
		{
			"POST $schema/resources/folder/roles",
			`{"key": "editor", "permissions": ["read"]}`,
			"200",
		},

		{
			"POST " + role + "/permissions", `{"permissions": ["doc:read", "doc:write"]}`,
			`200 {"id": "$editor", "permissions": ["doc:read", "doc:write"]}`,
		},
		{
			"POST " + role + "/permissions", `{"permissions": ["doc:read", "doc:share"]}`,
			`200 {"permissions": ["doc:read", "doc:write", "doc:share"]}`,
		},
		{
			"DELETE " + role + "/permissions", `{"permissions": ["doc:write", "doc:none"]}`,
			`200 {"permissions": ["doc:read", "doc:share"]}`,
		},
		{
			"DELETE " + role + "/permissions", `{"permissions": ["doc:read", "doc:share"]}`,
			`200 {"permissions": []}`,
		},

		{
			"POST " + docRole + "/permissions", `{"permissions": ["share", "doc:read"]}`,
			"404 the resource has no action doc:read",
		},
		{
			"POST " + docRole + "/permissions", `{"permissions": ["read", "write"]}`,
			`200 {"permissions": ["read", "write"]}`,
		},
		{
			"DELETE " + docRole + "/permissions", `{"permissions": ["doc:write", "none", "read"]}`,
			`200 {"permissions": ["write"]}`,
		},
		{"GET $schema/resources/folder/roles/editor", "", `200 {"permissions": ["read"]}`},
		{"GET " + role, "", `200 {"permissions": []}`},

		{"POST $schema/roles/none/permissions", `{"permissions": ["doc:read"]}`, "404"},
		{"POST $schema/resources/doc/roles/none/permissions", `{"permissions": ["read"]}`, "404"},
		{
			"DELETE $schema/resources/none/roles/editor/permissions",
			`{"permissions": ["read"]}`, "404",
		},
	})
}

// TestRelatives checks the ancestors and the descendants of a role of the environment, of a role
// of a resource and of a condition set: those that it leads to, or that lead to it, directly or
// through others, each once, in the order in which the fake finds them, also in a cycle, and never
// itself or one of another resource. The lists of the sets read no page, but for its size.
func TestRelatives(t *testing.T) {
	h := newEnvironment(t)
	docRoles := "$schema/resources/doc/roles"
	h.run(steps{
		{"POST $schema/resources", `{"key": "doc"}`, "200"},
		{"POST $schema/resources", `{"key": "folder"}`, "200"},
	})
	for _, roles := range []struct{ path, top string }{
		{"$schema/roles", "admin"}, {docRoles, "owner"}, {"$schema/resources/folder/roles", "boss"},
	} {
		h.run(steps{
			{"POST " + roles.path + " as " + roles.top, `{"key": "viewer"}`, "200"},
			{"POST " + roles.path, `{"key": "editor", "extends": ["viewer"]}`, "200"},
			{
				"POST " + roles.path,
				`{"key": "` + roles.top + `", "extends": ["editor", "viewer"]}`, "200",
			},
		})
	}
	const sets = "$schema/condition_sets"
	h.run(steps{
		{"POST $schema/roles", `{"key": "x", "extends": ["y"]}`, "200"},
		{"POST $schema/roles", `{"key": "y", "extends": ["x"]}`, "200"},
		{"GET $schema/roles/admin/ancestors", "", `200 {"roles": ["viewer", "editor"]}`},
		{"GET $schema/roles/viewer/ancestors", "", `200 = {"roles": []}`},
		{"GET $schema/roles/$admin/descendants", "", `200 {"roles": ["editor", "admin"]}`},
		{"GET $schema/roles/x/ancestors", "", `200 {"roles": ["y"]}`},
		{"GET $schema/roles/x/descendants", "", `200 {"roles": ["y"]}`},
		{"GET $schema/roles/none/descendants", "", "404"},
		{"GET " + docRoles + "/owner/ancestors", "", `200 {"roles": ["viewer", "editor"]}`},
		{"GET " + docRoles + "/editor/ancestors", "", `200 {"roles": ["viewer"]}`},
		{"GET " + docRoles + "/$owner/descendants", "", `200 {"roles": ["editor", "owner"]}`},
		{"GET " + docRoles + "/owner/descendants", "", `200 = {"roles": []}`},
		{"GET " + docRoles + "/none/ancestors", "", "404"},
		{"GET $schema/resources/none/roles/viewer/ancestors", "", "404"},

		{"POST " + sets + " as root", `{"key": "root", "conditions": {}}`, "200"},
		{
			"POST " + sets + " as mid", `{"key": "mid", "conditions": {}, "parent_id": "$root"}`,
			"200",
		},
		{
			"POST " + sets + " as leaf", `{"key": "leaf", "conditions": {}, "parent_id": "$mid"}`,
			"200",
		},
		{"POST " + sets, `{"key": "twin", "conditions": {}, "parent_id": "$root"}`, "200"},
		{"POST " + sets, `{"key": "other", "conditions": {}}`, "200"},
		{"GET " + sets + "/leaf/ancestors", "", list("mid", "root")},
		{"GET " + sets + "/$leaf/ancestors?page=50&per_page=1", "", list("mid")},
		{"GET " + sets + "/root/ancestors", "", list()},
		{"GET " + sets + "/root/descendants", "", list("mid", "twin", "leaf")},
		{"GET " + sets + "/root/descendants?page=2", "", list("mid", "twin", "leaf")},
		{"GET " + sets + "/leaf/descendants", "", list()},
		{"PATCH " + sets + "/root", `{"parent_id": "$leaf"}`, "200"},
		{"GET " + sets + "/leaf/ancestors", "", list("mid", "root")},
		{"GET " + sets + "/root/descendants", "", list("mid", "twin", "leaf")},
		{"GET " + sets + "/none/ancestors", "", "404"},
		{"POST " + sets, `{"key": "adults"}`, "400 the condition set has no conditions"},
	})
}

// TestSetRules checks that the create of a condition set rule answers an array of it, and that
// one of a rule that the environment has already is a request that the fake does not implement.
func TestSetRules(t *testing.T) {
	h := newEnvironment(t)
	const rule = `{"user_set": "adults", "permission": "doc:read", "resource_set": "public"}`
	h.run(steps{
		{
			"POST $facts/set_rules",
			rule,
			`200 [{"user_set": "adults", "permission": "doc:read", ` +
				`"resource_set": "public", "id": "*", "organization_id": "$org", ` +
				`"project_id": "$project", "environment_id": "$dev"}]`,
		},
		{
			"POST $facts/set_rules",
			`{"user_set": "adults", "permission": "doc:read", "resource_set": "private"}`, "200",
		},
		{"POST $facts/set_rules", rule, "501"},
	})
}

// TestBulkRoles checks the bulk replace of roles, which creates a role that the environment does
// not have and replaces the whole definition of one that it has, but for its ID and its scope; and
// which ends with the error of a create.
func TestBulkRoles(t *testing.T) {
	h := newEnvironment(t)
	const scope = `"organization_id": "$org", "project_id": "$project", "environment_id": "$dev"`
	h.run(steps{
		{
			"POST $schema/roles as viewer",
			`{"key": "viewer", "name": "Viewer", "permissions": ["doc:read"]}`, "200",
		},
		{
			"PUT $schema/bulk/roles",
			`{"operations": [{"key": "viewer", "name": "Reader"}, {"key": "editor"}]}`,
			`200 = {"created": ["editor"], "updated": ["viewer"]}`,
		},
		{
			"GET $schema/roles/viewer", "",
			`200 {"id": "$viewer", "name": "Reader", "permissions": "-", ` + scope + `}`,
		},
		{"GET $schema/roles/editor", "", `200 {"id": "*", ` + scope + `}`},
		{
			"PUT $schema/bulk/roles", `{"operations": [{"key": "$viewer"}]}`,
			"409 an object has the key $viewer",
		},
	})
}

// TestActionGroupKeys checks that the fake refuses an action group with the key of an action of
// its resource, whether the resource was created with the action or got it later, with 409 and no
// body, as the API does.
func TestActionGroupKeys(t *testing.T) {
	h := newEnvironment(t)
	h.run(steps{
		{"POST $schema/resources as doc", `{"key": "doc", "actions": {"edit": {}}}`, "200"},
		{"POST $schema/resources", `{"key": "folder", "actions": {"open": {}}}`, "200"},
		{"POST $schema/resources/doc/actions", `{"key": "share"}`, "200"},
		{"POST $schema/resources/doc/action_groups", `{"key": "edit"}`, "409 = null"},
		{"POST $schema/resources/$doc/action_groups", `{"key": "edit"}`, "409 = null"},
		{"POST $schema/resources/doc/action_groups", `{"key": "share"}`, "409 = null"},
		{"POST $schema/resources/doc/action_groups", `{"key": "editing"}`, "200"},
		{"POST $schema/resources/doc/action_groups", `{"key": "open"}`, "200"},
	})
}

// TestImplicitGrants checks the implicit grants of a role of a resource, which the role holds in
// its granted_to: the create of one by keys or IDs, which answers it with the IDs and, as the API
// does, without the conditions that its body sends; the conditions of all of them; and the delete
// of one, which must name it as its create did.
func TestImplicitGrants(t *testing.T) {
	h := newEnvironment(t)
	const (
		viewer = "$schema/resources/doc/roles/viewer"
		grants = viewer + "/implicit_grants"
		byKey  = `"role": "owner", "on_resource": "folder", "linked_by_relation": "parent"`
		byID   = `"role": "$owner", "on_resource": "$folder", "linked_by_relation": "$parent"`
		ids    = `, "role_id": "$owner", "resource_id": "$folder", "relation_id": "$parent"`
		none   = "404 the role has no such rule"
	)
	h.run(steps{
		{"POST $schema/resources as folder", `{"key": "folder"}`, "200"},
		{"POST $schema/resources", `{"key": "doc"}`, "200"},
		{
			"POST $schema/resources/doc/relations as parent",
			`{"key": "parent", "subject_resource": "folder"}`, "200",
		},
		{"POST $schema/resources/folder/roles as owner", `{"key": "owner"}`, "200"},
		{"POST $schema/resources/doc/roles", `{"key": "viewer"}`, "200"},

		{"POST " + grants, `{` + byKey + `}`, `200 = {` + byKey + ids + `}`},
		{
			"POST " + grants, `{` + byID + `, "when": {"no_direct_roles_on_object": true}}`,
			`200 = {` + byID + ids + `, "when": {"no_direct_roles_on_object": false}}`,
		},
		{
			"GET " + viewer, "", `200 {"granted_to": {"when": "-", "users_with_role": [{` + byKey +
				ids + `, "when": "-"}, {` + byID + ids +
				`, "when": {"no_direct_roles_on_object": false}}]}}`,
		},
		{
			"POST " + grants,
			`{"role": "owner", "on_resource": "none", "linked_by_relation": "parent"}`,
			"404 no resource none",
		},
		{
			"POST " + grants,
			`{"role": "viewer", "on_resource": "folder", "linked_by_relation": "parent"}`,
			"404 no role viewer",
		},
		{
			"POST " + grants,
			`{"role": "owner", "on_resource": "folder", "linked_by_relation": "none"}`,
			"404 no relation none",
		},
		{"POST $schema/resources/doc/roles/none/implicit_grants", `{` + byKey + `}`, "404"},

		{
			"PUT " + grants + "/conditions", `{"no_direct_roles_on_object": true}`,
			`200 = {"no_direct_roles_on_object": true}`,
		},
		{"PUT " + grants + "/conditions", `{}`, "200 = {}"},
		{
			"DELETE " + grants,
			`{"role": "viewer", "on_resource": "folder", "linked_by_relation": "parent"}`, none,
		},
		{
			"DELETE " + grants,
			`{"role": "owner", "on_resource": "doc", "linked_by_relation": "parent"}`, none,
		},
		{
			"DELETE " + grants,
			`{"role": "owner", "on_resource": "folder", "linked_by_relation": "child"}`, none,
		},
		{"DELETE " + grants, `{` + byKey + `}`, "204"},
		{
			"GET " + viewer,
			"",
			`200 {"granted_to": {"when": {"no_direct_roles_on_object": "-"}, ` +
				`"users_with_role": [{` + byID + `}]}}`,
		},
		{"DELETE " + grants, `{` + byKey + `}`, none},
		{"DELETE " + grants, `{` + byID + `}`, "204"},
	})
}
