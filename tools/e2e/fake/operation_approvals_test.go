package fake

import (
	"slices"
	"strings"
	"testing"
)

// newApprovals starts a fake with a config of Permit Elements, ops, and the resources doc, file
// and note, of whose instances bob reviews doc:readme, file:f1 and note:n1 in the tenant acme,
// and not doc:other, and dan doc:g1 in globex: the role _Reviewer_ of doc grants to approve and to
// deny, that of file to deny alone and that of note to approve alone, and only doc has the role
// _Approved_. In acme, alice, bob and carol have a role, and in globex dan and erin; "by <user>" is
// the login of each there.
func newApprovals(t *testing.T) *harness {
	t.Helper()
	h := newEnvironment(t)
	h.names["ops"] = "/v2/elements/proj/dev/config/ops/operation_approval"
	for _, resource := range []struct{ key, reviewer string }{
		{"doc", `["review", "doc:approve", "deny"]`},
		{"file", `["review", "deny"]`},
		{"note", `["review", "approve"]`},
	} {
		h.run(steps{
			{"POST $schema/resources as " + resource.key, `{"key": "` + resource.key + `"}`, "200"},
			{
				"POST $schema/resources/" + resource.key + "/roles",
				`{"key": "_Reviewer_", "permissions": ` + resource.reviewer + `}`, "200",
			},
		})
	}
	h.run(steps{
		{"POST $schema/resources/doc/roles", `{"key": "_Approved_"}`, "200"},
		{"POST $schema/roles", `{"key": "member"}`, "200"},
		{"POST $facts/tenants as acme", `{"key": "acme"}`, "200"},
		{"POST $facts/tenants as globex", `{"key": "globex"}`, "200"},
		{"POST /v2/elements/proj/dev/config as config", `{"key": "ops"}`, "200"},
	})
	for _, i := range []struct{ resource, key string }{
		{"doc", "readme"}, {"doc", "other"}, {"file", "f1"}, {"note", "n1"}, {"doc", "g1"},
	} {
		h.run(steps{{
			"POST $facts/resource_instances as " + i.key,
			`{"resource": "` + i.resource + `", "key": "` + i.key + `"}`, "200",
		}})
	}
	for _, u := range []struct {
		user, tenant string
		reviews      []string
	}{
		{"alice", "acme", nil},
		{"bob", "acme", []string{"doc:readme", "file:f1", "note:n1"}},
		{"carol", "acme", nil},
		{"dan", "globex", []string{"doc:g1"}},
		{"erin", "globex", nil},
	} {
		role := `{"user": "` + u.user + `", "tenant": "` + u.tenant + `", "role": `
		h.run(steps{
			{
				"POST $facts/users as " + u.user,
				`{"key": "` + u.user + `", "email": "` + u.user + `@example.com"}`, "200",
			},
			{"POST $facts/role_assignments", role + `"member"}`, "200"},
		})
		for _, instance := range u.reviews {
			h.run(steps{{
				"POST $facts/role_assignments",
				role + `"_Reviewer_", "resource_instance": "` + instance + `"}`, "200",
			}})
		}
		h.login(u.user, u.user, u.tenant)
	}
	return h
}

// onInstance is the body of a create of an operation approval on instance of resource in tenant.
func onInstance(instance, resource, tenant string) string {
	return `{"access_request_details": {"tenant": "` + tenant + `", "resource": "` + resource +
		`", "resource_instance": "` + instance + `"}, "reason": "for ` + instance + `"}`
}

// TestOperationApprovalCreates checks the create of an operation approval on an instance, by its
// ID or by its key, in the tenant of the login alone. One on an instance that the environment does
// not have, which the API would create, is a request that the fake does not implement.
func TestOperationApprovalCreates(t *testing.T) {
	h := newApprovals(t)
	for _, instance := range []string{"readme", "$readme", "doc:readme"} {
		h.run(steps{{
			"POST $ops by alice", onInstance(instance, "doc", "acme"),
			`200 {"type": "operation_approval", "status": "pending", "reason": "for ` + instance +
				`", "requesting_user_id": "$alice", "created_at": "*", ` +
				`"access_request_details": {"tenant": "$acme", "resource": "$doc", ` +
				`"resource_instance": "$readme", "element_config_id": "$config"}}`,
		}})
	}
	h.run(steps{
		{"POST $ops by alice", onInstance("g1", "doc", "globex"), "403"},
		{"POST $ops by alice", onInstance("readme", "nothing", "acme"), "404 no resource nothing"},
		{"POST $ops by alice", onInstance("readme", "doc", "nowhere"), "404 no tenant nowhere"},
		{"POST $ops by alice", onInstance("missing", "doc", "acme"), "501"},
		{"POST $ops by alice", onInstance("", "doc", "acme"), "501"},
		{"POST $ops by alice", "", "501"},
	})
}

// TestOperationApprovalLists checks the list of the operation approvals: the total is that of the
// tenant of the login which the filters keep, and the page holds those that the user may review,
// as the API answers it.
func TestOperationApprovalLists(t *testing.T) {
	h := newApprovals(t)
	h.run(steps{
		{"POST $ops by alice as onReadme", onInstance("readme", "doc", "acme"), "200"},
		{"POST $ops by alice as onOther", onInstance("other", "doc", "acme"), "200"},
		{"POST $ops by alice as onF1", onInstance("f1", "file", "acme"), "200"},
		{"POST $ops by erin as onG1", onInstance("g1", "doc", "globex"), "200"},
		{
			"GET $ops by bob", "", `200 {"data": [{"id": "$onReadme", "resource_key": "doc", ` +
				`"resource_instance_key": "readme", "requesting_user_email": ` +
				`"alice@example.com"}, {"id": "$onF1", "resource_key": "file", ` +
				`"resource_instance_key": "f1"}], "total_count": 3, "page_count": 2}`,
		},
		{"GET $ops by carol", "", pageOf(3)},
		{"GET $ops by dan", "", page(ids("onG1")...)},
	})
	onReadme, onF1 := ids("onReadme"), ids("onF1")
	for _, tc := range []struct{ query, want string }{
		{"status=pending", pageOf(3, append(onReadme, onF1...)...)},
		{"status=canceled", page()},
		{"resource=doc", pageOf(2, onReadme...)},
		{"resource=$doc", pageOf(2, onReadme...)},
		{"resource=file", page(onF1...)},
		{"resource=nothing", page()},
		{"resource_instance=readme", page(onReadme...)},
		{"resource_instance=$f1", page(onF1...)},
		{"resource_instance=nothing", page()},
		{"resource=doc&resource_instance=other", pageOf(1)},
		{"per_page=2", pageOf(3, onReadme...)},
		{"per_page=1&page=2", pageOf(3)},
	} {
		h.run(steps{{"GET $ops?" + tc.query + " by bob", "", tc.want}})
	}
}

// TestOperationApprovalReviews checks whom the fake lets read, approve, deny and comment on an
// operation approval: the reviewers of its instance in the tenant of the login, whose role must
// grant the decision, and which is never the user who filed it. An approval assigns the role
// _Approved_ on the instance, and changes nothing when it cannot.
func TestOperationApprovalReviews(t *testing.T) {
	h := newApprovals(t)
	h.run(steps{
		{"POST $ops by alice as onReadme", onInstance("readme", "doc", "acme"), "200"},
		{"POST $ops by alice as onOther", onInstance("other", "doc", "acme"), "200"},
		{"POST $ops by alice as onF1", onInstance("f1", "file", "acme"), "200"},
		{"POST $ops by alice as onN1", onInstance("n1", "note", "acme"), "200"},
		{"POST $ops by bob as ofBob", onInstance("readme", "doc", "acme"), "200"},
		{"POST $ops by carol as ofCarol", onInstance("readme", "doc", "acme"), "200"},
		{"POST $ops by erin as onG1", onInstance("g1", "doc", "globex"), "200"},

		{"GET $ops/$onReadme by alice", "", `200 {"id": "$onReadme"}`},
		{"GET $ops/$onReadme by bob", "", `200 {"id": "$onReadme"}`},
		{"GET $ops/$onReadme by carol", "", "403"},
		{"GET $ops/$onOther by bob", "", "403"},
		{"GET $ops/$onG1 by dan", "", `200 {"id": "$onG1"}`},
		{"GET $ops/$onG1 by bob", "", "404"},
		{"GET $ops/missing by bob", "", "404"},
	})
	for _, decision := range []string{"/approve", "/deny"} {
		h.run(steps{
			{"PUT $ops/$ofBob" + decision + " by bob", `{}`, "403"},
			{"PUT $ops/$onReadme" + decision + " by carol", `{}`, "403"},
			{"PUT $ops/$onOther" + decision + " by bob", `{}`, "403"},
			{"PUT $ops/$onG1" + decision + " by bob", `{}`, "404"},
			{"PUT $ops/missing" + decision + " by bob", `{}`, "404"},
		})
	}
	const (
		comment   = `{"reviewer_comment": "Go"}`
		unchanged = `200 {"status": "pending", "reviewer_comment": "-"}`
		decided   = `"reviewer_user_id": "$bob", "reviewed_at": "-", "reviewer_comment": `
	)
	h.run(steps{
		{
			"PUT $ops/$onF1/approve by bob",
			`{}`,
			"403 the user may not approve the operation approval",
		},
		{"PUT $ops/$onN1/deny by bob", `{}`, "403 the user may not deny the operation approval"},
		{"PUT $ops/$onN1/approve by bob", comment, "404 the resource note has no role _Approved_"},
		{
			"DELETE $facts/role_assignments",
			`{"user": "carol", "role": "member", "tenant": "acme"}`, "204",
		},
		{
			"PUT $ops/$ofCarol/approve by bob", comment,
			"403 the user who filed the operation approval has no role in its tenant",
		},
		{"GET $ops/$onN1 by bob", "", unchanged},
		{"GET $ops/$ofCarol by bob", "", unchanged},
		{"PUT $ops/$onN1/deny by bob", "", "501"},

		{
			"PUT $ops/$onReadme/approve by bob",
			comment,
			`200 {"status": "approved", ` + decided + `"Go"}`,
		},
		{"PUT $ops/$onF1/deny by bob", `{}`, `200 {"status": "denied", ` + decided + `"-"}`},
		{"PUT $ops/$onG1/approve by dan", `{}`, `200 {"reviewer_user_id": "$dan"}`},
		{
			"GET $facts/role_assignments?role=_Approved_", "", list(
				"user=alice role=_Approved_ tenant=acme resource_instance=doc:readme",
				"user=erin role=_Approved_ tenant=globex resource_instance=doc:g1",
			),
		},
		{"PUT $ops/$onReadme/deny by bob", `{}`, "403"},
		{"PUT $ops/$onF1/deny by bob", `{}`, "403"},
	})
	if left := h.fake.Leftovers(""); slices.ContainsFunc(left, func(o string) bool {
		return strings.HasPrefix(o, "operation_approvals ")
	}) {
		t.Errorf("Leftovers reported %q, want no operation approval, which the API cannot delete",
			left)
	}
}

// TestOperationApprovalUpdates checks the comment of a reviewer on a pending operation approval,
// and its cancel, which the user who filed it alone may do.
func TestOperationApprovalUpdates(t *testing.T) {
	h := newApprovals(t)
	const path = "$ops/$onReadme"
	h.run(steps{
		{"POST $ops by alice as onReadme", onInstance("readme", "doc", "acme"), "200"},
		{"POST $ops by erin as onG1", onInstance("g1", "doc", "globex"), "200"},
		{
			"PATCH " + path + "/reviewer by bob", `{"reviewer_comment": "Looking"}`,
			`200 {"reviewer_comment": "Looking", "status": "pending"}`,
		},
		{"PATCH " + path + "/reviewer by bob", `{}`, `200 {"reviewer_comment": "Looking"}`},
		{"PATCH " + path + "/reviewer by carol", `{}`, "403"},
		{"PATCH $ops/$onG1/reviewer by bob", `{}`, "404"},
		{"PATCH $ops/missing/reviewer by bob", `{}`, "404"},
		{"PATCH " + path + "/reviewer by bob", "", "501"},

		{"PUT " + path + "/cancel by bob", "", "403 only the user who filed a request cancels it"},
		{"PUT $ops/$onG1/cancel by alice", "", "404"},
		{"PUT $ops/missing/cancel by alice", "", "404"},
		{"PUT " + path + "/cancel by alice", "", `200 {"status": "canceled"}`},
		{"PUT " + path + "/cancel by alice", "", "403 the request is canceled, not pending"},
		{
			"PATCH " + path + "/reviewer by bob", `{}`,
			"403 the operation approval is canceled, not pending",
		},
	})
}
