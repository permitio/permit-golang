package fake

import (
	"strings"
	"testing"
)

// TestAccessRequests checks the access requests of a user of a tenant through a config of Permit
// Elements that gives the role reviewers LEVEL_1 and the roles auditor and billing LEVEL_3: a path
// with a config, a user or a tenant that the environment does not have gets 404, and a user without
// a role in the tenant 401; a user at LEVEL_1 files a pending request for a role by its key, while
// a user at LEVEL_3, a request for another tenant or a role that the environment does not have get
// 403, 403 and 404; a reviewer lists every request of the config and the tenant, with the email
// address and the name of the user who filed it, and the filters status and role keep theirs, while
// a user at LEVEL_3 lists only the user's own, gets no other request, and the filter resource gets
// 400; the user who filed a request may not review it, a user at LEVEL_3 finds no other user's
// request to review, and a reviewer approves it, which assigns its role to that user, denies it, or
// changes its role and comment while it stays pending; only the user who filed a request cancels
// it; a review or a cancel of a request that is no longer pending gets 400; and the fake reports
// the role assignment of the approval, and no access request, as left over.
func TestAccessRequests(t *testing.T) {
	h := newHarness(t)
	h.createEnv("dev")
	const facts = "/v2/facts/proj/dev"
	roles := map[string]string{}
	for _, key := range []string{"reviewers", "auditor", "billing"} {
		role := h.expect(200, "POST", "/v2/schema/proj/dev/roles", `{"key":"`+key+`","name":"`+
			key+`"}`, projectKey)
		roles[key] = text(role, "id")
	}
	for _, key := range []string{"acme", "globex"} {
		h.expect(200, "POST", facts+"/tenants", `{"key":"`+key+`","name":"`+key+`"}`, projectKey)
	}
	alice := h.expect(200, "POST", facts+"/users", `{"key":"alice","email":"alice@example.com",`+
		`"first_name":"Alice"}`, projectKey)
	bob := h.expect(200, "POST", facts+"/users", `{"key":"bob"}`, projectKey)
	for _, key := range []string{"carol", "erin"} {
		h.expect(200, "POST", facts+"/users", `{"key":"`+key+`"}`, projectKey)
	}
	assignments := [][2]string{{"alice", "reviewers"}, {"bob", "reviewers"}, {"erin", "billing"}}
	for _, a := range assignments {
		h.expect(200, "POST", facts+"/role_assignments", `{"user":"`+a[0]+`","role":"`+a[1]+
			`","tenant":"acme"}`, projectKey)
	}
	h.expect(200, "POST", "/v2/elements/proj/dev/config", `{"key":"approvals",`+
		`"name":"Approvals","elements_type":"approval_flow","settings":{},`+
		`"roles_to_levels":{"LEVEL_1":["reviewers"],"LEVEL_3":["auditor","billing"]}}`, projectKey)
	as := func(user, tenant string) string {
		return facts + "/access_requests/approvals/user/" + user + "/tenant/" + tenant
	}
	h.expect(404, "GET", facts+"/access_requests/other/user/alice/tenant/acme", "", projectKey)
	h.expect(404, "GET", as("nobody", "acme"), "", projectKey)
	h.expect(404, "GET", as("alice", "nowhere"), "", projectKey)
	h.expect(401, "GET", as("carol", "acme"), "", projectKey)
	h.expect(401, "GET", as("alice", "globex"), "", projectKey)

	asking := func(tenant, role string) string {
		return `{"access_request_details":{"tenant":"` + tenant + `","role":"` + role + `"},` +
			`"reason":"for ` + role + `"}`
	}
	filed := h.expect(200, "POST", as("alice", "acme"), asking("acme", "auditor"), projectKey)
	details, _ := filed["access_request_details"].(object)
	if text(filed, "id") == "" || filed["status"] != "pending" ||
		filed["type"] != "access_request" || filed["reason"] != "for auditor" ||
		filed["requesting_user_id"] != alice["id"] || details["role"] != roles["auditor"] ||
		details["element_config_id"] == "" || filed["created_at"] == "" {
		t.Errorf("the create answered %v, want a pending access request of alice for the role "+
			"auditor (%s), with its reason", filed, roles["auditor"])
	}
	h.expect(403, "POST", as("alice", "acme"), asking("globex", "auditor"), projectKey)
	h.expect(404, "POST", as("alice", "acme"), asking("acme", "nobody"), projectKey)
	h.expect(403, "POST", as("erin", "acme"), asking("acme", "auditor"), projectKey)

	listed := h.expect(200, "GET", as("bob", "acme"), "", projectKey)
	items, _ := listed["data"].([]any)
	if item, _ := items[0].(object); len(items) != 1 || item["id"] != filed["id"] ||
		item["requesting_user_email"] != "alice@example.com" ||
		item["requesting_user_first_name"] != "Alice" {
		t.Errorf("the list of the reviewer answered %v, want the request %s with the email "+
			"address and the first name of alice", listed, filed["id"])
	}
	toDeny := h.expect(200, "POST", as("alice", "acme"), asking("acme", "billing"), projectKey)
	toCancel := h.expect(200, "POST", as("alice", "acme"), asking("acme", "billing"), projectKey)
	h.expectInvitePage(as("bob", "acme")+"?status=pending&role=billing",
		[]object{toDeny, toCancel}, 2)
	h.expectInvitePage(as("bob", "acme")+"?role="+roles["auditor"], []object{filed}, 1)
	h.expectInvitePage(as("erin", "acme"), []object{}, 0)
	h.expect(400, "GET", as("bob", "acme")+"?resource=document", "", projectKey)
	if errs := h.tb.take(); len(errs) != 1 || !strings.Contains(errs[0], "resource") {
		t.Errorf("the filter resource reported %q, want one error about it", errs)
	}

	one := as("bob", "acme") + "/" + text(filed, "id")
	if got := h.expect(200, "GET", one, "", projectKey); got["id"] != filed["id"] {
		t.Errorf("the get of the reviewer answered %v, want the request %s", got, filed["id"])
	}
	h.expect(404, "GET", as("erin", "acme")+"/"+text(filed, "id"), "", projectKey)
	h.expect(404, "GET", as("bob", "acme")+"/"+text(bob, "id"), "", projectKey)

	h.expect(403, "PUT", as("alice", "acme")+"/"+text(filed, "id")+"/approve", `{}`, projectKey)
	h.expect(404, "PUT", as("erin", "acme")+"/"+text(filed, "id")+"/approve", `{}`, projectKey)
	approved := h.expect(200, "PUT", one+"/approve", `{"reviewer_comment":"Welcome"}`, projectKey)
	if approved["status"] != "approved" || approved["reviewer_user_id"] != bob["id"] ||
		approved["reviewer_comment"] != "Welcome" || approved["reviewed_at"] == nil {
		t.Errorf("the approval answered %v, want the request approved by bob with the comment "+
			"Welcome", approved)
	}
	assigned := facts + "/role_assignments?user=alice&tenant=acme&role="
	if got := h.list(assigned+"auditor", projectKey); len(got) != 1 {
		t.Errorf("after the approval alice has the role assignments %v of auditor, want one", got)
	}
	h.expect(400, "PUT", one+"/approve", `{}`, projectKey)

	pending := as("bob", "acme") + "/" + text(toDeny, "id")
	h.expect(404, "PATCH", pending+"/reviewer", `{"role":"nobody"}`, projectKey)
	reviewed := h.expect(200, "PATCH", pending+"/reviewer", `{"role":"auditor",`+
		`"reviewer_comment":"Auditor fits"}`, projectKey)
	details, _ = reviewed["access_request_details"].(object)
	if reviewed["status"] != "pending" || details["role"] != roles["auditor"] ||
		reviewed["reviewer_comment"] != "Auditor fits" {
		t.Errorf("the update by the reviewer answered %v, want the pending request for the role "+
			"auditor with the comment Auditor fits", reviewed)
	}
	denied := h.expect(200, "PUT", pending+"/deny", `{"reviewer_comment":"Ask your manager"}`,
		projectKey)
	if denied["status"] != "denied" || denied["reviewer_comment"] != "Ask your manager" {
		t.Errorf("the denial answered %v, want the request denied with its comment", denied)
	}
	h.expect(400, "PUT", pending+"/deny", `{}`, projectKey)

	h.expect(403, "PUT", as("bob", "acme")+"/"+text(toCancel, "id")+"/cancel", "", projectKey)
	canceling := as("alice", "acme") + "/" + text(toCancel, "id") + "/cancel"
	if got := h.expect(200, "PUT", canceling, "", projectKey); got["status"] != "canceled" {
		t.Errorf("the cancel answered %v, want the request canceled", got)
	}
	h.expect(400, "PUT", canceling, "", projectKey)
	if got := h.list(assigned+"billing", projectKey); len(got) != 0 {
		t.Errorf("alice has the role assignments %v of billing, want none", got)
	}

	var approvals int
	for _, left := range h.fake.Leftovers("") {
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
