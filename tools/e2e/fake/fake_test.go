package fake

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestNewChecksConfig checks that New reports a configuration with which the fake could check no
// body, or know no project.
func TestNewChecksConfig(t *testing.T) {
	tb := &recordingTB{T: t}
	New(tb, Config{Project: "p", ProjectAPIKey: "k"})
	New(tb, Config{Check: checkTestBody})
	want := []string{
		"fake: New needs a Check of the request bodies",
		"fake: New needs the key of the project and the project's API key",
	}
	if errs := tb.take(); !slices.Equal(errs, want) {
		t.Errorf("New reported %q, want %q", errs, want)
	}
}

// TestEnvironments checks the life of an environment: its create, its API key and the scope of
// that, its reads by key and ID, its update, which keeps the ID, and its delete, which revokes the
// API key and drops its objects.
func TestEnvironments(t *testing.T) {
	h := newHarness(t)
	dev := h.environment("dev")
	if !regexp.MustCompile(`^permit_key_FAKEfakeenv[0-9]{32}$`).MatchString(dev) ||
		h.environment("prod") == dev {
		t.Errorf("the API key of dev is %q, want a fake key of its own", dev)
	}
	uuid := regexp.MustCompile(`^00000000-0000-4000-8000-[0-9]{12}$`)
	if !uuid.MatchString(h.names["dev"]) || !uuid.MatchString(h.fake.ProjectID()) {
		t.Errorf("the IDs %q and %q have not the shape of a UUID", h.names["dev"],
			h.fake.ProjectID())
	}
	h.run(steps{
		{
			"GET /v2/api-key/scope", "",
			`200 {"organization_id": "$org", "project_id": "$project", "environment_id": "-"}`,
		},
		{
			"GET /v2/api-key/scope by dev", "",
			`200 {"organization_id": "$org", "project_id": "$project", "environment_id": "$dev"}`,
		},
		{
			"GET /v2/api-key/$project/$dev", "",
			`200 {"secret": "` + dev + `", "environment_id": "$dev"}`,
		},
		{
			"GET $envs/$dev", "",
			`200 {"key": "dev", "project_id": "$project", "organization_id": "$org"}`,
		},
		{"POST $envs", `{"key": "dev"}`, "409 an object has the key dev"},
		{
			"PATCH $envs/dev", `{"name": "Dev", "id": "x"}`,
			`200 {"key": "dev", "name": "Dev", "id": "$dev"}`,
		},
		{"GET $envs", "", list("dev", "prod")},
		{
			"POST $facts/users by dev", `{"key": "u1"}`,
			`200 {"environment_id": "$dev", "project_id": "$project", "organization_id": "$org"}`,
		},
		{"GET /v2/facts/proj/$dev/users/u1 by dev", "", `200 "u1"`},
		{"DELETE $envs/dev", "", "204"},
		{"GET $envs/$dev", "", "404 no environment $dev"},
		{"DELETE $envs/dev", "", "404"},
		{"GET /v2/api-key/scope by dev", "", "401"},
	})
	h.environment("dev")
	h.run(steps{{"GET $facts/users by dev", "", list()}})
}

// TestEnvironmentJWKS checks that the fake refuses the JWKS configuration of an environment that
// has neither a URL nor a key; and that a configuration of an update replaces the stored one, but
// for the audience, the issuer and the claim of the user key when it leaves them out, where null
// clears them for good.
func TestEnvironmentJWKS(t *testing.T) {
	h := newHarness(t)
	const (
		keys    = `"jwks": {"keys": [{"kty": "RSA"}]}`
		refused = "422 body.jwks: set `url` or a non-empty `jwks.keys`"
	)
	h.run(steps{
		{"POST $envs", `{"key": "dev", "jwks": {"jwks": {"keys": []}}}`, refused},
		{
			"POST $envs", `{"key": "dev", "jwks": {` + keys + `, "ttl": 60, "audience": ["app"], ` +
				`"issuer": "https://issuer.example.com", "user_key_claim": "email"}}`, "200",
		},
		{"PATCH $envs/dev", `{"jwks": {"ttl": 600}}`, refused},
		{
			"PATCH $envs/dev", `{"jwks": {` + keys + `}}`, `200 {"jwks": {"ttl": "-", ` +
				`"audience": ["app"], "issuer": "https://issuer.example.com", ` +
				`"user_key_claim": "email"}}`,
		},
		{
			"PATCH $envs/dev", `{"jwks": {` + keys + `, "audience": null, "user_key_claim": null}}`,
			`200 {"jwks": {"audience": null, "issuer": "https://issuer.example.com", ` +
				`"user_key_claim": null}}`,
		},
		{
			"PATCH $envs/dev", `{"jwks": {"url": "https://example.com/jwks"}}`,
			`200 {"jwks": {"jwks": "-", "audience": "-", "user_key_claim": "-", ` +
				`"issuer": "https://issuer.example.com"}}`,
		},
		{"PATCH $envs/dev", `{"jwks": null}`, `200 {"jwks": null}`},
		{"PATCH $envs/missing", `{"jwks": {` + keys + `}}`, "404"},
	})
}

// TestElementsLogin checks the login of Permit Elements, which answers 200 in each case: with the
// tokens for a user with a role in the tenant, whether the request and the role assignment name
// them by their keys or their IDs, and else with the error and without a token, also for a key of
// a wider level than the environment.
func TestElementsLogin(t *testing.T) {
	h := newEnvironment(t)
	h.run(steps{
		{"POST $facts/users as alice", `{"key": "alice"}`, "200"},
		{"POST $facts/users", `{"key": "bob"}`, "200"},
		{"POST $facts/users as carol", `{"key": "carol"}`, "200"},
		{"POST $facts/tenants as t1", `{"key": "t1"}`, "200"},
		{"POST $facts/tenants as t2", `{"key": "t2"}`, "200"},
		{"POST $schema/roles", `{"key": "member"}`, "200"},
		{
			"POST $facts/role_assignments", `{"user": "alice", "role": "member", "tenant": "t1"}`,
			"200",
		},
		{
			"POST $facts/role_assignments",
			`{"user": "$carol", "role": "member", "tenant": "$t2"}`, "200",
		},
	})
	for _, body := range []string{
		`{"user_id": "alice", "tenant_id": "t1"}`, `{"user_id": "$alice", "tenant_id": "$t1"}`,
		`{"user_id": "carol", "tenant_id": "t2"}`, `{"user_id": "$carol", "tenant_id": "$t2"}`,
	} {
		got := h.run(steps{{
			"POST /v2/auth/elements_login_as by dev", body,
			`200 {"token": "*", "element_bearer_token": "*", "error": "-"}`,
		}})
		if !strings.HasSuffix(text(got, "redirect_url"), "?token="+text(got, "token")) {
			t.Errorf("the login %s answered %v, want a redirect URL with the token", body, got)
		}
	}
	for _, tc := range []struct{ key, body, want string }{
		{"dev", `{"user_id": "nobody", "tenant_id": "t1"}`, `"User not found", "error_code": 404`},
		{"dev", `{"user_id": "alice", "tenant_id": "t9"}`, `"Tenant not found", "error_code": 404`},
		{"dev", `{"user_id": "bob", "tenant_id": "t1"}`, `"User not found", "error_code": 404`},
		{"dev", `{"user_id": "carol", "tenant_id": "t1"}`, `"User not found", "error_code": 404`},
		{
			"project", `{"user_id": "alice", "tenant_id": "t1"}`,
			`"Forbidden access", "error_code": 403`,
		},
	} {
		h.run(steps{{
			"POST /v2/auth/elements_login_as by " + tc.key, tc.body,
			`200 {"error": ` + tc.want + `, "redirect_url": "*", "token": "-", ` +
				`"element_bearer_token": "-"}`,
		}})
	}
}

// TestAccess checks whom the fake lets in: no request without an API key that it issued, and none
// with the key of an environment for another environment or for the project.
func TestAccess(t *testing.T) {
	h := newEnvironment(t)
	h.environment("prod")
	h.run(steps{
		{
			"GET /v2/api-key/scope by nobody",
			"",
			`401 {"error_code": "UNAUTHORIZED", "message": "*"}`,
		},
		{"GET /v2/api-key/scope by unknown", "", "401"},
		{"GET /v2/projects/other/envs", "", "404"},
		{"GET $envs/staging", "", "404"},
		{"GET /v2/facts/proj/staging/users", "", "404"},
		{"GET /v2/facts/proj/prod/users by dev", "", "403"},
		{"GET $envs by dev", "", "403"},
		{"GET $facts/users by dev", "", "200"},
		{"GET /v2/facts/proj/prod/users", "", "200"},
		{"GET $facts/users/nobody by dev", "", "404"},
	})
}

// TestBodies checks that a body which the check rejects or cannot check, or which is not of the
// kind that its route takes, gets 422, fails the test and changes nothing.
func TestBodies(t *testing.T) {
	h := newEnvironment(t)
	for _, tc := range []struct{ call, body, report string }{
		{
			"POST $facts/users", `{"key": "bad"}`, "fake: POST /v2/facts/{proj_id}/{env_id}/" +
				"users (create_user): the body does not fit its schema: #/key is bad",
		},
		{
			"POST $facts/users", `{"key": "unknown"}`,
			"the body could not be checked: no schema for create_user",
		},
		{"POST $facts/users", `["u1"]`, "the body is not a JSON object"},
		{"POST $facts/bulk/users", `{"operations": [{"key": "bad"}]}`, "bulk_create_users): the"},
		{"DELETE $facts/relationship_tuples/bulk", `{"idents": "bad"}`, "#/key is bad"},
		{"POST $facts/role_assignments/bulk", `{}`, "the body is not a JSON array of objects"},
		{"POST $facts/role_assignments/bulk", `[1]`, "the body is not a JSON array of objects"},
		{"POST $facts/role_assignments/bulk", `[null]`, "the body is not a JSON array of objects"},
		{"POST $facts/role_assignments/bulk", `null`, "the body is not a JSON array of objects"},
		{"POST $facts/role_assignments/bulk", `[{"key": "bad"}]`, "#/key is bad"},
		{
			"POST $facts/role_assignments/bulk", `[{"key": "unknown"}]`,
			"no schema for " + opBulkAssignRole,
		},
	} {
		h.reports(tc.report, steps{{tc.call, tc.body, "422"}})
	}
	h.run(steps{
		{"GET $facts/users", "", list()},
		{"GET $facts/role_assignments", "", list()},
	})
}

// TestRoutes checks how the fake finds the route of a request: by the unescaped segments of its
// path, the one with the most literal segments, then the first. A request that no route matches
// gets 404 and fails the test, whatever its API key, and one of an operation that the fake does
// not know gets 501 and changes nothing.
func TestRoutes(t *testing.T) {
	h := newEnvironment(t)
	h.run(steps{
		{"POST $facts/users", `{"key": "a/b", "n": 1}`, "200"},
		{"GET $facts/users/a%2Fb", "", `200 "a/b"`},
		{"GET $facts/users/bulk", "", list()},
		{"PUT $envs/dev/copy", `{"key": "x"}`, "501"},
		{"POST $facts/users/a%2Fb", `{"x": 1}`, "501"},
		{"DELETE $facts/users", `{"n": 1}`, "501"},
		{"DELETE $facts/users", "", "501"},
		{"GET $facts/users", "", list("a/b")},
	})
	h.reports("no schema for same_first", steps{{"POST /v2/same/x", `{"a": "unknown"}`, "422"}})
	h.reports("no route that the fake serves matches GET /v2/nothing", steps{
		{"GET /v2/nothing", "", "404"},
		{"GET /v2/nothing by nobody", "", "404"},
		{"GET /v2/nothing by unknown", "", "404"},
	})
	h.reports("matches GET /v2/projects//envs", steps{{"GET /v2/projects//envs", "", "404"}})
}

// TestUnsupportedWithoutABody checks that a write without the body that it needs is a request
// that the fake does not implement, rather than one that it answers as if it had done it.
func TestUnsupportedWithoutABody(t *testing.T) {
	h := newEnvironment(t)
	h.run(steps{
		{"POST $facts/users as alice", `{"key": "alice"}`, "200"},
		{"POST $schema/resources", `{"key": "doc"}`, "200"},
		{"POST $schema/resources/doc/roles", `{"key": "viewer"}`, "200"},
		{"POST $schema/groups", `{"group_instance_key": "g1"}`, "200"},
		{"POST $facts/user_invites as invite", `{"key": "i", "status": "pending"}`, "200"},
	})
	for _, call := range []string{
		"POST $facts/users", "PUT $facts/users/alice", "PATCH $facts/users/alice",
		"POST $facts/users/alice/roles", "DELETE $facts/users/alice/roles",
		"POST $facts/set_rules", "PUT $schema/bulk/roles",
		"POST $facts/relationship_tuples/bulk", "DELETE $facts/relationship_tuples/bulk",
		"POST $schema/resources/doc/roles/viewer/implicit_grants",
		"DELETE $schema/resources/doc/roles/viewer/implicit_grants",
		"PUT $schema/resources/doc/roles/viewer/implicit_grants/conditions",
		"POST $schema/groups", "PUT $schema/groups/g1/users/alice",
		"DELETE $schema/groups/g1/users/alice", "POST $schema/groups/g1/roles",
		"PUT $schema/groups/g1/assign_group", "POST $facts/user_invites/$invite/approve",
	} {
		h.run(steps{{call, "", "501"}})
	}
}

// TestPages checks the pages of a list, which 31 objects fill once and one more: those of 30 when
// per_page holds no number from 1, the first when page holds none, and an empty one after the
// last. A list that Config.Paged names answers each in the paginated object, the first also
// without a page in its query, where any other list answers every object.
func TestPages(t *testing.T) {
	h := newEnvironment(t)
	const relations = "$schema/resources/doc/relations"
	h.run(steps{
		{"POST $schema/resources", `{"key": "doc"}`, "200"},
		{"GET " + relations, "", `200 = {"data": [], "total_count": 0, "page_count": 0}`},
	})
	var keys []string
	for i := range 31 {
		keys = append(keys, "k"+strconv.Itoa(i))
		h.run(steps{
			{"POST $facts/tenants", `{"key": "` + keys[i] + `"}`, "200"},
			{"POST " + relations, `{"key": "` + keys[i] + `"}`, "200"},
		})
	}
	h.run(steps{{"GET $facts/tenants", "", list(keys...)}})
	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"", keys[:30]},
		{"?page=1", keys[:30]},
		{"?page=2", keys[30:]},
		{"?page=3", nil},
		{"?per_page=2", keys[:2]},
		{"?per_page=100", keys},
		{"?page=2&per_page=2", keys[2:4]},
		{"?page=16&per_page=2", keys[30:]},
		{"?page=17&per_page=2", nil},
		{"?page=0&per_page=x", keys[:30]},
		{"?page=2&per_page=-1", keys[30:]},
	} {
		h.run(steps{{"GET " + relations + tc.query, "", pageOf(31, tc.want...)}})
		if tc.query != "" {
			h.run(steps{{"GET $facts/tenants" + tc.query, "", list(tc.want...)}})
		}
	}

	plain := harnessWith(t, nil)
	plain.environment("dev")
	plain.run(steps{
		{"POST $schema/resources", `{"key": "doc"}`, "200"},
		{"POST " + relations, `{"key": "r1"}`, "200"},
		{"GET " + relations, "", list("r1")},
	})
}

// TestParents checks that a route under an object of the path gets 404 when the environment does
// not have the object, which the message names, and finds it by its key or its ID.
func TestParents(t *testing.T) {
	h := newEnvironment(t)
	h.run(steps{
		{"POST $schema/resources/doc/roles", `{"key": "viewer"}`, "404 no object doc"},
		{"GET $schema/resources/doc/roles", "", "404 no object doc"},
		{"GET $schema/resources/doc/roles/viewer", "", "404 no object doc"},
		{"GET $schema/roles/admin/ancestors", "", "404 no object admin"},
		{"GET $facts/tenants/t1/users", "", "404 no object t1"},
		{"POST $facts/users/u1/roles", `{"role": "admin"}`, "404 no object u1"},
		{"POST $schema/resources as doc", `{"key": "doc"}`, "200"},
		{"POST $schema/resources/doc/roles", `{"key": "viewer"}`, "200"},
		{"GET $schema/resources/$doc/roles/viewer", "", `200 "viewer"`},
		{"GET $schema/resources/doc/roles", "", list("viewer")},
		{"GET $schema/resources/doc/roles/editor", "", "404 no object editor"},
		{"GET /v2/policy_guards/scopes/s1/rules", "", list()},
	})
}

// TestCopies checks the copies of an environment into a new environment and into one that the
// project has, and those in the background, whose task has ended in the reply only when the query
// holds a wait of more than 0.
func TestCopies(t *testing.T) {
	h := newEnvironment(t)
	into := func(key string) string { return `{"target_env": {"new": {"key": "` + key + `"}}}` }
	h.run(steps{
		{
			"POST $envs/dev/copy as qa", into("qa"), `201 {"key": "qa", "project_id": "$project"}`,
		},
		{"GET $envs/qa", "", `200 {"id": "$qa"}`},
		{"POST $envs/dev/copy", into("qa"), "409"},
		{"POST $envs/dev/copy", `{"target_env": {"existing": "qa"}}`, `201 {"id": "$qa"}`},
		{"POST $envs/dev/copy", `{"target_env": {"existing": "$qa"}}`, `201 {"id": "$qa"}`},
		{"POST $envs/dev/copy", `{"target_env": {"existing": "no"}}`, "404 no environment no"},
		{"POST $envs/dev/copy", `{"target_env": {}}`, "422 the target names no environment"},
	})
	const processing = `202 {"task_id": "*", "status": "processing", "result": "-"}`
	h.run(steps{{"POST $envs/dev/copy/async?wait=0", into("qa2"), processing}})
	task := h.run(steps{{"POST $envs/dev/copy/async", into("qa3"), processing}})
	h.names["task"] = text(task, "task_id")
	h.run(steps{
		{
			"GET $envs/dev/copy/async/$task/result", "",
			`200 {"task_id": "$task", "status": "success", "result": "qa3"}`,
		},
		{"GET $envs/qa3", "", "200"},
		{"GET $envs/qa/copy/async/$task/result", "", "404 no task $task"},
	})
	ended := h.run(steps{{
		"POST $envs/dev/copy/async?wait=0.5", into("qa4"),
		`202 {"task_id": "*", "status": "success", "result": "qa4"}`,
	}})
	h.names["task"] = text(ended, "task_id")
	h.run(steps{{"GET $envs/dev/copy/async/$task/result", "", `200 {"status": "success"}`}})
}

// TestPDPConfigs checks the one PDP of an environment, whose configuration, with the API key of
// the environment as its client secret, the statistics of the environment and the list of the
// configurations answer alike; and the refreshes of its data, each of which answers an update of
// its own, or an error for another PDP, and for a shard of every PDP.
func TestPDPConfigs(t *testing.T) {
	h := newEnvironment(t)
	h.names["pdps"] = "/v2/pdps/proj/dev/configs"
	stats := h.run(steps{{
		"GET $envs/dev/stats", "", `200 {"id": "$dev", "pdp_configs": [{"environment_id": ` +
			`"$dev", "client_secret": "` + h.keys["dev"] + `"}], ` +
			`"stats": {"users": 0, "has_decision_logs": false}}`,
	}})
	configs, _ := stats["pdp_configs"].([]any)
	config, _ := configs[0].(object)
	h.names["pdp"] = text(config, "id")
	opal := text(config, "opal_server_access_token")
	if !regexp.MustCompile(`^permit_key_FAKEopal[0-9]{32}$`).MatchString(opal) {
		t.Errorf("the OPAL token of dev's PDP is %q, want a fake key of its own", opal)
	}
	const update = `200 {"update_id": "*", "pdp_ids": ["$pdp"]}`
	h.run(steps{
		{"GET $pdps by dev", "", "200 = " + jsonOf(configs)},
		{"GET $pdps", "", "200 = " + jsonOf(configs)},
		{"GET $pdps?page=1&per_page=100 by dev", "", "200 = " + jsonOf(configs)},
		{"GET $pdps?page=2&per_page=100 by dev", "", list()},
		{"GET /v2/pdps/proj/staging/configs", "", "404"},
		{"GET $envs/staging/stats", "", "404"},
		{"POST $pdps/refresh by dev", `{"reason": "reload"}`, update},
		{"POST $pdps/refresh by dev", "", update},
		{"POST $pdps/$pdp/refresh by dev", `{"shard_id": 0}`, update},
		{"POST $pdps/refresh by dev", `{"shard_id": 0}`, "422"},
		{"POST $pdps/00000000-0000-4000-8000-999999999999/refresh by dev", `{}`, "404"},
		{"POST /v2/pdps/proj/staging/configs/refresh", `{}`, "404"},
	})
	for _, call := range []string{"POST $pdps/refresh", "POST $pdps/$pdp/refresh"} {
		first, second := h.run(steps{{call, `{}`, update}}), h.run(steps{{call, `{}`, update}})
		if first["update_id"] == second["update_id"] {
			t.Errorf("%s answered the update %v twice", call, first["update_id"])
		}
	}
}

// TestLeftovers checks the objects that Leftovers reports: each that a request created, in any of
// the ways that the fake has, and that the fake still holds, with its name and its request; but
// not those of an environment that a request deleted, unless it is the scratch environment.
func TestLeftovers(t *testing.T) {
	h := newHarness(t)
	if got := h.fake.Leftovers(""); got != nil {
		t.Errorf("a fake with its project alone reported the leftovers %q, want none", got)
	}
	h.environment("dev")
	h.environment("gone")
	h.run(steps{
		{"POST $facts/tenants", `{"key": "t1"}`, "200"},
		{"POST $facts/bulk/tenants", `{"operations": [{"key": "t2"}]}`, "200"},
		{"POST $facts/users", `{"key": "u1"}`, "200"},
		{"PUT $facts/users/u2", `{"key": "u2"}`, "201"},
		{"DELETE $facts/users/u1", "", "204"},
		{"POST $facts/role_assignments", `{"user": "u2", "role": "r", "tenant": "t1"}`, "200"},
		{"POST $facts/proxy_configs as config", `{}`, "200"},
		{"POST $schema/groups", `{"group_instance_key": "g1"}`, "200"},
		{"POST $envs/dev/copy/async", `{"target_env": {"new": {"key": "qa"}}}`, "202"},
		{"POST /v2/facts/proj/gone/tenants", `{"key": "t3"}`, "200"},
		{"POST /v2/schema/proj/gone/groups", `{"group_instance_key": "g2"}`, "200"},
		{"DELETE $envs/gone", "", "204"},
	})
	all := []string{
		"proxy_configs with the ID " + h.names["config"] + ", created by POST /v2/facts/proj/dev/" +
			"proxy_configs",
		"role_assignments user=u2 role=r tenant=t1, created by POST /v2/facts/proj/dev/" +
			"role_assignments",
		"tenants t1, created by POST /v2/facts/proj/dev/tenants",
		"tenants t2, created by POST /v2/facts/proj/dev/bulk/tenants",
		"users u2, created by PUT /v2/facts/proj/dev/users/u2",
		"tenants t3, created by POST /v2/facts/proj/gone/tenants",
		"envs dev, created by POST /v2/projects/proj/envs",
		"envs qa, created by POST /v2/projects/proj/envs/dev/copy/async",
		"groups group_instance_key=g1, created by POST /v2/schema/proj/dev/groups",
		"groups group_instance_key=g2, created by POST /v2/schema/proj/gone/groups",
	}
	if got := h.fake.Leftovers(h.names["gone"]); !slices.Equal(got, all) {
		t.Errorf("Leftovers of the scratch environment gone reported %q, want %q", got, all)
	}
	want := slices.DeleteFunc(all, func(o string) bool { return strings.Contains(o, "/gone/") })
	if got := h.fake.Leftovers(""); !slices.Equal(got, want) {
		t.Errorf("Leftovers reported %q, want %q", got, want)
	}
}
