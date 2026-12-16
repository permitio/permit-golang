package fake

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// zenBody returns the body of a request of the AuthZEN API with the subject user, the resource
// document, with the ID key unless it is empty, in tenant unless it is empty, and the action named
// by action unless it is empty.
func zenBody(user, action, key, tenant string) string {
	resource := `{"type": "document"`
	if key != "" {
		resource += `, "id": "` + key + `"`
	}
	if tenant != "" {
		resource += `, "properties": {"tenant": "` + tenant + `"}`
	}
	fields := `"subject": {"type": "user", "id": "` + user + `"}, "resource": ` + resource + `}`
	if action != "" {
		fields += `, "action": {"name": "` + action + `"}`
	}
	return `{` + fields + `}`
}

// TestAuthZENMetadata checks the metadata of the AuthZEN API of both fake PDPs: the URL of each
// route under that of the PDP.
func TestAuthZENMetadata(t *testing.T) {
	h := newPDPHarness(t)
	want := decoded(t, `{"policy_decision_point": "http://localhost:7766", `+
		`"access_evaluation_endpoint": "http://localhost:7766/access/v1/evaluation", `+
		`"access_evaluations_endpoint": "http://localhost:7766/access/v1/evaluations", `+
		`"search_subject_endpoint": "http://localhost:7766/access/v1/search/subject", `+
		`"search_resource_endpoint": "http://localhost:7766/access/v1/search/resource", `+
		`"search_action_endpoint": "http://localhost:7766/access/v1/search/action"}`)
	if got := h.ask(http.MethodGet, "/.well-known/authzen-configuration", ""); !reflect.DeepEqual(
		got, want) {
		t.Errorf("the PDP container answered the metadata with %v, want %v", got, want)
	}
	status, data := h.send(h.cloud, http.MethodGet, "/.well-known/authzen-configuration", "",
		h.envKey)
	if status != http.StatusOK || !reflect.DeepEqual(decoded(t, string(data)), want) {
		t.Errorf("the cloud PDP answered the metadata with %d %s, want 200 and %v", status, data,
			want)
	}
}

// TestAuthZENEvaluations checks the evaluations of the AuthZEN API: each decides as the check of
// its subject's ID, its action's name and its resource in the tenant of its property tenant; a
// batch evaluates each evaluation, with the subject, the resource and the action of the batch by
// default, and answers 400 without evaluations or for an evaluation that lacks one of them.
func TestAuthZENEvaluations(t *testing.T) {
	h := newPDPHarness(t)
	for _, tc := range []struct {
		body string
		want bool
	}{
		{zenBody("u1", "write", "", "t1"), true},
		{zenBody("u1", "read", "d1", "t1"), true},
		{zenBody("u1", "read", "", "t2"), false},
		{zenBody("u1", "read", "", ""), false},
		{zenBody("u2", "read", "d1", "t1"), true},
		{zenBody("u2", "write", "d1", "t1"), false},
		{zenBody("u3", "read", "", "t1"), false},
	} {
		want := map[string]any{"decision": tc.want}
		if got := h.ask(http.MethodPost, "/access/v1/evaluation", tc.body); !reflect.DeepEqual(
			got, want) {
			t.Errorf("the evaluation %s answered %v, want %v", tc.body, got, want)
		}
	}
	status, data := h.send(h.cloud, http.MethodPost, "/access/v1/evaluation",
		zenBody("u1", "read", "", "t1"), h.envKey)
	if status != http.StatusOK || string(data) != `{"decision":true}` {
		t.Errorf("the cloud PDP answered an evaluation with %d %s, want an allow", status, data)
	}

	t1, u1 := `{"type": "document", "properties": {"tenant": "t1"}}`, `{"type": "user", "id": "u1"}`
	for _, tc := range []struct{ body, want string }{
		{
			`{"resource": ` + t1 + `, "action": {"name": "read"}, "evaluations": [` +
				`{"subject": ` + u1 + `}, {"subject": {"type": "user", "id": "u3"}}, ` +
				`{"subject": {"type": "user", "id": "u3"}, ` +
				`"resource": {"type": "document", "properties": {"tenant": "t2"}}}, ` +
				`{"subject": ` + u1 + `, "action": {"name": "share"}}], ` +
				`"options": {"evaluations_semantic": "deny_on_first_deny"}}`,
			`[{"decision": true}, {"decision": false}, {"decision": true}, {"decision": false}]`,
		},
		{
			`{"subject": ` + u1 + `, "resource": ` + t1 + `, "evaluations": [` +
				`{"action": {"name": "write"}}, {"action": {"name": "share"}}]}`,
			`[{"decision": true}, {"decision": false}]`,
		},
	} {
		want := decoded(t, `{"evaluations": `+tc.want+`}`)
		if got := h.ask(http.MethodPost, "/access/v1/evaluations", tc.body); !reflect.DeepEqual(
			got, want) {
			t.Errorf("the batch %s answered %v, want %v", tc.body, got, want)
		}
	}
	for _, body := range []string{
		`{"evaluations": []}`,
		`{"resource": ` + t1 + `, "action": {"name": "read"}, "evaluations": [{}]}`,
		`{"action": {"name": "read"}, "evaluations": [{"subject": ` + u1 + `}]}`,
		`{"subject": ` + u1 + `, "resource": ` + t1 + `, "evaluations": [{}]}`,
	} {
		if status, data := h.send(h.container, http.MethodPost, "/access/v1/evaluations", body,
			h.envKey); status != http.StatusBadRequest {
			t.Errorf("the batch %s answered %d %s, want 400", body, status, data)
		}
	}
}

// TestAuthZENSearches checks the searches of the AuthZEN API, each on one page without a next
// page, and each result once: of the users whose role assignments in the resource's tenant allow
// the action on it; of the instances of the resource's type on which the subject has a resource
// role, whatever the action; and of the permissions of the resource's type, sorted, that the
// resource roles of the subject on its instances grant, in the resource's tenant and on the
// resource when the request names them. A role in a tenant finds neither an instance nor an
// action. Beyond the harness's seed, u1 is also a viewer of document:d1, u2 also a keeper of it,
// whose resource role grants read, u3 also a clerk in t2, whose role grants document:read and
// folder:open, and u4 the owner of scroll:atlas, whose resource role grants read and lend.
func TestAuthZENSearches(t *testing.T) {
	h := newPDPHarness(t)
	for _, seed := range []struct{ path, body string }{
		{"/v2/schema/proj/dev/resources", `{"key": "folder", "actions": {"open": {}}}`},
		{"/v2/schema/proj/dev/roles", `{"key": "clerk", "permissions": ["document:read", ` +
			`"folder:open"]}`},
		{"/v2/schema/proj/dev/resources/document/roles", `{"key": "keeper", "permissions": ` +
			`["read"]}`},
		{"/v2/facts/proj/dev/role_assignments", `{"user": "u1", "role": "viewer", ` +
			`"tenant": "t1", "resource_instance": "document:d1"}`},
		{"/v2/facts/proj/dev/role_assignments", `{"user": "u2", "role": "keeper", ` +
			`"tenant": "t1", "resource_instance": "document:d1"}`},
		{"/v2/facts/proj/dev/role_assignments", `{"user": "u3", "role": "clerk", "tenant": "t2"}`},
		{"/v2/schema/proj/dev/resources", `{"key": "scroll", "actions": {"read": {}, "lend": {}}}`},
		{"/v2/schema/proj/dev/resources/scroll/roles", `{"key": "owner", "permissions": ` +
			`["read", "lend"]}`},
		{"/v2/facts/proj/dev/users", `{"key": "u4"}`},
		{"/v2/facts/proj/dev/resource_instances", `{"resource": "scroll", "key": "atlas", ` +
			`"tenant": "t1"}`},
		{"/v2/facts/proj/dev/role_assignments", `{"user": "u4", "role": "owner", ` +
			`"tenant": "t1", "resource_instance": "scroll:atlas"}`},
	} {
		h.expect(http.StatusOK, http.MethodPost, seed.path, seed.body, projectKey)
	}
	const read = `{"name": "document:read"}`
	scrolls := `{"subject": {"type": "user", "id": "u4"}, "resource": {"type": "scroll"}}`
	d1 := `[{"type": "document", "id": "d1"}]`
	for _, tc := range []struct {
		path, body, want string
	}{
		{
			"/access/v1/search/subject", zenBody("", "read", "d1", "t1"),
			`[{"type": "user", "id": "u1"}, {"type": "user", "id": "u2"}]`,
		},
		{
			"/access/v1/search/subject", zenBody("", "read", "", "t1"),
			`[{"type": "user", "id": "u1"}]`,
		},
		{"/access/v1/search/subject", zenBody("", "share", "d1", "t1"), `[]`},
		{"/access/v1/search/resource", zenBody("u2", "read", "", ""), d1},
		{"/access/v1/search/resource", zenBody("u2", "read", "", "t1"), d1},
		{"/access/v1/search/resource", zenBody("u2", "read", "", "t2"), `[]`},
		{"/access/v1/search/resource", zenBody("u2", "write", "", ""), d1},
		{"/access/v1/search/resource", zenBody("u2", "share", "", ""), d1},
		{"/access/v1/search/resource", zenBody("u3", "read", "", ""), `[]`},
		{"/access/v1/search/action", zenBody("u1", "", "", "t1"), `[` + read + `]`},
		{"/access/v1/search/action", zenBody("u1", "", "d1", "t1"), `[` + read + `]`},
		{"/access/v1/search/action", zenBody("u1", "", "", "t2"), `[]`},
		{"/access/v1/search/action", zenBody("u2", "", "d1", ""), `[` + read + `]`},
		{"/access/v1/search/action", zenBody("u2", "", "d2", ""), `[]`},
		{"/access/v1/search/action", zenBody("u3", "", "", ""), `[]`},
		{
			"/access/v1/search/action", scrolls,
			`[{"name": "scroll:lend"}, {"name": "scroll:read"}]`,
		},
	} {
		want := decoded(t, `{"results": `+tc.want+`, "page": {}}`)
		if got := h.ask(http.MethodPost, tc.path, tc.body); !reflect.DeepEqual(got, want) {
			t.Errorf("POST %s %s answered %v, want %v", tc.path, tc.body, got, want)
		}
	}
}

// TestAuthZENBodiesThatDoNotDecode checks that each route of the AuthZEN API with a body checks
// it as the body of its operation, and answers 422, and fails the test, for one that does not
// decode.
func TestAuthZENBodiesThatDoNotDecode(t *testing.T) {
	h := newPDPHarness(t)
	for path, op := range map[string]string{
		"/access/v1/evaluation":      "access_evaluation_handler",
		"/access/v1/evaluations":     "access_evaluations_handler",
		"/access/v1/search/subject":  "search_subject_handler",
		"/access/v1/search/resource": "search_resource_handler",
		"/access/v1/search/action":   "search_action_handler",
	} {
		if status, data := h.send(h.container, http.MethodPost, path, `[]`, h.envKey); status !=
			http.StatusUnprocessableEntity {
			t.Errorf("POST %s of a body that does not decode answered %d %s, want 422", path,
				status, data)
		}
		if errs := h.tb.take(); len(errs) != 1 || !strings.Contains(errs[0], "decoding the body") {
			t.Errorf("POST %s: the fake reported %q, want the error of the body that does not "+
				"decode", path, errs)
		}
		if last := h.checked[len(h.checked)-1]; last != op {
			t.Errorf("POST %s: the body went to the check of %s, want %s", path, last, op)
		}
	}
}
