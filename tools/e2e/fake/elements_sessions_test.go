package fake

import (
	"strings"
	"testing"
)

// The paths of the access requests and of the operation approvals of a login, through the config
// approvals of the environment dev and the config ops.
const (
	sessionRequests = "/v2/elements/proj/dev/config/approvals/access_requests"
	approvals       = "/v2/elements/proj/dev/config/ops/operation_approval"
)

// login logs user in to tenant with envKey, an API key of the environment of both, and returns
// the bearer token of the login.
func (h *harness) login(envKey, user, tenant string) string {
	h.t.Helper()
	got := h.expect(200, "POST", "/v2/auth/elements_login_as", `{"user_id":"`+user+
		`","tenant_id":"`+tenant+`"}`, envKey)
	token := text(got, "element_bearer_token")
	if token == "" {
		h.t.Fatalf("the login of %s in %s answered %v, want a bearer token", user, tenant, got)
	}
	return token
}

// expectPage sends GET to path with token and fails the test unless the reply is 200 with the
// paginated object of data, in order, with total in total_count and the number of data in
// page_count; it returns the items.
func (h *harness) expectPage(path, token string, data []object, total float64) []object {
	h.t.Helper()
	got := h.expect(200, "GET", path, "", token)
	items, _ := got["data"].([]any)
	if len(items) != len(data) || got["total_count"] != total ||
		got["page_count"] != float64(len(data)) {
		h.t.Fatalf("GET %s answered %v; want %d items, %v in total, %d on the page", path, got,
			len(data), total, len(data))
	}
	listed := make([]object, 0, len(items))
	for i, want := range data {
		item, _ := items[i].(object)
		if text(item, "id") != text(want, "id") {
			h.t.Errorf("GET %s answered the item %v at %d, want %v", path, item, i, want)
		}
		listed = append(listed, item)
	}
	return listed
}

// sessionWorld is an accessRequestWorld with the bearer tokens of logins in acme by their users,
// and of bob in globex.
type sessionWorld struct {
	accessRequestWorld
	tokens   map[string]string
	bobInGlx string
}

// newSessionWorld returns a sessionWorld whose users, but carol, are logged in to acme.
func newSessionWorld(t *testing.T) sessionWorld {
	t.Helper()
	w := sessionWorld{accessRequestWorld: newAccessRequestWorld(t), tokens: map[string]string{}}
	secret := w.expect(200, "GET", "/v2/api-key/proj/dev", "", projectKey)
	envKey := text(secret, "secret")
	for _, user := range []string{"alice", "bob", "dave", "erin", "gina", "hank"} {
		w.tokens[user] = w.login(envKey, user, "acme")
	}
	w.bobInGlx = w.login(envKey, "bob", "globex")
	return w
}

// fileAs files an access request of the login of user in acme for role, and returns it.
func (w sessionWorld) fileAs(user, role string) object {
	w.t.Helper()
	return w.expect(200, "POST", sessionRequests, requestBody("acme", role), w.tokens[user])
}

// sessionRequest returns the path of the access request r of a login, with suffix.
func sessionRequest(r object, suffix string) string {
	return sessionRequests + "/" + text(r, "id") + suffix
}

// TestElementsSessionAccess checks the tokens of the routes of a login: the bearer token of a
// login reaches them, and a request of the scope of its environment only, while an API key gets
// 403 there, and a token that the fake did not issue 401, as does the bearer token of a login on
// a route of an API key; a config that the environment does not have gets 404.
func TestElementsSessionAccess(t *testing.T) {
	w := newSessionWorld(t)
	_, prodKey := w.createEnv("prod")
	envKey := text(w.expect(200, "GET", "/v2/api-key/proj/dev", "", projectKey), "secret")
	alice := w.tokens["alice"]
	for _, tc := range []struct {
		method, path, key string
		want              int
	}{
		{"GET", sessionRequests, alice, 200},
		{"GET", approvals, alice, 404},
		{"GET", sessionRequests, projectKey, 403},
		{"GET", sessionRequests, envKey, 403},
		{"GET", approvals, envKey, 403},
		{"GET", sessionRequests, prodKey, 403},
		{"GET", sessionRequests, "fake-elements-bearer-unknown", 401},
		{"GET", sessionRequests, "", 401},
		{"GET", requestFacts + "/users", alice, 401},
		{"GET", "/v2/elements/proj/prod/config/approvals/access_requests", alice, 403},
		{"GET", "/v2/elements/proj/dev/config/other/access_requests", alice, 404},
		{"GET", "/v2/elements/proj/dev/config/other/operation_approval", alice, 404},
	} {
		if status, reply := w.do(tc.method, tc.path, "", tc.key); status != tc.want {
			t.Errorf("%s %s with %q answered %d %v, want %d", tc.method, tc.path, tc.key,
				status, reply, tc.want)
		}
	}
	if body := w.expect(403, "GET", sessionRequests, "", envKey); !strings.Contains(
		text(body, "message"), "login of Permit Elements") {
		t.Errorf("the reply to an API key on a route of a login is %v, want that it needs a "+
			"login", body)
	}
}

// TestElementsSessionAccessRequestLists checks the create and the list of the access requests of
// a login: a user at any level files a pending request in the tenant of the login, through the
// config of the path, while a request for another tenant or for a role that the environment does
// not have gets 403 and 404, and a create without a body is a request that the fake does not
// implement; a user at LEVEL_1 or LEVEL_2 lists every request of the tenant of the login, those
// filed with an API key too, and none of another tenant, a user at LEVEL_3 only the user's own,
// and a user at LEVEL_4 or none gets 403; the filters status, role and tenant keep theirs, and the
// filter tenant none for another tenant, and the filter resource gets 400.
func TestElementsSessionAccessRequestLists(t *testing.T) {
	w := newSessionWorld(t)
	byErin := w.fileAs("erin", "billing")
	details, _ := byErin["access_request_details"].(object)
	config := w.expect(200, "GET", "/v2/elements/proj/dev/config/approvals", "", projectKey)
	acme := w.expect(200, "GET", requestFacts+"/tenants/acme", "", projectKey)
	if byErin["status"] != "pending" || byErin["type"] != "access_request" ||
		byErin["requesting_user_id"] != w.users["erin"]["id"] ||
		details["role"] != w.roles["billing"] || details["tenant"] != acme["id"] ||
		details["element_config_id"] != config["id"] || byErin["reason"] != "for billing" {
		t.Errorf("the create of erin answered %v, want a pending request of erin for billing "+
			"in acme through the config approvals", byErin)
	}
	byGina := w.fileAs("gina", "auditor")
	byKey := w.file("alice", "auditor")
	inGlobex := w.expect(200, "POST", sessionRequests, requestBody("globex", "billing"),
		w.bobInGlx)
	w.expect(403, "POST", sessionRequests, requestBody("globex", "auditor"), w.tokens["alice"])
	w.expect(404, "POST", sessionRequests, requestBody("acme", "nobody"), w.tokens["alice"])
	w.expect(501, "POST", sessionRequests, "", w.tokens["alice"])
	w.expectUnsupported("a create without a body")

	every := []object{byErin, byGina, byKey}
	items := w.expectPage(sessionRequests, w.tokens["alice"], every, 3)
	if items[2]["requesting_user_email"] != "alice@example.com" {
		t.Errorf("the list answered %v, want the email address of alice", items[2])
	}
	w.expectPage(sessionRequests, w.tokens["dave"], every, 3)
	w.expectPage(sessionRequests, w.tokens["erin"], []object{byErin}, 1)
	w.expectPage(sessionRequests, w.bobInGlx, []object{inGlobex}, 1)
	w.expect(403, "GET", sessionRequests, "", w.tokens["hank"])
	w.expect(403, "GET", sessionRequests, "", w.tokens["gina"])
	for query, want := range map[string][]object{
		"?tenant=globex":                       {},
		"?tenant=" + text(acme, "id"):          {byErin, byGina, byKey},
		"?tenant=nowhere":                      {},
		"?status=pending&role=billing":         {byErin},
		"?role=" + w.roles["auditor"]:          {byGina, byKey},
		"?status=approved":                     {},
		"?tenant=acme&role=auditor&per_page=1": {byGina},
	} {
		total := float64(len(want))
		if strings.HasSuffix(query, "per_page=1") {
			total = 2
		}
		w.expectPage(sessionRequests+query, w.tokens["bob"], want, total)
	}
	w.expect(400, "GET", sessionRequests+"?resource=document", "", w.tokens["bob"])
	if errs := w.tb.take(); len(errs) != 1 || !strings.Contains(errs[0], "resource") {
		t.Errorf("the filter resource reported %q, want one error about it", errs)
	}
}

// TestElementsSessionAccessRequestGets checks the get of an access request of a login: a user at
// LEVEL_1 gets a request for a role at any level, and a user at LEVEL_2 one for a role at a level
// other than LEVEL_1, while a user at LEVEL_2 gets 403 for a request for a role at LEVEL_1, a user
// at LEVEL_1 403 for one for a role that the config gives no level, and a user at LEVEL_3 403 for
// every request, the user's own too; a request of another tenant, and an ID that the environment
// does not hold, get 404 at LEVEL_1, LEVEL_2 and LEVEL_3, and 403 at LEVEL_4 and none, while a
// login of the request's tenant gets it.
func TestElementsSessionAccessRequestGets(t *testing.T) {
	w := newSessionWorld(t)
	auditor := w.fileAs("alice", "auditor")
	reviewers := w.fileAs("erin", "reviewers")
	guest := w.fileAs("alice", "guest")
	inGlobex := w.expect(200, "POST", sessionRequests, requestBody("globex", "billing"),
		w.bobInGlx)
	missing := object{"id": "missing"}
	for _, tc := range []struct {
		user    string
		request object
		want    int
	}{
		{"bob", auditor, 200},
		{"bob", reviewers, 200},
		{"alice", inGlobex, 404},
		{"dave", auditor, 200},
		{"dave", reviewers, 403},
		{"bob", guest, 403},
		{"erin", reviewers, 403},
		{"erin", auditor, 403},
		{"hank", auditor, 403},
		{"bob", missing, 404},
		{"dave", missing, 404},
		{"erin", missing, 404},
		{"hank", missing, 403},
		{"gina", missing, 403},
	} {
		got := w.expect(tc.want, "GET", sessionRequest(tc.request, ""), "", w.tokens[tc.user])
		if tc.want == 200 && got["id"] != tc.request["id"] {
			t.Errorf("the get of %s answered %v, want the request %s", tc.user, got,
				tc.request["id"])
		}
	}
	if got := w.expect(200, "GET", sessionRequest(inGlobex, ""), "", w.bobInGlx); got["id"] !=
		inGlobex["id"] {
		t.Errorf("the get of bob in globex answered %v, want the request %s", got,
			inGlobex["id"])
	}
}

// TestElementsSessionAccessRequestReviews checks the approval and the denial of an access request
// of a login: a user at LEVEL_4 or none gets 403, for an ID that the environment does not hold
// too, for which a user at LEVEL_1, LEVEL_2 or LEVEL_3 gets 404; a user at LEVEL_3, the user who
// filed the request, a user at LEVEL_2 for a request for a role at LEVEL_1 and a user at LEVEL_1
// for one for a role that the config gives no level get 403; a user at LEVEL_2 approves a request
// for a role at LEVEL_3, which assigns its role to the user who filed it in its tenant and not the
// role of the body, while a user at LEVEL_1 in acme gets 404 for an approval and a denial of a
// request of globex, which assign nothing; a user at LEVEL_1 denies a request; a review of a
// request that is no longer pending gets 403; and a review without a body is a request that the
// fake does not implement.
func TestElementsSessionAccessRequestReviews(t *testing.T) {
	w := newSessionWorld(t)
	auditor := w.fileAs("alice", "auditor")
	reviewers := w.fileAs("erin", "reviewers")
	guest := w.fileAs("erin", "guest")
	toDeny := w.fileAs("alice", "billing")
	inGlobex := w.expect(200, "POST", sessionRequests, requestBody("globex", "billing"),
		w.bobInGlx)
	missing := object{"id": "missing"}
	for _, review := range []string{"/approve", "/deny"} {
		for _, user := range []string{"hank", "gina"} {
			w.expect(403, "PUT", sessionRequest(missing, review), `{}`, w.tokens[user])
		}
		for _, user := range []string{"bob", "dave", "erin"} {
			w.expect(404, "PUT", sessionRequest(missing, review), `{}`, w.tokens[user])
		}
		w.expect(403, "PUT", sessionRequest(toDeny, review), `{}`, w.tokens["erin"])
		w.expect(403, "PUT", sessionRequest(auditor, review), `{}`, w.tokens["alice"])
		w.expect(403, "PUT", sessionRequest(reviewers, review), `{}`, w.tokens["dave"])
		w.expect(403, "PUT", sessionRequest(guest, review), `{}`, w.tokens["bob"])
	}
	approved := w.expect(200, "PUT", sessionRequest(auditor, "/approve"),
		`{"reviewer_comment":"Welcome","role":"billing"}`, w.tokens["dave"])
	if approved["status"] != "approved" || approved["reviewer_user_id"] != w.users["dave"]["id"] ||
		approved["reviewer_comment"] != "Welcome" || approved["reviewed_at"] == nil {
		t.Errorf("the approval answered %v, want the request approved by dave with the comment "+
			"Welcome", approved)
	}
	assigned := requestFacts + "/role_assignments?user=alice&tenant=acme&role="
	if got := w.list(assigned+"auditor", projectKey); len(got) != 1 {
		t.Errorf("after the approval alice has the role assignments %v of auditor, want one", got)
	}
	if got := w.list(assigned+"billing", projectKey); len(got) != 0 {
		t.Errorf("after the approval alice has the role assignments %v of billing, want none", got)
	}
	for _, review := range []string{"/approve", "/deny"} {
		w.expect(404, "PUT", sessionRequest(inGlobex, review), `{}`, w.tokens["alice"])
	}
	inGlx := requestFacts + "/role_assignments?user=bob&tenant=globex&role=billing"
	if got := w.list(inGlx, projectKey); len(got) != 0 {
		t.Errorf("after a review from acme bob has the role assignments %v of billing in "+
			"globex, want none", got)
	}
	denied := w.expect(200, "PUT", sessionRequest(toDeny, "/deny"),
		`{"reviewer_comment":"Ask your manager"}`, w.tokens["bob"])
	if denied["status"] != "denied" || denied["reviewer_user_id"] != w.users["bob"]["id"] {
		t.Errorf("the denial answered %v, want the request denied by bob", denied)
	}
	for _, done := range []object{auditor, toDeny} {
		for _, review := range []string{"/approve", "/deny"} {
			w.expect(403, "PUT", sessionRequest(done, review), `{}`, w.tokens["bob"])
		}
	}
	w.expect(501, "PUT", sessionRequest(reviewers, "/approve"), "", w.tokens["bob"])
	w.expectUnsupported("an approval without a body")
}

// TestElementsSessionAccessRequestCancels checks the cancel of an access request of a login: the
// user who filed a pending request cancels it, at LEVEL_3 too, and a cancel of it after that gets
// 403; another user gets 403; the user who filed a request in another tenant gets 404 from a login
// of acme; an ID that the environment does not hold gets 404 at LEVEL_3, and 403 at LEVEL_4 and
// none.
func TestElementsSessionAccessRequestCancels(t *testing.T) {
	w := newSessionWorld(t)
	byErin := w.fileAs("erin", "billing")
	byAlice := w.fileAs("alice", "billing")
	inGlobex := w.expect(200, "POST", sessionRequests, requestBody("globex", "billing"),
		w.bobInGlx)
	w.expect(403, "PUT", sessionRequest(byAlice, "/cancel"), "", w.tokens["bob"])
	w.expect(404, "PUT", sessionRequest(inGlobex, "/cancel"), "", w.tokens["bob"])
	w.expect(404, "PUT", sessionRequest(object{"id": "missing"}, "/cancel"), "",
		w.tokens["erin"])
	for _, user := range []string{"hank", "gina"} {
		w.expect(403, "PUT", sessionRequest(object{"id": "missing"}, "/cancel"), "",
			w.tokens[user])
	}
	got := w.expect(200, "PUT", sessionRequest(byErin, "/cancel"), "", w.tokens["erin"])
	if got["status"] != "canceled" {
		t.Errorf("the cancel of erin answered %v, want the request canceled", got)
	}
	w.expect(403, "PUT", sessionRequest(byErin, "/cancel"), "", w.tokens["erin"])
}

// TestElementsSessionAccessRequestUpdates checks the update by the reviewer of an access request
// of a login: a user at LEVEL_1 moves a pending request to the role of the body, by its key, with
// a comment, and a later update with a comment alone keeps that role, and one without a comment
// keeps the comment; a user at LEVEL_2 updates a request for a role at LEVEL_3 but gets 403 for a
// move to a role at LEVEL_1, and for a move of a request for a role at LEVEL_1 to one at LEVEL_3,
// which leaves it unchanged; a role that the environment does not have gets 404, and so do an ID
// that it does not hold, which gets 403 at LEVEL_4, and a request of another tenant; a user at
// LEVEL_3 gets 403; an update of a request that is no longer pending gets 403; and an update
// without a body is a request that the fake does not implement.
func TestElementsSessionAccessRequestUpdates(t *testing.T) {
	w := newSessionWorld(t)
	filed := w.fileAs("erin", "billing")
	path := sessionRequest(filed, "/reviewer")
	forReviewers := w.fileAs("erin", "reviewers")
	w.expect(403, "PATCH", sessionRequest(forReviewers, "/reviewer"), `{"role":"auditor"}`,
		w.tokens["dave"])
	got := w.expect(200, "GET", sessionRequest(forReviewers, ""), "", w.tokens["alice"])
	details, _ := got["access_request_details"].(object)
	if details["role"] != w.roles["reviewers"] {
		t.Errorf("after a refused update the request is %v, want it for reviewers", got)
	}
	inGlobex := w.expect(200, "POST", sessionRequests, requestBody("globex", "billing"),
		w.bobInGlx)
	w.expect(404, "PATCH", sessionRequest(inGlobex, "/reviewer"), `{}`, w.tokens["alice"])
	moved := w.expect(200, "PATCH", path, `{"role":"auditor","reviewer_comment":"Auditor fits"}`,
		w.tokens["alice"])
	details, _ = moved["access_request_details"].(object)
	if details["role"] != w.roles["auditor"] || moved["reviewer_comment"] != "Auditor fits" ||
		moved["status"] != "pending" {
		t.Errorf("the update answered %v, want the request pending for auditor with the comment",
			moved)
	}
	commented := w.expect(200, "PATCH", path, `{"reviewer_comment":"Still auditor"}`,
		w.tokens["dave"])
	details, _ = commented["access_request_details"].(object)
	if details["role"] != w.roles["auditor"] || commented["reviewer_comment"] != "Still auditor" {
		t.Errorf("the update with a comment alone answered %v, want the role auditor kept",
			commented)
	}
	kept := w.expect(200, "PATCH", path, `{}`, w.tokens["bob"])
	if kept["reviewer_comment"] != "Still auditor" {
		t.Errorf("the update without a comment answered %v, want the comment kept", kept)
	}
	w.expect(403, "PATCH", path, `{"role":"reviewers"}`, w.tokens["dave"])
	w.expect(404, "PATCH", path, `{"role":"nobody"}`, w.tokens["alice"])
	w.expect(403, "PATCH", path, `{}`, w.tokens["erin"])
	w.expect(404, "PATCH", sessionRequest(object{"id": "missing"}, "/reviewer"), `{}`,
		w.tokens["alice"])
	w.expect(403, "PATCH", sessionRequest(object{"id": "missing"}, "/reviewer"), `{}`,
		w.tokens["hank"])
	w.expect(501, "PATCH", path, "", w.tokens["alice"])
	w.expectUnsupported("an update without a body")
	w.expect(200, "PUT", sessionRequest(filed, "/cancel"), "", w.tokens["erin"])
	w.expect(403, "PATCH", path, `{}`, w.tokens["alice"])
}

// approvalWorld is a harness whose environment dev holds what the operation approvals act on,
// with the bearer tokens of the logins of its users by their keys, and the objects of its users
// and its resource instances by their keys.
type approvalWorld struct {
	*harness
	tokens, inGlobex map[string]string
	users, instances map[string]object
}

// newApprovalWorld returns an approvalWorld whose environment dev holds the resources doc, file
// and note; the role _Reviewer_ of doc, which grants review, doc:approve and deny, and its role
// _Approved_; the role _Reviewer_ of file, which grants review and deny; the role _Reviewer_ of
// note, which grants review and approve; the role member; the tenants acme and globex; the
// instances doc:readme, doc:other, file:f1 and note:n1 of acme and doc:g1 of globex; the users
// alice, bob and carol, with member in acme, bob with _Reviewer_ on doc:readme, file:f1 and
// note:n1 in acme, dan and erin, with member in globex, dan with _Reviewer_ on doc:g1 there; and
// the config ops of Permit Elements of the type operation_approval. Each user is logged in to
// the tenant of the user's member role.
func newApprovalWorld(t *testing.T) approvalWorld {
	t.Helper()
	h := newHarness(t)
	_, envKey := h.createEnv("dev")
	w := approvalWorld{
		harness: h, tokens: map[string]string{}, inGlobex: map[string]string{},
		users: map[string]object{}, instances: map[string]object{},
	}
	const schema = "/v2/schema/proj/dev"
	for resource, roles := range map[string]map[string]string{
		"doc":  {reviewerRole: `["review","doc:approve","deny"]`, approvedRole: `["operate"]`},
		"file": {reviewerRole: `["review","deny"]`},
		"note": {reviewerRole: `["review","approve"]`},
	} {
		h.expect(200, "POST", schema+"/resources", `{"key":"`+resource+`","name":"`+resource+
			`","actions":{}}`, projectKey)
		for key, permissions := range roles {
			h.expect(200, "POST", schema+"/resources/"+resource+"/roles", `{"key":"`+key+
				`","name":"`+key+`","permissions":`+permissions+`}`, projectKey)
		}
	}
	h.expect(200, "POST", schema+"/roles", `{"key":"member","name":"member"}`, projectKey)
	for _, key := range []string{"acme", "globex"} {
		h.expect(200, "POST", requestFacts+"/tenants", `{"key":"`+key+`","name":"`+key+`"}`,
			projectKey)
	}
	for _, i := range [][3]string{
		{"doc", "readme", "acme"},
		{"doc", "other", "acme"},
		{"file", "f1", "acme"},
		{"note", "n1", "acme"},
		{"doc", "g1", "globex"},
	} {
		w.instances[i[1]] = h.expect(200, "POST", requestFacts+"/resource_instances",
			`{"resource":"`+i[0]+`","key":"`+i[1]+`","tenant":"`+i[2]+`"}`, projectKey)
	}
	w.users["alice"] = h.expect(200, "POST", requestFacts+"/users", `{"key":"alice",`+
		`"email":"alice@example.com","first_name":"Alice"}`, projectKey)
	for _, key := range []string{"bob", "carol", "dan", "erin"} {
		w.users[key] = h.expect(200, "POST", requestFacts+"/users", `{"key":"`+key+`"}`,
			projectKey)
	}
	for _, a := range [][4]string{
		{"alice", "member", "acme"},
		{"bob", "member", "acme"},
		{"carol", "member", "acme"},
		{"dan", "member", "globex"},
		{"erin", "member", "globex"},
		{"bob", reviewerRole, "acme", "doc:readme"},
		{"bob", reviewerRole, "acme", "file:f1"},
		{"bob", reviewerRole, "acme", "note:n1"},
		{"dan", reviewerRole, "globex", "doc:g1"},
	} {
		body := `{"user":"` + a[0] + `","role":"` + a[1] + `","tenant":"` + a[2] + `"`
		if a[3] != "" {
			body += `,"resource_instance":"` + a[3] + `"`
		}
		h.expect(200, "POST", requestFacts+"/role_assignments", body+"}", projectKey)
	}
	h.expect(200, "POST", "/v2/elements/proj/dev/config", `{"key":"ops","name":"Ops",`+
		`"elements_type":"operation_approval","settings":{"resource":"doc"},`+
		`"roles_to_levels":{}}`, projectKey)
	for _, user := range []string{"alice", "bob", "carol"} {
		w.tokens[user] = h.login(envKey, user, "acme")
	}
	for _, user := range []string{"dan", "erin"} {
		w.tokens[user] = h.login(envKey, user, "globex")
	}
	return w
}

// approvalBody returns the body of a create of an operation approval on instance of resource in
// tenant, with a reason.
func approvalBody(tenant, resource, instance string) string {
	return `{"access_request_details":{"tenant":"` + tenant + `","resource":"` + resource +
		`","resource_instance":"` + instance + `"},"reason":"for ` + instance + `"}`
}

// fileAs files an operation approval of the login of user on the instance key of resource in
// tenant, and returns it.
func (w approvalWorld) fileAs(user, tenant, resource, key string) object {
	w.t.Helper()
	return w.expect(200, "POST", approvals, approvalBody(tenant, resource, key), w.tokens[user])
}

// approval returns the path of the operation approval a, with suffix.
func approval(a object, suffix string) string {
	return approvals + "/" + text(a, "id") + suffix
}

// TestOperationApprovalCreates checks the create of an operation approval: the user of a login
// files a pending approval on an instance by its key, its ID or its identifier, through the config
// of the path, with its reason, in the tenant of the body, the tenant of the login, while a body
// with another tenant gets 403; a resource or a tenant that the environment does not have gets
// 404; an instance that it does not have, or none, and a create without a body are requests that
// the fake does not implement.
func TestOperationApprovalCreates(t *testing.T) {
	w := newApprovalWorld(t)
	filed := w.fileAs("alice", "acme", "doc", "readme")
	details, _ := filed["access_request_details"].(object)
	config := w.expect(200, "GET", "/v2/elements/proj/dev/config/ops", "", projectKey)
	doc := w.expect(200, "GET", "/v2/schema/proj/dev/resources/doc", "", projectKey)
	acme := w.expect(200, "GET", requestFacts+"/tenants/acme", "", projectKey)
	if filed["status"] != "pending" || filed["type"] != "operation_approval" ||
		filed["reason"] != "for readme" || filed["requesting_user_id"] != w.users["alice"]["id"] ||
		details["tenant"] != acme["id"] || details["resource"] != doc["id"] ||
		details["resource_instance"] != w.instances["readme"]["id"] ||
		details["element_config_id"] != config["id"] || filed["created_at"] == "" {
		t.Errorf("the create answered %v, want a pending approval of alice on doc:readme in "+
			"acme through the config ops", filed)
	}
	for _, ident := range []string{text(w.instances["readme"], "id"), "doc:readme"} {
		got := w.fileAs("alice", "acme", "doc", ident)
		gotDetails, _ := got["access_request_details"].(object)
		if gotDetails["resource_instance"] != w.instances["readme"]["id"] {
			t.Errorf("the create on %s answered %v, want the instance doc:readme", ident, got)
		}
	}
	w.expect(403, "POST", approvals, approvalBody("globex", "doc", "g1"), w.tokens["alice"])
	w.expect(404, "POST", approvals, approvalBody("acme", "nothing", "readme"), w.tokens["alice"])
	w.expect(404, "POST", approvals, approvalBody("nowhere", "doc", "readme"), w.tokens["alice"])
	for _, body := range []string{
		approvalBody("acme", "doc", "missing"), approvalBody("acme", "doc", ""), "",
	} {
		w.expect(501, "POST", approvals, body, w.tokens["alice"])
		w.expectUnsupported("the create " + body)
	}
}

// TestOperationApprovalLists checks the list of the operation approvals: it answers the approvals
// of the tenant of the login that the filters keep, with only those of the page that the user may
// review in data, none on a page of approvals that the user may not review, each with the email
// address and the name of the user who filed it and the keys of its resource and of its instance,
// and all that the filters keep in total_count; the filters status, resource and resource_instance
// keep theirs, by a key or an ID, and none for a resource or an instance that the environment does
// not have.
func TestOperationApprovalLists(t *testing.T) {
	w := newApprovalWorld(t)
	readme := w.fileAs("alice", "acme", "doc", "readme")
	w.fileAs("alice", "acme", "doc", "other")
	f1 := w.fileAs("alice", "acme", "file", "f1")
	g1 := w.fileAs("erin", "globex", "doc", "g1")
	items := w.expectPage(approvals, w.tokens["bob"], []object{readme, f1}, 3)
	if items[0]["requesting_user_email"] != "alice@example.com" ||
		items[0]["requesting_user_first_name"] != "Alice" || items[0]["resource_key"] != "doc" ||
		items[0]["resource_instance_key"] != "readme" || items[1]["resource_key"] != "file" ||
		items[1]["resource_instance_key"] != "f1" {
		t.Errorf("the list answered %v, want the requester and the keys of each", items)
	}
	w.expectPage(approvals, w.tokens["carol"], []object{}, 3)
	w.expectPage(approvals, w.tokens["dan"], []object{g1}, 1)
	doc := w.expect(200, "GET", "/v2/schema/proj/dev/resources/doc", "", projectKey)
	for query, tc := range map[string]struct {
		data  []object
		total float64
	}{
		"?status=pending":              {[]object{readme, f1}, 3},
		"?status=canceled":             {[]object{}, 0},
		"?resource=doc":                {[]object{readme}, 2},
		"?resource=" + text(doc, "id"): {[]object{readme}, 2},
		"?resource=file":               {[]object{f1}, 1},
		"?resource=nothing":            {[]object{}, 0},
		"?resource_instance=readme":    {[]object{readme}, 1},
		"?resource_instance=" + text(w.instances["f1"], "id"): {[]object{f1}, 1},
		"?resource_instance=nothing":                          {[]object{}, 0},
		"?per_page=2":                                         {[]object{readme}, 3},
		"?per_page=1&page=2":                                  {[]object{}, 3},
		"?resource=doc&resource_instance=other":               {[]object{}, 1},
	} {
		w.expectPage(approvals+query, w.tokens["bob"], tc.data, tc.total)
	}
}

// TestOperationApprovalGets checks the get of an operation approval: the user who filed it and a
// user who may review it in its tenant get it, while another user and a reviewer of another
// instance get 403; an approval of another tenant, and an ID that the environment does not hold,
// get 404.
func TestOperationApprovalGets(t *testing.T) {
	w := newApprovalWorld(t)
	readme := w.fileAs("alice", "acme", "doc", "readme")
	other := w.fileAs("alice", "acme", "doc", "other")
	g1 := w.fileAs("erin", "globex", "doc", "g1")
	for _, tc := range []struct {
		user     string
		approval object
		want     int
	}{
		{"alice", readme, 200},
		{"bob", readme, 200},
		{"carol", readme, 403},
		{"bob", other, 403},
		{"alice", other, 200},
		{"dan", g1, 200},
		{"bob", g1, 404},
		{"bob", object{"id": "missing"}, 404},
	} {
		got := w.expect(tc.want, "GET", approval(tc.approval, ""), "", w.tokens[tc.user])
		if tc.want == 200 && got["id"] != tc.approval["id"] {
			t.Errorf("the get of %s answered %v, want the approval %s", tc.user, got,
				tc.approval["id"])
		}
	}
}

// TestOperationApprovalReviews checks the approval and the denial of an operation approval: a
// reviewer approves a pending approval with a comment, which sets the reviewer and no time of the
// review, and assigns _Approved_ on the instance to the user who filed it in its tenant, and
// denies one, of a reviewer role that grants deny without approve, which gets 403 for an approval;
// a reviewer in another tenant decides an approval of that tenant, which a reviewer in acme gets
// 404 for; the user who filed an approval, a user who may not review it and a reviewer of another
// instance get 403, and so does a decision of an approval that is no longer pending; an approval
// of a resource without the role _Approved_ gets 404, and one whose requester has no role in its
// tenant any more 403, and neither changes it; an ID that the environment does not hold gets 404,
// and a decision without a body is a request that the fake does not implement.
func TestOperationApprovalReviews(t *testing.T) {
	w := newApprovalWorld(t)
	readme := w.fileAs("alice", "acme", "doc", "readme")
	other := w.fileAs("alice", "acme", "doc", "other")
	f1 := w.fileAs("alice", "acme", "file", "f1")
	n1 := w.fileAs("alice", "acme", "note", "n1")
	ownByBob := w.fileAs("bob", "acme", "doc", "readme")
	byCarol := w.fileAs("carol", "acme", "doc", "readme")
	g1 := w.fileAs("erin", "globex", "doc", "g1")
	for _, decision := range []string{"/approve", "/deny"} {
		w.expect(403, "PUT", approval(ownByBob, decision), `{}`, w.tokens["bob"])
		w.expect(403, "PUT", approval(readme, decision), `{}`, w.tokens["carol"])
		w.expect(403, "PUT", approval(other, decision), `{}`, w.tokens["bob"])
		w.expect(404, "PUT", approval(g1, decision), `{}`, w.tokens["bob"])
		w.expect(404, "PUT", approval(object{"id": "missing"}, decision), `{}`, w.tokens["bob"])
	}
	w.expect(403, "PUT", approval(f1, "/approve"), `{}`, w.tokens["bob"])
	w.expect(404, "PUT", approval(n1, "/approve"), `{"reviewer_comment":"no"}`, w.tokens["bob"])
	w.expect(204, "DELETE", requestFacts+"/role_assignments",
		`{"user":"carol","role":"member","tenant":"acme"}`, projectKey)
	w.expect(403, "PUT", approval(byCarol, "/approve"), `{"reviewer_comment":"no"}`,
		w.tokens["bob"])
	for _, untouched := range []object{n1, byCarol} {
		got := w.expect(200, "GET", approval(untouched, ""), "", w.tokens["bob"])
		if got["status"] != "pending" || got["reviewer_comment"] != nil {
			t.Errorf("after a refused approval the approval is %v, want it unchanged", got)
		}
	}

	approved := w.expect(200, "PUT", approval(readme, "/approve"),
		`{"reviewer_comment":"Go ahead"}`, w.tokens["bob"])
	if approved["status"] != "approved" || approved["reviewer_user_id"] != w.users["bob"]["id"] ||
		approved["reviewer_comment"] != "Go ahead" || approved["reviewed_at"] != nil {
		t.Errorf("the approval answered %v, want it approved by bob with the comment, without "+
			"a time of the review", approved)
	}
	assigned := requestFacts + "/role_assignments?user=alice&tenant=acme&role=" + approvedRole +
		"&resource_instance=doc:readme"
	if got := w.list(assigned, projectKey); len(got) != 1 {
		t.Errorf("after the approval alice has the role assignments %v of %s, want one", got,
			approvedRole)
	}
	denied := w.expect(200, "PUT", approval(f1, "/deny"), `{}`, w.tokens["bob"])
	if denied["status"] != "denied" || denied["reviewer_user_id"] != w.users["bob"]["id"] ||
		denied["reviewer_comment"] != nil {
		t.Errorf("the denial answered %v, want it denied by bob without a comment", denied)
	}
	w.expect(200, "PUT", approval(g1, "/approve"), `{}`, w.tokens["dan"])
	inGlobex := requestFacts + "/role_assignments?user=erin&tenant=globex&role=" + approvedRole
	if got := w.list(inGlobex, projectKey); len(got) != 1 {
		t.Errorf("after the approval in globex erin has the role assignments %v, want one", got)
	}
	for _, done := range []object{readme, f1} {
		for _, decision := range []string{"/approve", "/deny"} {
			w.expect(403, "PUT", approval(done, decision), `{}`, w.tokens["bob"])
		}
	}
	w.expect(501, "PUT", approval(n1, "/deny"), "", w.tokens["bob"])
	w.expectUnsupported("a denial without a body")
	for _, left := range w.fake.Leftovers("") {
		if strings.HasPrefix(left, "operation_approvals ") {
			t.Errorf("the fake reports the operation approval %s as left over", left)
		}
	}
}

// TestOperationApprovalUpdates checks the update by the reviewer of an operation approval: a
// reviewer sets the comment of a pending approval, and an update without a comment keeps it; a
// user who may not review it gets 403, and so does an update of an approval that is no longer
// pending; an approval of another tenant and an ID that the environment does not hold get 404,
// and an update without a body is a request that the fake does not implement.
func TestOperationApprovalUpdates(t *testing.T) {
	w := newApprovalWorld(t)
	readme := w.fileAs("alice", "acme", "doc", "readme")
	path := approval(readme, "/reviewer")
	g1 := w.fileAs("erin", "globex", "doc", "g1")
	w.expect(404, "PATCH", approval(g1, "/reviewer"), `{}`, w.tokens["bob"])
	got := w.expect(200, "PATCH", path, `{"reviewer_comment":"Looking"}`, w.tokens["bob"])
	if got["reviewer_comment"] != "Looking" || got["status"] != "pending" {
		t.Errorf("the update answered %v, want the approval pending with the comment", got)
	}
	got = w.expect(200, "PATCH", path, `{}`, w.tokens["bob"])
	if got["reviewer_comment"] != "Looking" {
		t.Errorf("the update without a comment answered %v, want the comment kept", got)
	}
	w.expect(403, "PATCH", path, `{}`, w.tokens["carol"])
	w.expect(404, "PATCH", approval(object{"id": "missing"}, "/reviewer"), `{}`,
		w.tokens["bob"])
	w.expect(501, "PATCH", path, "", w.tokens["bob"])
	w.expectUnsupported("an update without a body")
	w.expect(200, "PUT", approval(readme, "/cancel"), "", w.tokens["alice"])
	w.expect(403, "PATCH", path, `{}`, w.tokens["bob"])
}

// TestOperationApprovalCancels checks the cancel of an operation approval: the user who filed a
// pending approval cancels it, and a cancel of it after that gets 403; another user gets 403, and
// 404 for an approval of another tenant; an ID that the environment does not hold gets 404.
func TestOperationApprovalCancels(t *testing.T) {
	w := newApprovalWorld(t)
	readme := w.fileAs("alice", "acme", "doc", "readme")
	g1 := w.fileAs("erin", "globex", "doc", "g1")
	w.expect(403, "PUT", approval(readme, "/cancel"), "", w.tokens["bob"])
	w.expect(404, "PUT", approval(g1, "/cancel"), "", w.tokens["alice"])
	w.expect(404, "PUT", approval(object{"id": "missing"}, "/cancel"), "", w.tokens["alice"])
	got := w.expect(200, "PUT", approval(readme, "/cancel"), "", w.tokens["alice"])
	if got["status"] != "canceled" {
		t.Errorf("the cancel answered %v, want the approval canceled", got)
	}
	w.expect(403, "PUT", approval(readme, "/cancel"), "", w.tokens["alice"])
}
