package fake

import (
	"strings"
	"testing"
)

// requestFacts is the path of the facts of the environment dev of an accessRequestWorld.
const requestFacts = "/v2/facts/proj/dev"

// accessRequestWorld is a harness whose environment dev holds what the access requests act on,
// with the IDs of its roles and its users by their keys.
type accessRequestWorld struct {
	*harness
	roles map[string]string
	users map[string]object
}

// newAccessRequestWorld returns a harness whose environment dev holds the roles reviewers,
// managers, auditor, billing, support and guest; the tenants acme and globex; the users alice and
// bob, with the role reviewers in acme, dave with managers, erin with billing, gina with guest,
// hank with support, and carol with no role, bob with reviewers in globex too; and the config
// approvals of Permit Elements, which gives reviewers LEVEL_1, managers LEVEL_2, auditor and
// billing LEVEL_3, support LEVEL_4, and guest no level. So in acme alice and bob are at level 1,
// dave at 2, erin at 3, hank at 4, and gina at none.
func newAccessRequestWorld(t *testing.T) accessRequestWorld {
	t.Helper()
	h := newHarness(t)
	h.createEnv("dev")
	w := accessRequestWorld{harness: h, roles: map[string]string{}, users: map[string]object{}}
	for _, key := range []string{
		"reviewers", "managers", "auditor", "billing", "support", "guest",
	} {
		role := h.expect(200, "POST", "/v2/schema/proj/dev/roles", `{"key":"`+key+`","name":"`+
			key+`"}`, projectKey)
		w.roles[key] = text(role, "id")
	}
	for _, key := range []string{"acme", "globex"} {
		h.expect(200, "POST", requestFacts+"/tenants", `{"key":"`+key+`","name":"`+key+`"}`,
			projectKey)
	}
	w.users["alice"] = h.expect(200, "POST", requestFacts+"/users", `{"key":"alice",`+
		`"email":"alice@example.com","first_name":"Alice"}`, projectKey)
	for _, key := range []string{"bob", "carol", "dave", "erin", "gina", "hank"} {
		w.users[key] = h.expect(200, "POST", requestFacts+"/users", `{"key":"`+key+`"}`,
			projectKey)
	}
	for _, a := range [][3]string{
		{"alice", "reviewers", "acme"},
		{"bob", "reviewers", "acme"},
		{"dave", "managers", "acme"},
		{"erin", "billing", "acme"},
		{"gina", "guest", "acme"},
		{"hank", "support", "acme"},
		{"bob", "reviewers", "globex"},
	} {
		h.expect(200, "POST", requestFacts+"/role_assignments", `{"user":"`+a[0]+`","role":"`+
			a[1]+`","tenant":"`+a[2]+`"}`, projectKey)
	}
	h.expect(200, "POST", "/v2/elements/proj/dev/config", `{"key":"approvals",`+
		`"name":"Approvals","elements_type":"approval_flow","settings":{},"roles_to_levels":{`+
		`"LEVEL_1":["reviewers"],"LEVEL_2":["managers"],"LEVEL_3":["auditor","billing"],`+
		`"LEVEL_4":["support"]}}`, projectKey)
	return w
}

// requestsPath returns the path of the access requests of user in tenant, through the config
// approvals.
func requestsPath(user, tenant string) string {
	return requestFacts + "/access_requests/approvals/user/" + user + "/tenant/" + tenant
}

// requestPath returns the path of the access request r of acme as user.
func requestPath(user string, r object) string {
	return requestsPath(user, "acme") + "/" + text(r, "id")
}

// requestBody returns the body of a create of an access request in tenant for role, with a
// reason.
func requestBody(tenant, role string) string {
	return `{"access_request_details":{"tenant":"` + tenant + `","role":"` + role + `"},` +
		`"reason":"for ` + role + `"}`
}

// file files an access request of user in acme for role, and returns it.
func (w accessRequestWorld) file(user, role string) object {
	w.t.Helper()
	return w.expect(200, "POST", requestsPath(user, "acme"), requestBody("acme", role),
		projectKey)
}

// TestAccessRequestActors checks whom a request of the access requests acts as: a path with a
// config that the environment does not have gets 404, one with a user or a tenant that it does
// not have 401, and one with a user who has no role in the tenant 401; an update by the reviewer
// gets those of its path too, before the 403 that it gets otherwise.
func TestAccessRequestActors(t *testing.T) {
	w := newAccessRequestWorld(t)
	w.expect(404, "GET", requestFacts+"/access_requests/other/user/alice/tenant/acme", "",
		projectKey)
	w.expect(401, "GET", requestsPath("nobody", "acme"), "", projectKey)
	w.expect(401, "GET", requestsPath("alice", "nowhere"), "", projectKey)
	w.expect(401, "GET", requestsPath("carol", "acme"), "", projectKey)
	w.expect(401, "GET", requestsPath("alice", "globex"), "", projectKey)
	w.expect(404, "PATCH", requestFacts+"/access_requests/other/user/alice/tenant/acme/r1"+
		"/reviewer", `{}`, projectKey)
	w.expect(401, "PATCH", requestsPath("carol", "acme")+"/r1/reviewer", `{}`, projectKey)
}

// TestAccessRequestLists checks the create and the list of the access requests: a user at
// LEVEL_1, at LEVEL_3 and at none files a pending request for a role by its key, while a request
// for another tenant or for a role that the environment does not have gets 403 and 404; a user at
// LEVEL_1 or LEVEL_2 lists every request filed through the config in the tenant, with the email
// address and the name of the user who filed it, and not one of another tenant, and the filters
// status and role keep theirs; a user at LEVEL_3 lists only the user's own; a user at LEVEL_4 or
// at none gets 403; and the filter resource gets 400.
func TestAccessRequestLists(t *testing.T) {
	w := newAccessRequestWorld(t)
	filed := w.file("alice", "auditor")
	details, _ := filed["access_request_details"].(object)
	if text(filed, "id") == "" || filed["status"] != "pending" ||
		filed["type"] != "access_request" || filed["reason"] != "for auditor" ||
		filed["requesting_user_id"] != w.users["alice"]["id"] ||
		details["role"] != w.roles["auditor"] || details["element_config_id"] == "" ||
		filed["created_at"] == "" {
		t.Errorf("the create answered %v, want a pending access request of alice for the role "+
			"auditor (%s), with its reason", filed, w.roles["auditor"])
	}
	byErin := w.file("erin", "billing")
	byGina := w.file("gina", "billing")
	w.expect(403, "POST", requestsPath("alice", "acme"), requestBody("globex", "auditor"),
		projectKey)
	w.expect(404, "POST", requestsPath("alice", "acme"), requestBody("acme", "nobody"),
		projectKey)
	w.expect(200, "POST", requestsPath("bob", "globex"), requestBody("globex", "auditor"),
		projectKey)

	listed := w.expect(200, "GET", requestsPath("bob", "acme"), "", projectKey)
	items, _ := listed["data"].([]any)
	if item, _ := items[0].(object); len(items) != 3 || item["id"] != filed["id"] ||
		item["requesting_user_email"] != "alice@example.com" ||
		item["requesting_user_first_name"] != "Alice" {
		t.Errorf("the list of a user at LEVEL_1 answered %v, want the three requests of acme, "+
			"first %s with the email address and the first name of alice", listed, filed["id"])
	}
	every := []object{filed, byErin, byGina}
	w.expectInvitePage(requestsPath("dave", "acme"), every, 3)
	w.expectInvitePage(requestsPath("bob", "acme")+"?status=pending&role=billing",
		[]object{byErin, byGina}, 2)
	w.expectInvitePage(requestsPath("bob", "acme")+"?role="+w.roles["auditor"],
		[]object{filed}, 1)
	w.expectInvitePage(requestsPath("erin", "acme"), []object{byErin}, 1)
	w.expect(403, "GET", requestsPath("hank", "acme"), "", projectKey)
	w.expect(403, "GET", requestsPath("gina", "acme"), "", projectKey)
	w.expect(400, "GET", requestsPath("bob", "acme")+"?resource=document", "", projectKey)
	if errs := w.tb.take(); len(errs) != 1 || !strings.Contains(errs[0], "resource") {
		t.Errorf("the filter resource reported %q, want one error about it", errs)
	}
}

// TestAccessRequestGets checks the get of an access request: a user at LEVEL_1 gets a request for
// a role at any level, and a user at LEVEL_2 one for a role at a level other than LEVEL_1, while
// a user at LEVEL_2 gets 403 for a request for a role at LEVEL_1, a user at LEVEL_1 or LEVEL_2 403
// for one for a role that the config gives no level, and a user at LEVEL_3 403 for every request,
// the user's own too; an ID that the config and the tenant do not hold gets 404 at LEVEL_1, LEVEL_2
// and LEVEL_3, such as the ID of a request of another tenant, and 403 at LEVEL_4 and at none.
func TestAccessRequestGets(t *testing.T) {
	w := newAccessRequestWorld(t)
	auditor := w.file("alice", "auditor")
	reviewers := w.file("erin", "reviewers")
	guest := w.file("alice", "guest")
	own := w.file("erin", "billing")
	missing := object{"id": "missing"}
	for _, tc := range []struct {
		user    string
		request object
		want    int
	}{
		{"bob", auditor, 200},
		{"bob", reviewers, 200},
		{"dave", auditor, 200},
		{"dave", own, 200},
		{"dave", reviewers, 403},
		{"bob", guest, 403},
		{"dave", guest, 403},
		{"erin", own, 403},
		{"erin", auditor, 403},
		{"hank", auditor, 403},
		{"bob", missing, 404},
		{"dave", missing, 404},
		{"erin", missing, 404},
		{"hank", missing, 403},
		{"gina", missing, 403},
	} {
		got := w.expect(tc.want, "GET", requestPath(tc.user, tc.request), "", projectKey)
		if tc.want == 200 && got["id"] != tc.request["id"] {
			t.Errorf("the get of %s answered %v, want the request %s", tc.user, got,
				tc.request["id"])
		}
	}
	inGlobex := w.expect(200, "POST", requestsPath("bob", "globex"),
		requestBody("globex", "auditor"), projectKey)
	w.expect(404, "GET", requestPath("bob", inGlobex), "", projectKey)
}

// TestAccessRequestReviews checks the approval and the denial of an access request: a user at
// LEVEL_3, LEVEL_4 or none gets 403, an ID that the config and the tenant do not hold too, and a
// user at LEVEL_1 or LEVEL_2 404 for it; a user who filed the request, a user at LEVEL_2 for a
// request for a role at LEVEL_1 and a user at LEVEL_1 for a request for a role that the config
// gives no level get 403; a user at LEVEL_2 approves a request for a role at LEVEL_3, with a role
// in the body that the approval ignores, so that the user who filed it gets the request's role in
// its tenant and not the body's; a user at LEVEL_1 denies a request; a review of a request that is
// no longer pending gets 403; a review without a body is a request that the fake does not
// implement; and the fake reports the role assignment of the approval, and no access request, as
// left over.
func TestAccessRequestReviews(t *testing.T) {
	w := newAccessRequestWorld(t)
	auditor := w.file("alice", "auditor")
	reviewers := w.file("erin", "reviewers")
	guest := w.file("erin", "guest")
	toDeny := w.file("alice", "billing")
	for _, review := range []string{"/approve", "/deny"} {
		for _, user := range []string{"erin", "hank", "gina"} {
			w.expect(403, "PUT", requestsPath(user, "acme")+"/missing"+review, `{}`, projectKey)
			w.expect(403, "PUT", requestPath(user, toDeny)+review, `{}`, projectKey)
		}
		for _, user := range []string{"bob", "dave"} {
			w.expect(404, "PUT", requestsPath(user, "acme")+"/missing"+review, `{}`, projectKey)
		}
		w.expect(403, "PUT", requestPath("alice", auditor)+review, `{}`, projectKey)
		w.expect(403, "PUT", requestPath("dave", reviewers)+review, `{}`, projectKey)
		w.expect(403, "PUT", requestPath("bob", guest)+review, `{}`, projectKey)
	}

	approved := w.expect(200, "PUT", requestPath("dave", auditor)+"/approve",
		`{"reviewer_comment":"Welcome","role":"billing"}`, projectKey)
	details, _ := approved["access_request_details"].(object)
	if approved["status"] != "approved" || approved["reviewer_user_id"] != w.users["dave"]["id"] ||
		approved["reviewer_comment"] != "Welcome" || approved["reviewed_at"] == nil ||
		details["role"] != w.roles["auditor"] {
		t.Errorf("the approval answered %v, want the request for auditor (%s) approved by dave "+
			"with the comment Welcome", approved, w.roles["auditor"])
	}
	assigned := requestFacts + "/role_assignments?user=alice&tenant=acme&role="
	if got := w.list(assigned+"auditor", projectKey); len(got) != 1 {
		t.Errorf("after the approval alice has the role assignments %v of auditor, want one", got)
	}
	if got := w.list(assigned+"billing", projectKey); len(got) != 0 {
		t.Errorf("after the approval alice has the role assignments %v of billing, want none", got)
	}
	denied := w.expect(200, "PUT", requestPath("bob", toDeny)+"/deny",
		`{"reviewer_comment":"Ask your manager"}`, projectKey)
	if denied["status"] != "denied" || denied["reviewer_user_id"] != w.users["bob"]["id"] ||
		denied["reviewer_comment"] != "Ask your manager" {
		t.Errorf("the denial answered %v, want the request denied by bob with its comment",
			denied)
	}
	for _, done := range []object{auditor, toDeny} {
		for _, review := range []string{"/approve", "/deny"} {
			w.expect(403, "PUT", requestPath("bob", done)+review, `{}`, projectKey)
		}
	}
	w.expect(501, "PUT", requestPath("bob", reviewers)+"/approve", "", projectKey)
	w.expectUnsupported("an approval without a body")

	var approvals int
	for _, left := range w.fake.Leftovers("") {
		if strings.HasPrefix(left, "access_requests ") {
			t.Errorf("the fake reports the access request %s as left over", left)
		}
		if strings.HasPrefix(left, "role_assignments ") && strings.HasSuffix(left, "/approve") {
			approvals++
		}
	}
	if approvals != 1 {
		t.Errorf("the fake reports %d role assignments of an approval as left over, want 1",
			approvals)
	}
}

// TestAccessRequestCancels checks the cancel of an access request: the user who filed a pending
// request, at LEVEL_1 or LEVEL_2, cancels it, and a cancel of it after that gets 403; another
// user gets 403, and so does a user at LEVEL_3, LEVEL_4 or none, the user who filed it too, for a
// request or for an ID that the config and the tenant do not hold, for which a user at LEVEL_1
// gets 404.
func TestAccessRequestCancels(t *testing.T) {
	w := newAccessRequestWorld(t)
	byAlice := w.file("alice", "billing")
	byDave := w.file("dave", "billing")
	byErin := w.file("erin", "billing")
	w.expect(403, "PUT", requestPath("bob", byAlice)+"/cancel", "", projectKey)
	w.expect(403, "PUT", requestPath("erin", byErin)+"/cancel", "", projectKey)
	for _, user := range []string{"erin", "hank", "gina"} {
		w.expect(403, "PUT", requestsPath(user, "acme")+"/missing/cancel", "", projectKey)
	}
	w.expect(404, "PUT", requestsPath("alice", "acme")+"/missing/cancel", "", projectKey)
	for user, r := range map[string]object{"alice": byAlice, "dave": byDave} {
		got := w.expect(200, "PUT", requestPath(user, r)+"/cancel", "", projectKey)
		if got["status"] != "canceled" {
			t.Errorf("the cancel of %s answered %v, want the request canceled", user, got)
		}
		w.expect(403, "PUT", requestPath(user, r)+"/cancel", "", projectKey)
	}
	got := w.expect(200, "GET", requestPath("bob", byErin), "", projectKey)
	if got["status"] != "pending" {
		t.Errorf("after the refused cancels the request of erin is %v, want it pending", got)
	}
}

// TestAccessRequestUpdateReviewer checks that an update by the reviewer gets 403 at every level,
// the user's own request too, with a role that the environment does not have and with one that
// it has, and changes nothing: a get shows the request's role, comment and time of its last
// change as they were.
func TestAccessRequestUpdateReviewer(t *testing.T) {
	w := newAccessRequestWorld(t)
	filed := w.file("alice", "billing")
	for _, user := range []string{"alice", "bob", "dave", "erin", "gina", "hank"} {
		for _, body := range []string{
			`{"role":"nobody"}`, `{"role":"auditor","reviewer_comment":"Auditor fits"}`,
		} {
			w.expect(403, "PATCH", requestPath(user, filed)+"/reviewer", body, projectKey)
		}
	}
	got := w.expect(200, "GET", requestPath("bob", filed), "", projectKey)
	details, _ := got["access_request_details"].(object)
	if details["role"] != w.roles["billing"] || got["reviewer_comment"] != nil ||
		got["status"] != "pending" || got["updated_at"] != filed["updated_at"] {
		t.Errorf("after the refused updates the request is %v, want %v unchanged", got, filed)
	}
}

// TestLevelOf checks that levelOf returns the lowest level under which a config of Permit Elements
// lists one of the roles, skips a key that names no level, and returns 0 when no level lists one.
func TestLevelOf(t *testing.T) {
	roles := func(ids ...string) []any {
		var list []any
		for _, id := range ids {
			list = append(list, object{"id": id})
		}
		return list
	}
	config := object{"roles_to_levels": object{
		"LEVEL_1": roles("a"),
		"LEVEL_2": roles("c"),
		"LEVEL_3": roles("b"),
		"LEVEL_x": roles("a", "z"),
	}}
	for _, tc := range []struct {
		roleIDs []string
		want    int
	}{
		{roleIDs: []string{"b"}, want: 3},
		{roleIDs: []string{"b", "a"}, want: 1},
		{roleIDs: []string{"b", "c"}, want: 2},
		{roleIDs: []string{"a"}, want: 1},
		{roleIDs: []string{"z"}, want: 0},
		{roleIDs: nil, want: 0},
	} {
		for range 20 {
			if got := levelOf(config, tc.roleIDs); got != tc.want {
				t.Fatalf("levelOf of the roles %v is %d, want %d", tc.roleIDs, got, tc.want)
			}
		}
	}
	if got := levelOf(object{}, []string{"a"}); got != 0 {
		t.Errorf("levelOf of a config without roles_to_levels is %d, want 0", got)
	}
}
