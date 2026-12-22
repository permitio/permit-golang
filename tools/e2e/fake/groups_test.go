package fake

import (
	"testing"
)

// TestGroups checks the groups of an environment and their users, each by its key or its ID: the
// create and the assignments answer a group without its ID, and the get and the lists with it and
// without its users; the list of the users holds those that the environment still has; and a user
// that the group does not hold is removed with 204, as the API accepts it.
func TestGroups(t *testing.T) {
	h := newEnvironment(t)
	h.names["groups"] = "/v2/schema/proj/dev/groups"
	const inT1 = `{"tenant": "t1"}`
	h.run(steps{
		{"POST $facts/users as alice", `{"key": "alice"}`, "200"},
		{"POST $facts/users as bob", `{"key": "bob"}`, "200"},
		{
			"POST $groups", `{"group_instance_key": "g1", "group_tenant": "t1"}`,
			`200 = {"group_instance_key": "g1", "group_tenant": "t1", ` +
				`"group_resource_type_key": "group", "users": [], "assigned_roles": []}`,
		},
		{
			"POST $groups", `{"group_instance_key": "g1", "group_tenant": "t2"}`,
			"409 a group has the instance key g1",
		},
		{
			"POST $groups", `{"group_instance_key": "g2", "group_tenant": "t2", ` +
				`"group_resource_type_key": "team"}`, "200",
		},
		{"GET $groups/direct/g1 as g1", "", "200"},
		{"GET $groups/direct/g2 as g2", "", "200"},
	})
	const (
		g1 = `{"id": "$g1", "group_instance_key": "g1", "group_tenant": "t1", ` +
			`"group_resource_type_key": "group"}`
		g2 = `{"id": "$g2", "group_instance_key": "g2", "group_tenant": "t2", ` +
			`"group_resource_type_key": "team"}`
		ofGroup = `, "page_count": 1}`
	)
	h.run(steps{
		{"GET $groups/direct/g1", "", "200 = " + g1},
		{"GET $groups/direct/$g1", "", "200 = " + g1},
		{"GET $groups/direct/g3", "", "404 no group g3"},
		{
			"GET $groups/direct", "",
			`200 = {"data": [` + g1 + `, ` + g2 + `], "total_count": 2, "page_count": 2}`,
		},
		{
			"GET $groups/direct?tenant=t2&per_page=1", "",
			`200 = {"data": [` + g2 + `], "total_count": 1` + ofGroup,
		},
		{
			"GET $groups/direct?per_page=1&page=2", "",
			`200 = {"data": [` + g2 + `], "total_count": 2` + ofGroup,
		},

		{"PUT $groups/g1/users/alice", inT1, `200 {"users": ["$alice"]}`},
		{"PUT $groups/$g1/users/$bob", inT1, `200 {"users": ["$alice", "$bob"]}`},
		{
			"GET $groups/g1/users?per_page=1&page=2", "",
			`200 = {"data": [{"id": "$bob", "key": "bob"}], "total_count": 2` + ofGroup,
		},
		{"PUT $groups/g1/users/alice", inT1, `200 {"users": ["$alice", "$bob"]}`},
		{"PUT $groups/g1/users/carol", inT1, "404 no user carol"},
		{"PUT $groups/g3/users/bob", inT1, "404 no group g3"},
		{"DELETE $groups/g1/users/carol", inT1, "404 no user carol"},
		{"DELETE $groups/g1/users/alice", inT1, "204"},
		{"DELETE $groups/g1/users/alice", inT1, "204"},
		{"GET $groups/g1/users", "", page("bob")},
		{"DELETE $facts/users/bob", "", "204"},
		{"GET $groups/g1/users", "", page()},

		{"DELETE $groups/g1", "", "204"},
		{"GET $groups/direct", "", `200 {"data": [{"id": "$g2"}]}`},
		{"DELETE $groups/g1", "", "404"},
		{"GET $groups/g1/users", "", "404"},
	})
}

// TestGroupRoles checks the roles of a group: each is one of a resource on an instance of it in a
// tenant, which the body names by their keys or IDs, and that the environment must have. The same
// role with another tenant in the body is the same one.
func TestGroupRoles(t *testing.T) {
	h := newEnvironment(t)
	h.names["roles"] = "/v2/schema/proj/dev/groups/g1/roles"
	body := func(role, resource, instance, tenant string) string {
		return `{"role": "` + role + `", "resource": "` + resource + `", "resource_instance": "` +
			instance + `", "tenant": "` + tenant + `"}`
	}
	editor := body("editor", "document", "doc-1", "t1")
	byIDs := body("editor", "$doc", "document:doc-1", "$t2")
	const of = " of the resource document"
	h.run(steps{
		{"POST $schema/resources as doc", `{"key": "document"}`, "200"},
		{"POST $schema/resources", `{"key": "photo"}`, "200"},
		{"POST $schema/resources/document/roles", `{"key": "editor"}`, "200"},
		{"POST $facts/tenants", `{"key": "t1"}`, "200"},
		{"POST $facts/tenants as t2", `{"key": "t2"}`, "200"},
		{"POST $facts/resource_instances as d1", `{"resource": "document", "key": "doc-1"}`, "200"},
		{"POST $facts/resource_instances as p1", `{"resource": "photo", "key": "p1"}`, "200"},
		{"POST $schema/groups", `{"group_instance_key": "g1", "group_tenant": "t1"}`, "200"},

		{"POST $roles", editor, `200 {"group_instance_key": "g1", "assigned_roles": ["editor"]}`},
		{
			"GET $roles", "", `200 = {"data": [{"key": "editor", "resource": {"id": "$doc", ` +
				`"key": "document"}, "resource_instance": {"id": "$d1", "key": "doc-1"}}], ` +
				`"total_count": 1, "page_count": 1}`,
		},
		{"POST $roles", byIDs, `200 {"assigned_roles": ["editor"]}`},
		{"POST $roles", body("viewer", "document", "doc-1", "t1"), "404 no role viewer" + of},
		{"POST $roles", body("editor", "folder", "doc-1", "t1"), "404 no resource folder"},
		{
			"POST $roles", body("editor", "document", "doc-2", "t1"),
			"404 no resource instance doc-2" + of,
		},
		{
			"POST $roles", body("editor", "document", "$p1", "t1"),
			"404 no resource instance $p1" + of,
		},
		{"POST $roles", body("editor", "document", "doc-1", "t3"), "404 no tenant t3"},
		{"DELETE $roles", byIDs, "204"},
		{"DELETE $roles", editor, "404 the group g1 does not hold the role editor"},
		{"GET $roles", "", page()},
	})
}

// TestGroupNesting checks the groups assigned to a group, which are its children and have it as a
// parent. A body names a group by its key or its ID and not as <resource>:<key>, as the API reads
// it, and a group that is no child is removed with 204, as the API accepts it.
func TestGroupNesting(t *testing.T) {
	h := newEnvironment(t)
	h.names["groups"] = "/v2/schema/proj/dev/groups"
	h.run(steps{
		{"POST $groups", `{"group_instance_key": "g1", "group_tenant": "t1"}`, "200"},
		{"POST $groups", `{"group_instance_key": "g2", "group_tenant": "t1"}`, "200"},
		{"GET $groups/direct/g1 as g1", "", "200"},
		{"GET $groups/direct/g2 as g2", "", "200"},

		{
			"PUT $groups/g1/assign_group", `{"group_instance_key": "group:g2"}`,
			"404 no group group:g2",
		},
		{
			"PUT $groups/g1/assign_group", `{"group_instance_key": "g2"}`,
			`200 {"group_instance_key": "g1"}`,
		},
		{
			"GET $groups/g1/children", "", `200 = {"data": [{"id": "$g2", "group_tenant": "t1", ` +
				`"group_instance_key": "g2", "group_resource_type_key": "group"}], ` +
				`"total_count": 1, "page_count": 1}`,
		},
		{
			"GET $groups/g2/parents", "", `200 = {"data": [{"id": "$g1", "group_tenant": "t1", ` +
				`"group_instance_key": "g1", "group_resource_type_key": "group"}], ` +
				`"total_count": 1, "page_count": 1}`,
		},
		{"GET $groups/g2/children", "", page()},
		{"PUT $groups/g1/assign_group", `{"group_instance_key": "$g2"}`, "501"},
		{"PUT $groups/g1/assign_group", `{"group_instance_key": "g1"}`, "501"},

		{"DELETE $groups/g1/assign_group", `{"group_instance_key": "$g2"}`, "204"},
		{"DELETE $groups/g1/assign_group", `{"group_instance_key": "g2"}`, "204"},
		{"DELETE $groups/g1/assign_group", `{"group_instance_key": "g3"}`, "404 no group g3"},
		{"GET $groups/g1/children", "", page()},
		{"GET $groups/g2/parents", "", page()},
	})
}
