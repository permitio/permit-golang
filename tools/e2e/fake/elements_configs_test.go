package fake

import (
	"strings"
	"testing"
)

// TestElementsConfigs checks the configs of Permit Elements of an environment: a create answers
// the config with an ID, active, without email notifications when the body leaves them out, with
// each role of roles_to_levels, by its key or its ID, as the role under its level, and with its
// webhook without the bearer token; a create of a key that the environment has already gets 409,
// and of a role that it does not have 404; the list answers the configs as the paginated object of
// the page of the query; a get reads a config by its key or its ID; an update sets the fields that
// it sends and keeps the others, moves a role that it lists to its new level and keeps the roles
// that it does not list, and replaces the URL of the webhook, while a webhook without a URL gets
// 422; an update of the name and the roles alone keeps the type, the settings, the email
// notifications and the webhook; a delete, along the route without /config, answers 204, and a
// second delete 404.
func TestElementsConfigs(t *testing.T) {
	h := newHarness(t)
	h.createEnv("dev")
	admin := h.expect(200, "POST", "/v2/schema/proj/dev/roles", `{"key":"admin","name":"Admin"}`,
		projectKey)
	h.expect(200, "POST", "/v2/schema/proj/dev/roles", `{"key":"viewer","name":"Viewer"}`,
		projectKey)
	const configs = "/v2/elements/proj/dev/config"
	created := h.expect(200, "POST", configs, `{"key":"users","name":"Users",`+
		`"elements_type":"user_management","settings":{"color":"#fff"},`+
		`"roles_to_levels":{"LEVEL_1":["`+text(admin, "id")+`"],"LEVEL_2":["viewer"]},`+
		`"webhook":{"url":"https://hooks.example.com/a","bearer_token":"opaque-hook-value"}}`,
		projectKey)
	id := text(created, "id")
	webhook, _ := created["webhook"].(object)
	if id == "" || created["is_active"] != true || created["email_notifications"] != false ||
		created["environment_id"] == "" || text(webhook, "url") != "https://hooks.example.com/a" ||
		webhook["bearer_token"] != nil || text(webhook, "type") != "elements" ||
		text(webhook, "id") == "" {
		t.Errorf("the create answered %v, want the active config with an ID, without email "+
			"notifications, and its webhook without the token", created)
	}
	if got := levelKeys(created, "LEVEL_1"); len(got) != 1 || got[0] != "admin" {
		t.Errorf("the create answered the roles %v at LEVEL_1, want admin", got)
	}
	h.expect(409, "POST", configs, `{"key":"users","name":"N","elements_type":"audit_log",`+
		`"settings":{},"roles_to_levels":{}}`, projectKey)
	h.expect(404, "POST", configs, `{"key":"other","name":"N","elements_type":"audit_log",`+
		`"settings":{},"roles_to_levels":{"LEVEL_1":["nobody"]}}`, projectKey)
	audit := h.expect(200, "POST", configs, `{"key":"audit","name":"Audit",`+
		`"elements_type":"audit_log","settings":{},"roles_to_levels":{}}`, projectKey)
	h.expectInvitePage(configs+"?per_page=1&page=2", []object{audit}, 2)
	for _, ref := range []string{"users", id} {
		if got := h.expect(200, "GET", configs+"/"+ref, "", projectKey); text(got, "id") != id {
			t.Errorf("the get of %s answered %v, want the config %s", ref, got, id)
		}
	}
	changed := h.expect(200, "PATCH", configs+"/users", `{"name":"People",`+
		`"roles_to_levels":{"LEVEL_3":["admin"]},`+
		`"webhook":{"url":"https://hooks.example.com/b"}}`, projectKey)
	webhook, _ = changed["webhook"].(object)
	if changed["name"] != "People" || changed["elements_type"] != "user_management" ||
		text(webhook, "url") != "https://hooks.example.com/b" || len(levelKeys(changed,
		"LEVEL_1")) != 0 || len(levelKeys(changed, "LEVEL_3")) != 1 ||
		len(levelKeys(changed, "LEVEL_2")) != 1 {
		t.Errorf("the update answered %v, want the name People, admin at LEVEL_3, viewer kept "+
			"at LEVEL_2, and the new URL", changed)
	}
	h.expect(422, "PATCH", configs+"/users", `{"roles_to_levels":{},"webhook":{}}`, projectKey)
	kept := h.expect(200, "PATCH", configs+"/users", `{"name":"Staff","roles_to_levels":{}}`,
		projectKey)
	keptHook, _ := kept["webhook"].(object)
	settings, _ := kept["settings"].(object)
	if kept["elements_type"] != "user_management" || settings["color"] != "#fff" ||
		kept["email_notifications"] != false || text(keptHook, "id") != text(webhook, "id") ||
		text(keptHook, "url") != "https://hooks.example.com/b" {
		t.Errorf("an update of the name and the roles answered %v, want the type, the "+
			"settings, the email notifications and the webhook kept", kept)
	}
	h.expect(204, "DELETE", "/v2/elements/proj/dev/users", "", projectKey)
	h.expect(404, "GET", configs+"/"+id, "", projectKey)
	h.expect(404, "DELETE", "/v2/elements/proj/dev/"+id, "", projectKey)
	h.expectInvitePage(configs, []object{audit}, 1)
	h.expect(204, "DELETE", "/v2/elements/proj/dev/"+text(audit, "id"), "", projectKey)
	for _, left := range h.fake.Leftovers("") {
		if strings.HasPrefix(left, "config ") {
			t.Errorf("the fake holds the %s after the deletes", left)
		}
	}
}

// TestElementsConfigWebhookURL checks the URL of the webhook of a config of Permit Elements as
// the API checks it on a create and on an update: a URL that is not https, names no host or a
// host longer than 253 characters, names its host by an IP address, carries a user name or a
// password, or is malformed gets 400 INVALID_INPUT, and the create adds no config and the update
// keeps the URL; an https URL with a host name passes.
func TestElementsConfigWebhookURL(t *testing.T) {
	h := newHarness(t)
	h.createEnv("dev")
	const configs = "/v2/elements/proj/dev/config"
	createWith := func(key, url string) string {
		return `{"key":"` + key + `","name":"N","elements_type":"user_management",` +
			`"settings":{},"roles_to_levels":{},"webhook":{"url":"` + url + `"}}`
	}
	refused := []string{
		"http://example.com/hook", "https:///hook", "https://user:pass@example.com/hook",
		"https://user@example.com/hook", "https://@example.com/hook", "https://192.0.2.7/hook",
		"https://[2001:db8::7]/hook", "https://exa mple.com/hook", "example.com/hook",
		"https://" + strings.Repeat("a", 254) + "/hook",
	}
	for _, url := range refused {
		got := h.expect(400, "POST", configs, createWith("refused", url), projectKey)
		if text(got, "error_code") != "INVALID_INPUT" ||
			!strings.Contains(text(got, "message"), "webhook URL") {
			t.Errorf("a create with the webhook URL %q answered %v, want INVALID_INPUT about "+
				"the webhook URL", url, got)
		}
		h.expect(404, "GET", configs+"/refused", "", projectKey)
	}
	const good = "https://example.com/hook"
	created := h.expect(200, "POST", configs, createWith("users", good), projectKey)
	if hook, _ := created["webhook"].(object); text(hook, "url") != good {
		t.Errorf("a create with the webhook URL %s answered %v, want that URL", good, created)
	}
	for _, url := range refused {
		h.expect(400, "PATCH", configs+"/users", `{"roles_to_levels":{},`+
			`"webhook":{"url":"`+url+`"}}`, projectKey)
	}
	kept := h.expect(200, "PATCH", configs+"/users", `{"roles_to_levels":{},`+
		`"webhook":{"url":"`+good+`"}}`, projectKey)
	if hook, _ := kept["webhook"].(object); text(hook, "url") != good {
		t.Errorf("the refused updates left the webhook %v, want the URL %s", kept["webhook"],
			good)
	}
}

// levelKeys returns the keys of the roles of config, a config of Permit Elements as the fake
// answers it, at level.
func levelKeys(config object, level string) []string {
	levels, _ := config["roles_to_levels"].(object)
	roles, _ := levels[level].([]any)
	keys := make([]string, 0, len(roles))
	for _, r := range roles {
		role, _ := r.(object)
		keys = append(keys, text(role, "key"))
	}
	return keys
}
