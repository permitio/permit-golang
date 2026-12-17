package fake

import (
	"fmt"
	"testing"
)

// zenBody is the body of an AuthZEN request: the user as the subject, the action, and the
// document key, in tenant, as the resource, each left out when it is empty.
func zenBody(user, action, key, tenant string) string {
	resource := object{"type": "document"}
	if key != "" {
		resource["id"] = key
	}
	if tenant != "" {
		resource["properties"] = object{"tenant": tenant}
	}
	body := object{"subject": object{"type": "user", "id": user}, "resource": resource}
	if action != "" {
		body["action"] = object{"name": action}
	}
	return jsonOf(body)
}

// TestAuthZENMetadata checks that both PDPs answer the metadata with the same URLs of the address
// that the PDP container has by default, as the real ones do, whatever their own address.
func TestAuthZENMetadata(t *testing.T) {
	h := newPDPHarness(t)
	const want = `200 = {"policy_decision_point": "http://localhost:7766", ` +
		`"access_evaluation_endpoint": "http://localhost:7766/access/v1/evaluation", ` +
		`"access_evaluations_endpoint": "http://localhost:7766/access/v1/evaluations", ` +
		`"search_subject_endpoint": "http://localhost:7766/access/v1/search/subject", ` +
		`"search_resource_endpoint": "http://localhost:7766/access/v1/search/resource", ` +
		`"search_action_endpoint": "http://localhost:7766/access/v1/search/action"}`
	h.run(steps{
		{"GET $container/.well-known/authzen-configuration", "", want},
		{"GET $cloud/.well-known/authzen-configuration", "", want},
	})
}

// TestAuthZENEvaluations checks that an evaluation is the check of its subject, action and
// resource in the tenant of the resource's property, and that each of a batch takes what it
// leaves out from the batch, and gets 400 when that has it neither.
func TestAuthZENEvaluations(t *testing.T) {
	h := newPDPHarness(t)
	for _, tc := range []struct {
		user, action, key, tenant string
		want                      bool
	}{
		{"u1", "write", "", "t1", true},
		{"u1", "read", "d1", "t1", true},
		{"u1", "read", "", "t2", false},
		{"u1", "read", "", "", false},
		{"u2", "read", "d1", "t1", true},
		{"u2", "write", "d1", "t1", false},
		{"u3", "read", "", "t1", false},
	} {
		body, want := zenBody(tc.user, tc.action, tc.key, tc.tenant),
			fmt.Sprintf(`200 = {"decision": %t}`, tc.want)
		h.run(steps{
			{"POST $container/access/v1/evaluation", body, want},
			{"POST $cloud/access/v1/evaluation", body, want},
		})
	}
	const (
		t1    = `"resource": {"type": "document", "properties": {"tenant": "t1"}}`
		t2    = `"resource": {"type": "document", "properties": {"tenant": "t2"}}`
		u1    = `"subject": {"type": "user", "id": "u1"}`
		u3    = `"subject": {"type": "user", "id": "u3"}`
		read  = `"action": {"name": "read"}`
		share = `"action": {"name": "share"}`

		batch       = "POST $container/access/v1/evaluations"
		allow, deny = `{"decision": true}`, `{"decision": false}`
		partial     = "400 evaluations[0] has no subject, resource or action"
	)
	h.run(steps{
		{
			batch, `{` + t1 + `, ` + read + `, "evaluations": [{` + u1 + `}, {` + u3 + `}, {` + u3 +
				`, ` + t2 + `}, {` + u1 + `, ` + share + `}], ` +
				`"options": {"evaluations_semantic": "deny_on_first_deny"}}`,
			`200 = {"evaluations": [` + allow + `, ` + deny + `, ` + allow + `, ` + deny + `]}`,
		},
		{
			batch, `{` + u1 + `, ` + t1 + `, "evaluations": [{` + read + `}, {` + share + `}]}`,
			`200 = {"evaluations": [` + allow + `, ` + deny + `]}`,
		},
		{batch, `{"evaluations": []}`, "400 No evaluations provided"},
		{batch, `{` + t1 + `, ` + read + `, "evaluations": [{}]}`, partial},
		{batch, `{` + u1 + `, ` + read + `, "evaluations": [{}]}`, partial},
		{batch, `{` + u1 + `, ` + t1 + `, "evaluations": [{}]}`, partial},
	})
}

// TestAuthZENSearches checks the searches, each of which answers as the PDP container does and not
// as its name says: that of the subjects, the users who may do the action on the resource; that
// of the resources, the instances on which the user has a role, whatever the action; and that of
// the actions, the permissions of those roles.
func TestAuthZENSearches(t *testing.T) {
	h := newPDPHarness(t)
	h.run(steps{
		{"POST $schema/resources", `{"key": "scroll"}`, "200"},
		{
			"POST $schema/roles",
			`{"key": "clerk", "permissions": ["document:read", "scroll:open"]}`, "200",
		},
		{
			"POST $schema/resources/document/roles", `{"key": "keeper", "permissions": ["read"]}`,
			"200",
		},
		{
			"POST $schema/resources/scroll/roles",
			`{"key": "owner", "permissions": ["read", "lend"]}`, "200",
		},
		{"POST $facts/users", `{"key": "u4"}`, "200"},
		{"POST $facts/resource_instances", `{"resource": "scroll", "key": "atlas"}`, "200"},
		{"POST $facts/role_assignments", assigns("u1", "viewer", "t1", "document:d1"), "200"},
		{"POST $facts/role_assignments", assigns("u2", "keeper", "t1", "document:d1"), "200"},
		{"POST $facts/role_assignments", assigns("u3", "clerk", "t2", ""), "200"},
		{"POST $facts/role_assignments", assigns("u4", "owner", "t1", "scroll:atlas"), "200"},
	})
	const (
		u1, u2 = `{"type": "user", "id": "u1"}`, `{"type": "user", "id": "u2"}`
		d1     = `{"type": "document", "id": "d1"}`
		read   = `{"name": "document:read"}`
	)
	for _, tc := range []struct{ search, body, want string }{
		{"subject", zenBody("", "read", "d1", "t1"), u1 + `, ` + u2},
		{"subject", zenBody("", "read", "", "t1"), u1},
		{"subject", zenBody("", "share", "d1", "t1"), ""},
		{"resource", zenBody("u2", "read", "", ""), d1},
		{"resource", zenBody("u2", "share", "", "t1"), d1},
		{"resource", zenBody("u2", "read", "", "t2"), ""},
		{"resource", zenBody("u3", "read", "", ""), ""},
		{"resource", zenBody("u4", "read", "", ""), ""},
		{"action", zenBody("u1", "", "", "t1"), read},
		{"action", zenBody("u1", "", "", "t2"), ""},
		{"action", zenBody("u2", "", "d1", ""), read},
		{"action", zenBody("u2", "", "d2", ""), ""},
		{"action", zenBody("u3", "", "", ""), ""},
		{"action", zenBody("u4", "", "", ""), ""},
		{
			"action", `{"subject": {"type": "user", "id": "u4"}, "resource": {"type": "scroll"}}`,
			`{"name": "scroll:lend"}, {"name": "scroll:read"}`,
		},
	} {
		h.run(steps{{
			"POST $container/access/v1/search/" + tc.search, tc.body,
			`200 = {"results": [` + tc.want + `], "page": {}}`,
		}})
	}
}
