package fake

import (
	"slices"
	"strings"
	"testing"
)

// newAccessRequests starts a fake with a config of Permit Elements, approvals, whose levels hold
// the roles reviewers at 1, managers at 2, auditor and billing at 3 and support at 4, and guest at
// none. In the tenant acme, alice and bob are reviewers, dave a manager, erin in billing, gina a
// guest and hank in support, and bob is a reviewer of the tenant globex too, where alice has no
// role; carol has no role. "by <user>" is the login of each in acme, and "by bobInGlobex" that of
// bob in globex.
func newAccessRequests(t *testing.T) *harness {
	t.Helper()
	h := newEnvironment(t)
	h.names["requests"] = "/v2/elements/proj/dev/config/approvals/access_requests"
	for _, role := range []string{
		"reviewers", "managers", "auditor", "billing", "support", "guest",
	} {
		h.run(steps{{"POST $schema/roles as " + role, `{"key": "` + role + `"}`, "200"}})
	}
	h.run(steps{
		{"POST $facts/tenants as acme", `{"key": "acme"}`, "200"},
		{"POST $facts/tenants as globex", `{"key": "globex"}`, "200"},
		{"POST $facts/users", `{"key": "carol"}`, "200"},
		{
			"POST /v2/elements/proj/dev/config as config", `{"key": "approvals", ` +
				`"roles_to_levels": {"LEVEL_1": ["reviewers"], "LEVEL_2": ["managers"], ` +
				`"LEVEL_3": ["auditor", "billing"], "LEVEL_4": ["support"]}}`, "200",
		},
	})
	for _, u := range []struct{ user, role string }{
		{"alice", "reviewers"},
		{"bob", "reviewers"},
		{"dave", "managers"},
		{"erin", "billing"},
		{"gina", "guest"},
		{"hank", "support"},
	} {
		h.run(steps{
			{
				"POST $facts/users as " + u.user,
				`{"key": "` + u.user + `", "email": "` + u.user + `@example.com"}`, "200",
			},
			{
				"POST $facts/role_assignments",
				`{"user": "` + u.user + `", "role": "` + u.role + `", "tenant": "acme"}`, "200",
			},
		})
		h.login(u.user, u.user, "acme")
	}
	h.run(steps{{
		"POST $facts/role_assignments",
		`{"user": "bob", "role": "reviewers", "tenant": "globex"}`, "200",
	}})
	h.login("bobInGlobex", "bob", "globex")
	return h
}

// login logs user in to tenant, with the API key of dev, and keeps the bearer token of the login
// as the key name.
func (h *harness) login(name, user, tenant string) {
	h.t.Helper()
	h.keys[name] = text(h.run(steps{{
		"POST /v2/auth/elements_login_as by dev",
		`{"user_id": "` + user + `", "tenant_id": "` + tenant + `"}`,
		`200 {"element_bearer_token": "*"}`,
	}}), "element_bearer_token")
}

// byKey returns the call of method to path of the access requests, such as /$forAuditor/approve,
// that user makes in the tenant acme along the routes of an API key.
func byKey(method, user, path string) string {
	return method + " $facts/access_requests/approvals/user/" + user + "/tenant/acme" + path
}

// byLogin is byKey for the login of user, along the routes of a login.
func byLogin(method, user, path string) string {
	return method + " $requests" + path + " by " + user
}

// forRole is the body of a create of an access request for role in tenant.
func forRole(role, tenant string) string {
	return `{"access_request_details": {"tenant": "` + tenant + `", "role": "` + role +
		`"}, "reason": "for ` + role + `"}`
}

// file files an access request of user for role in the tenant acme, and keeps its ID as name.
func (h *harness) file(user, role, name string) {
	h.t.Helper()
	h.run(steps{{byKey("POST", user, "") + " as " + name, forRole(role, "acme"), "200"}})
}

// fileInGlobex files an access request of bob for billing in the tenant globex, and keeps its ID
// as inGlobex.
func (h *harness) fileInGlobex() {
	h.t.Helper()
	h.run(steps{{
		"POST $requests by bobInGlobex as inGlobex", forRole("billing", "globex"), "200",
	}})
}

// ids returns the names of objects that have no name but the IDs that the harness keeps as names.
func ids(names ...string) []string {
	named := make([]string, 0, len(names))
	for _, name := range names {
		named = append(named, "with the ID $"+name)
	}
	return named
}

// TestAccessRequestActors checks whom a request of the access requests may act for: along the
// routes of an API key, a user with a role in the tenant of the path, and along those of a login,
// the user of the login's bearer token alone, in its environment, and which no other route takes.
func TestAccessRequestActors(t *testing.T) {
	h := newAccessRequests(t)
	h.environment("prod")
	h.keys["forged"] = "fake-elements-bearer-unknown"
	const (
		user = "GET $facts/access_requests/approvals/user/"
		ops  = "GET /v2/elements/proj/dev/config/approvals/operation_approval"

		needsLogin = "the route needs the token of a login of Permit Elements, not an API key"
	)
	h.run(steps{
		{
			"GET $facts/access_requests/other/user/alice/tenant/acme",
			"",
			"404 no Elements config other",
		},
		{user + "nobody/tenant/acme", "", "401 no user nobody"},
		{user + "alice/tenant/nowhere", "", "401 no tenant nowhere"},
		{user + "carol/tenant/acme", "", "401 the user carol has no role in the tenant acme"},
		{user + "alice/tenant/globex", "", "401 the user alice has no role in the tenant globex"},

		{"GET $requests by alice", "", "200"},
		{"GET $requests", "", "403 " + needsLogin},
		{"GET $requests by dev", "", "403 " + needsLogin},
		{"GET $requests by prod", "", "403"},
		{ops + " by dev", "", "403 " + needsLogin},
		{"GET $requests by forged", "", "401"},
		{"GET $requests by nobody", "", "401"},
		{"GET $facts/users by alice", "", "401"},
		{"GET /v2/elements/proj/prod/config/approvals/access_requests by alice", "", "403"},
		{"GET /v2/elements/proj/dev/config/other/access_requests by alice", "", "404"},
		{"GET /v2/elements/proj/dev/config/other/operation_approval by alice", "", "404"},
	})
}

// TestAccessRequestLists checks the creates of access requests, in the tenant of the path or the
// login alone, and their lists, which hold every one of that tenant at levels 1 and 2, those of
// the user at level 3, and get 403 at level 4 and at none.
func TestAccessRequestLists(t *testing.T) {
	h := newAccessRequests(t)
	filed := func(user, role string) string {
		return `200 {"type": "access_request", "status": "pending", "reason": "for ` + role +
			`", "requesting_user_id": "$` + user + `", "created_at": "*", ` +
			`"access_request_details": {"role": "$` + role + `", "tenant": "$acme", ` +
			`"element_config_id": "$config"}}`
	}
	h.run(steps{
		{
			byLogin("POST", "erin", "") + " as ofErin",
			forRole("billing", "acme"),
			filed("erin", "billing"),
		},
		{
			byLogin("POST", "gina", "") + " as ofGina",
			forRole("auditor", "acme"),
			filed("gina", "auditor"),
		},
		{
			byKey("POST", "alice", "") + " as ofAlice",
			forRole("auditor", "acme"),
			filed("alice", "auditor"),
		},
	})
	h.fileInGlobex()
	every := ids("ofErin", "ofGina", "ofAlice")
	for _, by := range []func(method, user, path string) string{byKey, byLogin} {
		h.run(steps{
			{by("POST", "alice", ""), forRole("auditor", "globex"), "403"},
			{by("POST", "alice", ""), forRole("nobody", "acme"), "404 no role nobody"},
			{by("POST", "alice", ""), "", "501"},
			{
				by("GET", "alice", "?page=3&per_page=1"), "", `200 {"data": [{"id": "$ofAlice", ` +
					`"requesting_user_email": "alice@example.com"}], "total_count": 3}`,
			},
			{by("GET", "alice", ""), "", page(every...)},
			{by("GET", "dave", ""), "", page(every...)},
			{by("GET", "erin", ""), "", page(ids("ofErin")...)},
			{by("GET", "hank", ""), "", "403"},
			{by("GET", "gina", ""), "", "403"},
			{by("GET", "bob", "?status=pending&role=billing"), "", page(ids("ofErin")...)},
			{by("GET", "bob", "?role=$auditor"), "", page(ids("ofGina", "ofAlice")...)},
			{by("GET", "bob", "?status=approved"), "", page()},
		})
		h.reports("the query parameter resource is not modelled", steps{
			{by("GET", "bob", "?resource=document"), "", "400"},
		})
	}
	h.run(steps{
		{byLogin("GET", "bobInGlobex", ""), "", page(ids("inGlobex")...)},
		{byLogin("GET", "bob", "?tenant=$acme"), "", page(every...)},
		{byLogin("GET", "bob", "?tenant=globex"), "", page()},
		{byLogin("GET", "bob", "?tenant=nowhere"), "", page()},
	})
}

// TestAccessRequestGets checks whom the fake lets read an access request: a user at level 1 or 2
// whose level reaches that of its role, in its tenant, and never the user who filed it.
func TestAccessRequestGets(t *testing.T) {
	h := newAccessRequests(t)
	h.file("alice", "auditor", "forAuditor")
	h.file("erin", "reviewers", "forReviewers")
	h.file("alice", "guest", "forGuest")
	h.file("erin", "billing", "ofErin")
	h.fileInGlobex()
	for _, tc := range []struct{ user, request, want string }{
		{"bob", "$forAuditor", `200 {"id": "$forAuditor"}`},
		{"bob", "$forReviewers", `200 {"id": "$forReviewers"}`},
		{"dave", "$forAuditor", `200 {"id": "$forAuditor"}`},
		{"dave", "$forReviewers", "403"},
		{"bob", "$forGuest", "403"},
		{"dave", "$forGuest", "403"},
		{"erin", "$ofErin", "403"},
		{"erin", "$forAuditor", "403"},
		{"hank", "$forAuditor", "403"},
		{"bob", "$inGlobex", "404"},
		{"dave", "missing", "404"},
		{"erin", "missing", "404"},
		{"hank", "missing", "403"},
		{"gina", "missing", "403"},
	} {
		h.run(steps{
			{byKey("GET", tc.user, "/"+tc.request), "", tc.want},
			{byLogin("GET", tc.user, "/"+tc.request), "", tc.want},
		})
	}
	h.run(steps{{byLogin("GET", "bobInGlobex", "/$inGlobex"), "", `200 {"id": "$inGlobex"}`}})
}

// TestAccessRequestReviews checks whom the fake lets approve and deny an access request: a user
// who may read it, unless the user filed it, while it is pending. An approval assigns the role of
// the request, not the one of its body.
func TestAccessRequestReviews(t *testing.T) {
	h := newAccessRequests(t)
	h.file("alice", "auditor", "forAuditor")
	h.file("erin", "reviewers", "forReviewers")
	h.file("erin", "guest", "forGuest")
	h.file("alice", "billing", "forBilling")
	h.fileInGlobex()
	for _, tc := range []struct{ user, request, byKey, byLogin string }{
		{"alice", "$forAuditor", "403", "403"},
		{"dave", "$forReviewers", "403", "403"},
		{"bob", "$forGuest", "403", "403"},
		{"erin", "$forBilling", "403", "403"},
		{"hank", "$forBilling", "403", "403"},
		{"bob", "$inGlobex", "404", "404"},
		{"bob", "missing", "404", "404"},
		{"dave", "missing", "404", "404"},
		{"erin", "missing", "403", "404"},
		{"hank", "missing", "403", "403"},
		{"gina", "missing", "403", "403"},
	} {
		for _, review := range []string{"/approve", "/deny"} {
			h.run(steps{
				{byKey("PUT", tc.user, "/"+tc.request+review), `{}`, tc.byKey},
				{byLogin("PUT", tc.user, "/"+tc.request+review), `{}`, tc.byLogin},
			})
		}
	}
	const aliceAt = "$facts/role_assignments?user=alice&tenant=acme"
	h.run(steps{
		{"GET " + aliceAt, "", list("user=alice role=reviewers tenant=acme")},
		{byKey("PUT", "bob", "/$forReviewers/approve"), "", "501"},
		{byLogin("PUT", "bob", "/$forReviewers/approve"), "", "501"},
		{
			byKey("PUT", "dave", "/$forAuditor/approve"),
			`{"reviewer_comment": "Welcome", "role": "support"}`,
			`200 {"status": "approved", "reviewer_user_id": "$dave", "reviewed_at": "*", ` +
				`"reviewer_comment": "Welcome", "access_request_details": {"role": "$auditor"}}`,
		},
		{
			byLogin("PUT", "dave", "/$forBilling/approve"), `{"role": "support"}`,
			`200 {"status": "approved", "reviewer_user_id": "$dave", "reviewed_at": "*", ` +
				`"reviewer_comment": "-", "access_request_details": {"role": "$billing"}}`,
		},
		{
			"GET " + aliceAt, "", list("user=alice role=reviewers tenant=acme",
				"user=alice role=auditor tenant=acme", "user=alice role=billing tenant=acme"),
		},
	})
	left := slices.DeleteFunc(h.fake.Leftovers(""), func(o string) bool {
		return !strings.HasPrefix(o, "access_requests") && !strings.HasSuffix(o, "/approve")
	})
	if len(left) != 2 || !strings.HasPrefix(left[0], "role_assignments user=alice") {
		t.Errorf("Leftovers reported %q, want the role assignments of the two approvals and no "+
			"access request, which the API cannot delete", left)
	}
	h.file("alice", "billing", "toDeny")
	h.file("alice", "billing", "toDenyToo")
	const denied = `200 {"status": "denied", "reviewer_user_id": "$bob", "reviewed_at": "*", ` +
		`"reviewer_comment": "No"}`
	h.run(steps{
		{byKey("PUT", "bob", "/$toDeny/deny"), `{"reviewer_comment": "No"}`, denied},
		{byLogin("PUT", "bob", "/$toDenyToo/deny"), `{"reviewer_comment": "No"}`, denied},
	})
	for _, review := range []string{"/approve", "/deny"} {
		h.run(steps{
			{
				byKey("PUT", "bob", "/$forAuditor"+review),
				`{}`,
				"403 the access request is approved, not pending",
			},
			{
				byLogin("PUT", "bob", "/$toDeny"+review),
				`{}`,
				"403 the access request is denied, not pending",
			},
		})
	}
}

// TestAccessRequestCancels checks that the user who filed an access request alone cancels it,
// while it is pending, and with an API key not at level 3.
func TestAccessRequestCancels(t *testing.T) {
	h := newAccessRequests(t)
	h.file("alice", "billing", "ofAlice")
	h.file("erin", "billing", "ofErin")
	h.fileInGlobex()
	const canceled = `200 {"status": "canceled"}`
	for _, tc := range []struct{ user, request, byKey, byLogin string }{
		{"bob", "$ofAlice", "403", "403"},
		{"bob", "$ofErin", "403", "403"},
		{"bob", "$inGlobex", "404", "404"},
		{"alice", "missing", "404", "404"},
		{"erin", "missing", "403", "404"},
		{"hank", "missing", "403", "403"},
		{"gina", "missing", "403", "403"},
		{"erin", "$ofErin", "403", canceled},
		{"alice", "$ofAlice", canceled, "403 the request is canceled, not pending"},
		{"alice", "$ofAlice", "403 the request is canceled, not pending", "403"},
	} {
		h.run(steps{
			{byKey("PUT", tc.user, "/"+tc.request+"/cancel"), "", tc.byKey},
			{byLogin("PUT", tc.user, "/"+tc.request+"/cancel"), "", tc.byLogin},
		})
	}
}

// TestAccessRequestUpdates checks the update of an access request by its reviewer: with a login
// who may review it for its role and for the new one, and for no one with an API key.
func TestAccessRequestUpdates(t *testing.T) {
	h := newAccessRequests(t)
	h.file("erin", "billing", "forBilling")
	h.file("erin", "reviewers", "forReviewers")
	h.fileInGlobex()
	before := jsonOf(h.run(steps{{byKey("GET", "bob", "/$forBilling"), "", "200"}}))
	for _, user := range []string{"bob", "dave", "erin", "hank", "gina"} {
		h.run(steps{{
			byKey("PATCH", user, "/$forBilling/reviewer"),
			`{"role": "auditor", "reviewer_comment": "Fits"}`, "403",
		}})
	}
	const billing = "/$forBilling/reviewer"
	h.run(steps{
		{byKey("GET", "bob", "/$forBilling"), "", "200 = " + before},
		{byLogin("PATCH", "dave", "/$forReviewers/reviewer"), `{"role": "auditor"}`, "403"},
		{
			byLogin("GET", "bob", "/$forReviewers"), "",
			`200 {"access_request_details": {"role": "$reviewers"}}`,
		},
		{
			byLogin("PATCH", "alice", billing), `{"role": "auditor", "reviewer_comment": "Fits"}`,
			`200 {"access_request_details": {"role": "$auditor"}, "reviewer_comment": "Fits", ` +
				`"status": "pending"}`,
		},
		{
			byLogin("PATCH", "dave", billing), `{"reviewer_comment": "Still"}`,
			`200 {"access_request_details": {"role": "$auditor"}, "reviewer_comment": "Still"}`,
		},
		{byLogin("PATCH", "bob", billing), `{}`, `200 {"reviewer_comment": "Still"}`},
		{byLogin("PATCH", "dave", billing), `{"role": "reviewers"}`, "403"},
		{byLogin("PATCH", "erin", billing), `{}`, "403"},
		{byLogin("PATCH", "alice", billing), `{"role": "nobody"}`, "404 no role nobody"},
		{byLogin("PATCH", "alice", "/$inGlobex/reviewer"), `{}`, "404"},
		{byLogin("PATCH", "alice", "/missing/reviewer"), `{}`, "404"},
		{byLogin("PATCH", "hank", "/missing/reviewer"), `{}`, "403"},
		{byLogin("PATCH", "alice", billing), "", "501"},
		{byLogin("PUT", "erin", "/$forBilling/cancel"), "", "200"},
		{
			byLogin("PATCH", "alice", billing), `{}`,
			"403 the access request is canceled, not pending",
		},
	})
}

// TestLevelOf checks that levelOf gives the lowest level of a set of roles, whatever the order of
// the levels in the map, which it repeats each case for, and 0 for roles that have none.
func TestLevelOf(t *testing.T) {
	role := func(id string) object { return object{"id": id} }
	config := object{"roles_to_levels": object{
		"LEVEL_1": []any{role("a")},
		"LEVEL_2": []any{role("c")},
		"LEVEL_3": []any{role("b")},
		"LEVEL_x": []any{role("a"), role("z")},
	}}
	for _, tc := range []struct {
		config object
		roles  []string
		want   int
	}{
		{config, []string{"b"}, 3},
		{config, []string{"b", "a"}, 1},
		{config, []string{"b", "c"}, 2},
		{config, []string{"z"}, 0},
		{config, nil, 0},
		{object{}, []string{"a"}, 0},
	} {
		for range 20 {
			if got := levelOf(tc.config, tc.roles); got != tc.want {
				t.Fatalf("levelOf of the roles %v is %d, want %d", tc.roles, got, tc.want)
			}
		}
	}
}
