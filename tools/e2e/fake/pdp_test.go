package fake

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"testing"
)

// newPDPHarness starts a fake with a PDP container, $container, and a cloud PDP, $cloud, whose
// requests carry the API key of dev. In dev, the role editor lets u1 read and write the documents
// of t1, and u3 those of t2, and the role viewer of document lets u2 read document:d1 in t1.
func newPDPHarness(t *testing.T) *harness {
	t.Helper()
	h := newEnvironment(t)
	h.key = "dev"
	h.names["container"] = h.fake.StartPDP(ContainerPDP)
	h.names["cloud"] = h.fake.StartPDP(CloudPDP)
	h.run(steps{
		{"POST $schema/resources", `{"key": "document"}`, "200"},
		{
			"POST $schema/roles",
			`{"key": "editor", "permissions": ["document:read", "document:write"]}`, "200",
		},
		{
			"POST $schema/resources/document/roles",
			`{"key": "viewer", "permissions": ["read"]}`, "200",
		},
		{"POST $facts/tenants", `{"key": "t1"}`, "200"},
		{"POST $facts/tenants", `{"key": "t2"}`, "200"},
		{"POST $facts/users", `{"key": "u1"}`, "200"},
		{"POST $facts/users", `{"key": "u2"}`, "200"},
		{"POST $facts/users", `{"key": "u3"}`, "200"},
		{
			"POST $facts/resource_instances",
			`{"resource": "document", "key": "d1", "tenant": "t1"}`, "200",
		},
		{"POST $facts/role_assignments", assigns("u1", "editor", "t1", ""), "200"},
		{"POST $facts/role_assignments", assigns("u2", "viewer", "t1", "document:d1"), "200"},
		{"POST $facts/role_assignments", assigns("u3", "editor", "t2", ""), "200"},
	})
	return h
}

// assigns is the role assignment, as a body and as a reply of the PDP hold it, of role to user in
// tenant, on instance unless that is empty.
func assigns(user, role, tenant, instance string) string {
	body := object{"user": user, "role": role, "tenant": tenant}
	if instance != "" {
		body["resource_instance"] = instance
	}
	return jsonOf(body)
}

// checks is the body of a check of whether user may do action on the document key, or on the
// type document when key is empty, in tenant.
func checks(user, action, key, tenant string) string {
	resource := object{"type": "document"}
	if key != "" {
		resource["key"] = key
	}
	if tenant != "" {
		resource["tenant"] = tenant
	}
	return jsonOf(object{"user": object{"key": user}, "action": action, "resource": resource})
}

// allows is the want of a check that the PDP allows, or denies.
func allows(allow bool) string {
	return fmt.Sprintf(`200 = {"allow": %t}`, allow)
}

// TestPDPDecisions checks the decisions of the fake PDP: it allows an action only when a role of
// the user in the tenant, or on the instance, grants it, and a role assignment grants nothing
// when the user, the tenant, the role or the instance that it names was not there before it. It
// checks that the PDPs decide a check without a tenant each in its own way, the container with a
// denial and the cloud PDP in the tenant default.
func TestPDPDecisions(t *testing.T) {
	h := newPDPHarness(t)
	for _, user := range []string{"u5", "u6", "u8", "u9", "u10"} {
		h.run(steps{{"POST $facts/users", `{"key": "` + user + `"}`, "200"}})
	}
	for _, body := range []string{
		assigns("u5", "viewer", "t1", "document:d3"), assigns("u6", "editor", "t9", ""),
		assigns("u7", "editor", "t1", ""), assigns("u9", "owner", "t1", ""),
		assigns("u8", "viewer", "t1", "document:d4"), assigns("u9", "author", "t2", ""),
		assigns("u10", "editor", "default", ""),
	} {
		h.run(steps{{"POST $facts/role_assignments", body, "200"}})
	}
	h.run(steps{
		{"POST $facts/resource_instances", `{"resource": "document", "key": "d4"}`, "200"},
		{"POST $schema/roles", `{"key": "author", "permissions": ["document:read"]}`, "200"},
	})
	for _, tc := range []struct {
		user, action, key, tenant string
		container, cloud          bool
	}{
		{"u1", "read", "", "t1", true, true},
		{"u1", "write", "d9", "t1", true, true},
		{"u1", "read", "", "t2", false, false},
		{"u1", "delete", "", "t1", false, false},
		{"u2", "read", "d1", "t1", true, true},
		{"u2", "read", "d2", "t1", false, false},
		{"u2", "read", "", "t1", false, false},
		{"u2", "write", "d1", "t1", false, false},
		{"u2", "read", "d1", "t2", false, false},
		{"u3", "write", "", "t2", true, true},
		{"u4", "read", "", "t1", false, false},
		{"u5", "read", "d3", "t1", false, false},
		{"u6", "read", "", "t9", false, false},
		{"u7", "read", "", "t1", false, false},
		{"u8", "read", "d4", "t1", false, false},
		{"u9", "read", "", "t1", false, false},
		{"u9", "read", "", "t2", false, false},
		{"u10", "read", "", "default", true, true},
		{"u10", "read", "", "", false, true},
		{"u1", "read", "", "", false, false},
	} {
		body := checks(tc.user, tc.action, tc.key, tc.tenant)
		h.run(steps{
			{"POST $container/allowed", body, allows(tc.container)},
			{"POST $cloud/allowed", body, allows(tc.cloud)},
		})
	}
	bulk := "[" + checks("u10", "read", "", "") + ", " + checks("u2", "read", "d1", "t1") + ", " +
		checks("u1", "read", "", "t2") + "]"
	const decisions = `200 = {"allow": [{"allow": %t}, {"allow": true}, {"allow": false}]}`
	h.run(steps{
		{"POST $container/allowed/bulk", bulk, fmt.Sprintf(decisions, false)},
		{"POST $cloud/allowed/bulk", bulk, fmt.Sprintf(decisions, true)},
		{"POST $container/allowed/bulk", "[]", `200 = {"allow": []}`},
	})
}

// TestPDPAuditLogs checks that each POST /allowed of a fake PDP adds an audit log of its decision,
// which the list answers at once and whose first get answers 404, as the API's can lag behind.
func TestPDPAuditLogs(t *testing.T) {
	h := newPDPHarness(t)
	h.names["logs"] = "/v2/pdps/proj/dev/audit_logs"
	h.run(steps{
		{"POST $container/allowed", checks("u1", "read", "d1", "t1"), allows(true)},
		{"POST $cloud/allowed", checks("u2", "write", "", "t1"), allows(false)},
	})
	for user, want := range map[string]string{
		"u1": `"action": "read", "decision": true`, "u2": `"action": "write", "decision": false`,
	} {
		log := `{"user_key": "` + user + `", "resource_type": "document", "tenant": "t1", ` + want
		_, listed := h.do("GET", "/v2/pdps/proj/dev/audit_logs?users="+user, "", projectKey)
		logs, _ := listed.([]any)
		first, _ := logs[0].(object)
		h.names["log"] = text(first, "id")
		h.run(steps{
			{"GET $logs?users=" + user, "", `200 [` + log + `}]`},
			{"GET $logs/$log", "", "404 no audit log $log yet"},
			{"GET $logs/$log", "", `200 ` + log + `, "id": "$log"}`},
		})
	}
}

// TestPDPTenants checks the tenants in which a check is allowed, in the order in which the tenants
// were created, whatever the tenant of the check; and those in which a user has a role, each once.
func TestPDPTenants(t *testing.T) {
	h := newPDPHarness(t)
	const (
		t1, t2 = `{"key": "t1", "attributes": {}}`, `{"key": "t2", "attributes": {}}`
		in     = `{"allow": true, "tenant": `
		all    = "POST $container/allowed/all-tenants"
	)
	h.run(steps{
		{"POST $facts/role_assignments", assigns("u1", "editor", "t2", ""), "200"},
		{"POST $facts/role_assignments", assigns("u1", "viewer", "t1", "document:d1"), "200"},
		{
			all, checks("u1", "read", "", "default"),
			`200 = {"allowed_tenants": [` + in + t1 + `}, ` + in + t2 + `}]}`,
		},
		{all, checks("u2", "read", "d1", ""), `200 = {"allowed_tenants": [` + in + t1 + `}]}`},
		{all, checks("u2", "write", "d1", ""), `200 = {"allowed_tenants": []}`},
		{
			"POST $container/user-tenants", `{"user": {"key": "u1"}}`,
			"200 = [" + t1 + ", " + t2 + "]",
		},
		{"POST $cloud/user-tenants", `{"user": {"key": "u2"}}`, "200 = [" + t1 + "]"},
		{"POST $container/user-tenants", `{"user": {"key": "u4"}}`, "200 = []"},
	})
}

// TestPDPUserPermissions checks the permissions of a user in each tenant and on each instance,
// each role and permission once, and the filters of the request, of which the fake does not
// implement resources.
func TestPDPUserPermissions(t *testing.T) {
	h := newPDPHarness(t)
	const (
		call     = "POST $container/user-permissions"
		inTenant = `"__tenant:t2": {"tenant": {"key": "t2", "attributes": {}}, "permissions": ` +
			`["document:read", "document:write"], "roles": ["editor", "reader"]}`
		onDocument = `"document:d1": {"tenant": {"key": "t1", "attributes": {}}, "resource": ` +
			`{"type": "document", "key": "d1", "attributes": {}}, "permissions": ` +
			`["document:read"], "roles": ["viewer"]}`
		both = "200 = {" + inTenant + ", " + onDocument + "}"
	)
	h.run(steps{
		{"POST $schema/roles", `{"key": "reader", "permissions": ["document:read"]}`, "200"},
		{"POST $facts/role_assignments", assigns("u2", "editor", "t2", ""), "200"},
		{"POST $facts/role_assignments", assigns("u2", "reader", "t2", ""), "200"},
		{"POST $facts/role_assignments", assigns("u2", "editor", "t2", ""), "200"},

		{call, `{"user": {"key": "u2"}, "context": {"n": 1}}`, both},
		{call, `{"user": {"key": "u2"}, "tenants": ["t1"]}`, "200 = {" + onDocument + "}"},
		{
			call, `{"user": {"key": "u2"}, "resource_types": ["__tenant"]}`,
			"200 = {" + inTenant + "}",
		},
		{
			call, `{"user": {"key": "u2"}, "tenants": ["t1"], "resource_types": ["__tenant"]}`,
			"200 = {}",
		},
		{call, `{"user": {"key": "u4"}}`, "200 = {}"},
	})
	h.reports("does not implement the filter resources", steps{
		{call, `{"user": {"key": "u2"}, "resources": ["document:d1"]}`, "501 not implemented"},
	})
}

// TestPDPAuthorizedUsers checks the users who may do an action, each with the role assignments
// that let them, whose roles in a tenant each PDP names in its own way.
func TestPDPAuthorizedUsers(t *testing.T) {
	h := newPDPHarness(t)
	for pdp, role := range map[string]string{"$container": "editor", "$cloud": "__tenant#editor"} {
		call := "POST " + pdp + "/authorized_users"
		u1 := `"u1": [{"user": "u1", "tenant": "t1", "resource": "__tenant:t1", "role": "` + role +
			`"}]`
		h.run(steps{
			{
				call, checks("", "read", "d1", "t1"), `200 = {"resource": "document:d1", ` +
					`"tenant": "t1", "users": {` + u1 + `, "u2": [{"user": "u2", "tenant": "t1", ` +
					`"resource": "document:d1", "role": "document#viewer"}]}}`,
			},
			{
				call, checks("", "read", "", "t1"),
				`200 = {"resource": "document:*", "tenant": "t1", "users": {` + u1 + `}}`,
			},
			{call, checks("", "delete", "", "t1"), `200 {"users": {"u1": "-", "u2": "-"}}`},
		})
	}
}

// TestPDPLocalRoleAssignments checks the role assignments that the PDP container holds, those of
// a user and those of a page, and that the fake implements no other filter.
func TestPDPLocalRoleAssignments(t *testing.T) {
	h := newPDPHarness(t)
	u1, u3 := assigns("u1", "editor", "t1", ""), assigns("u3", "editor", "t2", "")
	u2 := assigns("u2", "viewer", "t1", "document:d1")
	for query, want := range map[string]string{
		"":                    "[" + u1 + ", " + u2 + ", " + u3 + "]",
		"?user=u2":            "[" + u2 + "]",
		"?user=u4":            "[]",
		"?per_page=1":         "[" + u1 + "]",
		"?page=2&per_page=2":  "[" + u3 + "]",
		"?page=3&per_page=2":  "[]",
		"?page=0&per_page=x":  "[" + u1 + ", " + u2 + ", " + u3 + "]",
		"?user=u3&per_page=0": "[" + u3 + "]",
	} {
		h.run(steps{{"GET $container/local/role_assignments" + query, "", "200 = " + want}})
	}
	h.reports("does not implement the filter role of", steps{
		{"GET $container/local/role_assignments?role=editor", "", "501 not implemented"},
	})
}

// TestPDPFacts checks that the PDP container sends each request under /facts on to the Permit
// API, for the environment of its API key: it checks the body as the API's route does, answers as
// that route does, and reports what it creates as made by the PDP; and that a decision sees a
// change at once.
func TestPDPFacts(t *testing.T) {
	h := newPDPHarness(t)
	h.environment("qa")
	const (
		facts = "$container/facts"
		check = "POST $container/allowed"
	)
	u3InT1 := assigns("u3", "editor", "t1", "")
	h.run(steps{
		{check, checks("u3", "read", "", "t1"), allows(false)},
		{"POST " + facts + "/role_assignments", u3InT1, `200 {"id": "*", "user": "u3"}`},
		{check, checks("u3", "read", "", "t1"), allows(true)},
		{
			"GET $facts/role_assignments?user=u3&tenant=t1", "",
			list("user=u3 role=editor tenant=t1"),
		},
		{"DELETE " + facts + "/role_assignments", u3InT1, "204"},
		{"DELETE " + facts + "/role_assignments", u3InT1, "404"},
		{check, checks("u3", "read", "", "t1"), allows(false)},

		{"POST " + facts + "/role_assignments", u3InT1, "200"},
		{"POST " + facts + "/users", `{"key": "a/b"}`, `200 {"environment_id": "$dev"}`},
		{"GET " + facts + "/users/a%2Fb", "", `200 "a/b"`},
		{"DELETE " + facts + "/users/a%2Fb", "", "204"},
		{"GET $facts/users/a%2Fb", "", "404"},
		{"PUT " + facts + "/users/u5", `{"key": "u5", "first_name": "Ada"}`, "201"},
		{"GET $facts/users/u5", "", `200 {"first_name": "Ada"}`},
		{"POST " + facts + "/users by qa", `{"key": "u6"}`, "200"},
		{"GET /v2/facts/proj/qa/users/u6 by qa", "", "200"},
		{"GET $facts/users/u6", "", "404"},

		{"POST " + facts + "/users by nobody", `{"key": "u9"}`, `401 {"detail": "*"}`},
		{"POST " + facts + "/users by unknown", `{"key": "u9"}`, `401 {"detail": "*"}`},
		{"POST " + facts + "/users by project", `{"key": "bad"}`, `401 {"detail": "*"}`},
	})
	h.reports("(create_user): the body does not fit its schema", steps{
		{"POST " + facts + "/users", `{"key": "bad"}`, "422"},
	})
	h.reports("(list_users): the fake does not know the query parameter x", steps{
		{"GET " + facts + "/users?x=1", "", "400 the fake does not know the query parameter x"},
	})
	h.reports("fake: no route of the Permit API that the fake serves matches GET /facts/nothing, "+
		"which the PDP container sends on as GET /v2/facts/"+h.names["project"]+"/"+
		h.names["dev"]+"/nothing", steps{{"GET " + facts + "/nothing", "", `404 {"detail": "*"}`}})
	left := h.fake.Leftovers("")
	for _, made := range []string{
		"role_assignments user=u3 role=editor tenant=t1, created by POST " +
			"/facts/role_assignments of the PDP",
		"users u5, created by PUT /facts/users/u5 of the PDP",
	} {
		if !slices.Contains(left, made) {
			t.Errorf("Leftovers reported %q, want %q among them", left, made)
		}
	}
}

// TestPDPFactsRepeatedQuery checks that the PDP container sends every value of a repeated query
// parameter on, and an older one the last value of each alone.
func TestPDPFactsRepeatedQuery(t *testing.T) {
	h := newPDPHarness(t)
	h.names["older"] = h.fake.StartPDP(LastValueContainerPDP)
	const (
		u1, u3 = "user=u1 role=editor tenant=t1", "user=u3 role=editor tenant=t2"
		path   = "/facts/role_assignments?"
	)
	h.run(steps{
		{"GET $container" + path + "user=u1&user=u3", "", list(u1, u3)},
		{"GET $older" + path + "user=u1&user=u3", "", list(u3)},
		{"GET $older" + path + "user=u3&user=u1", "", list(u1)},
		{"GET $older" + path + "user=u1&user=u3&tenant=t2&tenant=t1", "", list()},
		{"GET $older" + path + "user=u1", "", list(u1)},
		{"GET $older/local/role_assignments?user=u1", "", "200"},
	})
}

// TestPDPURLChecks checks the checks of a URL, which the first mapping rule of the proxy configs
// that matches the method and the whole URL decides, with its action on its resource. One that no
// rule maps, or whose rule has no action or a pattern that does not compile, is denied.
func TestPDPURLChecks(t *testing.T) {
	h := newPDPHarness(t)
	const app = "https://app.example.com/"
	h.run(steps{
		{
			"POST $facts/proxy_configs", `{"key": "docs", "mapping_rules": [{"url": "` + app +
				`documents", "http_method": "get", "resource": "document", "action": "read"}, ` +
				`{"url": "` + app + `documents/[0-9]+", "url_type": "regex", "http_method": ` +
				`"put", "resource": "document", "action": "write"}, {"url": "` + app +
				`drafts", "http_method": "get", "resource": "document"}, {"url": "(", ` +
				`"url_type": "regex", "http_method": "delete", "resource": "document", ` +
				`"action": "write"}]}`, "200",
		},
		{
			"POST $facts/proxy_configs", `{"key": "late", "mapping_rules": [{"url": "` + app +
				`documents", "http_method": "get", "resource": "document", ` +
				`"action": "approve"}]}`, "200",
		},
	})
	for _, tc := range []struct {
		user, method, url, tenant string
		allow                     bool
	}{
		{"u1", "GET", app + "documents", "t1", true},
		{"u1", "get", app + "documents", "t1", true},
		{"u1", "GET", app + "documents", "t2", false},
		{"u2", "GET", app + "documents", "t1", false},
		{"u3", "GET", app + "documents", "t2", true},
		{"u1", "PUT", app + "documents/12", "t1", true},
		{"u1", "PUT", app + "documents/12/x", "t1", false},
		{"u1", "PUT", "https://x.example.com/?" + app + "documents/12", "t1", false},
		{"u1", "PUT", app + "documents", "t1", false},
		{"u1", "POST", app + "documents", "t1", false},
		{"u1", "GET", app + "drafts", "t1", false},
		{"u1", "DELETE", "(", "t1", false},
		{"u1", "GET", app + "other", "t1", false},
	} {
		h.run(steps{{
			"POST $container/allowed_url", `{"user": {"key": "` + tc.user + `"}, "http_method": "` +
				tc.method + `", "url": "` + tc.url + `", "tenant": "` + tc.tenant + `"}`,
			allows(tc.allow),
		}})
	}
}

// TestPDPAccess checks that the fake PDP decides for no request without the API key of an
// environment, and for another environment from that environment's policy; and that a route that
// it does not serve, and a body that the check of its route rejects or cannot check, or that the
// PDP cannot decode, get an error and fail the test.
func TestPDPAccess(t *testing.T) {
	h := newPDPHarness(t)
	h.environment("prod")
	body := checks("u1", "read", "", "t1")
	h.run(steps{
		{"POST $container/allowed by nobody", body, `401 {"detail": "*"}`},
		{"POST $container/allowed by unknown", body, `401 {"detail": "*"}`},
		{"POST $container/allowed by project", body, `401 {"detail": "*"}`},
		{"POST $container/allowed by prod", body, allows(false)},
	})
	h.reports("no route that the fake PDP serves matches GET /allowed", steps{
		{"GET $container/allowed", "", "404 Not Found"},
	})
	h.reports("no route that the fake PDP serves matches POST /kong", steps{
		{"POST $container/kong", "{}", "404 Not Found"},
	})
	for _, rt := range pdpRoutes {
		if rt.method != http.MethodPost {
			continue
		}
		call := "POST $container" + rt.path
		h.reports(
			"fake: POST "+rt.path+" ("+rt.op+"): the body does not fit its schema: #/key is bad",
			steps{{call, `"bad"`, "422 the body does not fit its schema"}},
		)
		h.reports("the body could not be checked: no schema for "+rt.op, steps{
			{call, `"unknown"`, "422 the body does not fit its schema"},
		})
		h.reports("fake: decoding the body of a request to the fake PDP: ", steps{
			{call, `"text"`, "422 the fake PDP cannot decode the body"},
		})
	}
}

// TestCloudPDP checks that the cloud PDP answers each route that only the PDP container serves,
// and every path under /facts, with 404 and no body, whatever the API key.
func TestCloudPDP(t *testing.T) {
	h := newPDPHarness(t)
	calls := []string{
		"POST $cloud/facts/role_assignments", "GET $cloud/facts/users/u1",
		"GET $cloud/facts/nothing",
	}
	for _, rt := range pdpRoutes {
		if rt.containerOnly {
			calls = append(calls, rt.method+" $cloud"+rt.path)
		}
	}
	for _, call := range calls {
		h.run(steps{{call, "{}", "404 = null"}, {call + " by nobody", "{}", "404 = null"}})
	}
}

// extraRoutes returns each route, such as "POST /access/v1/evaluation", of the listing of the
// routes of the PDP container that its spec does not list, pdp-container.extra.json of
// tools/specs.
func extraRoutes(t *testing.T) map[string]bool {
	t.Helper()
	data, err := os.ReadFile("../../specs/pdp-container.extra.json")
	if err != nil {
		t.Fatal(err)
	}
	var listing struct {
		Routes []struct {
			Methods []string `json:"methods"`
			Path    string   `json:"path"`
		} `json:"routes"`
	}
	if err := json.Unmarshal(data, &listing); err != nil {
		t.Fatalf("parsing the listing of the PDP container's routes: %v", err)
	}
	routes := map[string]bool{}
	for _, r := range listing.Routes {
		for _, method := range r.Methods {
			routes[method+" "+r.Path] = true
		}
	}
	return routes
}

// TestPDPRoutes checks the routes of the fake PDPs against the spec snapshots: each is a route of
// the PDP container's spec with its operationId, or a route of the container that its spec does
// not list, but the listing of its other routes does, with its operationId in the cloud PDP's
// spec; and only the PDP container serves it exactly when the cloud PDP's spec does not list it.
func TestPDPRoutes(t *testing.T) {
	container, err := specOperations("pdp-container")
	if err != nil {
		t.Fatal(err)
	}
	cloud, err := specOperations("pdp-cloud")
	if err != nil {
		t.Fatal(err)
	}
	extra := extraRoutes(t)
	for _, rt := range pdpRoutes {
		route := rt.method + " " + rt.path
		id, ok := container[route]
		if !ok && extra[route] {
			id, ok = cloud[route]
		}
		if !ok || id != rt.op {
			t.Errorf("%s is the operation %q of the PDP container, want %s", route, id, rt.op)
		}
		if _, inCloud := cloud[route]; rt.containerOnly == inCloud {
			t.Errorf("%s: containerOnly is %t, and the cloud PDP's spec lists it: %t", route,
				rt.containerOnly, inCloud)
		}
	}
}
