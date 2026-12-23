package fake

import (
	"strings"
	"testing"
)

// TestListFilters checks each filter of each list that the fake applies, as listFilters says, with
// values that keep some of the objects, and with those that a wider reading of the filter would
// keep, or a narrower one drop: a filter that kept too much would let the SDK send a wrong one.
func TestListFilters(t *testing.T) {
	h := newEnvironment(t)
	const owner = `{"role": "owner", "tenant": "t1", "resource_instance": "document:d1"}`
	h.run(steps{
		{"POST $schema/roles", `{"key": "editor", "attributes": {"kind": "parent"}}`, "200"},
		{"POST $schema/roles", `{"key": "viewer", "attributes": {"kind": "child"}}`, "200"},
		{"POST $schema/roles", `{"key": "owner"}`, "200"},
		{"POST $schema/resources", `{"key": "document", "name": "Paper"}`, "200"},
		{"POST $schema/resources", `{"key": "folder", "name": "Documents"}`, "200"},
		{
			"POST $schema/resources/document/actions",
			`{"key": "read", "attributes": {"risk": "low"}}`, "200",
		},
		{
			"POST $schema/resources/document/actions",
			`{"key": "wipe", "attributes": {"risk": "high"}}`, "200",
		},
		{
			"POST $schema/condition_sets",
			`{"key": "adults", "name": "Adults", "type": "userset", "conditions": {}}`, "200",
		},
		{
			"POST $schema/condition_sets",
			`{"key": "docs", "name": "Public", "type": "resourceset", "conditions": {}}`, "200",
		},
		{
			"POST $facts/tenants",
			`{"key": "t1", "attributes": {"tier": "gold", "seats": 10, "on": true}}`, "200",
		},
		{
			"POST $facts/tenants",
			`{"key": "t2", "attributes": {"tier": "gold", "seats": 2, "rate": 1e-7, "zero": -0}}`,
			"200",
		},
		{
			"POST $facts/tenants",
			`{"key": "t3", "attributes": {"tier": {"value": "gold"}, "seats": [10]}}`, "200",
		},
		{"POST $facts/tenants", `{"key": "t4"}`, "200"},
		{
			"POST $facts/users", `{"key": "alice", "email": "alice@example.com", ` +
				`"role_assignments": [{"role": "editor", "tenant": "t1"}]}`, "200",
		},
		{
			"POST $facts/users",
			`{"key": "bob", "email": "bob@example.org", "first_name": "Roberta"}`, "200",
		},
		{
			"POST $facts/users", `{"key": "carol", "email": "carol@example.com", ` +
				`"role_assignments": [` + owner + `]}`, "200",
		},
		{"POST $facts/users", `{"key": "dave"}`, "200"},
		{"POST $facts/users", `{"key": "erin"}`, "200"},
		{"POST $facts/users/erin/roles", `{"role": "viewer", "tenant": "t2"}`, "200"},
		{
			"POST $facts/role_assignments",
			`{"user": "dave", "role": "viewer", "tenant": "t1"}`, "200",
		},
		{
			"POST $facts/role_assignments", `{"user": "dave", "role": "owner", "tenant": "t1", ` +
				`"resource_instance": "document:d1"}`, "200",
		},
		{
			"POST $facts/role_assignments",
			`{"user": "nobody", "role": "editor", "tenant": "t2"}`, "200",
		},
		{
			"POST $facts/role_assignments",
			`{"user": "gina", "role": "editor", "tenant": "t1"}`, "200",
		},
		{
			"POST $facts/tenants/t1/users", `{"key": "frank", "email": "frank@example.com", ` +
				`"role_assignments": [{"role": "viewer", "tenant": "t1"}, ` + owner + `]}`, "200",
		},
		{
			"POST $facts/tenants/t1/users", `{"key": "gina", "email": "gina@example.org", ` +
				`"role_assignments": [{"role": "viewer", "tenant": "t2"}]}`, "200",
		},
		{
			"POST $facts/tenants/t1/users", `{"key": "hank", "associated_tenants": ` +
				`[{"tenant": "t1", "roles": ["viewer"]}, {"tenant": "t2", "roles": ["owner"]}]}`,
			"200",
		},
		{
			"POST $facts/resource_instances",
			`{"resource": "document", "key": "d1", "tenant": "t1"}`, "200",
		},
		{
			"POST $facts/resource_instances",
			`{"resource": "document", "key": "d2", "tenant": "t2"}`, "200",
		},
		{
			"POST $facts/resource_instances",
			`{"resource": "folder", "key": "d1x", "tenant": "t1"}`, "200",
		},
		{
			"POST $facts/relationship_tuples", `{"subject": "folder:d1x", "relation": "parent", ` +
				`"object": "document:d1", "tenant": "t1"}`, "200",
		},
		{
			"POST $facts/relationship_tuples", `{"subject": "folder:d1x", "relation": "parent", ` +
				`"object": "document:d2", "tenant": "t1"}`, "200",
		},
		{
			"POST $facts/relationship_tuples",
			`{"subject": "team:a", "relation": "member", "object": "folder:d1x", "tenant": "t2"}`,
			"200",
		},
		{
			"POST $facts/set_rules",
			`{"user_set": "adults", "permission": "doc:read", "resource_set": "docs"}`, "200",
		},
		{
			"POST $facts/set_rules",
			`{"user_set": "adults", "permission": "doc:wipe", "resource_set": "docs"}`, "200",
		},
		{
			"POST $facts/set_rules",
			`{"user_set": "seniors", "permission": "doc:read", "resource_set": "own"}`, "200",
		},
		{
			"POST $facts/user_invites",
			`{"key": "i1", "email": "i1@example.com", "role_id": "r1", "tenant_id": "t1"}`, "200",
		},
		{
			"POST $facts/user_invites",
			`{"key": "i2", "email": "i2@example.com", "role_id": "r2", "tenant_id": "t2"}`, "200",
		},
		{
			"POST /v2/api-key as envKey", `{"object_type": "env", "project_id": "$project"}`,
			"200",
		},
		{
			"POST /v2/api-key as projectKey",
			`{"object_type": "project", "project_id": "$project"}`, "200",
		},
		{"POST /v2/api-key as orgKey", `{"object_type": "org"}`, "200"},
	})
	// The test puts the audit logs in the fake's store, with the fields that the filters read.
	logs := collectionOf([]string{
		"", "v2", "pdps", h.names["project"], h.names["dev"], "audit_logs",
	})
	h.fake.mu.Lock()
	h.fake.store[logs] = []object{
		{
			"key": "l1", "pdp_config_id": "p1", "user_key": "alice",
			"user_email": "alice@example.com", "decision": true, "resource_type": "document",
			"tenant": "t1", "action": "read", "timestamp": "2026-01-01T00:00:00Z",
		},
		{
			"key": "l2", "pdp_config_id": "p2", "user_key": "bob", "user_name": "Bob",
			"decision": false, "resource_type": "folder", "tenant": "t2", "action": "wipe",
			"timestamp": "2026-01-01T00:01:40Z",
		},
		{
			"key": "l3", "user_name": "Carol", "decision": true, "resource_type": "document",
			"tenant": "t2", "action": "read", "timestamp": "2026-01-01T00:03:20Z",
		},
	}
	h.fake.mu.Unlock()
	h.names["logs"] = "/v2/pdps/proj/dev/audit_logs"
	const (
		d1     = "tenant=t1 subject=folder:d1x relation=parent object=document:d1"
		d2     = "tenant=t1 subject=folder:d1x relation=parent object=document:d2"
		member = "tenant=t2 subject=team:a relation=member object=folder:d1x"

		daveViewer   = "user=dave role=viewer tenant=t1"
		daveOwner    = "user=dave role=owner tenant=t1 resource_instance=document:d1"
		nobodyEditor = "user=nobody role=editor tenant=t2"
		ginaEditor   = "user=gina role=editor tenant=t1"

		read    = "user_set=adults permission=doc:read resource_set=docs"
		wipe    = "user_set=adults permission=doc:wipe resource_set=docs"
		seniors = "user_set=seniors permission=doc:read resource_set=own"

		envKey, projectLevelKey = "with the ID $envKey", "with the ID $projectKey"
	)
	allLogs := list("l1", "l2", "l3")
	for _, tc := range []struct{ path, want string }{
		{"/v2/projects", list("proj")},
		{"/v2/api-key", list(envKey, projectLevelKey, "with the ID $orgKey")},
		{"/v2/api-key?object_type=env", list(envKey)},
		{"/v2/api-key?proj_id=$project", list(envKey, projectLevelKey)},
		{"/v2/api-key?object_type=project&proj_id=$project", list(projectLevelKey)},

		{"$facts/users?search=example.com", list("alice", "carol")},
		{"$facts/users?search=Example", list()},
		{"$facts/users?search=ave", list("dave")},
		{"$facts/users?search=Robert", list("bob")},
		{"$facts/users?role=editor", list("alice")},
		{"$facts/users?role=viewer", list("dave", "erin")},
		{"$facts/users?role=owner", list()},
		{"$facts/users?role=viewer&search=example.com", list()},
		{"$facts/tenants/t1/users?search=example.com", list("frank")},
		{"$facts/tenants/t1/users?role=viewer", list("frank", "hank")},
		{"$facts/tenants/t1/users?role=editor", list("gina")},
		{"$facts/tenants/t1/users?role=owner", list()},

		{"$schema/resources?search=document", list("document")},
		{"$schema/resources?search=Doc", list("folder")},
		{"$schema/condition_sets?type=resourceset", list("docs")},
		{"$schema/condition_sets?search=Adu", list("adults")},
		{"$schema/condition_sets?type=userset&search=docs", list()},

		{"$facts/resource_instances?tenant=t1", list("document:d1", "folder:d1x")},
		{"$facts/resource_instances?resource=document", list("document:d1", "document:d2")},
		{"$facts/resource_instances?resource=album", list()},
		{"$facts/resource_instances?search=d1", list("document:d1", "folder:d1x")},
		{"$facts/resource_instances?search=d2&search=x", list("document:d2", "folder:d1x")},
		{"$facts/resource_instances/detailed?tenant=t2&resource=document", page("document:d2")},
		{"$facts/resource_instances/detailed?search=d2&tenant=t1", page()},

		{"$facts/relationship_tuples?subject=folder:d1x", list(d1, d2)},
		{"$facts/relationship_tuples?subject=folder:d1x&page=2&per_page=1", list(d2)},
		{"$facts/relationship_tuples?relation=member", list(member)},
		{"$facts/relationship_tuples?object=document:d1&tenant=t1", list(d1)},
		{"$facts/relationship_tuples?tenant=t2", list(member)},
		{"$facts/relationship_tuples?subject_type=folder", list(d1, d2)},
		{"$facts/relationship_tuples?subject_type=team&object_type=document", list()},
		{"$facts/relationship_tuples/detailed?object_type=folder", page(member)},
		{"$facts/relationship_tuples/detailed?subject=folder:d1x&page=2&per_page=1", pageOf(2, d2)},

		{
			"$facts/role_assignments?user=gina&user=dave",
			list(daveViewer, daveOwner, ginaEditor),
		},
		{"$facts/role_assignments?user=dave&page=2&per_page=1", list(daveOwner)},
		{"$facts/role_assignments?role=viewer&tenant=t2", list()},
		{"$facts/role_assignments?tenant=t2&tenant=t9&role=editor", list(nobodyEditor)},
		{"$facts/role_assignments?resource_instance=document:d1", list(daveOwner)},
		{"$facts/role_assignments?resource=document&user=dave&tenant=t1", list(daveOwner)},
		{"$facts/role_assignments?resource=folder", list()},
		{"$facts/role_assignments?resource=folder&resource_instance=document:d1", list()},

		{"$facts/set_rules?user_set=adults", list(read, wipe)},
		{"$facts/set_rules?user_set=adults&page=2&per_page=1", list(wipe)},
		{"$facts/set_rules?permission=read", list(read, seniors)},
		{"$facts/set_rules?permission=doc:read", list()},
		{"$facts/set_rules?resource_set=own", list(seniors)},

		{"$facts/user_invites?role=r1", page("i1")},
		{"$facts/user_invites?tenant=t2", page("i2")},
		{"$facts/user_invites?role=r1&tenant=t2", page()},
		{"$facts/user_invites?search=i1", page("i1")},
		{"$facts/user_invites?search=2@example", page("i2")},

		{"$logs?pdp_id=p1", list("l1")},
		{"$logs?users=alice&users=Carol", list("l1", "l3")},
		{"$logs?users=alice@example.com", list("l1")},
		{"$logs?decision=false", list("l2")},
		{"$logs?decision=true&resources=document&tenant=t2", list("l3")},
		{"$logs?resources=folder&resources=document&action=wipe", list("l2")},
		{"$logs?timestamp_from=1767225700&timestamp_to=1767225800", list("l2", "l3")},
		{"$logs?timestamp_from=1767225601&timestamp_to=1767225799", list("l2")},
		{"$logs?timestamp_to=1767225601", allLogs},
		{"$logs?timestamp_from=0&timestamp_to=1767225601", allLogs},
		{"$logs?timestamp_from=1767225601&timestamp_to=0", allLogs},
		{"$logs?timestamp_from=soon&timestamp_to=1767225800", list()},

		{"$schema/roles?attr_kind=child", list("viewer")},
		{"$schema/resources/document/actions?attr_risk=high", list("wipe")},
		{"$facts/tenants?attr_tier=gold", list("t1", "t2")},
		{"$facts/tenants?attr_tier=gold&attr_seats=10", list("t1")},
		{"$facts/tenants?attr_on=true", list("t1")},
		{"$facts/tenants?attr_rate=0.0000001", list("t2")},
		{"$facts/tenants?attr_rate=1e-7", list()},
		{"$facts/tenants?attr_zero=0", list("t2")},
		{"$facts/tenants?attr_region=eu", list()},
		{"$facts/tenants?attr_tier=gold&page=2&per_page=1", list("t2")},
	} {
		h.run(steps{{"GET " + tc.path, "", tc.want}})
	}
}

// TestRefusedQueryParameters checks that a query parameter which the fake refuses for its
// operation, the first of them by name, gets 400 and fails the test with the operation and the
// reason: one that the fake does not know, a filter that it does not model, and a repeated one
// that takes one value. It checks that the parameters of any list, those of quietParams and a
// repeated filter that takes more values pass, and that the API key is checked first.
func TestRefusedQueryParameters(t *testing.T) {
	h := newEnvironment(t)
	h.names["logs"] = "/v2/pdps/proj/dev/audit_logs"
	h.run(steps{{"POST $facts/tenants", `{"key": "t1"}`, "200"}})
	const unknown, unmodelled, repeated = "the fake does not know the query parameter %",
		"the query parameter % is not modelled by the fake",
		"the query parameter % takes one value, and the request repeats it"
	for _, tc := range []struct{ path, op, message, parameter string }{
		{"$facts/users?search_operator=contains", "list_users", unknown, "search_operator"},
		{"$facts/users?role=r&x=1&y=2", "list_users", unknown, "x"},
		{"$facts/tenants/t1/users?include=roles", "list_tenant_users", unknown, "include"},
		{"$envs?attr_tier=gold", "list_environments", unknown, "attr_tier"},
		{"$facts/users/alice?wait=1", "get_user", unknown, "wait"},
		{"$schema/groups/direct?resource=group", opListGroups, unmodelled, "resource"},
		{"$schema/groups/direct?search=g&tenant=t1", opListGroups, unmodelled, "search"},
		{"$logs?sort_by=timestamp", opListAuditLogs, unmodelled, "sort_by"},
		{"$logs?query=check&tenant=t1", opListAuditLogs, unmodelled, "query"},
		{
			"$facts/resource_instances?tenant=t1&tenant=t2", "list_resource_instances", repeated,
			"tenant",
		},
		{"$facts/users?search=a&search=b", "list_users", repeated, "search"},
		{"$facts/tenants?attr_tier=a&attr_tier=b", "list_tenants", repeated, "attr_tier"},
	} {
		message := strings.ReplaceAll(tc.message, "%", tc.parameter)
		h.reports("("+tc.op+"): "+message+",", steps{{"GET " + tc.path, "", "400 " + message}})
	}
	h.run(steps{
		{"GET $envs/dev?page=1&per_page=2", "", "200"},
		{"GET $facts/resource_instances?search=a&search=b", "", "200"},
		{"GET $logs?users=a&users=b&resources=r&resources=s", "", "200"},
		{"POST $facts/role_assignments/bulk?missing_user_policy=fail", `[]`, "200"},
		{"GET $facts/users?x=1 by unknown", "", "401"},
	})
	task := h.run(steps{{
		"POST $envs/dev/copy/async?wait=1", `{"target_env": {"new": {"key": "qa"}}}`, "202",
	}})
	h.names["task"] = text(task, "task_id")
	h.run(steps{{"GET $envs/dev/copy/async/$task/result?wait=1", "", "200"}})
}
