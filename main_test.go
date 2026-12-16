package permit_test

import (
	"context"
	"net"
	"net/http"
	"os"
	"testing"

	"github.com/permitio/permit-golang/v2/internal/testkit/mockpermit"
)

// The IDs of the scope of the API key of the Examples and of the wire case of Client.Scope, as
// the reply fixture testdata/replies/get_api_key_scope.200.json holds them.
const (
	exampleProjectID     = "00000000-0000-4000-8000-000000000002"
	exampleEnvironmentID = "00000000-0000-4000-8000-000000000003"
)

// The URLs and the API key that the Examples pass to the client, which TestMain sets to those of
// the mockpermit servers that it starts for them.
var (
	exampleAPIURL string
	examplePDPURL string
	exampleAPIKey string
)

// resetConnectionsOnClose makes a client reset its connections when it closes them. Each test has
// servers of its own, so a connection that closes in order would keep its port busy for some time
// after the test, and a few runs of the package would leave the machine without a free port. The
// transport of each client is a copy of http.DefaultTransport.
func resetConnectionsOnClose() {
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		panic("http.DefaultTransport is not an *http.Transport")
	}
	dial := transport.DialContext
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dial(ctx, network, address)
		if err != nil {
			return nil, err
		}
		if tcp, ok := conn.(*net.TCPConn); ok {
			if err := tcp.SetLinger(0); err != nil {
				return nil, err
			}
		}
		return conn, nil
	}
}

// TestMain starts the mockpermit servers of the Examples and runs the tests. When the
// environment variable PERMIT_API_COVERAGE_RECORD names a file, it also writes the record of the
// requests that the tests send to the mockpermit servers there, with the session trailer, for
// tools/cmd/apicoverage; CONTRIBUTING.md ("API coverage") says how to run it. The servers of the
// Examples do not write to the record.
func TestMain(m *testing.M) {
	resetConnectionsOnClose()
	servers := mockpermit.StartExample()
	exampleAPIURL, examplePDPURL = servers.API.URL, servers.PDP.URL
	exampleAPIKey = mockpermit.APIKey
	api, pdp := servers.API.Handle, servers.PDP.Handle
	reply := func(fixture string) mockpermit.Reply {
		return mockpermit.Reply{Body: replyFixture(fixture)}
	}
	withStatus := func(status int, r mockpermit.Reply) mockpermit.Reply {
		r.Status = status
		return r
	}
	// noMore is the last page of a list, and deleted the reply to a delete.
	noMore := mockpermit.Reply{Body: `[]`}
	deleted := mockpermit.Reply{Status: http.StatusNoContent}
	api("GET /v2/api-key/scope", reply("get_api_key_scope.200.json"))
	pdp("POST /allowed", reply("is_allowed_allowed_post.200.json"))
	pdp("POST /allowed/bulk", reply("is_allowed_bulk_allowed_bulk_post.200.json"))
	pdp("POST /user-permissions", reply("Get_User_Permissions_user_permissions_post.200.json"))
	pdp("POST /authorized_users", reply("authorized_users_authorized_users_post.200.json"))
	pdp("POST /allowed/all-tenants",
		reply("is_allowed_all_tenants_allowed_all_tenants_post.200.json"))
	pdp("POST /user-tenants", reply("Get_User_Tenants_user_tenants_post.200.json"))
	pdp("POST /allowed_url", reply("is_allowed_url_allowed_url_post.200.json"))
	pdp("POST /access/v1/evaluation", reply("access_evaluation_handler.200.json"))
	pdp("POST /access/v1/evaluations", reply("access_evaluations_handler.200.json"))
	pdp("POST /access/v1/search/subject",
		mockpermit.Reply{Body: `{"results":[{"type":"user","id":"alice"}],"page":{}}`})
	pdp("GET /local/role_assignments",
		reply("list_role_assignments_local_role_assignments_get.200.json"), noMore)
	api("GET /v2/projects", reply("list_projects.200.json"), noMore)
	api("GET /v2/projects/{proj_id}", reply("get_project.200.json"))
	api("POST /v2/projects", reply("create_project.200.json"))
	api("POST /v2/policy_guards/scopes", reply("create_policy_guard_scope.200.json"))
	api("POST /v2/policy_guards/scopes/{policy_guard_scope_id}/rules",
		reply("create_policy_guard_rule.200.json"))
	api("GET /v2/policy_guards/scopes/{policy_guard_scope_id}/rules",
		reply("list_policy_guard_rules.200.json"), noMore)
	api("GET /v2/projects/{proj_id}/envs", reply("list_environments.200.json"), noMore)
	api("GET /v2/projects/{proj_id}/envs/{env_id}", reply("get_environment.200.json"))
	api("PATCH /v2/projects/{proj_id}/envs/{env_id}", reply("update_environment.200.json"))
	api("GET /v2/projects/{proj_id}/envs/{env_id}/stats", reply("stats_environments.200.json"))
	api("POST /v2/projects/{proj_id}/envs/{env_id}/copy/async",
		withStatus(http.StatusAccepted, reply("copy_environment_async.202.json")))
	api("GET /v2/projects/{proj_id}/envs/{env_id}/copy/async/{task_id}/result",
		reply("get_copy_environment_async_result.200.json"))
	api("GET /v2/api-key/{proj_id}/{env_id}", reply("get_environment_api_key.200.json"))
	api("POST /v2/api-key/{api_key_id}/rotate-secret", reply("rotate_api_key.200.json"))
	api("GET /v2/schema/{proj_id}/{env_id}/resources", reply("list_resources.200.json"), noMore)
	api("GET /v2/schema/{proj_id}/{env_id}/resources/{resource_id}", reply("get_resource.200.json"))
	api("PUT /v2/schema/{proj_id}/{env_id}/resources/{resource_id}",
		reply("replace_resource.200.json"))
	api("GET /v2/facts/{proj_id}/{env_id}/tenants", reply("list_tenants.200.page.json"))
	api("GET /v2/facts/{proj_id}/{env_id}/tenants/{tenant_id}", reply("get_tenant.200.json"))
	pdp("POST /facts/tenants", reply("create_tenant.200.json"))
	api("GET /v2/facts/{proj_id}/{env_id}/tenants/{tenant_id}/users",
		reply("list_tenant_users.200.json"))
	api("POST /v2/facts/{proj_id}/{env_id}/tenants/{tenant_id}/users",
		reply("add_user_to_tenant.200.json"))
	api("DELETE /v2/facts/{proj_id}/{env_id}/tenants/{tenant_id}/users/{user_id}", deleted)
	api("GET /v2/schema/{proj_id}/{env_id}/resources/{resource_id}/actions",
		reply("list_resource_actions.200.json"), noMore)
	api("POST /v2/schema/{proj_id}/{env_id}/resources/{resource_id}/actions",
		reply("create_resource_action.200.json"))
	api("GET /v2/schema/{proj_id}/{env_id}/resources/{resource_id}/action_groups",
		reply("list_resource_action_groups.200.json"), noMore)
	api("PATCH /v2/schema/{proj_id}/{env_id}/resources/{resource_id}/action_groups/"+
		"{action_group_id}",
		reply("update_resource_action_group.200.json"))
	api("GET /v2/schema/{proj_id}/{env_id}/resources/{resource_id}/attributes",
		reply("list_resource_attributes.200.json"),
		reply("list_resource_attributes.200.unknown-type.json"), noMore)
	api("POST /v2/schema/{proj_id}/{env_id}/resources/{resource_id}/attributes",
		reply("create_resource_attribute.200.json"))
	api("GET /v2/schema/{proj_id}/{env_id}/resources/{resource_id}/relations",
		reply("list_resource_relations.200.json"), reply("list_resource_relations.200.json"))
	api("POST /v2/schema/{proj_id}/{env_id}/resources/{resource_id}/relations",
		reply("create_resource_relation.200.json"))
	api("POST /v2/schema/{proj_id}/{env_id}/roles", reply("create_role.200.json"))
	api("GET /v2/schema/{proj_id}/{env_id}/roles", reply("list_roles.200.json"), noMore)
	api("PATCH /v2/schema/{proj_id}/{env_id}/roles/{role_id}", reply("update_role.200.json"))
	api("POST /v2/schema/{proj_id}/{env_id}/resources/{resource_id}/roles",
		reply("create_resource_role.200.json"))
	api("GET /v2/schema/{proj_id}/{env_id}/resources/{resource_id}/roles",
		reply("list_resource_roles.200.json"), noMore)
	api("GET /v2/schema/{proj_id}/{env_id}/resources/{resource_id}/roles/{role_id}/ancestors",
		reply("get_resource_role_ancestors.200.json"))
	api("PATCH /v2/schema/{proj_id}/{env_id}/resources/{resource_id}/roles/{role_id}",
		reply("update_resource_role.200.json"))
	api("POST /v2/schema/{proj_id}/{env_id}/resources/{resource_id}/roles/{role_id}/"+
		"implicit_grants",
		reply("create_implicit_grant.200.json"))
	api("PUT /v2/schema/{proj_id}/{env_id}/resources/{resource_id}/roles/{role_id}/"+
		"implicit_grants/conditions",
		reply("update_implicit_grants_conditions.200.json"))
	api("DELETE /v2/schema/{proj_id}/{env_id}/resources/{resource_id}/roles/{role_id}/"+
		"implicit_grants",
		deleted)
	api("GET /v2/schema/{proj_id}/{env_id}/users/attributes",
		reply("list_user_attributes.200.json"),
		reply("list_user_attributes.200.unknown-type.json"), noMore)
	api("POST /v2/schema/{proj_id}/{env_id}/users/attributes",
		reply("create_user_attribute.200.json"))
	api("POST /v2/schema/{proj_id}/{env_id}/condition_sets", reply("create_condition_set.200.json"))
	api("GET /v2/schema/{proj_id}/{env_id}/condition_sets",
		reply("list_condition_sets.200.json"), noMore)
	ancestors := reply("get_condition_set_ancestors.200.json")
	api("GET /v2/schema/{proj_id}/{env_id}/condition_sets/{condition_set_id}/ancestors",
		ancestors, ancestors, ancestors)
	api("POST /v2/facts/{proj_id}/{env_id}/set_rules", reply("assign_set_permissions.200.json"))
	api("GET /v2/facts/{proj_id}/{env_id}/set_rules",
		reply("list_set_permissions.200.json"), noMore)
	api("DELETE /v2/facts/{proj_id}/{env_id}/set_rules", deleted)
	api("GET /v2/facts/{proj_id}/{env_id}/users", reply("list_users.200.json"))
	api("GET /v2/facts/{proj_id}/{env_id}/users/{user_id}", reply("get_user.200.json"))
	api("PUT /v2/facts/{proj_id}/{env_id}/users/{user_id}",
		withStatus(http.StatusCreated, reply("replace_user.201.json")),
		reply("replace_user.200.json"))
	api("POST /v2/facts/{proj_id}/{env_id}/resource_instances",
		reply("create_resource_instance.200.json"))
	api("GET /v2/facts/{proj_id}/{env_id}/resource_instances/detailed",
		reply("list_resource_instances_detailed.200.json"))
	api("PATCH /v2/facts/{proj_id}/{env_id}/resource_instances/{instance_id}",
		reply("update_resource_instance.200.json"))
	api("DELETE /v2/facts/{proj_id}/{env_id}/resource_instances/{instance_id}", deleted)
	api("POST /v2/facts/{proj_id}/{env_id}/proxy_configs", reply("create_proxy_config.200.json"))
	api("GET /v2/facts/{proj_id}/{env_id}/proxy_configs",
		reply("list_proxy_configs.200.json"), noMore)
	api("POST /v2/facts/{proj_id}/{env_id}/users/{user_id}/roles",
		reply("assign_role_to_user.200.json"))
	api("DELETE /v2/facts/{proj_id}/{env_id}/users/{user_id}/roles", deleted)
	api("GET /v2/facts/{proj_id}/{env_id}/role_assignments",
		reply("list_role_assignments.200.json"), noMore)
	api("GET /v2/facts/{proj_id}/{env_id}/role_assignments/detailed",
		reply("list_role_assignments_detailed.200.json"))
	pdp("POST /facts/role_assignments", reply("assign_role.200.json"))
	api("POST /v2/facts/{proj_id}/{env_id}/role_assignments/bulk",
		reply("bulk_assign_role.200.json"))
	api("DELETE /v2/facts/{proj_id}/{env_id}/role_assignments/bulk",
		reply("bulk_unassign_role.200.json"))
	api("POST /v2/facts/{proj_id}/{env_id}/relationship_tuples",
		reply("create_relationship_tuple.200.json"))
	api("GET /v2/facts/{proj_id}/{env_id}/relationship_tuples",
		reply("list_relationship_tuples.200.json"), noMore)
	api("GET /v2/facts/{proj_id}/{env_id}/relationship_tuples/detailed",
		reply("list_relationship_tuples_detailed.200.json"))
	api("DELETE /v2/facts/{proj_id}/{env_id}/relationship_tuples", deleted)
	api("POST /v2/facts/{proj_id}/{env_id}/relationship_tuples/bulk",
		reply("bulk_create_relationship_tuples.200.json"))
	api("DELETE /v2/facts/{proj_id}/{env_id}/relationship_tuples/bulk",
		reply("bulk_delete_relationship_tuples.200.json"))
	pdp("POST /facts/relationship_tuples", reply("create_relationship_tuple.200.json"))
	const bulk = "/v2/facts/{proj_id}/{env_id}/bulk/"
	for _, b := range []struct{ route, op string }{
		{"POST " + bulk + "users", "bulk_create_users"},
		{"PUT " + bulk + "users", "bulk_replace_users"},
		{"DELETE " + bulk + "users", "bulk_delete_users"},
		{"POST " + bulk + "tenants", "bulk_create_tenants"},
		{"DELETE " + bulk + "tenants", "bulk_delete_tenants"},
		{"PUT " + bulk + "resource_instances", "bulk_replace_resource_instances"},
		{"DELETE " + bulk + "resource_instances", "bulk_delete_resource_instances"},
	} {
		api(b.route, reply(b.op+".200.json"))
	}
	const groups = "/v2/schema/{proj_id}/{env_id}/groups"
	api("POST "+groups, reply("create_group.200.json"))
	api("GET "+groups+"/direct", reply("list_direct_group.200.json"))
	api("PUT "+groups+"/{group_instance_key}/users/{user_id}",
		reply("assign_user_to_group.200.json"))
	api("GET "+groups+"/{group_instance_key}/users", reply("list_group_users.200.json"))
	api("DELETE "+groups+"/{group_instance_key}/users/{user_id}", deleted)
	for _, g := range []struct{ route, fixture string }{
		{"POST " + groups + "/{group_instance_key}/roles", "assign_role_to_group.200.json"},
		{"GET " + groups + "/{group_instance_key}/roles", "list_group_roles.200.json"},
		{"PUT " + groups + "/{group_instance_key}/assign_group", "assign_group_to_group.200.json"},
		{"GET " + groups + "/{group_instance_key}/children", "list_group_children.200.json"},
	} {
		api(g.route, reply(g.fixture))
	}
	for _, path := range []string{"/roles", "/assign_group"} {
		api("DELETE "+groups+"/{group_instance_key}"+path, deleted)
	}
	api("POST /v2/pdps/{proj_id}/{env_id}/configs/refresh",
		reply("refresh_environment_pdp_data.200.json"))
	api("GET /v2/pdps/{proj_id}/{env_id}/audit_logs",
		reply("list_audit_logs.200.json"),
		mockpermit.Reply{Body: `{"data":[],"total_count":2,"pagination_count":2}`})
	api("GET /v2/pdps/{proj_id}/{env_id}/audit_logs/{log_id}",
		reply("get_detailed_audit_log.200.json"))
	const invites = "/v2/facts/{proj_id}/{env_id}/user_invites"
	api("POST "+invites, reply("create_user_invite.200.json"))
	api("GET "+invites, reply("list_user_invites.200.json"))
	api("POST "+invites+"/{user_invite_id}/approve", reply("approve_user_invite.200.json"))
	api("DELETE "+invites+"/{user_invite_id}", deleted)
	api("POST /v2/auth/elements_login_as", reply("elements_login_as.200.json"))
	const elementsConfigs = "/v2/elements/{proj_id}/{env_id}/config"
	api("POST "+elementsConfigs, reply("create_elements_config.200.json"))
	api("GET "+elementsConfigs, reply("list_elements_configs.200.json"))
	api("PATCH "+elementsConfigs+"/{elements_config_id}", reply("update_elements_config.200.json"))
	api("DELETE /v2/elements/{proj_id}/{env_id}/{elements_config_id}", deleted)
	servers.API.HandleAs(mockpermit.ElementsToken,
		"GET "+elementsConfigs+"/{elements_config_id}/access_requests",
		reply("list_access_requests.200.json"))
	const accessRequests = "/v2/facts/{proj_id}/{env_id}/access_requests/" +
		"{elements_config_id}/user/{user_id}/tenant/{tenant_id}"
	api("POST "+accessRequests, reply("create_access_request.200.json"))
	api("GET "+accessRequests, reply("list_access_requests.200.json"))
	api("PUT "+accessRequests+"/{access_request_id}/approve",
		reply("approve_access_request.200.json"))
	os.Exit(mockpermit.RunRecorded(func() int { return servers.Run(m) }))
}
