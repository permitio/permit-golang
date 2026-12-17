package fake

import (
	"strings"
	"testing"
)

// TestElementsConfigs checks the configs of Permit Elements: the create of one, with its roles
// under their levels and its webhook without the bearer token; the update, which keeps what its
// body leaves out, and moves a role that it lists to its new level; and the delete, whose path
// has no /config.
func TestElementsConfigs(t *testing.T) {
	h := newEnvironment(t)
	h.names["elements"] = "/v2/elements/proj/dev"
	const (
		configs = "$elements/config"
		audit   = `{"key": "audit", "roles_to_levels": {}}`
		staff   = `"elements_type": "user_management", "settings": {"color": "#fff"}, ` +
			`"email_notifications": false`
	)
	h.run(steps{
		{"POST $schema/roles as admin", `{"key": "admin", "name": "Admin"}`, "200"},
		{"POST $schema/roles", `{"key": "viewer", "name": "Viewer"}`, "200"},
		{
			"POST " + configs + " as users", `{"key": "users", "name": "Users", ` +
				`"elements_type": "user_management", "settings": {"color": "#fff"}, ` +
				`"roles_to_levels": {"LEVEL_1": ["$admin"], "LEVEL_2": ["viewer"]}, ` +
				`"webhook": {"url": "https://hooks.example.com/a", "bearer_token": "opaque"}}`,
			`200 {` + staff + `, "is_active": true, "environment_id": "$dev", "roles_to_levels": ` +
				`{"LEVEL_1": [{"id": "$admin", "key": "admin", "name": "Admin"}], ` +
				`"LEVEL_2": ["viewer"]}, "webhook": {"type": "elements", "id": "*", ` +
				`"url": "https://hooks.example.com/a", "bearer_token": "-", ` +
				`"organization_id": "$org", "project_id": "$project", "environment_id": "$dev"}}`,
		},
		{"POST " + configs, `{"key": "users", "roles_to_levels": {}}`, "409"},
		{
			"POST " + configs, `{"key": "x", "roles_to_levels": {"LEVEL_1": ["nobody"]}}`,
			"404 no role nobody",
		},
		{"POST " + configs + " as audit", audit, "200"},
		{"GET " + configs + "?per_page=1&page=2", "", pageOf(2, "audit")},
		{"GET " + configs + "/users", "", `200 {"id": "$users"}`},
		{"GET " + configs + "/$users", "", `200 "users"`},
	})
	hook, _ := h.run(steps{{"GET " + configs + "/users", "", "200"}})["webhook"].(object)
	h.names["hook"] = text(hook, "id")
	const moved = `"roles_to_levels": {"LEVEL_1": [], "LEVEL_2": ["viewer"], ` +
		`"LEVEL_3": ["admin"]}, "webhook": {"id": "$hook", "url": "https://hooks.example.com/b"}`
	h.run(steps{
		{
			"PATCH " + configs + "/users", `{"name": "People", "roles_to_levels": ` +
				`{"LEVEL_3": ["admin"]}, "webhook": {"url": "https://hooks.example.com/b"}}`,
			`200 {"name": "People", ` + staff + `, ` + moved + `}`,
		},
		{
			"PATCH " + configs + "/users", `{"roles_to_levels": {}, "webhook": {}}`,
			"422 body.webhook.url: field required",
		},
		{
			"PATCH " + configs + "/users", `{"roles_to_levels": {"LEVEL_1": ["nobody"]}}`,
			"404 no role nobody",
		},
		{
			"PATCH " + configs + "/users", `{"name": "Staff", "roles_to_levels": {}}`,
			`200 {"name": "Staff", ` + staff + `, ` + moved + `}`,
		},

		{"DELETE $elements/users", "", "204"},
		{"GET " + configs + "/$users", "", "404"},
		{"DELETE $elements/$users", "", "404"},
		{"GET " + configs, "", page("audit")},
		{"DELETE $elements/$audit", "", "204"},
		{"GET " + configs, "", page()},
	})
}

// TestElementsConfigWebhookURL checks that the fake refuses each URL of a webhook that the API
// refuses, on a create and on an update, and then stores nothing.
func TestElementsConfigWebhookURL(t *testing.T) {
	h := newEnvironment(t)
	const configs = "/v2/elements/proj/dev/config"
	with := func(key, url string) string {
		return `{"key": "` + key + `", "roles_to_levels": {}, "webhook": {"url": "` + url + `"}}`
	}
	longest := "https://" + strings.Repeat("a", 253) + "/hook"
	holds := `200 {"webhook": {"url": "` + longest + `"}}`
	h.run(steps{{"POST " + configs, with("users", longest), holds}})
	const refusal = ". Check the webhook URL: it must be https, name a host and carry no user " +
		"name or password."
	for url, why := range map[string]string{
		"http://example.com/hook":               "must use https",
		"example.com/hook":                      "must use https",
		"https:///hook":                         "must name a host of at most 253 characters",
		"https://a" + longest[len("https://"):]: "must name a host of at most 253 characters",
		"https://user:pass@example.com/hook":    "must not carry a user name or password",
		"https://@example.com/hook":             "must not carry a user name or password",
		"https://192.0.2.7/hook":                "must name a host, not an IP address",
		"https://[2001:db8::7]/hook":            "must name a host, not an IP address",
		"https://exa mple.com/hook":             "is malformed",
	} {
		refused := `400 {"error_code": "INVALID_INPUT", "message": "the webhook URL ` + why +
			refusal + `"}`
		h.run(steps{
			{"POST " + configs, with("refused", url), refused},
			{"GET " + configs + "/refused", "", "404"},
			{"PATCH " + configs + "/users", with("users", url), refused},
			{"GET " + configs + "/users", "", holds},
		})
	}
}
